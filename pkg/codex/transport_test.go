// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package codex_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"

	"github.com/MoeForge/moego/ojson"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/mocks"
	"github.com/bborbe/claude-code-router/pkg/codex"
)

const codexSSE = `event: response.created
data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5.5"}}

event: response.output_item.added
data: {"type":"response.output_item.added","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","content":[]}}

event: response.content_part.added
data: {"type":"response.content_part.added","item_id":"msg_1","output_index":0,"content_index":0,"part":{"type":"output_text","text":""}}

event: response.output_text.delta
data: {"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"pong"}

event: response.output_text.done
data: {"type":"response.output_text.done","item_id":"msg_1","output_index":0,"content_index":0,"text":"pong"}

event: response.output_item.done
data: {"type":"response.output_item.done","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"output_text","text":"pong"}]}}

event: response.completed
data: {"type":"response.completed","response":{"id":"resp_1","model":"gpt-5.5","status":"completed","output":[],"usage":{"input_tokens":7,"output_tokens":2}}}

`

var _ = Describe("Transport", func() {
	var (
		ctx       context.Context
		server    *httptest.Server
		gotReq    *http.Request
		gotBody   []byte
		status    int
		reply     string
		tokens    *mocks.CodexTokenSource
		transport http.RoundTripper
	)

	BeforeEach(func() {
		ctx = context.Background()
		status = http.StatusOK
		gotReq = nil
		reply = codexSSE
		server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotReq = r
			gotBody, _ = io.ReadAll(r.Body)
			if status != http.StatusOK {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, reply)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, reply)
		}))
		upstream, err := url.Parse(server.URL + "/backend-api/codex")
		Expect(err).NotTo(HaveOccurred())
		tokens = &mocks.CodexTokenSource{}
		tokens.CredentialsReturns(codex.Credentials{AccessToken: "at-1", AccountID: "acct-1"}, nil)
		transport = codex.NewTransport(http.DefaultTransport, upstream, tokens)
	})

	AfterEach(func() {
		server.Close()
	})

	send := func(path, body string) *http.Response {
		req, err := http.NewRequestWithContext(
			ctx, http.MethodPost, "http://router.local"+path, strings.NewReader(body),
		)
		Expect(err).NotTo(HaveOccurred())
		req.Header.Set("Authorization", "Bearer client-token")
		req.Header.Set("X-Claude-Code-Session-Id", "sess-42")
		resp, err := transport.RoundTrip(req)
		Expect(err).NotTo(HaveOccurred())
		return resp
	}

	It("calls <upstream>/responses with the Codex auth headers and a Responses body", func() {
		resp := send("/v1/messages",
			`{"model":"gpt-5.5","max_tokens":32,"messages":[{"role":"user","content":"ping"}]}`)
		defer resp.Body.Close()
		Expect(gotReq.URL.Path).To(Equal("/backend-api/codex/responses"))
		Expect(gotReq.Header.Get("Authorization")).To(Equal("Bearer at-1"))
		Expect(gotReq.Header.Get("Chatgpt-Account-Id")).To(Equal("acct-1"))
		Expect(gotReq.Header.Get("Originator")).To(Equal("codex-tui"))
		Expect(gotReq.Header.Get("Accept")).To(Equal("text/event-stream"))
		Expect(gotReq.Header.Get("Session_id")).To(Equal("sess-42"))
		Expect(ojson.GetBytesNoCopy(gotBody, "model").String()).To(Equal("gpt-5.5"))
		Expect(ojson.GetBytesNoCopy(gotBody, "stream").Bool()).To(BeTrue())
		Expect(ojson.GetBytesNoCopy(gotBody, "store").Bool()).To(BeFalse())
		Expect(ojson.GetBytesNoCopy(gotBody, "instructions").Exists()).To(BeTrue())
		Expect(ojson.GetBytesNoCopy(gotBody, "input.0.content.0.text").String()).To(Equal("ping"))
	})

	It("translates a non-streaming reply into one Anthropic message", func() {
		resp := send("/v1/messages",
			`{"model":"gpt-5.5","max_tokens":32,"messages":[{"role":"user","content":"ping"}]}`)
		defer resp.Body.Close()
		Expect(resp.StatusCode).To(Equal(http.StatusOK))
		body, err := io.ReadAll(resp.Body)
		Expect(err).NotTo(HaveOccurred())
		var msg map[string]any
		Expect(json.Unmarshal(body, &msg)).To(Succeed())
		Expect(msg["type"]).To(Equal("message"))
		Expect(ojson.GetBytesNoCopy(body, "content.0.text").String()).To(Equal("pong"))
		Expect(ojson.GetBytesNoCopy(body, "usage.output_tokens").Int()).To(Equal(int64(2)))
	})

	It("translates a streaming reply into the Anthropic SSE sequence", func() {
		resp := send(
			"/v1/messages",
			`{"model":"gpt-5.5","stream":true,"max_tokens":32,"messages":[{"role":"user","content":"ping"}]}`,
		)
		defer resp.Body.Close()
		Expect(resp.Header.Get("Content-Type")).To(Equal("text/event-stream"))
		body, err := io.ReadAll(resp.Body)
		Expect(err).NotTo(HaveOccurred())
		var events []string
		for _, line := range strings.Split(string(body), "\n") {
			if strings.HasPrefix(line, "event: ") {
				events = append(events, strings.TrimPrefix(line, "event: "))
			}
		}
		Expect(events).To(Equal([]string{
			"message_start", "content_block_start", "content_block_delta",
			"content_block_stop", "message_delta", "message_stop",
		}))
		Expect(string(body)).To(ContainSubstring(`"text":"pong"`))
	})

	It("maps a non-200 upstream reply onto an Anthropic error with the same status", func() {
		status = http.StatusTooManyRequests
		reply = `{"error":{"message":"usage limit reached"}}`
		resp := send("/v1/messages",
			`{"model":"gpt-5.5","messages":[{"role":"user","content":"ping"}]}`)
		defer resp.Body.Close()
		Expect(resp.StatusCode).To(Equal(http.StatusTooManyRequests))
		body, _ := io.ReadAll(resp.Body)
		Expect(ojson.GetBytesNoCopy(body, "error.type").String()).To(Equal("rate_limit_error"))
		Expect(ojson.GetBytesNoCopy(body, "error.message").String()).
			To(ContainSubstring("usage limit reached"))
	})

	It("answers 404 for paths other than /v1/messages without calling upstream", func() {
		resp := send("/v1/messages/count_tokens", `{"model":"gpt-5.5","messages":[]}`)
		defer resp.Body.Close()
		Expect(resp.StatusCode).To(Equal(http.StatusNotFound))
		Expect(gotReq).To(BeNil())
	})

	It("answers 401 when no credentials are available", func() {
		tokens.CredentialsReturns(codex.Credentials{}, io.ErrUnexpectedEOF)
		resp := send(
			"/v1/messages",
			`{"model":"gpt-5.5","messages":[{"role":"user","content":"x"}]}`,
		)
		defer resp.Body.Close()
		Expect(resp.StatusCode).To(Equal(http.StatusUnauthorized))
		Expect(gotReq).To(BeNil())
	})

	It("invalidates the cached token on an upstream 401 or 403", func() {
		for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
			status = code
			reply = `{"error":{"message":"token revoked"}}`
			resp := send("/v1/messages",
				`{"model":"gpt-5.5","messages":[{"role":"user","content":"ping"}]}`)
			_ = resp.Body.Close()
			Expect(resp.StatusCode).To(Equal(code))
		}
		Expect(tokens.InvalidateCallCount()).To(Equal(2))
	})

	It("does not invalidate the token on other upstream errors", func() {
		status = http.StatusTooManyRequests
		reply = `{"error":{"message":"slow down"}}`
		resp := send("/v1/messages",
			`{"model":"gpt-5.5","messages":[{"role":"user","content":"ping"}]}`)
		_ = resp.Body.Close()
		Expect(tokens.InvalidateCallCount()).To(Equal(0))
	})

	It("keeps file paths out of the client-facing credential error", func() {
		tokens.CredentialsReturns(codex.Credentials{}, errors.New("read /secret/path/codex.json"))
		resp := send("/v1/messages",
			`{"model":"gpt-5.5","messages":[{"role":"user","content":"x"}]}`)
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		Expect(ojson.GetBytesNoCopy(body, "error.type").String()).To(Equal("authentication_error"))
		Expect(ojson.GetBytesNoCopy(body, "error.message").String()).
			To(Equal("codex credentials unavailable; see router log"))
	})
})
