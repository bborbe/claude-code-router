// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"bytes"
	"net/http"
	"sync"
	stdtime "time"

	liblog "github.com/bborbe/log"
	libtime "github.com/bborbe/time"
	"github.com/golang/glog"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	// coldGateEstimateNumerator / coldGateEstimateDenominator encode the
	// fixed cost-estimate divisor 3.5 as integer arithmetic:
	// estimate = contentLength * 2 / 7 (no floating point).
	coldGateEstimateNumerator   = 2
	coldGateEstimateDenominator = 7
	// coldGateDefaultSessionWindow is the session window used when the
	// configured coldSessionWindowSeconds is absent, 0, or negative.
	coldGateDefaultSessionWindow = 600 * stdtime.Second
	// coldGateDeltaMarker is the SSE/JSON marker whose first appearance in
	// the response stream means prefill has finished.
	coldGateDeltaMarker = "content_block_delta"
	// coldGateRateTokenCap is the capacity of the per-minute new-session
	// token bucket (spec 019 DB 3). It is 1, so a newly-seen session id is
	// admitted at most one ahead of the per-minute refill: there is no
	// burst, and admissions are spaced by the refill interval (60s/rate).
	// The operator asked for exactly this — "about one new session every
	// 30 s (2/min) instead of the 4/min-with-burst-2 design" — so the
	// bucket must never hold a second token. Fixed internal constant, not
	// a config knob.
	coldGateRateTokenCap = 1
	// coldGateQueueCapacity is the fixed bounded queue capacity (spec 019
	// DB 4): at most this many cold requests wait; a request arriving when
	// the queue is full is refused immediately. Fixed internal constant,
	// not a config knob.
	coldGateQueueCapacity = 32
	// coldGateMaxWait is the fixed maximum queue wait before refusal
	// (spec 019 DB 4). Fixed internal constant, not a config knob.
	coldGateMaxWait = 30 * stdtime.Second
	// coldGateRetryAfterMinSeconds / coldGateRetryAfterMaxSeconds clamp
	// the integer Retry-After header value into [1, 60] (spec 019 DB 4).
	coldGateRetryAfterMinSeconds = 1
	coldGateRetryAfterMaxSeconds = 60
	// coldGatePruneDivisor / coldGatePruneMinInterval bound how often the
	// seen-map prune walks the map: at most once per window/coldGatePruneDivisor,
	// and never more often than coldGatePruneMinInterval. Pruning only removes
	// entries that have already aged out of the window, so deferring it never
	// changes an admission decision — the window check treats a stale entry as
	// cold either way. It only keeps the O(live sessions) walk off the
	// per-request path.
	coldGatePruneDivisor     = 8
	coldGatePruneMinInterval = stdtime.Second
)

// ColdGateMetrics groups the four additive collectors the cold-start
// admission gate emits, each labeled by provider. A nil field disables
// that observation; the gate never dereferences a nil field.
type ColdGateMetrics struct {
	Delayed        *prometheus.CounterVec
	Refused        *prometheus.CounterVec
	TokensInFlight *prometheus.GaugeVec
	TTFT           *prometheus.HistogramVec
}

// NewColdStartGate returns a handler that admits a request whose session id
// was seen inside sessionWindow straight through — no wait, no reservation,
// no new behaviour for an established session. A request whose session id is
// absent, unknown, or last seen outside the window is "cold": it is charged a
// prefill cost estimate derived from its body size and admitted only while
// the provider's in-flight cold tokens plus its estimate stay within
// budgetTokens and while the provider's per-minute new-session rate allows
// it. A cold request that cannot be admitted waits in a bounded queue (at
// most coldGateQueueCapacity waiters) for up to maxWait; a request that
// cannot be admitted within that wait, or that arrives when the queue is
// full, is answered HTTP 429 with the static Anthropic-shaped rate_limit_error
// body (limiter429Body) and an integer Retry-After header clamped to [1, 60].
// No admission outcome produces a 5xx and no request is dropped without an
// answer. The reservation is released the moment the response stream emits
// its first content delta — the point at which prefill has finished — and
// also whenever the wrapped handler returns, so a stream end or an upstream
// error frees it too; a client that disconnects while waiting never holds a
// queue slot or a reservation.
//
// When budgetTokens and newSessionsPerMinute are both <= 0 the wrapper is a
// no-op and returns next unchanged — the request path is byte-for-byte
// identical to a release without the gate (feature-off default). Either check
// alone enables the gate. sessionWindow <= 0 resolves to
// coldGateDefaultSessionWindow; maxWait <= 0 resolves to coldGateMaxWait. now
// is the router's injected clock and falls back to the real clock when nil.
//
// The gate is per provider: one instance is constructed per provider,
// immediately after the upstream pool handler and before the throttle gate,
// so the existing 429 delay gate stays outermost.
func NewColdStartGate(
	next http.Handler,
	provider string,
	budgetTokens int,
	sessionWindow stdtime.Duration,
	newSessionsPerMinute int,
	maxWait stdtime.Duration,
	now func() libtime.DateTime,
	metrics ColdGateMetrics,
) http.Handler {
	return NewColdStartGateWithBackpressure(
		next,
		provider,
		budgetTokens,
		nil,
		sessionWindow,
		newSessionsPerMinute,
		maxWait,
		now,
		metrics,
	)
}

// NewColdStartGateWithBackpressure is NewColdStartGate with a TTFT
// backpressure controller attached (spec 020): the gate admits against
// backpressure.Budget() (the live effective budget) instead of the value
// fixed at construction, and feeds the controller each forwarded request's
// response status and each cold request's time-to-first-token. A nil
// backpressure makes this identical to NewColdStartGate.
func NewColdStartGateWithBackpressure(
	next http.Handler,
	provider string,
	budgetTokens int,
	backpressure *TTFTBackpressure,
	sessionWindow stdtime.Duration,
	newSessionsPerMinute int,
	maxWait stdtime.Duration,
	now func() libtime.DateTime,
	metrics ColdGateMetrics,
) http.Handler {
	if budgetTokens <= 0 && newSessionsPerMinute <= 0 {
		return next
	}
	if sessionWindow <= 0 {
		sessionWindow = coldGateDefaultSessionWindow
	}
	if maxWait <= 0 {
		maxWait = coldGateMaxWait
	}
	// Resolve the nil-clock fallback before calling now(): now() on a nil
	// clock would panic when initializing the rate bucket below.
	if now == nil {
		now = realNow
	}
	return &coldStartGate{
		next:           next,
		provider:       provider,
		budget:         budgetTokens,
		bp:             backpressure,
		window:         sessionWindow,
		rate:           newSessionsPerMinute,
		maxWait:        maxWait,
		now:            now,
		metrics:        metrics,
		seen:           make(map[string]stdtime.Time),
		notify:         make(chan struct{}),
		queue:          make(chan struct{}, coldGateQueueCapacity),
		logSampler: liblog.SamplerList{
			liblog.NewSampleTime(stdtime.Second),
			liblog.NewSamplerGlogLevel(3),
		},
		rateTokens:     coldGateRateTokenCap,
		rateLastRefill: now().Time(),
	}
}

// coldStartGate is the per-provider cold-start admission gate. All mutable
// state lives under mu: the seen map, the in-flight token count, and the rate
// token bucket are mutated from concurrent request goroutines. notify is the
// broadcast channel waiters select on; broadcastLocked closes and replaces it
// on every state transition that can free budget or rate, so every waiter
// re-reads state after waking. queue is the bounded waiter semaphore — a
// buffered channel whose capacity bounds how many cold requests wait at once.
type coldStartGate struct {
	next     http.Handler
	provider string
	budget   int
	bp       *TTFTBackpressure
	window   stdtime.Duration
	rate     int
	maxWait  stdtime.Duration
	now      func() libtime.DateTime
	metrics  ColdGateMetrics
	queue    chan struct{}
	// logSampler rate-limits the per-request delayed/refused INFO lines to
	// about one per second per provider; the metrics still count every event.
	logSampler liblog.Sampler

	mu             sync.Mutex
	seen           map[string]stdtime.Time
	lastPrune      stdtime.Time
	inFlightTokens int
	rateTokens     int
	rateLastRefill stdtime.Time
	notify         chan struct{}
}

// InFlight returns the number of cold-prefill tokens currently reserved —
// the gate's in-flight cold token count. Only valid on a real gate: one with
// the budget or the new-session rate enabled. Either check alone enables the
// gate, so a gate with only the rate on is real and has no budget to spend,
// leaving the count at 0. The disabled path (both knobs <= 0) returns next
// unchanged and has no gate (mirrors the concurrency limiter's InFlight
// accessor). Tests read this, not the Prometheus gauge.
func (g *coldStartGate) InFlight() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.inFlightTokens
}

// ServeHTTP classifies the request from its context session id, admits it
// (waiting in the bounded queue when it is cold and the provider is saturated
// on budget or rate), and forwards it. A request that cannot be admitted is
// refused with HTTP 429 — a client that disconnects while waiting is dropped
// silently. A warm request — and a cold request whose body size yields a zero
// estimate — forwards directly with no reservation; a cold request with a
// non-zero estimate forwards through the release-observing wrapper.
func (g *coldStartGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sessionID := SessionIDFromContext(r.Context())
	estimate := g.estimate(r.ContentLength)
	admitted, warm, refuseReason := g.admit(r, sessionID, estimate)
	if refuseReason != "" {
		g.refuse(w, r, refuseReason)
		return
	}
	if !admitted {
		// Client disconnected while waiting: return without forwarding and
		// without holding a queue slot or a reservation.
		return
	}
	if warm || estimate == 0 {
		g.forwardObserved(w, r)
		return
	}
	g.forwardCold(w, r, estimate)
}

// forwardObserved forwards a request carrying no cold reservation — a warm
// session or a zero-estimate body. With a controller attached it observes
// the response status so a warm request's failure still counts toward the
// provider's window; without one it calls next directly, byte-for-byte the
// pre-spec-020 path.
func (g *coldStartGate) forwardObserved(w http.ResponseWriter, r *http.Request) {
	if g.bp == nil {
		g.next.ServeHTTP(w, r)
		return
	}
	sr := &statusRecorder{ResponseWriter: w}
	g.next.ServeHTTP(sr, r)
	g.bp.ObserveStatus(sr.status)
}

// effectiveBudget returns the cold-prefill budget the gate admits against
// right now: the controller's live effective budget when one is attached,
// else the ceiling configured at construction. Callers hold g.mu; the
// controller takes its own mutex inside and never takes g.mu, so the lock
// order g.mu -> bp.mu is acyclic.
func (g *coldStartGate) effectiveBudget() int {
	if g.bp != nil {
		return g.bp.Budget()
	}
	return g.budget
}

// admit classifies and reserves under g.mu, waiting in the bounded queue
// until the request is admitted, its client disconnects, or the max wait
// elapses. It returns (true, true) for a warm request (forward with no
// reservation), (true, false) for an admitted cold request (the caller owns
// the reservation), (false, false, "") when the client disconnected while
// waiting, and (false, false, reason) with reason "queue_full" or "timeout"
// when the request must be refused. Every waiter re-reads the clock and the
// gate state after waking.
//
// The first admission attempt runs before any queue slot is acquired, so a
// request that can be admitted immediately is never refused queue_full. The
// queue slot is held only while waiting: it is released the moment the
// request is admitted, refused, or its context is done — never through the
// forward, so the queue bounds waiters, not in-flight work. A cold request
// admitted after waiting increments the delayed counter once; a request the
// warm re-check admits does not.
func (g *coldStartGate) admit(
	r *http.Request,
	sessionID string,
	estimate int,
) (admitted bool, warm bool, refuseReason string) {
	at := g.now().Time()
	g.mu.Lock()
	g.pruneLocked(at)
	admitted, warm, blockedReason := g.tryAdmitLocked(sessionID, estimate, at)
	if admitted {
		g.mu.Unlock()
		return true, warm, ""
	}
	slotHeld := false
	select {
	case g.queue <- struct{}{}:
		slotHeld = true
	default:
		g.mu.Unlock()
		return false, false, "queue_full"
	}
	defer func() {
		if slotHeld {
			<-g.queue
		}
	}()
	deadline := stdtime.NewTimer(g.maxWait)
	defer deadline.Stop()
	// A waiter blocked by the rate is woken by nobody on its own — see
	// armRefillLocked — so it carries its own timer, re-armed on every wake.
	var refill *stdtime.Timer
	defer func() {
		if refill != nil {
			refill.Stop()
		}
	}()
	for {
		notify := g.notify
		var refillC <-chan stdtime.Time
		refill, refillC = g.armRefillLocked(refill, blockedReason, at)
		g.mu.Unlock()
		select {
		case <-notify:
		case <-refillC:
		case <-deadline.C:
			return false, false, "timeout"
		case <-r.Context().Done():
			return false, false, ""
		}
		at = g.now().Time()
		g.mu.Lock()
		g.pruneLocked(at)
		var blocked string
		admitted, warm, blocked = g.tryAdmitLocked(sessionID, estimate, at)
		if admitted {
			break
		}
		blockedReason = blocked
	}
	g.mu.Unlock()
	// A request admitted after waiting was delayed by the budget or the rate
	// (blockedReason is "budget" or "rate"); a request the warm re-check
	// admitted was not, and carries no charge. The reason is a fixed token —
	// never the session id — so the log line and the counter stay safe.
	if !warm && blockedReason != "" {
		if g.metrics.Delayed != nil {
			g.metrics.Delayed.WithLabelValues(g.provider).Inc()
		}
		if g.logSampler.IsSample() {
			glog.Infof(
				"[coldgate] provider=%s decision=delayed reason=%s",
				g.provider,
				blockedReason,
			)
		}
	}
	<-g.queue
	slotHeld = false
	return true, warm, ""
}

// refuse answers a cold request the gate could not admit with HTTP 429, the
// static Anthropic-shaped rate_limit_error body, and an integer Retry-After
// header clamped to [1, 60]. It never writes a 5xx and never leaks internal
// state: the body is the existing limiter429Body constant and carries no
// queue depth, provider name, upstream URL, or session-identifying value. The
// refused counter is incremented once when configured. Every refusal emits
// one INFO line carrying the provider and the fixed reason token
// ("queue_full" or "timeout") — never the session id, the body, or any other
// client-controlled value.
func (g *coldStartGate) refuse(w http.ResponseWriter, r *http.Request, reason string) {
	// A client that already disconnected is not answered: writing would fail
	// harmlessly on the dead connection and counting it as refused would
	// overstate the refusal rate. The wait select races the deadline against
	// the request context, so a disconnect can land here. The log line sits
	// below this check rather than above it, so `decision=refused` in the log
	// counts exactly the requests the Refused counter counts — an abandoned
	// request is neither, and is not written as a refusal.
	if r.Context().Err() != nil {
		return
	}
	if g.logSampler.IsSample() {
		glog.Infof("[coldgate] provider=%s decision=refused reason=%s", g.provider, reason)
	}
	if g.metrics.Refused != nil {
		g.metrics.Refused.WithLabelValues(g.provider).Inc()
	}
	writeRateLimited(w, r, g.retryAfterSeconds(), rejectionReasonColdStart)
}

// retryAfterSeconds is the integer Retry-After header value: the max wait in
// whole seconds, clamped into [coldGateRetryAfterMinSeconds,
// coldGateRetryAfterMaxSeconds], so the value is always an integer in 1–60 —
// even a sub-second test max wait yields 1.
func (g *coldStartGate) retryAfterSeconds() int {
	seconds := int(g.maxWait / stdtime.Second)
	if seconds < coldGateRetryAfterMinSeconds {
		seconds = coldGateRetryAfterMinSeconds
	}
	if seconds > coldGateRetryAfterMaxSeconds {
		seconds = coldGateRetryAfterMaxSeconds
	}
	return seconds
}

// tryAdmitLocked classifies and reserves in one step. Must be called with
// g.mu held. The reason is "" on admission, "budget" when the in-flight cold
// tokens plus the estimate exceed the budget, and "rate" when the per-minute
// new-session bucket has no token left.
//
// A warm session is re-checked first: when a concurrent first request for the
// same id was admitted while this one waited, this request is warm too —
// refresh the window and forward with no reservation and no charge.
//
// A cold request is admitted immediately when the provider has nothing cold
// in flight, and otherwise only while the in-flight cold tokens plus its
// estimate stay within the budget and the rate bucket allows it. Recording
// the id as seen happens only on admission, never at arrival, so a request
// that is never admitted does not mark its id as seen — that is what makes
// two concurrent first requests for one id cost one charge.
func (g *coldStartGate) tryAdmitLocked(
	sessionID string,
	estimate int,
	at stdtime.Time,
) (admitted bool, warm bool, reason string) {
	if sessionID != "" {
		if last, ok := g.seen[sessionID]; ok && at.Sub(last) < g.window {
			g.seen[sessionID] = at
			return true, true, ""
		}
	}
	if budget := g.effectiveBudget(); budget > 0 &&
		g.inFlightTokens > 0 && g.inFlightTokens+estimate > budget {
		return false, false, "budget"
	}
	g.refillLocked(at)
	if g.rate > 0 && g.rateTokens < 1 {
		return false, false, "rate"
	}
	g.inFlightTokens += estimate
	if g.metrics.TokensInFlight != nil {
		g.metrics.TokensInFlight.WithLabelValues(g.provider).Add(float64(estimate))
	}
	if g.rate > 0 {
		g.rateTokens--
	}
	if sessionID != "" {
		g.seen[sessionID] = at
	}
	// No broadcast here. An admission only *consumes* budget and rate — it
	// frees nothing a waiter could be blocked on — so waking the queue would
	// make every waiting cold request re-lock the mutex and re-run the prune
	// walk for no possible change in its verdict. Broadcasts are
	// emitted only where state is actually freed: the reservation release in
	// forwardCold, plus the per-waiter rate-refill timer in admit, which is
	// what covers a rate block.
	return true, false, ""
}

// refillLocked lazily refills the per-minute new-session token bucket. Must
// be called with g.mu held. It is a no-op when the rate is disabled. While
// the bucket is full it just advances the refill anchor; otherwise it credits
// the tokens earned since the anchor and advances the anchor by exactly the
// time those tokens represent, so repeated calls neither drift nor
// over-credit. A newly-seen session id consumes one token at admission.
func (g *coldStartGate) refillLocked(at stdtime.Time) {
	if g.rate <= 0 {
		return
	}
	if g.rateTokens >= coldGateRateTokenCap {
		g.rateLastRefill = at
		return
	}
	earned := int(at.Sub(g.rateLastRefill)) * g.rate / int(stdtime.Minute)
	if earned <= 0 {
		return
	}
	g.rateTokens += earned
	if g.rateTokens > coldGateRateTokenCap {
		g.rateTokens = coldGateRateTokenCap
	}
	g.rateLastRefill = g.rateLastRefill.Add(
		stdtime.Duration(earned) * stdtime.Minute / stdtime.Duration(g.rate),
	)
}

// rateWaitLocked returns how long until the rate bucket can yield one more
// token, mirroring refillLocked's arithmetic exactly so the caller wakes at
// the instant the refill would credit it. Must be called with g.mu held. It
// returns 0 when the rate is disabled or the bucket already holds a token —
// in both cases the rate is not what blocks the caller, so no timer is armed.
func (g *coldStartGate) rateWaitLocked(at stdtime.Time) stdtime.Duration {
	if g.rate <= 0 || g.rateTokens >= 1 {
		return 0
	}
	perToken := stdtime.Minute / stdtime.Duration(g.rate)
	earned := int(at.Sub(g.rateLastRefill)) * g.rate / int(stdtime.Minute)
	next := g.rateLastRefill.Add(stdtime.Duration(earned+1) * perToken)
	wait := next.Sub(at)
	if wait <= 0 {
		// Truncation in perToken can put the computed instant at or before
		// now; wait a whole token rather than spinning on a zero-duration
		// timer.
		return perToken
	}
	return wait
}

// armRefillLocked arms the per-waiter rate-refill timer and returns the timer
// together with the channel to select on. The channel is nil when the rate is
// not what blocks the waiter, so the caller selects only on the broadcast and
// the max-wait deadline. Must be called with g.mu held. refill may be nil on
// the first call; the caller owns the timer and stops it.
//
// A waiter blocked by the rate is woken by nobody on its own: the bucket
// refills lazily from request goroutines, and broadcastLocked fires only where
// state is freed — a reservation release, which a rate block is not waiting on.
// Without this timer such a waiter sleeps to the max-wait deadline and is
// refused with a 429 even though a token became free well inside it (at 4/min
// a token lands every 15s of a 30s wait).
func (g *coldStartGate) armRefillLocked(
	refill *stdtime.Timer,
	blockedReason string,
	at stdtime.Time,
) (*stdtime.Timer, <-chan stdtime.Time) {
	if blockedReason != "rate" {
		return refill, nil
	}
	wait := g.rateWaitLocked(at)
	if wait <= 0 {
		return refill, nil
	}
	if refill == nil {
		refill = stdtime.NewTimer(wait)
	} else {
		refill.Reset(wait)
	}
	return refill, refill.C
}

// pruneLocked drops every seen entry that has aged out of the session window
// so the map cannot grow without bound. Must be called with g.mu held.
//
// The walk is O(live sessions) and runs under the same mutex that guards the
// in-flight token count and the rate bucket, so it is amortized rather than
// paid on every request: a call within coldGatePruneMinInterval of the last
// real prune returns immediately. Deferring is safe because the window check
// in tryAdmitLocked treats an expired entry as cold either way — pruning only
// reclaims memory.
func (g *coldStartGate) pruneLocked(at stdtime.Time) {
	interval := g.window / coldGatePruneDivisor
	if interval < coldGatePruneMinInterval {
		interval = coldGatePruneMinInterval
	}
	if !g.lastPrune.IsZero() && at.Sub(g.lastPrune) < interval {
		return
	}
	g.lastPrune = at
	for id, last := range g.seen {
		if at.Sub(last) >= g.window {
			delete(g.seen, id)
		}
	}
}

// broadcastLocked wakes every waiter so it re-reads the gate state. Call it
// only where state is freed — a reservation release — never on an admission,
// which frees nothing and would wake the whole queue to no purpose. Must be
// called with g.mu held.
func (g *coldStartGate) broadcastLocked() {
	close(g.notify)
	g.notify = make(chan struct{})
}

// estimate derives the cold-prefill cost estimate from the request body size.
// A negative ContentLength means the size is unknown (chunked bodies) and
// yields 0; the arithmetic is integer-only, so the fixed 3.5 divisor is
// encoded as contentLength * 2 / 7 with no floating point.
func (g *coldStartGate) estimate(contentLength int64) int {
	if contentLength <= 0 {
		return 0
	}
	return int(contentLength * coldGateEstimateNumerator / coldGateEstimateDenominator)
}

// forwardCold forwards an admitted cold request through the release-observing
// recorder. The reservation is released on the first content delta (prefill
// finished) and, via the deferred release, whenever the handler returns —
// stream end or upstream error. sync.OnceFunc makes the two idempotent, so
// the reservation is freed exactly once. Warm requests never reach this path:
// they carry no reservation, no TTFT observation, and no gauge update.
func (g *coldStartGate) forwardCold(w http.ResponseWriter, r *http.Request, estimate int) {
	dispatchAt := g.now().Time()
	release := sync.OnceFunc(func() {
		g.mu.Lock()
		// Clamp the freed amount to what is actually reserved, and subtract
		// exactly that from the gauge too, so the gauge and inFlightTokens
		// never disagree and the gauge can never go negative.
		freed := estimate
		if g.inFlightTokens < freed {
			freed = g.inFlightTokens
		}
		g.inFlightTokens -= freed
		if g.metrics.TokensInFlight != nil && freed > 0 {
			g.metrics.TokensInFlight.WithLabelValues(g.provider).Sub(float64(freed))
		}
		g.broadcastLocked()
		g.mu.Unlock()
	})
	defer release()

	inner := w
	var sr *statusRecorder
	if g.bp != nil {
		sr = &statusRecorder{ResponseWriter: w}
		inner = sr
	}
	rec := &coldReleaseRecorder{
		ResponseWriter: inner,
		onDelta: func() {
			release()
			seconds := g.now().Time().Sub(dispatchAt).Seconds()
			if g.metrics.TTFT != nil {
				g.metrics.TTFT.WithLabelValues(g.provider).Observe(seconds)
			}
			if g.bp != nil {
				g.bp.ObserveColdTTFT(seconds)
			}
		},
	}
	g.next.ServeHTTP(rec, r)
	if sr != nil {
		g.bp.ObserveStatus(sr.status)
	}
}

// coldReleaseRecorder wraps the response writer and calls onDelta exactly
// once, on the first Write carrying the content_block_delta marker — the
// point at which prefill has finished. Bytes pass through unmodified and
// Unwrap preserves the SSE-safe flush chain. A marker split across two
// Writes is best-effort undetected; the caller's deferred release still frees
// the reservation (matches ExtractUsage's best-effort SSE scan precedent).
type coldReleaseRecorder struct {
	http.ResponseWriter
	onDelta func()
	once    sync.Once
}

// Write writes the bytes through to the client first (the write-through path
// is unchanged, so SSE chunks flush at the same cadence), then scans them for
// the content-delta marker and fires onDelta once. The count and error come
// straight from the underlying writer.
func (c *coldReleaseRecorder) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	if bytes.Contains(b, []byte(coldGateDeltaMarker)) {
		c.once.Do(c.onDelta)
	}
	return n, err
}

// Unwrap returns the embedded ResponseWriter so http.NewResponseController
// (Go 1.20+) can recursively reach Flusher / Hijacker on the original writer.
// Required for SSE flush to pass through the wrapper.
func (c *coldReleaseRecorder) Unwrap() http.ResponseWriter {
	return c.ResponseWriter
}
