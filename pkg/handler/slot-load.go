// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"math"
	"sort"
	"sync"
	stdtime "time"

	libtime "github.com/bborbe/time"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/bborbe/claude-code-router/pkg/api"
)

// SlotLoadWindowSeconds is the width of the rolling window the per-provider
// 429 rate, queue-wait p95 and output tok/s are computed over. It matches
// the rolling 5-minute window the classification thresholds are defined on,
// so the live page and the Prometheus/Grafana views read the same period.
const SlotLoadWindowSeconds = 300

// slotLoadBucketSeconds is the granularity of the rolling window ring: the
// window is split into slotLoadBucketCount time buckets of this width, each
// holding the observations recorded inside it.
const slotLoadBucketSeconds = 5

// slotLoadBucketCount is the number of time buckets covering
// SlotLoadWindowSeconds.
const slotLoadBucketCount = SlotLoadWindowSeconds / slotLoadBucketSeconds

// Classification thresholds, per provider over the rolling 5-minute window.
// These constants are the single source of truth for the live verdict:
// utilization at or above 90% is good, and any queue signal marks the
// provider too high.
const (
	// SlotUtilizationGoodThreshold is the dispatched/limit ratio at or above
	// which slot utilization counts as good.
	SlotUtilizationGoodThreshold = 0.90
	// QueueWaitP95TooHighSeconds is the queue-wait p95 above which the load
	// counts as too high.
	QueueWaitP95TooHighSeconds = 2.0
	// RejectionRateTooHigh is the local 429 rate (rejected / attempts) at or
	// above which the load counts as too high.
	RejectionRateTooHigh = 0.005
	// OutputTokenPlateauPerSecond is the backend's steady-state output token
	// throughput, used as the reference plateau.
	OutputTokenPlateauPerSecond = 2000.0
	// OutputTokenPlateauFloorFraction is the fraction of the plateau below
	// which output throughput while queued counts as too high.
	OutputTokenPlateauFloorFraction = 0.80
)

// SlotVerdictInput carries the per-provider signals ComputeSlotVerdict
// classifies. Exported so the threshold boundaries can be pinned by unit
// tests without driving real traffic.
type SlotVerdictInput struct {
	Dispatched            int
	Limit                 float64 // +Inf when the provider is uncapped
	Queued                int
	QueueWaitP95Seconds   float64
	QueueWaitObservations int
	Rejected5m            int
	Requests5m            int
	OutputTokensPerSecond float64
}

// ComputeSlotVerdict classifies a provider's load from the threshold constants:
// too high if any queue signal fires (queue-wait p95 above 2 s, 429 rate at
// or above 0.5%, or output tok/s below 80% of the plateau while queued);
// otherwise too low below 90% slot utilization, good at or above it. An
// uncapped provider (limit +Inf) has no slot ceiling to saturate, so it is
// never reported too low.
func ComputeSlotVerdict(in SlotVerdictInput) api.SlotVerdict {
	if in.QueueWaitObservations > 0 && in.QueueWaitP95Seconds > QueueWaitP95TooHighSeconds {
		return api.SlotVerdictTooHigh
	}
	if in.Requests5m > 0 {
		if float64(in.Rejected5m)/float64(in.Requests5m) >= RejectionRateTooHigh {
			return api.SlotVerdictTooHigh
		}
	}
	queued := in.Queued > 0 || in.QueueWaitObservations > 0
	if queued &&
		in.OutputTokensPerSecond < OutputTokenPlateauPerSecond*OutputTokenPlateauFloorFraction {
		return api.SlotVerdictTooHigh
	}
	if math.IsInf(in.Limit, 1) || in.Limit <= 0 {
		return api.SlotVerdictGood
	}
	if float64(in.Dispatched)/in.Limit < SlotUtilizationGoodThreshold {
		return api.SlotVerdictTooLow
	}
	return api.SlotVerdictGood
}

// SlotTargetSpec is one upstream pool member's static description for the
// live slot-load page: its non-secret eligibility label and its concurrency
// cap (0 or negative means uncapped).
type SlotTargetSpec struct {
	Label string
	Cap   int
}

// SlotLoadTracker keeps the in-process state the live slot-load page reads:
// the live dispatched/queued/limit closures from the request path, plus a
// rolling 5-minute ring of the per-provider 429 count, request count, output
// token count and queue-wait observations. The ring is fed by the router's
// own observation points (Metrics.ObserveRequest, ObserveRejection,
// ObserveTokens and the concurrency limiter's queue-wait observer), so the
// numbers come from the same events that feed the Prometheus series.
//
// The per-target view reads the same dispatched/queued closures indexed by
// member, the static SlotTargetSpec list, and a per-member output-token ring
// fed by RecordTargetOutputTokens.
//
// It is safe for concurrent use.
type SlotLoadTracker struct {
	mu            sync.Mutex
	clock         libtime.CurrentDateTimeGetter
	startedAt     int64
	dispatched    map[string][]func() int
	queued        map[string][]func() int
	limits        map[string]func() float64
	targets       map[string][]SlotTargetSpec
	windows       map[string]*slotLoadWindow
	targetWindows map[slotTargetKey]*slotLoadWindow
}

// slotTargetKey identifies one provider's upstream pool member in the
// per-target token ring.
type slotTargetKey struct {
	provider string
	index    int
}

// slotLoadWindow is one provider's ring of time buckets.
type slotLoadWindow struct {
	buckets [slotLoadBucketCount]slotLoadBucket
}

// slotLoadBucket holds the observations recorded in one time bucket. epoch
// is the bucket's unix-seconds slot (unix / slotLoadBucketSeconds); a bucket
// whose epoch does not match the current slot is stale and reset on write.
type slotLoadBucket struct {
	epoch        int64
	queueWait    []int64 // non-cumulative counts over QueueWaitBucketsSeconds + +Inf
	rejected     int64
	requests     int64
	outputTokens int64
}

// NewSlotLoadTracker returns a tracker reading the live dispatched, queued
// and limit closures the factory wires from the request path. The maps may
// be populated after construction — the factory builds them in the same loop
// that wires the providers — so the provider set is read at Snapshot time.
func NewSlotLoadTracker(
	clock libtime.CurrentDateTimeGetter,
	dispatched map[string][]func() int,
	queued map[string][]func() int,
	limits map[string]func() float64,
	targets map[string][]SlotTargetSpec,
) *SlotLoadTracker {
	if targets == nil {
		targets = map[string][]SlotTargetSpec{}
	}
	return &SlotLoadTracker{
		clock:         clock,
		startedAt:     clock.Now().Unix(),
		dispatched:    dispatched,
		queued:        queued,
		limits:        limits,
		targets:       targets,
		windows:       make(map[string]*slotLoadWindow),
		targetWindows: make(map[slotTargetKey]*slotLoadWindow),
	}
}

// RecordQueueWait records that a request for provider waited seconds for a
// concurrency slot.
func (t *SlotLoadTracker) RecordQueueWait(provider string, seconds float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.bucketLocked(provider)
	b.queueWait[queueWaitBucketIndex(seconds)]++
}

// RecordRequest records one routed /v1/* request attempt for provider.
func (t *SlotLoadTracker) RecordRequest(provider string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.bucketLocked(provider).requests++
}

// RecordRejection records one router-answered 429 for provider.
func (t *SlotLoadTracker) RecordRejection(provider string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.bucketLocked(provider).rejected++
}

// RecordOutputTokens records count output tokens observed for provider.
// Non-positive counts are ignored, matching ObserveTokens' zero-drop rule.
func (t *SlotLoadTracker) RecordOutputTokens(provider string, count int) {
	if count <= 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.bucketLocked(provider).outputTokens += int64(count)
}

// RecordTargetOutputTokens records count output tokens observed for the
// provider's upstream pool member at index. It feeds both the provider's
// total and the member's own rolling window, so the provider total always
// includes the member's tokens. Non-positive counts are ignored.
func (t *SlotLoadTracker) RecordTargetOutputTokens(provider string, index int, count int) {
	if count <= 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	nowUnix := t.clock.Now().Unix()
	t.bucketLocked(provider).outputTokens += int64(count)
	key := slotTargetKey{provider: provider, index: index}
	w := t.targetWindows[key]
	if w == nil {
		w = &slotLoadWindow{}
		t.targetWindows[key] = w
	}
	bucketAt(w, nowUnix).outputTokens += int64(count)
}

// bucketLocked returns provider's bucket for the current time slot, creating
// and resetting it when it rolls over. Caller must hold t.mu.
func (t *SlotLoadTracker) bucketLocked(provider string) *slotLoadBucket {
	w := t.windows[provider]
	if w == nil {
		w = &slotLoadWindow{}
		t.windows[provider] = w
	}
	return bucketAt(w, t.clock.Now().Unix())
}

// bucketAt returns w's bucket for the time slot containing nowUnix, creating
// and resetting it when it rolls over.
func bucketAt(w *slotLoadWindow, nowUnix int64) *slotLoadBucket {
	epoch := nowUnix / slotLoadBucketSeconds
	b := &w.buckets[epoch%slotLoadBucketCount]
	if b.epoch != epoch {
		b.epoch = epoch
		if b.queueWait == nil {
			b.queueWait = make([]int64, len(QueueWaitBucketsSeconds)+1)
		} else {
			for i := range b.queueWait {
				b.queueWait[i] = 0
			}
		}
		b.rejected = 0
		b.requests = 0
		b.outputTokens = 0
	}
	return b
}

// queueWaitBucketIndex maps a wait in seconds to the index of the first
// QueueWaitBucketsSeconds bound it falls in, or the +Inf bucket.
func queueWaitBucketIndex(seconds float64) int {
	for i, bound := range QueueWaitBucketsSeconds {
		if seconds <= bound {
			return i
		}
	}
	return len(QueueWaitBucketsSeconds)
}

// Snapshot computes the current per-provider load and verdict.
func (t *SlotLoadTracker) Snapshot() api.SlotLoadSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.clock.Now()
	nowUnix := now.Unix()
	currentEpoch := nowUnix / slotLoadBucketSeconds
	windowStart := currentEpoch - slotLoadBucketCount + 1
	covered := nowUnix - t.startedAt
	if covered <= 0 {
		covered = 1
	}
	if covered > SlotLoadWindowSeconds {
		covered = SlotLoadWindowSeconds
	}

	providers := t.providerNamesLocked()
	snapshot := api.SlotLoadSnapshot{
		GeneratedAt:   now.Time().Format(stdtime.RFC3339),
		WindowSeconds: SlotLoadWindowSeconds,
		Providers:     make([]api.SlotProviderLoad, 0, len(providers)),
	}
	for _, provider := range providers {
		rejected, requests, outputTokens, queueWaitObs, queueWaitBuckets :=
			t.windowTotalsLocked(provider, windowStart, currentEpoch)
		dispatched := sumCounters(t.dispatched[provider])
		queued := sumCounters(t.queued[provider])
		limit := math.Inf(1)
		if fn := t.limits[provider]; fn != nil {
			limit = fn()
		}
		queueWaitP95 := histogramQuantile(0.95, queueWaitBuckets)
		rejectionRate := 0.0
		if requests > 0 {
			rejectionRate = float64(rejected) / float64(requests)
		}
		tokensPerSecond := float64(outputTokens) / float64(covered)
		verdict := ComputeSlotVerdict(SlotVerdictInput{
			Dispatched:            dispatched,
			Limit:                 limit,
			Queued:                queued,
			QueueWaitP95Seconds:   queueWaitP95,
			QueueWaitObservations: int(queueWaitObs),
			Rejected5m:            int(rejected),
			Requests5m:            int(requests),
			OutputTokensPerSecond: tokensPerSecond,
		})
		load := api.SlotProviderLoad{
			Provider:              provider,
			Dispatched:            dispatched,
			Queued:                queued,
			QueueWaitP95Seconds:   queueWaitP95,
			Rejected5m:            int(rejected),
			Requests5m:            int(requests),
			RejectionRate:         rejectionRate,
			OutputTokensPerSecond: tokensPerSecond,
			Verdict:               verdict,
		}
		if !math.IsInf(limit, 1) {
			l := limit
			load.Limit = &l
			if limit > 0 {
				utilization := float64(dispatched) / limit
				load.Utilization = &utilization
			}
		}
		if specs := t.targets[provider]; len(specs) > 1 {
			load.Targets = t.targetLoadsLocked(
				provider,
				specs,
				windowStart,
				currentEpoch,
				covered,
			)
		}
		snapshot.Providers = append(snapshot.Providers, load)
	}
	return snapshot
}

// targetLoadsLocked builds the per-member rows for a multi-target provider.
// Each member reads its own dispatched/queued closure by index and its own
// output-token ring; the static SlotTargetSpec supplies the label and cap.
// Caller must hold t.mu.
func (t *SlotLoadTracker) targetLoadsLocked(
	provider string,
	specs []SlotTargetSpec,
	windowStart int64,
	currentEpoch int64,
	covered int64,
) []api.SlotTargetLoad {
	targets := make([]api.SlotTargetLoad, 0, len(specs))
	for i, spec := range specs {
		target := api.SlotTargetLoad{
			Index:      i,
			Label:      spec.Label,
			Dispatched: counterAt(t.dispatched[provider], i),
			Queued:     counterAt(t.queued[provider], i),
			OutputTokensPerSecond: t.targetTokensPerSecondLocked(
				provider,
				i,
				windowStart,
				currentEpoch,
				covered,
			),
		}
		if spec.Cap > 0 {
			limit := float64(spec.Cap)
			target.Limit = &limit
		}
		targets = append(targets, target)
	}
	return targets
}

// counterAt returns the i-th closure's value, or 0 when the index is out of
// range or the closure is nil (an uncapped member).
func counterAt(fns []func() int, i int) int {
	if i < len(fns) && fns[i] != nil {
		return fns[i]()
	}
	return 0
}

// targetTokensPerSecondLocked averages member index's output tokens over the
// covered part of the rolling window. Caller must hold t.mu.
func (t *SlotLoadTracker) targetTokensPerSecondLocked(
	provider string,
	index int,
	windowStart int64,
	currentEpoch int64,
	covered int64,
) float64 {
	w := t.targetWindows[slotTargetKey{provider: provider, index: index}]
	if w == nil {
		return 0
	}
	var outputTokens int64
	for i := range w.buckets {
		b := &w.buckets[i]
		if b.epoch < windowStart || b.epoch > currentEpoch {
			continue
		}
		outputTokens += b.outputTokens
	}
	return float64(outputTokens) / float64(covered)
}

// providerNamesLocked returns the sorted union of provider names across the
// live closures and the recorded windows. Caller must hold t.mu.
func (t *SlotLoadTracker) providerNamesLocked() []string {
	seen := make(map[string]struct{}, len(t.limits))
	for provider := range t.limits {
		seen[provider] = struct{}{}
	}
	for provider := range t.dispatched {
		seen[provider] = struct{}{}
	}
	for provider := range t.queued {
		seen[provider] = struct{}{}
	}
	for provider := range t.targets {
		seen[provider] = struct{}{}
	}
	for provider := range t.windows {
		seen[provider] = struct{}{}
	}
	names := make([]string, 0, len(seen))
	for provider := range seen {
		names = append(names, provider)
	}
	sort.Strings(names)
	return names
}

// windowTotalsLocked sums provider's observations whose bucket falls inside
// the rolling window [windowStart, currentEpoch]. Caller must hold t.mu.
func (t *SlotLoadTracker) windowTotalsLocked(
	provider string,
	windowStart int64,
	currentEpoch int64,
) (rejected, requests, outputTokens, queueWaitObs int64, queueWaitBuckets []int64) {
	queueWaitBuckets = make([]int64, len(QueueWaitBucketsSeconds)+1)
	w := t.windows[provider]
	if w == nil {
		return 0, 0, 0, 0, queueWaitBuckets
	}
	for i := range w.buckets {
		b := &w.buckets[i]
		if b.epoch < windowStart || b.epoch > currentEpoch {
			continue
		}
		rejected += b.rejected
		requests += b.requests
		outputTokens += b.outputTokens
		for j := range b.queueWait {
			queueWaitBuckets[j] += b.queueWait[j]
			queueWaitObs += b.queueWait[j]
		}
	}
	return rejected, requests, outputTokens, queueWaitObs, queueWaitBuckets
}

// histogramQuantile returns the q-quantile over non-cumulative bucket counts
// using the same linear interpolation Prometheus's histogram_quantile uses
// over QueueWaitBucketsSeconds, so the live p95 agrees with
// histogram_quantile(0.95, sum by(le) (rate(ccrouter_queue_wait_seconds_bucket[5m]))).
// It returns 0 when the window holds no observations.
func histogramQuantile(q float64, bucketCounts []int64) float64 {
	var total int64
	for _, count := range bucketCounts {
		total += count
	}
	if total == 0 {
		return 0
	}
	rank := q * float64(total)
	var cumulative, previousCumulative int64
	previousBound := 0.0
	for i := 0; i < len(bucketCounts)-1; i++ {
		cumulative += bucketCounts[i]
		if float64(cumulative) >= rank {
			count := float64(cumulative - previousCumulative)
			if count <= 0 {
				return previousBound
			}
			bound := QueueWaitBucketsSeconds[i]
			return previousBound +
				(bound-previousBound)*(rank-float64(previousCumulative))/count
		}
		previousCumulative = cumulative
		previousBound = QueueWaitBucketsSeconds[i]
	}
	// rank falls in the +Inf bucket: Prometheus returns the highest finite
	// bucket bound.
	return QueueWaitBucketsSeconds[len(QueueWaitBucketsSeconds)-1]
}

// QueueWaitObserver is the labelled-observer seam the concurrency limiter
// writes queue waits to. *prometheus.HistogramVec satisfies it, and
// NewQueueWaitObserver wraps one together with a SlotLoadTracker so the same
// observation feeds both the Prometheus histogram and the live page.
type QueueWaitObserver interface {
	WithLabelValues(lvs ...string) prometheus.Observer
}

// NewQueueWaitObserver returns a QueueWaitObserver that observes each queue
// wait into histogram (when non-nil) and records it in tracker (when
// non-nil). The first label value is the provider.
func NewQueueWaitObserver(
	histogram *prometheus.HistogramVec,
	tracker *SlotLoadTracker,
) QueueWaitObserver {
	return &queueWaitObserver{histogram: histogram, tracker: tracker}
}

type queueWaitObserver struct {
	histogram *prometheus.HistogramVec
	tracker   *SlotLoadTracker
}

// WithLabelValues returns an observer bound to the given labels (provider
// first). Observing a duration records it in both sinks.
func (o *queueWaitObserver) WithLabelValues(lvs ...string) prometheus.Observer {
	provider := ""
	if len(lvs) > 0 {
		provider = lvs[0]
	}
	var histogramObserver prometheus.Observer
	if o.histogram != nil {
		histogramObserver = o.histogram.WithLabelValues(lvs...)
	}
	return prometheus.ObserverFunc(func(seconds float64) {
		if histogramObserver != nil {
			histogramObserver.Observe(seconds)
		}
		if o.tracker != nil {
			o.tracker.RecordQueueWait(provider, seconds)
		}
	})
}
