# claude-code-router config

The router loads its provider list from a YAML file. Default path (XDG):

```
~/.config/claude-code-router/config.yaml
```

Falls back to the legacy `~/.claude-code-router/config.yaml` if the XDG directory doesn't exist yet but the legacy one does.

Override with `--config-path` or `CONFIG_PATH` env var — an explicit value always wins over both defaults.

## Schema

```yaml
router:
  default_provider: <provider-key>     # required; must match a key under providers:

allowedApiKeys:                  # optional; list of API keys authenticating non-loopback /v1/* requests (see ## Routing by API key). Absent or empty disables key enforcement and key routing.
  - "<key>"

default_token: <string>             # optional; one shared outbound key inherited by every provider / pool member that declares no token: of its own (see ## Auth). A provider's own token: overrides it; with neither set, the client's Authorization header passes through unchanged.

trace: <bool>                         # optional; default false. When true, writes one JSON file per /v1/* request to ~/.claude-code-router/trace/ (deprecated — use POST /enabletrace for bounded trace windows; see ## Trace)

# model_pools:               # optional; invented model names that resolve to a choice of providers (see ## Model pools). Each entry carries provider/model/weight/overflow.
#   <poolname>:
#     - provider: <provider-key>   # required; must exist under providers:
#       model: <concrete-model>    # required; the fixed model string that provider sees
#       weight: 1                  # optional; default 1. Relative share of pinned sessions this member receives.
#       overflow: false            # optional; default false. If true, a saturated pinned member may fail over to a sibling member.

# upstreamHostLimits:         # optional; cap concurrent /v1/* requests per upstream HOST, shared by every provider and pool member resolving to it (see ## Upstream host limits). A host not named here is unlimited.
#   <host-key>:               # lowercased host of the upstream URL, plus ":port" only for a non-default port — e.g. vllm.seibert.tools, 127.0.0.1:8317
#     maxConcurrentRequests: 8     # optional; Absent or 0 or negative = unlimited.
#     maxConcurrentWaitSeconds: 30 # optional; how long a request waits for a host slot before HTTP 429 (default 30)

providers:
  <provider-key>:
    upstream: <URL>                    # required (except type: codex); e.g. https://api.anthropic.com
    token: <string>                    # optional; if absent, client's Authorization header passes through
    # type: codex                 # optional; translate to the ChatGPT Codex Responses API (see ## Codex provider). Absent = verbatim Anthropic forwarding.
    # codexAuthFile: <path>       # required with type: codex; Codex OAuth credential JSON (see ## Codex provider)
    models:                            # filepath.Match glob patterns
      - "<pattern>"
      - ...
    requiresLeadingSystem:             # optional; glob patterns for models whose chat template rejects a non-leading system message (see ## Requires leading system)
      - "<pattern>"
      - ...
    # allowedApiKeys: # optional; list of keys that route to THIS provider, overriding model-glob selection (see ## Routing by API key)
    # aliases:            # optional; provider-level aliases merged over the top-level aliases: (provider wins on the same key; see ## Aliases)
    #   "<model-name>": "<target>"
    # ignoreGlobalAliases: true # optional; drop the top-level aliases: map for THIS provider — only this provider's aliases: apply
    # maxConcurrentRequests: 8   # optional; cap concurrent /v1/* requests to THIS provider (see ## Concurrency limit). Absent or 0 or negative = unlimited.
    # maxConcurrentWaitSeconds: 30 # optional; how long a queued request waits for a slot before HTTP 429 (default 30)
    # throttle429Threshold: 3   # optional; enable adaptive pacing: once the 60s-windowed count of upstream 429s reaches this, subsequent /v1/* requests to THIS provider are delayed before forwarding (see ## 429 delay gate). Absent or 0 or negative = disabled.
    # throttleMaxDelaySeconds: 30 # optional; upper bound of the pacing delay while throttled (default 30)
    # coldPrefillBudgetTokens: 65536 # optional; enable cold-start admission: ceiling on in-flight cold-prefill tokens for THIS provider (see ## Cold-start admission gate). Absent or 0 or negative = budget check off.
    # coldSessionWindowSeconds: 600 # optional; window deciding whether a session is new; absent or 0 or negative = 600 (default 600)
    # newSessionRatePerMinute: 2 # optional; cap on newly-seen session ids admitted per minute (no burst); absent or 0 or negative = rate check off.
    # ttftBackpressureThresholdSeconds: 20 # optional; enable TTFT backpressure: halve the cold-prefill budget when the provider's cold TTFT is slow (see ## TTFT backpressure and circuit breaker). Absent or 0 or negative = disabled (the default). Has an effect only when coldPrefillBudgetTokens > 0.
    # breakerFailureThreshold: 5 # optional; enable the circuit breaker: answer 429 once this many consecutive upstream 5xx occur (see ## TTFT backpressure and circuit breaker). Absent or 0 or negative = disabled (the default). Independent of the cold-start gate.
    # window:                    # optional; legacy single-upstream form only — applies to the implicit single member (see ## Time-of-day windows). Cannot be combined with an upstreams: list.
    #   from: "08:00 Europe/Berlin"
    #   until: "18:00 Europe/Berlin"
    # days:                       # optional; legacy single-upstream form only — applies to the implicit single member (see ## Time-of-day windows). Cannot be combined with an upstreams: list.
    # upstreams:                  # optional; alternative to `upstream:` — a pool of servers. Each entry carries upstream/token/weight/maxConcurrentRequests/maxConcurrentWaitSeconds (see ## Upstream pools). Mutually exclusive with `upstream:`.
    #   - upstream: <URL>
    #     token: <string>         # optional; per-member token (defaults to the provider token semantics: absent = pass client's Authorization through)
    #     weight: 1               # optional; default maxConcurrentRequests when that cap is positive, else 1. Relative share of pinned sessions this member receives.
    #     window:                 # optional; per-member time-of-day eligibility window (see ## Time-of-day windows). Values are "HH:MM <location>", e.g. "18:00 Europe/Berlin". from/until required when the block is present. A member outside its window is ineligible for dispatch.
    #       from: "08:00 Europe/Berlin"
    #       until: "18:00 Europe/Berlin"
    #     days:                    # optional; per-member weekday eligibility allow-list (see ## Time-of-day windows). Comma-separated lowercase weekday names (monday..sunday) with an optional trailing IANA location, e.g. "saturday, sunday Europe/Berlin". A member outside its days is ineligible for dispatch.
    #     maxConcurrentRequests: 8   # optional; per-member cap. Absent or 0 or negative = unlimited.
    #     maxConcurrentWaitSeconds: 30 # optional; per-member queue wait before HTTP 429 (default 30)
```

## Environment variable expansion

At load, every `${NAME}` occurring anywhere in the config file text is replaced by the value of environment variable `NAME`, so a provider token or an inbound API key can be named in the file instead of written into it:

```yaml
providers:
  anthropic:
    upstream: https://api.anthropic.com
    token: "${ANTHROPIC_API_KEY}"   # resolved from the environment at load and at every reload
    models: ["claude-*"]
```

- **Syntax.** A reference is `${NAME}`, where `NAME` is an environment-variable identifier — `[A-Za-z_][A-Za-z0-9_]*`. The name is looked up in the process environment exactly, case-sensitively.
- **The escape.** `$${` renders a literal `${` and performs no lookup, so a value or a comment can carry a reference verbatim. A `$` that begins neither a reference nor the escape is passed through unchanged, so a bare `$` and a bare `$$` survive as written.
- **Document-wide.** Expansion is applied to the whole file, not to a whitelist of fields, so a reference in a provider `token:`, a top-level `allowedApiKeys:` entry, an `upstream:`, an `aliases:` value — or a field added in a later release — is covered with no code change here. The direct consequence is that expansion covers **comments too**: a comment in a real config that mentions a reference must write it escaped, e.g. `# example: $${NAME}`. An unescaped `${UNSET}` inside a comment fails the load.
- **Single pass.** An expanded value is never re-scanned, so a value that itself contains `${OTHER}` is emitted verbatim and can never trigger a second lookup.
- **Unset vs empty.** A variable that is *unset* fails the load, naming the variable and never its value — the router does not start, and a reload leaves the previous handler in place (see ## Reload). A variable that is *set to the empty string* resolves: the load succeeds and the empty value is used. The distinction matters — exporting a variable to an empty value is not the same as not exporting it.
- **Malformed references.** An unterminated `${` fails the load naming the byte offset, as does a reference whose name is not a valid identifier. Both `token: ${UNCLOSED` and `token: ${not-a-name}` are load failures.
- **Quoting.** The document is parsed as YAML *after* expansion, so an expanded value containing YAML-significant characters (`#`, `: `, a leading `-` / `*` / `&` / `%`, a newline) can truncate the value or break the parse when the reference is written unquoted. Author the reference as a quoted scalar — `token: "${NAME}"` — which keeps the expanded value inside a quoted scalar and preserves it verbatim.
- **Reload.** SIGHUP re-runs expansion against the config file and the environment as they stand at reload time, so a rotated environment is picked up without a config edit (see ## Reload).
- **Security.** Expansion reads only the process environment; it adds no file, network or TeamVault access to the router. Error messages name the variable, never its value, so a failed start is diagnosable without the failure itself disclosing a secret. The config file's permissions are unchanged by this feature.

## Routing

On every `/v1/*` request, the router:

1. Reads the JSON body, extracts the top-level `model` field
2. Walks the providers' `models:` lists in declaration order
3. First glob that matches → forwards to that provider's upstream
4. No match (or non-JSON body / no model field) → falls back to `default_provider`

Glob syntax is Go's `filepath.Match` — `*` matches any run of characters, `?` matches one, `[abc]` is a character class. Patterns with literal `[` need to use `*` (e.g. `deepseek-v4-flash*` not `deepseek-v4-flash[1m]`).

## Aliases

The optional top-level `aliases:` block maps short operator-typed model names to the full model identifier the upstream expects. Aliases are resolved router-side BEFORE provider routing — the upstream always sees the full model name.

```yaml
aliases:
  qwen: qwen3.6:35b-a3b-coding-nvfp4
  minimax: MiniMax-M3-highspeed
  deepseek: deepseek-v4-flash-2025-12-01
  opus: claude-opus-4-7
```

Then in any Claude Code session:

```
> /model qwen      # router sees "qwen", rewrites body .model to "qwen3.6:35b-a3b-coding-nvfp4", routes via qwen* glob to ollama-local
```

### Semantics

- **Single-hop.** If `aliases: {a: b, b: c}` and the request uses `model: a`, the upstream receives `model: b` — NOT `c`. The router resolves once and forwards.
- **Case-sensitive.** `aliases["Qwen"]` and `aliases["qwen"]` are distinct entries (same byte-exact match as provider glob keys).
- **Optional.** Configs without an `aliases:` block route exactly as before. Backward-compatible.
- **Log line.** On a hit, the router logs `[alias] qwen -> qwen3.6:35b-a3b-coding-nvfp4` at glog `V(2)` — visible in `~/Library/Logs/claude-code-router/router.log` when the router runs with `-v=2` or higher (raise the level with `curl http://127.0.0.1:8788/setloglevel/2`).

### Provider aliases

Each provider may declare its own `aliases:` map and an `ignoreGlobalAliases:` flag:

```yaml
aliases:                          # global, applies to every provider unless ignored
  claude-opus-5-5: deepseek-v4-flash-max[1m]

providers:
  anthropic-apikey:
    allowedApiKeys: ["<caller-key>"]
    ignoreGlobalAliases: true     # global aliases dropped for this provider
    aliases:                      # provider aliases: applied to this provider only
      opus: claude-opus-5-5
```

- **Order.** The provider is selected first — by key pin (`allowedApiKeys`) when the pinned provider serves the requested model (the global-alias-resolved name matches one of its `models:` globs, or the raw name is a key in its own `aliases:`; a provider setting `ignoreGlobalAliases: true` is matched on the raw name), else by the global-alias-resolved model name matched against `models:` globs. A model the key-pinned provider does not serve falls through to the glob walk rather than being sent to an upstream that would 404 it. The effective alias map then rewrites the request body's `model` field before forwarding.
- **Merge precedence.** The effective map is the top-level `aliases:` merged with the chosen provider's `aliases:`, a provider entry overriding the global entry for the same key. Keys the provider does not override keep the global target.
- **`ignoreGlobalAliases: true`** drops the top-level map for that provider entirely — only the provider's own `aliases:` apply. Use it on a key-pinned provider that must receive the real model names the global aliases rewrite away.
- **Validation.** A provider alias key equal to a provider name is an **Error** at `config.Load` (`provider "<name>": alias key "<key>" collides with provider name`). Provider alias targets are **not** required to match any `models:` glob — no warning is emitted for them.

### Validation

| Condition | Behavior |
|---|---|
| Alias key equals a provider name (e.g. `aliases: { minimax: ... }` AND `providers: { minimax: ... }`) | **Error** at `config.Load` — daemon refuses to start. Operator must rename the alias key or the provider. |
| Alias target matches no provider's `models:` glob (e.g. `aliases: { foo: typo-name }` where no provider lists `typo-name*`) | **Warning** at startup via glog (`[config] alias target "typo-name" (from alias key "foo") matches no provider glob`); config still loads. At runtime, requests using that alias get rewritten to the typo string and fall through to `default_provider`, which likely returns 404. Operator notices the warning at startup. |

## Model pools

The optional top-level `model_pools:` block maps an invented model name (e.g. `coding`) to an ordered list of members, each naming a provider, a fixed concrete model, an optional weight, and an optional overflow flag. A client sends `model: <poolname>`; the router picks one member, rewrites the request body's `model` field to that member's fixed concrete model, and routes through that member's provider — the client never sees which member it got. The provider then applies its own upstream pool + session pinning + caps (see ## Upstream pools).

```yaml
model_pools:
  coding:
    - provider: deepseek-pool       # required; must exist under providers:
      model: deepseek-v4-flash      # required; the fixed concrete model this member serves
      weight: 2                     # optional; default 1. Share of pinned sessions this member receives.
      overflow: true                # optional; default false. Allow failover to a sibling when this member's provider is saturated.
    - provider: minimax-pool
      model: MiniMax-2.7
```

- **Per-member fields.** `provider` is required and must name a key under `providers:` — an unknown provider fails config load with an error naming the pool. `model` is required; the fixed concrete model string that provider sees — it may itself match that provider's `models:` globs, which is the normal case. `weight` is optional and defaults to 1; a negative weight is rejected at config load, and `weight: 0` and an absent key both resolve to the default 1. `weight` is the relative share of PINNED sessions this member receives — a 2:1 weight over two members sends roughly 2/3 of pinned sessions to the heavier member. `overflow` is optional and defaults to false (see failover below).
- **Session pinning.** A client that sets an `x-session-id` header (e.g. `ANTHROPIC_CUSTOM_HEADERS='{"x-session-id":"<id>"}'` in Claude Code) is pinned to the same pool member on every request via a weighted ring hash of the id — deterministic and stateless (FNV-1a over the id, no session→member map), so the member's prompt cache stays warm and the session consistently sees one provider's model. The same id over a two-member pool resolves to the same member across requests and restarts. The header is used only as the selection key, never for auth, and is stripped before forwarding (see ## Upstream pools).
- **Idless least-loaded.** A request without `x-session-id` is sent to the least-loaded member — the fewest in-flight requests at the member's provider — with round-robin tie-breaking among equally-loaded members, so an idless burst (e.g. dark-factory containers) spreads across the members instead of stacking on the first-declared one.
- **Overflow failover.** When the pinned member's provider is saturated (every capped upstream at its concurrency cap — see ## Upstream pools) and the member declares `overflow: true`, the request fails over to the least-loaded sibling member — availability over cache warmth, which costs nothing here because members are different providers/caches anyway. The `[route]` line names the member that actually served the request. With `overflow: false` (the default), the request stays on its pinned member and the provider's own concurrency semantics apply — it waits and answers HTTP 429 with the Anthropic-shaped `rate_limit_error` body (see ## Concurrency limit / ## Upstream pools).
- **Fall-through.** A model name that is not a configured pool name is untouched — it flows through the existing alias + provider-glob routing exactly as before. `model_pools:` names do not interact with `aliases:`; the two blocks are independent ("one name → one model" vs "one name → a choice of models").
- **Validation.** An unknown provider, a negative weight, a duplicate `(provider, model)` pair within a pool, and an empty member list all fail config load with an error naming the pool (the same pair in two different pools is not a duplicate). `weight: 0` and an absent weight both mean the default 1.
- **Observability.** Each pool resolution logs `[route] model=<poolname> -> provider=<provider> model=<concrete>` at glog `V(2)` — visible at the default verbosity, unlike the per-request `[route] model=... matched ...` detail lines (V(3)) — the operator evidence of which member served a session. The always-on `[req]` line's provider value carries the serving upstream-pool member's zero-based index (`provider=<name>/<index>`); the `ccrouter_requests_total` / `ccrouter_tokens_total` metrics are unchanged, and the metrics' model label is the concrete member model the upstream saw.
- **SIGHUP applies changes.** A change to `model_pools:` (add/remove a member, change a weight or overflow flag) applies on SIGHUP without a restart — the reloader rebuilds the pool table (see ## Reload).
- **Security.** A pool name is ordinary client input like any model string — it never widens access; resolution only selects among configured members and their providers' existing auth. The rewritten body carries only the member's configured concrete model — a client cannot inject an arbitrary model string via a pool name.

A short worked example: two Claude Code sessions with distinct `x-session-id` values both send `model: coding` — the weighted ring hash pins each id to its own slot, so each session lands on its own member consistently (`deepseek-pool/deepseek-v4-flash` and `minimax-pool/MiniMax-2.7`), and each upstream log sees only its own model name in the body.

## Codex provider

`type: codex` serves Claude Code from a **ChatGPT (Codex) subscription**, free tier included, with no extra proxy. For a provider of this type the router:

1. translates the Anthropic `/v1/messages` body into a Codex Responses request (system → instructions, messages → input items, tools → function tools, thinking budget → `reasoning.effort`);
2. sends it to `<upstream>/responses` with `Authorization: Bearer <access_token>`, `Chatgpt-Account-Id`, `Originator: codex-tui`, a Codex CLI `User-Agent` and `session_id` (Claude Code's `X-Claude-Code-Session-Id`, so a conversation keeps one prompt cache);
3. translates the Codex SSE reply back — Anthropic SSE when the client asked for `stream: true` (text, `tool_use` + `input_json_delta`, `thinking`), otherwise one Anthropic JSON message. The backend itself is always called streaming.

```yaml
aliases:
  codex: gpt-6.2-sol
providers:
  openai-codex:
    type: codex
    codexAuthFile: ~/.config/claude-code-router/codex-auth.json
    # upstream: https://chatgpt.com/backend-api/codex   # default when omitted
    models:
      - "gpt-*"
```

**Credential.** `codexAuthFile` names a JSON credential in CLIProxyAPI's `codex-*.json` format (`access_token`, `refresh_token`, `id_token`, `account_id`, `expired`, …), so an existing `~/.cli-proxy-api/codex-<id>-<email>-<plan>.json` works unchanged. Create a fresh one with the PKCE browser login:

```bash
claude-code-router codex-login                       # writes ~/.config/claude-code-router/codex-auth.json
claude-code-router codex-login -auth-file <path>     # explicit path
```

It listens on `localhost:1455` (the redirect URI registered for the Codex client id), opens the OpenAI authorize page and writes the token file with mode 0600.

**Refresh.** The router re-reads the file and refreshes the access token against `https://auth.openai.com/oauth/token` when it is within 5 minutes of `expired`, then writes the new token back (unknown keys in the file are preserved). Every provider and config reload naming the same file shares one credential source, so refreshes of the rotating refresh token never race; a refresh that finds the file already renewed on disk uses it instead. An upstream `401`/`403` drops the cached token so the next request re-reads or refreshes it. Credential failures answer `401 authentication_error` with the fixed message `codex credentials unavailable; see router log` — details (an expired file without a `refresh_token` needs `codex-login`) are logged server-side only.

**Errors and limits.** A non-200 from the backend keeps its status and becomes an Anthropic error body (`429` → `rate_limit_error`, `401`/`403` → `authentication_error`). Only `POST /v1/messages` is served; other paths (`/v1/messages/count_tokens`, `/v1/models`) answer `404` locally. `token:` and `default_token` do not apply to a codex provider. Models accepted for a ChatGPT Plus account (verified 2026-12-03): `gpt-6.2-astra`, `gpt-6.2-sol`, `gpt-6.1-sol`, `gpt-6.1-terra`, `gpt-6-astra`, `gpt-6-sol`, `gpt-6-luna`, `gpt-5.6-sol`, `gpt-5.6-terra`, `gpt-5.6-luna`. Un-suffixed names (`gpt-6.2`, `gpt-6`, `gpt-5.5`) and `*-codex` names are rejected with "not supported when using Codex with a ChatGPT account".

The translator is ported from [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) (MIT); see `THIRD_PARTY_NOTICES.md`.

## Requires leading system

Claude Code puts a `system`-role entry inside the message list, after the first user turn, in addition to the dedicated top-level `system` block. Some models' chat templates reject any system entry that is not first and answer `HTTP 500 {"type":"error","error":{"type":"api_error","message":"system message must be at the beginning"}}` before inference starts.

Example:

```yaml
providers:
  ollama-local:
    upstream: http://localhost:11434
    token: ollama
    models:
      - "qwen*"
    requiresLeadingSystem:
      - "qwen3.8*"
```

### Semantics

- **Glob syntax.** Same `filepath.Match` syntax as `models:` — `*`, `?`, `[abc]`. Matched against the FULLY RESOLVED model name, i.e. after alias resolution and after the `[1m]` suffix is stripped.
- **Opt-in, default off.** Absent, `null`, and an empty list are equivalent and all mean: never transform anything for this provider. A config that does not mention the field routes byte-for-byte as before.
- **What the transform does.** Every `system`-role entry that is not at index 0 of `messages` is removed from the list and its content appended to the top-level `system` block, in the order the entries appeared. Content given as a plain string becomes one `{"type":"text","text":"..."}` block; content already given as a block list is appended block for block. The surviving messages keep their relative order.
- **What it does not do.** A `system` entry already at index 0 stays there and is NOT copied into the top-level block, even when a top-level block also exists — the upstream then receives system content in both places, which is the shape Claude Code already sends today and which upstreams accept. No merging, deduplication, summarisation, or reordering beyond moving entries.
- **Untransformed paths.** A request whose model does not match, or that has no misplaced system entry, is forwarded as the exact bytes received. Same for a body the transform cannot interpret (`messages` not a list, an entry that is not an object, a system `content` that is neither a string nor a block list): the request is forwarded unchanged with one `WARNING` line and the client gets the upstream's own status — the transform never turns a request into a router-generated error.
- **Scope is the matched route.** The patterns come from the provider whose `models:` glob matched. A request that matches no provider glob and falls through to `default_provider` is never transformed — if you need the transform for such a model, give that provider a `models:` glob that matches it.
- **Log line.** On a fire, the router logs `[system-lift] model=qwen3.8:27b-mlx moved=2` at glog `V(2)` — the same verbosity as the `[alias]` and `[1m-strip]` detail lines. At the `V(2)` production default the per-request detail lines are sampled (at most once per 10s); raise to `V(4)` with `curl http://127.0.0.1:8788/setloglevel/4` (auto-reverts after 5 minutes) for every line before grepping `~/Library/Logs/claude-code-router/router.log` for it. The line carries the model name and a count only — never system-message content.

### Why per model and not per provider

ollama's system-position restriction is a property of each MODEL's chat template, not of the ollama server, so two models behind the same provider legitimately disagree. Verified 2026-08-15 with identical curl payloads against the same ollama instance: `qwen3.6:35b-a3b-coding-nvfp4` → 200, `qwen3.8:27b-mlx` → 500, `qwen3.8:27b-mtp-q4_K_M` → 500 — all three match the `ollama-local` provider's `qwen*` glob. A provider-wide boolean switch would therefore silently rewrite prompts for models that never needed it, which is why there is no such switch and no global toggle, environment variable, or CLI flag.

### Validation

| Condition | Behavior |
|---|---|
| Malformed glob pattern (e.g. `[`) | Config load fails with `provider "<name>": invalid requiresLeadingSystem glob "["`; router refuses to start |
| Well-formed pattern that matches no model the operator actually uses | Not an error; no warning. The symptom is that no `[system-lift]` line ever appears while the upstream keeps returning 500, and the fix is to widen the pattern. |

## Concurrency limit

Two optional per-provider fields cap how many `/v1/*` requests the router forwards to a provider's upstream at the same time:

```yaml
providers:
  <provider-key>:
    upstream: <URL>
    maxConcurrentRequests: 8        # optional; cap concurrent /v1/* requests to this provider. Absent or 0 or negative = unlimited.
    maxConcurrentWaitSeconds: 30    # optional; how long a queued request waits for a slot before HTTP 429 (default 30)
```

- **Feature-off by default.** `maxConcurrentRequests` absent, `0`, or negative means unlimited — no queueing, no router-issued 429, byte-for-byte today's behavior. Existing configs are unaffected.
- **What happens at the cap.** Excess requests queue in a per-provider semaphore. A queued request that frees a slot within `maxConcurrentWaitSeconds` is forwarded to the upstream normally and unchanged — the client cannot tell it queued. A request still waiting when the wait elapses is answered HTTP 429 with an Anthropic-shaped `rate_limit_error` JSON body (`{"type":"error","error":{"type":"rate_limit_error",...}}`), never a 5xx, so the client's own backoff retries cleanly.
- **The 30s default wait.** `maxConcurrentWaitSeconds` defaults to 30 when absent, `0`, or negative on a capped provider (a provider with `maxConcurrentRequests > 0`). It is only consulted on a capped provider.
- **The slot is held for the whole request.** The concurrency slot is held from dispatch until the upstream round-trip returns, including streaming SSE responses that run for minutes. A client that disconnects while still queued never acquires a slot, so no concurrency is lost to dead connections.
- **Per-provider caps are independent.** Two providers that share one upstream each apply their own cap, so each provider's queue is its own budget. Two providers resolving to the same upstream HOST can nevertheless be bounded jointly — set one `upstreamHostLimits` entry for that host and every provider and pool member pointing at it draws from that one shared budget (see ## Upstream host limits). Without such an entry, combined concurrency to a shared upstream is the sum of the providers' caps.
- **Validation is lenient.** A negative `maxConcurrentRequests` is treated as unlimited and a negative `maxConcurrentWaitSeconds` as the 30s default — the config always loads, never fail-closed.
- **SIGHUP applies changes.** Both fields live in the same config that hot-reloads on SIGHUP — a changed cap (or its removal) is live without a restart. Requests already running keep counting against the new cap (see ## Reload → *Concurrency across a reload*).
- **Observability.** A router-issued 429 appears in the existing `[req] ... status=429` log line and the existing `4xx_rate_limited` class of `ccrouter_requests_total` — the same class as an upstream's own 429. The `[req]` line ends in ` reason=queue_timeout` for a member/provider-cap refusal, ` reason=host_queue_timeout` for a shared host-budget refusal and ` reason=upstream` for the upstream's own 429, and `ccrouter_rejected_total{reason}` carries the same split (full list of reasons in `docs/metrics.md`). Per-host in-flight is exposed by `ccrouter_upstream_inflight{host}` (see ## Upstream host limits and `docs/metrics.md`).
- **Suggested use.** `vllm.seibert.tools` enforces its own per-user concurrency ceiling of 16 requests per key owner (measured 2026-10-13, see ## Upstream pools → *Weekday-daytime capacity*). When a server is shared by several providers, bound it with one top-level `upstreamHostLimits` entry rather than relying on per-provider caps alone (see ## Upstream host limits); a per-provider `maxConcurrentRequests` at or below that ceiling remains useful for a provider with a server to itself.

## Upstream host limits

An optional top-level `upstreamHostLimits` map caps how many `/v1/*` requests reach one upstream HOST at the same time, summed across every provider and pool member whose upstream resolves to it:

```yaml
upstreamHostLimits:                 # optional; a host not named here is unlimited
  vllm.seibert.tools:
    maxConcurrentRequests: 8        # optional; Absent or 0 or negative = unlimited.
    maxConcurrentWaitSeconds: 30    # optional; how long a request waits for a host slot before HTTP 429 (default 30)
```

- **What it bounds.** The total concurrent `/v1/*` requests reaching one upstream host, summed across every provider and pool member whose upstream resolves to it. The per-provider `maxConcurrentRequests` (see ## Concurrency limit) bounds only that provider's own traffic, and a per-member cap (see ## Upstream pools) bounds only its own member's — neither can express a ceiling on the *server* those providers share. This is the bound spec 011 deliberately left out and spec 019 adds: the per-provider and per-member caps stay in force, and the host cap is layered on top as an additional, coarser bound.
- **Host key.** The upstream URL's host, lowercased, with the port appended as `host:port` only when it is explicit and not the scheme's default (80 for http, 443 for https). The path is ignored, so `https://vllm.seibert.tools` and `https://vllm.seibert.tools/v1` both key `vllm.seibert.tools`, and `http://127.0.0.1:8317` keys `127.0.0.1:8317`. Matching against the map is exact string equality, so write keys lowercased. Two upstreams that differ only by port are capped independently and need one entry each.
- **Feature-off by default.** An absent `upstreamHostLimits`, or a host not named in it, is unlimited: no queueing, no router-issued 429, byte-for-byte today's behavior. An entry naming a host no provider resolves to loads and is inert. There is no automatic derivation of host caps from provider config — a host is capped only when the operator names it.
- **At the cap.** A request bound for a capped host takes a host slot before it is forwarded. At the cap it waits in a bounded queue. If a slot frees within `maxConcurrentWaitSeconds` the request forwards unchanged and the client cannot tell it queued. If not, it is answered HTTP 429 with the same Anthropic-shaped `rate_limit_error` body as the provider cap (`{"type":"error","error":{"type":"rate_limit_error",...}}`), never a 5xx, and the body names no host, queue depth or provider. The slot is held for the whole request, including streaming SSE responses, and a client that disconnects while queued never takes one.
- **Composition with provider/member caps.** The host cap is layered OUTSIDE the per-provider / per-member cap. A request takes its host slot first, then its member slot, so the effective limit at any instant is the lower of the two. One consequence: when one provider's member cap is below the host cap and saturates, its queued requests still hold host slots, so requests to another provider on the same host can wait. The remedy is to raise that member cap to at least the host cap, or shorten that member's `maxConcurrentWaitSeconds` so requests queued behind it give up their host slots sooner. Lowering the member cap makes this worse, because more of that provider's requests then wait at the member level while still holding host slots.
- **Defaults and leniency.** `maxConcurrentWaitSeconds` defaults to 30 when absent, `0` or negative on a capped host. A negative `maxConcurrentRequests` is unlimited. The config always loads, never fail-closed.
- **SIGHUP applies changes.** A raised or lowered cap is live on the rebuilt handler tree without a restart, and a host removed from the map becomes unlimited. In-flight requests finish on the tree they started on and keep counting against the host's cap (see ## Reload → *Concurrency across a reload*).
- **Observability.** `ccrouter_upstream_inflight{host="<host-key>"}` is a gauge with one series per host the router serves, uncapped hosts included. For a capped host it is the shared slot occupancy, requests started before a reload included. It never exceeds the cap, except right after a reload lowered the cap below the number already running, until enough of them finish. A value pinned at the cap together with rising `4xx_rate_limited` means the cap is binding. For an uncapped host it is the live in-flight count. A host-cap 429 appears in the existing `[req] … status=429` log line, ending in ` reason=host_queue_timeout`, and is counted as `ccrouter_rejected_total{reason="host_queue_timeout"}` — distinct from a member-cap refusal's `queue_timeout`, so a binding host budget and a binding member cap are told apart. See `docs/metrics.md`. Tuning signals: a cap set too low shows sustained 429s at low load with the gauge pinned at the cap; a cap set too high shows upstream 5xx or a latency rise with the gauge below the cap.
- **Interaction with the 429 delay gate.** A host-cap 429 is issued beneath the provider's throttle gate, so on a provider with `throttle429Threshold` set it counts toward that threshold exactly like a member-cap 429 (see ## 429 delay gate).
- **Suggested use (the 2026-10-10 incident).** `seibert-vllm-default` (three time-windowed pool members, caps 16 / 32 / 32) and `seibert-dark-factory` (cap 16) all resolve to `vllm.seibert.tools`, so their individually-enforced caps summed to ~32 concurrent requests in the daytime window and ~48 at night or on weekends. On 2026-10-10 a fleet burst pushed the host over its capacity and it served nothing for ~17 minutes. One entry bounds the host regardless of provider config:

  ```yaml
  upstreamHostLimits:
    vllm.seibert.tools:
      maxConcurrentRequests: 8
      maxConcurrentWaitSeconds: 30
  ```

  Verify with `curl -fsS http://127.0.0.1:8788/metrics | grep ccrouter_upstream_inflight`.

## 429 delay gate

An optional per-provider gate paces `/v1/*` requests into a provider whose upstream is under a sustained 429 wall, instead of re-storming an upstream already refusing work. Two fields turn it on:

```yaml
providers:
  <provider-key>:
    upstream: <URL>
    throttle429Threshold: 3     # optional; enable adaptive pacing: once the 60s-windowed count of upstream 429s reaches this, subsequent /v1/* requests to THIS provider are delayed before forwarding (see below). Absent or 0 or negative = disabled.
    throttleMaxDelaySeconds: 30  # optional; upper bound of the pacing delay while throttled (default 30)
```

- **Feature-off by default.** `throttle429Threshold` absent, `0`, or negative means disabled — no pacing, no added latency, byte-for-byte today's behavior. Existing configs are unaffected.
- **What the gate does.** Once the windowed count of upstream 429 responses within the fixed 60s observation window reaches `throttle429Threshold`, the provider enters throttle and every subsequent `/v1/*` request to it waits the current pacing delay before the router forwards it. The 429'd request itself is never retried — the response passes through unchanged; the status is observed only to adjust future pacing.
- **The AIMD dynamics**, all bounded and fixed (not configurable): on entry the delay is 1s; each observed 429 doubles it (×2), capped at `throttleMaxDelaySeconds`; each clean 60s window (no 429) halves it (÷2); when it decays below 1s the provider exits throttle and requests forward undelayed.
- **The bounded pacing queue.** While throttled, at most 32 requests wait their pacing turn; a request that cannot be paced within the max delay is answered HTTP 429 with the same Anthropic-shaped `rate_limit_error` JSON body as the concurrency limiter (`{"type":"error","error":{"type":"rate_limit_error",...}}`), never a 5xx and never a hang. A client that disconnects while waiting is never forwarded and holds no slot.
- **Per-provider independence.** Each provider's throttle state is its own — throttling one provider neither delays nor blocks another, even when two providers share one upstream.
- **Provider-level only.** Unlike `maxConcurrentRequests` / `maxConcurrentWaitSeconds`, the throttle knobs are read at provider level only and are NOT copied onto `upstreams:` pool members — a throttle field on a member is silently ignored (set both on the provider block).
- **Validation is lenient.** A negative `throttle429Threshold` is treated as disabled and a negative `throttleMaxDelaySeconds` as the 30s default — the config always loads, never fail-closed.
- **SIGHUP applies changes.** Both fields live in the same config that hot-reloads on SIGHUP — the reloader rebuilds the per-provider gates, so changed values are live without a restart. Throttle state is in-memory per provider, so a reload resets a throttled provider to not-throttled; it re-accumulates the window on the next 429s — reversible by design.
- **Observability.** Entry/exit log lines `[throttle] provider=<name> state=on` / `state=off` at INFO, each paced request at glog `-v` ≥ 4, and the model router's existing `[req] ... latency=` includes the pacing delay. A new additive counter `ccrouter_throttled_total{provider}` counts paced requests (see `docs/metrics.md`); the `status_class` enum and `4xx_rate_limited` classification are unchanged — an upstream 429 still lands in `4xx_rate_limited`.
- **Suggested use.** Observed live 2026-08-26, z.ai `glm-5.3-flash[1m]` (provider `zai/0`) entered a sustained 429 wall. Set `throttle429Threshold: 3` and `throttleMaxDelaySeconds: 30` on that provider so the router paces traffic into the breathing window instead of re-storming an upstream already refusing work. The zero=disabled regression check: on a benign provider, `throttle429Threshold: 0` keeps traffic flowing with no `[throttle]` lines and no added latency.

## Cold-start admission gate

An optional per-provider gate admits new sessions into a provider whose backend has a throughput ceiling on cold prefill — the expensive first pass over an uncached context. A burst of brand-new sessions each carrying a large uncached context can push a backend past that ceiling even when the request count itself looks modest; this gate is the server-side admission point for that burst. It sits inside the 429 delay gate — see ## 429 delay gate — so a request the throttle gate is pacing waits there first and only then reaches the cold gate. Three fields turn it on:

```yaml
providers:
  <provider-key>:
    upstream: <URL>
    coldPrefillBudgetTokens: 65536  # optional; enable cold-start admission: ceiling on in-flight cold-prefill tokens for THIS provider (see below). Absent or 0 or negative = budget check off.
    coldSessionWindowSeconds: 600   # optional; window deciding whether a session is new; absent or 0 or negative = 600 (default 600)
    newSessionRatePerMinute: 2      # optional; cap on newly-seen session ids admitted per minute (no burst); absent or 0 or negative = rate check off.
```

- **Feature-off by default.** When `coldPrefillBudgetTokens` and `newSessionRatePerMinute` are both absent, `0`, or negative, the gate is a no-op and the request path is byte-for-byte identical to a release without it. Either check alone enables the gate. Existing configs are unaffected.
- **`coldPrefillBudgetTokens` — the prefill ceiling.** The ceiling on the total estimated in-flight cold-prefill tokens the router admits for this provider at once. **Default: off** — absent, `0`, or negative disables the budget check (the rate check, if enabled, still applies).
- **`coldSessionWindowSeconds` — the new-session window.** The window that decides whether a session is new. **Default: 600 seconds** — absent, `0`, or negative resolves to 600 at wiring, and it is only consulted while the gate is enabled.
- **`newSessionRatePerMinute` — the new-session rate cap.** The cap on newly-seen session ids admitted per minute. There is **no burst**: the token bucket holds at most one token, so admissions are spaced by the refill interval (60s / rate) and a second id is admitted only once the refill has credited it — at 2/min that is one new session every 30 seconds. **Default: off** — absent, `0`, or negative disables the rate check (the budget check, if enabled, still applies).
- **Cold vs warm.** A request whose `x-session-id` (read from the request context) was last seen inside the window is WARM and is never held — no wait, no reservation, no new behaviour. A request whose id is absent, unknown, or last seen outside the window is COLD and is charged a prefill estimate.
- **The estimate.** A cold request's prefill cost estimate is its request body size divided by 3.5 (the router computes this with integer arithmetic). A body whose size is unknown (a chunked request with a negative `Content-Length`) yields an estimate of zero and forwards with no reservation.
- **What the gate does.** A cold request is admitted while its estimate fits the remaining budget and the rate allowance allows it. The excess waits in a bounded queue; a request that cannot be admitted within the max wait — or that arrives when the queue is full — is answered HTTP 429 with the same static Anthropic-shaped `rate_limit_error` body as the concurrency limiter (`{"type":"error","error":{"type":"rate_limit_error",...}}`) and an integer `Retry-After` header in the range 1–60, so the client's own backoff retries cleanly. Never a 5xx, never a dropped request. The refusal body is the existing static generic constant — it carries no queue depth, provider name, upstream URL, or session-identifying value.
- **The reservation is released on the first content delta.** Budget is released the moment the response stream emits its first content delta — the point at which prefill has finished — not on a timer and not at message start. It is also released when the response ends or the client disconnects, so a stream end or an upstream error frees it too. A client that disconnects while waiting never holds a queue slot or a reservation.
- **Fixed internal constants (not knobs).** The rate token-bucket capacity (1 — the bucket never holds a second token, which is what removes the burst), the bounded queue capacity (32), the max queue wait (30 seconds), the estimate divisor (3.5), and the `Retry-After` clamp (1–60 seconds) are fixed internals. They are documented here as defaults and are NOT configurable — no per-model or per-session budget, no circuit breaker, no new `status_class` value, no persistent queue.
- **Provider-level only.** The three knobs are read at provider level only and are NOT copied onto `upstreams:` pool members — a cold knob on a member is silently ignored (the same rule the ## 429 delay gate section states; set the knobs on the provider block).
- **Validation is lenient.** A negative budget or rate disables that check while the other still applies; a negative (or zero) window falls back to 600 seconds. No value fails `config.Load` — the config always loads, never fail-closed.
- **SIGHUP applies changes.** All three fields live in the same config that hot-reloads on SIGHUP — the reloader rebuilds the per-provider gates, so changed values are live without a restart. The admission state survives the reload: an established session stays warm, cold prefill still running counts against the new budget, and the new-session rate is not refilled. It is in-memory, so a restart resets it, and enabling the gate on a provider that had it off starts with every session cold.
- **Observability.** Each delayed and each refused cold request emits one INFO line: `[coldgate] provider=<name> decision=delayed reason=<budget|rate>` or `[coldgate] provider=<name> decision=refused reason=<budget|rate|queue_full|timeout>`. Raw session ids are never logged. Four additive series are documented in `docs/metrics.md`; the `status_class` enum and `4xx_rate_limited` classification are unchanged — a refusal still lands in `4xx_rate_limited`.
- **Suggested use.** A provider backing a fleet with a single large-context model: set `coldPrefillBudgetTokens` to the backend's cold-prefill ceiling, leave `coldSessionWindowSeconds` at its 600 default, and set `newSessionRatePerMinute` to the number of new sessions per minute the backend can absorb. Established sessions are never held, so an in-progress conversation pays no admission latency.

## TTFT backpressure and circuit breaker

Two optional per-provider knobs make the router react to a provider that has gone slow or is failing. They extend the ## Cold-start admission gate: the backpressure loop adjusts that gate's effective cold-prefill budget, and the circuit breaker sits outside every other gate so an open breaker short-circuits the whole provider.

```yaml
providers:
  <provider-key>:
    upstream: <URL>
    coldPrefillBudgetTokens: 65536      # required for backpressure to have an effect
    ttftBackpressureThresholdSeconds: 20 # optional; enable TTFT backpressure (see below). Absent or 0 or negative = disabled (the default).
    breakerFailureThreshold: 5           # optional; enable the circuit breaker (see below). Absent or 0 or negative = disabled (the default).
```

- **Feature-off by default.** Both knobs are absent, `0`, or negative by default. With both off, the wired request tree is byte-for-byte identical to a release without them and neither new Prometheus series exists. Existing configs are unaffected.
- **`ttftBackpressureThresholdSeconds` — the backpressure loop.** Enables the per-provider loop that watches the provider's own measured cold time-to-first-token (TTFT) and adjusts its effective cold-prefill budget. **Default: off** — absent, `0`, or negative disables it. It has an effect only when `coldPrefillBudgetTokens > 0`, because it adjusts that budget; with no cold budget configured the knob is inert. The recommended starting value is `20`.
- **`breakerFailureThreshold` — the circuit breaker.** Enables the per-provider breaker: after this many consecutive upstream failures — a 5xx response, including the router's reverse proxy answering 502/504 for an upstream timeout — the provider is opened and every request to it is answered HTTP 429 with an integer `Retry-After` for the open period, without invoking the upstream. **Default: off** — absent, `0`, or negative disables it. It is independent of the cold-start gate. The recommended starting value is `5`.
- **What the backpressure loop does.** Over a fixed 60-second window it evaluates the provider's median cold TTFT together with the upstream failures seen in the same window, and adjusts the effective budget at most once per window. A window with any upstream failure, or whose median cold TTFT rose above the threshold, halves the budget; a failure-free window whose median sits below the clean line grows it by a fixed step; a window whose median sits between the two holds the budget, so the loop does not oscillate around the threshold. The cold gate reads the live budget on every admission, so a halving takes effect on the next cold request rather than only after a restart.
- **Fixed internal constants (not knobs).** The backpressure loop's observation window (60 seconds), clean-recovery median threshold (8 seconds), growth step (8192 tokens), and floor divisor (16 — the budget never falls below `ceiling/16`) are fixed internals, as are the breaker's open period (30 seconds) and the single probe admitted per open→half-open transition. They are documented here as defaults and are NOT configurable — there are no config fields, opt-out flags, or tunable thresholds beyond the two knobs above.
- **What the breaker does.** While open, every request is answered HTTP 429 with a static Anthropic-shaped `rate_limit_error` body — `upstream is currently unavailable, please retry later`, unlike the `too many concurrent requests` of the load gates — and an integer `Retry-After` equal to the open period (30 seconds); the upstream is never invoked, and the router never answers a client with a 5xx of its own making. When the open period elapses the breaker admits exactly one probe while concurrent requests are answered 429: a probe whose response is not a failure closes the breaker and resets the count, and a failing probe reopens it for a further open period. A non-5xx response resets the consecutive-failure count; a client disconnect is never counted as a failure.
- **A local network failure is not an upstream failure.** When the router's own network is missing — a DNS lookup error, or no route to the network or host — the client gets the usual 502, but neither the breaker nor the backpressure loop counts it, so the first request after the network returns is forwarded. The log says `[proxy] ... -> local network error: ...` instead of `-> upstream error: ...`. A refused connection, a connect timeout to a resolved address and an upstream 5xx still count. Two upstream faults look the same and therefore never open the breaker: a misspelled upstream host (a DNS lookup error) and a switched-off machine on the router's own LAN, when the system reports `no route to host`. Clients keep getting the 502 for those.
- **The breaker sits outermost.** It wraps the provider handler outside the 429 delay gate and the cold-start gate, so an open breaker short-circuits the whole provider — neither inner gate is reached while it is open. The backpressure controller is constructed alongside the cold-start gate and adjusts that gate's effective budget.
- **Provider-level only.** Both knobs are read at provider level only and are NOT copied onto `upstreams:` pool members — a knob on a member is silently ignored (the same rule the ## 429 delay gate and ## Cold-start admission gate sections state; set the knobs on the provider block).
- **Validation is lenient.** A negative threshold or breaker value disables that behaviour — the config always loads, never fail-closed.
- **SIGHUP applies changes.** Both fields live in the same config that hot-reloads on SIGHUP — the reloader rebuilds the per-provider tree, so changed values are live without a restart. Both behaviours keep in-memory state, so a reload resets the effective budget to the configured ceiling and resets the breaker to closed; they re-accumulate from the next requests — reversible by design.
- **Observability.** Each budget change emits one INFO line `[backpressure] provider=<name> budget=<n>` and each breaker state transition one INFO line `[breaker] provider=<name> state=open|half-open|closed`. Two additive series are documented in `docs/metrics.md`: `ccrouter_cold_prefill_budget_tokens{provider}` (the live effective budget) and `ccrouter_breaker_state_transitions_total{provider,state}` (the transitions, with the three `state` series pre-initialized to 0 for an enabled provider). The `status_class` enum and `4xx_rate_limited` classification are unchanged — a breaker 429 and a budget refusal both land in `4xx_rate_limited`.
- **Suggested use.** A provider whose backend degrades under a burst of large uncached contexts: set `coldPrefillBudgetTokens` to the backend's cold-prefill ceiling and `ttftBackpressureThresholdSeconds: 20`, so the router admits less cold work as measured prefill latency rises, without a code change. A provider behind a flaky upstream: set `breakerFailureThreshold: 5` so a run of upstream 5xx answers 429 (which clients retry with backoff) instead of piling 5xx on the client.

## Upstream pools

A provider with more than one server replaces the single `upstream:` field with an `upstreams:` list — a pool of servers the router spreads sessions and keyless traffic across. Each entry carries its own URL, optional token, weight, and per-server concurrency cap:

```yaml
providers:
  <provider-key>:
    upstreams:
      - upstream: http://vllm-1:8000
        token: "<key>"
        weight: 2
        maxConcurrentRequests: 8
        maxConcurrentWaitSeconds: 30
      - upstream: http://vllm-2:8000
        weight: 1
```

- **Schema recap.** `upstreams:` is the alternative to `upstream:` for a provider with more than one server; the two are mutually exclusive, and a provider setting both fails to load. The legacy single `upstream:` / `token:` / provider-level `maxConcurrentRequests` / `maxConcurrentWaitSeconds` form loads unchanged as a one-entry pool with weight 1 — the provider-level caps become the single entry's caps, so nothing an operator has today needs editing.
- **Per-entry fields.** `upstream` is required on every entry. `token` is per-member: absent means the client's `Authorization` header passes through, exactly like the provider-level token semantics. `weight` defaults to `maxConcurrentRequests` when that cap is positive (so an 8/4/4/4 pool weights pinned sessions 8:4:4:4), and to 1 when the member is uncapped; a negative weight is rejected at config load, and `weight: 0` or an absent key takes that default. An explicit positive `weight` always overrides. `maxConcurrentRequests` / `maxConcurrentWaitSeconds` are the per-member cap with the same spec-011 semantics as the provider-level fields (see ## Concurrency limit).
- **Session pinning.** A client that sets an `x-session-id` header (e.g. `ANTHROPIC_CUSTOM_HEADERS='{"x-session-id":"<id>"}'` in Claude Code) is pinned to the same pool member on every request via a weighted ring hash of the id — deterministic and stateless (FNV-1a over the id, no session→member map), so the session's upstream prompt cache stays warm on that one server, including across restarts. The header is stripped before forwarding, so upstreams never see it, and it is used only for pinning, never for auth. An absent header means a keyless request.
- **Co-located pool spreading.** When every member of a pool resolves to the same `upstream` URL (e.g. one proxy fronting one backend behind several API keys), session pinning is skipped: every request — with or without `x-session-id` — goes to the least-loaded member by utilization (in-flight divided by `maxConcurrentRequests`), with round-robin tie-breaking among equally-utilized members. The shared backend already shares its prompt cache across members, so pinning buys no cache warmth while it can pin a session onto a member whose upstream per-user bucket is already busy. Pools whose members point at distinct `upstream` URLs keep session pinning unchanged.
- **`stickySessions: false` (provider field).** Optional per-provider boolean, default `true`. When set to `false`, session pinning is disabled for this provider's pool even when members point at distinct upstream URLs: every request goes to the least-loaded eligible member by current utilization (in-flight divided by `maxConcurrentRequests`, round-robin ties). Use it when all pool members lead to the same backend and any member is equally good.
- **429 failover.** When a member answers an upstream HTTP 429, the pool retries the request on another untried eligible member (at most one attempt per eligible member, least-utilized first). Only when every eligible member has answered an upstream 429 is the last 429 response returned to the client. Router-local 429s (the concurrency limiter's queue timeout, cold-start gate, circuit breaker, throttle gate) are not retried, because those gates are shared by the whole provider. Non-429 responses are passed through unchanged, and the request body is replayed for the retry.
- **Saturation spillover.** A pinned request whose member's concurrency limiter has no free slot spills over immediately (zero wait) to the least-utilized eligible sibling that has a free slot, so it does not queue while a sibling sits idle. When no sibling has a free slot the request queues on the pinned member as before and is 429'd after `maxConcurrentWaitSeconds`. Spillover trades that one request's prompt-cache warmth on the pinned member for availability.
- **Keyless least-loaded.** A request without `x-session-id` is sent to the least-loaded member by utilization — in-flight requests divided by the member's `maxConcurrentRequests` (raw in-flight count for an uncapped member) — with round-robin tie-breaking among equally-utilized members, so keyless floods (e.g. dark-factory containers) spread across the pool in proportion to each member's cap instead of stacking on the first-declared server.
- **Members with the same key share one count.** Members of one provider with the same `upstream` and the same effective token (their own `token`, else `default_token`) share one in-flight count, and each admits a request only while that count is below its own `maxConcurrentRequests`. The upstream enforces its limit per key owner, so when a day member (cap 16) takes over from a night member (cap 32) on the same key, requests the night member is still running count against the 16. Two such members eligible at the same time therefore do not add up their caps. Members with different tokens or upstreams, members without a token, and members of different providers count separately: two members each allowing 8 allow 16 together. Members on the same host still share an `upstreamHostLimits` budget when one is configured for that host (see ## Upstream host limits). A request that queues past `maxConcurrentWaitSeconds` is answered HTTP 429 with the same Anthropic-shaped `rate_limit_error` body as the provider-level cap (see ## Concurrency limit).
- **Member down.** A member that fails answers with the existing sanitized 502 (unchanged behavior) — there is no probe-and-rotate. The operator removes or repairs the member and SIGHUPs, and the next `[route]` log line reflects the pool without it.
- **Client disconnect while queued.** No slot is held — a slot is acquired only at dispatch — so a client that disconnects while queued never consumes concurrency, and the 429 write to the dead connection fails harmlessly (spec-011 semantics).
- **Observability.** Each dispatch logs `[route] session=<id> upstream=<url>` at glog `V(3)` (silent at the default `V(2)`; sampled at most once per 10s, every line at `V(4)+`) — the operator evidence that a session is pinned and that keyless load is spreading. The always-on `[req]` line names the serving member by its zero-based pool index: `provider=<name>/<index>` (member 0 = the first declared upstream, member 1 = the second, …); the suffix is always present, so `provider=X/0` on a single-upstream provider is indistinguishable from a one-member pool by shape. A request refused before any member was selected — by the provider's circuit breaker, throttle gate or cold-start gate — logs `provider=<name>/-`, never `/0`: no member saw it, and `/0` would name the first declared member (on a weekday/night/weekend pool, the weekday-day member) as the one that served it. `[route]`, `[inbound.end]`, and the metrics are unchanged.
- **SIGHUP applies changes.** A change to `upstreams:` (add/remove a member, change a weight or cap) applies on SIGHUP without a restart — the reloader rebuilds the pool tree from the edited config.
- **Suggested use.** DeepSeek vLLM instances behind an upstream per-user ceiling (8 in this example): give each member `maxConcurrentRequests: 8` so the router queues instead of the upstream rejecting, and pin every Claude Code session to its own member so each session's prompt cache stays warm on one server:

```yaml
providers:
  seibert-vllm-default:
    upstreams:
      - upstream: http://vllm-1:8000
        weight: 1
        maxConcurrentRequests: 8
      - upstream: http://vllm-2:8000
        weight: 1
        maxConcurrentRequests: 8
    models:
      - "deepseek-v4-*"
```

With two Claude Code sessions (each set `ANTHROPIC_CUSTOM_HEADERS='{"x-session-id":"<unique id>"}'`), the `[route] session=<id> upstream=<url>` lines name a distinct member per session, and every request within one session names the same member — two sessions, two servers, warm caches on both.

- **Weekday-daytime capacity (`seibert-vllm-default`, decided 2026-10-13).** The day key's per-user ceiling at `vllm.seibert.tools` is **16**. A direct concurrent probe answered every request with `429 too many concurrent requests (max 16 per user)` while the router already held 16 in flight on the day member. The ceiling comes from the gateway's per-user concurrency limit, which it lifts only in its off-hours window (default weekdays 18:30–06:00). The weekday-day member keeps `maxConcurrentRequests: 16`, equal to the ceiling, by operator decision: use every slot the gateway grants, and never more, so the vLLM cluster is not overwhelmed. An occasional failed request is acceptable because Claude Code retries a 429 with backoff. The trade-off: at a full 16 the router never queues before the upstream does, so a request the upstream still counts (another client on the same key, or a slot the gateway has not yet released) is refused upstream with a `[req] … reason=upstream` 429 rather than waiting in the router's queue. Lowering the member cap to 15 or 14 would turn those into router queue waits, at 6% or 12.5% of daytime capacity.

## Time-of-day windows

A pool member can declare an optional `window:` block that restricts when it is eligible for a dispatch — so one provider can serve the same endpoint with different keys at different times of day (the normal-rate key during business hours, the unlimited key off-peak) with no operator action at the boundary:

```yaml
providers:
  <provider-key>:
    upstreams:
      - upstream: <URL>
        token: "<day-key>"
        window:
          from: "08:00 Europe/Berlin"
          until: "18:00 Europe/Berlin"
      - upstream: <URL>
        token: "<night-key>"
        window:
          from: "18:00 Europe/Berlin"
          until: "08:00 Europe/Berlin"
```

The legacy single `upstream:` provider form carries the same `window:` at provider level, applied to its implicit single member (see the schema recap below).

- **What it is.** A member's `window:` has two fields, `from` and `until`, each a time-of-day value in the `"HH:MM <location>"` form (e.g. `"18:00 Europe/Berlin"`). Each value carries its IANA location inline — the boundary is the location's wall clock, never the router host's local time, and there is no separate timezone field. The legacy single `upstream:` / `token:` provider form accepts the same `window:` at provider level; it applies to the implicit single member of the one-entry pool (see the note below).
- **Eligibility semantics.** A member is ELIGIBLE for a dispatch only while "now" (the router's injected clock — see `WithCurrentDateTime` in `pkg/factory/factory.go`) is inside `[from, until)` — the `from` boundary is inclusive, the `until` boundary exclusive. A member whose window does not contain "now" is INELIGIBLE: it is skipped by BOTH session pinning (the weighted ring hash only considers eligible members) and keyless least-loaded selection, and it is not a valid overflow target. A member with no `window:` is always eligible — today's behavior, byte-for-byte. Two members whose windows overlap at the same moment are BOTH eligible and selected by the normal pinning / least-loaded rules (see ## Upstream pools) — overlap does not prefer one member over another.
- **Overnight wrap.** `from` after `until` wraps overnight: `from: "22:00"` `until: "06:00"` covers 02:00 and excludes 14:00. `from` == `until` is an empty window (never eligible) — avoid it.
- **Provider fall-through.** When no member of a provider's pool is eligible, the provider itself is ineligible for that dispatch: the model falls through declaration order to the next matching provider that has an eligible member, then to `default_provider`. A closed window is ELIGIBILITY, never a failure — no router error, no HTTP 429, no health check, no probing. The complementary-window config below guarantees at least one eligible member per period, so the fall-through is the safety net, not the normal path.
- **Session re-resolution.** Pinning is stateless: a session pinned to a member whose window closes mid-session re-resolves to an eligible member on its next request (the cache on the old member is lost — unavoidable, its key is unusable), and a stream already dispatched completes even if the boundary passes mid-request.
- **Queued requests at a boundary.** A request still queued for a member's slot (`maxConcurrentRequests` reached) when the pool's eligible set changes is handed back and selected again over the new set within ~500ms, so at a day→night switch the requests queued for a day slot move to the night member instead of waiting for day slots to free. Its `maxConcurrentWaitSeconds` wait starts again on the new member. A request already holding a slot is never moved, and the host budget (`upstreamHostLimits`) still bounds the total while the old member's requests run.
- **Observability.** When the router falls through because the first matching provider's pool is fully closed, it logs `[route] provider=<p> window=closed -> <fallback>` at glog V(2) — visible at the default verbosity, unlike the `[route] session=<id> upstream=<url>` and `[route] model=... matched ...` detail lines (V(3)) — the operator evidence that the window boundary is behaving as configured. Each dispatch still logs the normal `[route]` line naming the serving member.
- **Validation.** Malformed times (e.g. `"25:00 Europe/Berlin"`) and unknown IANA locations (e.g. `"18:00 Mars/Olympus"`) are rejected at config load, as is a `window:` with only one boundary (a `window:` block present but missing `from` or `until` fails validation — the block is all-or-nothing). A provider-level `window:` combined with an `upstreams:` list is rejected — windows live on pool members. A valid-but-wrong location (e.g. `Europe/London` for `Europe/Berlin`) passes validation and shifts the boundary by its offset — the operator verifies the `[route] … window=closed` lines against the expected boundary (see Observability) and corrects the value via SIGHUP.
- **SIGHUP.** A change to a member's `window:` (or the member list) applies on SIGHUP without a restart — the reloader rebuilds the pool tree from the edited config (see ## Reload).
- **Security.** The window is server-side config + server clock, evaluated per request; a client cannot influence which window applies, and the window never widens access or bypasses `allowedApiKeys`. The complementary-window config below guarantees the off-peak unlimited key is only ever used inside its window.

A member can go one step further and restrict eligibility to a WEEKDAY subset rather than (or alongside) a time window.

- **What it is.** A member can declare an optional `days:` weekday allow-list as a sibling of `window:` — a comma-separated list of lowercase English weekday names (`monday`..`sunday`) with an optional trailing inline IANA location, e.g. `"saturday, sunday Europe/Berlin"`. Absent = every day — byte-for-byte today's behavior. The legacy single `upstream:` provider form carries the same `days:` at provider level, applied to its implicit single member, exactly like the provider-level `window:`.
- **Eligibility AND.** A member is ELIGIBLE for a dispatch only while BOTH conditions hold: `(window absent OR window contains "now") AND (days absent OR today's weekday is in days)`. The weekday is resolved in the member's attached IANA location, in precedence order: the inline location on the `days:` value, else the `window:` `from`/`until` location, else UTC — so the boundary is the location's calendar, never the router host's local day. A member with `days:` but no `window:` is eligible ALL DAY on those weekdays — this is how the weekend use case below expresses "all day on Saturday and Sunday" (the `window:` block has no all-day value).
- **Location + fail-closed rule.** A member with `days:` and no `window:` MUST carry the inline location on its `days:` value — config load rejects a days-only member whose `days:` has no location, so it can never silently resolve its weekday in UTC and drift from its sibling members' calendar. A member with `days:` AND a `window:` may omit the inline location — the window's `from`/`until` location governs both boundaries.
- **Validation.** Unknown weekday names (e.g. `funday`) and an empty value (`days: ""`) are rejected at config load, as is a provider-level `days:` combined with an `upstreams:` list. The 7 canonical names are `monday` `tuesday` `wednesday` `thursday` `friday` `saturday` `sunday` (lowercase; no abbreviations, no `monday..friday` ranges, no numeric indices). A valid-but-wrong location (e.g. `Europe/London` for `Europe/Berlin`) passes validation and shifts both the weekday and time boundaries by its offset — verify the `[route]` lines against the expected boundary and correct via SIGHUP.
- **Ineligibility semantics (unchanged from `window:`).** A member outside its `days:` is excluded from BOTH session pinning (the weighted ring hash only considers eligible members) and keyless least-loaded selection; when no member of a provider's pool is eligible the provider falls through declaration order to the next matching provider or `default_provider`, logged as `[route] provider=<p> window=closed -> <fallback>` at V(2) — eligibility, never an error, never a 429 (the fall-through line keeps the `window=closed` wording).
- **SIGHUP.** A change to a member's `days:` (or the member list) applies on SIGHUP without a restart — the reloader rebuilds the pool tree from the edited config (see ## Reload).
- **Security.** `days:` is server-side config + the router's injected clock, evaluated per request; a client cannot influence which member applies, and it never widens access or bypasses `allowedApiKeys`.

The operator pattern this feature exists for: one provider serving the same endpoint with two keys, each restricted to its own period:

```yaml
providers:
  seibert-vllm-default:
    upstreams:
      - upstream: http://vllm:8000
        token: "<normal-rate-key>"
        maxConcurrentRequests: 16
        window:
          from: "08:00 Europe/Berlin"
          until: "18:00 Europe/Berlin"
      - upstream: http://vllm:8000
        token: "<unlimited-off-peak-key>"
        maxConcurrentRequests: 50
        window:
          from: "18:00 Europe/Berlin"
          until: "08:00 Europe/Berlin"
    models:
      - "deepseek-v4-*"
```

With complementary windows, business hours (08:00–18:00 Europe/Berlin) are served by the day member/key at its 16-request cap, and off-peak by the night member/key at its 50-request cap — exactly one eligible member per period, so the unlimited key is never touched during business hours and no operator action is needed at the boundary. The `[route]` lines name the day member during business hours and the night member off-peak.

Adding `days:` extends the same one-member-per-period pattern across the weekday boundary: the unlimited key serves all day on weekends, while the day/night keys own Monday–Friday. One provider, three members — the weekday-day member (normal-rate key, cap 16, business-hours window), the weekday-night member (unlimited key, cap 50, off-peak window), and the weekend member (`days: "saturday, sunday Europe/Berlin"`, the SAME unlimited off-peak key, cap 50, NO `window:` — so it is eligible ALL DAY on Saturday and Sunday):

```yaml
providers:
  seibert-vllm-default:
    upstreams:
      - upstream: http://vllm:8000
        token: "<normal-rate-key>"
        maxConcurrentRequests: 16
        days: "monday, tuesday, wednesday, thursday, friday"
        window:
          from: "08:00 Europe/Berlin"
          until: "18:00 Europe/Berlin"
      - upstream: http://vllm:8000
        token: "<unlimited-off-peak-key>"
        maxConcurrentRequests: 50
        days: "monday, tuesday, wednesday, thursday, friday"
        window:
          from: "18:00 Europe/Berlin"
          until: "08:00 Europe/Berlin"
      - upstream: http://vllm:8000
        token: "<unlimited-off-peak-key>"
        maxConcurrentRequests: 50
        days: "saturday, sunday Europe/Berlin"
    models:
      - "deepseek-v4-*"
```

Exactly one eligible member exists per (day, time): the day member during Mon–Fri business hours (08:00–18:00 Europe/Berlin, its 16-request cap), the night member Mon–Fri off-peak (18:00–08:00, its 50-request cap), and the weekend member all day Saturday and Sunday (50-request cap, no window to close). The unlimited key therefore serves all day on weekends and is never touched Monday–Friday, with no operator action at any day/time boundary. Note the full weekday list is written out (`monday, tuesday, ...`) because the format has no `monday..friday` range sugar — the `[route]` lines name the weekend member all day Sat+Sun, the day member during Mon–Fri business hours, and the night member Mon–Fri off-peak.

The per-entry `days:` sits alongside the per-entry `window:` / `weight` / `maxConcurrentRequests` / `maxConcurrentWaitSeconds` fields documented in ## Upstream pools, and the provider-level `days:` on the legacy single-`upstream:` form behaves exactly like the provider-level `window:` (copied onto the implicit single member).

## Auth

A provider — and every `Upstream` pool member (see ## Upstream pools) — resolves its outbound `Authorization` at wiring time in this frozen three-way order:

1. **Its own `token:` wins when set.** A pool member's per-entry `token:`, or a legacy provider-level `token:` (which `normalizeUpstreams` copies onto the implicit single member), replaces the outbound `Authorization` with `Bearer <token>`.
2. **Else the top-level `default_token:`.** A provider/member with no `token:` of its own inherits the shared global key — the outbound `Authorization` becomes `Bearer <default_token>`.
3. **Else passthrough.** With neither set, the client's `Authorization` header is forwarded verbatim — Claude Code's subscription OAuth bearer passes through untouched and the router never holds it.

There is NO per-provider opt-out that forces passthrough while a global default is set — a provider needing a different key (a separate vLLM quota, the off-peak window keys from ## Time-of-day windows) declares its own `token:` and overrides.

| `token:` field | Behavior |
|---|---|
| set | Replace the outbound `Authorization` with `Bearer <token>` — overrides `default_token:`; used for fixed-token providers (MiniMax, Ollama, vLLM) |
| absent/empty + `default_token:` set | Replace the outbound `Authorization` with `Bearer <default_token>` — one shared key defined once, no per-provider copies |
| absent/empty + no `default_token:` | Forward the client's `Authorization` header verbatim — used for Anthropic subscription (Claude Code's OAuth bearer passes through untouched) |

- **Top-level placement.** `default_token:` is a top-level config key at the same level as `providers:` / `router:`; absent or empty means no global default — today's behavior. The resolution applies uniformly at the member level: a pool member's per-entry `token:` (see ## Upstream pools) and the legacy provider-level `token:` (copied onto the implicit single member) both override the global default.
- **SIGHUP.** A change to `default_token:` applies on SIGHUP without a restart — the reloader rebuilds the router tree from the edited config (see ## Reload), and the next request's `[upstream.headers]` `len=N` reflects the new key.
- **Security / redaction.** The global default is operator config read only at wiring — never from client input, so a client cannot influence which token the router sends. Like every token it flows only in the outbound `Authorization` header, is never echoed to a client or exposed via `/metrics` or admin endpoints, and never reaches logs or trace files: the V(3) `[upstream.headers]` line shows it as `<redacted len=N>` — the `len` distinguishes the inheriting key from an overriding key without printing either, the operator's live smoke evidence — and trace files redact `Authorization` (see ## Trace). The router never stores or logs token values, `default_token:` included; trace files inherit the same invariant — see ## Trace.
- **Worked note.** With `default_token:` set, every no-token provider inherits it — the passthrough case exists on configs WITHOUT a global default (backward-compatible), which is the subscription-OAuth flow.

## Routing by API key

Two optional config fields define key-based authentication and routing: a top-level `allowedApiKeys` registry and an optional per-provider `allowedApiKeys` list.

```yaml
allowedApiKeys:                       # optional; registry of keys that authenticate non-loopback /v1/* requests
  - "<KEY>"
  - "<KEY2>"

providers:
  <provider-key>:
    allowedApiKeys:                   # optional; this provider's routing pin
      - "<KEY>"
```

- **Feature-off by default.** Absent, `null`, and empty lists are equivalent and all mean: no key enforcement and no key routing — the `/v1/*` path behaves byte-for-byte exactly as it does today. Existing single-user localhost configs are unaffected.
- **Valid inbound key set.** The set of keys that authenticate a non-loopback caller is the top-level registry when non-empty, else the union of all providers' lists. Adding or removing a key there is the rotation operation.
- **Duplicate claims fail load.** Two providers declaring the same key in their `allowedApiKeys` is ambiguous and rejected at config load with an error naming the key and both providers — never a silent first-wins at runtime. A key in both the top-level registry and a provider's list is not a duplicate.
- **The routing rule.** A request whose presented `x-api-key` value is in a provider's list is dispatched to that provider (its outbound token), overriding model-glob selection — provided the requested model is one that provider serves: it matches one of the provider's `models:` globs after global alias resolution (raw model name when the provider sets `ignoreGlobalAliases: true`), or is a key in the provider's own `aliases:`. A model the pinned provider does not serve is not claimed by the pin and falls through to the model-glob walk, so a key-pinned deepseek session requesting a Claude model still reaches the provider whose globs serve it. A key that is valid but claimed by no provider routes exactly like a keyless request — glob match, then `default_provider`. A keyless request is unchanged.
- **The non-loopback auth gate.** With a non-empty registry, every non-loopback `/v1/*` request must present a registry key in the `x-api-key` header or it is refused with `401 Unauthorized` (constant-time comparison via `crypto/subtle`; neither the presented nor the configured key is ever logged). Loopback requests are exempt — the operator's own Claude Code on the host keeps working keyless — but their `x-api-key` is still stripped outbound. Loopback classification is the **source** address (`ip.IsLoopback()`): on macOS Docker Desktop, container traffic via `host.docker.internal` arrives at the host loopback, so local YOLO containers are exempt even though the destination IP is non-loopback (verified 2026-08-24).
- **Outbound hygiene.** `x-api-key` is stripped from a cloned request before it is forwarded, in every letter case, so a caller's key never reaches an upstream. `Authorization` behavior is unchanged: a provider with a `token:` sends `Bearer <token>`, a provider without one passes the client's header through.
- **SIGHUP applies changes.** Both `allowedApiKeys` fields live in the same config that hot-reloads on SIGHUP — edit the file, `kill -HUP $(pgrep claude-code-router)`, and new keys (or their removal) are live without a restart.
- **Caller side.** How a caller presents a key depends on whether the request arrives loopback:
  - **Truly remote caller** (another host, a cluster pod, LAN): must set `ANTHROPIC_API_KEY` — Claude Code sends it as `x-api-key`, which the router validates and routes by. This is the `allowedApiKeys` gate in action.
  - **Local Docker container** (macOS Docker Desktop, `host.docker.internal`): arrives at the host loopback, so the gate is **exempt** — the container carries `ANTHROPIC_AUTH_TOKEN` (the registry key) as `Authorization: Bearer`, which dark-factory's `validateClaudeAuth` requires and the router passes on to its outbound token swap. See [dark-factory-integration.md](dark-factory-integration.md) step 4.
  - Failure-modes caveat: on a machine that also runs a Claude subscription, `ANTHROPIC_API_KEY` overrides the subscription OAuth in `-p` mode — the operator's own host stays keyless loopback.
- **Supersession.** This replaces the spec-009 `x-router-key` / `auth.key` / `ROUTER_AUTH_KEY` mechanism, which is removed. A config still carrying an `auth:` block fails to load, and the binary refuses to start with `ROUTER_AUTH_KEY` set.
- **Sensitive.** Keys are literal strings, like the provider `token:` fields — no format checks, no length limits. Keep the config at `chmod 600`; the router never logs a key. Never commit a literal key.

### Migrating from 009

The retired `ROUTER_AUTH_KEY` environment variable must be removed from the launchd wrapper `~/.local/bin/claude-code-router.sh`, which currently injects it from TeamVault. No env var replaces it: the registry values live in the `chmod 600` config file like the provider tokens, read via `allowedApiKeys` rather than injected at startup. An operator who forgets to remove it gets the fail-closed startup error — the binary refuses to start while `ROUTER_AUTH_KEY` is still set. Completing the migration: remove the `ROUTER_AUTH_KEY` injection from the wrapper, configure `allowedApiKeys` in the config, then SIGHUP (or restart) the router.

## Trace

The `trace:` flag is a top-level boolean. When `true`, every `/v1/*` request produces exactly one JSON file at `~/.claude-code-router/trace/<timestamp>-<request-id>.json` containing the complete request (method, path, headers, body) and complete response (status, headers, body).

When `false` (or absent), no trace files are written and no trace middleware is on the request hot path.

The `Authorization` and `x-api-key` request headers are redacted to `***` in every trace file, regardless of header case. All other headers and the entire request/response bodies are logged verbatim — operator's data, operator's disk.

The flag is read once at config load; changing it requires a router restart (see ## Reload).

No retention, rotation, or cleanup is provided — the operator runs `rm` manually.

### Runtime toggle via `/enabletrace` and `/disabletrace`

Two operator-local HTTP endpoints toggle trace logging at runtime without a router restart:

- `POST /enabletrace` — turns tracing on for a bounded 5-minute window that auto-disables on expiry. Repeated calls reset the window (each cancels the prior timer and starts a fresh 5-minute window).
- `POST /disabletrace` — turns tracing off immediately and cancels the pending TTL timer.

Both endpoints are registered on the operator-local listener (`127.0.0.1:8788`) and, like `/setloglevel` and `/gc`, are guarded by an unconditional loopback-only check: a non-loopback request is refused with `403 Forbidden` before handler logic runs. The guard is always on (no config knob to disable it) and is the protection once the listener binds beyond `127.0.0.1` — a remote caller can never toggle tracing (body capture), force GC, or change log levels. Example:

```bash
curl -X POST http://127.0.0.1:8788/enabletrace   # trace enabled
curl -X POST http://127.0.0.1:8788/disabletrace  # trace disabled
```

The 5-minute window auto-disables on expiry — if the operator forgets `/disabletrace`, tracing stops on its own. The 5-minute TTL is a hardcoded constant (not configurable via config file, query param, or request body).

The toggle is process-internal state only — it does not persist across router restarts, and it does not depend on config reload or SIGHUP.

### Deprecation of `trace:` config flag

The legacy `trace: true` config flag still works as an always-on opt-in (trace middleware is mounted when `IsEnabled() || cfg.Trace` is true — flag-OR-config). However, leaving `trace: true` on indefinitely is a disk and privacy hazard (full request/response bodies written to disk for every request). Use the bounded `/enabletrace` toggle instead for capturing a single problematic exchange.

## Example — all four providers

```yaml
router:
  default_provider: anthropic-subscription

# allowedApiKeys:            # optional; uncomment + list keys to enable non-loopback auth and key routing

providers:

  anthropic-subscription:
    upstream: https://api.anthropic.com
    # no token: → forward client's Authorization (subscription OAuth)
    models:
      - "claude-opus-*"
      - "claude-sonnet-*"
      - "claude-haiku-*"
      - "opus"
      - "sonnet"
      - "haiku"

  minimax:
    upstream: https://api.minimax.io/anthropic
    token: "<your MiniMax API key>"
    models:
      - "MiniMax-*"

  ollama-local:
    upstream: http://localhost:11434
    token: "ollama"                   # Ollama's literal-string convention
    models:
      - "qwen*"
    requiresLeadingSystem:            # qwen3.8's chat template rejects a non-leading system message
      - "qwen3.8*"

aliases:
  qwen: qwen3.6:35b-a3b-coding-nvfp4
  minimax: MiniMax-M3-highspeed
  deepseek: deepseek-v4-flash-2025-12-01
  opus: claude-opus-4-7
```

`chmod 600 ~/.claude-code-router/config.yaml` since it holds API tokens.

## Switching mid-session

The router decides per-request. To switch backends inside a Claude Code session, just use `/model <name>`:

```
> /model qwen                   # alias → next request rewritten to qwen3.6:35b-a3b-coding-nvfp4, routed to ollama-local
> /model minimax                # alias → next request rewritten to MiniMax-M3-highspeed, routed to minimax
> /model claude-opus-4-7        # no alias match, glob routes to anthropic-subscription
```

No router restart, no Claude Code restart. The session stays alive across switches.

## Reload

Edit the config file and send SIGHUP to the running router to pick up the change without restarting the process or dropping in-flight requests:

```bash
kill -HUP $(pgrep claude-code-router)
```

On success the router logs one line at `config reloaded old_providers=N new_providers=M` and serves new requests from the updated config. Requests already in flight finish against the config they started under. Only the concurrency caps reach across, see *Concurrency across a reload* below. An invalid config (missing file, invalid YAML, validation failure) is rejected: the old config stays active and the router logs `config reload failed: ...` at WARNING.

**Concurrency across a reload.** In-flight counts belong to the process, not to the config. Requests started before the reload keep counting against `maxConcurrentRequests` and `upstreamHostLimits`, so a reload never sends the upstream a second full cap. A raised cap admits queued requests at once. A lowered cap admits nothing until the number running is below it, and it also applies to requests that were already queued. A failed reload leaves the caps in force unchanged. The cold-start gate keeps its state in the same way (see ## Cold-start admission gate). The 429 delay gate, the TTFT backpressure budget and the circuit breaker still start fresh after a reload. A pool member is recognized by provider, `upstream` and token, or by its position when it has no token; changing one of these starts a new count.

A full process restart is still needed to change the `--listen` address or TLS material — those are not hot-reloadable.

`launchctl kickstart -k` still works for a hard restart after a binary upgrade, and `systemctl --user restart` re-reads the unit file on Linux; neither is required for config edits. On macOS, a `--listen` change is NOT picked up by `kickstart -k` (it restarts with the cached args) — edit the plist, then `launchctl bootout gui/$(id -u)/de.bborbe.claude-code-router` followed by `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/de.bborbe.claude-code-router.plist`.

## Related

- [README.md](../README.md) — install, `clauder` shell function
- [docs/launchd-service.md](launchd-service.md) — macOS service setup
- [docs/systemd-user-service.md](systemd-user-service.md) — Linux service setup
