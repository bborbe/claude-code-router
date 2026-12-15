// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg/handler"
)

// ModelRouter provider-alias specs: a provider's own aliases are merged
// over the global aliases map (provider wins on the same key), and
// ignoreGlobalAliases drops the global map for that provider. The
// provider is selected first (key pin, else global alias + model globs),
// then the effective map rewrites the forwarded model name.
var _ = Describe("ModelRouter provider aliases", func() {
	var (
		recordedModel string
		recording     http.Handler
		other         = labelHandler("other")
		fallback      = labelHandler("fallback")
		routes        []handler.ModelRoute
		mux           http.Handler
		rec           *httptest.ResponseRecorder
	)

	BeforeEach(func() {
		recordedModel = ""
		recording = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			var body struct {
				Model string `json:"model"`
			}
			_ = json.Unmarshal(raw, &body)
			recordedModel = body.Model
			w.WriteHeader(http.StatusOK)
		})
		routes = []handler.ModelRoute{
			{Pattern: "claude-*", ProviderName: "anthropic-subscription", Handler: other},
			{
				Pattern:        "claude-*",
				ProviderName:   "anthropic-apikey",
				Handler:        recording,
				AllowedApiKeys: []string{"caller-key"},
			},
			{Pattern: "deepseek-*", ProviderName: "deepseek", Handler: recording},
			{Pattern: "qwen*", ProviderName: "ollama-local", Handler: recording},
		}
		rec = httptest.NewRecorder()
	})

	build := func(
		global map[string]string,
		providerAliases map[string]handler.ProviderAliasConfig,
	) {
		mux = handler.NewModelRouterWithProviderAliases(
			routes,
			"default-fallback",
			fallback,
			global,
			nil,
			providerAliases,
			alwaysSample,
			testMetrics,
			testDateTime,
		)
	}

	postWithKey := func(model, key string) *http.Request {
		req := httptest.NewRequest(
			http.MethodPost,
			"/v1/messages",
			strings.NewReader(`{"model":"`+model+`"}`),
		)
		if key != "" {
			req = req.WithContext(handler.ContextWithPresentedApiKey(req.Context(), key))
		}
		return req
	}

	It("provider alias overrides the global alias on the same key", func() {
		build(
			map[string]string{"claude-opus-5-5": "deepseek-v4-flash-max[1m]"},
			map[string]handler.ProviderAliasConfig{
				"anthropic-apikey": {
					Aliases: map[string]string{"claude-opus-5-5": "claude-opus-5-5-real"},
				},
			},
		)
		mux.ServeHTTP(rec, postWithKey("claude-opus-5-5", "caller-key"))
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(recordedModel).To(Equal("claude-opus-5-5-real"))
	})

	It("ignoreGlobalAliases drops the global map; provider aliases still apply", func() {
		build(
			map[string]string{"claude-opus-5-5": "deepseek-v4-flash-max[1m]"},
			map[string]handler.ProviderAliasConfig{
				"anthropic-apikey": {
					Aliases:             map[string]string{"opus": "claude-opus-5-5"},
					IgnoreGlobalAliases: true,
				},
			},
		)
		mux.ServeHTTP(rec, postWithKey("claude-opus-5-5", "caller-key"))
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(recordedModel).To(Equal("claude-opus-5-5"))

		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, postWithKey("opus", "caller-key"))
		Expect(recordedModel).To(Equal("claude-opus-5-5"))
	})

	It("ignoreGlobalAliases with no provider aliases forwards the model unchanged", func() {
		build(
			map[string]string{"claude-opus-5-5": "deepseek-v4-flash-max[1m]"},
			map[string]handler.ProviderAliasConfig{
				"anthropic-apikey": {IgnoreGlobalAliases: true},
			},
		)
		mux.ServeHTTP(rec, postWithKey("claude-opus-5-5", "caller-key"))
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(recordedModel).To(Equal("claude-opus-5-5"))
	})

	It(
		"merges provider aliases with global aliases: keys not overridden keep global targets",
		func() {
			build(
				map[string]string{
					"claude-opus-5-5": "deepseek-v4-flash-max[1m]",
					"opus":            "deepseek-v4-flash",
				},
				map[string]handler.ProviderAliasConfig{
					"anthropic-apikey": {
						Aliases: map[string]string{"opus": "claude-opus-5-5"},
					},
				},
			)
			// Not overridden by the provider: global target applies.
			mux.ServeHTTP(rec, postWithKey("claude-opus-5-5", "caller-key"))
			Expect(rec.Code).To(Equal(http.StatusOK))
			Expect(recordedModel).To(Equal("deepseek-v4-flash-max"))

			// Overridden by the provider: provider target wins.
			rec = httptest.NewRecorder()
			mux.ServeHTTP(rec, postWithKey("opus", "caller-key"))
			Expect(recordedModel).To(Equal("claude-opus-5-5"))
		},
	)

	It("keyless path is unchanged: global alias selects the provider and rewrites", func() {
		build(
			map[string]string{"qwen": "qwen3.6"},
			map[string]handler.ProviderAliasConfig{},
		)
		mux.ServeHTTP(rec, postWithKey("qwen", ""))
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(recordedModel).To(Equal("qwen3.6"))
	})

	It("keyless path: provider alias wins over global alias for the chosen provider", func() {
		build(
			map[string]string{"qwen": "qwen3.6"},
			map[string]handler.ProviderAliasConfig{
				"ollama-local": {Aliases: map[string]string{"qwen": "qwen3.6-custom"}},
			},
		)
		mux.ServeHTTP(rec, postWithKey("qwen", ""))
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(recordedModel).To(Equal("qwen3.6-custom"))
	})

	It("keyless path: global alias still routes claude-opus-5-5 to deepseek", func() {
		build(
			map[string]string{"claude-opus-5-5": "deepseek-v4-flash-max[1m]"},
			map[string]handler.ProviderAliasConfig{
				"anthropic-apikey": {IgnoreGlobalAliases: true},
			},
		)
		mux.ServeHTTP(rec, postWithKey("claude-opus-5-5", ""))
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(recordedModel).To(Equal("deepseek-v4-flash-max"))
	})
})
