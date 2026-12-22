// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"sync"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("SlotRegistry", func() {
	var registry *SlotRegistry

	BeforeEach(func() {
		registry = NewSlotRegistry()
	})

	// commit plans the caps as consecutive slots of one group.
	commit := func(caps ...int) []*Slot {
		plan := registry.Plan()
		slots := make([]*Slot, len(caps))
		for i, limit := range caps {
			slots[i] = plan.Slot("key", limit)
		}
		plan.Commit()
		return slots
	}

	It("returns the same slot to a later plan", func() {
		first := commit(1)[0]
		Expect(first.tryAcquire()).To(BeTrue())
		second := commit(2)[0]
		Expect(second).To(BeIdenticalTo(first))
		Expect(second.InFlight()).To(Equal(1))
		Expect(second.Limit()).To(Equal(2))
	})

	It("changes nothing before Commit", func() {
		slot := commit(1)[0]
		registry.Plan().Slot("key", 5)
		Expect(slot.Limit()).To(Equal(1))
	})

	It("checks each slot's own cap against the shared count", func() {
		slots := commit(1, 3)
		Expect(slots[1].tryAcquire()).To(BeTrue())
		Expect(slots[0].tryAcquire()).To(BeFalse())
		Expect(slots[0].Available()).To(BeFalse())
		Expect(slots[1].Available()).To(BeTrue())
		Expect(slots[0].InFlight()).To(Equal(0))
		Expect(slots[1].InFlight()).To(Equal(1))
	})

	It("does not let a waiter at its cap hold back a sibling with room", func() {
		slots := commit(1, 2)
		Expect(slots[1].tryAcquire()).To(BeTrue())
		Expect(slots[1].tryAcquire()).To(BeTrue())
		small := slots[0].enqueue()
		large := slots[1].enqueue()
		slots[1].release()
		Expect(large.granted).To(BeClosed())
		Expect(small.granted).NotTo(BeClosed())
		slots[1].release()
		slots[1].release()
		Expect(small.granted).To(BeClosed())
	})

	It("admits waiters longest-waiting first", func() {
		slot := commit(1)[0]
		Expect(slot.tryAcquire()).To(BeTrue())
		first := slot.enqueue()
		second := slot.enqueue()
		slot.release()
		Expect(first.granted).To(BeClosed())
		Expect(second.granted).NotTo(BeClosed())
	})

	It("gives the slot back when a waiter abandons after it was granted", func() {
		slot := commit(1)[0]
		Expect(slot.tryAcquire()).To(BeTrue())
		first := slot.enqueue()
		second := slot.enqueue()
		slot.release()
		Expect(first.granted).To(BeClosed())
		slot.abandon(first)
		Expect(second.granted).To(BeClosed())
		Expect(slot.InFlight()).To(Equal(1))
	})

	It("forgets a waiter that abandons before it was granted", func() {
		slot := commit(1)[0]
		Expect(slot.tryAcquire()).To(BeTrue())
		slot.abandon(slot.enqueue())
		slot.release()
		Expect(slot.InFlight()).To(Equal(0))
		Expect(slot.Available()).To(BeTrue())
	})

	It("caps the slot of a removed member by the group's last planned slot", func() {
		slots := commit(1, 9)
		commit(2)
		Expect(slots[1].Limit()).To(Equal(2))
	})

	It("never exceeds the largest cap in force while caps change under load", func() {
		slot := commit(8)[0]
		var running, peak atomic.Int32
		var wg sync.WaitGroup
		for i := 0; i < 40; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for n := 0; n < 200; n++ {
					if !slot.tryAcquire() {
						w := slot.enqueue()
						if n%5 == 0 {
							slot.abandon(w)
							continue
						}
						<-w.granted
					}
					now := running.Add(1)
					for p := peak.Load(); now > p && !peak.CompareAndSwap(p, now); p = peak.Load() {
					}
					running.Add(-1)
					slot.release()
				}
			}()
		}
		for i := 0; i < 200; i++ {
			commit(1 + i%8)
		}
		wg.Wait()
		Expect(peak.Load()).To(BeNumerically("<=", 8))
		Expect(slot.InFlight()).To(Equal(0))
	})
})
