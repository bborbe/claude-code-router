// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"slices"
	"sync"
)

// SlotRegistry owns the in-flight counts and caps every concurrency limiter
// admits against. It outlives a single handler tree: the factory passes the
// same registry to every rebuild, so requests still running on the tree a
// SIGHUP replaced stay counted, and a request still queued there follows the
// new cap instead of the one it queued under.
//
// Slots are grouped by key. All slots of one group share one in-flight count
// (one upstream + token, or one upstream host), while each slot keeps its
// own cap and its own share of the count. Groups are never removed: there is
// one small entry per distinct upstream+token or host ever configured.
type SlotRegistry struct {
	mu     sync.Mutex
	groups map[string]*slotGroup
}

// NewSlotRegistry returns an empty registry.
func NewSlotRegistry() *SlotRegistry {
	return &SlotRegistry{groups: make(map[string]*slotGroup)}
}

// Plan starts collecting the slots of one handler tree. Nothing a running
// tree can observe changes until Commit, so a rebuild that fails halfway
// leaves the caps in force untouched.
func (r *SlotRegistry) Plan() *SlotPlan {
	return &SlotPlan{registry: r, caps: make(map[*slotGroup][]int)}
}

func (r *SlotRegistry) group(key string) *slotGroup {
	r.mu.Lock()
	defer r.mu.Unlock()
	g, ok := r.groups[key]
	if !ok {
		g = &slotGroup{}
		r.groups[key] = g
	}
	return g
}

// SlotPlan is the set of slots one handler tree uses, applied by Commit. It
// is used by one goroutine only.
type SlotPlan struct {
	registry *SlotRegistry
	caps     map[*slotGroup][]int
}

// Slot returns the next slot of the group named key, capped at limit once
// the plan is committed; limit <= 0 is unlimited. The n-th call for a key
// returns the group's n-th slot, which is how a rebuilt tree finds the slot
// its predecessor used.
func (p *SlotPlan) Slot(key string, limit int) *Slot {
	group := p.registry.group(key)
	index := len(p.caps[group])
	p.caps[group] = append(p.caps[group], limit)
	return group.slot(index)
}

// Commit puts the planned caps in force and admits every queued request a
// raised cap now has room for. A slot the plan no longer uses takes the cap
// of the group's last planned slot, so a request still queued on a removed
// pool member cannot exceed the new config either.
func (p *SlotPlan) Commit() {
	for group, caps := range p.caps {
		group.setCaps(caps)
	}
}

// newStandaloneSlot returns a slot that shares its count with nothing, for
// limiters constructed without a registry.
func newStandaloneSlot(limit int) *Slot {
	plan := NewSlotRegistry().Plan()
	slot := plan.Slot("", limit)
	plan.Commit()
	return slot
}

// slotGroup is one shared in-flight count and the requests waiting for it.
// mu guards every field here and in the group's slots.
type slotGroup struct {
	mu       sync.Mutex
	inFlight int
	slots    []*Slot
	waiters  []*slotWaiter // longest-waiting first
}

// slotWaiter is one queued request. granted is closed, under the group's
// lock, once the request holds a slot.
type slotWaiter struct {
	slot    *Slot
	granted chan struct{}
}

// Slot is one limiter's view of its group: its own cap checked against the
// shared count, plus how many of the running requests it admitted itself.
type Slot struct {
	group    *slotGroup
	limit    int
	inFlight int
}

func (g *slotGroup) slot(index int) *Slot {
	g.mu.Lock()
	defer g.mu.Unlock()
	for len(g.slots) <= index {
		g.slots = append(g.slots, &Slot{group: g})
	}
	return g.slots[index]
}

func (g *slotGroup) setCaps(caps []int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, slot := range g.slots {
		slot.limit = caps[min(i, len(caps)-1)]
	}
	g.grant()
}

// grant admits every waiter that now has room, longest-waiting first. A
// waiter whose own cap is still reached is skipped, not waited for: it must
// not hold back a sibling slot with a larger cap. The caller holds mu.
func (g *slotGroup) grant() {
	g.waiters = slices.DeleteFunc(g.waiters, func(w *slotWaiter) bool {
		if !w.slot.hasRoom() {
			return false
		}
		w.slot.take()
		close(w.granted)
		return true
	})
}

// hasRoom reports whether the shared count is below this slot's cap. The
// caller holds the group's mu.
func (s *Slot) hasRoom() bool {
	return s.limit <= 0 || s.group.inFlight < s.limit
}

// take counts one admitted request. The caller holds the group's mu.
func (s *Slot) take() {
	s.group.inFlight++
	s.inFlight++
}

// tryAcquire takes a slot if there is room right now.
func (s *Slot) tryAcquire() bool {
	s.group.mu.Lock()
	defer s.group.mu.Unlock()
	if !s.hasRoom() {
		return false
	}
	s.take()
	return true
}

// enqueue adds a waiter, admitting it at once if room appeared since the
// caller's tryAcquire. The caller must either see granted closed or call
// abandon.
func (s *Slot) enqueue() *slotWaiter {
	s.group.mu.Lock()
	defer s.group.mu.Unlock()
	w := &slotWaiter{slot: s, granted: make(chan struct{})}
	if s.hasRoom() {
		s.take()
		close(w.granted)
		return w
	}
	s.group.waiters = append(s.group.waiters, w)
	return w
}

// abandon withdraws a waiter that stopped waiting. If it was admitted in the
// same instant, the slot is given back.
func (s *Slot) abandon(w *slotWaiter) {
	s.group.mu.Lock()
	defer s.group.mu.Unlock()
	if i := slices.Index(s.group.waiters, w); i >= 0 {
		s.group.waiters = slices.Delete(s.group.waiters, i, i+1)
		return
	}
	s.giveBack()
}

// release ends one admitted request and hands its slot to the next waiter.
func (s *Slot) release() {
	s.group.mu.Lock()
	defer s.group.mu.Unlock()
	s.giveBack()
}

// giveBack uncounts one request and admits waiters. The caller holds the
// group's mu.
func (s *Slot) giveBack() {
	s.group.inFlight--
	s.inFlight--
	s.group.grant()
}

// InFlight returns the running requests this slot admitted, those admitted
// before a reload included. Requests of sibling slots are not included, so
// summing over a provider's members counts each request once.
func (s *Slot) InFlight() int {
	s.group.mu.Lock()
	defer s.group.mu.Unlock()
	return s.inFlight
}

// Available reports whether a request would be admitted right now, i.e.
// whether the group's shared count is below this slot's cap.
func (s *Slot) Available() bool {
	s.group.mu.Lock()
	defer s.group.mu.Unlock()
	return s.hasRoom()
}

// Limit returns the cap in force; <= 0 is unlimited.
func (s *Slot) Limit() int {
	s.group.mu.Lock()
	defer s.group.mu.Unlock()
	return s.limit
}
