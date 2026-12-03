// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/codex_claude_compat_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"github.com/MoeForge/moego/ojson"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func compatPayload(sigJSON string) []byte {
	return []byte(
		`{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"reason","signature":` + sigJSON + `}]}]}`,
	)
}

var _ = Describe("ConvertClaudeRequestToCodexWithCompat", func() {
	It("preserves empty thinking", func() {
		payload := []byte(
			`{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"reason","signature":""}]}]}`,
		)

		withoutCompat, _ := ConvertClaudeRequestToCodex("deepseek-v4", payload, false)
		Expect(ojson.GetBytesNoCopy(withoutCompat, "input.#").Int()).To(BeZero(),
			"default translation preserved empty-signature thinking: %s", withoutCompat)

		withCompat, _ := ConvertClaudeRequestToCodexWithCompat("deepseek-v4", payload, false)
		Expect(ojson.GetBytesNoCopy(withCompat, "input.0.type").Exists()).To(BeTrue(),
			"compat translation missing reasoning item: %s", withCompat)
		Expect(ojson.GetBytesNoCopy(withCompat, "input.0.type").String()).To(Equal("reasoning"),
			"compat translation missing reasoning item: %s", withCompat)
		Expect(ojson.GetBytesNoCopy(withCompat, "input.0.encrypted_content").Exists()).To(BeTrue(),
			"compat translation missing empty encrypted_content: %s", withCompat)
	})

	It("handles unknown thinking signatures", func() {
		const unknownSig = "opaque-encrypted-reasoning-token-xyz"
		unknownPayload := compatPayload(`"` + unknownSig + `"`)

		withCompatNonStream, _ := ConvertClaudeRequestToCodexWithCompat(
			"deepseek-v4",
			unknownPayload,
			false,
		)
		Expect(
			ojson.GetBytesNoCopy(withCompatNonStream, "input.0.type").String(),
		).To(Equal("reasoning"),
			"compat non-stream translation failed to preserve unknown signature: %s", withCompatNonStream)
		Expect(
			ojson.GetBytesNoCopy(withCompatNonStream, "input.0.encrypted_content").String(),
		).To(Equal(unknownSig),
			"compat non-stream translation failed to preserve unknown signature: %s", withCompatNonStream)

		withCompatStream, _ := ConvertClaudeRequestToCodexWithCompat(
			"deepseek-v4",
			unknownPayload,
			true,
		)
		Expect(
			ojson.GetBytesNoCopy(withCompatStream, "input.0.type").String(),
		).To(Equal("reasoning"),
			"compat stream translation failed to preserve unknown signature: %s", withCompatStream)
		Expect(
			ojson.GetBytesNoCopy(withCompatStream, "input.0.encrypted_content").String(),
		).To(Equal(unknownSig),
			"compat stream translation failed to preserve unknown signature: %s", withCompatStream)

		withoutCompatNonStream, _ := ConvertClaudeRequestToCodex(
			"deepseek-v4",
			unknownPayload,
			false,
		)
		Expect(ojson.GetBytesNoCopy(withoutCompatNonStream, "input.#").Int()).To(BeZero(),
			"non-compat translation unexpectedly preserved unknown signature: %s", withoutCompatNonStream)

		withoutCompatStream, _ := ConvertClaudeRequestToCodex("deepseek-v4", unknownPayload, true)
		Expect(ojson.GetBytesNoCopy(withoutCompatStream, "input.#").Int()).To(BeZero(),
			"non-compat stream translation unexpectedly preserved unknown signature: %s", withoutCompatStream)

		const claudeSig = "CAISqwIKiAEIEBgCKkBHRlRBsNiptQUWfPoOhuQKwi5LnncZVO9bB5jqOs76D7uBtgktML0zqJtNmLHXHHcgD6lk4MQu4QBXzFd1lbC3Mg5jbGF1ZGUtZmFibGUtNTgBQgh0aGlua2luZ1okZDk3NDM5NzUtNGJiMC00OTM2LTllMjgtZDViMGQyMWJkYzQ4EgxCGh+XVFFFeySAjtAaDL/A1LltGu6MMJ+eXSIwsN0oBpDrqLv22UBfkMnTotnIbkvkOyb9xZHgigG6OZVHaI3gThm+maLKmgO5PrFLKlDFYp+YZksy/wKwszJlnLTPzAK+NUlfzagOE1ymtZTXhAYK260XyFYmg/te/C231+Fr/hoX+EJoUBnrn0gD7hqMISOT+TaFEuOXYsN517GfaxgB"
		claudePayload := compatPayload(`"` + claudeSig + `"`)
		claudeCompat, _ := ConvertClaudeRequestToCodexWithCompat(
			"deepseek-v4",
			claudePayload,
			false,
		)
		Expect(ojson.GetBytesNoCopy(claudeCompat, "input.#").Int()).To(BeZero(),
			"compat translation unexpectedly preserved valid Claude signature: %s", claudeCompat)

		gptRawSig := validCodexReasoningSignature()
		gptPayload := compatPayload(`"gpt#` + gptRawSig + `"`)
		gptCompat, _ := ConvertClaudeRequestToCodexWithCompat("deepseek-v4", gptPayload, false)
		Expect(ojson.GetBytesNoCopy(gptCompat, "input.0.type").String()).To(Equal("reasoning"),
			"compat translation failed to normalize gpt# signature: %s", gptCompat)
		Expect(
			ojson.GetBytesNoCopy(gptCompat, "input.0.encrypted_content").String(),
		).To(Equal(gptRawSig),
			"compat translation failed to normalize gpt# signature: %s", gptCompat)

		for _, tc := range []struct{ kind, sig string }{
			{"int", `12345`},
			{"object", `{"opaque":"data"}`},
			{"bool", `true`},
			{"array", `["arr"]`},
		} {
			result, _ := ConvertClaudeRequestToCodexWithCompat(
				"deepseek-v4",
				compatPayload(tc.sig),
				false,
			)
			Expect(ojson.GetBytesNoCopy(result, "input.#").Int()).To(BeZero(),
				"compat translation unexpectedly preserved non-string %s signature: %s", tc.kind, result)
		}
	})

	It("preserves message flushing and escaped unknown signature", func() {
		const escapedSig = "enc:\"token\"\\with\\unicode-\u4e00"
		escapedPayload := []byte(
			`{"messages":[{"role":"assistant","content":[{"type":"text","text":"before"},{"type":"thinking","thinking":"reason","signature":"enc:\"token\"\\with\\unicode-\u4e00"},{"type":"text","text":"after"}]}]}`,
		)

		withCompat, _ := ConvertClaudeRequestToCodexWithCompat("deepseek-v4", escapedPayload, false)
		Expect(ojson.GetBytesNoCopy(withCompat, "input.#").Int()).To(BeEquivalentTo(3),
			"compat translation expected 3 items after message flush, got: %s", withCompat)
		Expect(ojson.GetBytesNoCopy(withCompat, "input.0.role").String()).To(Equal("assistant"),
			"first item unexpected: %s", withCompat)
		Expect(
			ojson.GetBytesNoCopy(withCompat, "input.0.content.0.text").String(),
		).To(Equal("before"),
			"first item unexpected: %s", withCompat)
		Expect(ojson.GetBytesNoCopy(withCompat, "input.1.type").String()).To(Equal("reasoning"),
			"second item unexpected reasoning signature: %s", withCompat)
		Expect(
			ojson.GetBytesNoCopy(withCompat, "input.1.encrypted_content").String(),
		).To(Equal(escapedSig),
			"second item unexpected reasoning signature: %s", withCompat)
		Expect(ojson.GetBytesNoCopy(withCompat, "input.2.role").String()).To(Equal("assistant"),
			"third item unexpected: %s", withCompat)
		Expect(
			ojson.GetBytesNoCopy(withCompat, "input.2.content.0.text").String(),
		).To(Equal("after"),
			"third item unexpected: %s", withCompat)
	})

	It("handles whitespace and null signatures", func() {
		whitespaceCompat, _ := ConvertClaudeRequestToCodexWithCompat(
			"deepseek-v4",
			compatPayload(`"   "`),
			false,
		)
		Expect(
			ojson.GetBytesNoCopy(whitespaceCompat, "input.0.type").String(),
		).To(Equal("reasoning"),
			"compat translation failed to preserve whitespace signature via empty fallback: %s", whitespaceCompat)
		Expect(
			ojson.GetBytesNoCopy(whitespaceCompat, "input.0.encrypted_content").String(),
		).To(Equal("   "),
			"compat translation failed to preserve whitespace signature via empty fallback: %s", whitespaceCompat)

		nullCompat, _ := ConvertClaudeRequestToCodexWithCompat(
			"deepseek-v4",
			compatPayload(`null`),
			false,
		)
		Expect(ojson.GetBytesNoCopy(nullCompat, "input.0.type").String()).To(Equal("reasoning"),
			"compat translation failed to preserve null signature via empty fallback: %s", nullCompat)
		Expect(ojson.GetBytesNoCopy(nullCompat, "input.0.encrypted_content").String()).To(BeEmpty(),
			"compat translation failed to preserve null signature via empty fallback: %s", nullCompat)
	})
})
