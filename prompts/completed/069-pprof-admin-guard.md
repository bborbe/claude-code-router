---
status: completed
summary: 'Mounted the five net/http/pprof endpoints in pkg/factory behind NewAdminLoopbackGuard, added wiring tests for loopback vs remote access, and documented the change under a new ## Unreleased heading'
execution_id: ccr-gated-exec-069-pprof-admin-guard
dark-factory-version: v0.201.1
created: "2026-12-08T16:03:53Z"
queued: "2026-12-08T16:03:53Z"
started: "2026-12-08T16:06:07Z"
completed: "2026-12-08T16:13:33Z"
---

# Mount the profiling endpoints behind the admin loopback guard

<summary>
- The router serves the profiling endpoints, gated by the same loopback guard the other admin routes already use
- A loopback caller gets the profile; every other caller is refused before the handler runs
- The endpoints are reachable only from the host, matching how the other state-changing admin routes behave
- A test asserts the loopback path is served and the remote path is refused
- No existing route, handler or behaviour changes
</summary>

<objective>
`claude-code-router` is the one service in this set that already gates its admin surface — `/gc`, `/setloglevel/`, `/enabletrace` and `/disabletrace` all sit behind `NewAdminLoopbackGuard` — but it has no profiling endpoint at all, so a CPU or memory problem in the router cannot be diagnosed without a rebuild. Mounting the standard `net/http/pprof` handlers behind that same existing guard gives it the profile surface with no new gate to reason about, and no widening of what a remote caller can reach.
</objective>

<context>
Read `README.md` for the project's conventions (check for a `CLAUDE.md` first and follow it if present).

Read these files before writing anything:
- `pkg/factory/factory.go` — `buildMux` (around line 847) and the `NewAdminLoopbackGuard` registrations that follow it (around lines 870-897). Those are the exact shape to copy.
- `pkg/handler/admin_loopback_guard.go` — `NewAdminLoopbackGuard(next http.Handler, isLoopback func(string) bool)`, and `pkg/handler/loopback.go` — `IsLoopbackRemoteAddr`.
- `pkg/handler/admin_loopback_guard_test.go` — the existing test style for the guard.
- `docs/dod.md` — the Definition of Done this prompt is judged against.

This router is a stdlib `*http.ServeMux`, not gorilla, so `bborbe/http`'s `RegisterPprofIfLoopbackRequest` does not fit — that is a deliberate Non-Goal in that library. Register `net/http/pprof`'s handlers directly here.
</context>

<requirements>
1. In `pkg/factory/factory.go`, inside `buildMux`, register the five standard profiling endpoints on the mux, each wrapped in `handler.NewAdminLoopbackGuard` with `handler.IsLoopbackRemoteAddr` — the same guard and the same function the neighbouring admin routes use. The five are `/debug/pprof/`, `/debug/pprof/cmdline`, `/debug/pprof/profile`, `/debug/pprof/symbol` and `/debug/pprof/trace`, mapping to `pprof.Index`, `pprof.Cmdline`, `pprof.Profile`, `pprof.Symbol` and `pprof.Trace` from `net/http/pprof`.

2. Factor the five registrations into a named function in `pkg/factory/factory.go`, for example `registerPprof(mux *http.ServeMux)`, and call it from `buildMux` beside the other admin routes. The guard wraps **each** endpoint, not just the index — a guard applied to the index alone leaves `/debug/pprof/cmdline` open, and that endpoint publishes the process's argv.

3. Add a test in `pkg/factory/` (follow the style of the existing `buildMux` tests, if any, otherwise `pkg/handler/admin_loopback_guard_test.go`) that builds the mux through the production path and asserts:
   - `GET /debug/pprof/` with `RemoteAddr` `127.0.0.1:1234` is **not** refused (a `200`-class response);
   - the same request with `RemoteAddr` `203.0.113.5:1234` is refused;
   - `GET /debug/pprof/cmdline` with a remote `RemoteAddr` is refused too — this is the assertion that catches a guard applied only to the index.
   Set `RemoteAddr` explicitly on every case; `httptest.NewRequest` defaults it to `192.0.2.1:1234`, which is not loopback.

4. Add a `- feat:` bullet under the `## Unreleased` heading in `CHANGELOG.md`; create the heading only if absent, never a second one. Assert with `grep -c '^## Unreleased$' CHANGELOG.md` that the count is `1`.

5. Run `make precommit` and confirm it passes; walk each numbered requirement against the change.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do not change any existing route, handler or behaviour.
- Existing tests must still pass unchanged.
- All paths are repo-relative; no absolute or home-relative paths.
- Do not add a `//nolint` without an explanation on the same line.
- Do not run `go mod vendor`.
</constraints>

<verification>
Run `make precommit` — must pass.
</verification>
