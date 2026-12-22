// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	stdtime "time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg"
	"github.com/bborbe/claude-code-router/pkg/factory"
	"github.com/bborbe/claude-code-router/pkg/handler"
)

var _ = Describe("CreateRouterFromConfig slot registry wiring", func() {
	var (
		srv      *httptest.Server
		finish   chan struct{} // one receive lets one upstream request finish
		drain    chan struct{} // closed at cleanup: every request finishes
		current  int32
		started  int32 // upstream requests ever started
		dones    []chan struct{}
		slots    factory.RouterOptionFunc
		clock    libtime.CurrentDateTime
		drainAll sync.Once
	)

	inFlight := func() int32 { return atomic.LoadInt32(&current) }

	build := func(cfg *pkg.Config) http.Handler {
		h, err := factory.CreateRouterFromConfig(
			context.Background(),
			cfg,
			isolatedRegistry(),
			factory.WithCurrentDateTime(clock),
			slots,
		)
		Expect(err).NotTo(HaveOccurred())
		return h
	}

	send := func(h http.Handler, count int) {
		for i := 0; i < count; i++ {
			dones = append(dones, serveAsync(h, httptest.NewRecorder(), newMessagesRequest("m1")))
		}
	}

	expectInFlight := func(want int, why string) {
		GinkgoHelper()
		Eventually(inFlight, "1s", "10ms").Should(BeNumerically("==", want), why)
		Consistently(inFlight, "300ms", "20ms").Should(BeNumerically("==", want), why)
	}

	// expectStarted waits until want requests have reached the upstream in
	// total. A freed slot is briefly empty before the next request takes it,
	// so the in-flight count alone cannot tell "handed over" from "not yet".
	expectStarted := func(want int, why string) {
		GinkgoHelper()
		Eventually(func() int32 { return atomic.LoadInt32(&started) }, "1s", "10ms").
			Should(BeNumerically("==", want), why)
	}

	pool := func(upstreams ...pkg.Upstream) *pkg.Config {
		for i := range upstreams {
			upstreams[i].Weight = 1
			upstreams[i].MaxConcurrentWaitSeconds = 20
		}
		return &pkg.Config{
			Router: pkg.Router{DefaultProvider: "p"},
			Providers: map[string]pkg.Provider{
				"p": {Models: []string{"m*"}, Upstreams: upstreams},
			},
		}
	}

	memberCap := func(limit int) *pkg.Config {
		return pool(pkg.Upstream{Upstream: srv.URL, Token: "key", MaxConcurrentRequests: limit})
	}

	hostCap := func(limit int) *pkg.Config {
		cfg := pool(pkg.Upstream{Upstream: srv.URL, Token: "key"})
		u, err := url.Parse(srv.URL)
		Expect(err).NotTo(HaveOccurred())
		cfg.UpstreamHostLimits = map[string]pkg.HostLimit{
			pkg.UpstreamHostKey(u): {MaxConcurrentRequests: limit, MaxConcurrentWaitSeconds: 20},
		}
		return cfg
	}

	// dayNight is the production shape: a capped day member and a larger
	// night member on the same upstream.
	dayNight := func(dayToken, nightToken string, dayCap, nightCap int) *pkg.Config {
		return pool(
			pkg.Upstream{
				Upstream: srv.URL, Token: dayToken, MaxConcurrentRequests: dayCap,
				Window: &pkg.Window{
					From:  mustTOD("06:00 Europe/Berlin"),
					Until: mustTOD("18:00 Europe/Berlin"),
				},
			},
			pkg.Upstream{
				Upstream: srv.URL, Token: nightToken, MaxConcurrentRequests: nightCap,
				Window: &pkg.Window{
					From:  mustTOD("18:00 Europe/Berlin"),
					Until: mustTOD("06:00 Europe/Berlin"),
				},
			},
		)
	}

	setBerlinTime := func(hour, minute int) {
		clock.SetNow(libtime.DateTime(stdtime.Date(2026, 12, 22, hour, minute, 0, 0, berlin)))
	}

	BeforeEach(func() {
		finish = make(chan struct{})
		drain = make(chan struct{})
		drainAll = sync.Once{}
		current = 0
		started = 0
		dones = nil
		slots = factory.WithSlotRegistry(handler.NewSlotRegistry())
		clock = libtime.NewCurrentDateTime()
		setBerlinTime(10, 0)
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&started, 1)
			atomic.AddInt32(&current, 1)
			defer atomic.AddInt32(&current, -1)
			select {
			case <-finish:
			case <-drain:
			case <-r.Context().Done():
			}
			w.WriteHeader(http.StatusOK)
		}))
	})

	AfterEach(func() {
		drainAll.Do(func() { close(drain) })
		for _, done := range dones {
			Eventually(done, "5s").Should(BeClosed())
		}
		srv.Close()
	})

	for _, row := range []struct {
		name string
		cfg  func(limit int) *pkg.Config
	}{
		{"member cap", memberCap},
		{"host cap", hostCap},
	} {
		Describe(row.name, func() {
			It("holds an unchanged cap across a reload", func() {
				send(build(row.cfg(2)), 2)
				expectInFlight(2, "first tree is at its cap")
				send(build(row.cfg(2)), 2)
				expectInFlight(2, "the reload must not add a second full cap")
			})

			It("admits only the difference when a reload raises the cap", func() {
				send(build(row.cfg(2)), 2)
				expectInFlight(2, "first tree is at its cap")
				send(build(row.cfg(3)), 3)
				expectInFlight(3, "old and new tree together must hold the raised cap")
			})

			It("admits nothing until the count is below a lowered cap", func() {
				send(build(row.cfg(3)), 3)
				expectInFlight(3, "first tree is at its cap")
				send(build(row.cfg(2)), 1)
				finish <- struct{}{}
				expectStarted(3, "2 running is not below the lowered cap of 2")
				expectInFlight(2, "2 running is not below the lowered cap of 2")
				finish <- struct{}{}
				expectStarted(4, "the freed slot goes to the waiting request")
				expectInFlight(2, "the freed slot goes to the waiting request")
			})

			It("applies a lowered cap to a request queued before the reload", func() {
				old := build(row.cfg(3))
				send(old, 3)
				expectInFlight(3, "first tree is at its cap")
				send(old, 1)
				expectInFlight(3, "the fourth request queues on the first tree")
				build(row.cfg(2))
				finish <- struct{}{}
				expectStarted(3, "the queued request must follow the lowered cap")
				expectInFlight(2, "the queued request must follow the lowered cap")
				finish <- struct{}{}
				expectStarted(4, "it runs once the count drops below the lowered cap")
				expectInFlight(2, "it runs once the count drops below the lowered cap")
			})

			It("admits a request queued before the reload when the cap is raised", func() {
				old := build(row.cfg(1))
				send(old, 2)
				expectInFlight(1, "the second request queues on the first tree")
				build(row.cfg(2))
				expectInFlight(2, "the raised cap applies to the queued request at once")
			})

			It("counts requests admitted while uncapped after a reload adds a cap", func() {
				send(build(row.cfg(0)), 3)
				expectInFlight(3, "no cap yet")
				send(build(row.cfg(2)), 1)
				expectInFlight(3, "the new cap counts the requests already running")
			})
		})
	}

	It("keeps the old caps when a reload fails", func() {
		old := build(memberCap(1))
		send(old, 1)
		expectInFlight(1, "first tree is at its cap")

		bad := memberCap(5)
		bad.ModelPools = map[string][]pkg.ModelPoolMember{"x": {{Provider: "missing", Model: "m1"}}}
		_, err := factory.CreateRouterFromConfig(
			context.Background(), bad, isolatedRegistry(), slots,
		)
		Expect(err).To(HaveOccurred())

		send(old, 1)
		expectInFlight(1, "a rejected config must not change the cap in force")
	})

	It("holds the day cap across the night-to-day switch for members sharing a key", func() {
		setBerlinTime(5, 59)
		router := build(dayNight("key", "key", 2, 3))
		send(router, 3)
		expectInFlight(3, "night member is at its cap")
		setBerlinTime(6, 0)
		send(router, 1)
		expectInFlight(3, "the day member must count the night member's requests")
		finish <- struct{}{}
		finish <- struct{}{}
		expectStarted(4, "the day request runs once the shared count is below the day cap")
		expectInFlight(2, "the day request runs once the shared count is below the day cap")
	})

	It("keeps separate counts for members with different keys", func() {
		setBerlinTime(5, 59)
		router := build(dayNight("day-key", "night-key", 2, 3))
		send(router, 3)
		expectInFlight(3, "night member is at its cap")
		setBerlinTime(6, 0)
		send(router, 2)
		expectInFlight(5, "different keys have their own upstream limit")
	})

	It("keeps separate counts for members without a token", func() {
		setBerlinTime(5, 59)
		router := build(dayNight("", "", 2, 3))
		send(router, 3)
		expectInFlight(3, "night member is at its cap")
		setBerlinTime(6, 0)
		send(router, 2)
		expectInFlight(5, "passthrough members have no known shared key")
	})
})
