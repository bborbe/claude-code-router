# Run claude-code-router as a macOS launchd service

Use this setup when you want `claude-code-router` running continuously in the background so every Claude Code session can route through it via the `clauder` shell function.

## Why use a launchd service?

`claude-code-router` is a long-running HTTP listener. A launchd user agent gives you:

- automatic startup after login
- automatic restart if the process exits
- one shared router across all Claude Code sessions
- easy log inspection

## Prerequisites

Install the binary onto your `PATH`:

```bash
cd ~/Documents/workspaces/claude-code-router
make install
```

This runs `go install` and drops the binary in `$(go env GOPATH)/bin/claude-code-router` (usually `~/go/bin/claude-code-router`).

Verify and note the path:

```bash
command -v claude-code-router
```

## 1. Create the launch agent

Create `~/Library/LaunchAgents/de.bborbe.claude-code-router.plist`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>de.bborbe.claude-code-router</string>
    <key>ProgramArguments</key>
    <array>
        <string>/Users/YOUR_USER/go/bin/claude-code-router</string>
        <string>-listen</string>
        <string>127.0.0.1:8788</string>
        <string>-config-path</string>
        <string>/Users/YOUR_USER/.claude-code-router/config.yaml</string>
        <string>-logtostderr</string>
        <string>-v</string>
        <string>1</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>StandardOutPath</key>
    <string>/Users/YOUR_USER/Library/Logs/claude-code-router/router.log</string>
    <key>StandardErrorPath</key>
    <string>/Users/YOUR_USER/Library/Logs/claude-code-router/router.log</string>
    <key>Umask</key>
    <integer>63</integer>
</dict>
</plist>
```

Create the log directory before bootstrapping — launchd does not create it:

```bash
mkdir -m 0700 -p ~/Library/Logs/claude-code-router
```

**Important:**

- Logs go to `~/Library/Logs/`, the macOS location for per-user logs. Never `/tmp`: it is cleared at boot, so the log of a crash is gone exactly when you need it.
- Both keys point at **one** file. The router runs with `-logtostderr` and writes nothing to stdout, so a separate stdout file would stay empty forever.
- `Umask` `63` (octal `077`) makes launchd create `router.log` as `0600`. The log contains request and response bodies — it must not be world-readable. `Umask` only applies when launchd *creates* the file, so an existing file keeps its old mode; delete it before the reload.
- Upgrading from the old `/tmp/claude-code-router.log` setup: after the reload, delete that file (`rm /tmp/claude-code-router.log`). It is world-readable and holds request bodies.

- Replace the binary path with the output of `command -v claude-code-router`.
- Replace `/Users/YOUR_USER/.claude-code-router/config.yaml` with your actual home path — `launchd does NOT expand ~`, so absolute paths everywhere.
- The config file MUST exist before bootstrapping the service — copy [`docs/config.example.yaml`](../docs/config.example.yaml) and paste real provider tokens (see [docs/config.md](config.md)).

Load and start the service:

```bash
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/de.bborbe.claude-code-router.plist
```

## 2. Manage the service

Stop:

```bash
launchctl bootout gui/$(id -u)/de.bborbe.claude-code-router
```

Restart (after upgrading the binary):

```bash
launchctl kickstart -k gui/$(id -u)/de.bborbe.claude-code-router
```

Reload (after changing the plist). `kickstart -k` restarts the process but keeps launchd's cached job definition, so plist edits — log paths, `Umask`, arguments — only take effect after a `bootout` + `bootstrap`. Wait for the bootout to finish before bootstrapping: running `bootstrap` immediately can fail with `Bootstrap failed: 5: Input/output error`, which leaves the service **unloaded** and the router down.

```bash
launchctl bootout gui/$(id -u)/de.bborbe.claude-code-router
while launchctl print gui/$(id -u)/de.bborbe.claude-code-router >/dev/null 2>&1; do sleep 1; done
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/de.bborbe.claude-code-router.plist
```

## 3. Verify the service is running

Check launchd state:

```bash
launchctl print gui/$(id -u)/de.bborbe.claude-code-router | grep -E '^\s+state'
```

A running service shows `state = running`.

Check the process:

```bash
ps -ef | grep claude-code-router | grep -v grep
```

Check the HTTP endpoint:

```bash
curl http://127.0.0.1:8788/healthz
```

Expected response: `OK` (HTTP 200).

Tail logs (`-F`, not `-f`: it follows `router.log` across a rotation instead of staying on the renamed file):

```bash
tail -F ~/Library/Logs/claude-code-router/router.log
```

## 3a. Rotate the log

launchd never rotates `StandardErrorPath`. Use the system `newsyslog`, which already runs hourly via `com.apple.newsyslog`. macOS `newsyslog` rotates by **renaming** (no copy-truncate), and the router keeps writing to the renamed file until it reopens — so the rotation must also restart the router. Signal `15` (SIGTERM) does that: the process exits and `KeepAlive` starts a fresh one, which opens a new `router.log`. Each rotation drops the requests in flight at that moment.

`newsyslog` needs the router's pid in a file. The §1 plist runs the binary directly, which writes no pidfile, so rotation needs a small launcher script in front of it. Create `~/.local/bin/claude-code-router.sh` (`$$` survives the `exec`, so the pidfile holds the router's own pid):

```bash
#!/bin/bash
set -euo pipefail
echo $$ > "$HOME/Library/Logs/claude-code-router/router.pid"
exec /Users/YOUR_USER/go/bin/claude-code-router "$@"
```

```bash
chmod 0755 ~/.local/bin/claude-code-router.sh
```

Then point the plist at the script: replace the first `ProgramArguments` entry (`/Users/YOUR_USER/go/bin/claude-code-router`) with `/Users/YOUR_USER/.local/bin/claude-code-router.sh`, keep the other arguments, and apply it with the bootout + bootstrap reload from §2. Confirm the pidfile matches the running process:

```bash
cat ~/Library/Logs/claude-code-router/router.pid
launchctl print gui/$(id -u)/de.bborbe.claude-code-router | grep -E '^\s+pid ='
```

Install the rotation rule (needs root) — rotate at 10 MB, keep 5, gzip:

```bash
echo '/Users/YOUR_USER/Library/Logs/claude-code-router/router.log YOUR_USER:staff 0600 5 10240 * Z /Users/YOUR_USER/Library/Logs/claude-code-router/router.pid 15' \
  | sudo tee /etc/newsyslog.d/claude-code-router.conf
```

Verify the default run picks it up (dry run, no `-f`):

```bash
sudo newsyslog -n -v | grep claude-code-router
# .../router.log <5Z>: size (Kb): 4 [10240] --> skipping
```

Do not switch to glog's own `-log_dir` rotation instead: glog never deletes rotated files, so the total size stays unbounded.

## 4. Set up `clauder` to route Claude Code through the router

Append the `clauder` shell function to your shell rc — see [the `clauder` section in README](../README.md#clauder-shell-function).

## 5. Upgrade flow

```bash
cd ~/Documents/workspaces/claude-code-router
git pull
make install
launchctl kickstart -k gui/$(id -u)/de.bborbe.claude-code-router
```

### Reload config without restart

To pick up a config edit without restarting the process (in-flight requests are preserved), send SIGHUP:

```bash
kill -HUP $(pgrep claude-code-router)
```

The router logs `config reloaded old_providers=N new_providers=M` on success. A malformed config is rejected and the previous config stays active.

`launchctl kickstart -k` (above) is only for binary upgrades — it restarts with the cached args and will NOT reload the plist file.

For a `--listen` address change, edit the plist first, then apply it with `launchctl bootout gui/$(id -u)/de.bborbe.claude-code-router` followed by `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/de.bborbe.claude-code-router.plist` — the same bind-step procedure as [dark-factory-integration.md](dark-factory-integration.md) step 1.

## 6. Local hotfix flow (unpushed change → running router)

Use when you have a fix in a feature worktree that you want **running on this Mac right now**, before the PR-merge-release cycle completes. Same `make install` + `kickstart` as upgrade, but from the feature worktree, not master.

```bash
# 1. Build + install from the FEATURE worktree
cd ~/Documents/workspaces/claude-code-router-<feature>
make install

# 2. Confirm the binary actually updated (mtime should be seconds-fresh)
/usr/bin/stat -f "binary mtime: %Sm" "$(go env GOPATH)/bin/claude-code-router"

# 3. Restart launchd → new binary takes over
launchctl kickstart -k gui/$(id -u)/de.bborbe.claude-code-router

# 4. Verify the new process is listening
sleep 2 && lsof -nP -iTCP:8788 -sTCP:LISTEN
```

**Step 2 is not optional** — `make install` is silent on success; if `go install` fails (compile error, stale module cache) you've kickstarted the *old* binary back into place. The mtime check catches that.

The hotfix supersedes itself on the next upgrade (`git pull && make install` from master rebuilds whatever was merged), so there's nothing to "undo" — but in-flight requests at the moment of `kickstart -k` are killed without graceful drain. Avoid hotfixing during an active Claude Code session if you can wait.

**Rollback to a released tag:**

```bash
git -C ~/Documents/workspaces/claude-code-router checkout v0.12.0
make -C ~/Documents/workspaces/claude-code-router install
launchctl kickstart -k gui/$(id -u)/de.bborbe.claude-code-router
git -C ~/Documents/workspaces/claude-code-router checkout master   # return master to HEAD
```

## Troubleshooting

### Service keeps restarting (non-zero exit in `launchctl print`)

Check `~/Library/Logs/claude-code-router/router.log`. Common causes:

- wrong binary path in plist (use the absolute path from `command -v claude-code-router`)
- port 8788 already in use (`lsof -i :8788`)

### Plist loaded but `curl` returns "Connection refused"

The service may have crashed at startup. Inspect the log:

```bash
tail -n 50 ~/Library/Logs/claude-code-router/router.log
```

### Port 8788 already in use

Identify the owner:

```bash
lsof -i :8788
```

Either stop the other process, or change the port in the plist (`<string>127.0.0.1:8789</string>`) and update the `clauder` function in your shell rc to match (`http://127.0.0.1:8789`).

### `clauder: command not found`

The shell function isn't loaded. Either open a new terminal or `source ~/.zshrc` (or `~/.bashrc`). Confirm it's installed: `grep clauder ~/.zshrc ~/.bashrc 2>/dev/null`.

### Claude Code reports `Request too large (max 32MB)` mid-session

Claude Code surfaces *any* upstream 413 with this client-side wording referencing the Anthropic ceiling — but the cap that fired might be the router's, not Anthropic's. Check the router log for the actual limit:

```bash
grep "request body too large" ~/Library/Logs/claude-code-router/router.log | tail -5
```

A line like `limit=33554432 bytes` (32 MB) means you genuinely hit the Anthropic ceiling — split the session. Any smaller `limit=` value means the router's `MaxRequestBodyBytes` constant is tighter than the API; either bump it in `pkg/handler/model-router.go` and ship a release, or hotfix locally per §6.

### Claude Code gets 401/403 when running `clauder`

You probably have `ANTHROPIC_API_KEY` set in your shell — that overrides the subscription OAuth bearer and breaks auth. Unset it (`unset ANTHROPIC_API_KEY`) and reopen the shell. `clauder` deliberately sets only `ANTHROPIC_BASE_URL`.

## Migrating from the retired `ROUTER_AUTH_KEY`

The spec-009 `ROUTER_AUTH_KEY` env-var auth is removed. The launchd wrapper `~/.local/bin/claude-code-router.sh` must stop injecting `ROUTER_AUTH_KEY` from TeamVault — keys now live in the config's `allowedApiKeys`, read at load time like the provider tokens (no env var replaces it). A wrapper that still injects `ROUTER_AUTH_KEY` makes the router refuse to start (fail-closed). See [config.md § Routing by API key](config.md#routing-by-api-key) and its Migrating from 009 note for the full procedure.

## Related

- [README](../README.md) — overview + `clauder` shell function
- [systemd-user-service.md](systemd-user-service.md) — Linux equivalent
- `claude-code-router --help` — CLI flags
