// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"flag"
	"net/http"
	"net/http/httptest"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/bborbe/claude-code-router/pkg/handler"
)

// ModelRouter key routing specs: a presented x-api-key (from the auth
// middleware's context seam) that a provider's `allowedApiKeys` claims
// pins the dispatch to that provider, overriding model-glob selection.
// They share the package-level alwaysSample / testMetrics / testDateTime /
// labelHandler / captureStderr helpers from model-router_test.go and live
// in their own file to keep that suite under the 2000-line limit.
var _ = Describe("ModelRouter key routing", func() {
	var (
		seibertVllm        = labelHandler("seibert-vllm")
		seibertDarkFactory = labelHandler("seibert-dark-factory")
		fallback           = labelHandler("fallback")
		routes             []handler.ModelRoute
		mux                http.Handler
		rec                *httptest.ResponseRecorder
	)

	BeforeEach(func() {
		// Two providers share one glob; only the SECOND claims a key, so the
		// specs can prove the key overrides declaration order (AC 3) and that
		// keyless requests keep glob selection (declaration order is a fixed
		// slice here, unlike the factory's map iteration).
		routes = []handler.ModelRoute{
			{Pattern: "deepseek-*", ProviderName: "seibert-vllm", Handler: seibertVllm},
			{
				Pattern:        "deepseek-*",
				ProviderName:   "seibert-dark-factory",
				Handler:        seibertDarkFactory,
				AllowedApiKeys: []string{"dark-factory-key"},
			},
		}
		mux = handler.NewModelRouter(
			routes,
			"default-fallback",
			fallback,
			nil,
			alwaysSample,
			testMetrics,
			testDateTime,
		)
		rec = httptest.NewRecorder()
	})

	post := func(body string) *http.Request {
		return httptest.NewRequest(
			http.MethodPost,
			"/v1/messages",
			strings.NewReader(body),
		)
	}

	// postWithKey builds a request like post, but injects the presented
	// x-api-key into the request context via the prompt-2 seam — the auth
	// middleware is not run in these unit tests.
	postWithKey := func(body, key string) *http.Request {
		req := post(body)
		if key != "" {
			req = req.WithContext(handler.ContextWithPresentedApiKey(req.Context(), key))
		}
		return req
	}

	It(
		"AC 3: a claimed key wins over the model glob that would have selected the first provider",
		func() {
			// `deepseek-*` matches both seibert-vllm (declared first) and
			// seibert-dark-factory (declared second). The key is claimed only
			// by the second provider, so the key must override declaration
			// order — proving the key branch fires before the glob walk.
			mux.ServeHTTP(rec, postWithKey(`{"model":"deepseek-v4-pro"}`, "dark-factory-key"))
			Expect(rec.Body.String()).To(Equal("seibert-dark-factory"))
		},
	)

	It(
		"key pin does not claim a model its provider does not serve — falls through to the glob walk",
		func() {
			// claude-opus-4-7 globs to anthropic-subscription; the key's
			// provider (seibert-dark-factory, models deepseek-*) does not serve
			// claude-*, so the pin is skipped and the glob walk routes the
			// request to anthropic-subscription.
			routes = append(routes, handler.ModelRoute{
				Pattern:      "claude-*",
				ProviderName: "anthropic-subscription",
				Handler:      labelHandler("anthropic"),
			})
			mux = handler.NewModelRouter(
				routes,
				"default-fallback",
				fallback,
				nil,
				alwaysSample,
				testMetrics,
				testDateTime,
			)
			mux.ServeHTTP(rec, postWithKey(`{"model":"claude-opus-4-7"}`, "dark-factory-key"))
			Expect(rec.Body.String()).To(Equal("anthropic"))
		},
	)

	It("key pin applies when a global alias resolves into the pinned provider's glob", func() {
		// claude-fable-5-2 aliases to deepseek-v4-pro, which matches the
		// key-holding provider's deepseek-* glob, so the pin still wins over
		// the anthropic-subscription claude-* route.
		routes = append(routes, handler.ModelRoute{
			Pattern:      "claude-*",
			ProviderName: "anthropic-subscription",
			Handler:      labelHandler("anthropic"),
		})
		mux = handler.NewModelRouter(
			routes,
			"default-fallback",
			fallback,
			map[string]string{"claude-fable-5-2": "deepseek-v4-pro"},
			alwaysSample,
			testMetrics,
			testDateTime,
		)
		mux.ServeHTTP(rec, postWithKey(`{"model":"claude-fable-5-2"}`, "dark-factory-key"))
		Expect(rec.Body.String()).To(Equal("seibert-dark-factory"))
	})

	It("key pin applies when the pinned provider's own aliases rewrite the model", func() {
		// The provider's models glob (anthropic-real-*) does not match
		// claude-opus-5-5, but its provider-level alias key does, so the pin
		// claims the request ahead of the anthropic-subscription route.
		routes = append(routes,
			handler.ModelRoute{
				Pattern:      "claude-*",
				ProviderName: "anthropic-subscription",
				Handler:      labelHandler("anthropic"),
			},
			handler.ModelRoute{
				Pattern:        "anthropic-real-*",
				ProviderName:   "anthropic-apikey",
				Handler:        labelHandler("anthropic-apikey"),
				AllowedApiKeys: []string{"apikey-caller"},
			},
		)
		mux = handler.NewModelRouterWithProviderAliases(
			routes,
			"default-fallback",
			fallback,
			nil,
			nil,
			map[string]handler.ProviderAliasConfig{
				"anthropic-apikey": {
					Aliases: map[string]string{"claude-opus-5-5": "anthropic-real-opus"},
				},
			},
			alwaysSample,
			testMetrics,
			testDateTime,
		)
		mux.ServeHTTP(rec, postWithKey(`{"model":"claude-opus-5-5"}`, "apikey-caller"))
		Expect(rec.Body.String()).To(Equal("anthropic-apikey"))
	})

	It("AC 4: a valid-but-unclaimed key routes by glob exactly like the keyless case", func() {
		// registry-only-key is present in the auth registry but claimed by
		// no provider, so it must not pin routing — deepseek-v4-pro globs
		// to the first provider, seibert-vllm.
		mux.ServeHTTP(rec, postWithKey(`{"model":"deepseek-v4-pro"}`, "registry-only-key"))
		Expect(rec.Body.String()).To(Equal("seibert-vllm"))
	})

	It("AC 5: a keyless request routes by glob unchanged and logs no key-matched line", func() {
		_ = flag.Set("logtostderr", "true")
		_ = flag.Set("v", "2")
		out := captureStderr(func() {
			mux.ServeHTTP(rec, post(`{"model":"deepseek-v4-pro"}`))
		})
		Expect(rec.Body.String()).To(Equal("seibert-vllm"))
		// No key-routing branch fired.
		Expect(out).NotTo(ContainSubstring("[route] key matched"))
		// The [req] line still names the glob-selected provider.
		Expect(out).To(MatchRegexp(
			`\[req\] POST /v1/messages model=deepseek-v4-pro provider=seibert-vllm/- status=200 latency=`,
		))
	})

	It("routes by glob when no provider claims any key, even with a key in context", func() {
		noKeyRoutes := []handler.ModelRoute{
			{Pattern: "deepseek-*", ProviderName: "seibert-vllm", Handler: seibertVllm},
		}
		mux = handler.NewModelRouter(
			noKeyRoutes,
			"default-fallback",
			fallback,
			nil,
			alwaysSample,
			testMetrics,
			testDateTime,
		)
		// A presented key is ignored when nothing claims it.
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, postWithKey(`{"model":"deepseek-v4-pro"}`, "dark-factory-key"))
		Expect(rec.Body.String()).To(Equal("seibert-vllm"))
		// The keyless request is byte-for-byte unchanged.
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, post(`{"model":"deepseek-v4-pro"}`))
		Expect(rec.Body.String()).To(Equal("seibert-vllm"))
	})

	It(
		"key match still emits the ccrouter_requests_total observation with the key-selected provider label",
		func() {
			m := handler.NewMetrics(nil, testDateTime)
			mux = handler.NewModelRouter(
				routes,
				"default-fallback",
				fallback,
				nil,
				alwaysSample,
				m,
				testDateTime,
			)
			rec = httptest.NewRecorder()
			mux.ServeHTTP(rec, postWithKey(`{"model":"deepseek-v4-pro"}`, "dark-factory-key"))
			Expect(rec.Body.String()).To(Equal("seibert-dark-factory"))
			// The metric label is the KEY-selected provider, not the
			// glob-selected one — the model label itself is unchanged.
			Expect(
				testutil.ToFloat64(
					m.RequestsTotal.WithLabelValues(
						"seibert-dark-factory",
						"deepseek-v4-pro",
						"2xx",
					),
				),
			).To(Equal(float64(1)))
		},
	)
})
