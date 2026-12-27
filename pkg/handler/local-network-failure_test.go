// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Spec 023: a failure of the router's own network is not an upstream failure.
// The rows drive the real proxy handler through a stub transport, so they
// cover the whole path from the transport error to the gates. The clock is
// injected, so no open period or window sleeps wall-clock.

package handler_test

import (
	"context"
	"errors"
	"flag"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"syscall"
	stdtime "time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg/handler"
)

// switchTransport fails with err while it is set and answers 200 otherwise,
// so a row can bring the network back between two requests.
type switchTransport struct {
	err   error
	calls int
}

func (s *switchTransport) RoundTrip(_ *http.Request) (*http.Response, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	rec := httptest.NewRecorder()
	rec.WriteHeader(http.StatusOK)
	return rec.Result(), nil
}

// timeoutError is a net.Error that reports a timeout, like the i/o timeout
// the dialer returns.
type timeoutError struct{}

func (timeoutError) Error() string { return "i/o timeout" }

func (timeoutError) Timeout() bool { return true }

func (timeoutError) Temporary() bool { return true }

// dialError wraps err the way net.Dialer does.
func dialError(err error) error {
	return &net.OpError{
		Op:   "dial",
		Net:  "tcp",
		Addr: &net.TCPAddr{IP: net.IPv4(10, 0, 0, 5), Port: 443},
		Err:  err,
	}
}

func dialSyscallError(errno syscall.Errno) error {
	return dialError(os.NewSyscallError("connect", errno))
}

var (
	errDNSNotFound = dialError(
		&net.DNSError{Err: "no such host", Name: "upstream.example.com", IsNotFound: true},
	)
	errDNSTimeout = dialError(
		&net.DNSError{Err: "i/o timeout", Name: "upstream.example.com", IsTimeout: true},
	)
)

var _ = Describe("Local network failure", func() {
	const threshold = 2

	var (
		clock     libtime.CurrentDateTime
		transport *switchTransport
		proxy     http.Handler
	)

	BeforeEach(func() {
		clock = newClock()
		transport = &switchTransport{}
		upstream, err := url.Parse("https://upstream.example.com")
		Expect(err).NotTo(HaveOccurred())
		proxy = handler.NewAnthropicProxyHandler(upstream, transport)
	})

	serve := func(h http.Handler) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newMessagesRequest())
		return rec
	}

	DescribeTable("does not open the breaker, and the first request after recovery is forwarded",
		func(err error) {
			breaker := handler.NewCircuitBreaker(proxy, "p", threshold, clock.Now, nil)
			transport.err = err
			for i := 0; i < threshold*3; i++ {
				rec := serve(breaker)
				Expect(rec.Code).To(Equal(http.StatusBadGateway))
				Expect(rec.Body.String()).To(Equal("upstream unavailable"))
			}
			Expect(breakerStateOf(breaker)).To(Equal("closed"))
			Expect(transport.calls).To(Equal(threshold * 3))

			transport.err = nil
			Expect(serve(breaker).Code).To(Equal(http.StatusOK))
		},
		Entry("DNS: no such host", errDNSNotFound),
		Entry("DNS: lookup timeout", errDNSTimeout),
		Entry("network is unreachable", dialSyscallError(syscall.ENETUNREACH)),
		Entry("no route to host", dialSyscallError(syscall.EHOSTUNREACH)),
		Entry("network is down", dialSyscallError(syscall.ENETDOWN)),
	)

	DescribeTable("keeps opening the breaker for an upstream failure",
		func(err error) {
			breaker := handler.NewCircuitBreaker(proxy, "p", threshold, clock.Now, nil)
			transport.err = err
			for i := 0; i < threshold; i++ {
				Expect(serve(breaker).Code).To(Equal(http.StatusBadGateway))
			}
			Expect(breakerStateOf(breaker)).To(Equal("open"))

			rec := serve(breaker)
			Expect(rec.Code).To(Equal(http.StatusTooManyRequests))
			Expect(rec.Body.String()).To(Equal(expectedBreaker429Body))
			Expect(rec.Header().Get("Retry-After")).To(Equal("30"))
			Expect(transport.calls).To(Equal(threshold), "an open breaker does not dial")
		},
		Entry("connection refused", dialSyscallError(syscall.ECONNREFUSED)),
		Entry("connect timeout to a resolved address", dialError(timeoutError{})),
		Entry("unclassified transport error", errors.New("unexpected EOF")),
	)

	It("neither counts toward the threshold nor resets the failures already counted", func() {
		breaker := handler.NewCircuitBreaker(proxy, "p", threshold, clock.Now, nil)
		transport.err = dialSyscallError(syscall.ECONNREFUSED)
		serve(breaker)
		transport.err = errDNSNotFound
		serve(breaker)
		Expect(breakerStateOf(breaker)).To(Equal("closed"))
		transport.err = dialSyscallError(syscall.ECONNREFUSED)
		serve(breaker)
		Expect(breakerStateOf(breaker)).To(Equal("open"))
	})

	It("gives a half-open probe no verdict, so the next request probes again", func() {
		breaker := handler.NewCircuitBreaker(proxy, "p", threshold, clock.Now, nil)
		transport.err = dialSyscallError(syscall.ECONNREFUSED)
		for i := 0; i < threshold; i++ {
			serve(breaker)
		}
		Expect(breakerStateOf(breaker)).To(Equal("open"))

		clock.SetNow(libtime.DateTime(t0.Time().Add(30 * stdtime.Second)))
		transport.err = errDNSTimeout
		Expect(serve(breaker).Code).To(Equal(http.StatusBadGateway))
		Expect(breakerStateOf(breaker)).To(Equal("half_open"))

		transport.err = nil
		Expect(serve(breaker).Code).To(Equal(http.StatusOK))
		Expect(breakerStateOf(breaker)).To(Equal("closed"))
	})

	DescribeTable("backpressure budget after one failing request",
		func(err error, body string, budget int) {
			bp := handler.NewTTFTBackpressure("p", 65536, 20, clock.Now, nil)
			gate := handler.NewColdStartGateWithBackpressure(
				proxy, "p", 65536, bp, stdtime.Minute, 0, stdtime.Second,
				clock.Now, handler.ColdGateMetrics{},
			)
			transport.err = err
			rec := httptest.NewRecorder()
			gate.ServeHTTP(rec, sizedRequest("s1", body))
			Expect(rec.Code).To(Equal(http.StatusBadGateway))

			clock.SetNow(bpAt(61 * stdtime.Second))
			bp.ObserveStatus(http.StatusOK)
			Expect(bp.Budget()).To(Equal(budget))
		},
		Entry("cold, local network failure: unchanged",
			errDNSNotFound, strings.Repeat("x", coldBody), 65536),
		Entry("no reservation, local network failure: unchanged",
			errDNSNotFound, "", 65536),
		Entry("cold, upstream failure: halved",
			dialSyscallError(syscall.ECONNREFUSED), strings.Repeat("x", coldBody), 32768),
		Entry("no reservation, upstream failure: halved",
			dialSyscallError(syscall.ECONNREFUSED), "", 32768),
	)

	It("reaches the breaker through a cold-start gate that shares the signal", func() {
		bp := handler.NewTTFTBackpressure("p", 65536, 20, clock.Now, nil)
		gate := handler.NewColdStartGateWithBackpressure(
			proxy, "p", 65536, bp, stdtime.Minute, 0, stdtime.Second,
			clock.Now, handler.ColdGateMetrics{},
		)
		breaker := handler.NewCircuitBreaker(gate, "p", threshold, clock.Now, nil)
		transport.err = errDNSNotFound
		for i := 0; i < threshold*2; i++ {
			Expect(serve(breaker).Code).To(Equal(http.StatusBadGateway))
		}
		Expect(breakerStateOf(breaker)).To(Equal("closed"))
	})

	DescribeTable("the log line names the failure class",
		func(err error, want string, notWant string) {
			Expect(flag.Set("logtostderr", "true")).To(Succeed())
			transport.err = err
			out := captureStderr(func() { serve(proxy) })
			Expect(out).To(ContainSubstring("[proxy] POST /v1/messages -> " + want))
			Expect(out).NotTo(ContainSubstring(notWant))
		},
		Entry("local network", errDNSNotFound, "local network error: ", "upstream error"),
		Entry("upstream", dialSyscallError(syscall.ECONNREFUSED),
			"upstream error: ", "local network error"),
	)

	It("does not retry the breaker's 429 on another pool member", func() {
		first := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, err := w.Write([]byte(expectedBreaker429Body))
			Expect(err).NotTo(HaveOccurred())
		})
		second := &countingHandler{}
		pool := handler.NewUpstreamPoolHandler(context.Background(), []handler.UpstreamMember{
			{Upstream: "https://a", Handler: first, Weight: 1},
			{
				Upstream: "https://b",
				Handler:  second,
				Weight:   1,
				InFlight: func() int { return 5 },
			},
		})
		rec := serve(pool)
		Expect(rec.Code).To(Equal(http.StatusTooManyRequests))
		Expect(rec.Body.String()).To(Equal(expectedBreaker429Body))
		Expect(second.invocations()).To(Equal(0))
	})
})
