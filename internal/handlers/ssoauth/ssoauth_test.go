package ssoauth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/config"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/db"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/middleware"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/realtime"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func makeMockIDToken(t *testing.T, claims map[string]any) string {
	t.Helper()
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	bodyBytes, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal id token claims: %v", err)
	}
	payload := base64.RawURLEncoding.EncodeToString(bodyBytes)
	return hdr + "." + payload + ".sig"
}

func newTestSSOState(t *testing.T, issuerURL string) (*state.AppState, *http.ServeMux) {
	t.Helper()
	cb := "https://api.mini-games.codeandcafe.com/auth/rauthy/callback"
	var rauthyCfg *config.RauthyConfig
	if issuerURL != "" {
		base := strings.TrimRight(issuerURL, "/")
		rauthyCfg = &config.RauthyConfig{
			IssuerBase:       base,
			RawIssuer:        base + "/",
			AuthorizationURL: base + "/oidc/authorize",
			TokenURL:         base + "/oidc/token",
			UserinfoURL:      base + "/oidc/userinfo",
			LogoutURL:        base + "/oidc/logout",
			ClientID:         "cnc-mini-games",
			ClientSecret:     "rauthy-test-secret",
			CallbackURL:      &cb,
		}
	}
	cfg := &config.AppConfig{
		Port:              3001,
		HostName:          "127.0.0.1",
		AccessTokenSecret: "sso-test-jwt-secret",
		SessionSecret:     "sso-test-session-secret",
		IsProduction:      false,
		CorsOrigin:        "https://mini-games.codeandcafe.com",
		AppURL:            "https://mini-games.codeandcafe.com",
		Rauthy:            rauthyCfg,
	}
	st := &state.AppState{
		Config:       cfg,
		CookieSigner: state.DeriveCookieKey(cfg.SessionSecret),
		HTTPClient:   &http.Client{Timeout: 5 * time.Second},
		StartTime:    time.Now(),
		Realtime:     realtime.NewRealtimeHub(),
		UserCache:    state.NewUserProfileCache(),
	}
	mux := http.NewServeMux()
	RegisterRoutes(mux, st)
	return st, mux
}

func TestRauthyUnconfiguredReturns503(t *testing.T) {
	_, mux := newTestSSOState(t, "")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/rauthy", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /auth/rauthy without config = %d, want 503", rec.Code)
	}
}

func TestRauthyLoginCallbackProfileAndLogoutFlow(t *testing.T) {
	var mockProvider *httptest.Server
	var lastCodeVerifier string
	mockProvider = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oidc/token":
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			lastCodeVerifier = r.Form.Get("code_verifier")
			if r.Form.Get("client_secret") != "rauthy-test-secret" || r.Form.Get("code") != "auth-code-123" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			now := time.Now().UTC().Unix()
			idTok := makeMockIDToken(t, map[string]any{
				"iss":                mockProvider.URL,
				"sub":                "rauthy-sub-001",
				"aud":                "cnc-mini-games",
				"iat":                now - 5,
				"exp":                now + 300,
				"email":              "player1@codeandcafe.com",
				"preferred_username": "playerone",
			})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id_token":     idTok,
				"access_token": "mock-access-tok",
			})
		case "/oidc/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name":  "Player One",
				"email": "player1@codeandcafe.com",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockProvider.Close()

	st, mux := newTestSSOState(t, mockProvider.URL)

	// 1. Safe redirect preserved; unsafe external redirect stripped.
	if got := sanitizeSafeRelativeRedirect("https://evil.example/phish"); got != "" {
		t.Fatalf("external redirect must be rejected, got %q", got)
	}
	if got := sanitizeSafeRelativeRedirect("//evil.example/phish"); got != "" {
		t.Fatalf("protocol-relative redirect must be rejected, got %q", got)
	}
	if got := sanitizeSafeRelativeRedirect("/mini-game?game=uno"); got != "/mini-game?game=uno" {
		t.Fatalf("valid relative redirect rejected: %q", got)
	}

	// 2. GET /auth/rauthy?redirect=/mini-game?game=gunny -> 302 to mockProvider + PKCE + signed oidc_state cookie.
	recLogin := httptest.NewRecorder()
	mux.ServeHTTP(recLogin, httptest.NewRequest(http.MethodGet, "/auth/rauthy?redirect=%2Fmini-game%3Fgame%3Dgunny", nil))
	if recLogin.Code != http.StatusFound {
		t.Fatalf("GET /auth/rauthy = %d %s", recLogin.Code, recLogin.Body.String())
	}
	loc, err := url.Parse(recLogin.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse login redirect: %v", err)
	}
	q := loc.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" {
		t.Fatalf("missing PKCE/state params in redirect: %s", loc.String())
	}
	cookies := recLogin.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != stateCookieName {
		t.Fatalf("missing %s cookie on /auth/rauthy", stateCookieName)
	}

	// 3. Tampered state fails cleanly -> redirect to /login?error=auth_failed.
	badReq := httptest.NewRequest(http.MethodGet, "/auth/rauthy/callback?code=auth-code-123&state=wrong-state", nil)
	badReq.AddCookie(cookies[0])
	recBad := httptest.NewRecorder()
	mux.ServeHTTP(recBad, badReq)
	if recBad.Code != http.StatusFound || recBad.Header().Get("Location") != "https://mini-games.codeandcafe.com/login?error=auth_failed" {
		t.Fatalf("tampered state callback = %d loc=%q", recBad.Code, recBad.Header().Get("Location"))
	}

	// 4. Valid callback -> exchanges code + verifies PKCE challenge match + redirects with JWT & redirect param.
	cbReq := httptest.NewRequest(http.MethodGet, "/auth/rauthy/callback?code=auth-code-123&state="+url.QueryEscape(q.Get("state")), nil)
	cbReq.AddCookie(cookies[0])
	recCB := httptest.NewRecorder()
	mux.ServeHTTP(recCB, cbReq)
	if recCB.Code != http.StatusFound {
		t.Fatalf("valid callback = %d %s", recCB.Code, recCB.Body.String())
	}
	if computePKCEChallenge(lastCodeVerifier) != q.Get("code_challenge") {
		t.Fatalf("PKCE verifier did not match S256 challenge")
	}
	cbLoc, err := url.Parse(recCB.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse callback Location: %v", err)
	}
	if cbLoc.Host != "mini-games.codeandcafe.com" || cbLoc.Path != "/auth/sso-callback" {
		t.Fatalf("unexpected callback destination: %s", cbLoc.String())
	}
	token := cbLoc.Query().Get("token")
	userID := cbLoc.Query().Get("userId")
	if token == "" || userID == "" || cbLoc.Query().Get("redirect") != "/mini-game?game=gunny" {
		t.Fatalf("missing token/userId/redirect in callback URL: %s", cbLoc.String())
	}

	// 5. GET /api/users/profile & GET /api/auth/me succeed with issued Bearer JWT.
	profReq := httptest.NewRequest(http.MethodGet, "/api/users/profile", nil)
	profReq.Header.Set("Authorization", "Bearer "+token)
	recProf := httptest.NewRecorder()
	mux.ServeHTTP(recProf, profReq)
	if recProf.Code != http.StatusOK {
		t.Fatalf("GET /api/users/profile = %d %s", recProf.Code, recProf.Body.String())
	}
	var profResp profileResponse
	if err := json.Unmarshal(recProf.Body.Bytes(), &profResp); err != nil {
		t.Fatalf("decode profile: %v", err)
	}
	if profResp.Username != "playerone" || profResp.FullName != "Player One" || profResp.ID.String() != userID {
		t.Fatalf("unexpected profile response: %+v", profResp)
	}

	// 6. GET /auth/logout revokes the JWT jti immediately!
	logoutReq := httptest.NewRequest(http.MethodGet, "/auth/logout", nil)
	logoutReq.Header.Set("Authorization", "Bearer "+token)
	recLogout := httptest.NewRecorder()
	mux.ServeHTTP(recLogout, logoutReq)
	if recLogout.Code != http.StatusOK {
		t.Fatalf("GET /auth/logout = %d %s", recLogout.Code, recLogout.Body.String())
	}

	// Revoked JWT must now be rejected (401) by /api/users/profile!
	if _, authErr := middleware.VerifyJWT(token, st.Config.AccessTokenSecret); authErr == nil {
		t.Fatal("expected revoked JWT to fail VerifyJWT after /auth/logout")
	}
}

func TestUpsertSharedSSOUserAgainstPostgresUsersTable(t *testing.T) {
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		dbURL = "postgres://cnc_blog:cnc_blog_pw@127.0.0.1:54329/cnc_blog?connect_timeout=2"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := db.CreateLazyPool(ctx, dbURL)
	if err != nil {
		t.Skipf("skipping live PG SSO user test: %v", err)
	}
	defer pool.Close()

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Skipf("skipping live PG SSO user test (unreachable): %v", err)
	}
	tmpSchema := fmt.Sprintf("test_sso_shared_%d", time.Now().UnixNano())
	if _, err := conn.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", tmpSchema)); err != nil {
		conn.Release()
		t.Fatalf("create schema: %v", err)
	}
	conn.Release()
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanCancel()
		_, _ = pool.Exec(cleanCtx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", tmpSchema))
	})

	scopedURL := dbURL
	sep := "?"
	if strings.Contains(scopedURL, "?") {
		sep = "&"
	}
	scopedURL += sep + "search_path=" + tmpSchema + ",public"
	scopedPool, err := db.CreateLazyPool(ctx, scopedURL)
	if err != nil {
		t.Fatalf("create scoped pool: %v", err)
	}
	defer scopedPool.Close()

	_, err = scopedPool.Exec(ctx, `
		CREATE TABLE users (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			username TEXT NOT NULL,
			email TEXT UNIQUE NOT NULL,
			password TEXT,
			full_name TEXT NOT NULL DEFAULT '',
			date_of_birth TEXT,
			avatar_image_url TEXT,
			auth_provider TEXT DEFAULT 'local',
			auth_provider_id TEXT,
			is_sso_user BOOLEAN NOT NULL DEFAULT FALSE,
			email_verified BOOLEAN NOT NULL DEFAULT FALSE,
			email_verified_at TIMESTAMPTZ,
			last_seen_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			version INT NOT NULL DEFAULT 0
		)
	`)
	if err != nil {
		t.Fatalf("create users table: %v", err)
	}

	st, _ := newTestSSOState(t, "https://sso.codeandcafe.com/auth/v1")
	st.DB = scopedPool

	// 1. First SSO login inserts into shared users table.
	u1, appErr := upsertSharedSSOUser(ctx, st, ssoProfile{
		profileID: "sub-pg-1",
		email:     "sharedsso@codeandcafe.com",
		username:  "sharedsso",
		fullName:  "Shared SSO Player",
	})
	if appErr != nil {
		t.Fatalf("first upsertSharedSSOUser failed: %v", appErr)
	}

	// 2. Second SSO login finds same user ID and updates full_name.
	u2, appErr := upsertSharedSSOUser(ctx, st, ssoProfile{
		profileID: "sub-pg-1",
		email:     "SHAREDSSO@codeandcafe.com",
		username:  "sharedsso",
		fullName:  "Shared SSO Updated",
	})
	if appErr != nil {
		t.Fatalf("second upsertSharedSSOUser failed: %v", appErr)
	}
	if u2.ID != u1.ID || u2.FullName != "Shared SSO Updated" {
		t.Fatalf("expected same user updated, got u1=%+v u2=%+v", u1, u2)
	}
}
