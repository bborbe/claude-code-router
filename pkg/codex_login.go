// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkg

import (
	"context"
	"flag"
	"io"
	"net/http"
	"path/filepath"
	"time"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"

	"github.com/bborbe/claude-code-router/pkg/codex"
)

// CodexLoginCommand is the first CLI argument that selects the Codex
// browser login instead of starting the router.
const CodexLoginCommand = "codex-login"

// DefaultCodexAuthFile is where codex-login writes the credential when no
// -auth-file is given.
func DefaultCodexAuthFile() string {
	return filepath.Join(FindConfigDir("claude-code-router"), "codex-auth.json")
}

// RunCodexLogin runs `claude-code-router codex-login [-auth-file PATH]`:
// the ChatGPT PKCE browser login that writes the credential a
// `type: codex` provider reads via codexAuthFile.
func RunCodexLogin(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet(CodexLoginCommand, flag.ContinueOnError)
	fs.SetOutput(out)
	authFile := fs.String(
		"auth-file",
		DefaultCodexAuthFile(),
		"path the Codex OAuth credential JSON is written to",
	)
	if err := fs.Parse(args); err != nil {
		return errors.Wrapf(ctx, err, "parse %s flags", CodexLoginCommand)
	}
	path, err := expandTilde(*authFile)
	if err != nil {
		return errors.Wrapf(ctx, err, "expand auth-file %q", *authFile)
	}
	client := codex.NewOAuthClient(
		&http.Client{Timeout: 30 * time.Second},
		codex.TokenURL,
		libtime.NewCurrentDateTime(),
	)
	return codex.Login(ctx, client, path, out)
}
