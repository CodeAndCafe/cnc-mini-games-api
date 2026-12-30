package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/config"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/realtime"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func newTestAppState(t *testing.T) *state.AppState {
	t.Helper()
	cfg := &config.AppConfig{
		Port:              3001,
		HostName:          "127.0.0.1",
		DatabaseURL:       "memory",
		AccessTokenSecret: "router-test-jwt-secret",
		SessionSecret:     "router-test-session-secret",
		IsProduction:      false,
		CorsOrigin:        "http://localhost:3000, https://mini-games.codeandcafe.com",
		AppURL:            "http://localhost:3000",
	}
	return &state.AppState{
		Config:       cfg,
		CookieSigner: state.DeriveCookieKey(cfg.SessionSecret),
		StartTime:    time.Now().Add(-500 * time.Millisecond),
		Realtime:     realtime.NewRealtimeHub(),
		UserCache:    state.NewUserProfileCache(),
	}
}

func TestBuildAppHandlerRegistersAllMinigameRoutesAndGroups(t *testing.T) {
	st := newTestAppState(t)
	groups, _ := buildAppHandlerWithGroups(st)

	if len(groups) != 2 {
		t.Fatalf("expected 2 route groups (json_api_routes, sse_routes), got %d", len(groups))
	}

	cases := []struct {
		method string
		path   string
		want   string
	}{
		// Health
		{http.MethodGet, "/health", "json_api_routes"},
		{http.MethodHead, "/health", "json_api_routes"},
		{http.MethodGet, "/health/ready", "json_api_routes"},

		// Mobile release manifest
		{http.MethodGet, "/api/mobile-app/release", "json_api_routes"},
		{http.MethodHead, "/api/mobile-app/release", "json_api_routes"},

		// Rauthy OIDC SSO, password login & profile/logout
		{http.MethodPost, "/api/users/login", "json_api_routes"},
		{http.MethodPost, "/api/auth/login", "json_api_routes"},
		{http.MethodGet, "/auth/rauthy", "json_api_routes"},
		{http.MethodGet, "/auth/rauthy/login", "json_api_routes"},
		{http.MethodGet, "/auth/rauthy/callback", "json_api_routes"},
		{http.MethodGet, "/auth/sso-callback", "json_api_routes"},
		{http.MethodGet, "/auth/logout", "json_api_routes"},
		{http.MethodPost, "/auth/logout", "json_api_routes"},
		{http.MethodPost, "/api/auth/logout", "json_api_routes"},
		{http.MethodGet, "/api/users/profile", "json_api_routes"},
		{http.MethodGet, "/api/auth/me", "json_api_routes"},

		// Shared guest-session & unified 8-game Arcade Hall of Fame
		{http.MethodPost, "/api/minigames/guest-session", "json_api_routes"},
		{http.MethodGet, "/api/minigames/guest-session", "json_api_routes"},
		{http.MethodPatch, "/api/minigames/guest-session", "json_api_routes"},
		{http.MethodPost, "/api/minigames/guest-session/claim", "json_api_routes"},
		{http.MethodGet, "/api/minigames/leaderboard", "json_api_routes"},
		{http.MethodGet, "/api/minigames/profile/ranks", "json_api_routes"},
		{http.MethodGet, "/api/minigames/lobby", "json_api_routes"},

		// Monopoly
		{http.MethodGet, "/api/minigames/monopoly/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/monopoly/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/monopoly/rooms/quick-join", "json_api_routes"},
		{http.MethodGet, "/api/minigames/monopoly/rooms/ABC123", "json_api_routes"},
		{http.MethodPost, "/api/minigames/monopoly/rooms/ABC123/join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/monopoly/rooms/ABC123/config", "json_api_routes"},
		{http.MethodPost, "/api/minigames/monopoly/rooms/ABC123/ready", "json_api_routes"},
		{http.MethodPost, "/api/minigames/monopoly/rooms/ABC123/kick", "json_api_routes"},
		{http.MethodPost, "/api/minigames/monopoly/rooms/ABC123/start", "json_api_routes"},
		{http.MethodPost, "/api/minigames/monopoly/rooms/ABC123/rematch", "json_api_routes"},
		{http.MethodPost, "/api/minigames/monopoly/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/monopoly/rooms/ABC123/step-ai", "json_api_routes"},
		{http.MethodPost, "/api/minigames/monopoly/rooms/ABC123/leave", "json_api_routes"},
		{http.MethodGet, "/api/minigames/monopoly/leaderboard", "json_api_routes"},
		{http.MethodGet, "/api/minigames/monopoly/history", "json_api_routes"},

		// Gunny II
		{http.MethodGet, "/api/minigames/gunny/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms/quick-join", "json_api_routes"},
		{http.MethodGet, "/api/minigames/gunny/rooms/ABC123", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms/ABC123/join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms/ABC123/loadout", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms/ABC123/config", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms/ABC123/ready", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms/ABC123/kick", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms/ABC123/start", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms/ABC123/rematch", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms/ABC123/step-ai", "json_api_routes"},
		{http.MethodPost, "/api/minigames/gunny/rooms/ABC123/leave", "json_api_routes"},
		{http.MethodGet, "/api/minigames/gunny/leaderboard", "json_api_routes"},
		{http.MethodGet, "/api/minigames/gunny/history", "json_api_routes"},

		// UNO Studio-HD
		{http.MethodGet, "/api/minigames/uno/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/uno/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/uno/rooms/quick-join", "json_api_routes"},
		{http.MethodGet, "/api/minigames/uno/rooms/ABC123", "json_api_routes"},
		{http.MethodPost, "/api/minigames/uno/rooms/ABC123/join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/uno/rooms/ABC123/config", "json_api_routes"},
		{http.MethodPost, "/api/minigames/uno/rooms/ABC123/ready", "json_api_routes"},
		{http.MethodPost, "/api/minigames/uno/rooms/ABC123/kick", "json_api_routes"},
		{http.MethodPost, "/api/minigames/uno/rooms/ABC123/start", "json_api_routes"},
		{http.MethodPost, "/api/minigames/uno/rooms/ABC123/rematch", "json_api_routes"},
		{http.MethodPost, "/api/minigames/uno/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/uno/rooms/ABC123/step-ai", "json_api_routes"},
		{http.MethodPost, "/api/minigames/uno/rooms/ABC123/leave", "json_api_routes"},
		{http.MethodGet, "/api/minigames/uno/leaderboard", "json_api_routes"},
		{http.MethodGet, "/api/minigames/uno/history", "json_api_routes"},

		// Exploding Kittens Studio-HD
		{http.MethodGet, "/api/minigames/kittens/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/kittens/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/kittens/rooms/quick-join", "json_api_routes"},
		{http.MethodGet, "/api/minigames/kittens/rooms/ABC123", "json_api_routes"},
		{http.MethodPost, "/api/minigames/kittens/rooms/ABC123/join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/kittens/rooms/ABC123/config", "json_api_routes"},
		{http.MethodPost, "/api/minigames/kittens/rooms/ABC123/ready", "json_api_routes"},
		{http.MethodPost, "/api/minigames/kittens/rooms/ABC123/kick", "json_api_routes"},
		{http.MethodPost, "/api/minigames/kittens/rooms/ABC123/start", "json_api_routes"},
		{http.MethodPost, "/api/minigames/kittens/rooms/ABC123/rematch", "json_api_routes"},
		{http.MethodPost, "/api/minigames/kittens/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/kittens/rooms/ABC123/step-ai", "json_api_routes"},
		{http.MethodPost, "/api/minigames/kittens/rooms/ABC123/leave", "json_api_routes"},
		{http.MethodGet, "/api/minigames/kittens/leaderboard", "json_api_routes"},
		{http.MethodGet, "/api/minigames/kittens/history", "json_api_routes"},

		// Dat Boom Dai Chien HD (Bomber)
		{http.MethodGet, "/api/minigames/bomber/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/rooms/quick-join", "json_api_routes"},
		{http.MethodGet, "/api/minigames/bomber/rooms/ABC123", "json_api_routes"},
		{http.MethodDelete, "/api/minigames/bomber/rooms/ABC123", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/rooms/ABC123/join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/rooms/ABC123/config", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/rooms/ABC123/ready", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/rooms/ABC123/kick", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/rooms/ABC123/start", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/rooms/ABC123/step-ai", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/rooms/ABC123/leave", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/rooms/ABC123/rematch", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/runs", "json_api_routes"},
		{http.MethodPost, "/api/minigames/bomber/runs/01900000-0000-7000-8000-000000000001/complete", "json_api_routes"},
		{http.MethodGet, "/api/minigames/bomber/leaderboard", "json_api_routes"},
		{http.MethodGet, "/api/minigames/bomber/history", "json_api_routes"},

		// Co Ca Ngua HD (Ludo)
		{http.MethodGet, "/api/minigames/ludo/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/ludo/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/ludo/rooms/quick-join", "json_api_routes"},
		{http.MethodGet, "/api/minigames/ludo/rooms/ABC123", "json_api_routes"},
		{http.MethodDelete, "/api/minigames/ludo/rooms/ABC123", "json_api_routes"},
		{http.MethodPost, "/api/minigames/ludo/rooms/ABC123/join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/ludo/rooms/ABC123/config", "json_api_routes"},
		{http.MethodPost, "/api/minigames/ludo/rooms/ABC123/ready", "json_api_routes"},
		{http.MethodPost, "/api/minigames/ludo/rooms/ABC123/kick", "json_api_routes"},
		{http.MethodPost, "/api/minigames/ludo/rooms/ABC123/start", "json_api_routes"},
		{http.MethodPost, "/api/minigames/ludo/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/ludo/rooms/ABC123/step-ai", "json_api_routes"},
		{http.MethodPost, "/api/minigames/ludo/rooms/ABC123/leave", "json_api_routes"},
		{http.MethodPost, "/api/minigames/ludo/rooms/ABC123/rematch", "json_api_routes"},
		{http.MethodGet, "/api/minigames/ludo/leaderboard", "json_api_routes"},
		{http.MethodGet, "/api/minigames/ludo/history", "json_api_routes"},

		// Bau Cua Tom Ca 3D
		{http.MethodGet, "/api/minigames/baucua/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/baucua/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/baucua/rooms/quick-join", "json_api_routes"},
		{http.MethodGet, "/api/minigames/baucua/rooms/ABC123", "json_api_routes"},
		{http.MethodDelete, "/api/minigames/baucua/rooms/ABC123", "json_api_routes"},
		{http.MethodPost, "/api/minigames/baucua/rooms/ABC123/join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/baucua/rooms/ABC123/leave", "json_api_routes"},
		{http.MethodPost, "/api/minigames/baucua/rooms/ABC123/ready", "json_api_routes"},
		{http.MethodPost, "/api/minigames/baucua/rooms/ABC123/kick", "json_api_routes"},
		{http.MethodPost, "/api/minigames/baucua/rooms/ABC123/config", "json_api_routes"},
		{http.MethodPost, "/api/minigames/baucua/rooms/ABC123/start", "json_api_routes"},
		{http.MethodPost, "/api/minigames/baucua/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/baucua/rooms/ABC123/rematch", "json_api_routes"},
		{http.MethodPost, "/api/minigames/baucua/solo/record", "json_api_routes"},
		{http.MethodGet, "/api/minigames/baucua/leaderboard", "json_api_routes"},
		{http.MethodGet, "/api/minigames/baucua/history", "json_api_routes"},

		// Vuon May (Sky Garden)
		{http.MethodGet, "/api/minigames/skygarden/garden", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/garden/action", "json_api_routes"},
		{http.MethodGet, "/api/minigames/skygarden/neighbors", "json_api_routes"},
		{http.MethodGet, "/api/minigames/skygarden/neighbors/npc_cloud_grandma", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/neighbors/npc_cloud_grandma/interact", "json_api_routes"},
		{http.MethodGet, "/api/minigames/skygarden/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/rooms/quick-join", "json_api_routes"},
		{http.MethodGet, "/api/minigames/skygarden/rooms/ABC123", "json_api_routes"},
		{http.MethodDelete, "/api/minigames/skygarden/rooms/ABC123", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/rooms/ABC123/join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/rooms/ABC123/leave", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/rooms/ABC123/ready", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/rooms/ABC123/kick", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/rooms/ABC123/config", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/rooms/ABC123/start", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/rooms/ABC123/rematch", "json_api_routes"},
		{http.MethodPost, "/api/minigames/skygarden/solo", "json_api_routes"},
		{http.MethodGet, "/api/minigames/skygarden/leaderboard", "json_api_routes"},
		{http.MethodGet, "/api/minigames/skygarden/history", "json_api_routes"},

		// Luxury 2027 Board Suite (chess, xiangqi, domino, go)
		{http.MethodGet, "/api/minigames/chess/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/rooms/quick-join", "json_api_routes"},
		{http.MethodGet, "/api/minigames/chess/rooms/ABC123", "json_api_routes"},
		{http.MethodDelete, "/api/minigames/chess/rooms/ABC123", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/rooms/ABC123/join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/rooms/ABC123/leave", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/rooms/ABC123/config", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/rooms/ABC123/ready", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/rooms/ABC123/kick", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/rooms/ABC123/start", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/rooms/ABC123/step-ai", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/rooms/ABC123/rematch", "json_api_routes"},
		{http.MethodPost, "/api/minigames/chess/solo/record", "json_api_routes"},
		{http.MethodGet, "/api/minigames/chess/leaderboard", "json_api_routes"},
		{http.MethodGet, "/api/minigames/chess/history", "json_api_routes"},

		{http.MethodGet, "/api/minigames/xiangqi/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/xiangqi/rooms/quick-join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/xiangqi/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/xiangqi/solo/record", "json_api_routes"},
		{http.MethodGet, "/api/minigames/xiangqi/leaderboard", "json_api_routes"},

		{http.MethodGet, "/api/minigames/domino/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/domino/rooms/quick-join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/domino/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/domino/solo/record", "json_api_routes"},
		{http.MethodGet, "/api/minigames/domino/leaderboard", "json_api_routes"},

		{http.MethodGet, "/api/minigames/go/rooms", "json_api_routes"},
		{http.MethodPost, "/api/minigames/go/rooms/quick-join", "json_api_routes"},
		{http.MethodPost, "/api/minigames/go/rooms/ABC123/action", "json_api_routes"},
		{http.MethodPost, "/api/minigames/go/solo/record", "json_api_routes"},
		{http.MethodGet, "/api/minigames/go/leaderboard", "json_api_routes"},

		// SSE routes (arcade lobby + all 12 games)
		{http.MethodGet, "/api/minigames/lobby/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/monopoly/rooms/ABC123/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/gunny/rooms/ABC123/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/uno/rooms/ABC123/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/kittens/rooms/ABC123/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/bomber/rooms/ABC123/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/ludo/rooms/ABC123/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/baucua/rooms/ABC123/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/skygarden/rooms/ABC123/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/chess/rooms/ABC123/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/xiangqi/rooms/ABC123/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/domino/rooms/ABC123/stream", "sse_routes"},
		{http.MethodGet, "/api/minigames/go/rooms/ABC123/stream", "sse_routes"},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		g := matchGroup(groups, req)
		if g == nil || g.name != tc.want {
			got := "<nil>"
			if g != nil {
				got = g.name
			}
			t.Errorf("%s %s matched group %s, want %s", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestHealthAndExpressCORS(t *testing.T) {
	st := newTestAppState(t)
	app := BuildExpressApp(st)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://mini-games.codeandcafe.com")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("GET /health = %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://mini-games.codeandcafe.com" {
		t.Fatalf("ACAO = %q, want https://mini-games.codeandcafe.com", got)
	}

	reqReady := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
	recReady := httptest.NewRecorder()
	app.ServeHTTP(recReady, reqReady)
	if recReady.Code != http.StatusOK || !strings.Contains(recReady.Body.String(), `"status":"ok"`) {
		t.Fatalf("GET /health/ready = %d %s", recReady.Code, recReady.Body.String())
	}

	reqRelease := httptest.NewRequest(http.MethodGet, "/api/Mobile-App/Release/", nil)
	reqRelease.Header.Set("Origin", "https://mini-games.codeandcafe.com")
	recRelease := httptest.NewRecorder()
	app.ServeHTTP(recRelease, reqRelease)
	if recRelease.Code != http.StatusNotFound || !strings.Contains(recRelease.Body.String(), "Mobile release manifest not available") {
		t.Fatalf("GET /api/Mobile-App/Release/ = %d %s", recRelease.Code, recRelease.Body.String())
	}
	if got := recRelease.Header().Get("Access-Control-Allow-Origin"); got != "https://mini-games.codeandcafe.com" {
		t.Fatalf("release ACAO = %q, want https://mini-games.codeandcafe.com", got)
	}
}
