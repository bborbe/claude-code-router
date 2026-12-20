// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"context"
	"hash/fnv"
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
	windowed := false
	for _, m := range members {
		select {
		case <-ctx.Done():
			return &upstreamPoolHandler{
				members:   members,
				windowed:  windowed,
				sampler:   sampler,
				colocated: colocatedPool(members),
			}
		default:
		}
		if m.Window != nil || m.Days != nil {
			windowed = true
		}
	}
	return &upstreamPoolHandler{
		members:   members,
		windowed:  windowed,
		sampler:   sampler,
		colocated: colocatedPool(members),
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
	// sampler gates the V(3) [route] detail lines (silent at the production
	// default V(2)) so a bumped verbosity does not log two lines per request.
	sampler liblog.Sampler
	// rr is the keyless round-robin tie-break counter. It is the only
	// mutable state in the handler; pinning itself is stateless.
	rr uint64
}

func (p *upstreamPoolHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sessionID := SessionIDFromContext(r.Context())
	for {
		select {
		case <-r.Context().Done():
			// Client gone between a hand-back and the next selection: there
			// is no one left to serve.
			return
		default:
		}
		eligible := p.eligibleIndices(r.Context())
		memberIndex := p.selectMember(r.Context(), sessionID)
		// Publish the selected member's zero-based index into the per-request
		// slot the model router injected (spec 016), so the router's [req]
		// line can log provider=<name>/<index>. A request this handler never
		// sees (refused by an outer gate, or a test stub with no pool) leaves
		// selected false, and the router logs `/-`. A re-selected request
		// overwrites it with the member that finally served it.
		if slot := UpstreamIndexSlotFromContext(r.Context()); slot != nil {
			slot.index = memberIndex
			slot.selected = true
		}
		member := p.members[memberIndex]
		if bool(glog.V(3)) && (p.sampler == nil || p.sampler.IsSample()) {
			glog.V(3).Infof("[route] session=%s upstream=%s", sessionID, member.Upstream)
		}
		if !p.windowed {
			member.Handler.ServeHTTP(w, r)
			return
		}
		signal := &reselectSignal{
			stale: func() bool {
				return !slices.Equal(p.eligibleIndices(r.Context()), eligible)
			},
		}
		member.Handler.ServeHTTP(w, r.WithContext(withReselect(r.Context(), signal)))
		if !signal.Bounced() {
			return
		}
		if bool(glog.V(3)) && (p.sampler == nil || p.sampler.IsSample()) {
			glog.V(3).Infof(
				"[route] session=%s upstream=%s eligible set changed while queued, selecting again",
				sessionID,
				member.Upstream,
			)
		}
	}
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
	if sessionID != "" && !p.colocated {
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
