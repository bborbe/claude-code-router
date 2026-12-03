// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/codex_claude_user_turn_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"context"
	"errors"
	"strings"

	"github.com/MoeForge/moego/ojson"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	translatorcommon "github.com/bborbe/claude-code-router/pkg/codex/internal/common"
)

const userTurnUpload = `{"type":"container_upload","file_id":"file-1"}`

var _ = DescribeTable("ConvertClaudeRequestToCodex refuses any emptied user turn",
	func(input, wantType string) {
		body, err := ConvertClaudeRequestToCodexWithCompat("m", []byte(input), false)
		var unsupported *translatorcommon.UnsupportedPartError
		Expect(errors.As(err, &unsupported)).To(BeTrue(),
			"err = %v, want unsupported content part: %s; body = %s", err, wantType, body)
		Expect(unsupported.Type).To(Equal(wantType),
			"err = %v, want unsupported content part: %s; body = %s", err, wantType, body)
		Expect(unsupported.StatusCode()).To(Equal(400),
			"err = %v, want unsupported content part: %s; body = %s", err, wantType, body)
		Expect(err.Error()).To(Equal("unsupported content part: " + wantType))
		Expect(ojson.ValidBytes(body)).To(BeTrue(), "body is not JSON: %q", body)
	},
	Entry(
		"history then attachment only",
		`{"model":"m","messages":[{"role":"user","content":"hello"},{"role":"assistant","content":[{"type":"text","text":"hi"}]},{"role":"user","content":[`+userTurnUpload+`]}]}`,
		"container_upload",
	),
	Entry(
		"system prompt and system reminder",
		`{"model":"m","system":"sys","messages":[{"role":"system","content":"reminder"},{"role":"user","content":[`+userTurnUpload+`]}]}`,
		"container_upload",
	),
	Entry(
		"emptied turn before a later text turn",
		`{"model":"m","messages":[{"role":"user","content":[`+userTurnUpload+`]},{"role":"assistant","content":[{"type":"text","text":"ok"}]},{"role":"user","content":"next"}]}`,
		"container_upload",
	),
	Entry(
		"document without bytes",
		`{"model":"m","messages":[{"role":"user","content":"hello"},{"role":"assistant","content":"hi"},{"role":"user","content":[{"type":"document","source":{"type":"file","file_id":"file-1"}}]}]}`,
		"document",
	),
)

var _ = Describe("ConvertClaudeRequestToCodex user turn", func() {
	It("keeps turn with text beside attachment", func() {
		input := []byte(
			`{"model":"m","messages":[{"role":"user","content":"hello"},{"role":"assistant","content":"hi"},{"role":"user","content":[{"type":"text","text":"keep me"},` + userTurnUpload + `]}]}`,
		)
		body, err := ConvertClaudeRequestToCodexWithCompat("m", input, false)
		Expect(err).NotTo(HaveOccurred())
		Expect(ojson.GetBytesNoCopy(body, "input.2.content.0.text").String()).
			To(Equal("keep me"), "text was lost: %s", body)
	})

	It("base64 document after history stays a file", func() {
		input := []byte(
			`{"model":"m","messages":[{"role":"user","content":"hello"},{"role":"assistant","content":"hi"},{"role":"user","content":[{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"JVBERi0xLjQK"}}]}]}`,
		)
		body, err := ConvertClaudeRequestToCodexWithCompat("m", input, false)
		Expect(err).NotTo(HaveOccurred())
		part := ojson.GetBytesNoCopy(body, "input.2.content.0")
		Expect(
			part.Get("type").String(),
		).To(Equal("input_file"), "part = %s, body = %s", part.Raw, body)
		Expect(part.Get("file_data").String()).To(Equal("data:application/pdf;base64,JVBERi0xLjQK"),
			"part = %s, body = %s", part.Raw, body)
	})

	DescribeTable("empty text does not hide an emptied user turn",
		func(input string) {
			body, err := ConvertClaudeRequestToCodexWithCompat("m", []byte(input), false)
			var unsupported *translatorcommon.UnsupportedPartError
			Expect(errors.As(err, &unsupported)).To(BeTrue(),
				"err = %v, want unsupported content part: container_upload; body = %s", err, body)
			Expect(unsupported.Type).To(Equal("container_upload"),
				"err = %v, want unsupported content part: container_upload; body = %s", err, body)
			Expect(unsupported.StatusCode()).To(Equal(400),
				"err = %v, want unsupported content part: container_upload; body = %s", err, body)
			Expect(ojson.ValidBytes(body)).To(BeTrue(), "body is not JSON: %q", body)
		},
		Entry(
			"array content",
			`{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":""},`+userTurnUpload+`]}]}`,
		),
		Entry(
			"after history",
			`{"model":"m","messages":[{"role":"user","content":"hello"},{"role":"assistant","content":"hi"},{"role":"user","content":[`+userTurnUpload+`,{"type":"text","text":""}]}]}`,
		),
	)

	It("non-empty text beside attachment still succeeds", func() {
		input := []byte(
			`{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":""},{"type":"text","text":"keep me"},` + userTurnUpload + `]}]}`,
		)
		body, err := ConvertClaudeRequestToCodexWithCompat("m", input, false)
		Expect(err).NotTo(HaveOccurred())
		Expect(ojson.GetBytesNoCopy(body, "input.0.content.1.text").String()).
			To(Equal("keep me"), "text was lost: %s", body)
	})
})

// claudeImageTurnToCodex translates a conversation of two history turns followed by
// a final user turn holding the given content parts.
func claudeImageTurnToCodex(finalContent string) requestEnvelope {
	input := `{"model":"m","messages":[{"role":"user","content":"a"},{"role":"assistant","content":"b"},{"role":"user","content":[` + finalContent + `]}]}`
	return translateRequestEnvelope(
		context.Background(),
		formatClaude,
		formatCodex,
		requestEnvelope{
			Format: formatClaude,
			Model:  "m",
			Body:   []byte(input),
		},
	)
}

var _ = Describe("Claude to Codex image turns", func() {
	DescribeTable("image-only turn keeps the image",
		func(source, field, want string) {
			envelope := claudeImageTurnToCodex(`{"type":"image","source":` + source + `}`)
			Expect(envelope.Err).NotTo(HaveOccurred(), "body = %s", envelope.Body)
			part := ojson.GetBytesNoCopy(envelope.Body, "input.2.content.0")
			Expect(part.Get("type").String()).To(Equal("input_image"),
				"part = %s, body = %s", part.Raw, envelope.Body)
			Expect(part.Get(field).String()).To(Equal(want),
				"part = %s, body = %s", part.Raw, envelope.Body)
		},
		Entry("base64",
			`{"type":"base64","media_type":"image/png","data":"aGVsbG8="}`,
			"image_url",
			"data:image/png;base64,aGVsbG8="),
		Entry("http url",
			`{"type":"url","url":"https://example.test/a.png"}`,
			"image_url",
			"https://example.test/a.png"),
		Entry("file id",
			`{"type":"file","file_id":"file-1"}`,
			"file_id",
			"file-1"),
	)

	DescribeTable("unrepresentable image-only turn is refused",
		func(source string) {
			envelope := claudeImageTurnToCodex(`{"type":"image","source":` + source + `}`)
			var unsupported *translatorcommon.UnsupportedPartError
			Expect(errors.As(envelope.Err, &unsupported)).To(BeTrue(),
				"envelope.Err = %v, want unsupported content part: image; body = %s",
				envelope.Err, envelope.Body)
			Expect(unsupported.Type).To(Equal("image"),
				"envelope.Err = %v, want unsupported content part: image; body = %s",
				envelope.Err, envelope.Body)
			Expect(unsupported.StatusCode()).To(Equal(400),
				"envelope.Err = %v, want unsupported content part: image; body = %s",
				envelope.Err, envelope.Body)
			Expect(envelope.Err.Error()).To(Equal("unsupported content part: image"))
		},
		Entry("non http url",
			`{"type":"url","url":"ftp://example.test/a.png"}`),
		Entry("empty url",
			`{"type":"url","url":""}`),
		Entry("file no id",
			`{"type":"file"}`),
		Entry("unknown kind",
			`{"type":"unknown"}`),
		Entry("base64 no data",
			`{"type":"base64","media_type":"image/png","data":""}`),
	)

	It("unrepresentable image beside text still succeeds", func() {
		envelope := claudeImageTurnToCodex(
			`{"type":"text","text":"keep me"},{"type":"image","source":{"type":"file"}}`,
		)
		Expect(envelope.Err).NotTo(HaveOccurred(), "body = %s", envelope.Body)
		Expect(ojson.GetBytesNoCopy(envelope.Body, "input.2.content.0.text").String()).
			To(Equal("keep me"), "text was lost: %s", envelope.Body)
	})

	It("empty text does not hide an unrepresentable image", func() {
		envelope := claudeImageTurnToCodex(
			`{"type":"text","text":""},{"type":"image","source":{"type":"file"}}`,
		)
		var unsupported *translatorcommon.UnsupportedPartError
		Expect(errors.As(envelope.Err, &unsupported)).To(BeTrue(),
			"envelope.Err = %v, want unsupported content part: image; body = %s",
			envelope.Err, envelope.Body)
		Expect(unsupported.Type).To(Equal("image"),
			"envelope.Err = %v, want unsupported content part: image; body = %s",
			envelope.Err, envelope.Body)
	})

	It("document text content and URL sources", func() {
		envelope := claudeImageTurnToCodex(
			`{"type":"document","title":"note.txt","context":"secret note","source":{"type":"text","media_type":"text/plain","data":"Secret codeword: ORANGE-42"}},{"type":"text","text":"What is the secret codeword?"}`,
		)
		Expect(envelope.Err).NotTo(HaveOccurred(), "body = %s", envelope.Body)
		parts := ojson.GetBytesNoCopy(envelope.Body, "input.2.content").Array()
		Expect(parts).To(HaveLen(2), "got %d parts, want 2: %s", len(parts), envelope.Body)
		Expect(strings.Contains(parts[0].Get("text").String(), "ORANGE-42") &&
			strings.Contains(parts[0].Get("text").String(), "note.txt")).
			To(BeTrue(), "document text was dropped: %s", envelope.Body)

		contentEnv := claudeImageTurnToCodex(
			`{"type":"document","title":"bundle","context":"mixed","source":{"type":"content","content":[{"type":"text","text":"inside doc"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGVsbG8="}}]}}`,
		)
		Expect(contentEnv.Err).NotTo(HaveOccurred(), "content document body = %s", contentEnv.Body)
		cParts := ojson.GetBytesNoCopy(contentEnv.Body, "input.2.content").Array()
		var sawText, sawImage bool
		for _, p := range cParts {
			if strings.Contains(p.Get("text").String(), "inside doc") {
				sawText = true
			}
			if p.Get("type").String() == "input_image" &&
				p.Get("image_url").String() == "data:image/png;base64,aGVsbG8=" {
				sawImage = true
			}
		}
		Expect(sawText).To(BeTrue(), "content document lost text: %s", contentEnv.Body)
		Expect(sawImage).To(BeTrue(), "content document lost image: %s", contentEnv.Body)

		urlEnv := claudeImageTurnToCodex(
			`{"type":"document","title":"spec.pdf","source":{"type":"url","url":"https://example.test/spec.pdf"}}`,
		)
		Expect(urlEnv.Err).NotTo(HaveOccurred(), "url document body = %s", urlEnv.Body)
		uPart := ojson.GetBytesNoCopy(urlEnv.Body, "input.2.content.0")
		Expect(uPart.Get("type").String()).To(Equal("input_file"),
			"url document part = %s, body = %s", uPart.Raw, urlEnv.Body)
		Expect(uPart.Get("file_url").String()).To(Equal("https://example.test/spec.pdf"),
			"url document part = %s, body = %s", uPart.Raw, urlEnv.Body)
	})
})
