# Run claude-code-router as a Linux systemd user service

Use this setup when you want `claude-code-router` running continuously in the background so every Claude Code session can route through it via the `clauder` shell function.

## Why use a user service?

`claude-code-router` is a long-running HTTP listener. A systemd user unit gives you:

- automatic startup after login
- automatic restart on failure
- one shared router across all Claude Code sessions
- logs via `journalctl`

## 1. Install the binary

With [Homebrew on Linux](https://docs.brew.sh/Homebrew-on-Linux):

```bash
brew install --cask bborbe/tap/claude-code-router
```

The binary is then `/home/linuxbrew/.linuxbrew/bin/claude-code-router`; use that path in `ExecStart` below.

Without Homebrew, download the latest release archive, verify its checksum and install the binary to `~/.local/bin`:

```bash
arch=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
archive="claude-code-router_linux_${arch}.tar.gz"
url=https://github.com/bborbe/claude-code-router/releases/latest/download
cd "$(mktemp -d)"
curl -fsSLO "$url/$archive"
curl -fsSLO "$url/checksums.txt"
grep " $archive\$" checksums.txt | sha256sum -c - &&
  tar -xzf "$archive" claude-code-router &&
  install -D -m 755 claude-code-router ~/.local/bin/claude-code-router
~/.local/bin/claude-code-router -version
```

To build from source instead, run `make install` in a checkout. It needs Go and Node.js and installs to `$(go env GOPATH)/bin`; adjust `ExecStart` below to match.

## 2. Configure, enable and start

The config file must exist before the service starts:

```bash
mkdir -p ~/.config/claude-code-router ~/.config/systemd/user
curl -fsSL -o ~/.config/claude-code-router/config.yaml \
  https://raw.githubusercontent.com/bborbe/claude-code-router/master/docs/config.example.yaml
chmod 600 ~/.config/claude-code-router/config.yaml
```

Edit it and add your provider tokens (see [docs/config.md](config.md)). A token can also stay out of the file: write `token: "${NAME}"` and start the router from a small wrapper script that exports `NAME` from your password manager.

Create `~/.config/systemd/user/claude-code-router.service`:

```ini
[Unit]
Description=Claude Code Router

[Service]
ExecStart=%h/.local/bin/claude-code-router -listen 127.0.0.1:8788 -config-path %h/.config/claude-code-router/config.yaml -logtostderr -v=2
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
```

`%h` expands to your home directory.

Start it now and on every login:

```bash
systemctl --user daemon-reload
systemctl --user enable --now claude-code-router.service
```

A user service stops when you log out and does not start at boot until you log in. To keep it running without a login, enable lingering:

```bash
sudo loginctl enable-linger "$USER"
```

## 3. Manage the service

Stop:

```bash
systemctl --user stop claude-code-router.service
```

Restart:

```bash
systemctl --user restart claude-code-router.service
```

Reload config without restart (SIGHUP):

```bash
systemctl --user kill -s HUP claude-code-router.service
```

Edits to `~/.config/claude-code-router/config.yaml` (provider/alias/token changes) are picked up by sending SIGHUP — the router re-reads, validates, and atomically swaps the active config without dropping in-flight requests. The process keeps its PID. On success the log shows `config reloaded old_providers=N new_providers=M`; a malformed config is rejected and the old config stays active. Use `systemctl --user restart` only for binary upgrades or `--listen` address changes (those aren't hot-reloadable).

Disable (prevent start on login):

```bash
systemctl --user disable claude-code-router.service
```

Status:

```bash
systemctl --user status claude-code-router.service
```

## 4. Verify the service is running

Check unit state:

```bash
systemctl --user is-active claude-code-router.service
```

Check the process:

```bash
ps -ef | grep claude-code-router | grep -v grep
```

Check the HTTP endpoint:

```bash
curl http://127.0.0.1:8788/healthz
```

Expected response: `OK` (HTTP 200).

Follow logs:

```bash
journalctl --user -u claude-code-router.service -f
```

## 5. Set up `clauder` to route Claude Code through the router

Append the `clauder` shell function to your shell rc — see [the `clauder` section in README](../README.md#clauder-shell-function).

## 6. Upgrade flow

Run `brew upgrade --cask claude-code-router`, or repeat the download from step 1. Then restart:

```bash
systemctl --user restart claude-code-router.service
```

## Troubleshooting

### Unit fails to start (`systemctl --user status` shows `failed`)

Check logs:

```bash
journalctl --user -u claude-code-router.service -n 50
```

Common causes:

- wrong `ExecStart` path (use the absolute path from `command -v claude-code-router`)
- port 8788 already in use (`ss -ltnp | grep 8788`)

### Service dies when I log out

Enable lingering so user units keep running:

```bash
sudo loginctl enable-linger "$USER"
```

### Port 8788 already in use

Identify the owner:

```bash
ss -ltnp | grep 8788
```

Either stop the other process, or change the port in the unit file, reload, restart, and update the `clauder` function in your shell rc to match:

```bash
systemctl --user daemon-reload
systemctl --user restart claude-code-router.service
```

### `clauder: command not found`

The shell function isn't loaded. Either open a new terminal or `source ~/.bashrc` (or `~/.zshrc`). Confirm it's installed: `grep clauder ~/.bashrc ~/.zshrc 2>/dev/null`.

### Claude Code gets 401/403 when running `clauder`

You probably have `ANTHROPIC_API_KEY` set in your shell — that overrides the subscription OAuth bearer and breaks auth. Unset it (`unset ANTHROPIC_API_KEY`) and reopen the shell. `clauder` deliberately sets only `ANTHROPIC_BASE_URL`.

## Related

- [README](../README.md) — overview + `clauder` shell function
- [launchd-service.md](launchd-service.md) — macOS equivalent
- `claude-code-router --help` — CLI flags
