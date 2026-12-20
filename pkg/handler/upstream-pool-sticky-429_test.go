// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg/handler"
)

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
			body:   `{"type":"error","error":{"type":"rate_limit_error","message":"too many concurrent requests, please retry"}}`,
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
})
