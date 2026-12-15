// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing/fstest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/bborbe/claude-code-router/pkg"
	"github.com/bborbe/claude-code-router/pkg/api"
	"github.com/bborbe/claude-code-router/pkg/factory"
)

// The handler specs prove the tracker and its handlers in isolation; these
// specs drive the real CreateRouterFromConfig tree to pin the wiring: that
// GET /api/slots and GET /slots are mounted, that the snapshot reads the
// same member limiters as the exported gauges, and that requests through
// the router feed the rolling window.
var _ = Describe("CreateRouterFromConfig slot load wiring", func() {
	newMessagesRequest := func(model string) *http.Request {
		body := fmt.Sprintf(
			`{"model":%q,"max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`,
			model,
		)
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		return req
	}

	serveAsync := func(h http.Handler, req *http.Request) chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.ServeHTTP(httptest.NewRecorder(), req)
		}()
		return done
	}

	fetchSlots := func(h http.Handler) api.SlotLoadSnapshot {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/slots", nil))
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(rec.Header().Get("Content-Type")).To(Equal("application/json"))
		var snapshot api.SlotLoadSnapshot
		Expect(json.Unmarshal(rec.Body.Bytes(), &snapshot)).To(Succeed())
		return snapshot
	}

	It("serves /api/slots and /slots and reflects a live request", func() {
		srv := newBlockingUpstream()
		defer srv.close()

		cfg := &pkg.Config{
			Router: pkg.Router{DefaultProvider: "p"},
			Providers: map[string]pkg.Provider{
				"p": {
					Upstream:                 srv.srv.URL,
					Models:                   []string{"m*"},
					MaxConcurrentRequests:    1,
					MaxConcurrentWaitSeconds: 5,
				},
			},
		}
		router, err := factory.CreateRouterFromConfig(
			context.Background(),
			cfg,
			factory.WithMetricsRegisterer(prometheus.NewRegistry()),
			factory.WithFrontendFS(fstest.MapFS{
				"index.html": &fstest.MapFile{Data: []byte(`<div id="root"></div>`)},
			}),
		)
		Expect(err).NotTo(HaveOccurred())

		// At rest: the provider row exists with its configured limit.
		snapshot := fetchSlots(router)
		Expect(snapshot.Providers).To(HaveLen(1))
		Expect(snapshot.Providers[0].Provider).To(Equal("p"))
		Expect(snapshot.Providers[0].Dispatched).To(Equal(0))
		Expect(snapshot.Providers[0].Limit).NotTo(BeNil())
		Expect(*snapshot.Providers[0].Limit).To(Equal(1.0))

		// The page is served from the injected frontend FS.
		pageRec := httptest.NewRecorder()
		router.ServeHTTP(pageRec, httptest.NewRequest(http.MethodGet, "/slots", nil))
		Expect(pageRec.Code).To(Equal(http.StatusOK))
		Expect(pageRec.Header().Get("Content-Type")).To(Equal("text/html; charset=utf-8"))
		Expect(pageRec.Body.String()).To(ContainSubstring(`<div id="root">`))

		// One request holds the only slot.
		done := serveAsync(router, newMessagesRequest("m1"))
		Eventually(srv.inFlight, "1s", "10ms").Should(Equal(int32(1)))
		Eventually(func() int { return fetchSlots(router).Providers[0].Dispatched }, "1s", "10ms").
			Should(Equal(1))

		// Release: the slot frees and the request count lands in the window.
		srv.releaseAll()
		Eventually(done, "2s").Should(BeClosed())
		Eventually(func() int { return fetchSlots(router).Providers[0].Dispatched }, "2s", "10ms").
			Should(Equal(0))
		Eventually(func() int { return fetchSlots(router).Providers[0].Requests5m }, "2s", "10ms").
			Should(BeNumerically(">=", 1))
	})
})
