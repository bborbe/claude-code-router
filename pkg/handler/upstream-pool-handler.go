// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"bytes"
	"context"
	"hash/fnv"
	"io"
	"net/http"
	"slices"
	"sync/atomic"
	stdtime "time"

	liblog "github.com/bborbe/log"
	libtime "github.com/bborbe/time"
	"github.com/golang/glog"

	"github.com/bborbe/claude-code-router/pkg"
)

// WindowEligible is implemented by provider handlers that can be
// ineligible for a dispatch because none of their pool members are
// eligible — their time windows and/or weekday sets exclude "now" (spec
// 014 / 017). A handler that does not implement the interface is always
// eligible.
//
//counterfeiter:generate -o ../../mocks/window-eligible.go --fake-name WindowEligible . WindowEligible
type WindowEligible interface {
	HasEligibleMember(ctx context.Context) bool
}

// windowEligible reports whether a provider handler has at least one
// eligible pool member. Handlers without time windows or weekday sets
// are always eligible.
func windowEligible(ctx context.Context, h http.Handler) bool {
	if e, ok := h.(WindowEligible); ok {
		return e.HasEligibleMember(ctx)
	}
	return true
}

// UpstreamMember is one server in a provider's upstream pool: the
// handler that serves it (per-upstream proxy wrapped in its concurrency
// limiter), the upstream URL used only for the [route] log line, and the
// selection inputs — Weight for the weighted ring hash of a pinned
// session, InFlight and Cap for utilization-ranked least-loaded selection
// of keyless requests and for spillover. InFlight may be nil, meaning
// "always 0" (an uncapped member). Window, when non-nil, restricts
// eligibility to the times its Contains holds; Days, when non-nil,
// restricts eligibility to the weekdays its set contains. A member whose
// weekday is not in its days set is excluded from session pinning and
// least-loaded selection alike (spec 017).
type UpstreamMember struct {
	Upstream string
	Handler  http.Handler
	Weight   int
	InFlight func() int
	// Cap is the member's concurrency cap (maxConcurrentRequests). It is
	// read only by utilization ranking: a capped member's load is
	// InFlight/Cap, so a larger-cap member ranks less loaded than a
	// smaller-cap one at the same raw count. Cap <= 0 means uncapped and
	// falls back to the raw InFlight count.
	Cap int
	// Free reports whether the member's concurrency limiter has a free
	// slot right now. Nil means "no limiter information" (an uncapped
	// member or a direct-construction caller), which reads as free. A
	// session pinned to a member whose Free returns false spills over to
	// the least-utilized eligible sibling whose Free is true or nil.
	Free func() bool
	// Window, when non-nil, is the member's time-of-day eligibility
	// window: the member is eligible only while Window.Contains(now)
	// holds (spec 014). Nil = always eligible.
	Window *pkg.Window
	// Days, when non-nil, is the member's weekday eligibility set: the
	// member is eligible only while Days.Contains(now, Window) holds
	// (spec 017). Nil = every day.
	Days *pkg.Days
	// Now returns the router's current time (the injected
	// libtime.CurrentDateTimeGetter). Consulted only when Window or Days
	// is non-nil; nil Now falls back to the real clock.
	Now func() libtime.DateTime
}

// realNow is the defensive fallback clock for members whose Now is nil
// (direct-construction callers and tests). The factory always sets Now
// via the WithCurrentDateTime option default, so this is only reached by
// callers that build UpstreamMember literals without a clock.
var realNow = func() libtime.DateTime { return libtime.DateTime(stdtime.Now()) }

// NewUpstreamPoolHandler returns a handler that dispatches each request
// to exactly one of members: a request carrying a non-empty session id
// (from the session middleware's context) is pinned to the same member
// every time via a weighted ring hash of the session id — deterministic
// and stateless, recomputable from the id, no session→member map — so
// the session's upstream prompt cache stays warm on that server. A
// request with an empty session id is sent to the least-loaded member
// (lowest in-flight/cap utilization by the per-upstream semaphore, or raw
// in-flight count when the member is uncapped), with
// round-robin tie-breaking among equally-loaded members so keyless
// floods spread instead of stacking on the first-declared member. A
// pinned session whose member has no free slot spills over to the
// least-utilized eligible sibling with a free slot instead of queueing
// while a sibling sits idle. A
// member whose time window does not contain "now", or whose weekday is
// not in its days set, is excluded from both selection paths — the ring
// and the least-loaded scan are computed over the eligible subset per
// request, so a member whose window closes mid-session stops receiving
// that session's requests immediately (spec 014 / 017). Each chosen
// dispatch emits a [route] session=<id> upstream=<url> glog V(3) detail
// line, gated by the handler's log sampler (at most once per 10s at V(3);
// unconditional at V(4)+ — DefaultSamplerFactory). Silent at the production
// default V(2).
//
// In a pool with a time-windowed member, a request still queued for its
// member's slot when the eligible set changes (the 18:00 switch) is handed
// back and selected again over the new eligible set, instead of waiting for
// a slot on a member whose window has closed.
func NewUpstreamPoolHandler(ctx context.Context, members []UpstreamMember) http.Handler {
	return NewUpstreamPoolHandlerWithSampler(
		ctx,
		members,
		liblog.DefaultSamplerFactory.Sampler(),
	)
}

// NewUpstreamPoolHandlerWithSampler is NewUpstreamPoolHandler with an
// explicit log sampler for the V(3) [route] detail lines.
func NewUpstreamPoolHandlerWithSampler(
	ctx context.Context,
	members []UpstreamMember,
	sampler liblog.Sampler,
) http.Handler {
	return NewUpstreamPoolHandlerWithOptions(ctx, members, sampler, false)
}

// NewUpstreamPoolHandlerWithOptions is NewUpstreamPoolHandlerWithSampler
// with the provider-level scheduling options: disableStickySessions turns
// off session pinning for this pool (every request goes to the
// least-utilized eligible member, even when members point at distinct
// upstream URLs). A 429 from one member is retried on another untried
// eligible member; only when every eligible member has answered 429 is the
// 429 returned to the client.
func NewUpstreamPoolHandlerWithOptions(
	ctx context.Context,
	members []UpstreamMember,
	sampler liblog.Sampler,
	disableStickySessions bool,
) http.Handler {
	windowed := false
	for _, m := range members {
		select {
		case <-ctx.Done():
			return &upstreamPoolHandler{
				members:       members,
				windowed:      windowed,
				sampler:       sampler,
				colocated:     colocatedPool(members),
				disableSticky: disableStickySessions,
			}
		default:
		}
		if m.Window != nil || m.Days != nil {
			windowed = true
		}
	}
	return &upstreamPoolHandler{
		members:       members,
		windowed:      windowed,
		sampler:       sampler,
		colocated:     colocatedPool(members),
		disableSticky: disableStickySessions,
	}
}

// colocatedPool reports whether every member of the pool resolves to the
// same upstream URL. A co-located pool (one proxy fronting one backend
// behind several API keys) shares the backend's prompt cache, so session
// pinning buys no cache warmth while it can pin a session onto a key whose
// upstream per-user bucket is already busy; such pools spread every request
// by current utilization instead. Pools whose members point at distinct
// upstream URLs keep session pinning.
func colocatedPool(members []UpstreamMember) bool {
	if len(members) < 2 {
		return false
	}
	for _, m := range members[1:] {
		if m.Upstream != members[0].Upstream {
			return false
		}
	}
	return true
}

type upstreamPoolHandler struct {
	members []UpstreamMember
	// windowed is true when any member carries a window or a days set, i.e.
	// the eligible set can change while a request is queued.
	windowed bool
	// colocated is true when every member shares the same upstream URL; such
	// a pool spreads requests by current utilization instead of session
	// pinning (see colocatedPool).
	colocated bool
	// disableSticky turns off session pinning for this pool even when its
	// members point at distinct upstream URLs (provider stickySessions:
	// false).
	disableSticky bool
	// sampler gates the V(3) [route] detail lines (silent at the production
	// default V(2)) so a bumped verbosity does not log two lines per request.
	sampler liblog.Sampler
	// rr is the keyless round-robin tie-break counter. It is the only
	// mutable state in the handler; pinning itself is stateless.
	rr uint64
}

func (p *upstreamPoolHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sessionID := SessionIDFromContext(r.Context())
	// Buffer the request body only when a 429 retry is possible (more than
	// one member in the pool); a single-member pool never retries.
	var bodyBytes []byte
	bodyReplayable := false
	if len(p.members) > 1 {
		bodyBytes, bodyReplayable = bufferRequestBody(r)
	}
	tried := map[int]bool{}
	retrying := false
	var lastRetryable *retryCaptureWriter
	for {
		select {
		case <-r.Context().Done():
			// Client gone between a hand-back and the next selection: there
			// is no one left to serve.
			return
		default:
		}
		memberIndex, ok := p.nextMember(r.Context(), sessionID, retrying, tried)
		if !ok {
			// No untried eligible member remains (a bounce can remove the
			// last one): return the last upstream 429 instead of an empty
			// response.
			if lastRetryable != nil {
				lastRetryable.flush(w)
			}
			return
		}
		p.publishMemberIndex(r.Context(), memberIndex)
		member := p.members[memberIndex]
		p.logRoute(sessionID, member.Upstream)
		cw := newRetryCaptureWriter(w)
		req := attemptRequest(r, bodyBytes, bodyReplayable)
		bounced := p.dispatchMember(r.Context(), member, req, cw)
		if bounced {
			p.logReselect(sessionID, member.Upstream)
		}
		if bodyReplayable && cw.retryableTooManyRequests() {
			lastRetryable = cw
			tried[memberIndex] = true
			retrying = true
			if _, ok := p.leastLoadedExcluding(r.Context(), tried); !ok {
				cw.flush(w)
				return
			}
			continue
		}
		if bounced {
			continue
		}
		cw.flush(w)
		return
	}
}

// bufferRequestBody reads the request body once so a 429 retry on another
// member can replay it. It reports replayable=false when the body could not
// be read completely; the caller then does not retry, because a second
// attempt would replay a partial body. The partial bytes stay readable for
// the single attempt.
func bufferRequestBody(r *http.Request) ([]byte, bool) {
	if r.Body == nil {
		return nil, true
	}
	b, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	if err != nil {
		r.Body = io.NopCloser(bytes.NewReader(b))
		return nil, false
	}
	return b, true
}

// attemptRequest returns a request with a replayable body when the body was
// buffered, else the original request.
func attemptRequest(r *http.Request, bodyBytes []byte, replayable bool) *http.Request {
	if !replayable || r.Body == nil {
		return r
	}
	req := r.Clone(r.Context())
	req.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	req.ContentLength = int64(len(bodyBytes))
	return req
}

// nextMember returns the member index for the next attempt: the normal
// selection for the first attempt, or the least-utilized untried eligible
// member when retrying after a 429.
func (p *upstreamPoolHandler) nextMember(
	ctx context.Context,
	sessionID string,
	retrying bool,
	tried map[int]bool,
) (int, bool) {
	if retrying {
		return p.leastLoadedExcluding(ctx, tried)
	}
	return p.selectMember(ctx, sessionID), true
}

// publishMemberIndex writes the selected member's zero-based index into the
// per-request slot the model router injected (spec 016), so the router's
// [req] line can log provider=<name>/<index>. A request this handler never
// sees (refused by an outer gate, or a test stub with no pool) leaves
// selected false, and the router logs `/-`. A re-selected request
// overwrites it with the member that finally served it.
func (p *upstreamPoolHandler) publishMemberIndex(ctx context.Context, memberIndex int) {
	if slot := UpstreamIndexSlotFromContext(ctx); slot != nil {
		slot.index = memberIndex
		slot.selected = true
	}
}

func (p *upstreamPoolHandler) logRoute(sessionID, upstream string) {
	if bool(glog.V(3)) && (p.sampler == nil || p.sampler.IsSample()) {
		glog.V(3).Infof("[route] session=%s upstream=%s", sessionID, upstream)
	}
}

func (p *upstreamPoolHandler) logReselect(sessionID, upstream string) {
	if bool(glog.V(3)) && (p.sampler == nil || p.sampler.IsSample()) {
		glog.V(3).Infof(
			"[route] session=%s upstream=%s eligible set changed while queued, selecting again",
			sessionID,
			upstream,
		)
	}
}

// dispatchMember forwards req to member; it reports true when a queued
// request was bounced because the eligible set changed (windowed pools).
func (p *upstreamPoolHandler) dispatchMember(
	ctx context.Context,
	member UpstreamMember,
	req *http.Request,
	w http.ResponseWriter,
) bool {
	if !p.windowed {
		member.Handler.ServeHTTP(w, req)
		return false
	}
	eligible := p.eligibleIndices(ctx)
	signal := &reselectSignal{
		stale: func() bool {
			return !slices.Equal(p.eligibleIndices(ctx), eligible)
		},
	}
	member.Handler.ServeHTTP(w, req.WithContext(withReselect(ctx, signal)))
	return signal.Bounced()
}

// selectMember returns the index of the member that serves a request: the
// weighted ring-hash slot for a non-empty session id, or the least-loaded
// member (round-robin among ties) for an empty one. A co-located pool (all
// members share the same upstream URL) skips pinning and uses the
// least-loaded path for every request, because the shared backend makes
// cache warmth identical across members. All selection paths operate on
// the eligible subset only (spec 014).
//
// A session-pinned request whose pinned member has no free slot spills
// over immediately to the least-utilized eligible sibling that has a free
// slot, so it never queues while a sibling sits idle. When no sibling has
// a free slot (or no Free func is wired) the pinned member is returned and
// its own limiter queues as before.
func (p *upstreamPoolHandler) selectMember(ctx context.Context, sessionID string) int {
	if sessionID != "" && !p.colocated && !p.disableSticky {
		pinned := p.pinSlot(ctx, sessionID)
		if p.saturated(pinned) {
			if target, ok := p.spillTarget(ctx, pinned); ok {
				return target
			}
		}
		return pinned
	}
	return p.leastLoaded(ctx)
}

// saturated reports whether member i's concurrency limiter has no free
// slot right now. A nil Free func (uncapped member or direct-construction
// caller) reads as not saturated.
func (p *upstreamPoolHandler) saturated(i int) bool {
	f := p.members[i].Free
	return f != nil && !f()
}

// free reports whether member i can take a request without queueing: true
// when its Free func is nil (unknown/uncapped) or reports a free slot.
func (p *upstreamPoolHandler) free(i int) bool {
	f := p.members[i].Free
	return f == nil || f()
}

// spillTarget returns the least-utilized eligible member other than
// excluded that has a free slot, breaking ties by declaration order. ok is
// false when no sibling can take the request.
func (p *upstreamPoolHandler) spillTarget(ctx context.Context, excluded int) (int, bool) {
	target := -1
	targetNum, targetDen := 0, 1
	for _, mi := range p.eligibleIndices(ctx) {
		select {
		case <-ctx.Done():
			return 0, false
		default:
		}
		if mi == excluded || !p.free(mi) {
			continue
		}
		num, den := p.utilization(mi)
		if target == -1 || lessUtilized(num, den, targetNum, targetDen) {
			target = mi
			targetNum, targetDen = num, den
		}
	}
	return target, target != -1
}

// utilization returns member i's load as a numerator/denominator pair:
// InFlight/Cap for a capped member, InFlight/1 for an uncapped one (raw
// count fallback).
func (p *upstreamPoolHandler) utilization(i int) (int, int) {
	den := p.members[i].Cap
	if den <= 0 {
		den = 1
	}
	return p.inFlight(i), den
}

// lessUtilized reports whether ratio iNum/iDen is smaller than jNum/jDen,
// compared by cross-multiplication so no floating point is involved.
func lessUtilized(iNum, iDen, jNum, jDen int) bool {
	return int64(iNum)*int64(jDen) < int64(jNum)*int64(iDen)
}

// equalUtilization reports whether ratio iNum/iDen equals jNum/jDen.
func equalUtilization(iNum, iDen, jNum, jDen int) bool {
	return int64(iNum)*int64(jDen) == int64(jNum)*int64(iDen)
}

// memberEligible reports whether member i is eligible for a dispatch; see
// UpstreamMember.Eligible.
func (p *upstreamPoolHandler) memberEligible(i int) bool {
	return p.members[i].Eligible()
}

// Eligible reports whether the member is eligible for a dispatch right now:
// (window absent OR window.Contains(now)) AND (days absent OR
// days.Contains(now)). The clock is read only when the member carries a
// window or a days set; a member with neither is always eligible,
// byte-for-byte today (spec 014 / 017). The pool handler's selection and
// the ccrouter_provider_limit collector both call it, so the exported limit
// is computed from the same eligibility rule that routes requests.
func (m UpstreamMember) Eligible() bool {
	if m.Window == nil && m.Days == nil {
		return true
	}
	now := m.Now
	if now == nil {
		now = realNow
	}
	if m.Window != nil && !m.Window.Contains(now()) {
		return false
	}
	if m.Days != nil && !m.Days.Contains(now(), m.Window) {
		return false
	}
	return true
}

// eligibleIndices returns the indices of members eligible right now.
func (p *upstreamPoolHandler) eligibleIndices(ctx context.Context) []int {
	idx := make([]int, 0, len(p.members))
	for i := range p.members {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		if p.memberEligible(i) {
			idx = append(idx, i)
		}
	}
	return idx
}

// HasEligibleMember reports whether at least one pool member is
// eligible right now (spec 014 DB 4). A provider whose pool returns
// false is ineligible for the dispatch and the model router falls
// through to the next provider / default_provider.
func (p *upstreamPoolHandler) HasEligibleMember(ctx context.Context) bool {
	return len(p.eligibleIndices(ctx)) > 0
}

// pinSlot returns the member index that the weighted ring hash of
// sessionID maps to over the currently-eligible members: slot = FNV-1a 64
// over the id, mod the eligible total weight, then the first eligible
// member whose cumulative weight exceeds the slot. The same session id
// always yields the same index while the same members are eligible —
// recomputable from the id, no session→member map — so the session's
// upstream prompt cache stays warm on that server across restarts. A
// member whose window excludes "now" is not part of the ring, so a
// session pinned to it re-resolves to an eligible member on the next
// request (spec 014).
func (p *upstreamPoolHandler) pinSlot(ctx context.Context, sessionID string) int {
	idx := p.eligibleIndices(ctx)
	if len(idx) == 0 {
		return 0
	}
	total := 0
	cumulative := make([]int, len(idx))
	for i, mi := range idx {
		total += p.members[mi].Weight
		cumulative[i] = total
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(sessionID))
	// #nosec G115 -- weights are config-validated positive ints; the
	// int->uint64 conversion is overflow-safe.
	slot := h.Sum64() % uint64(total)
	for i, c := range cumulative {
		select {
		case <-ctx.Done():
			return 0
		default:
		}
		// #nosec G115 -- see above.
		if uint64(c) > slot {
			return idx[i]
		}
	}
	return idx[len(idx)-1]
}

// leastLoaded returns the index of the currently-eligible member with the
// lowest utilization — InFlight/Cap for a capped member, the raw InFlight
// count for an uncapped one — breaking ties round-robin (the atomic rr
// counter, cycled by the tie count) so equally-loaded members share
// keyless traffic instead of stacking on the first-declared one. Members
// whose window excludes "now" are not considered (spec 014).
//
// Each eligible member's load and cap are read exactly once, into a
// snapshot: the count is a live semaphore gauge, so a second read while
// collecting the ties could observe a different value and leave no member
// matching the minimum — an empty tie slice, and a divide-by-zero on the
// modulo below. Every later step reads the snapshot, so the minimum is
// always present in it and the tie slice is never empty.
func (p *upstreamPoolHandler) leastLoaded(ctx context.Context) int {
	idx := p.eligibleIndices(ctx)
	if len(idx) == 0 {
		return 0
	}
	return p.leastLoadedAmong(ctx, idx)
}

// leastLoadedExcluding returns the least-utilized eligible member whose
// index is not in excluded, with round-robin tie-breaking. ok is false when
// every eligible member is excluded (all have already answered 429).
func (p *upstreamPoolHandler) leastLoadedExcluding(
	ctx context.Context,
	excluded map[int]bool,
) (int, bool) {
	eligible := p.eligibleIndices(ctx)
	idx := make([]int, 0, len(eligible))
	for _, mi := range eligible {
		if !excluded[mi] {
			idx = append(idx, mi)
		}
	}
	if len(idx) == 0 {
		return 0, false
	}
	return p.leastLoadedAmong(ctx, idx), true
}

// leastLoadedAmong returns the least-utilized member among idx (a non-empty
// list of eligible member indices), breaking ties round-robin.
func (p *upstreamPoolHandler) leastLoadedAmong(ctx context.Context, idx []int) int {
	nums := make([]int, len(idx))
	dens := make([]int, len(idx))
	for i, mi := range idx {
		select {
		case <-ctx.Done():
			return 0
		default:
		}
		nums[i], dens[i] = p.utilization(mi)
	}
	minIdx := 0
	for i := 1; i < len(idx); i++ {
		select {
		case <-ctx.Done():
			return 0
		default:
		}
		if lessUtilized(nums[i], dens[i], nums[minIdx], dens[minIdx]) {
			minIdx = i
		}
	}
	ties := make([]int, 0, len(idx))
	for i := range idx {
		select {
		case <-ctx.Done():
			return 0
		default:
		}
		if equalUtilization(nums[i], dens[i], nums[minIdx], dens[minIdx]) {
			ties = append(ties, idx[i])
		}
	}
	rr := atomic.AddUint64(&p.rr, 1)
	return ties[(rr-1)%uint64(len(ties))]
}

// inFlight returns member i's current in-flight count, treating a nil
// InFlight (an uncapped member — the production default until the
// concurrency limiter is wired into the member) as 0.
func (p *upstreamPoolHandler) inFlight(i int) int {
	if f := p.members[i].InFlight; f != nil {
		return f()
	}
	return 0
}

// retryCaptureWriter buffers a 429 response so the pool handler can retry
// the request on another member instead of returning the 429 to the client.
// Every non-429 response is passed through to the underlying writer as it
// is written, preserving streaming. Unwrap exposes the underlying writer to
// http.NewResponseController (Flusher/Hijacker).
type retryCaptureWriter struct {
	underlying http.ResponseWriter
	header     http.Header
	status     int
	body       bytes.Buffer
	passed     bool
	wrote      bool
}

func newRetryCaptureWriter(w http.ResponseWriter) *retryCaptureWriter {
	return &retryCaptureWriter{underlying: w, header: make(http.Header)}
}

func (c *retryCaptureWriter) Header() http.Header { return c.header }

func (c *retryCaptureWriter) WriteHeader(status int) {
	if c.wrote {
		return
	}
	// An interim 1xx response (103 Early Hints, 100 Continue, ...) is not the
	// final response: forward it immediately without latching, so the final
	// status, headers and 429 failover still work. 101 Switching Protocols is
	// final for HTTP/1.1 and takes the normal path.
	if status >= 100 && status <= 199 && status != http.StatusSwitchingProtocols {
		c.copyHeader()
		c.underlying.WriteHeader(status)
		return
	}
	c.wrote = true
	c.status = status
	if status != http.StatusTooManyRequests {
		c.passThrough()
		c.underlying.WriteHeader(status)
	}
}

func (c *retryCaptureWriter) Write(p []byte) (int, error) {
	if !c.wrote {
		c.WriteHeader(http.StatusOK)
	}
	if c.passed {
		return c.underlying.Write(p)
	}
	return c.body.Write(p)
}

func (c *retryCaptureWriter) passThrough() {
	c.passed = true
	c.copyHeader()
}

// copyHeader copies the handler's headers onto the underlying writer without
// clearing headers an outer middleware set there.
func (c *retryCaptureWriter) copyHeader() {
	dst := c.underlying.Header()
	for k, vs := range c.header {
		dst.Del(k)
		for _, v := range vs {
			dst.Add(k, v)
		}
	}
}

// retryableTooManyRequests reports whether the member's response is an
// upstream 429 that another member may succeed on. A router-local 429 — the
// concurrency limiter's queue timeout, the cold-start gate, the circuit
// breaker, the throttle gate, whose bodies isRouterMade429Body knows — is not
// retried: those gates are shared by the whole provider, so retrying on
// another member would only multiply the wait.
func (c *retryCaptureWriter) retryableTooManyRequests() bool {
	return c.wrote && c.status == http.StatusTooManyRequests &&
		!isRouterMade429Body(c.body.String())
}

// Flush implements http.Flusher for http.NewResponseController. A buffered
// 429 is not flushed — flushing would commit its headers to the client
// before the pool decides whether to retry. A passed-through response
// flushes the underlying writer through http.NewResponseController, which
// unwraps the middleware chain instead of requiring it to implement
// http.Flusher directly.
func (c *retryCaptureWriter) Flush() {
	if !c.passed {
		return
	}
	_ = http.NewResponseController(c.underlying).Flush()
}

// flush writes the final response to the underlying writer. A passed-through
// response was already written; a buffered 429 is written now.
func (c *retryCaptureWriter) flush(w http.ResponseWriter) {
	if c.passed {
		return
	}
	if !c.wrote {
		c.WriteHeader(http.StatusOK)
		return
	}
	c.passThrough()
	w.WriteHeader(c.status)
	// #nosec G705 -- upstream response body is proxied verbatim, not rendered as HTML.
	_, _ = w.Write(c.body.Bytes())
}

// Unwrap exposes the underlying writer to http.NewResponseController.
func (c *retryCaptureWriter) Unwrap() http.ResponseWriter { return c.underlying }
