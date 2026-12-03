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
	"github.com/bborbe/claude-code-router/pkg/codex"
)

var _ = Describe("codex provider config", func() {
	load := func(provider string) (*pkgcfg.Config, error) {
		path := filepath.Join(GinkgoT().TempDir(), "config.yaml")
		yaml := "router:\n  default_provider: codex\nproviders:\n  codex:\n" + provider
		Expect(os.WriteFile(path, []byte(yaml), 0o600)).To(Succeed())
		return pkgcfg.Load(context.Background(), path)
	}

	It("defaults the upstream to the ChatGPT Codex backend", func() {
		cfg, err := load(
			"    type: codex\n    codexAuthFile: ~/codex.json\n    models: [\"gpt-*\"]\n",
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.Providers["codex"].UpstreamList()[0].Upstream).
			To(Equal(codex.DefaultUpstream))
	})

	It("requires codexAuthFile for type codex", func() {
		_, err := load("    type: codex\n    models: [\"gpt-*\"]\n")
		Expect(err).To(MatchError(ContainSubstring("requires codexAuthFile")))
	})

	It("rejects codexAuthFile without type codex", func() {
		_, err := load(
			"    upstream: https://x\n    codexAuthFile: /tmp/a.json\n    models: [\"gpt-*\"]\n",
		)
		Expect(err).To(MatchError(ContainSubstring("requires type: codex")))
	})

	It("rejects an unknown type", func() {
		_, err := load("    type: openai\n    upstream: https://x\n    models: [\"gpt-*\"]\n")
		Expect(err).To(MatchError(ContainSubstring("unknown type")))
	})
})
