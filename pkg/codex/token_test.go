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

	It("returns and caches the refreshed token when persisting it fails", func() {
		writeCLIProxyFile(now.Add(time.Minute))
		client := &mocks.CodexOAuthClient{}
		client.RefreshReturns(&codex.TokenStorage{
			AccessToken: "new-at", RefreshToken: "new-rt", Type: "codex",
			Expire: now.Add(time.Hour).Format(time.RFC3339),
		}, nil)
		src := codex.NewFileTokenSource(path, client, fixedNow(now))
		Expect(os.Chmod(dir, 0o500)).To(Succeed())
		DeferCleanup(func() { _ = os.Chmod(dir, 0o700) })
		creds, err := src.Credentials(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(creds.AccessToken).To(Equal("new-at"))
		creds, err = src.Credentials(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(creds.AccessToken).To(Equal("new-at"))
		Expect(client.RefreshCallCount()).To(Equal(1))
	})

	It("refreshes under a detached context so a cancelled caller does not abort it", func() {
		writeCLIProxyFile(now.Add(time.Minute))
		client := &mocks.CodexOAuthClient{}
		client.RefreshStub = func(rctx context.Context, _ string) (*codex.TokenStorage, error) {
			Expect(rctx.Err()).NotTo(HaveOccurred())
			_, hasDeadline := rctx.Deadline()
			Expect(hasDeadline).To(BeTrue())
			return &codex.TokenStorage{
				AccessToken: "new-at", RefreshToken: "new-rt",
				Expire: now.Add(time.Hour).Format(time.RFC3339),
			}, nil
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		creds, err := codex.NewFileTokenSource(path, client, fixedNow(now)).Credentials(cancelled)
		Expect(err).NotTo(HaveOccurred())
		Expect(creds.AccessToken).To(Equal("new-at"))
	})

	It("shares one source per credential path", func() {
		a := codex.SharedFileTokenSource(path, &mocks.CodexOAuthClient{}, fixedNow(now))
		b := codex.SharedFileTokenSource(
			filepath.Join(dir, ".", filepath.Base(path)), &mocks.CodexOAuthClient{}, fixedNow(now),
		)
		c := codex.SharedFileTokenSource(filepath.Join(dir, "other.json"),
			&mocks.CodexOAuthClient{}, fixedNow(now))
		Expect(a).To(BeIdenticalTo(b))
		Expect(a).NotTo(BeIdenticalTo(c))
	})

	It("skips the refresh when the file was already renewed on disk", func() {
		writeCLIProxyFile(now.Add(time.Hour))
		client := &mocks.CodexOAuthClient{}
		src := codex.NewFileTokenSource(path, client, fixedNow(now.Add(58*time.Minute)))
		// Cached token is due; another process renews the file meanwhile.
		Expect(codex.WriteTokenFile(ctx, path, &codex.TokenStorage{
			AccessToken: "other-at", RefreshToken: "other-rt", AccountID: "acct-1",
			Expire: now.Add(3 * time.Hour).Format(time.RFC3339),
		})).To(Succeed())
		creds, err := src.Credentials(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(creds.AccessToken).To(Equal("other-at"))
		Expect(client.RefreshCallCount()).To(Equal(0))
	})

	It("serializes concurrent refreshes on a shared source into one call", func() {
		writeCLIProxyFile(now.Add(time.Minute))
		client := &mocks.CodexOAuthClient{}
		client.RefreshReturns(&codex.TokenStorage{
			AccessToken: "new-at", RefreshToken: "new-rt",
			Expire: now.Add(time.Hour).Format(time.RFC3339),
		}, nil)
		done := make(chan string, 8)
		for i := 0; i < 8; i++ {
			go func() {
				defer GinkgoRecover()
				creds, err := codex.SharedFileTokenSource(path, client, fixedNow(now)).
					Credentials(ctx)
				Expect(err).NotTo(HaveOccurred())
				done <- creds.AccessToken
			}()
		}
		for i := 0; i < 8; i++ {
			Eventually(done).Should(Receive(Equal("new-at")))
		}
		Expect(client.RefreshCallCount()).To(Equal(1))
	})

	It("re-reads the file after Invalidate and refreshes only when it is unchanged", func() {
		writeCLIProxyFile(now.Add(time.Hour))
		client := &mocks.CodexOAuthClient{}
		client.RefreshReturns(&codex.TokenStorage{
			AccessToken: "new-at", RefreshToken: "new-rt",
			Expire: now.Add(time.Hour).Format(time.RFC3339),
		}, nil)
		src := codex.NewFileTokenSource(path, client, fixedNow(now))
		_, err := src.Credentials(ctx)
		Expect(err).NotTo(HaveOccurred())
		src.Invalidate()
		creds, err := src.Credentials(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(creds.AccessToken).To(Equal("new-at"))
		Expect(client.RefreshCallCount()).To(Equal(1))

		// Renewed on disk by someone else after a second rejection: no refresh.
		src.Invalidate()
		Expect(codex.WriteTokenFile(ctx, path, &codex.TokenStorage{
			AccessToken: "disk-at", RefreshToken: "disk-rt",
			Expire: now.Add(2 * time.Hour).Format(time.RFC3339),
		})).To(Succeed())
		creds, err = src.Credentials(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(creds.AccessToken).To(Equal("disk-at"))
		Expect(client.RefreshCallCount()).To(Equal(1))
	})

	It("surfaces only the OAuth error fields of a failed token call", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(
				w,
				`{"error":"invalid_grant","error_description":"refresh token reused","secret":"leak-me"}`,
			)
		}))
		defer server.Close()
		_, err := codex.NewOAuthClient(server.Client(), server.URL, fixedNow(now)).
			Refresh(ctx, "rt")
		Expect(err).To(MatchError(ContainSubstring("invalid_grant refresh token reused")))
		Expect(err.Error()).NotTo(ContainSubstring("leak-me"))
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
