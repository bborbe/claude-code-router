// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkg_test

import (
	"context"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	pkgcfg "github.com/bborbe/claude-code-router/pkg"
)

var _ = Describe("Provider stickySessions", func() {
	var dir string

	BeforeEach(func() {
		var err error
		dir, err = os.MkdirTemp("", "claude-code-router-sticky-")
		Expect(err).NotTo(HaveOccurred())
	})

	AfterEach(func() {
		_ = os.RemoveAll(dir)
	})

	write := func(yaml string) string {
		p := filepath.Join(dir, "config.yaml")
		Expect(os.WriteFile(p, []byte(yaml), 0o600)).To(Succeed())
		return p
	}

	It("parses stickySessions: false and reports pinning disabled", func() {
		p := write(`
router:
  default_provider: pool
providers:
  pool:
    models: ["m*"]
    stickySessions: false
    upstreams:
      - upstream: https://a.example
      - upstream: https://b.example
`)
		cfg, err := pkgcfg.Load(context.Background(), p)
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.Providers["pool"].StickySessions).NotTo(BeNil())
		Expect(*cfg.Providers["pool"].StickySessions).To(BeFalse())
		Expect(cfg.Providers["pool"].StickySessionsEnabled()).To(BeFalse())
	})

	It("defaults to pinning enabled when stickySessions is absent", func() {
		p := write(`
router:
  default_provider: pool
providers:
  pool:
    models: ["m*"]
    upstreams:
      - upstream: https://a.example
      - upstream: https://b.example
`)
		cfg, err := pkgcfg.Load(context.Background(), p)
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.Providers["pool"].StickySessions).To(BeNil())
		Expect(cfg.Providers["pool"].StickySessionsEnabled()).To(BeTrue())
	})
})
