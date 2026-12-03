// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Derived from github.com/router-for-me/CLIProxyAPI internal/auth/codex/token.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"
	"github.com/golang/glog"
)

// TokenStorage is the on-disk Codex credential. The JSON field names match
// CLIProxyAPI's CodexTokenStorage, so a ~/.cli-proxy-api/codex-*.json file
// written by `cli-proxy-api --codex-login` is read as-is.
type TokenStorage struct {
	IDToken      string `json:"id_token"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	AccountID    string `json:"account_id"`
	LastRefresh  string `json:"last_refresh"`
	Email        string `json:"email"`
	Type         string `json:"type"`
	Expire       string `json:"expired"`
	PlanType     string `json:"plan_type,omitempty"`
}

// ReadTokenFile reads a Codex credential file.
func ReadTokenFile(ctx context.Context, path string) (*TokenStorage, error) {
	data, err := os.ReadFile(path) //nolint:gosec // operator-configured path
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "read codex token file %q", path)
	}
	var ts TokenStorage
	if err := json.Unmarshal(data, &ts); err != nil {
		return nil, errors.Wrapf(ctx, err, "parse codex token file %q", path)
	}
	return &ts, nil
}

// WriteTokenFile writes ts to path atomically with mode 0600. Keys already
// present in an existing file that TokenStorage does not model (CLIProxyAPI
// bookkeeping such as `siwc`, `use_siwc`) are preserved.
func WriteTokenFile(ctx context.Context, path string, ts *TokenStorage) error {
	merged := map[string]any{}
	if existing, err := os.ReadFile(path); err == nil { //nolint:gosec // operator-configured path
		_ = json.Unmarshal(existing, &merged)
	}
	own, err := json.Marshal(ts) //nolint:gosec // persisting the credential is the purpose
	if err != nil {
		return errors.Wrapf(ctx, err, "marshal codex token")
	}
	var ownMap map[string]any
	if err := json.Unmarshal(own, &ownMap); err != nil {
		return errors.Wrapf(ctx, err, "unmarshal codex token")
	}
	for k, v := range ownMap {
		merged[k] = v
	}
	out, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return errors.Wrapf(ctx, err, "marshal codex token file")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errors.Wrapf(ctx, err, "create dir %q", dir)
	}
	tmp, err := os.CreateTemp(dir, ".codex-token-*")
	if err != nil {
		return errors.Wrapf(ctx, err, "create temp token file")
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(out); err != nil {
		_ = tmp.Close()
		return errors.Wrapf(ctx, err, "write temp token file")
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return errors.Wrapf(ctx, err, "sync temp token file")
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return errors.Wrapf(ctx, err, "chmod temp token file")
	}
	if err := tmp.Close(); err != nil {
		return errors.Wrapf(ctx, err, "close temp token file")
	}
	if err := os.Rename(tmpName, path); err != nil {
		return errors.Wrapf(ctx, err, "rename token file into %q", path)
	}
	return nil
}

// Credentials is what an outbound Codex request needs.
type Credentials struct {
	AccessToken string
	AccountID   string
}

//counterfeiter:generate -o ../../mocks/codex-token-source.go --fake-name CodexTokenSource . TokenSource

// TokenSource yields valid Codex credentials, refreshing them when due.
type TokenSource interface {
	Credentials(ctx context.Context) (Credentials, error)
	// Invalidate drops the cached credential after the upstream rejected it
	// (401/403), so the next Credentials call re-reads the file and refreshes
	// unless the file already holds a different token.
	Invalidate()
}

// refreshSkew refreshes a token this long before its stated expiry so an
// in-flight request never carries a token that expires mid-call.
const refreshSkew = 5 * time.Minute

// refreshTimeout bounds one token refresh. The refresh runs detached from
// the triggering request's cancellation, since every waiter shares it.
const refreshTimeout = 30 * time.Second

// NewFileTokenSource returns a TokenSource backed by the credential file at
// path. The file is re-read on every refresh decision, so a token renewed
// by another process (cli-proxy-api, a fresh codex-login) is picked up.
func NewFileTokenSource(
	path string,
	client OAuthClient,
	now libtime.CurrentDateTimeGetter,
) TokenSource {
	return &fileTokenSource{path: path, client: client, now: now}
}

var (
	sharedSourcesMu sync.Mutex
	sharedSources   = map[string]TokenSource{}
)

// SharedFileTokenSource returns the process-wide TokenSource for path,
// creating it on first use. Every provider and every config reload that
// names the same credential file shares one source, so refreshes of the
// rotating refresh token are serialized. client and now are used only when
// the source is created.
func SharedFileTokenSource(
	path string,
	client OAuthClient,
	now libtime.CurrentDateTimeGetter,
) TokenSource {
	key := filepath.Clean(path)
	sharedSourcesMu.Lock()
	defer sharedSourcesMu.Unlock()
	if src, ok := sharedSources[key]; ok {
		return src
	}
	src := NewFileTokenSource(key, client, now)
	sharedSources[key] = src
	return src
}

type fileTokenSource struct {
	path   string
	client OAuthClient
	now    libtime.CurrentDateTimeGetter

	mu          sync.Mutex
	cached      *TokenStorage
	invalidated string // access token the upstream rejected, "" when none
}

func (f *fileTokenSource) Invalidate() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cached != nil {
		f.invalidated = f.cached.AccessToken
	}
	f.cached = nil
}

func (f *fileTokenSource) Credentials(ctx context.Context) (Credentials, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cached == nil || f.due(f.cached) {
		// Re-read under the lock: another process (or an earlier waiter)
		// may already have renewed the file, in which case no refresh runs.
		ts, err := ReadTokenFile(ctx, f.path)
		if err != nil {
			return Credentials{}, err
		}
		f.cached = ts
	}
	if f.due(f.cached) || (f.invalidated != "" && f.cached.AccessToken == f.invalidated) {
		fresh, err := f.refresh(ctx, f.cached)
		if err != nil {
			return Credentials{}, err
		}
		f.cached = fresh
	}
	f.invalidated = ""
	return Credentials{AccessToken: f.cached.AccessToken, AccountID: f.cached.AccountID}, nil
}

// refresh trades current's refresh token for a new token set and persists
// it. A persist failure is logged, not returned: the old refresh token is
// already rotated out, so dropping the fresh set would lose the credential.
func (f *fileTokenSource) refresh(
	ctx context.Context,
	current *TokenStorage,
) (*TokenStorage, error) {
	if strings.TrimSpace(current.RefreshToken) == "" {
		return nil, errors.Errorf(
			ctx, "codex token in %q expired and has no refresh_token; run codex-login", f.path,
		)
	}
	glog.V(1).Infof("[codex] refreshing access token from %s", f.path)
	refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
	defer cancel()
	fresh, err := f.client.Refresh(refreshCtx, current.RefreshToken)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "refresh codex token")
	}
	if fresh.AccountID == "" {
		fresh.AccountID = current.AccountID
	}
	if fresh.Email == "" {
		fresh.Email = current.Email
	}
	if err := WriteTokenFile(refreshCtx, f.path, fresh); err != nil {
		glog.Warningf("[codex] persist refreshed token to %s failed: %v", f.path, err)
	}
	return fresh, nil
}

// due reports whether ts is expired or within refreshSkew of expiry. An
// unparseable or missing expiry counts as due.
func (f *fileTokenSource) due(ts *TokenStorage) bool {
	exp, err := time.Parse(time.RFC3339, strings.TrimSpace(ts.Expire))
	if err != nil {
		return true
	}
	return !f.now.Now().Time().Add(refreshSkew).Before(exp)
}
