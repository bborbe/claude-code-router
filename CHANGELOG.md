# Changelog

All notable changes to this project will be documented in this file.

Please choose versions by [Semantic Versioning](http://semver.org/).

## Unreleased

- chore: update github.com/MoeForge/moego to v0.1.0-alpha.6, github.com/bborbe/argument/v2 to v2.13.16, github.com/bborbe/errors to v1.7.5, github.com/bborbe/http to v1.29.3, github.com/bborbe/log to v1.7.13, github.com/bborbe/run to v1.13.3, github.com/bborbe/service to v1.12.6, github.com/bborbe/time to v1.27.33, github.com/onsi/ginkgo/v2 to v2.41.1, github.com/onsi/gomega to v1.47.7

## v0.71.5

- docs: describe the Linux install with Homebrew or from the release archive, and use the Homebrew binary and `~/.config` paths in the service guides

## v0.71.4

- fix: a request refused by the open circuit breaker is told `upstream is currently unavailable, please retry later` instead of `too many concurrent requests`; status 429 and `Retry-After` are unchanged
- fix: a local network failure (DNS lookup error, no route) no longer opens the circuit breaker or shrinks the cold-prefill budget, so the first request after the network returns is forwarded; the log names it `local network error` instead of `upstream error`

## v0.71.3

- docs: name the new code folder in Dockerfile, Makefile.docker and docs

## v0.71.2

- fix: keep the cold-start gate's state across a SIGHUP reload — established sessions stay warm, cold prefill still running counts against the budget, and the new-session rate is not refilled, so a reload no longer answers running sessions with `cold_start` 429s

## v0.71.1

- fix: keep concurrency counts across a SIGHUP reload — requests still running on the replaced handler tree count against the new `maxConcurrentRequests` / `upstreamHostLimits` caps, and requests queued before the reload follow the new cap, so a reload no longer sends the upstream up to twice the cap
- fix: members of one provider with the same `upstream` and token share one in-flight count, each checked against its own `maxConcurrentRequests`, so a time-window switch (e.g. night to day member) no longer exceeds the active member's cap; such members eligible at the same time no longer add up their caps
- chore: update the frontend test dependency `jsdom` to v31, which pulls `parse5` 8.1.1 (GHSA-wp8c-jm64-5g84)

## v0.71.0

- feat: add a `Total` footer row to the `/slots` dashboard summing the provider rows (dispatched / limit with capacity bar, queued, 429s with Σrejected / Σrequests rate, tok/s; p95 and verdict `—`; a null limit renders `∞` with no bar)

## v0.70.0

- feat: add provider-level `stickySessions: false` to disable session pinning for an upstream pool (every request goes to the least-loaded eligible member by current utilization, round-robin ties), and retry an upstream 429 on another untried eligible member before returning 429 to the client — only upstream 429s are retried (router-local limiter/gate 429s are not), the 429 is returned only when every eligible member answered an upstream 429, and non-429 responses pass through unchanged

## v0.69.0

- feat: spread requests across co-located upstream-pool members by current utilization — when every member of a pool resolves to the same `upstream` URL, session pinning is skipped and every request goes to the least-loaded member (in-flight / `maxConcurrentRequests`, round-robin ties), so a pool of API keys against one backend shares load evenly instead of pinning a session onto one key; pools with distinct upstream URLs keep session pinning and spillover unchanged
- feat: redesign the slot-load dashboard to match the dark mockup — compact dispatched/limit capacity bars, muted zero values, highlighted throughput, semantic verdict badges, grouped provider and target rows with a stacked card layout on narrow screens; every data value, row order and the 1.5 s polling are unchanged

## v0.68.0

- feat: show per-target rows on the live slot-load page — `GET /api/slots` now includes a `targets` list (member index, eligibility label, dispatched, limit, queued, output tok/s) for providers with more than one upstream, fed by the per-member dispatched/queued closures and output-token attribution from the selected upstream member index; single-target providers stay one row, and labels never expose upstream URLs or tokens

## v0.67.1

- fix: key-pinned routing (`allowedApiKeys`) claims a request only when the requested model is served by the pinned provider — matches its `models:` globs after global alias resolution (raw name when `ignoreGlobalAliases: true`) or is a key in its provider-level `aliases:` — otherwise the request falls through to the model-glob walk, so a `cc-private-sa` session requesting `claude-fable-5-2` with no alias reaches `anthropic-subscription` instead of 404ing on the vLLM proxy

## v0.67.0

- feat: utilization-aware pool selection — keyless least-loaded ranks members by in-flight/cap instead of raw in-flight count (raw count for uncapped members), a session pinned to a full member spills over immediately to the least-utilized eligible sibling with a free slot instead of queueing while siblings sit idle, and an omitted upstream `weight` defaults to `maxConcurrentRequests` (else 1; an explicit weight still overrides)

## v0.66.1

- fix: move the per-request `[route]` detail lines from glog V(2) to V(3) so the production-default V(2) log carries no per-request route lines — `[route] session=<id> upstream=<url>` (upstream pool, incl. the reselect line), `[route] key matched provider=<name>` and `[route] model="<m>" matched "<glob>" -> provider=<name>` now log at V(3) (sampled at most once per 10s; every line at V(4)+), while the always-on `[req]` line already names the chosen provider (`provider=<name>/<index>`); `[alias]`, `[route] model=<pool> -> ...`, `[route] provider=... window=closed` and `[1m-strip]` stay at V(2)

## v0.66.0

- feat: serve the slot-load dashboard at the router root (`GET /`, Vite base `/`, hashed assets under `/assets/`); the old `GET /slots` redirects to `/`

## v0.65.0

- feat: add GoReleaser and Homebrew cask release — publishing a GitHub Release attaches darwin/linux archives and pushes `Casks/claude-code-router.rb` to `bborbe/homebrew-tap` (`brew install bborbe/tap/claude-code-router`)
- feat: add `-version` flag that prints the build version and exits

## v0.64.1

- fix: default log level is now V(2) (`SetLoglevelDefault` 2, matching the Go Logging Guide and go-skeleton's `NewLogLevelSetter(2, 5m)`), and the per-request V(2) `[alias]`/`[route]` detail lines are gated by `log.DefaultSamplerFactory` (at most one line per 10s at V(2), every line at V(4)+), so the production-default log no longer floods with two route lines per request

## v0.64.0

- feat: add provider-level `aliases:` and `ignoreGlobalAliases` — the provider is selected first (key pin, else global alias + model globs), then the chosen provider's effective alias map (global merged with the provider's own aliases, provider wins on the same key; or the provider's aliases alone with `ignoreGlobalAliases: true`) rewrites the forwarded model name; provider alias targets need not match any `models:` glob

## v0.63.0

- feat: add a live slot-load page at `/slots` (embedded React UI polling `GET /api/slots` every 1.5 s) showing per provider dispatched/limit, queued, queue-wait p95, 5-minute 429 rate, output tok/s and the too-low/good/too-high verdict computed from the slot-load thresholds

## v0.62.2

- chore: update go module dependencies

## v0.62.1

- chore: update Go to 1.27.5 and github.com/bborbe/argument/v2 to v2.13.15, github.com/bborbe/errors to v1.7.2, github.com/bborbe/http to v1.29.0, github.com/bborbe/run to v1.13.1, github.com/bborbe/service to v1.12.3, github.com/onsi/ginkgo/v2 to v2.36.0, github.com/onsi/gomega to v1.45.0

## v0.62.0

- feat: mount the standard `net/http/pprof` profiling endpoints (`/debug/pprof/`, `cmdline`, `profile`, `symbol`, `trace`) behind `NewAdminLoopbackGuard`, so only a loopback caller can profile the router

## v0.61.0

- feat: add a native `type: codex` provider that serves Claude Code from a ChatGPT (Codex) subscription with no CLIProxyAPI hop — translates Anthropic `/v1/messages` to the Codex Responses API and back (streaming and non-streaming, tool_use / input_json_delta / tool_result / thinking), injects the OAuth bearer and `Chatgpt-Account-Id`, refreshes the token from `codexAuthFile` (CLIProxyAPI `codex-*.json` files are read as-is), and adds `claude-code-router codex-login` for the PKCE browser login; translator ported from CLIProxyAPI (MIT, see THIRD_PARTY_NOTICES.md)

## v0.60.7

- chore: update github.com/bborbe/argument/v2 to v2.13.14, github.com/bborbe/http to v1.28.3, github.com/bborbe/time to v1.27.31, github.com/onsi/ginkgo/v2 to v2.35.0

## v0.60.6

- docs: move the launchd log from `/tmp/claude-code-router.log` to `~/Library/Logs/claude-code-router/router.log` (0600 via plist `Umask`), document the `bootout`/`bootstrap` reload for plist changes, and add `newsyslog` rotation with a SIGTERM restart

## v0.60.5

- chore: update github.com/bborbe/argument/v2 to v2.13.13, github.com/bborbe/errors to v1.7.1, github.com/bborbe/http to v1.28.0, github.com/bborbe/log to v1.7.10, github.com/bborbe/run to v1.13.0, github.com/bborbe/service to v1.12.2, github.com/bborbe/time to v1.27.30

## v0.60.4

- chore: remove stale vulnerability ignore IDs that no longer apply

## v0.60.3

- fix: decode `Content-Encoding: br` response bodies and never print raw bytes on the `[req.body]` line — a brotli-compressed provider error now logs its JSON (and token usage extracts again), while an undecodable body logs `body=<binary content-encoding="br">` instead of corrupting the log line

## v0.60.2

- fix: answer a client-canceled proxy request (`context canceled`, e.g. Esc in Claude Code) with 499 at info level instead of 502 at error level — a client abort no longer reads as an upstream failure and no longer counts against the circuit breaker or TTFT backpressure

## v0.60.1

- fix: strip `X-Api-Key` from the forwarded request on every path, including when no `allowedApiKeys` are configured — an empty registry turns off key routing, never the strip, so an upstream no longer observes a caller's API key merely because routing is unconfigured

## v0.60.0

- feat: log the upstream response body on every non-2xx at V(1) as a `[req.body]` line, bounded to `BodySampleMaxBytes` and bearer-redacted, so a provider rejection is diagnosable without the loopback admin endpoint

## v0.59.2

- chore: update Go to 1.27.4 and github.com/bborbe/argument/v2 to v2.13.11, github.com/bborbe/http to v1.26.34, github.com/bborbe/log to v1.7.9, github.com/bborbe/run to v1.11.11, github.com/bborbe/service to v1.11.3, github.com/bborbe/time to v1.27.28

## v0.59.1

- chore: update github.com/bborbe/argument/v2 to v2.13.10, github.com/bborbe/http to v1.26.33, github.com/bborbe/log to v1.7.8, github.com/bborbe/time to v1.27.26

## v0.59.0

- feat: add a cluster build arm so `make build BUILD_TARGET=<context> REF=<sha> VERSION=<tag>` builds and pushes the image from inside the cluster

## v0.58.5

- chore: restate the do-not-merge contract in the gate workflow

## v0.58.4

- chore: update github.com/bborbe/argument/v2 to v2.13.9, github.com/bborbe/errors to v1.6.6, github.com/bborbe/http to v1.26.32, github.com/bborbe/log to v1.7.6, github.com/bborbe/run to v1.11.10, github.com/bborbe/service to v1.11.2, github.com/bborbe/time to v1.27.25, github.com/onsi/ginkgo/v2 to v2.34.0

## v0.58.3

- chore: update Go to 1.27.3 and github.com/bborbe/argument/v2 to v2.13.6, github.com/bborbe/errors to v1.6.3, github.com/bborbe/http to v1.26.30, github.com/bborbe/log to v1.7.4, github.com/bborbe/run to v1.11.2, github.com/bborbe/service to v1.11.0, github.com/bborbe/time to v1.27.17, github.com/onsi/ginkgo/v2 to v2.33.1

## v0.58.2

- docs: record the measured per-user ceiling of `vllm.seibert.tools` (16 per key owner, probed 2026-10-13; the docs said 8) and the weekday-daytime capacity decision for `seibert-vllm-default`: keep the day member at 16, matching the ceiling, accepting an occasional upstream 429 that Claude Code retries.

## v0.58.1

- fix: hand requests queued on a pool member over to the new member when a time window switches. A request picked its member once and then waited on that member's own semaphore, so at the weekday 18:00 switch the requests queued for a day slot kept waiting for day slots — each freed day slot went to the next of them, and the night member's free slots stayed unused until the day queue drained (live 2026-10-12: 9 queued at 17:59, 4 still queued at 18:01 while the night member was idle). A member limiter inside a time-windowed pool now re-checks the pool's eligible set every 500ms while a request waits, and once the set changed hands the request back unserved and unrefused; the pool selects again over the new set. The host limiter never hands back — its budget is shared by every member. The 18:00 wiring spec now asserts the hand-over: 9 requests queued on the day member at 17:59 run on the night member at 18:00 while the 16 day requests still run.

## v0.58.0

- feat: export the concurrency limit in force next to the load gauges, so load and limit plot on one graph. `ccrouter_provider_limit{provider}` is the sum of `maxConcurrentRequests` over the provider's pool members eligible at scrape time — the same time-window/days rule the pool routes by — so a windowed pool's limit moves at its boundaries without a reload (the weekday pool reads `16` by day and `25` from 18:00); `+Inf` while an eligible member is uncapped; with no eligible member it reports the first member's cap, matching the pool's last-resort fallback. `ccrouter_upstream_limit{host}` is each host's `upstreamHostLimits` budget (`+Inf` uncapped). Motivated by the 2026-10-12 analysis, where the binding cap had to be reconstructed from the config plus `max_over_time` to see that the day key's upstream 429s fall exactly at its cap of 16. Eligibility moved onto `UpstreamMember.Eligible` so the pool handler and the collector share one rule. Documented in `docs/metrics.md`.

## v0.57.0

- feat: make every 429 attributable to its origin. A request the shared per-host `upstreamHostLimits` budget times out is now counted as `ccrouter_rejected_total{reason="host_queue_timeout"}`, split from the member/provider cap's `queue_timeout` — before, the host limiter reused the member limiter's type and both recorded `queue_timeout`, so a binding host budget and a binding member cap were indistinguishable though they call for different config changes. The new reason is pre-initialized to 0 with the others. **Breaking:** `reason="queue_timeout"` no longer includes host-slot timeouts, so a dashboard or alert built on it alone now under-counts — sum both reasons for the previous total. The `[req]` log line of every 429 now ends in ` reason=<r>` with the same value the counter records (`queue_timeout`, `host_queue_timeout`, `throttle`, `cold_start`, `circuit_open`, or `upstream` for a 429 no router gate claimed), so the log alone separates a router-side refusal from the upstream's own — the counter resets on every SIGHUP reload, the log does not. Non-429 lines are unchanged. Motivated by a 2026-10-12 incident whose upstream 429s were first misread as router-side refusals. Documented in `docs/metrics.md`, `docs/config.md` and `docs/debug.md`.
- test: drive the operator's three-member weekday-day / weekday-night / weekend pool end-to-end through `CreateRouterFromConfig` with the clock fixed by `SetNow` — the serving member at Berlin 07:59, 08:00, 17:59, 18:00, Saturday, Sunday 23:59 and the Monday 00:00 after a weekend, one session id pinned across the 08:00 and 18:00 switches, and a saturation table asserting which limiter refuses the request one past the binding cap (day member 16 under host 25 → `queue_timeout`; host 10 under member 16 → `host_queue_timeout`; night member and host both 25 → `host_queue_timeout`, the outer limiter).
- refactor: time the member and host limiters' queue wait (`maxConcurrentWaitSeconds`) through an injected `libtime.WaiterDuration` instead of a raw `time.NewTimer`, so tests decide exactly when a queued request times out. **Breaking:** `NewConcurrencyLimiter` gains a 5th positional `waiter libtime.WaiterDuration` and `NewHostLimiter` a 3rd (internal API, all call sites updated in lockstep); the factory passes `libtime.NewWaiterDuration()` by default and `factory.WithWaiterDuration` overrides it. The waiter is cancelled the moment a queued request acquires its slot or its client disconnects, so it never outlives the queued phase; a nil waiter falls back to `libtime.NewWaiterDuration()` (it would otherwise panic in the waiter goroutine, outside net/http's recover), and a waiter that fails while the request is still queued refuses it rather than leaving it to wait unbounded. No behavior change in production. `ccrouter_rejected_total`'s help text now lists `host_queue_timeout`.
- test: one running router crosses 18:00 with the clock moved by `SetNow` and the upstream served by the `bborbe/http` `HttpHandler` counterfeiter mock — 16 admitted then `queue_timeout` at 17:59; 9 more then `host_queue_timeout` at 18:00 while the 16 day requests still hold host slots; the night member fills to 25 once day drains; the upstream saw exactly the 41 admitted requests. Queue timeouts are fired by the `WaiterDuration` mock, so the spec runs in ~0.1s with no real waits.
- fix: a request refused before any pool member was selected — by the provider's circuit breaker, throttle gate or cold-start gate — now logs `provider=<name>/-` on its `[req]` line instead of `provider=<name>/0`. The zero default named the first declared member as the one that served it: on the weekday-day / weekday-night / weekend pool, the 2026-10-11 (Sunday) log showed 1 644 weekday-day-member lines, 99.7% 429, that were in fact 1 336 cold-start-gate timeouts and ~298 circuit-breaker refusals while the weekend member served 3 642 requests. **Breaking:** a log parser keyed on `/0` for those refusals now sees `/-`; successful and member-limiter lines are unchanged. Documented in `docs/config.md` and `docs/debug.md`.
- fix: a concurrency limiter built as a struct literal without `rejectReason` (the way `HostLimiter.Wrap` builds one) now records its queue timeouts as `queue_timeout` instead of leaving them unclaimed, which the router counts as `reason="upstream"`. Also fixes a data race in two time-window wiring specs (reproduced on master with `go test -race`): the request goroutine started before `captureStderr` swapped `os.Stderr` and was still logging when it was restored; the request now runs entirely inside the capture window. Likewise the reloader's SIGHUP-loop spec now cancels and joins its loop goroutine, which had outlived the spec and raced the next spec's glog `flag.Set`; and a trace spec that left a 5s TTL timer armed, which fired mid-way through a later spec. `go test -race ./...` is clean.

## v0.56.0

- feat: resolve `${NAME}` references in the config file from the process environment, each replaced by the value of that environment variable at load and at every reload, so a provider token or an inbound API key can be named in the file instead of written into it. `$${` escapes a literal `${` and performs no lookup, and a `$` that begins neither a reference nor the escape passes through unchanged. Expansion is a single pass over the whole document — including comments, so a comment documenting the syntax must write `$${NAME}` — and an inserted value is never re-scanned, so an environment value containing `${OTHER}` stays literal. A variable that is unset fails the load naming the variable and never its value (the router does not start, and a reload leaves the previous handler in place), a reference whose name is not a valid identifier or whose `${` is unterminated fails the load naming the byte offset, and a variable set to the empty string resolves to the empty value. No secret value appears in an error message or a log line. Documented in `docs/config.md` (new `## Environment variable expansion` section). **Breaking:** a config file that already contains a literal `${…}` — an unset variable, or a name that is not a valid identifier — now fails to load where it previously loaded verbatim, so the router does not start and a reload keeps the previous handler in place.

## v0.55.0

- fix: observe `ccrouter_queue_wait_seconds` for a host-slot timeout. A request refused after waiting for a shared per-host concurrency slot now records its wait under the provider it routed to — the same label its `ccrouter_rejected_total{reason="queue_timeout"}` series already carries — instead of incrementing the rejection counter with no matching wait observation. The host-slot timeout keeps `reason="queue_timeout"` and the HTTP 429 body is unchanged; no new metric and no new reason value are added. Breaking: `HostLimiter.Wrap` gains two positional parameters, `provider string` and `queueWait *prometheus.HistogramVec`.

## v0.54.0

- feat: split the router's HTTP 429s by cause and measure queue contention. Two additive series: `ccrouter_rejected_total{provider,reason}` — why the router answered 429, with `reason` one of the bounded enum `queue_timeout` (the concurrency limiter's own wait window), `throttle` (the pacing queue's overflow), `cold_start` (the cold-start admission gate's refusal), `circuit_open` (the breaker refusing while open or half-open) or `upstream` (a 429 the upstream itself returned) — and `ccrouter_queue_wait_seconds{provider}` — how long a request waited for a concurrency slot before acquiring one or timing out, observed on both of those paths but not for a request that took a free slot on its first attempt, so the distribution measures contention rather than service time. All five `reason` series are pre-initialized to 0 per provider, so `rate()` reads 0 rather than no data for a reason that has not fired yet. The reason is recorded once, by the model router after dispatch, from a per-request slot that each refusing gate writes: the gates nest (a host limiter outside a member limiter, a throttle gate outside a cold-start gate), so a per-gate increment would double-count a request an outer gate refuses after an inner one recorded it. `ccrouter_requests_total{status_class="4xx_rate_limited"}` still counts every 429 — these series split that one value by cause, and the `status_class` enum is unchanged.

## v0.53.1

- fix: recognise Claude Code sessions as warm in the cold-start gate. The session middleware now falls back to `X-Claude-Code-Session-Id` (sent by Claude Code on every request) when `X-Session-Id` is absent; previously every Claude Code request was charged as a cold prefill, queued up to 30 s and often refused with HTTP 429. `X-Session-Id` still wins when both are present, and `X-Claude-Code-Session-Id` is forwarded unchanged.
- fix: rate-limit the `[coldgate] decision=delayed` / `decision=refused` INFO lines to about one per second per provider; `ccrouter_cold_admission_delayed_total` and `ccrouter_cold_admission_refused_total` still count every event.

## v0.53.0

- feat: add per-provider TTFT backpressure and circuit breaker. Two optional provider knobs — `ttftBackpressureThresholdSeconds` (halves the effective cold-prefill budget when the provider's median cold time-to-first-token rises above this threshold over a fixed 60s window, or on any upstream failure in that window, and grows it back by a fixed step on a clean window) and `breakerFailureThreshold` (opens the provider after this many consecutive upstream 5xx, answering HTTP 429 with an integer `Retry-After` for the fixed 30s open period without invoking the upstream, then admitting a single probe) — react to a provider that has gone slow or is failing. The backpressure controller is built alongside the cold-start admission gate and drives its live effective budget; the breaker wraps the provider handler outermost, outside the 429 delay gate and the cold-start gate, so an open breaker short-circuits the whole provider. Both are off by default (absent, 0, or negative) and a provider that opts out is byte-for-byte unchanged. Adds two additive series `ccrouter_cold_prefill_budget_tokens{provider}` (gauge) and `ccrouter_breaker_state_transitions_total{provider,state}` (counter, its three `state` series pre-initialized to 0); the `status_class` enum is unchanged — a breaker 429 and a budget refusal both record through `4xx_rate_limited`.

## v0.52.0

- feat: split the per-provider in-flight count into what is dispatched and what is queued, exported as the additive gauges `ccrouter_provider_dispatched{provider}` — the summed occupancy of the provider's pool members' concurrency limiters, i.e. the requests holding a slot, which never exceeds the sum of the eligible members' `maxConcurrentRequests` — and `ccrouter_provider_queued{provider}` — the requests blocked waiting for one of those slots. The two are disjoint by construction: `concurrencyLimiter` now counts its waiters, a request that takes a free slot on its first attempt is never counted as queued, and a client that disconnects while queued stops being counted. A provider's members are summed rather than sampled, because a provider may have several simultaneously-eligible members and one limiter's occupancy would under-report its load. `ccrouter_provider_queued` deliberately excludes the two other kinds of waiting that `ccrouter_inflight_requests{provider}` includes — the 429 pacing delay gate and the cold-start admission queue — so the split reconciles as `inflight − dispatched − queued = paced + cold-admission-delayed + host-waiting + uncapped-executing` — the last two terms because a request blocked in the shared per-host limiter holds a slot nowhere and is attributed to no provider, and a member with `maxConcurrentRequests <= 0` has no limiter and so contributes 0 to `dispatched` while serving upstream. Also corrects the `handler.InFlight` GoDoc and HELP text, which described the existing gauge as counting only requests "dispatched to the provider and not yet returned" while `docs/metrics.md` documented it as counting queued, paced and executing; the two now agree, as does the series table's example gloss for that gauge. Motivated by the 2026-10-11 reading in which `ccrouter_inflight_requests{provider="seibert-vllm-default"}` read 26 against a 16-slot cap and looked like a cap breach, when the real upstream load was invisible.

## v0.51.0

- fix: remove the cold-start gate's fixed rate burst. The new-session token bucket now holds at most one token, so admissions are spaced by the refill interval (60s / `newSessionRatePerMinute`) rather than admitting two newly-seen session ids immediately and then refilling — at 2/min that is one new session every 30 seconds. The fixed `coldGateRateBurst` (2) becomes `coldGateRateTokenCap` (1). Only providers with `newSessionRatePerMinute` set see a behaviour change; the budget check and every other gate constant are unchanged.

## v0.50.0

- feat: add per-provider cold-start admission gate. Three optional provider knobs — `coldPrefillBudgetTokens` (ceiling on in-flight cold-prefill tokens), `coldSessionWindowSeconds` (window deciding whether a session is new, default 600), and `newSessionRatePerMinute` (cap on newly-seen session ids per minute, fixed burst 2) — hold cold requests in a bounded queue (capacity 32, max wait 30s) and refuse the excess with HTTP 429 and an integer `Retry-After` (1–60) instead of overloading a backend whose cold-prefill throughput is capped. Warm sessions are never held, and the reservation is released on the first content delta. Adds four additive series `ccrouter_cold_admission_delayed_total`, `ccrouter_cold_admission_refused_total`, `ccrouter_cold_tokens_in_flight`, and `ccrouter_cold_ttft_seconds`; the `status_class` enum is unchanged.

## v0.49.0

- feat: add an optional top-level `upstreamHostLimits` map capping concurrent `/v1/*` requests per upstream HOST, shared by every provider and pool member whose upstream resolves to the same host — a request takes its host slot before its member slot, and the existing per-provider and per-member `maxConcurrentRequests` / `maxConcurrentWaitSeconds` caps stay in force inside it, so the effective limit at any instant is the lower of the two. The map key is the upstream URL's lowercased host, with `:port` appended only for a non-default port (`https://vllm.seibert.tools/v1` → `vllm.seibert.tools`, `http://127.0.0.1:8317` → `127.0.0.1:8317`); a host not named is unlimited, a negative `maxConcurrentRequests` is unlimited, a negative `maxConcurrentWaitSeconds` is the 30s default, and the config always loads. A request still waiting after `maxConcurrentWaitSeconds` is answered HTTP 429 with the existing Anthropic-shaped `rate_limit_error` body, never a 5xx; SIGHUP applies added, changed and removed entries without a restart. Adds the additive gauge `ccrouter_upstream_inflight{host}` (one series per upstream host the router serves, uncapped hosts included) reporting the shared semaphore's occupancy for a capped host and the live in-flight count otherwise. Motivated by the 2026-10-10 incident in which `seibert-vllm-default`'s three time-windowed pool members and `seibert-dark-factory` all resolving to `vllm.seibert.tools` summed to ~32–48 concurrent requests and a fleet burst took the host down for ~17 minutes; documented in `docs/config.md` (new `## Upstream host limits` section + schema key) and `docs/metrics.md`.
- fix: bump `osv-scanner` to v2.6.0 and `golang.org/x/net` to v0.60.0 so the Linux vulnerability gates stop failing. v2.3.1 pins `golang.org/x/tools` v0.38.0, whose SSA builder aborts with `unexpected expr: *ast.KeyValueExpr` on the promoted-field composite-literal key Go 1.27 permits in the Linux stdlib, so a repo on the old pin passes locally on darwin and fails only in Linux CI. `x/net` v0.58.0 carries `GO-2026-6603/6610/6611/6612/6617`, which fail both `vulncheck` and `trivy`.

## v0.48.0

- feat: export `ccrouter_inflight_requests{provider}` (current parallel requests per provider) and `ccrouter_inflight_requests_peak{provider}` (max over a sliding 60 s window, never reset on read) via a new `handler.InFlight` collector, wired into `Metrics` and incremented around every upstream dispatch in `NewModelRouter` — the count comes back down on success, upstream error, client cancel, and a panic in the handler, and router-side early returns never touch it.

## v0.47.3

- build: restore a green `make precommit`. Three independent, pre-existing breakages had left the repo's CI red and dark-factory's preflight refusing to start, each masked by the one before it. (1) `GOLANGCI_LINT_VERSION` v2.13.1 -> v2.14.0: v2.13.1's bundled type-checker caps at export-data version 4 while the Go 1.27 toolchain emits version 5, so `make lint` failed on every file with `could not load export data: internal error in importing "internal/goarch"`. (2) `golang.org/x/net` v0.59.0 -> v0.60.0, clearing 5 HTTP/2 advisories reported by `make vulncheck`. (3) the `go` directive 1.27.1 -> 1.27.2, clearing 9 Go stdlib advisories reported by `make osv-scanner`, with the Dockerfile's `golang:1.27.1` bumped in lockstep so the build stage does not run a toolchain older than the module directive.

## v0.47.2

- chore: update github.com/bborbe/argument/v2 to v2.13.3, github.com/bborbe/log to v1.7.1, github.com/bborbe/run to v1.11.0, github.com/bborbe/service to v1.10.14, github.com/onsi/ginkgo/v2 to v2.33.0, github.com/onsi/gomega to v1.44.0, github.com/prometheus/client_golang to v1.25.0

## v0.47.1

- fix: `leastLoaded` reads each eligible member's in-flight count exactly once into a snapshot slice, instead of once to find the minimum and again to collect the ties. The count is a live semaphore gauge, so a change between the two reads left no member matching the minimum, the tie slice came back empty, and `(rr-1) % uint64(len(ties))` panicked with `integer divide by zero` (observed 2026-10-06 17:57:07 at `upstream-pool-handler.go:251`), dropping the request that hit the race. Adds a Ginkgo regression test that drives 1000 keyless requests through a member whose `InFlight` changes on every read, and fails against the pre-fix code.

## v0.47.0

- feat: add .reviewignore for the PR size gate

## v0.46.7

- chore: update go module dependencies

## v0.46.6

- chore: update Go to 1.27.1 and github.com/bborbe/errors to v1.6.1, github.com/bborbe/http to v1.26.26, github.com/bborbe/service to v1.10.13, github.com/bborbe/time to v1.27.14

## v0.46.5

- fix: `make build` refuses to stamp a version onto a tree that is not that version's tag (`check-version-tag`, escape hatch `ALLOW_UNTAGGED_BUILD=1`). `VERSION` defaults to the newest tag repo-wide, so an operator-run build from an untagged or older tree silently republishes under the newest tag. The guard compares `git describe --exact-match HEAD` against `$(VERSION)` and exits non-zero on mismatch.

## v0.46.4

- chore: update github.com/bborbe/service to v1.10.12

## v0.46.3

- chore: update github.com/bborbe/argument/v2 to v2.13.2, github.com/bborbe/errors to v1.6.0, github.com/bborbe/http to v1.26.25, github.com/bborbe/run to v1.10.2, github.com/bborbe/service to v1.10.11, github.com/bborbe/time to v1.27.12, github.com/onsi/gomega to v1.43.0, github.com/prometheus/client_model to v0.6.3

## v0.46.2

- fix: SIGHUP config reload no longer freezes the visible `ccrouter_*` counters — `/metrics` now serves the active handler tree's own Prometheus registerer (`promhttp.HandlerFor`) instead of the hard-wired startup `DefaultRegisterer`, so a reloaded handler's fresh counters are scraped immediately without a process restart; the per-reload registry is seeded with the standard Go + process collectors (`go_gc_*`, `process_*`) so those series stay exposed across reloads. Previously the reload rebuilt the handler on a throwaway registry `/metrics` never scraped, freezing counters at pre-reload values until a full restart (observed live 2026-09-03: 827 requests served after a reload went uncounted).

## v0.46.1

- fix: report real input and prompt-cache tokens for providers that send a present-but-zero `usage` block in `message_start` and the real cumulative counts in the terminal `message_delta` (Seibert vLLM's Anthropic-compatible streaming shape) — the SSE extractor previously trusted any *present* `input_tokens` in `message_start`, so every vLLM-backed stream recorded `ccrouter_tokens_total{direction="input"} = 0` and no `ccrouter_cache_tokens_total` series at all, while output was counted correctly (in-cluster Octopus routers showed `in_tok = 0` on all stages); the extractor now prefers a positive value over a present-zero one for `input_tokens`, `cache_read_input_tokens` and `cache_creation_input_tokens`, falling back to the `message_start` value (including a genuine zero) when neither event reports a positive count; Anthropic's own split-event shape (input in start, output in delta) is unchanged, the "only `message_delta` survived the tail buffer" case still logs `in=-` rather than a bogus `in=0`, and the JSON (non-streaming) path is untouched.

## v0.46.0

- feat: add a separate `ccrouter_cache_tokens_total{direction="read"|"creation"}` counter so prompt-cache usage is observable — the router now parses Anthropic's `cache_read_input_tokens` / `cache_creation_input_tokens` from the response usage (SSE and JSON) and records them on a counter distinct from `ccrouter_tokens_total`, fixing the input undercount for cached Anthropic sessions (per-model tables previously showed more output than input for opus/sonnet because cached input was dropped); existing `ccrouter_tokens_total{direction="input"|"output"}` series are unchanged, and the cache counter is kept separate so billed vs true usage stay distinguishable; non-Anthropic providers (e.g. Seibert vLLM) emit no cache fields and create no cache series; documented in `docs/metrics.md` (new counter row + note).

## v0.45.0

- feat: add the optional per-provider 429 delay gate (`throttle429Threshold` + `throttleMaxDelaySeconds`, spec 018) so the router paces `/v1/*` requests into a provider under a sustained 429 wall instead of re-storming an upstream already refusing work — once the windowed count of upstream 429 responses within the fixed 60s observation window reaches `throttle429Threshold`, the provider enters throttle and every subsequent request to it waits the current pacing delay before forwarding (off by default: `throttle429Threshold` absent, 0, or negative disables it, byte-for-byte today's behavior; `throttleMaxDelaySeconds` defaults to 30 when absent, 0, or negative); the pacing delay follows bounded AIMD, fixed and not configurable — on entry it is 1s, each observed 429 doubles it (×2) capped at `throttleMaxDelaySeconds`, each clean 60s window halves it (÷2), and below the 1s recovery floor the provider exits throttle; the 429'd request is never retried — the response passes through unchanged and the status is observed only to adjust future pacing; the pacing queue is bounded (at most 32 requests wait their pacing turn), a request that cannot be paced within the max delay is answered HTTP 429 with the same Anthropic-shaped `rate_limit_error` JSON body as the concurrency limiter (never a 5xx, never a hang), and a client that disconnects while waiting is never forwarded and holds no slot; each provider's throttle state is its own — throttling one provider neither delays nor blocks another even when two providers share one upstream — and the knobs are read at provider level only (never copied onto `upstreams:` pool members, a throttle field on a member is silently ignored); validation is lenient (negative threshold = disabled, negative max delay = 30s default — the config always loads); a SIGHUP reload rebuilds the per-provider gates so changed values are live without a restart, though throttle state is in-memory per provider so a reload resets a throttled provider to not-throttled (it re-accumulates on the next 429s — reversible by design); observability is `[throttle] provider=<name> state=on` / `state=off` at INFO, each paced request at glog `-v` ≥ 4, the pacing delay included in the existing `[req] ... latency=`, and a new additive `ccrouter_throttled_total{provider}` counter (the `status_class` 7-value enum and `4xx_rate_limited` classification are unchanged — an upstream 429 still lands in `4xx_rate_limited`); documented in `docs/config.md` (new `## 429 delay gate` section + schema reference), `docs/config.example.yaml` (commented examples), and `docs/metrics.md` (new counter row + note).

## v0.44.5

- chore: update github.com/bborbe/errors to v1.5.21, github.com/bborbe/log to v1.6.25

## v0.44.4

- chore: update go module dependencies

## v0.44.3

- docs: document the dark-factory ↔ router auth model in `docs/dark-factory-integration.md` and `docs/config.md` — `ANTHROPIC_AUTH_TOKEN` (the router's `allowedApiKeys` registry key) is the router-path carrier for local Docker containers, which arrive at the host loopback and bypass the key gate; the router swaps the token outbound for the provider's real key (`seibert-dark-factory` → vLLM) or passes it through for Anthropic subscriptions; truly remote (non-loopback) callers must present the registry key as `x-api-key` via `ANTHROPIC_API_KEY`.

## v0.44.2

- chore: update go module dependencies

## v0.44.1

- chore: update Go to 1.27.0 and github.com/bborbe/argument/v2 to v2.12.36, github.com/bborbe/errors to v1.5.20, github.com/bborbe/http to v1.26.23, github.com/bborbe/log to v1.6.23, github.com/bborbe/run to v1.9.37, github.com/bborbe/service to v1.10.9, github.com/bborbe/time to v1.27.10

## v0.44.0

- feat: wire the spec-017 weekday `days:` filter into the shipped spec-014 eligibility path — `handler.UpstreamMember` gains `Days *pkg.Days` (`pkg/handler/upstream-pool-handler.go`), and `memberEligible` becomes the window AND days conjunction `(window absent OR window.Contains(now)) AND (days absent OR days.Contains(now))`, so a member whose weekday is not in its `days:` set is excluded from session pinning and keyless least-loaded selection alike (the weekday resolves in the member's attached IANA location — the inline days location, else the window from/until location, else UTC — never the router host's local day); a provider whose pool has no eligible member (window AND days both exclude now) falls through to the next matching provider or `default_provider` with the unchanged V(2) `[route] provider=<p> window=closed -> <fallback>` line — eligibility, never an error or 429, no model-pool or router changes; the factory (`pkg/factory/factory.go`) copies each member's `Days` onto the runtime pool member (the same `*pkg.Days` copy as `Window`), so a `days:` change applies on SIGHUP when the reloader rebuilds the pool tree; fixed-clock Ginkgo rows prove the weekend all-day (Sat+Sun Berlin, ineligible Mon-Fri), three-member complementary (weekend/day/night, one eligible member per day+time with the distinct 16/50/50 limiter caps traveling with each member), offset-boundary (UTC Friday evening = Berlin Saturday), and location-boundary (Europe/Berlin vs UTC at a shared instant) behaviors through the real dispatch path.
- feat: add the optional `days:` weekday eligibility block to the config contract (`pkg/config.go`, spec 017) — `Days{Weekdays, Location}` parsed from the comma-separated lowercase weekday-name list (`monday`..`sunday`, Go `time.Weekday.String()` lowercased) with an optional trailing inline IANA location (e.g. `"saturday, sunday Europe/Berlin"`), carried per `Upstream` member and on the legacy single-`upstream:` provider form (a provider-level days is copied onto the synthesized one-member pool by `normalizeUpstreams`, and onto the `Provider.UpstreamList()` fallback for programmatic configs); a provider-level days combined with an `upstreams:` list is rejected at load, an unknown weekday name and an empty value fail at yaml parse, and a days-only member (no `window:`) whose value carries no inline location fails validation (fail-closed, so a days-only member can never silently resolve its weekday in UTC and drift from its sibling members' calendar); `Days.Contains(now, window)` resolves the weekday in the inline days location, else the member's window from/until location, else UTC; configs without any `days:` load byte-for-byte as before. Config contract only — the selection-time eligibility wiring ships separately.
- feat: document the optional per-upstream `days:` weekday eligibility block in `docs/config.md` (new `days:` content in the existing `## Time-of-day windows` section, extended schema reference, and a three-member complementary weekend/day/night worked example) and `docs/config.example.yaml` (commented examples) — a pool member can declare an optional `days:` weekday allow-list as a sibling of `window:` (a comma-separated list of lowercase English weekday names `monday`..`sunday` with an optional trailing inline IANA location, e.g. `"saturday, sunday Europe/Berlin"`), on `upstreams:` entries and on the legacy single-`upstream:` provider form (a provider-level days is copied onto the implicit single member exactly like the provider-level `window:`); a member is eligible only while `(window absent OR window contains "now") AND (days absent OR today's weekday is in days)`, the weekday resolved in the member's attached IANA location (the inline days location, else the window `from`/`until` location, else UTC — never the router host's local day), and a member with `days:` but no `window:` is eligible all day on those weekdays (the weekend unlimited-key use case — the `window:` block has no all-day value); absent `days:` is byte-for-byte today; a days-only member whose `days:` carries no inline location is rejected at config load (fail-closed, so it can never silently resolve its weekday in UTC), as are unknown weekday names, empty values, and a provider-level `days:` combined with an `upstreams:` list; a member outside its `days:` is ineligible for both session pinning and keyless least-loaded selection, and a provider whose pool has no eligible member falls through declaration order to the next matching provider or `default_provider` with the unchanged V(2) `[route] provider=<p> window=closed -> <fallback>` line — eligibility, never an error or a 429; a SIGHUP reload rebuilds the pool tree so a `days:` change is live without a restart.

## v0.43.0

- chore: update dependencies
- chore: update Go to 1.26.6 and update dependencies
- feat: Log upstream pool member index (provider=<name>/<index>) in [req] line

## v0.42.1

- chore: Reorder the `format:` target so `gofmt -w` runs last, after golines, so golines' wrapping is normalized before the gofmt lint check passes
- chore: Bump golangci-lint to v2.13.1 (fixes staticcheck `buildir` panic on Go 1.27 AST) and errcheck to v1.20.0 (fixes `package "context" without types` on Go 1.27) in `tools.env`
- refactor: Remove the dead `providerHandler == nil` guard in `CreateRouterFromConfig` (`pkg/factory/factory.go`) — `NewUpstreamPoolHandler` always returns a non-nil handler, so the guard tripped staticcheck SA4023 once golangci-lint was bumped to v2.13.1

## v0.42.0

- feat: resolve each upstream member's effective outbound bearer token at wiring time in the factory (`pkg/factory/factory.go`, spec 015) — the member's own `token:` wins (for legacy single-`upstream:` configs `normalizeUpstreams`/`UpstreamList` already copied the provider-level token onto the member), else the top-level `default_token:`, else empty, where an empty effective token keeps the auth-swap transport's no-op contract and the client's `Authorization` passes through byte-for-byte; the auth-swap transport now wraps the logging roundtripper (auth-swap outer, logging inner) so the V(3) `[upstream.headers]` line reflects the SWAPPED outbound `Authorization` as `<redacted len=N>` — matching the logging roundtripper's documented behavior — while the literal key never appears in logs or trace files.
- feat: document the optional top-level `default_token:` field (`Config.DefaultToken`) in `docs/config.md` (new `## Auth` three-way resolution order + schema reference) and `docs/config.example.yaml` (commented example) — one shared outbound bearer key inherited by every provider and every `Upstream` pool member that declares no `token:` of its own; the frozen three-way outbound-auth resolution order is applied at wiring time (a provider/member `token:` wins, else the global `default_token:`, else the client's `Authorization` passes through unchanged — byte-for-byte today's subscription-OAuth behavior), with the factory resolving the effective token per upstream member and no per-provider opt-out to force passthrough while a global default is set; the V(3) `[upstream.headers]` log line reflects the swapped outbound `Authorization` as `<redacted len=N>` (the auth-swap transport now wraps the logging roundtripper), so an operator can distinguish the inheriting key from an overriding key's `len` without either key reaching the log; a config edit to `default_token:` applies on SIGHUP without a restart; the key is operator config read only at wiring (never from client input) and is redacted like every other token (`display:"length"`, never in logs or trace files).

## v0.41.1

- fix: thread context cancellation into the time-window `eligibleIndices()` eligibility scans (upstream pool handler + model pool) so a cancelled request aborts the scan, and add `display:"length"` to `ModelRoute.AllowedApiKeys`. These are the PR-review fixes landed after v0.41.0 was cut on the feature branch.

## v0.41.0

- feat: document the per-upstream `window:` time-of-day eligibility block in `docs/config.md` (new `## Time-of-day windows` section + schema reference) and `docs/config.example.yaml` (commented examples) — a pool member can declare an optional `window:` with `from` / `until` as `"HH:MM <location>"` time-of-day values, each carrying its IANA location inline (no separate timezone field), on `upstreams:` entries and on the legacy single-`upstream:` provider form (a provider-level window is copied onto the implicit single member like the caps); a member whose window does not contain "now" (the injected clock, evaluated in the value's attached location) is ineligible for that dispatch — excluded from session pinning and keyless least-loaded selection; when no member of a provider's pool is eligible the provider is ineligible and the model falls through declaration order to the next matching provider or `default_provider`, with a closed window being eligibility only (never a router error, never a 429) and the fall-through logged as `[route] provider=<p> window=closed -> <fallback>`; overnight windows (`from` > `until`) wrap; a session pinned to a member whose window closes re-resolves on its next request while an in-flight request completes; config validation rejects malformed times, unknown IANA locations, a window with only one boundary, and a provider-level window combined with an `upstreams:` list; SIGHUP reload rebuilds the pool tree so window changes are live without a restart.

## v0.40.0

- feat: wire the spec-014 time-window eligibility filter into pool selection — `pkg.Window.Contains(now)` (`pkg/config.go`) evaluates a member's window (half-open `[From, Until)`, overnight wrap, `From == Until` = empty, evaluated in the value's attached IANA location) against the injected `libtime.CurrentDateTimeGetter`; `handler.UpstreamMember` gains `Window`/`Now`, and the upstream pool handler (`pkg/handler/upstream-pool-handler.go`) and model pool (`pkg/handler/model-pool.go`) recompute the weighted ring / least-loaded / overflow selection over the eligible subset per request (a member whose window closes mid-session re-resolves to an eligible member on the next request, in-flight requests complete; nil window = always eligible, byte-for-byte today's behavior); the model router (`pkg/handler/model-router.go`) skips a provider whose pool has no eligible member in key routing and the glob walk, falling through to the next eligible provider or `default_provider` with a V(2) `[route] provider=<p> window=closed -> <fallback>` line — a closed window is eligibility, never an error or 429; the factory (`pkg/factory/factory.go`) gains a `WithCurrentDateTime(clock)` option seam (default `libtime.NewCurrentDateTime()`), wires each member's `Window` + clock, and rebuilds both pool tree and router clock on SIGHUP so an edited `window:` is live without a restart.

## v0.39.0

- feat: add the optional `window:` eligibility block to the config contract (`pkg/config.go`, spec 014) — `Window{From, Until}` pairs of `libtime.TimeOfDay` values parsed from the `"HH:MM <location>"` form (e.g. `"18:00 Europe/Berlin"`), carried per `Upstream` member and on the legacy single-`upstream:` provider form (a provider-level window is copied onto the synthesized one-member pool by `normalizeUpstreams`, and onto the `Provider.UpstreamList()` fallback for programmatic configs); a provider-level window combined with an `upstreams:` list is rejected at load, malformed times and unknown IANA locations fail at yaml parse, a `window:` missing either `from` or `until` fails validation, and an overnight wrap (`from: "22:00"` `until: "06:00"`) loads cleanly; configs without any `window:` load byte-for-byte as before. Config contract only — the eligibility filter ships separately.

## v0.38.1

- fix: add `display:"length"` redaction tags to every secret config field (`Token`, both `AllowedApiKeys`, `AuthConfig.Key`, `Upstream.Token`) so bearer tokens and API keys are never printed in startup logs; thread context cancellation through the upstream-pool and model-pool selection loops (`pinSlot`, `leastLoaded`, `overflowTarget`, `providerKeys`, pool constructors) and wrap the bare `normalizeUpstreams` error; decompose the model-pool table build into `buildModelPools` / `buildPoolMember` / `sumInFlight` / `providerSaturated` so the factory stays under the maintidx/gocognit gates. These are the PR-review fixes landed after v0.38.0 was cut on the feature branch.

## v0.38.0

- feat: document the `model_pools:` block in `docs/config.md` (new `## Model pools` section + schema reference) and `docs/config.example.yaml` (commented two-member example) — a top-level `model_pools:` map turns an invented model name (e.g. `coding`) into an ordered list of `ModelPoolMember`s, each with a required `provider` (must exist under `providers:`) and `model` (the fixed concrete model string that provider sees), plus optional `weight` (default 1, negative rejected at load) and `overflow` (default false); a client-sent `model: <poolname>` is resolved by the pool pre-step BEFORE alias/key/glob routing — the body's `model` field is rewritten to the member's concrete model (`rewriteModelField`) and routed through that member's provider, whose own upstream pool, session pinning, and caps then apply (see `## Upstream pools`); a client setting `x-session-id` is pinned to the same member on every request via a stateless weighted ring hash of the id (same session stays on the same member across requests and restarts for cache warmth), an idless request goes to the least-loaded member with round-robin tie-breaking so bursts spread instead of stacking on the first-declared member, `weight` scales each member's share of pinned sessions, a pinned member whose provider is saturated overflows to the least-loaded sibling only when it declares `overflow: true` (the default keeps the request on its pinned member and its provider's own limiter answers HTTP 429), a non-pool model name falls through to the existing alias + provider-glob routing untouched (`model_pools:` and `aliases:` are independent), config validation rejects an unknown provider / negative weight / duplicate `(provider, model)` pair / empty member list naming the pool, and a SIGHUP reload rebuilds the pool table so pool edits are live without a restart.
- feat: resolve a client-sent `model: <poolname>` as a pre-step in the model router before alias/key/glob routing (`pkg/handler/model-pool.go`, `NewModelRouterWithPools`): the pool's weighted FNV-1a ring hash pins each session id to one member whose concrete model is written into the request body and whose provider serves it, an idless request goes to the least-loaded member with round-robin tie-breaking so bursts never stack on the first-declared member, a pinned member whose provider is saturated overflows to the least-loaded sibling only when it declares `overflow: true` (the default keeps the request on its pinned member and its provider's own limiter answers), and a non-pool model name falls through to today's alias + key + glob routing unchanged; `pkg/factory/factory.go` builds the pool table from the `model_pools:` config with real per-provider load/saturation closures and rebuilds it on SIGHUP, so adding, removing, or re-weighting a pool member is live without a restart.

## v0.37.0

- feat: add the `model_pools:` config contract and `ModelPoolMember` type (`pkg/config.go`) — a top-level `model_pools:` block maps an invented model name to an ordered list of members, each naming a `provider`, a fixed concrete `model`, an optional `weight` (absent or 0 resolves to the default 1, negative is rejected), and an optional `overflow` flag; `Config.Validate` rejects a member whose provider is unknown, a pool with an empty member list, and a duplicate `(provider, model)` pair within one pool (the same pair in two different pools is not a duplicate). The new block is optional and the `aliases:` block parses exactly as before — existing configs load byte-for-byte unchanged. Config contract only — routing behavior is unchanged.

## v0.36.0

- feat: document the `Provider.upstreams:` pool schema and per-entry `Upstream` fields (`upstream` / `token` / `weight` / `maxConcurrentRequests` / `maxConcurrentWaitSeconds`) in `docs/config.md` (new `## Upstream pools` section) and `docs/config.example.yaml` — `upstreams:` is the alternative to the single `upstream:` for a provider with more than one server (the two are mutually exclusive; a provider setting both fails to load), while the legacy single `upstream:` / `token:` / provider-level-caps form loads unchanged as a one-entry pool with weight 1 whose caps are the provider-level values. A client that sets an `x-session-id` header is pinned to the same pool member on every request via a stateless weighted ring hash of the id (the header is stripped outbound, used for pinning only, never for auth), a keyless request is dispatched to the least-loaded member with round-robin tie-breaking among equally-loaded members, each member independently enforces its own `maxConcurrentRequests` cap (a request queuing past `maxConcurrentWaitSeconds` is answered HTTP 429 with the Anthropic-shaped `rate_limit_error` body — never a shared pool cap), a down member surfaces as the existing sanitized 502 (no probe-and-rotate), and a SIGHUP reload rebuilds the pool tree from the edited config; each dispatch logs `[route] session=<id> upstream=<url>` at glog V(2).

## v0.35.0

- feat: wire the per-upstream pool into the factory and mount session pinning end-to-end — `CreateRouterFromConfig` (`pkg/factory/factory.go`) builds one `handler.UpstreamMember` per entry in `Provider.UpstreamList()`, each with its own reverse proxy, token-swap transport, and concurrency limiter, wrapped in `handler.NewUpstreamPoolHandler`, so a provider's pool enforces per-server `maxConcurrentRequests` caps (a saturated pinned member answers HTTP 429 with the Anthropic-shaped `rate_limit_error` body — never a shared pool cap — and uncapped members stay unlimited); `buildMux` mounts `handler.NewSessionMiddleware` on `/v1/*` so `x-session-id` is stripped outbound before any upstream sees it; the generalized limiter exposes `InFlight()` (`pkg/handler/concurrency-limiter.go`) as the real per-member semaphore occupancy the pool's least-loaded selection reads; legacy single-`upstream:` providers wire as one-member pools and behave byte-for-byte as before, and a SIGHUP reload rebuilds the pool tree with the new members and caps.

## v0.34.0

- feat: add per-session upstream pinning and keyless least-loaded dispatch at the handler layer — every /v1/* request's `x-session-id` header is stripped outbound and carried on the request context (`handler.ContextWithSessionID` / `handler.SessionIDFromContext` in `pkg/handler/session-id.go`, `handler.NewSessionMiddleware` in `pkg/handler/session-middleware.go`), and `handler.NewUpstreamPoolHandler` (`pkg/handler/upstream-pool-handler.go`) dispatches each request to exactly one `UpstreamMember`: a non-empty session id is pinned to the same member on every request via a stateless weighted FNV-1a ring hash of the id (no session→member map, recomputable across restarts, so the session's prompt cache stays warm on one server), while a keyless request goes to the least-loaded member with round-robin tie-breaking so anonymous floods spread instead of stacking on the first-declared member; each dispatch emits a `[route] session=<id> upstream=<url>` glog V(2) detail line. Handler layer only — the middleware and pool handler are not yet wired into the route tree.

## v0.33.0

- feat: add the `Provider.upstreams:` pool schema and `Upstream` type (`pkg/config.go`) — a provider can declare a list of servers, each with its own `upstream`, `token`, `weight`, and per-server `maxConcurrentRequests`/`maxConcurrentWaitSeconds`; the legacy single `upstream:` form loads unchanged as a one-entry pool with weight 1 whose caps are the provider-level values (`Config.Validate` normalizes via `normalizeUpstreams`, exposed as `Provider.UpstreamList()`). Declaring both `upstream:` and `upstreams:` is rejected at load, a negative `weight` is rejected, and `weight: 0` or an absent key resolves to the default 1. Config contract only — routing behavior is unchanged.

## v0.32.0

- refactor: add `ctx.Done()` cancellation checks to the config/factory validation and wiring loops (`Validate`, `validateAliases`, `CreateRouterFromConfig`), and rename `RouterOption` to `RouterOptionFunc` per the function-type naming convention — clears recurring pr-review bot findings

## v0.31.0

- feat: add optional per-provider concurrency limits — `maxConcurrentRequests` and `maxConcurrentWaitSeconds` (`Provider.MaxConcurrentRequests` / `Provider.MaxConcurrentWaitSeconds` in `pkg/config.go`). A provider with a positive `maxConcurrentRequests` caps how many `/v1/*` requests reach its upstream at once: excess requests queue in a per-provider semaphore (`handler.NewConcurrencyLimiter` in `pkg/handler/concurrency-limiter.go`) and are forwarded unchanged when a slot frees within `maxConcurrentWaitSeconds` (default 30 when absent, 0, or negative, resolved by `pkg/factory/factory.go`); a request still waiting when the wait elapses is answered HTTP 429 with an Anthropic-shaped `rate_limit_error` JSON body so the client's own backoff retries cleanly, never a 5xx. The slot is held for the full request including streaming SSE responses; a client that disconnects while queued never holds a slot. Caps are per-provider and independent even when two providers share one upstream; validation is lenient (absent/0/negative `maxConcurrentRequests` = unlimited, negative wait = 30s default — the config always loads); SIGHUP reload applies changed values without a restart. Absent or non-positive values leave today's behavior byte-for-byte unchanged.

## v0.30.2

- fix: answer Claude Code's `{ANTHROPIC_BASE_URL}/api/hello` connectivity probe with a bare 200 (`handler.NewHelloHandler`, registered in `buildMux` ahead of the `/` catch-all) so the per-session HEAD probes stop flooding the unknown-path 404 log — the logger keeps surfacing every other unmatched route.

## v0.30.1

- fix: preserve provider declaration order when building routes (`Config.ProviderOrder` captured during YAML unmarshal, used by `CreateRouterFromConfig`), so "first glob match wins" is deterministic when two providers share a model glob — without it the keyless path was a per-restart coin flip over Go map iteration order, which could route all deepseek traffic to the wrong quota (spec 010).

## v0.30.0

- feat: add optional Traefik Ingress template (gated on `ingress.enabled`) so the router can be reached over TLS from outside the cluster (e.g. laptop `ANTHROPIC_BASE_URL` → `https://claude-code-router.quant.benjamin-borbe.de`). Per-cluster values set host + tlsSecret (tls-quant). Chart bumped 0.1.0 → 0.2.0.

## v0.29.0

- feat: route by the presented `x-api-key` (top-level `allowedApiKeys` registry + per-provider `allowedApiKeys` override, `Config.AllowedApiKeys` / `Provider.AllowedApiKeys` / `Config.AllowedApiKeySet()` in `pkg/config.go`): a key claimed by a provider's list dispatches the request to that provider (its outbound token) before model-glob selection, overriding globs (`pkg/handler/model-router.go`); a valid-but-unclaimed key routes by globs exactly like a keyless request, which is unchanged. The non-loopback auth gate (`pkg/handler/auth-middleware.go`) now validates `x-api-key` against the registry (constant-time comparison, loopback exempt, the header still stripped outbound), and trace files redact `x-api-key` alongside `Authorization`. The spec-009 `x-router-key` / `auth.key` / `ROUTER_AUTH_KEY` auth path is removed with fail-closed migration guards — a config still carrying `auth:` fails to load (`Config.Validate`) and the binary refuses to start with `ROUTER_AUTH_KEY` set (`pkg/factory/factory.go`). Registry changes apply on SIGHUP without a restart.

## v0.28.0

- feat: route by presented API key before model-glob matching in the model router (`pkg/handler/model-router.go`). When a request's authenticated `x-api-key` is claimed by a provider's `allowedApiKeys` list, the router dispatches to that provider directly (its outbound token), overriding model-glob selection — the glob walk is skipped wholesale (key wins over globs). A key present in the auth registry but claimed by no provider routes by glob exactly like the keyless case, and keyless requests are byte-for-byte unchanged (glob match then `default_provider`). The key travels from the auth middleware to the router via request context and is never logged or written to the body; the V(2)-gated `[route] key matched provider=<name>` detail line names the provider only. `pkg/factory/factory.go` populates the new `handler.ModelRoute.AllowedApiKeys` field from each provider's config list, so a key claimed by a provider pins routing for any of that provider's model globs.

## v0.27.0

- feat: add the optional top-level `allowedApiKeys` registry and per-provider `allowedApiKeys` list (`Config.AllowedApiKeys` / `Provider.AllowedApiKeys` / `Config.AllowedApiKeySet()` in `pkg/config.go`). The top-level registry is the auth superset and single rotation point for non-loopback `/v1/*` callers; a per-provider list pins key-routing to that provider. The valid inbound key set is the top-level registry when non-empty, else the union of all providers' lists. `Config.Validate` rejects a key claimed by two providers with an error naming the key and both providers; a key in both the top-level registry and a provider's list, or repeated within one provider's own list, is not a duplicate. Absent, `null`, and empty everywhere mean no key enforcement and no key routing — existing configs behave byte-for-byte as today.

## v0.26.0

- feat: add container packaging — Dockerfile (scratch, multi-stage) + Makefile.docker `buca` block for building and pushing `bborbe/claude-code-router` images. Follows `go-dockerfile-guide.md` (ca-certs + zoneinfo, `-mod=vendor` via `check-go-mod`, registry-parameterized). Local dev `make build` renamed to `build-local`.
- feat: add Helm chart (`helm/`) — Deployment + Service + ConfigMap (config.yaml) + Secret (existingSecret/secretEnv), published via `make helm-publish` to `oci://registry-1.docker.io/bborbe/claude-code-router`. Git-rest chart pattern; config mounts at `CONFIG_PATH`, LISTEN from env, probes + prometheus annotations on the same port. For the fleet-facing cluster router (burn relay + GLM/MiniMax fallback).

## v0.25.0

- feat: Resolve the inbound auth key env-first from the `ROUTER_AUTH_KEY` environment variable in `CreateRouterFromConfig` (`pkg/factory/factory.go`) — a non-empty value wins over the config's `auth.key` (so a config with no `auth:` block still enables auth, and a launchd wrapper can inject the TeamVault secret without the raw key ever appearing in the config file); when the env var is empty the config's `auth.key` literal applies unchanged, so existing configs keep working

## v0.24.0

- feat: Add optional inbound auth on `/v1/*` for non-loopback callers via the `x-router-key` header, configurable as `auth.key` (absent or empty ⇒ disabled; loopback exempt; SIGHUP applies the change)
- feat: Enforce an unconditional loopback-only guard on `/setloglevel`, `/enabletrace`, `/disabletrace` and `/gc` (403 for non-loopback), protecting the admin endpoints once the listener binds beyond `127.0.0.1`

## v0.23.0

- feat: enforce loopback-only access on the four state-changing admin endpoints (`/setloglevel/`, `/enabletrace`, `/disabletrace`, `/gc`) via `handler.NewAdminLoopbackGuard` (`pkg/handler/admin_loopback_guard.go`), wired at the `buildMux` registration site in `pkg/factory/factory.go`. Any non-loopback request is refused with HTTP 403 (`admin endpoint loopback-only`) before handler logic runs, so a remote caller can never toggle tracing (body capture), force GC, or change log levels even when they are the only other caller once the listener moves to `0.0.0.0:8788`. The guard is unconditional (no config knob to disable it), reads the remote address only from the connection (`r.RemoteAddr`, never `X-Forwarded-For` / `X-Real-IP`), and emits exactly one `admin refused path=<method+path> remote=<addr>` line per refusal. The inner handlers are wrapped, not modified; read-only endpoints (`/healthz`, `/readiness`, `/metrics`, `HEAD /`) stay open to remote callers so health probes keep working.

## v0.22.0

- feat: enforce optional inbound auth on `/v1/*` when `auth.key` is configured. `handler.NewAuthMiddleware` (`pkg/handler/auth-middleware.go`) rejects non-loopback requests that do not present the matching key in the `x-router-key` header with 401 (constant-time compare via `crypto/subtle`), bypasses the check for loopback requests, and strips the header from a cloned request before it reaches any upstream, so a key carried via `ANTHROPIC_CUSTOM_HEADERS` never leaks to a provider. Auth-less configs pass through byte-for-byte (the constructor returns `next` unchanged, zero hot-path effect). The header is redacted to `***` in trace files (alongside `Authorization` / `x-api-key`) and to `<redacted len=N>` in V(3) `[upstream.headers]` logs. A rejection emits exactly one `auth rejected remote=<addr>` line that never contains the presented or configured key. SIGHUP reloads pick up `auth.key` changes because the whole mux is rebuilt via `CreateRouterFromConfig`.

## v0.21.0

- feat: add the optional top-level `auth:` config block with a single `key` field (`Config.Auth` / `AuthConfig.IsEnabled()` in `pkg/config.go`). Absent, `null`, and an empty `key` all mean inbound authentication is disabled and the router behaves byte-for-byte as today; `Config.Validate` rejects nothing. Also add `handler.IsLoopbackRemoteAddr` (`pkg/handler/loopback.go`), which classifies both IPv4 (`127.0.0.0/8`) and IPv6 (`::1`) loopback from a connection-supplied `http.Request.RemoteAddr` — the remote address is never taken from `X-Forwarded-For`. This lands the seam the inbound-auth middleware and admin-route guard prompts consume; no request-path behavior changes yet.

## v0.20.0

- feat: add the optional per-provider `requiresLeadingSystem` config field — glob patterns naming models whose chat template rejects a `system`-role message that is not the conversation's first entry. For a matching model the router lifts misplaced system messages into the top-level `system` block, preserving order, and logs `[system-lift] model=<model> moved=<n>` at V(2). Fixes qwen3.8 through ollama, which returned `HTTP 500 system message must be at the beginning` on every Claude Code request. Scoped per model rather than per provider, since the restriction lives in each model's chat template — qwen3.6 and qwen3.8 disagree behind one provider. Absent or empty means byte-identical forwarding, so existing configs are unaffected; an uninterpretable body is forwarded unchanged with one warning rather than failing the request.

## v0.19.2

- fix: bump Go toolchain to 1.26.6, fixing stdlib vulnerabilities GO-2026-5026, GO-2026-5972, GO-2026-6089, GO-2026-6090
- fix: bump golang.org/x/mod to v0.40.0 and golang.org/x/text to v0.41.0, fixing GO-2026-6179, GO-2026-6180 (sumdb tlog verification bypass and unauthenticated hash lookup) and GO-2026-5970 (infinite loop on invalid input)

## v0.19.1

- Bump Go toolchain to 1.26.5
- Update bborbe/argument, errors, http, log, run, service, time dependencies
- Update transitive bborbe dependencies (collection, kv, math, parse, sentry, validation)

## v0.19.0

- feat: migrate default config path to XDG `~/.config/claude-code-router/config.yaml`, falling back to the legacy `~/.claude-code-router/config.yaml` when only that exists. New installs land in the XDG location; existing installs keep working unchanged. `--config-path` / `CONFIG_PATH` still override unconditionally.

## v0.18.1

- fix: strip the `[1m]` context-window marker Claude Code appends to model names (e.g. `deepseek-v4-pro-max[1m]`) before dispatch. The suffix is a client-side annotation marking a 1M-token context window; upstreams (notably seibert-vLLM) reject the literal suffixed name with 4xx. The router now trims a trailing `[1m]` from the request `model` field, rewrites the body so the upstream sees the canonical name, and emits the cleaned name as the metrics label so `[1m]` and non-`[1m]` requests share a single `ccrouter_requests_total` / `ccrouter_tokens_total` series. Stripping is universal (all providers), only fires on an exact trailing `[1m]` (never mid-string), and preserves all other body fields. Live evidence: 25 requests (`deepseek-v4-pro-max[1m]` ×3, `deepseek-v4-pro-fast[1m]` ×20, `deepseek-v4-pro[1m]` ×2) were 100% 4xx before this fix.

## v0.18.0

- feat: add `ccrouter_tokens_total{provider,model,direction}` counter fed from the already-landed `ExtractUsage` tee. Operators can chart `sum by (provider, direction) (rate(ccrouter_tokens_total[5m]))` to see LLM token throughput per provider and per model. Direction is bounded to `input`/`output`; zero, negative, non-numeric, and unknown-direction inputs are dropped at the `ObserveTokens` seam so bad upstream data never inflates Prometheus. Non-2xx responses do not increment the counter — token counting is a strict success-path observation.
- feat: expand `ccrouter_requests_total{status_class}` from 4 buckets (`2xx`/`3xx`/`4xx`/`5xx`) to a 7-value taxonomy (`2xx`, `3xx`, `4xx_auth` for 401/403, `4xx_rate_limited` for 429, `4xx_bad_request` for other 4xx, `5xx_upstream` for upstream 5xx, `5xx_router` for router-side 5xx). Operators can now alert on `status_class="4xx_rate_limited"` specifically instead of any 4xx, distinguish auth failures from body-parse failures, and separate upstream faults from router-side rejections. See `docs/metrics.md` for updated Grafana + alerting examples. **Breaking:** this is a clean supersede — dashboards or alerts built against `status_class="4xx"` or `status_class="5xx"` will return empty on merge and must be updated to the 7-value enum.
- feat: route the three router-side early-return paths (body-too-large 413, body-read-failed 400, alias-rewrite-failed 500) through `metrics.ObserveRequest(..., isRouterError=true)` so they emit `4xx_bad_request` / `5xx_router` in `ccrouter_requests_total`. Previously these paths bypassed metrics entirely — an operator staring at Grafana saw a healthy service while requests were being rejected at the door.
- fix: model label on `ccrouter_requests_total` and `ccrouter_tokens_total` no longer emits `model=""` for probe traffic or misshapen bodies. New sentinel chain (post-alias resolved → pre-alias original → `_unknown_`) resolves the label at the call site; the exported `handler.UnknownModelLabel = "_unknown_"` constant provides the sentinel. Every "top-N models" Grafana panel now breaks down real model names — no empty-string row hiding the sum of no-model-field traffic.
- **Breaking:** `handler.Metrics.ObserveRequest` signature gains a 5th positional argument `isRouterError bool`. The happy path at `NewModelRouter` passes `false`; the three router-side early-return paths pass `true`. Existing `metrics_test.go` call sites (8) were updated in lockstep.

## v0.17.2

- fix: extract token counts for gzip-encoded upstream responses. v0.17.0's extractor + v0.17.1's split-event widening both scanned text markers over raw response bytes; live trace of the primary production provider (`anthropic-subscription` via Cloudflare) revealed that Anthropic serves `Content-Encoding: gzip` on both JSON and SSE responses, so `usage` / `event: message_` never appear in the tail and 5/5 post-v0.17.1 200s still logged `in=- out=-`. Additionally, real non-streaming JSON responses reach ~500 KB gzipped — far beyond the previous 64 KB tail bound, and gzip is not self-synchronizing so a mid-stream tail is unrecoverable. Fix: grow `TailBufferBytes` from 64 KiB to 2 MiB (frozen constant, no YAML field), decode `Content-Encoding: gzip` (case-insensitive, whitespace-trimmed) before running the existing SSE/JSON scans, bound decompression at 8 MiB to defend against decompression bombs, and pass `Content-Encoding` from the reverse-proxied response through the extractor. Missing header and `identity` behave as no-ops; `br` / `deflate` / `zstd` / chained encodings log `in=- out=-` (deferred to a follow-up bug if observed in production). Corrupt or truncated gzip returns `noUsage` cleanly via the pre-existing `defer recover()` and empty-tail guard. The `Unwrap()` chain, the `[req]` line format, and the minimax + uncompressed-SSE paths are unchanged; the request path (including `Accept-Encoding`) is untouched. See [specs/in-progress/006-bug-tokens-gzip-decompress.md](specs/in-progress/006-bug-tokens-gzip-decompress.md).

## v0.17.1

- fix: extract token counts for Anthropic SSE responses. v0.17.0's extractor worked for JSON responses (`minimax`, 452/457 = 99% success) but returned the `noUsage` sentinel for 100% of `anthropic-subscription` 200 responses (0/19) because (a) `Content-Type` sniffing via `rec.Header()` was unreliable for reverse-proxied SSE responses and (b) Anthropic splits `input_tokens` (in the `message_start` event) from `output_tokens` (in the terminal `message_delta` event), while the extractor scanned only the terminal event. Fix: detect SSE via `Content-Type` OR a content scan for the `event: message_` marker, and scan for BOTH `message_start` (for `input_tokens`) and terminal `message_delta` (for `output_tokens`), combining the two into a single `TokenUsage`. Partial-data behavior: `message_start` only → `in=<N> out=-`; `message_delta` only → `in=- out=<M>`; neither → `in=- out=-`. The `Unwrap()` chain, the 64 KB tail buffer, and the `[req]` line format are unchanged; the `minimax` JSON path is unchanged. See [specs/in-progress/005-bug-anthropic-tokens-not-extracted.md](specs/in-progress/005-bug-anthropic-tokens-not-extracted.md).

## v0.17.0

- feat: wire token-usage extraction into `NewModelRouter` (prompt 3). The bounded tail buffer (`usageRecorder` from prompt 1) is inserted between the response writer and the upstream handler so every response byte is teed; `ExtractUsage` (prompt 2) runs after the handler returns to pull `input_tokens`/`output_tokens` from the tail. The `[req]` log line at `V(1)` now appends `in=<N> out=<N>` for 200 responses (SSE `message_delta` usage or non-streaming JSON `usage` block) and `in=- out=-` for non-200 or missing-usage paths. The sampler gate, `V(1)` gating, field order, and the `Unwrap()` chain are all unchanged. See [specs/in-progress/004-log-input-output-tokens.md](specs/in-progress/004-log-input-output-tokens.md).

- feat: token-usage extractor (prompt 2). `ExtractUsage(tail []byte, contentType string) TokenUsage` scans the bounded tail buffer for input/output token counts: SSE path detects `Content-Type: text/event-stream` and locates the terminal `event: message_delta` block to parse `usage.input_tokens`/`usage.output_tokens`; non-streaming JSON path parses the top-level `usage` object. Every parse failure (truncated buffer, malformed SSE/JSON, missing usage, zero tokens) returns the sentinel `noUsage` (`"-"`/`"-"`) — never a panic and never an error that aborts the `[req]` log line. Accompanied by Ginkgo table-driven specs covering SSE single-event, SSE multi-event, SSE with full-buffer filler, SSE with terminal-event eviction, non-streaming JSON with usage, non-streaming JSON without usage, non-streaming JSON with present-zero, malformed JSON, malformed SSE, empty tail, content-type mismatch, and panic-safety cases. Prompt 3 wires this into `NewModelRouter`. See [specs/in-progress/004-log-input-output-tokens.md](specs/in-progress/004-log-input-output-tokens.md).

- feat: `usageRecorder` response-writer primitive tees every byte written to the response into a bounded tail buffer (`TailBufferBytes` = 64 KB) that retains only the last bytes written, so the terminal SSE `message_delta` event (and non-streaming JSON `usage` body) survives for later token-count extraction. Write-through path is unchanged (no added latency); `Unwrap()` returns the wrapped `*statusRecorder` so `http.NewResponseController` still reaches the underlying Flusher/Hijacker (SSE flush regression guard). Not yet wired into `NewModelRouter` — extraction (prompt 2) and wiring (prompt 3) ship separately. See [specs/in-progress/004-log-input-output-tokens.md](specs/in-progress/004-log-input-output-tokens.md).

## v0.16.0

- **feat: EnableTrace/DisableTrace endpoints with 5-min TTL.** Two new operator-local HTTP endpoints (`POST /enabletrace`, `POST /disabletrace`) toggle per-request trace logging without a router restart. `enabletrace` turns tracing on for a bounded 5-minute window that auto-disables on expiry (repeated calls reset the window); `disabletrace` turns it off immediately and cancels the pending timer. The trace middleware is now mounted unconditionally on `/v1/` and consults a process-internal atomic flag per request (flag-OR-config: the legacy `trace:` config flag still works as an always-on opt-in, now deprecated). No persistence across restarts; the toggle does not depend on config reload or SIGHUP. `Authorization` and `x-api-key` redaction to `***` is unchanged. See [docs/config.md#trace](docs/config.md).

## v0.15.0

- feat: SIGHUP-driven hot config reload. The router now picks up config file edits without a process restart: sending SIGHUP rebuilds the entire request-dispatch handler tree from the freshly loaded YAML and atomically swaps it in via `atomic.Value`. In-flight requests finish against the old tree undisturbed. Malformed config (missing file, invalid YAML, validation failure) is rejected and the old config stays active. A panic during mux rebuild is recovered and logged. Token values are never logged — only provider counts.
- fix: prevent `signal: hangup` process termination after reloader test suite exits. The package-level SIGHUP interceptor now stays registered for the entire test process lifetime (instead of being repeatedly reset by per-test `signal.Reset` calls that created a race window). An `AfterSuite` hook drains and stops the interceptor before Go's exit sequence. Additionally, each spec gets a fresh `prometheus.DefaultRegisterer` via `BeforeEach` to silence duplicate-collector warnings.

## v0.14.0

- **feat: per-request trace logging.** New optional top-level `trace:` boolean in `~/.claude-code-router/config.yaml`. When `true`, every `/v1/*` request writes one JSON file to `~/.claude-code-router/trace/<timestamp>-<request-id>.json` capturing the full request (method, path, headers, body) and response (status, headers, body). `Authorization` and `x-api-key` headers are redacted to `***`; all other headers and bodies are logged verbatim. When `false` (or absent), no trace files are written and no trace middleware is allocated. Read once at config load; restart to apply. See [docs/config.md#trace](docs/config.md).

## v0.13.0

- feat: `HEAD /` returns 200 OK instead of falling through to the catch-all 404 logger. Claude Code's HTTP client probes the base URL for liveness before its first `/v1/messages` on a fresh connection, which previously emitted a `[404] HEAD /` line ahead of every real request.

## v0.12.0

- raise `MaxRequestBodyBytes` from 1 MB to 32 MB to match the Anthropic API ceiling — long Claude Code sessions (full conversation history + tool definitions + sub-agent results) routinely exceed 1 MB and were rejected with a confusing 413 that surfaced as `Request too large (max 32MB)` from the client.

## v0.11.2

- **Breaking**: `NewLoggingRoundTripper` gains 3rd `currentDateTime libtime.CurrentDateTimeGetter` param; replaces `time.Now()` with injected clock in TTFB measurement (factory + tests updated — closes the no-time-now-direct rule violation; bot-deferred follow-up from PR #12/PR #18).

## v0.11.1

- **Breaking**: `Load`, `Validate`, `CreateServer`, `CreateRouterFromConfig` signatures gain `ctx context.Context` as first positional parameter. Internal API — no external callers.
- refactor: replace 15× `fmt.Errorf` in `pkg/config.go` and `pkg/factory/factory.go` with `bberrors.Wrapf(ctx, ...)` and `bborbe/errors.New`. Threads `context.Context` through `Load`, `Validate`, `CreateServer`, `CreateRouterFromConfig`.

## v0.11.0

- **Breaking**: `NewModelRouter` gains 7th `currentDateTime libtime.CurrentDateTimeGetter` param; replaces `time.Now()` with injected clock (factory + tests updated)
- **Breaking**: `NewLoggingRoundTripper` gains `bodySampler liblog.Sampler` param; adds V(4) `[upstream.req.body]`/`[upstream.resp.body]` lines with 4 KB body sampling and Bearer-token redaction via `RedactBearerTokensInBody`
- refactor: replace 3× `fmt.Errorf` in `rewriteModelField` with `bberrors.Wrapf(ctx, ...)`, threading `r.Context()` through the call
- refactor: inline `logReq` back into `NewModelRouter` (prior extraction was a naive gocognit-driven fix — reverted)
- deps: promote `github.com/bborbe/errors` and `github.com/bborbe/time` to direct deps; bump multiple indirect deps (sentry-go, prometheus, golang.org/x/tools, etc.)

## v0.10.1

- **feat: V(4) request+response body sample logging via SamplerList.** New `[upstream.req.body]` and `[upstream.resp.body]` glog V(4) lines per upstream RoundTrip, gated by `liblog.SamplerList{NewSampleTime(1s), NewSamplerGlogLevel(5)}` — body dumps fire at most 1/second at V(4), OR unconditionally at V(5) for deep-debug sessions. Body captured up to 4 KB; total length printed alongside (`body_len=N sample=...`) so operators know if truncation happened. `Bearer\s+\S+` substrings are regex-redacted via new `RedactBearerTokensInBody` helper in `pkg/handler/redact.go` — defense-in-depth for the rare case where Anthropic echoes a credential in a `metadata:` SSE field. **Breaking: `handler.NewLoggingRoundTripper` signature gains a `liblog.Sampler` parameter** (factory updated, no external callers).
- **refactor: move alias counter pre-initialization from factory into `NewMetrics` constructor.** `NewMetrics` now takes `aliases map[string]string` and seeds `ccrouter_alias_resolutions_total{alias,resolved}` series to zero for each declared alias, so the wiring sits next to the counter it primes instead of one call layer up in `CreateRouterFromConfig`. A `nil` aliases map is safe (no panic, zero iterations). Operator-side observability guarantee preserved: alerts for unhit aliases still evaluate to `0` instead of no-data.

## v0.10.0

- **fix: cap inbound `/v1/*` request body at 1 MB via `http.MaxBytesReader`.** Closes a pre-existing concern raised by the bot reviewer on PR #6: `io.ReadAll(r.Body)` in `NewModelRouter` had no size bound, so an adversarial / accidental multi-GB upload could exhaust router memory. 1 MB cap is ~10x typical Anthropic-shaped payloads (<100 KB system+context+user+attachments). Over-limit requests return HTTP 413 + generic "request body too large" body — no internal state leaked. Threat model is low (personal-tool, local-only listener behind macOS firewall), so the change is defensive rather than urgent.
- **feat: V(3) outbound header logging with credential redaction.** New `[upstream.headers]` glog V(3) line per upstream RoundTrip — dumps the request headers (after the auth-swap transport applied its `Authorization`) so operators can see exactly what went on the wire. `Authorization`, `Cookie`, `Set-Cookie`, and any header name matching `api-key`/`auth-token`/`secret`/`password`/`bearer` get value-redacted as `<redacted len=N>`. Helper `RedactHeadersForLog` lives in `pkg/handler/redact.go` for reuse by upcoming V(4) body-sample work. Silent at default V(1)/V(2); enable via `curl http://127.0.0.1:8788/setloglevel/3`.

## v0.9.1

- **fix: raise `DefaultProxyTransport.ResponseHeaderTimeout` from 60s to 5min.** Long-generation requests (e.g. `/compact` on a large session, big code-gen prompts) regularly need 60-300s before Anthropic sends the first byte of response headers. The old 60s cap produced `net/http: timeout awaiting response headers` 502s mid-flight, which in claude-code manifested as `/compact` appearing to hang at 95% — claude-code's SDK silently retried after each 502, so what looked like a stuck 7-minute `/compact` was actually multiple stuck 60s rounds plus one successful round. Bump to 5 minutes covers the worst observed case while still bounding a genuinely-wedged connection.
- **fix: raise HTTP server `WriteTimeout` to 10min and `ReadTimeout` to 5min (were 30s each).** libhttp.NewServer's defaults capped each leg of the streaming chain — `WriteTimeout=30s` killed any SSE response that streamed for more than 30 seconds (router → claude, common on `/compact` body streaming); `ReadTimeout=30s` killed any request body that took more than 30 seconds to upload (claude → router, relevant for `/compact`'s large session context). Both are wrong defaults for an LLM-proxy use case. Kept finite (not 0) so genuinely wedged Anthropic outages surface as clean server-side timeouts the operator can investigate instead of piling up goroutines forever as claude-code's SDK retries. Worst-observed `/compact` body stream was ~1min, so 10min WriteTimeout is generous 10x headroom; ReadTimeout 5min similarly. `ReadHeaderTimeout=10s` and `IdleTimeout=60s` stay at defaults.
- **debug: V(4) `[upstream]` log line per upstream RoundTrip.** New `NewLoggingRoundTripper` (in `pkg/handler/logging-roundtripper.go`) wraps the auth-swap transport; logs `[upstream] METHOD host/path ttfb=X status=N` at glog V(4). Silent at default verbosity; bump via `curl http://127.0.0.1:8788/setloglevel/4` for one debug session (auto-reverts after 5min). Useful for distinguishing "Anthropic slow to send first byte" (high TTFB) from "Anthropic slow to stream body" (low TTFB, high `[req]` latency).
- **docs: inline the full sample config in `README.md`** so new operators see the YAML shape at a glance instead of clicking through to `docs/config.example.yaml`. Adds the canonical 3-badge set (Go Reference, Go Report Card, DeepWiki) per `readme-guide.md` — was CI-only before.
- **docs: scrub internal-org references** from public docs. Removes the `seibert-vllm` provider example, teamvault token-paste hints, and the `→ seibert-vllm` example comment from `README.md`, `docs/config.example.yaml`, `docs/config.md`, and `docs/dark-factory-integration.md`. Replaced with generic `<YOUR_MINIMAX_API_KEY>` / `<your MiniMax API key>` placeholders. Public-repo hygiene — the docs should be useful to anyone setting up a router, not gated on internal credential-store access.

## v0.9.0

- **feat: Prometheus `/metrics` endpoint.** Replace the `# metrics not enabled in v1 skeleton` stub with `promhttp.Handler()` against the default Prometheus registry (matches go-skeleton convention — also exposes `go_gc_*`, `go_memstats_*`, `process_*` runtime series for spotting GC pressure / memory growth on the long-running router daemon). Three `ccrouter_*` application series: `ccrouter_requests_total{provider,model,status_class}` counter, `ccrouter_request_duration_seconds_bucket{provider,model}` histogram (LLM-shaped buckets 100ms…60s), `ccrouter_alias_resolutions_total{alias,resolved}` counter. Cardinality ~1k application series total at 5 providers × 15 models. Metrics emit unconditionally per request (NOT sampled — log sampling stays at the V(1) `[req]` line). Operator scrape config + Grafana queries in `docs/metrics.md`. Closes the open backlog item under [[Multi-Provider Claude Code Proxy]].
- **breaking: `handler.NewModelRouter` signature gains a `*handler.Metrics` parameter** (last positional). Same pattern as PR #6 `defaultProviderName` and PR #8 `sampler` adds. `factory.CreateRouterFromConfig` already threads it; no YAML config-format change.
- **fix: SSE flush passthrough in `statusRecorder`.** Add `Unwrap() http.ResponseWriter` so `http.NewResponseController` (Go 1.20+) can reach the underlying writer's `Flush`/`Hijack`/`SetReadDeadline`/`SetWriteDeadline` through the wrapper. Without it, SSE chunks from Anthropic piled up in an intermediate buffer instead of flushing per chunk — symptom was Claude Code spinners stuck mid-stream and `/compact` appearing to hang at 95% (bytes did arrive, just all at once when the response closed). Regression introduced when `statusRecorder` was extracted into the model-router (PR #6); affected every SSE response since v0.6.0.
- **fix: pre-initialize `ccrouter_alias_resolutions_total{alias, resolved}` for each configured alias.** Per [go-prometheus-metrics-guide.md#counter-pre-initialization](https://github.com/bborbe/coding/blob/master/docs/go-prometheus-metrics-guide.md): without `.Add(0)` at startup, `rate(ccrouter_alias_resolutions_total[5m]) > X` alert expressions return no-data (not zero) until the alias is first hit, so alerts can't fire on a system that's broken but hasn't yet routed a single aliased request. Request counter labels include unbounded `model` so pre-init doesn't apply there.

## v0.8.0

- **refactor: flatten `pkg/cli` + `pkg/config` into `pkg/`.** Aligns with [[Go Package Layout Guide]] — default is a single flat `pkg/` package with two conventional exceptions (`pkg/factory/` + `pkg/handler/`); none of the 5 split triggers (cycle break, >30 files, etc.) apply to `cli` or `config`. Removes `pkg/cli/cli.go` (1 file) and `pkg/config/config*.go` (3 files) — files moved to `pkg/cli.go`, `pkg/config.go`, `pkg/config_test.go` with `package pkg`. Duplicate `pkg/config/config_suite_test.go` dropped (`pkg/pkg_suite_test.go` already covers the `pkg_test` suite). Import-only impact: `cli.NewApp` → `pkg.NewApp`, `config.Load` / `config.Config` → `pkg.Load` / `pkg.Config`. No external callers; factory + main updated.

## v0.7.0

- **feat: sample 200 `[req]` log lines.** `NewModelRouter` gains a `log.Sampler` parameter (factory passes `liblog.DefaultSamplerFactory.Sampler()` — `SamplerList{NewSampleTime(10s), NewSamplerGlogLevel(4)}`). Non-200 responses are always logged (errors are signal); 200s are logged at most once per 10s, OR unconditionally when `-v` ≥ 4 — so `curl /setloglevel/4` brings back per-request visibility for deep debug. Steady-state log becomes operator-readable under concurrent /model traffic.
- **feat: log unknown-path 404s.** New `NewNotFoundHandler` registered at `/` in the factory's mux. Catches anything not matched by `/v1/`, `/healthz`, `/readiness`, `/metrics`, `/setloglevel/`, or `/gc`. Logs at V(1) as `[404] METHOD path` so probes / typos (`/messages` without `/v1`) surface in the operator log instead of vanishing into stdlib's bare 404 default.
- **breaking: `handler.NewModelRouter` signature gains a `liblog.Sampler` parameter** (last positional). Same shape as PR #6's `defaultProviderName` add — `factory.CreateRouterFromConfig` already threads it; no YAML config-format change.

## v0.6.0

- **feat: structured per-request log line.** Replace the two-line `[route]` + `[req]` pair with a single structured line at glog V(1): `[req] POST /v1/messages model=m3 alias=MiniMax-M3-highspeed provider=minimax status=200 latency=842ms`. Fields cover incoming model, alias resolution (if any), provider name from the YAML config, HTTP status, and total wall-time latency rounded to ms. Alias-resolution + route-match detail demoted to V(2). Outer `NewLoggingHandler` middleware removed — admin endpoints (`/healthz`, `/readiness`, etc.) no longer log per request.
- **feat: runtime log-level toggle via `/setloglevel/<level>`.** Replace the noop stub with a real handler backed by `bborbe/log.LogLevelSetter`. `curl http://127.0.0.1:8788/setloglevel/3` bumps verbosity without restarting the launchd agent; auto-reverts to V(1) after 5 minutes so a forgotten bump can't leave the router in verbose mode indefinitely. Returns 400 on a non-integer level.
- **breaking: `handler.NewModelRouter` signature change.** New `defaultProviderName string` parameter (positional, after `routes`) so the fallback path appears in the structured log. `handler.ModelRoute` gains a `ProviderName` field. `factory.CreateRouterFromConfig` already threads these through — no YAML config-format change required.

## v0.5.1

- docs: add `docs/dark-factory-integration.md` — end-to-end recipe for routing dark-factory's YOLO containers through the local router. Covers the 4 required changes (router `0.0.0.0` bind, claude-yolo tinyproxy allowlist, `--add-host=host.docker.internal:host-gateway` for Linux portability, `~/.dark-factory/config.yaml` redirect), the platform matrix (Docker Desktop / OrbStack / Rancher Desktop auto-resolve `host.docker.internal`; raw Linux `dockerd` doesn't), verification curl/launchd procedure, and failure-mode table.

## v0.5.0

- feat: Add `aliases:` YAML block to router config for mapping short model names to full model strings, with collision validation and orphan-target warning
- feat: ModelRouter consults `aliases` map and rewrites the request body's `.model` field on a hit before glob-routing; upstream sees the resolved full model name; emits `[alias] <short> -> <resolved>` at glog V(1). Nil/empty aliases map is a no-op (backward compatible). Body rewrite preserves all other top-level fields. Returns 500 if JSON re-marshal fails mid-flight.
- README refreshed for v0.4.0 reality: drop "v1 skeleton state" language, correct config path `~/.dark-factory/...` → `~/.claude-code-router/...`, add Install step 2 (create config from example), add "Switching providers mid-session" section showing `/model` usage. Replaced lone "WICHTIG" with "IMPORTANT" (English consistency).
- launchd + systemd service docs now include the `-config-path` flag in `ProgramArguments` / `ExecStart` — without it the binary loads the default path (`~/.claude-code-router/config.yaml`), which is fine, but explicit-in-the-doc avoids the "where do I plug the config?" question.
- Service docs note the config file must exist before `launchctl bootstrap` / `systemctl --user enable --now` — agent crash-loops if config is missing.
- **Model aliases.** New optional `aliases:` block in `~/.claude-code-router/config.yaml` maps short names to full model identifiers (e.g. `qwen: qwen3.6:35b-a3b-coding-nvfp4`). Operator types `/model qwen`; the router rewrites the request body's `.model` field to the full name single-hop, before provider routing — the upstream always sees the full name. Validation: hard error on alias-key colliding with a provider name; glog warning when an alias target matches no provider glob. Configs without `aliases:` continue to load unchanged. See [docs/config.md#aliases](docs/config.md#aliases).

## v0.4.0

- **Multi-provider routing via YAML config.** Router now loads `~/.claude-code-router/config.yaml` (override with `--config-path`) and dispatches `/v1/*` requests by the body's `model` field. Each provider declares its upstream URL, optional `token:` (replaces Authorization with `Bearer <token>`; absent = forward client's OAuth bearer untouched), and a list of `filepath.Match` glob patterns. Unmatched models fall through to `router.default_provider`.
- New packages: `pkg/config` (YAML loader + validation), `pkg/handler/NewModelRouter` (body-parses `model` field, glob-matches, dispatches), `pkg/handler/NewAuthSwapTransport` (per-request Authorization swap, request cloned so caller's headers aren't mutated).
- `pkg/factory.CreateRouterFromConfig` wires per-provider proxies + the model-router; `factory.CreateServer` signature changed to `(listen, configPath)` and now returns `(run.Func, error)` to surface config-load failures.
- Sample config at `docs/config.example.yaml`; full schema reference in `docs/config.md`.
- Mid-session switching: `/model <name>` in Claude Code is all that's needed — no router restart.

## v0.3.0

- Mount Anthropic reverse proxy on `/v1/` — every Claude Code request (`/v1/messages`, `/v1/models`, etc.) now forwards verbatim to `https://api.anthropic.com`. The Authorization header (subscription OAuth bearer) passes through untouched; upstream errors surface as `502 Bad Gateway` with the error message. Task 3 will add model-name routing to other providers.
- Add `pkg/handler/NewAnthropicProxyHandler` (wraps `libhttp.NewProxy`) with 3 Ginkgo specs: POST forward + body preservation, Authorization header pass-through, 502 on upstream transport failure.

## v0.2.0

- Add `pkg/handler/NewLoggingHandler` middleware; wrap the router in it so every request emits `[req] METHOD path -> STATUS` at glog `V(1)`. Makes router activity visible during local testing (essential for diagnosing whether Claude Code reached the router when `/v1/messages` is still 404 in the skeleton state).

## v0.1.2

- `make run` now sets `-listen=127.0.0.1:8788 -logtostderr -v=2` so router activity is visible on stderr during local testing (previously ran with defaults and no log output).

## v0.1.1

- Add `docs/launchd-service.md` and `docs/systemd-user-service.md` — copy-paste install for macOS launchd and Linux systemd-user (mirrors the semantic-search docs pattern; no install.sh script to maintain).
- README rewritten with a 3-step Install (binary → service → `clauder`) and a dedicated `clauder` shell-function section explaining why it sets only `ANTHROPIC_BASE_URL` (subscription OAuth bearer would break under `ANTHROPIC_API_KEY`).

## v0.1.0

- Initial scaffold copied from `go-skeleton`, stripped to a local CLI tool shape (no k8s, no Kafka, no BoltKV, no Sentry, no Prometheus).
- Minimal `main.go` binds an HTTP listener on `127.0.0.1:8788` (configurable via `--listen`).
- `pkg/handler/healthz.go` returns `200 OK` on `/healthz`.
- `pkg/factory/factory.go` wires the router via `CreateRouter()`.
- BSD-2 license, GitHub Actions CI inherited from skeleton.
