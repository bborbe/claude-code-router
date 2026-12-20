// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	stdtime "time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/bborbe/claude-code-router/pkg/api"
	"github.com/bborbe/claude-code-router/pkg/handler"
)

var _ = Describe("ComputeSlotVerdict", func() {
	// A well-loaded capped provider with no queue signals: the base every
	// boundary case perturbs one field of.
	base := func() handler.SlotVerdictInput {
		return handler.SlotVerdictInput{
			Dispatched:            9,
			Limit:                 10,
			Queued:                0,
			QueueWaitP95Seconds:   0,
			QueueWaitObservations: 0,
			Rejected5m:            0,
			Requests5m:            100,
			OutputTokensPerSecond: 1900,
		}
	}

	It("is good at 90% utilization with no queue signal", func() {
		Expect(handler.ComputeSlotVerdict(base())).To(Equal(api.SlotVerdictGood))
	})

	It("is too low below 90% utilization with no queue signal", func() {
		in := base()
		in.Dispatched = 5
		Expect(handler.ComputeSlotVerdict(in)).To(Equal(api.SlotVerdictTooLow))
	})

	It("is too high when queue-wait p95 is above 2 s", func() {
		in := base()
		in.QueueWaitP95Seconds = 2.5
		in.QueueWaitObservations = 3
		Expect(handler.ComputeSlotVerdict(in)).To(Equal(api.SlotVerdictTooHigh))
	})

	It("is not too high when queue-wait p95 is exactly 2 s", func() {
		in := base()
		in.QueueWaitP95Seconds = 2.0
		in.QueueWaitObservations = 3
		Expect(handler.ComputeSlotVerdict(in)).To(Equal(api.SlotVerdictGood))
	})

	It("is too high when the 429 rate is at least 0.5%", func() {
		in := base()
		in.Rejected5m = 6
		in.Requests5m = 1000
		Expect(handler.ComputeSlotVerdict(in)).To(Equal(api.SlotVerdictTooHigh))
	})

	It("is too high when tok/s is below 80% of the plateau while queued", func() {
		in := base()
		in.Queued = 2
		in.OutputTokensPerSecond = 1200
		Expect(handler.ComputeSlotVerdict(in)).To(Equal(api.SlotVerdictTooHigh))
	})

	It("is good when tok/s is below 80% of the plateau but nothing is queued", func() {
		in := base()
		in.OutputTokensPerSecond = 1200
		Expect(handler.ComputeSlotVerdict(in)).To(Equal(api.SlotVerdictGood))
	})

	It("is never too low for an uncapped provider", func() {
		in := base()
		in.Dispatched = 0
		in.Limit = math.Inf(1)
		Expect(handler.ComputeSlotVerdict(in)).To(Equal(api.SlotVerdictGood))
	})
})

var _ = Describe("SlotLoadTracker", func() {
	var (
		clock      libtime.CurrentDateTime
		dispatched map[string][]func() int
		queued     map[string][]func() int
		limits     map[string]func() float64
		tracker    *handler.SlotLoadTracker
	)

	BeforeEach(func() {
		clock = libtime.NewCurrentDateTime()
		clock.SetNow(libtime.DateTime(stdtime.Date(2026, 12, 15, 12, 0, 0, 0, stdtime.UTC)))
		dispatched = map[string][]func() int{"p": {func() int { return 9 }}}
		queued = map[string][]func() int{"p": {func() int { return 0 }}}
		limits = map[string]func() float64{"p": func() float64 { return 10 }}
		tracker = handler.NewSlotLoadTracker(clock, dispatched, queued, limits, nil)
	})

	It("reports the live closures and the window observations", func() {
		for i := 0; i < 400; i++ {
			tracker.RecordRequest("p")
		}
		tracker.RecordRejection("p")
		tracker.RecordOutputTokens("p", 30000)
		// 240 s later: the recorded bucket is still inside the 300 s window
		// and the covered window is 240 s, so 30000 tokens reads 125 tok/s.
		clock.SetNow(
			libtime.DateTime(stdtime.Date(2026, 12, 15, 12, 4, 0, 0, stdtime.UTC)),
		)

		snapshot := tracker.Snapshot()
		Expect(snapshot.WindowSeconds).To(Equal(handler.SlotLoadWindowSeconds))
		Expect(snapshot.Providers).To(HaveLen(1))
		load := snapshot.Providers[0]
		Expect(load.Provider).To(Equal("p"))
		Expect(load.Dispatched).To(Equal(9))
		Expect(load.Limit).NotTo(BeNil())
		Expect(*load.Limit).To(Equal(10.0))
		Expect(load.Queued).To(Equal(0))
		Expect(load.Requests5m).To(Equal(400))
		Expect(load.Rejected5m).To(Equal(1))
		Expect(load.RejectionRate).To(BeNumerically("~", 0.0025, 1e-9))
		Expect(load.OutputTokensPerSecond).To(BeNumerically("~", 125, 1e-9))
		Expect(load.Verdict).To(Equal(api.SlotVerdictGood))
	})

	It("reports null limit and utilization for an uncapped provider", func() {
		limits["p"] = func() float64 { return math.Inf(1) }
		load := tracker.Snapshot().Providers[0]
		Expect(load.Limit).To(BeNil())
		Expect(load.Utilization).To(BeNil())
		Expect(load.Verdict).To(Equal(api.SlotVerdictGood))
	})

	It("drops observations older than the rolling window", func() {
		tracker.RecordRequest("p")
		tracker.RecordOutputTokens("p", 1000)
		clock.SetNow(
			libtime.DateTime(stdtime.Date(2026, 12, 15, 12, 5, 1, 0, stdtime.UTC)),
		)
		load := tracker.Snapshot().Providers[0]
		Expect(load.Requests5m).To(Equal(0))
		Expect(load.OutputTokensPerSecond).To(Equal(0.0))
	})

	It("computes the queue-wait p95 from the histogram buckets", func() {
		tracker.RecordQueueWait("p", 0.2)
		tracker.RecordQueueWait("p", 0.2)
		tracker.RecordQueueWait("p", 0.2)
		tracker.RecordQueueWait("p", 2.0)
		load := tracker.Snapshot().Providers[0]
		// rank = 0.95 * 4 = 3.8; the 4th observation is in the (1, 2.5] bucket,
		// so the interpolated value is 1 + (2.5-1)*(3.8-3)/1 = 2.2.
		Expect(load.QueueWaitP95Seconds).To(BeNumerically("~", 2.2, 1e-9))
		Expect(load.Verdict).To(Equal(api.SlotVerdictTooHigh))
	})

	It("records queue waits through the combined observer into both sinks", func() {
		registry := prometheus.NewRegistry()
		histogram := prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "ccrouter_queue_wait_seconds",
				Buckets: handler.QueueWaitBucketsSeconds,
			},
			[]string{"provider"},
		)
		Expect(registry.Register(histogram)).To(Succeed())
		observer := handler.NewQueueWaitObserver(histogram, tracker)
		observer.WithLabelValues("p").Observe(0.3)

		families, err := registry.Gather()
		Expect(err).To(BeNil())
		Expect(families).To(HaveLen(1))
		Expect(families[0].GetMetric()[0].GetHistogram().GetSampleCount()).To(Equal(uint64(1)))
		Expect(tracker.Snapshot().Providers[0].QueueWaitP95Seconds).To(BeNumerically(">", 0))
	})
})

var _ = Describe("SlotLoadTracker per-target breakdown", func() {
	var (
		clock   libtime.CurrentDateTime
		tracker *handler.SlotLoadTracker
	)

	BeforeEach(func() {
		clock = libtime.NewCurrentDateTime()
		clock.SetNow(libtime.DateTime(stdtime.Date(2026, 12, 15, 12, 0, 0, 0, stdtime.UTC)))
		dispatched := map[string][]func() int{
			"multi": {
				func() int { return 3 },
				func() int { return 1 },
				func() int { return 0 },
			},
			"single": {func() int { return 2 }},
		}
		queued := map[string][]func() int{
			"multi": {
				func() int { return 0 },
				func() int { return 2 },
				func() int { return 0 },
			},
			"single": {func() int { return 0 }},
		}
		limits := map[string]func() float64{
			"multi":  func() float64 { return 12 },
			"single": func() float64 { return 8 },
		}
		targets := map[string][]handler.SlotTargetSpec{
			"multi": {
				{Label: "day", Cap: 4},
				{Label: "night", Cap: 4},
				{Label: "", Cap: 0},
			},
			"single": {{Label: "", Cap: 8}},
		}
		tracker = handler.NewSlotLoadTracker(clock, dispatched, queued, limits, targets)
	})

	It("reports per-target dispatched, queued, limit, label and tok/s", func() {
		tracker.RecordTargetOutputTokens("multi", 1, 6000)
		clock.SetNow(
			libtime.DateTime(stdtime.Date(2026, 12, 15, 12, 1, 0, 0, stdtime.UTC)),
		)

		load := providerByName(tracker.Snapshot(), "multi")
		Expect(load.OutputTokensPerSecond).To(BeNumerically("~", 100, 1e-9))
		Expect(load.Targets).To(HaveLen(3))

		Expect(load.Targets[0].Index).To(Equal(0))
		Expect(load.Targets[0].Label).To(Equal("day"))
		Expect(load.Targets[0].Dispatched).To(Equal(3))
		Expect(load.Targets[0].Limit).NotTo(BeNil())
		Expect(*load.Targets[0].Limit).To(Equal(4.0))
		Expect(load.Targets[0].Queued).To(Equal(0))
		Expect(load.Targets[0].OutputTokensPerSecond).To(Equal(0.0))

		Expect(load.Targets[1].Index).To(Equal(1))
		Expect(load.Targets[1].Label).To(Equal("night"))
		Expect(load.Targets[1].Dispatched).To(Equal(1))
		Expect(load.Targets[1].Queued).To(Equal(2))
		Expect(load.Targets[1].OutputTokensPerSecond).To(BeNumerically("~", 100, 1e-9))

		Expect(load.Targets[2].Index).To(Equal(2))
		Expect(load.Targets[2].Label).To(BeEmpty())
		Expect(load.Targets[2].Limit).To(BeNil())
	})

	It("omits targets for single-target providers", func() {
		load := providerByName(tracker.Snapshot(), "single")
		Expect(load.Targets).To(BeEmpty())
	})

	It("keeps the provider total equal to the sum of target tokens", func() {
		tracker.RecordTargetOutputTokens("multi", 0, 3000)
		tracker.RecordTargetOutputTokens("multi", 1, 6000)
		clock.SetNow(
			libtime.DateTime(stdtime.Date(2026, 12, 15, 12, 1, 0, 0, stdtime.UTC)),
		)

		load := providerByName(tracker.Snapshot(), "multi")
		sum := load.Targets[0].OutputTokensPerSecond +
			load.Targets[1].OutputTokensPerSecond +
			load.Targets[2].OutputTokensPerSecond
		Expect(sum).To(BeNumerically("~", load.OutputTokensPerSecond, 1e-9))
		Expect(load.OutputTokensPerSecond).To(BeNumerically("~", 150, 1e-9))
	})

	It("reads per-member dispatched and queued from live member limiters", func() {
		block := make(chan struct{})
		blocked := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			<-block
			w.WriteHeader(http.StatusOK)
		})
		waiter := libtime.NewWaiterDuration()
		limiter0 := handler.NewConcurrencyLimiter(
			blocked, "multi", 1, 5*stdtime.Second, waiter, nil, nil,
		)
		limiter1 := handler.NewConcurrencyLimiter(
			blocked, "multi", 1, 5*stdtime.Second, waiter, nil, nil,
		)
		counters := func(h http.Handler) (func() int, func() int) {
			c, ok := h.(interface {
				InFlight() int
				Queued() int
			})
			Expect(ok).To(BeTrue())
			return c.InFlight, c.Queued
		}
		in0, q0 := counters(limiter0)
		in1, q1 := counters(limiter1)
		liveTracker := handler.NewSlotLoadTracker(
			clock,
			map[string][]func() int{"multi": {in0, in1}},
			map[string][]func() int{"multi": {q0, q1}},
			map[string]func() float64{"multi": func() float64 { return 2 }},
			map[string][]handler.SlotTargetSpec{"multi": {{Cap: 1}, {Cap: 1}}},
		)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			limiter0.ServeHTTP(
				httptest.NewRecorder(),
				httptest.NewRequest(http.MethodPost, "/", nil),
			)
		}()
		Eventually(in0).Should(Equal(1))
		go func() {
			defer wg.Done()
			limiter0.ServeHTTP(
				httptest.NewRecorder(),
				httptest.NewRequest(http.MethodPost, "/", nil),
			)
		}()
		Eventually(q0).Should(Equal(1))

		load := providerByName(liveTracker.Snapshot(), "multi")
		Expect(load.Targets[0].Dispatched).To(Equal(1))
		Expect(load.Targets[0].Queued).To(Equal(1))
		Expect(load.Targets[1].Dispatched).To(Equal(0))
		Expect(load.Targets[1].Queued).To(Equal(0))

		close(block)
		wg.Wait()
	})

	It("drops per-target observations older than the rolling window", func() {
		tracker.RecordTargetOutputTokens("multi", 0, 6000)
		clock.SetNow(
			libtime.DateTime(stdtime.Date(2026, 12, 15, 12, 5, 1, 0, stdtime.UTC)),
		)

		load := providerByName(tracker.Snapshot(), "multi")
		Expect(load.Targets[0].OutputTokensPerSecond).To(Equal(0.0))
		Expect(load.OutputTokensPerSecond).To(Equal(0.0))
	})
})

func providerByName(snapshot api.SlotLoadSnapshot, name string) api.SlotProviderLoad {
	for _, provider := range snapshot.Providers {
		if provider.Provider == name {
			return provider
		}
	}
	Fail("provider " + name + " not found in snapshot")
	return api.SlotProviderLoad{}
}
