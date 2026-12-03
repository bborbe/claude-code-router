// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Derived from github.com/router-for-me/CLIProxyAPI internal/auth/codex/oauth_server.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package codex

import (
	"context"
	"crypto/subtle"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"time"

	"github.com/bborbe/errors"
)

// loginTimeout bounds how long Login waits for the browser callback.
const loginTimeout = 5 * time.Minute

type callbackResult struct {
	code string
	err  error
}

// Login runs the ChatGPT PKCE browser login: it listens on CallbackAddr,
// prints (and tries to open) the authorize URL, waits for the redirect,
// exchanges the code and writes the credential to tokenPath.
func Login(ctx context.Context, client OAuthClient, tokenPath string, out io.Writer) error {
	pkce, err := GeneratePKCECodes(ctx)
	if err != nil {
		return err
	}
	state, err := randomID(ctx)
	if err != nil {
		return err
	}
	results := make(chan callbackResult, 1)

	listener, err := net.Listen("tcp", CallbackAddr)
	if err != nil {
		return errors.Wrapf(ctx, err, "listen on %s for the OAuth callback", CallbackAddr)
	}
	mux := http.NewServeMux()
	mux.Handle("/auth/callback", newCallbackHandler(ctx, state, results))
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	authURL := BuildAuthURL(state, pkce)
	_, _ = fmt.Fprintf(out, "Open this URL to sign in to ChatGPT:\n\n%s\n\n", authURL)
	openBrowser(ctx, authURL)

	var res callbackResult
	select {
	case res = <-results:
	case <-time.After(loginTimeout):
		return errors.New(ctx, "timed out waiting for the OAuth callback")
	case <-ctx.Done():
		return ctx.Err()
	}
	if res.err != nil {
		return res.err
	}
	ts, err := client.ExchangeCode(ctx, res.code, pkce)
	if err != nil {
		return errors.Wrapf(ctx, err, "exchange authorization code")
	}
	if err := WriteTokenFile(ctx, tokenPath, ts); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Codex credential written to %s (account %s, plan %s)\n",
		tokenPath, ts.Email, ts.PlanType)
	return nil
}

func openBrowser(ctx context.Context, target string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", target)
	case "linux":
		cmd = exec.CommandContext(ctx, "xdg-open", target)
	default:
		return
	}
	_ = cmd.Start()
}

// newCallbackHandler answers the OAuth redirect. A request whose state does
// not match is answered 400 and ignored, so a stray or forged hit cannot
// abort the login; every other outcome is delivered on results once.
func newCallbackHandler(
	ctx context.Context,
	state string,
	results chan<- callbackResult,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "<p>Invalid state; still waiting for the login.</p>")
			return
		}
		var res callbackResult
		switch {
		case q.Get("error") != "":
			res.err = errors.Errorf(ctx, "authorization failed: %s %s",
				q.Get("error"), q.Get("error_description"))
		case q.Get("code") == "":
			res.err = errors.New(ctx, "authorization failed: no code in callback")
		default:
			res.code = q.Get("code")
		}
		if res.err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "<p>Codex login failed. Check the terminal.</p>")
		} else {
			_, _ = io.WriteString(w, "<p>Codex login complete. You can close this tab.</p>")
		}
		select {
		case results <- res:
		default:
		}
	})
}
