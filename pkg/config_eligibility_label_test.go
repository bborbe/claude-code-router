// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkg_test

import (
	stdtime "time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg"
)

var _ = Describe("Upstream.EligibilityLabel", func() {
	loc := stdtime.UTC
	timeOfDay := func(hour int) libtime.TimeOfDay {
		return libtime.TimeOfDay{Hour: hour, Location: loc}
	}
	days := func(weekdays ...libtime.Weekday) *pkg.Days {
		return &pkg.Days{Weekdays: libtime.Weekdays(weekdays)}
	}
	weekdays := []libtime.Weekday{
		libtime.Monday,
		libtime.Tuesday,
		libtime.Wednesday,
		libtime.Thursday,
		libtime.Friday,
	}

	It("returns empty for an always-eligible member", func() {
		Expect(pkg.Upstream{Upstream: "https://example.test/v1"}.EligibilityLabel()).To(BeEmpty())
	})

	It("labels a daytime weekday window as day", func() {
		upstream := pkg.Upstream{
			Days:   days(weekdays...),
			Window: &pkg.Window{From: timeOfDay(6), Until: timeOfDay(18)},
		}
		Expect(upstream.EligibilityLabel()).To(Equal("day"))
	})

	It("labels an overnight weekday window as night", func() {
		upstream := pkg.Upstream{
			Days:   days(weekdays...),
			Window: &pkg.Window{From: timeOfDay(18), Until: timeOfDay(6)},
		}
		Expect(upstream.EligibilityLabel()).To(Equal("night"))
	})

	It("labels a Saturday/Sunday-only member as weekend", func() {
		upstream := pkg.Upstream{Days: days(libtime.Saturday, libtime.Sunday)}
		Expect(upstream.EligibilityLabel()).To(Equal("weekend"))
	})

	It("labels a Monday-Friday-only member as weekday", func() {
		upstream := pkg.Upstream{Days: days(weekdays...)}
		Expect(upstream.EligibilityLabel()).To(Equal("weekday"))
	})

	It("falls back to the weekday list for a mixed weekday/weekend set", func() {
		upstream := pkg.Upstream{Days: days(libtime.Monday, libtime.Saturday)}
		Expect(upstream.EligibilityLabel()).To(Equal("mon,sat"))
	})

	It("labels a window-only member by day or night", func() {
		day := pkg.Upstream{Window: &pkg.Window{From: timeOfDay(8), Until: timeOfDay(20)}}
		Expect(day.EligibilityLabel()).To(Equal("day"))
		night := pkg.Upstream{Window: &pkg.Window{From: timeOfDay(20), Until: timeOfDay(8)}}
		Expect(night.EligibilityLabel()).To(Equal("night"))
	})

	It("never includes the upstream URL or token", func() {
		upstream := pkg.Upstream{
			Upstream: "https://secret.example.test/v1?key=SECRET",
			Token:    "SECRET-TOKEN",
			Days:     days(libtime.Saturday, libtime.Sunday),
		}
		label := upstream.EligibilityLabel()
		Expect(label).To(Equal("weekend"))
		Expect(label).NotTo(ContainSubstring("SECRET"))
		Expect(label).NotTo(ContainSubstring("secret.example.test"))
	})
})
