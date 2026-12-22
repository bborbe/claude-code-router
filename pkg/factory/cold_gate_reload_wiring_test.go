// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/bborbe/claude-code-router/pkg"
	"github.com/bborbe/claude-code-router/pkg/factory"
	"github.com/bborbe/claude-code-router/pkg/handler"
)

var _ = Describe("CreateRouterFromConfig cold-start gate across a reload", func() {
	var (
		srv      *httptest.Server
		states   factory.RouterOptionFunc
		finish   chan struct{} // closed: held requests finish
		once     sync.Once
		held     chan struct{}
		heldDone chan struct{}
		rate     int
	)

	// build mirrors the reloader: a fresh registry of metrics, the same
	// cold-gate registry.
	build := func() (http.Handler, *prometheus.Registry) {
		reg := prometheus.NewRegistry()
		h, err := factory.CreateRouterFromConfig(
			context.Background(),
			&pkg.Config{
				Router: pkg.Router{DefaultProvider: "t"},
				Providers: map[string]pkg.Provider{
					"t": {
						Upstream:                srv.URL,
						Models:                  []string{"*"},
						ColdPrefillBudgetTokens: 1,
						NewSessionRatePerMinute: rate,
					},
				},
			},
			factory.WithMetricsRegisterer(reg),
			factory.WithCurrentDateTime(coldWiringClock()),
			states,
		)
		Expect(err).NotTo(HaveOccurred())
		return h, reg
	}

	// send answers with the channel that closes once the request is answered.
	send := func(h http.Handler, session, model string) chan struct{} {
		return serveAsync(h, httptest.NewRecorder(), newColdRequest(session, model))
	}

	// hold fills the cold budget: a cold request whose prefill never ends
	// until finish is closed.
	hold := func(h http.Handler) {
		heldDone = send(h, "holder", "hold")
		Eventually(held, "1s").Should(Receive())
	}

	tokensInFlight := func(reg *prometheus.Registry) float64 {
		families, err := reg.Gather()
		Expect(err).NotTo(HaveOccurred())
		for _, f := range families {
			if f.GetName() == "ccrouter_cold_tokens_in_flight" {
				return f.GetMetric()[0].GetGauge().GetValue()
			}
		}
		return 0
	}

	BeforeEach(func() {
		rate = 0
		heldDone = nil
		finish = make(chan struct{})
		once = sync.Once{}
		held = make(chan struct{}, 1)
		states = factory.WithColdGateRegistry(handler.NewColdGateRegistry())
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Model string `json:"model"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if body.Model == "hold" {
				held <- struct{}{}
				<-finish
			}
			w.WriteHeader(http.StatusOK)
		}))
	})

	AfterEach(func() {
		once.Do(func() { close(finish) })
		if heldDone != nil {
			Eventually(heldDone, "2s").Should(BeClosed())
		}
		srv.Close()
	})

	It("keeps an established session warm", func() {
		before, _ := build()
		Eventually(send(before, "established", "m"), "1s").Should(BeClosed())

		after, _ := build()
		hold(after)
		Eventually(send(after, "established", "m"), "1s").
			Should(BeClosed(), "a session seen before the reload must not wait for the cold budget")
	})

	It("counts cold prefill still running on the replaced tree", func() {
		before, _ := build()
		hold(before)

		after, reg := build()
		waiting := send(after, "new", "m")
		Consistently(waiting, "300ms").
			ShouldNot(BeClosed(), "the reload must not hand out a second cold budget")
		Expect(
			tokensInFlight(reg),
		).To(BeNumerically(">", 0), "the gauge must show the running prefill")

		once.Do(func() { close(finish) })
		Eventually(waiting, "1s").
			Should(BeClosed(), "the prefill ending on the replaced tree must wake the waiter")
		Eventually(func() float64 { return tokensInFlight(reg) }, "1s").Should(BeZero())
	})

	It("does not refill the new-session rate", func() {
		rate = 1
		before, _ := build()
		Eventually(send(before, "first", "m"), "1s").Should(BeClosed())

		after, _ := build()
		ctx, cancel := context.WithCancel(context.Background())
		second := serveAsync(
			after,
			httptest.NewRecorder(),
			newColdRequest("second", "m").WithContext(ctx),
		)
		Consistently(second, "300ms").
			ShouldNot(BeClosed(), "the one new session per minute was used before the reload")
		cancel()
		Eventually(second, "1s").Should(BeClosed())
	})

	It("still treats an unknown session as cold", func() {
		before, _ := build()
		Eventually(send(before, "established", "m"), "1s").Should(BeClosed())

		after, _ := build()
		hold(after)
		waiting := send(after, "unknown", "m")
		Consistently(waiting, "300ms").ShouldNot(BeClosed())
		once.Do(func() { close(finish) })
		Eventually(waiting, "1s").Should(BeClosed())
	})
})
