// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package codex_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/mocks"
	"github.com/bborbe/claude-code-router/pkg/codex"
)

func fixedNow(t time.Time) libtime.CurrentDateTimeGetter {
	return libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime {
		return libtime.DateTime(t)
	})
}

var _ = Describe("Token", func() {
	var (
		ctx  context.Context
		dir  string
		path string
		now  time.Time
	)

	BeforeEach(func() {
		ctx = context.Background()
		dir = GinkgoT().TempDir()
		path = filepath.Join(dir, "codex-acct-me@example.com-free.json")
		now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	})

	// A file in the shape cli-proxy-api --codex-login writes, including a
	// key the router does not model.
	writeCLIProxyFile := func(expire time.Time) {
		content := `{"id_token":"","access_token":"old-at","refresh_token":"old-rt",` +
			`"account_id":"acct-1","last_refresh":"2026-12-01T00:00:00Z","email":"me@example.com",` +
			`"type":"codex","expired":"` + expire.Format(time.RFC3339) + `","plan_type":"free","use_siwc":false}`
		Expect(os.WriteFile(path, []byte(content), 0o600)).To(Succeed())
	}

	It("reads a CLIProxyAPI credential file without refreshing a valid token", func() {
		writeCLIProxyFile(now.Add(time.Hour))
		client := &mocks.CodexOAuthClient{}
		creds, err := codex.NewFileTokenSource(path, client, fixedNow(now)).Credentials(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(creds).To(Equal(codex.Credentials{AccessToken: "old-at", AccountID: "acct-1"}))
		Expect(client.RefreshCallCount()).To(Equal(0))
	})

	It("refreshes an expired token, persists it and keeps unknown keys", func() {
		writeCLIProxyFile(now.Add(time.Minute))
		client := &mocks.CodexOAuthClient{}
		client.RefreshReturns(&codex.TokenStorage{
			AccessToken: "new-at", RefreshToken: "new-rt", Type: "codex",
			Expire: now.Add(time.Hour).Format(time.RFC3339),
		}, nil)
		creds, err := codex.NewFileTokenSource(path, client, fixedNow(now)).Credentials(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(creds.AccessToken).To(Equal("new-at"))
		Expect(creds.AccountID).To(Equal("acct-1"))
		_, rt := client.RefreshArgsForCall(0)
		Expect(rt).To(Equal("old-rt"))

		data, err := os.ReadFile(path)
		Expect(err).NotTo(HaveOccurred())
		var onDisk map[string]any
		Expect(json.Unmarshal(data, &onDisk)).To(Succeed())
		Expect(onDisk["access_token"]).To(Equal("new-at"))
		Expect(onDisk["refresh_token"]).To(Equal("new-rt"))
		Expect(onDisk["account_id"]).To(Equal("acct-1"))
		Expect(onDisk).To(HaveKeyWithValue("use_siwc", false))
		info, err := os.Stat(path)
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Mode().Perm()).To(Equal(os.FileMode(0o600)))
	})

	It("fails with a codex-login hint when expired and no refresh token exists", func() {
		Expect(
			os.WriteFile(
				path,
				[]byte(`{"access_token":"a","expired":"2020-01-01T00:00:00Z"}`),
				0o600,
			),
		).
			To(Succeed())
		_, err := codex.NewFileTokenSource(path, &mocks.CodexOAuthClient{}, fixedNow(now)).
			Credentials(ctx)
		Expect(err).To(MatchError(ContainSubstring("codex-login")))
	})

	Describe("OAuthClient", func() {
		var (
			server *httptest.Server
			form   url.Values
		)
		claims := base64.RawURLEncoding.EncodeToString([]byte(
			`{"email":"me@example.com","https://api.openai.com/auth":{"chatgpt_account_id":"acct-9","chatgpt_plan_type":"plus"}}`,
		))

		BeforeEach(func() {
			server = httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, _ := io.ReadAll(r.Body)
					form, _ = url.ParseQuery(string(body))
					_, _ = io.WriteString(
						w,
						`{"access_token":"at","refresh_token":"rt","id_token":"h.`+
							claims+`.s","expires_in":3600}`,
					)
				}),
			)
		})
		AfterEach(func() { server.Close() })

		It("refreshes and derives account id, email, plan and expiry", func() {
			client := codex.NewOAuthClient(server.Client(), server.URL, fixedNow(now))
			ts, err := client.Refresh(ctx, "rt-in")
			Expect(err).NotTo(HaveOccurred())
			Expect(form.Get("grant_type")).To(Equal("refresh_token"))
			Expect(form.Get("refresh_token")).To(Equal("rt-in"))
			Expect(form.Get("client_id")).To(Equal(codex.ClientID))
			Expect(ts.AccountID).To(Equal("acct-9"))
			Expect(ts.Email).To(Equal("me@example.com"))
			Expect(ts.PlanType).To(Equal("plus"))
			Expect(ts.Expire).To(Equal(now.Add(time.Hour).Format(time.RFC3339)))
		})

		It("exchanges an authorization code with the PKCE verifier", func() {
			client := codex.NewOAuthClient(server.Client(), server.URL, fixedNow(now))
			_, err := client.ExchangeCode(ctx, "code-1", &codex.PKCECodes{CodeVerifier: "ver"})
			Expect(err).NotTo(HaveOccurred())
			Expect(form.Get("grant_type")).To(Equal("authorization_code"))
			Expect(form.Get("code_verifier")).To(Equal("ver"))
			Expect(form.Get("redirect_uri")).To(Equal(codex.CallbackURI))
		})
	})

	It("builds an S256 authorize URL", func() {
		pkce, err := codex.GeneratePKCECodes(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(pkce.CodeVerifier).NotTo(Equal(pkce.CodeChallenge))
		u, err := url.Parse(codex.BuildAuthURL("st", pkce))
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.HasPrefix(u.String(), codex.AuthURL)).To(BeTrue())
		Expect(u.Query().Get("code_challenge")).To(Equal(pkce.CodeChallenge))
		Expect(u.Query().Get("code_challenge_method")).To(Equal("S256"))
		Expect(u.Query().Get("state")).To(Equal("st"))
	})
})
