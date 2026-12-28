# claude-code-router

[![Go Reference](https://pkg.go.dev/badge/github.com/bborbe/claude-code-router.svg)](https://pkg.go.dev/github.com/bborbe/claude-code-router)
[![CI](https://github.com/bborbe/claude-code-router/actions/workflows/ci.yml/badge.svg)](https://github.com/bborbe/claude-code-router/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/bborbe/claude-code-router)](https://goreportcard.com/report/github.com/bborbe/claude-code-router)
[![Ask DeepWiki](https://deepwiki.com/badge.svg)](https://deepwiki.com/bborbe/claude-code-router)

Local HTTP router for Claude Code. Forwards `/v1/*` requests to one of several LLM providers (Anthropic subscription, MiniMax, local Ollama, …) based on the request's `model` field, using a declarative YAML config. Switch backends mid-session with `/model <name>` — no router or session restart.

## Install

1. Install the binary onto your `PATH`.

   With Homebrew, on macOS and Linux:

   ```bash
   brew install --cask bborbe/tap/claude-code-router
   ```

   Linux without Homebrew, from the release archive (the commands are in [docs/systemd-user-service.md](docs/systemd-user-service.md#1-install-the-binary)). Archives for `linux` and `darwin`, each `amd64` and `arm64`, are on the [releases page](https://github.com/bborbe/claude-code-router/releases/latest).

   From source (needs Go and Node.js):

   ```bash
   make install
   ```

   Drops `claude-code-router` into `$(go env GOPATH)/bin/`. Do not use a plain `go install`: it skips the frontend build, so the `/slots` page answers 503.

2. Create the config at `~/.config/claude-code-router/config.yaml` (XDG; falls back to the legacy `~/.claude-code-router/config.yaml` if that's the only one present):

   ```bash
   mkdir -p ~/.config/claude-code-router
   curl -fsSL -o ~/.config/claude-code-router/config.yaml \
     https://raw.githubusercontent.com/bborbe/claude-code-router/master/docs/config.example.yaml
   chmod 600 ~/.config/claude-code-router/config.yaml
   # then edit the file, paste real provider tokens
   ```

   The example config in full:

   ```yaml
   router:
     default_provider: anthropic-subscription

   # allowedApiKeys:            # optional; uncomment + list caller keys to require x-api-key auth on /v1/*
   #   - "<CALLER_API_KEY>"     # and to route those callers to a provider (see docs/config.md ## Routing by API key)

   providers:
     anthropic-subscription:
       upstream: https://api.anthropic.com
       # no token: → router forwards client's Authorization header
       #   (Claude Code's subscription OAuth bearer passes through untouched)
       models:
         - "claude-opus-*"
         - "claude-sonnet-*"
         - "claude-haiku-*"
         - "opus"
         - "sonnet"
         - "haiku"

     minimax:
       upstream: https://api.minimax.io/anthropic
       token: "<YOUR_MINIMAX_API_KEY>"
       models:
         - "MiniMax-*"

     ollama-local:
       upstream: http://localhost:11434
       token: "ollama"
       models:
         - "qwen*"
       # Lift misplaced system messages for models whose chat template
       # rejects them (qwen3.8 does; qwen3.6 does not). See docs/config.md.
       requiresLeadingSystem:
         - "qwen3.8*"

   # Short names that resolve to full model identifiers before routing.
   # Upstream always sees the resolved full name. Single-hop, case-sensitive.
   aliases:
     qwen: qwen3.6:35b-a3b-coding-nvfp4
     minimax: MiniMax-M3-highspeed
     opus: claude-opus-4-7
   ```

   Full schema reference: [docs/config.md](docs/config.md). Add more providers (or remove the ones you don't use) by following the same block shape.

   Optional per-provider knobs tune admission and pacing without any code change: `maxConcurrentRequests` / `maxConcurrentWaitSeconds` cap concurrency, `throttle429Threshold` / `throttleMaxDelaySeconds` pace a provider whose upstream is under a 429 wall, `coldPrefillBudgetTokens` / `coldSessionWindowSeconds` / `newSessionRatePerMinute` admit new sessions only while the backend's cold-prefill ceiling allows it, and `ttftBackpressureThresholdSeconds` / `breakerFailureThreshold` shrink that cold-prefill budget as measured prefill latency rises and open the provider after a run of upstream 5xx — see [docs/config.md](docs/config.md) for each block; a value may also be written `token: "${NAME}"` and resolved from the process environment at load and at every reload, so a secret can stay out of the file entirely (see [docs/config.md](docs/config.md#environment-variable-expansion)).

   **Config edits are hot-reloadable** — after editing `config.yaml`, send SIGHUP to the running router to pick up the change without a process restart (in-flight requests are preserved):

   ```bash
   kill -HUP $(pgrep claude-code-router)
   # log shows: config reloaded old_providers=N new_providers=M
   ```

   A malformed config is rejected and the old config stays active. See [docs/config.md](docs/config.md#reload) for the full reload + failure behavior. A full restart is only needed for binary upgrades or `--listen` address changes. On macOS, edit the plist, then `launchctl bootout gui/$(id -u)/de.bborbe.claude-code-router` followed by `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/de.bborbe.claude-code-router.plist` — `launchctl kickstart -k` keeps the cached args and will not reload the plist. On Linux, `systemctl --user restart` re-reads the unit file and is fine as-is.

3. Run it continuously in the background — pick your platform:

   - macOS: [docs/launchd-service.md](docs/launchd-service.md)
   - Linux: [docs/systemd-user-service.md](docs/systemd-user-service.md)

4. Add the `clauder` shell function (below) so your Claude Code sessions can route through it.

## `clauder` shell function

`clauder` is a one-line wrapper that points Claude Code at the local router for a single invocation. The choice stays per-session: `claude` still talks directly to Anthropic, `clauder` goes through the router.

Append to `~/.zshrc` (or `~/.bashrc` on Linux):

```bash
# Routes Claude Code through claude-code-router on 127.0.0.1:8788.
# IMPORTANT: do NOT set ANTHROPIC_API_KEY — that overrides the subscription
# OAuth bearer and breaks auth. clauder sets only ANTHROPIC_BASE_URL.
clauder() {
  ANTHROPIC_BASE_URL="http://127.0.0.1:8788" claude "$@"
}
```

Reload the shell (`source ~/.zshrc`) and use `clauder` whenever you want the router in the loop:

```bash
clauder                 # interactive Claude Code session via the router
clauder --resume        # resume previous session via the router
clauder -p "summarize"  # one-shot prompt via the router
claude                  # direct to Anthropic, router not involved
```

## Switching providers mid-session

The router decides per-request. Inside any `clauder` Claude Code session:

```
> /model claude-opus-4-8        # next request → anthropic-subscription
> /model MiniMax-M3-highspeed   # next request → minimax
> /model qwen3.6:35b            # next request → ollama-local
```

The matching is glob-based (`claude-*`, `MiniMax-*`, etc.) — patterns are declared per provider in the YAML. Unmatched model names fall through to `default_provider`.

## Live slot-load page

The router serves a live slot-load dashboard at `/` (JSON at `GET /api/slots`) showing per-provider dispatched/limit, queued, queue-wait p95, 5-minute 429s, output tok/s and a load verdict. Providers with more than one upstream pool member also show one sub-row per target with its member index, eligibility label (`day`/`night`/`weekend`/`weekday`), dispatched/limit, queued and output tok/s; single-target providers stay one row. Labels never expose upstream URLs or tokens.

## Integrations

- [Dark-factory ↔ claude-code-router](docs/dark-factory-integration.md) — route YOLO container prompts through the host router for unified token storage + observability

## Develop

```bash
make precommit   # gofmt, lint, vet, test, vulncheck, gosec, osv-scanner, trivy
make run         # run locally on 127.0.0.1:8788 with -logtostderr -v=2
```

## Build

Two arms share one `make build`:

- **Local (default).** `make build` builds `docker.io/bborbe/claude-code-router:<version>` on the local Docker daemon. It still requires `HEAD` to be at the built tag.
- **Cluster.** `make build BUILD_TARGET=sun REF=<full 40-char sha> VERSION=<tag>` renders `hack/build-job.yaml` and runs it as a Kubernetes Job in that cluster, pushing `docker.io/bborbe/claude-code-router:<tag>` to Docker Hub. `BUILD_TARGET` names a kubectl context or one of the aliases `sun`, `nukedev`, `nukeprod`. Provision the `build` namespace and the `buildkit-push` secret first with `hack/build-cluster-bootstrap.sh <context>`.

`make upload` and `make clean` are no-ops on the cluster arm: the cluster pushes the image and keeps no local copy.

## License

BSD-2. See [LICENSE](LICENSE).
