# Third-Party Notices

## CLIProxyAPI

The Codex provider (`pkg/codex/`) ports code from [router-for-me/CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI):

- `pkg/codex/claude/` — `internal/translator/codex/claude/` (request/response translator and its tests)
- `pkg/codex/internal/{common,util,thinking,signature}/` — the helper subset the translator needs
- `pkg/codex/oauth.go`, `pkg/codex/token.go`, `pkg/codex/login.go` — derived from `internal/auth/codex/` (PKCE, OAuth callback, token storage and refresh)
- `pkg/codex/transport.go` — endpoint and header contract derived from `internal/runtime/executor/codex_executor_request.go`

Each ported file carries the upstream copyright line. The upstream license:

```
MIT License

Copyright (c) 2025-2005.9 Luis Pater
Copyright (c) 2025.9-present Router-For.ME

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
