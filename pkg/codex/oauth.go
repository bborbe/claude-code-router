// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Derived from github.com/router-for-me/CLIProxyAPI internal/auth/codex/{pkce,openai_auth,jwt_parser}.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package codex

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"
)

// OAuth constants of the ChatGPT Codex login, identical to the Codex CLI's.
const (
	AuthURL     = "https://auth.openai.com/oauth/authorize"
	TokenURL    = "https://auth.openai.com/oauth/token" //nolint:gosec // endpoint URL, not a credential
	ClientID    = "app_EMoamEEZ73f0CkXaXp7hrann"
	CallbackURI = "http://localhost:1455/auth/callback"
	// CallbackAddr is the listen address the registered redirect URI names.
	CallbackAddr = "127.0.0.1:1455"
)

const defaultPlanType = "free"

// PKCECodes is an RFC 7636 verifier/challenge pair.
type PKCECodes struct {
	CodeVerifier  string
	CodeChallenge string
}

// GeneratePKCECodes returns a fresh S256 PKCE pair.
func GeneratePKCECodes(ctx context.Context) (*PKCECodes, error) {
	buf := make([]byte, 96)
	if _, err := rand.Read(buf); err != nil {
		return nil, errors.Wrapf(ctx, err, "generate code verifier")
	}
	verifier := base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	return &PKCECodes{
		CodeVerifier:  verifier,
		CodeChallenge: base64.RawURLEncoding.EncodeToString(sum[:]),
	}, nil
}

// BuildAuthURL returns the browser URL that starts the PKCE login.
func BuildAuthURL(state string, pkce *PKCECodes) string {
	params := url.Values{
		"client_id":                  {ClientID},
		"response_type":              {"code"},
		"redirect_uri":               {CallbackURI},
		"scope":                      {"openid email profile offline_access"},
		"state":                      {state},
		"code_challenge":             {pkce.CodeChallenge},
		"code_challenge_method":      {"S256"},
		"prompt":                     {"login"},
		"id_token_add_organizations": {"true"},
		"codex_cli_simplified_flow":  {"true"},
	}
	return AuthURL + "?" + params.Encode()
}

//counterfeiter:generate -o ../../mocks/codex-oauth-client.go --fake-name CodexOAuthClient . OAuthClient

// OAuthClient talks to the OpenAI token endpoint.
type OAuthClient interface {
	// ExchangeCode trades an authorization code for a token set.
	ExchangeCode(ctx context.Context, code string, pkce *PKCECodes) (*TokenStorage, error)
	// Refresh trades a refresh token for a new token set.
	Refresh(ctx context.Context, refreshToken string) (*TokenStorage, error)
}

// NewOAuthClient returns an OAuthClient posting to tokenURL.
func NewOAuthClient(
	httpClient *http.Client,
	tokenURL string,
	now libtime.CurrentDateTimeGetter,
) OAuthClient {
	return &oauthClient{httpClient: httpClient, tokenURL: tokenURL, now: now}
}

type oauthClient struct {
	httpClient *http.Client
	tokenURL   string
	now        libtime.CurrentDateTimeGetter
}

func (o *oauthClient) ExchangeCode(
	ctx context.Context,
	code string,
	pkce *PKCECodes,
) (*TokenStorage, error) {
	return o.post(ctx, url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {ClientID},
		"code":          {code},
		"redirect_uri":  {CallbackURI},
		"code_verifier": {pkce.CodeVerifier},
	})
}

func (o *oauthClient) Refresh(ctx context.Context, refreshToken string) (*TokenStorage, error) {
	return o.post(ctx, url.Values{
		"client_id":     {ClientID},
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"scope":         {"openid profile email"},
	})
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	ExpiresIn    int    `json:"expires_in"`
}

func (o *oauthClient) post(ctx context.Context, form url.Values) (*TokenStorage, error) {
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, o.tokenURL, strings.NewReader(form.Encode()),
	)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "create token request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := o.httpClient.Do(req)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "token request")
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "read token response")
	}
	if resp.StatusCode != http.StatusOK {
		// Never embed the raw body: only the OAuth error fields are surfaced.
		return nil, errors.Errorf(
			ctx, "token endpoint status %d: %s", resp.StatusCode, oauthErrorSummary(body),
		)
	}
	var tr tokenResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		return nil, errors.Wrapf(ctx, err, "decode token response")
	}
	if tr.AccessToken == "" || tr.RefreshToken == "" || tr.ExpiresIn <= 0 {
		return nil, errors.New(
			ctx,
			"token response missing access_token, refresh_token or expires_in",
		)
	}
	now := o.now.Now().Time()
	ts := &TokenStorage{
		IDToken:      tr.IDToken,
		AccessToken:  tr.AccessToken,
		RefreshToken: tr.RefreshToken,
		LastRefresh:  now.Format(time.RFC3339),
		Type:         "codex",
		Expire:       now.Add(time.Duration(tr.ExpiresIn) * time.Second).Format(time.RFC3339),
		PlanType:     defaultPlanType,
	}
	if claims, err := ParseIDToken(ctx, tr.IDToken); err == nil {
		ts.AccountID = claims.Auth.ChatgptAccountID
		ts.Email = claims.Email
		if pt := strings.TrimSpace(claims.Auth.ChatgptPlanType); pt != "" {
			ts.PlanType = pt
		}
	}
	return ts, nil
}

// IDTokenClaims is the subset of the OpenAI id_token claims the router reads.
type IDTokenClaims struct {
	Email string        `json:"email"`
	Auth  IDTokenAuthNS `json:"https://api.openai.com/auth"`
}

// IDTokenAuthNS is the OpenAI-namespaced claim object.
type IDTokenAuthNS struct {
	ChatgptAccountID string `json:"chatgpt_account_id"`
	ChatgptPlanType  string `json:"chatgpt_plan_type"`
}

// ParseIDToken decodes (without verifying) the claims of a JWT id_token.
func ParseIDToken(ctx context.Context, token string) (*IDTokenClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.Errorf(ctx, "invalid JWT: expected 3 parts, got %d", len(parts))
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "decode JWT claims")
	}
	var claims IDTokenClaims
	if err := json.Unmarshal(data, &claims); err != nil {
		return nil, errors.Wrapf(ctx, err, "unmarshal JWT claims")
	}
	return &claims, nil
}

// maxOAuthErrorLen caps the token-endpoint error text carried in an error.
const maxOAuthErrorLen = 200

// oauthErrorSummary extracts only the error code and description from a
// token-endpoint error body — the flat OAuth `error`/`error_description`
// shape or the nested `error.code`/`error.message` shape — capped at
// maxOAuthErrorLen bytes. Anything else in the body is dropped.
func oauthErrorSummary(body []byte) string {
	var flat struct {
		Error            json.RawMessage `json:"error"`
		ErrorDescription string          `json:"error_description"`
	}
	if err := json.Unmarshal(body, &flat); err != nil {
		return "unparseable error body"
	}
	var code, desc string
	var nested struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(flat.Error, &code); err == nil {
		desc = flat.ErrorDescription
	} else if err := json.Unmarshal(flat.Error, &nested); err == nil {
		code, desc = nested.Code, nested.Message
	}
	out := strings.TrimSpace(code + " " + desc)
	if out == "" {
		return "no error details"
	}
	if len(out) > maxOAuthErrorLen {
		out = out[:maxOAuthErrorLen]
	}
	return out
}
