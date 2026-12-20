// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	stdtime "time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg/handler"
)

// Spec 016: the [req] V1 line carries the serving upstream-pool member's
// zero-based index on the provider value (provider=<name>/<index>), in
// both the alias and non-alias variants, with /0 always emitted. Kept in
// its own file because model-router_test.go is at the revive
// file-length-limit; the shared harness helpers (labelHandler,
// captureStderr, alwaysSample, testMetrics, testDateTime) live in
// model-router_test.go in this package.
var _ = Describe("ModelRouter upstream pool member index in [req] line", func() {
	var (
		fallback = labelHandler("fallback")
		mux      http.Handler
		rec      *httptest.ResponseRecorder
	)

	BeforeEach(func() {
		_ = flag.Set("logtostderr", "true")
		_ = flag.Set("v", "3")
		rec = httptest.NewRecorder()
	})

	post := func(body string) *http.Request {
		return httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	}
	Context("upstream pool member index in [req] line", func() {
		BeforeEach(func() {
			_ = flag.Set("logtostderr", "true")
			_ = flag.Set("v", "3")
		})

		// poolRoutes builds a ModelRoute whose handler is a REAL
		// upstream pool handler over members, matching deepseek-*.
		// Dispatching through a real NewUpstreamPoolHandler is what
		// exercises the pool handler's own index-publish path (AC 3).
		poolRoutes := func(members []handler.UpstreamMember) []handler.ModelRoute {
			return []handler.ModelRoute{
				{
					Pattern:      "deepseek-*",
					ProviderName: "seibert-pool",
					Handler: handler.NewUpstreamPoolHandlerWithSampler(
						context.Background(),
						members,
						alwaysSample,
					),
				},
			}
		}

		// postWithSession injects a session id into the request via the
		// session-middleware seam, so the upstream pool pins by it.
		postWithSession := func(body, sessionID string) *http.Request {
			req := post(body)
			return req.WithContext(handler.ContextWithSessionID(req.Context(), sessionID))
		}

		It(
			"AC 1: multi-member pool logs provider=<name>/<index> for the serving member (keyless)",
			func() {
				// Member 0 loaded, member 1 idle: least-loaded picks member
				// 1 deterministically -> /1.
				a := labelHandler("a")
				b := labelHandler("b")
				members := []handler.UpstreamMember{
					{
						Upstream: "https://pool-a",
						Handler:  a,
						Weight:   1,
						InFlight: func() int { return 1 },
					},
					{
						Upstream: "https://pool-b",
						Handler:  b,
						Weight:   1,
						InFlight: func() int { return 0 },
					},
				}
				mux = handler.NewModelRouter(
					poolRoutes(members),
					"default-fallback",
					fallback,
					nil,
					alwaysSample,
					testMetrics,
					testDateTime,
				)
				out := captureStderr(func() {
					mux.ServeHTTP(rec, post(`{"model":"deepseek-v4-flash"}`))
				})
				Expect(rec.Body.String()).To(Equal("b"))
				// /1 = the serving member, correlated with the [route]
				// upstream= line naming that same member.
				Expect(out).To(MatchRegexp(
					`\[req\] POST /v1/messages model=deepseek-v4-flash provider=seibert-pool/1 status=200`,
				))
				Expect(out).To(ContainSubstring("[route] session= upstream=https://pool-b"))
			},
		)

		It("AC 2: alias variant logs provider=<name>/<index>", func() {
			a := labelHandler("a")
			b := labelHandler("b")
			members := []handler.UpstreamMember{
				{
					Upstream: "https://pool-a",
					Handler:  a,
					Weight:   1,
					InFlight: func() int { return 1 },
				},
				{
					Upstream: "https://pool-b",
					Handler:  b,
					Weight:   1,
					InFlight: func() int { return 0 },
				},
			}
			aliases := map[string]string{"ds": "deepseek-v4-flash"}
			mux = handler.NewModelRouter(
				poolRoutes(members),
				"default-fallback",
				fallback,
				aliases,
				alwaysSample,
				testMetrics,
				testDateTime,
			)
			out := captureStderr(func() {
				mux.ServeHTTP(rec, post(`{"model":"ds"}`))
			})
			Expect(rec.Body.String()).To(Equal("b"))
			Expect(out).To(MatchRegexp(
				`\[req\] POST /v1/messages model=ds alias=deepseek-v4-flash provider=seibert-pool/1 status=200`,
			))
		})

		It("AC 3: a real one-entry pool logs provider=<name>/0", func() {
			only := labelHandler("only")
			members := []handler.UpstreamMember{
				{Upstream: "https://only", Handler: only, Weight: 1},
			}
			mux = handler.NewModelRouter(
				poolRoutes(members),
				"default-fallback",
				fallback,
				nil,
				alwaysSample,
				testMetrics,
				testDateTime,
			)
			out := captureStderr(func() {
				mux.ServeHTTP(rec, post(`{"model":"deepseek-v4-flash"}`))
			})
			Expect(rec.Body.String()).To(Equal("only"))
			Expect(out).To(MatchRegexp(
				`\[req\] POST /v1/messages model=deepseek-v4-flash provider=seibert-pool/0 status=200`,
			))
		})

		It(
			"AC 4: a pinned session reports the member the ring hash selected (non-zero index)",
			func() {
				a := labelHandler("a")
				b := labelHandler("b")
				members := []handler.UpstreamMember{
					{Upstream: "https://pool-a", Handler: a, Weight: 1},
					{Upstream: "https://pool-b", Handler: b, Weight: 1},
				}
				mux = handler.NewModelRouter(
					poolRoutes(members),
					"default-fallback",
					fallback,
					nil,
					alwaysSample,
					testMetrics,
					testDateTime,
				)
				// Probe for a session id the ring hash pins to member 1
				// (index 1), so the assertion defeats a hardcoded /0 fake.
				pinned := ""
				for i := 0; i < 100 && pinned == ""; i++ {
					rec = httptest.NewRecorder()
					id := fmt.Sprintf("pinned-%d", i)
					mux.ServeHTTP(rec, postWithSession(`{"model":"deepseek-v4-flash"}`, id))
					if rec.Body.String() == "b" {
						pinned = id
					}
				}
				Expect(pinned).NotTo(BeEmpty(), "expected a session id pinned to member 1")

				rec = httptest.NewRecorder()
				out := captureStderr(func() {
					mux.ServeHTTP(rec, postWithSession(`{"model":"deepseek-v4-flash"}`, pinned))
				})
				Expect(rec.Body.String()).To(Equal("b"))
				Expect(out).To(MatchRegexp(
					`\[req\] POST /v1/messages model=deepseek-v4-flash provider=seibert-pool/1 status=200`,
				))
				Expect(
					out,
				).To(ContainSubstring("[route] session=" + pinned + " upstream=https://pool-b"))
			},
		)

		It(
			"AC 4 (nested): a model-pool dispatch logs the upstream-pool index, never the model-pool index",
			func() {
				a := labelHandler("a")
				b := labelHandler("b")
				upstream := handler.NewUpstreamPoolHandlerWithSampler(
					context.Background(),
					[]handler.UpstreamMember{
						{
							Upstream: "https://pool-a",
							Handler:  a,
							Weight:   1,
							InFlight: func() int { return 1 },
						},
						{
							Upstream: "https://pool-b",
							Handler:  b,
							Weight:   1,
							InFlight: func() int { return 0 },
						},
					},
					alwaysSample,
				)
				pool := handler.NewModelPool(context.Background(), []handler.ModelPoolMember{
					{
						Provider: "seibert-pool",
						Model:    "deepseek-v4-flash",
						Weight:   1,
						Handler:  upstream,
						InFlight: func() int { return 0 },
					},
				})
				mux = handler.NewModelRouterWithPools(
					[]handler.ModelRoute{
						{Pattern: "deepseek-*", ProviderName: "seibert-pool", Handler: upstream},
					},
					"default-fallback",
					fallback,
					nil,
					map[string]*handler.ModelPool{"coding": pool},
					alwaysSample,
					testMetrics,
					testDateTime,
				)
				out := captureStderr(func() {
					mux.ServeHTTP(rec, post(`{"model":"coding"}`))
				})
				Expect(rec.Body.String()).To(Equal("b"))
				// The model pool resolves "coding" to its single member
				// (model-pool index 0), but the logged index is the
				// upstream-pool member index (1) — never the model-pool index.
				Expect(out).To(MatchRegexp(
					`\[req\] POST /v1/messages model=coding provider=seibert-pool/1 status=200`,
				))
			},
		)

		It("AC 5: [req] line gains only the /N suffix — no upstream= key, no URL", func() {
			only := labelHandler("only")
			members := []handler.UpstreamMember{
				{Upstream: "https://only", Handler: only, Weight: 1},
			}
			mux = handler.NewModelRouter(
				poolRoutes(members),
				"default-fallback",
				fallback,
				nil,
				alwaysSample,
				testMetrics,
				testDateTime,
			)
			out := captureStderr(func() {
				mux.ServeHTTP(rec, post(`{"model":"deepseek-v4-flash"}`))
			})
			reqLine := regexp.MustCompile(`(?m)\[req\][^\n]*`).FindString(out)
			Expect(reqLine).To(MatchRegexp(
				`^\[req\] [^ ]+ [^ ]+ model=[^ ]+ provider=[^ ]+/[0-9]+ status=[0-9]+ latency=[^ ]+ in=[^ ]+ out=[^ ]+$`,
			))
			Expect(reqLine).NotTo(ContainSubstring("upstream="))
			Expect(reqLine).NotTo(ContainSubstring("http://"))
		})

		It("attributes output tokens to the serving upstream member in the slot-load view", func() {
			clock := libtime.NewCurrentDateTime()
			clock.SetNow(
				libtime.DateTime(stdtime.Date(2026, 12, 15, 12, 0, 0, 0, stdtime.UTC)),
			)
			tracker := handler.NewSlotLoadTracker(
				clock,
				map[string][]func() int{
					"seibert-pool": {func() int { return 1 }, func() int { return 0 }},
				},
				map[string][]func() int{"seibert-pool": {nil, nil}},
				map[string]func() float64{"seibert-pool": func() float64 { return 2 }},
				map[string][]handler.SlotTargetSpec{
					"seibert-pool": {{Cap: 1}, {Cap: 1}},
				},
			)
			metrics := handler.NewMetrics(nil, clock)
			metrics.SetSlotLoad(tracker)
			usageHandler := func() http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(
						`{"id":"msg_01","usage":{"input_tokens":1,"output_tokens":100}}`,
					))
				})
			}
			loadA, loadB := 1, 0
			members := []handler.UpstreamMember{
				{
					Upstream: "https://pool-a",
					Handler:  usageHandler(),
					Weight:   1,
					InFlight: func() int { return loadA },
				},
				{
					Upstream: "https://pool-b",
					Handler:  usageHandler(),
					Weight:   1,
					InFlight: func() int { return loadB },
				},
			}
			mux = handler.NewModelRouter(
				poolRoutes(members),
				"default-fallback",
				fallback,
				nil,
				alwaysSample,
				metrics,
				clock,
			)
			// First request: member 0 is loaded, so least-loaded picks member 1.
			mux.ServeHTTP(rec, post(`{"model":"deepseek-v4-flash"}`))
			Expect(rec.Body.String()).To(ContainSubstring("output_tokens"))
			// Second request: member 1 is loaded now, so least-loaded picks member 0.
			loadA, loadB = 0, 1
			rec = httptest.NewRecorder()
			mux.ServeHTTP(rec, post(`{"model":"deepseek-v4-flash"}`))
			Expect(rec.Body.String()).To(ContainSubstring("output_tokens"))

			clock.SetNow(
				libtime.DateTime(stdtime.Date(2026, 12, 15, 12, 1, 0, 0, stdtime.UTC)),
			)
			snapshot := tracker.Snapshot()
			Expect(snapshot.Providers).To(HaveLen(1))
			load := snapshot.Providers[0]
			Expect(load.Targets).To(HaveLen(2))
			Expect(load.Targets[0].OutputTokensPerSecond).To(
				BeNumerically("~", 100.0/60.0, 1e-9),
			)
			Expect(load.Targets[1].OutputTokensPerSecond).To(
				BeNumerically("~", 100.0/60.0, 1e-9),
			)
			Expect(load.OutputTokensPerSecond).To(BeNumerically("~", 200.0/60.0, 1e-9))
		})
	})
})
