// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Endpoint and header contract derived from github.com/router-for-me/CLIProxyAPI
// internal/runtime/executor/codex_executor_{request,terminal}.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package codex

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/bborbe/errors"
	"github.com/golang/glog"

	"github.com/bborbe/claude-code-router/pkg/codex/claude"
)

// DefaultUpstream is the ChatGPT Codex Responses backend base URL.
const DefaultUpstream = "https://chatgpt.com/backend-api/codex"

// Header values the Codex backend expects from a first-party client.
const (
	codexOriginator = "codex-tui"
	codexUserAgent  = "codex-tui/0.154.0 (Mac OS 26.5.2; arm64) iTerm.app/3.6.11 (codex-tui; 0.154.0)"
)

// maxSSELine bounds one upstream SSE line; a response.completed event
// carries the whole output array and can be large.
const maxSSELine = 64 << 20

// NewTransport returns an http.RoundTripper that serves Anthropic
// /v1/messages requests from the Codex Responses backend: it translates the
// request body, injects the OAuth bearer and ChatGPT account headers from
// tokens, calls <upstream>/responses on next, and translates the SSE reply
// back into Anthropic SSE (client stream=true) or one Anthropic JSON message.
//
// Any other path is answered 404 locally; the Codex backend has no
// equivalent of /v1/messages/count_tokens or /v1/models.
func NewTransport(next http.RoundTripper, upstream *url.URL, tokens TokenSource) http.RoundTripper {
	return &transport{next: next, upstream: upstream, tokens: tokens}
}

type transport struct {
	next     http.RoundTripper
	upstream *url.URL
	tokens   TokenSource
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/v1/messages") {
		return anthropicError(
			req,
			http.StatusNotFound,
			"not_found_error",
			"codex provider serves only POST /v1/messages",
		), nil
	}
	original, err := readBody(req)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "read request body")
	}
	model := ojson.GetBytesNoCopy(original, "model").String()
	clientStream := ojson.GetBytesNoCopy(original, "stream").Bool()

	translated, err := claude.ConvertClaudeRequestToCodexContext(ctx, model, original, true)
	if err != nil {
		return anthropicError(req, http.StatusBadRequest, "invalid_request_error", err.Error()), nil
	}
	translated, err = finalizeRequestBody(translated)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "finalize codex request")
	}

	creds, err := t.tokens.Credentials(ctx)
	if err != nil {
		glog.Errorf("[codex] credentials: %v", err)
		return anthropicError(req, http.StatusUnauthorized, "authentication_error",
			"codex credentials unavailable; see router log"), nil
	}

	outReq, err := t.buildRequest(ctx, req, translated, creds)
	if err != nil {
		return nil, err
	}
	resp, err := t.next.RoundTrip(outReq)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			glog.Warningf("[codex] upstream %d; invalidating cached token", resp.StatusCode)
			t.tokens.Invalidate()
		}
		return upstreamError(req, resp), nil
	}
	if clientStream {
		return streamResponse(ctx, req, resp, model, original, translated), nil
	}
	return nonStreamResponse(ctx, req, resp, model, original, translated), nil
}

func readBody(req *http.Request) ([]byte, error) {
	if req.Body == nil {
		return nil, nil
	}
	defer func() { _ = req.Body.Close() }()
	return io.ReadAll(req.Body)
}

// finalizeRequestBody applies the executor-side normalizations the Codex
// backend requires on top of the translator output: always stream (the
// backend rejects stream=false), never store, and always send instructions.
func finalizeRequestBody(body []byte) ([]byte, error) {
	var err error
	if body, err = ojson.SetBytes(body, "stream", true); err != nil {
		return nil, err
	}
	if body, err = ojson.SetBytes(body, "store", false); err != nil {
		return nil, err
	}
	if inst := ojson.GetBytesNoCopy(body, "instructions"); !inst.Exists() ||
		inst.Type == ojson.Null {
		if body, err = ojson.SetBytes(body, "instructions", ""); err != nil {
			return nil, err
		}
	}
	return body, nil
}

func (t *transport) buildRequest(
	ctx context.Context,
	in *http.Request,
	body []byte,
	creds Credentials,
) (*http.Request, error) {
	target := *t.upstream
	target.Path = strings.TrimSuffix(target.Path, "/") + "/responses"
	out, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		target.String(),
		bytes.NewReader(body),
	)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "build codex request")
	}
	out.ContentLength = int64(len(body))
	out.Header.Set("Content-Type", "application/json")
	out.Header.Set("Accept", "text/event-stream")
	out.Header.Set("Authorization", "Bearer "+creds.AccessToken)
	out.Header.Set("Originator", codexOriginator)
	out.Header.Set("User-Agent", codexUserAgent)
	if creds.AccountID != "" {
		out.Header.Set("Chatgpt-Account-Id", creds.AccountID)
	}
	// session_id keys the backend's prompt cache; reuse Claude Code's own
	// session id so one conversation keeps hitting the same cache.
	sessionID := in.Header.Get("X-Claude-Code-Session-Id")
	if sessionID == "" {
		var err error
		if sessionID, err = randomID(ctx); err != nil {
			return nil, err
		}
	}
	out.Header["session_id"] = []string{sessionID}
	return out, nil
}

func randomID(ctx context.Context) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", errors.Wrapf(ctx, err, "generate random id")
	}
	return hex.EncodeToString(buf), nil
}

// streamResponse returns resp with its body replaced by the Anthropic SSE
// translation of the upstream Codex SSE stream.
func streamResponse(
	ctx context.Context,
	req *http.Request,
	resp *http.Response,
	model string,
	original, translated []byte,
) *http.Response {
	pr, pw := io.Pipe()
	upstream := resp.Body
	go func() {
		defer func() { _ = upstream.Close() }()
		var param any
		err := forEachSSEData(upstream, func(line []byte) error {
			for _, chunk := range claude.ConvertCodexResponseToClaude(
				ctx, model, original, translated, line, &param,
			) {
				if _, err := pw.Write(chunk); err != nil {
					return err
				}
			}
			return nil
		})
		_ = pw.CloseWithError(err)
	}()
	header := http.Header{}
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-cache")
	return &http.Response{
		Status:        "200 OK",
		StatusCode:    http.StatusOK,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        header,
		Body:          pr,
		ContentLength: -1,
		Request:       req,
	}
}

// nonStreamResponse drains the upstream Codex SSE stream and returns one
// Anthropic JSON message built from its terminal event.
func nonStreamResponse(
	ctx context.Context,
	req *http.Request,
	resp *http.Response,
	model string,
	original, translated []byte,
) *http.Response {
	defer func() { _ = resp.Body.Close() }()
	items := map[int64][]byte{}
	var fallback [][]byte
	var terminal []byte
	err := forEachSSEData(resp.Body, func(line []byte) error {
		data := bytes.TrimSpace(line[len("data:"):])
		switch ojson.GetBytesNoCopy(data, "type").String() {
		case "response.output_item.done":
			item := ojson.GetBytesNoCopy(data, "item")
			if !item.Exists() || item.Type != ojson.JSON {
				return nil
			}
			if idx := ojson.GetBytesNoCopy(data, "output_index"); idx.Exists() {
				items[idx.Int()] = []byte(item.Raw)
			} else {
				fallback = append(fallback, []byte(item.Raw))
			}
		case "response.completed", "response.incomplete":
			terminal = bytes.Clone(data)
		case "response.failed", "error":
			terminal = nil
			return errors.Errorf(ctx, "codex stream error: %s", data)
		}
		return nil
	})
	if err != nil {
		glog.Errorf("[codex] %v", err)
		return anthropicError(req, http.StatusBadGateway, "api_error", err.Error())
	}
	if terminal == nil {
		return anthropicError(req, http.StatusBadGateway, "api_error",
			"codex stream ended without response.completed")
	}
	terminal = patchCompletedOutput(terminal, items, fallback)
	out := claude.ConvertCodexResponseToClaudeNonStream(
		ctx, model, original, translated, terminal, nil,
	)
	if len(out) == 0 {
		return anthropicError(req, http.StatusBadGateway, "api_error",
			"codex response could not be translated")
	}
	return jsonResponse(req, http.StatusOK, out)
}

// forEachSSEData calls fn with every `data:` line of an SSE stream.
func forEachSSEData(r io.Reader, fn func(line []byte) error) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), maxSSELine)
	for scanner.Scan() {
		line := scanner.Bytes()
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		if err := fn(line); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// patchCompletedOutput fills response.output from the output_item.done
// events when the terminal event carries an empty output array, which the
// Codex backend does for streamed responses.
func patchCompletedOutput(data []byte, items map[int64][]byte, fallback [][]byte) []byte {
	output := ojson.GetBytesNoCopy(data, "response.output")
	if output.Exists() && output.IsArray() && len(output.Array()) > 0 {
		return data
	}
	if len(items) == 0 && len(fallback) == 0 {
		return data
	}
	indexes := make([]int64, 0, len(items))
	for idx := range items {
		indexes = append(indexes, idx)
	}
	sort.Slice(indexes, func(i, j int) bool { return indexes[i] < indexes[j] })
	ordered := make([][]byte, 0, len(items)+len(fallback))
	for _, idx := range indexes {
		ordered = append(ordered, items[idx])
	}
	ordered = append(ordered, fallback...)
	array := append([]byte{'['}, bytes.Join(ordered, []byte{','})...)
	array = append(array, ']')
	patched, err := ojson.SetRawBytes(data, "response.output", array)
	if err != nil {
		return data
	}
	return patched
}

// upstreamError maps a non-200 Codex reply onto an Anthropic error body
// with the same status, so the client's retry logic sees the real class.
func upstreamError(req *http.Request, resp *http.Response) *http.Response {
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	message := ojson.GetBytesNoCopy(body, "error.message").String()
	if message == "" {
		message = ojson.GetBytesNoCopy(body, "detail").String()
	}
	if message == "" {
		message = strings.TrimSpace(string(body))
	}
	errType := "api_error"
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		errType = "authentication_error"
	case http.StatusTooManyRequests:
		errType = "rate_limit_error"
	case http.StatusBadRequest, http.StatusNotFound:
		errType = "invalid_request_error"
	}
	out := anthropicError(req, resp.StatusCode, errType, "codex upstream: "+message)
	if ra := resp.Header.Get("Retry-After"); ra != "" {
		out.Header.Set("Retry-After", ra)
	}
	return out
}

func anthropicError(req *http.Request, status int, errType, message string) *http.Response {
	body, _ := json.Marshal(map[string]any{
		"type":  "error",
		"error": map[string]string{"type": errType, "message": message},
	})
	return jsonResponse(req, status, body)
}

func jsonResponse(req *http.Request, status int, body []byte) *http.Response {
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	header.Set("Content-Length", strconv.Itoa(len(body)))
	return &http.Response{
		Status:        strconv.Itoa(status) + " " + http.StatusText(status),
		StatusCode:    status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        header,
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
	}
}
