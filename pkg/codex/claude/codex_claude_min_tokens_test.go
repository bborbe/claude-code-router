// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package claude

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = DescribeTable("ConvertClaudeRequestToCodex max_tokens clamp",
	func(maxTokens string, expected string) {
		in := []byte(
			`{"model":"gpt-6-luna","max_tokens":` + maxTokens + `,"messages":[{"role":"user","content":"hi"}]}`,
		)
		raw, err := ConvertClaudeRequestToCodex("gpt-6-luna", in, true)
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Contains(string(raw), expected)).To(BeTrue(), string(raw))
	},
	Entry("1 is clamped to 16", "1", `"max_output_tokens":16`),
	Entry("0 passes through", "0", `"max_output_tokens":0`),
	Entry("16 stays 16", "16", `"max_output_tokens":16`),
)
