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

	It("emits one route detail line per 10s window at V(2) and every line at V(4)", func() {
		sampler := liblog.SamplerList{
			liblog.NewSampleTime(10 * time.Second),
			liblog.NewSamplerGlogLevel(4),
		}
		mux := handler.NewModelRouter(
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
			sampler,
			testMetrics,
			testDateTime,
		)
		post := func() *http.Request {
			return httptest.NewRequest(
				http.MethodPost,
				"/v1/messages",
				strings.NewReader(`{"model":"claude-opus-4-7"}`),
			)
		}

		Expect(flag.Set("v", "2")).To(Succeed())
		out := captureStderr(func() {
			for i := 0; i < 5; i++ {
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, post())
				Expect(rec.Code).To(Equal(http.StatusOK))
			}
		})
		Expect(strings.Count(out, "[route]")).To(Equal(1))

		Expect(flag.Set("v", "4")).To(Succeed())
		out = captureStderr(func() {
			for i := 0; i < 5; i++ {
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, post())
				Expect(rec.Code).To(Equal(http.StatusOK))
			}
		})
		Expect(strings.Count(out, "[route]")).To(Equal(5))
	})

	It("samples the upstream pool route line at V(2) and logs every line at V(4)", func() {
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
		Expect(strings.Count(out, "[route] session=")).To(Equal(1))

		Expect(flag.Set("v", "4")).To(Succeed())
		out = captureStderr(func() {
			for i := 0; i < 5; i++ {
				rec := httptest.NewRecorder()
				pool.ServeHTTP(rec, request())
			}
		})
		Expect(strings.Count(out, "[route] session=")).To(Equal(5))
	})
})
