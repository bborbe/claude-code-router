// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"context"
	"flag"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	liblog "github.com/bborbe/log"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg/handler"
)

var _ = Describe("Request log sampling", func() {
	BeforeEach(func() {
		_ = flag.Set("logtostderr", "true")
	})
	AfterEach(func() {
		_ = flag.Set("v", "0")
	})

	It(
		"emits no route detail line at V(2), one per 10s window at V(3) and every line at V(4)",
		func() {
			// A fresh sampler per verbosity level: the model router consults its
			// sampler on every request for the [req] line, so a sampler shared
			// across levels would have its 10s tick consumed during the V(2) phase.
			newMux := func() http.Handler {
				return handler.NewModelRouter(
					[]handler.ModelRoute{
						{
							Pattern:      "claude-*",
							ProviderName: "anthropic-subscription",
							Handler:      labelHandler("anthropic"),
						},
					},
					"default-fallback",
					labelHandler("fallback"),
					nil,
					liblog.SamplerList{
						liblog.NewSampleTime(10 * time.Second),
						liblog.NewSamplerGlogLevel(4),
					},
					testMetrics,
					testDateTime,
				)
			}
			post := func() *http.Request {
				return httptest.NewRequest(
					http.MethodPost,
					"/v1/messages",
					strings.NewReader(`{"model":"claude-opus-4-7"}`),
				)
			}
			fire := func(mux http.Handler) string {
				return captureStderr(func() {
					for i := 0; i < 5; i++ {
						rec := httptest.NewRecorder()
						mux.ServeHTTP(rec, post())
						Expect(rec.Code).To(Equal(http.StatusOK))
					}
				})
			}

			Expect(flag.Set("v", "2")).To(Succeed())
			Expect(strings.Count(fire(newMux()), "[route]")).To(Equal(0))

			Expect(flag.Set("v", "3")).To(Succeed())
			Expect(strings.Count(fire(newMux()), "[route]")).To(Equal(1))

			Expect(flag.Set("v", "4")).To(Succeed())
			Expect(strings.Count(fire(newMux()), "[route]")).To(Equal(5))
		},
	)

	It(
		"emits no upstream pool route line at V(2), samples at V(3) and logs every line at V(4)",
		func() {
			pool := handler.NewUpstreamPoolHandler(
				context.Background(),
				[]handler.UpstreamMember{
					{Upstream: "https://only", Handler: labelHandler("only"), Weight: 1},
				},
			)
			request := func() *http.Request {
				return httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			}

			Expect(flag.Set("v", "2")).To(Succeed())
			out := captureStderr(func() {
				for i := 0; i < 5; i++ {
					rec := httptest.NewRecorder()
					pool.ServeHTTP(rec, request())
				}
			})
			Expect(strings.Count(out, "[route] session=")).To(Equal(0))

			Expect(flag.Set("v", "3")).To(Succeed())
			out = captureStderr(func() {
				for i := 0; i < 5; i++ {
					rec := httptest.NewRecorder()
					pool.ServeHTTP(rec, request())
				}
			})
			Expect(strings.Count(out, "[route] session=")).To(Equal(1))

			Expect(flag.Set("v", "4")).To(Succeed())
			out = captureStderr(func() {
				for i := 0; i < 5; i++ {
					rec := httptest.NewRecorder()
					pool.ServeHTTP(rec, request())
				}
			})
			Expect(strings.Count(out, "[route] session=")).To(Equal(5))
		},
	)
})
