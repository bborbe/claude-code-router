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
			nil,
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

	It("serves per-target rows for multi-target providers only and no secret fields", func() {
		clock := libtime.NewCurrentDateTime()
		clock.SetNow(libtime.DateTime(stdtime.Date(2026, 12, 15, 12, 0, 0, 0, stdtime.UTC)))
		tracker := handler.NewSlotLoadTracker(
			clock,
			map[string][]func() int{
				"multi":  {func() int { return 1 }, func() int { return 2 }},
				"single": {func() int { return 1 }},
			},
			map[string][]func() int{
				"multi":  {nil, nil},
				"single": {nil},
			},
			map[string]func() float64{
				"multi":  func() float64 { return 4 },
				"single": func() float64 { return 2 },
			},
			map[string][]handler.SlotTargetSpec{
				"multi":  {{Label: "day", Cap: 2}, {Label: "night", Cap: 2}},
				"single": {{Label: "", Cap: 2}},
			},
		)
		tracker.RecordTargetOutputTokens("multi", 1, 120)
		h := handler.NewSlotLoadJSONHandler(tracker)

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/slots", nil))

		Expect(rec.Code).To(Equal(http.StatusOK))
		var snapshot api.SlotLoadSnapshot
		Expect(json.Unmarshal(rec.Body.Bytes(), &snapshot)).To(Succeed())
		Expect(snapshot.Providers).To(HaveLen(2))
		var multi, single api.SlotProviderLoad
		for _, p := range snapshot.Providers {
			switch p.Provider {
			case "multi":
				multi = p
			case "single":
				single = p
			}
		}
		Expect(multi.Targets).To(HaveLen(2))
		Expect(multi.Targets[0].Index).To(Equal(0))
		Expect(multi.Targets[0].Label).To(Equal("day"))
		Expect(multi.Targets[0].Dispatched).To(Equal(1))
		Expect(multi.Targets[1].Label).To(Equal("night"))
		Expect(multi.Targets[1].Dispatched).To(Equal(2))
		Expect(single.Targets).To(BeEmpty())

		body := rec.Body.String()
		Expect(body).NotTo(ContainSubstring(`"token"`))
		Expect(body).NotTo(ContainSubstring(`"url"`))
	})
})

var _ = Describe("SlotLoadPageHandler", func() {
	dist := fstest.MapFS{
		"index.html":      &fstest.MapFile{Data: []byte(`<div id="root"></div>`)},
		"assets/app-1.js": &fstest.MapFile{Data: []byte(`console.log("slots")`)},
	}

	It("serves index.html at / and /index.html", func() {
		h := handler.NewSlotLoadPageHandler(dist)
		for _, path := range []string{"/", "/index.html"} {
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
		h.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, "/assets/app-1.js", nil))
		Expect(asset.Code).To(Equal(http.StatusOK))
		Expect(asset.Body.String()).To(ContainSubstring("console.log"))

		missing := httptest.NewRecorder()
		h.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/assets/nope.js", nil))
		Expect(missing.Code).To(Equal(http.StatusNotFound))
	})

	It("answers 503 when the frontend was not built", func() {
		h := handler.NewSlotLoadPageHandler(fstest.MapFS{})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		Expect(rec.Code).To(Equal(http.StatusServiceUnavailable))
	})
})
