// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing/fstest"
	stdtime "time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg/api"
	"github.com/bborbe/claude-code-router/pkg/handler"
)

var _ = Describe("SlotLoadJSONHandler", func() {
	It("serves the per-provider snapshot as JSON", func() {
		clock := libtime.NewCurrentDateTime()
		clock.SetNow(libtime.DateTime(stdtime.Date(2026, 12, 15, 12, 0, 0, 0, stdtime.UTC)))
		tracker := handler.NewSlotLoadTracker(
			clock,
			map[string][]func() int{"p": {func() int { return 1 }}},
			map[string][]func() int{"p": {func() int { return 0 }}},
			map[string]func() float64{"p": func() float64 { return 4 }},
		)
		h := handler.NewSlotLoadJSONHandler(tracker)

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/slots", nil))

		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(rec.Header().Get("Content-Type")).To(Equal("application/json"))
		var snapshot api.SlotLoadSnapshot
		Expect(json.Unmarshal(rec.Body.Bytes(), &snapshot)).To(Succeed())
		Expect(snapshot.Providers).To(HaveLen(1))
		Expect(snapshot.Providers[0].Provider).To(Equal("p"))
		Expect(snapshot.Providers[0].Dispatched).To(Equal(1))
		Expect(snapshot.Providers[0].Queued).To(Equal(0))
		Expect(snapshot.Providers[0].Limit).NotTo(BeNil())
		Expect(*snapshot.Providers[0].Limit).To(Equal(4.0))
		Expect(snapshot.Providers[0].Verdict).To(Equal(api.SlotVerdictTooLow))
	})
})

var _ = Describe("SlotLoadPageHandler", func() {
	dist := fstest.MapFS{
		"index.html":      &fstest.MapFile{Data: []byte(`<div id="root"></div>`)},
		"assets/app-1.js": &fstest.MapFile{Data: []byte(`console.log("slots")`)},
	}

	It("serves index.html at /slots and /slots/", func() {
		h := handler.NewSlotLoadPageHandler(dist)
		for _, path := range []string{"/slots", "/slots/", "/slots/index.html"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

			Expect(rec.Code).To(Equal(http.StatusOK))
			Expect(rec.Header().Get("Content-Type")).To(Equal("text/html; charset=utf-8"))
			Expect(rec.Body.String()).To(ContainSubstring(`<div id="root">`))
		}
	})

	It("serves a real asset and 404s an unknown path", func() {
		h := handler.NewSlotLoadPageHandler(dist)

		asset := httptest.NewRecorder()
		h.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, "/slots/assets/app-1.js", nil))
		Expect(asset.Code).To(Equal(http.StatusOK))
		Expect(asset.Body.String()).To(ContainSubstring("console.log"))

		missing := httptest.NewRecorder()
		h.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/slots/assets/nope.js", nil))
		Expect(missing.Code).To(Equal(http.StatusNotFound))
	})

	It("answers 503 when the frontend was not built", func() {
		h := handler.NewSlotLoadPageHandler(fstest.MapFS{})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/slots", nil))
		Expect(rec.Code).To(Equal(http.StatusServiceUnavailable))
	})
})
