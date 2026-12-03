// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/race_disabled_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

//go:build !race

package claude

const raceDetectorEnabled = false
