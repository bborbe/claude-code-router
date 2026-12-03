// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/codex_claude_parallel_function_calls_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"context"
	"strings"

	"github.com/MoeForge/moego/ojson"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type codexClaudeContentBlock struct {
	Index     int64
	Type      string
	ID        string
	Name      string
	Text      string
	Arguments string
}

func translateCodexClaudeChunks(chunks [][]byte) [][]byte {
	originalRequest := []byte(`{"stream":true,"tools":[{"name":"Read"}]}`)
	var state any
	var outputs [][]byte
	for _, chunk := range chunks {
		outputs = append(
			outputs,
			ConvertCodexResponseToClaude(
				context.Background(),
				"gpt-5",
				originalRequest,
				nil,
				chunk,
				&state,
			)...)
	}
	return outputs
}

func assertCodexClaudeContentBlockLifecycle(
	outputs [][]byte,
) []*codexClaudeContentBlock {
	open := make(map[int64]*codexClaudeContentBlock)
	started := make(map[int64]struct{})
	blocks := make([]*codexClaudeContentBlock, 0)
	messageState := 0
	for _, output := range outputs {
		for _, line := range strings.Split(string(output), "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			event := ojson.Parse(strings.TrimPrefix(line, "data: "))
			Expect(messageState).NotTo(Equal(2), "event emitted after message_stop: %s", event.Raw)
			index := event.Get("index").Int()
			switch event.Get("type").String() {
			case "content_block_start":
				Expect(messageState).To(Equal(0),
					"content block started after message terminal events: %s", event.Raw)
				Expect(open).To(BeEmpty(),
					"content block start emitted while another block remains open: %v", open)
				Expect(started).NotTo(HaveKey(index), "content block index %d was reused", index)
				block := &codexClaudeContentBlock{
					Index: index,
					Type:  event.Get("content_block.type").String(),
					ID:    event.Get("content_block.id").String(),
					Name:  event.Get("content_block.name").String(),
				}
				open[index] = block
				started[index] = struct{}{}
				blocks = append(blocks, block)
			case "content_block_delta":
				block := open[index]
				Expect(block).NotTo(BeNil(), "content block delta targets unopened index %d", index)
				switch event.Get("delta.type").String() {
				case "input_json_delta":
					block.Arguments += event.Get("delta.partial_json").String()
				case "text_delta":
					block.Text += event.Get("delta.text").String()
				}
			case "content_block_stop":
				Expect(open[index]).NotTo(BeNil(),
					"content block stop targets unopened index %d", index)
				delete(open, index)
			case "message_delta":
				Expect(open).To(BeEmpty(),
					"message_delta emitted while content blocks remain open: %v", open)
				Expect(messageState).To(Equal(0),
					"duplicate or out-of-order message_delta: %s", event.Raw)
				messageState = 1
			case "message_stop":
				Expect(open).To(BeEmpty(),
					"message_stop emitted while content blocks remain open: %v", open)
				Expect(messageState).To(Equal(1),
					"message_stop emitted before message_delta: %s", event.Raw)
				messageState = 2
			}
		}
	}
	Expect(open).To(BeEmpty(), "content blocks remain open: %v", open)
	return blocks
}

func assertParallelCodexClaudeToolCalls(blocks []*codexClaudeContentBlock) {
	Expect(blocks).To(HaveLen(2), "content block count")
	expectedIDs := []string{"call_a", "call_b"}
	expectedArguments := []string{`{"file_path":"a"}`, `{"file_path":"b"}`}
	for index, block := range blocks {
		Expect(block.Index).To(Equal(int64(index)), "block %d index", index)
		Expect(block.Type).To(Equal("tool_use"), "block %d = %#v, want Read tool_use", index, block)
		Expect(block.Name).To(Equal("Read"), "block %d = %#v, want Read tool_use", index, block)
		Expect(block.ID).To(Equal(expectedIDs[index]), "block %d ID", index)
		Expect(block.Arguments).To(Equal(expectedArguments[index]), "block %d arguments", index)
	}
}

var _ = DescribeTable(
	"ConvertCodexResponseToClaude stream serializes interleaved named function calls",
	func(chunks [][]byte) {
		blocks := assertCodexClaudeContentBlockLifecycle(translateCodexClaudeChunks(chunks))
		assertParallelCodexClaudeToolCalls(blocks)
	},
	Entry("first call finishes first", [][]byte{
		[]byte(
			`data: {"type":"response.created","response":{"id":"resp_parallel","model":"gpt-5"}}`,
		),
		[]byte(
			`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_a","name":"Read"},"output_index":1}`,
		),
		[]byte(
			`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_b","name":"Read"},"output_index":2}`,
		),
		[]byte(
			`data: {"type":"response.function_call_arguments.delta","delta":"{\"file_path\":\"a\"}","output_index":1}`,
		),
		[]byte(
			`data: {"type":"response.function_call_arguments.delta","delta":"{\"file_path\":\"b\"}","output_index":2}`,
		),
		[]byte(
			`data: {"type":"response.function_call_arguments.done","arguments":"{\"file_path\":\"a\"}","output_index":1}`,
		),
		[]byte(
			`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_a","name":"Read","arguments":"{\"file_path\":\"a\"}"},"output_index":1}`,
		),
		[]byte(
			`data: {"type":"response.function_call_arguments.done","arguments":"{\"file_path\":\"b\"}","output_index":2}`,
		),
		[]byte(
			`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_b","name":"Read","arguments":"{\"file_path\":\"b\"}"},"output_index":2}`,
		),
	}),
	Entry("second call finishes first", [][]byte{
		[]byte(
			`data: {"type":"response.created","response":{"id":"resp_parallel","model":"gpt-5"}}`,
		),
		[]byte(
			`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_a","name":"Read"},"output_index":1}`,
		),
		[]byte(
			`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_b","name":"Read"},"output_index":2}`,
		),
		[]byte(
			`data: {"type":"response.function_call_arguments.delta","delta":"{\"file_path\":\"b\"}","output_index":2}`,
		),
		[]byte(
			`data: {"type":"response.function_call_arguments.done","arguments":"{\"file_path\":\"b\"}","output_index":2}`,
		),
		[]byte(
			`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_b","name":"Read","arguments":"{\"file_path\":\"b\"}"},"output_index":2}`,
		),
		[]byte(
			`data: {"type":"response.function_call_arguments.delta","delta":"{\"file_path\":\"a\"}","output_index":1}`,
		),
		[]byte(
			`data: {"type":"response.function_call_arguments.done","arguments":"{\"file_path\":\"a\"}","output_index":1}`,
		),
		[]byte(
			`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_a","name":"Read","arguments":"{\"file_path\":\"a\"}"},"output_index":1}`,
		),
	}),
)

var _ = DescribeTable(
	"ConvertCodexResponseToClaude stream defers other content until function calls close",
	func(functionCall []byte, firstBlock, secondBlock string) {
		chunks := [][]byte{
			[]byte(
				`data: {"type":"response.created","response":{"id":"resp_mixed","model":"gpt-5"}}`,
			),
			functionCall,
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","status":"in_progress"},"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.content_part.added","part":{"type":"output_text"},"content_index":0,"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.output_text.delta","delta":"done","output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.content_part.done","part":{"type":"output_text"},"content_index":0,"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","status":"completed"},"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.function_call_arguments.done","arguments":"{\"file_path\":\"a\"}","output_index":0}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_a","name":"Read","arguments":"{\"file_path\":\"a\"}"},"output_index":0}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
			),
		}

		blocks := assertCodexClaudeContentBlockLifecycle(translateCodexClaudeChunks(chunks))
		Expect(blocks).To(HaveLen(2), "content block count")
		Expect(blocks[0].Index).To(Equal(int64(0)), "unexpected first block: %#v", blocks[0])
		Expect(blocks[0].Type).To(Equal(firstBlock), "unexpected first block: %#v", blocks[0])
		Expect(blocks[1].Index).To(Equal(int64(1)), "unexpected second block: %#v", blocks[1])
		Expect(blocks[1].Type).To(Equal(secondBlock), "unexpected second block: %#v", blocks[1])
		for _, block := range blocks {
			switch block.Type {
			case "tool_use":
				Expect(
					block.Arguments,
				).To(Equal(`{"file_path":"a"}`), "unexpected tool block: %#v", block)
			case "text":
				Expect(block.Text).To(Equal("done"), "unexpected text block: %#v", block)
			}
		}
	},
	Entry("named active call", []byte(
		`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_a","name":"Read"},"output_index":0}`,
	), "tool_use", "text"),
	Entry("unnamed pending call", []byte(
		`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_a"},"output_index":0}`,
	), "text", "tool_use"),
)

var _ = Describe(
	"ConvertCodexResponseToClaude stream deferred text closes before thinking starts",
	func() {
		It("orders tool_use, text, thinking blocks", func() {
			chunks := [][]byte{
				[]byte(
					`data: {"type":"response.created","response":{"id":"resp_mixed","model":"gpt-5"}}`,
				),
				[]byte(
					`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_a","name":"Read"},"output_index":0}`,
				),
				[]byte(
					`data: {"type":"response.content_part.added","part":{"type":"output_text"},"content_index":0,"output_index":1}`,
				),
				[]byte(
					`data: {"type":"response.output_text.delta","delta":"answer","output_index":1}`,
				),
				[]byte(
					`data: {"type":"response.output_item.added","item":{"type":"reasoning","encrypted_content":"enc_initial"},"output_index":2}`,
				),
				[]byte(`data: {"type":"response.reasoning_summary_part.added","output_index":2}`),
				[]byte(
					`data: {"type":"response.reasoning_summary_text.delta","delta":"thought","output_index":2}`,
				),
				[]byte(
					`data: {"type":"response.output_item.done","item":{"type":"reasoning","encrypted_content":"enc_final"},"output_index":2}`,
				),
				[]byte(
					`data: {"type":"response.function_call_arguments.done","arguments":"{\"file_path\":\"a\"}","output_index":0}`,
				),
				[]byte(
					`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_a","name":"Read","arguments":"{\"file_path\":\"a\"}"},"output_index":0}`,
				),
				[]byte(
					`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
				),
			}

			blocks := assertCodexClaudeContentBlockLifecycle(translateCodexClaudeChunks(chunks))
			Expect(blocks).To(HaveLen(3), "content block count")
			Expect(blocks[0].Index).To(Equal(int64(0)), "unexpected tool block: %#v", blocks[0])
			Expect(blocks[0].Type).To(Equal("tool_use"), "unexpected tool block: %#v", blocks[0])
			Expect(
				blocks[0].Arguments,
			).To(Equal(`{"file_path":"a"}`), "unexpected tool block: %#v", blocks[0])
			Expect(blocks[1].Index).To(Equal(int64(1)), "unexpected text block: %#v", blocks[1])
			Expect(blocks[1].Type).To(Equal("text"), "unexpected text block: %#v", blocks[1])
			Expect(blocks[1].Text).To(Equal("answer"), "unexpected text block: %#v", blocks[1])
			Expect(blocks[2].Index).To(Equal(int64(2)), "unexpected thinking block: %#v", blocks[2])
			Expect(
				blocks[2].Type,
			).To(Equal("thinking"), "unexpected thinking block: %#v", blocks[2])
		})
	},
)

var _ = Describe(
	"ConvertCodexResponseToClaude stream terminal matches function calls by output index",
	func() {
		It("hydrates each call from terminal output", func() {
			chunks := [][]byte{
				[]byte(
					`data: {"type":"response.created","response":{"id":"resp_parallel","model":"gpt-5"}}`,
				),
				[]byte(
					`data: {"type":"response.output_item.added","item":{"type":"function_call","name":"Read"},"output_index":0}`,
				),
				[]byte(
					`data: {"type":"response.output_item.added","item":{"type":"function_call","name":"Read"},"output_index":1}`,
				),
				[]byte(
					`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1},"output":[{"type":"function_call","name":"Read","arguments":"{\"file_path\":\"a\"}"},{"type":"function_call","name":"Read","arguments":"{\"file_path\":\"b\"}"}]}}`,
				),
			}

			blocks := assertCodexClaudeContentBlockLifecycle(translateCodexClaudeChunks(chunks))
			Expect(blocks).To(HaveLen(2), "content block count")
			Expect(
				blocks[0].Index,
			).To(Equal(int64(0)), "unexpected first function call: %#v", blocks[0])
			Expect(
				blocks[0].Arguments,
			).To(Equal(`{"file_path":"a"}`), "unexpected first function call: %#v", blocks[0])
			Expect(
				blocks[1].Index,
			).To(Equal(int64(1)), "unexpected second function call: %#v", blocks[1])
			Expect(
				blocks[1].Arguments,
			).To(Equal(`{"file_path":"b"}`), "unexpected second function call: %#v", blocks[1])
		})
	},
)

var _ = DescribeTable(
	"ConvertCodexResponseToClaude stream terminal hydrates interleaved function calls",
	func(terminalType string) {
		terminal := `data: {"type":"` + terminalType + `","response":{"usage":{"input_tokens":1,"output_tokens":1},"output":[{"type":"function_call","call_id":"call_a","name":"Read","arguments":"{\"file_path\":\"a\"}"},{"type":"function_call","call_id":"call_b","name":"Read","arguments":"{\"file_path\":\"b\"}"}]}}`
		chunks := [][]byte{
			[]byte(
				`data: {"type":"response.created","response":{"id":"resp_parallel","model":"gpt-5"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_a","name":"Read"},"output_index":0}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_b","name":"Read"},"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.function_call_arguments.delta","delta":"{\"file_path\":","output_index":0}`,
			),
			[]byte(terminal),
		}

		blocks := assertCodexClaudeContentBlockLifecycle(translateCodexClaudeChunks(chunks))
		assertParallelCodexClaudeToolCalls(blocks)
	},
	Entry("response.completed", "response.completed"),
	Entry("response.incomplete", "response.incomplete"),
)
