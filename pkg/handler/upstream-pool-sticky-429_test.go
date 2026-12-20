// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg/handler"
)

// plainWriter hides http.Flusher from the pool's writer chain, like the
// router's middleware wrappers do; ResponseController reaches the wrapped
// writer through Unwrap.
type plainWriter struct {
	http.ResponseWriter
}

func (w *plainWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type echoHandler struct {
	mu   sync.Mutex
	body string
}

func (h *echoHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	h.mu.Lock()
	h.body = string(b)
	h.mu.Unlock()
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (h *echoHandler) received() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.body
}

type headerStatusHandler struct {
	status int
	body   string
	key    string
	val    string
}

func (h *headerStatusHandler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	if h.key != "" {
		w.Header().Set(h.key, h.val)
	}
	w.WriteHeader(h.status)
	_, _ = w.Write([]byte(h.body))
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func (errReader) Close() error { return nil }

type hintsHandler struct {
	status int
	body   string
}

func (h *hintsHandler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusEarlyHints)
	w.WriteHeader(h.status)
	_, _ = w.Write([]byte(h.body))
}

type recordingWriter struct {
	mu       sync.Mutex
	header   http.Header
	statuses []int
	body     bytes.Buffer
}

func (w *recordingWriter) Header() http.Header { return w.header }

func (w *recordingWriter) WriteHeader(code int) {
	w.mu.Lock()
	w.statuses = append(w.statuses, code)
	w.mu.Unlock()
}

func (w *recordingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.body.Write(p)
}

func (w *recordingWriter) recordedStatuses() []int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]int(nil), w.statuses...)
}

type statusHandler struct {
	mu     sync.Mutex
	status int
	body   string
	calls  int
}

func (h *statusHandler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	h.mu.Lock()
	h.calls++
	h.mu.Unlock()
	w.WriteHeader(h.status)
	_, _ = w.Write([]byte(h.body))
}

func (h *statusHandler) invocations() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.calls
}

type flushHandler struct {
	mu     sync.Mutex
	status int
	body   string
	calls  int
}

func (h *flushHandler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	h.mu.Lock()
	h.calls++
	h.mu.Unlock()
	w.WriteHeader(h.status)
	_ = http.NewResponseController(w).Flush()
	_, _ = w.Write([]byte(h.body))
}

func (h *flushHandler) invocations() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.calls
}

var _ = Describe("UpstreamPoolHandler stickySessions and 429 failover", func() {
	pinnedRequest := func(sessionID string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		return req.WithContext(handler.ContextWithSessionID(req.Context(), sessionID))
	}

	It("spreads a pinned session by current utilization when stickySessions is false", func() {
		loads := map[string]int{"a": 3, "b": 0, "c": 2}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  labelHandler("a"),
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return loads["a"] },
			},
			{
				Upstream: "https://b",
				Handler:  labelHandler("b"),
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return loads["b"] },
			},
			{
				Upstream: "https://c",
				Handler:  labelHandler("c"),
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return loads["c"] },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		rec := httptest.NewRecorder()
		pool.ServeHTTP(rec, pinnedRequest("sess-0"))
		Expect(rec.Body.String()).To(Equal("b"))

		loads["a"], loads["b"], loads["c"] = 1, 5, 4
		rec = httptest.NewRecorder()
		pool.ServeHTTP(rec, pinnedRequest("sess-0"))
		Expect(rec.Body.String()).To(Equal("a"))
	})

	It("retries a 429 on another untried member and returns its success", func() {
		a := &statusHandler{status: http.StatusTooManyRequests, body: "a-429"}
		b := &statusHandler{status: http.StatusOK, body: "b-ok"}
		loads := map[string]int{"a": 0, "b": 1}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  a,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return loads["a"] },
			},
			{
				Upstream: "https://b",
				Handler:  b,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return loads["b"] },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		rec := httptest.NewRecorder()
		pool.ServeHTTP(rec, pinnedRequest("sess-0"))
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(rec.Body.String()).To(Equal("b-ok"))
		Expect(a.invocations()).To(Equal(1))
		Expect(b.invocations()).To(Equal(1))
	})

	It("returns 429 only after every eligible member answered 429", func() {
		a := &statusHandler{status: http.StatusTooManyRequests, body: "a-429"}
		b := &statusHandler{status: http.StatusTooManyRequests, body: "b-429"}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  a,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 0 },
			},
			{
				Upstream: "https://b",
				Handler:  b,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 1 },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		rec := httptest.NewRecorder()
		pool.ServeHTTP(rec, pinnedRequest("sess-0"))
		Expect(rec.Code).To(Equal(http.StatusTooManyRequests))
		Expect(rec.Body.String()).To(Equal("b-429"))
		Expect(a.invocations()).To(Equal(1))
		Expect(b.invocations()).To(Equal(1))
	})

	It("does not retry a router-local limiter 429 on another member", func() {
		local := &statusHandler{
			status: http.StatusTooManyRequests,
			body:   expected429Body,
		}
		b := &statusHandler{status: http.StatusOK, body: "b-ok"}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  local,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 0 },
			},
			{
				Upstream: "https://b",
				Handler:  b,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 1 },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		rec := httptest.NewRecorder()
		pool.ServeHTTP(rec, pinnedRequest("sess-0"))
		Expect(rec.Code).To(Equal(http.StatusTooManyRequests))
		Expect(local.invocations()).To(Equal(1))
		Expect(b.invocations()).To(Equal(0))
	})

	It("does not commit a buffered 429 when the handler flushes it", func() {
		flushing := &flushHandler{status: http.StatusTooManyRequests, body: "upstream-429"}
		b := &statusHandler{status: http.StatusOK, body: "b-ok"}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  flushing,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 0 },
			},
			{
				Upstream: "https://b",
				Handler:  b,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 1 },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		rec := httptest.NewRecorder()
		pool.ServeHTTP(rec, pinnedRequest("sess-0"))
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(rec.Body.String()).To(Equal("b-ok"))
		Expect(flushing.invocations()).To(Equal(1))
	})

	It("does not retry a non-429 upstream error", func() {
		a := &statusHandler{status: http.StatusInternalServerError, body: "a-500"}
		b := &statusHandler{status: http.StatusOK, body: "b-ok"}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  a,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 0 },
			},
			{
				Upstream: "https://b",
				Handler:  b,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 1 },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		rec := httptest.NewRecorder()
		pool.ServeHTTP(rec, pinnedRequest("sess-0"))
		Expect(rec.Code).To(Equal(http.StatusInternalServerError))
		Expect(rec.Body.String()).To(Equal("a-500"))
		Expect(b.invocations()).To(Equal(0))
	})

	It("replays the request body identically on a 429 retry", func() {
		a := &statusHandler{status: http.StatusTooManyRequests, body: "a-429"}
		echo := &echoHandler{}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  a,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 0 },
			},
			{
				Upstream: "https://b",
				Handler:  echo,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 1 },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		req := httptest.NewRequest(
			http.MethodPost,
			"/v1/messages",
			strings.NewReader("payload-123"),
		)
		req = req.WithContext(handler.ContextWithSessionID(req.Context(), "sess-0"))
		rec := httptest.NewRecorder()
		pool.ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(rec.Body.String()).To(Equal("payload-123"))
		Expect(echo.received()).To(Equal("payload-123"))
	})

	It("returns the last 429 headers and body after every member answered 429", func() {
		a := &headerStatusHandler{
			status: http.StatusTooManyRequests,
			body:   "a-429",
			key:    "X-Upstream",
			val:    "a",
		}
		b := &headerStatusHandler{
			status: http.StatusTooManyRequests,
			body:   "b-429",
			key:    "X-Upstream",
			val:    "b",
		}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  a,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 0 },
			},
			{
				Upstream: "https://b",
				Handler:  b,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 1 },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		rec := httptest.NewRecorder()
		pool.ServeHTTP(rec, pinnedRequest("sess-0"))
		Expect(rec.Code).To(Equal(http.StatusTooManyRequests))
		Expect(rec.Header().Get("X-Upstream")).To(Equal("b"))
		Expect(rec.Body.String()).To(Equal("b-429"))
	})

	It("does not retry when the request body could not be read completely", func() {
		a := &statusHandler{status: http.StatusTooManyRequests, body: "a-429"}
		b := &statusHandler{status: http.StatusOK, body: "b-ok"}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  a,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 0 },
			},
			{
				Upstream: "https://b",
				Handler:  b,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 1 },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		req := pinnedRequest("sess-0")
		req.Body = errReader{}
		rec := httptest.NewRecorder()
		pool.ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusTooManyRequests))
		Expect(rec.Body.String()).To(Equal("a-429"))
		Expect(b.invocations()).To(Equal(0))
	})

	It("forwards an interim 1xx response and still retries a following 429", func() {
		hints := &hintsHandler{status: http.StatusTooManyRequests, body: "a-429"}
		b := &statusHandler{status: http.StatusOK, body: "b-ok"}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  hints,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 0 },
			},
			{
				Upstream: "https://b",
				Handler:  b,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 1 },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		rw := &recordingWriter{header: make(http.Header)}
		pool.ServeHTTP(rw, pinnedRequest("sess-0"))
		Expect(rw.recordedStatuses()).To(Equal([]int{http.StatusEarlyHints, http.StatusOK}))
		Expect(rw.body.String()).To(Equal("b-ok"))
	})

	It("forwards an interim 1xx response and the final 200", func() {
		hints := &hintsHandler{status: http.StatusOK, body: "ok"}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  hints,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 0 },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		rw := &recordingWriter{header: make(http.Header)}
		pool.ServeHTTP(rw, pinnedRequest("sess-0"))
		Expect(rw.recordedStatuses()).To(Equal([]int{http.StatusEarlyHints, http.StatusOK}))
		Expect(rw.body.String()).To(Equal("ok"))
	})

	It("flushes a streamed response through a wrapped writer chain", func() {
		flushing := &flushHandler{status: http.StatusOK, body: "streamed"}
		members := []handler.UpstreamMember{
			{
				Upstream: "https://a",
				Handler:  flushing,
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 0 },
			},
		}
		pool := handler.NewUpstreamPoolHandlerWithOptions(context.Background(), members, nil, true)
		rec := httptest.NewRecorder()
		pool.ServeHTTP(&plainWriter{ResponseWriter: rec}, pinnedRequest("sess-0"))
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(rec.Body.String()).To(Equal("streamed"))
		Expect(rec.Flushed).To(BeTrue())
	})
})
