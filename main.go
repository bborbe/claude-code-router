// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"

	librun "github.com/bborbe/run"
	"github.com/bborbe/service"

	"github.com/bborbe/claude-code-router/pkg"
	"github.com/bborbe/claude-code-router/pkg/factory"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == pkg.CodexLoginCommand {
		if err := pkg.RunCodexLogin(context.Background(), os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", pkg.CodexLoginCommand, err)
			os.Exit(1)
		}
		return
	}
	dist, err := fs.Sub(frontendDist, "frontend/dist")
	if err != nil {
		fmt.Fprintf(os.Stderr, "open embedded frontend dist: %v\n", err)
		os.Exit(1)
	}
	os.Exit(service.MainCmd(context.Background(), pkg.NewApp(
		func(ctx context.Context, listen, configPath string) (librun.Func, error) {
			return factory.CreateServerWithFrontend(ctx, listen, configPath, dist)
		},
	)))
}
