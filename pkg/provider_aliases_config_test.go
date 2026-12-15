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

var _ = Describe("Provider aliases config", func() {
	writeConfig := func(yaml string) string {
		dir := GinkgoT().TempDir()
		p := filepath.Join(dir, "config.yaml")
		Expect(os.WriteFile(p, []byte(yaml), 0o600)).To(Succeed())
		return p
	}

	It("loads provider aliases and ignoreGlobalAliases", func() {
		p := writeConfig(`
router:
  default_provider: anthropic-subscription
providers:
  anthropic-subscription:
    upstream: https://api.anthropic.com
    models: ["claude-*"]
  anthropic-apikey:
    upstream: https://api.anthropic.com
    token: key
    ignoreGlobalAliases: true
    aliases:
      opus: claude-opus-5-5
    models: ["claude-*"]
aliases:
  claude-opus-5-5: deepseek-v4-flash-max[1m]
`)
		cfg, err := pkgcfg.Load(context.Background(), p)
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.Providers["anthropic-apikey"].IgnoreGlobalAliases).To(BeTrue())
		Expect(cfg.Providers["anthropic-apikey"].Aliases).To(Equal(map[string]string{
			"opus": "claude-opus-5-5",
		}))
		Expect(cfg.Providers["anthropic-subscription"].IgnoreGlobalAliases).To(BeFalse())
		Expect(cfg.Providers["anthropic-subscription"].Aliases).To(BeEmpty())
	})

	It("accepts a provider alias target that matches no provider models glob", func() {
		p := writeConfig(`
router:
  default_provider: anthropic-subscription
providers:
  anthropic-subscription:
    upstream: https://api.anthropic.com
    models: ["claude-*"]
  anthropic-apikey:
    upstream: https://api.anthropic.com
    token: key
    aliases:
      opus: claude-opus-5-5
    models: ["claude-*"]
`)
		_, err := pkgcfg.Load(context.Background(), p)
		Expect(err).NotTo(HaveOccurred())
	})

	It("rejects a provider alias key colliding with a provider name", func() {
		p := writeConfig(`
router:
  default_provider: anthropic-subscription
providers:
  anthropic-subscription:
    upstream: https://api.anthropic.com
    aliases:
      anthropic-apikey: claude-opus-5-5
    models: ["claude-*"]
  anthropic-apikey:
    upstream: https://api.anthropic.com
    token: key
    models: ["claude-*"]
`)
		_, err := pkgcfg.Load(context.Background(), p)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("collides with provider name"))
	})
})
