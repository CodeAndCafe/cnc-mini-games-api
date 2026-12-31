package minigamehandler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

func TestMemberOnlyGameAccessPolicyAndPublicScopeIsolation(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)

	guest := createTestGuest(t, mux, "PublicGuest")
	guestHdrs := map[string]string{guestTokenHeader: guest.GuestToken}
	member := createTestMember(t, st, "verified_member")

	restrictedSlugs := []string{"baucua", "monopoly", "gunny", "uno", "kittens", "bomber", "skygarden"}
	publicSlugs := []string{"ludo", "chess", "xiangqi", "domino", "go"}

	// 1. Anonymous AND signed Guest callers MUST receive 401 on EVERY restricted game route (JSON + SSE + leaderboard).
	for _, slug := range restrictedSlugs {
		paths := []struct {
			method string
			path   string
		}{
			{http.MethodGet, "/api/minigames/" + slug + "/rooms"},
			{http.MethodPost, "/api/minigames/" + slug + "/rooms"},
			{http.MethodPost, "/api/minigames/" + slug + "/rooms/quick-join"},
			{http.MethodGet, "/api/minigames/" + slug + "/leaderboard"},
			{http.MethodGet, "/api/minigames/" + slug + "/history"},
			{http.MethodGet, "/api/minigames/" + slug + "/rooms/ABC123/stream"},
			{http.MethodGet, "/api/minigames/leaderboard?game=" + slug},
		}
		for _, tc := range paths {
			if rec := doJSON(t, mux, tc.method, tc.path, map[string]any{}, nil); rec.Code != http.StatusUnauthorized {
				t.Fatalf("anon %s %s = %d, want 401", tc.method, tc.path, rec.Code)
			}
			if rec := doJSON(t, mux, tc.method, tc.path, map[string]any{}, guestHdrs); rec.Code != http.StatusUnauthorized {
				t.Fatalf("guest %s %s = %d, want 401", tc.method, tc.path, rec.Code)
			}
		}
		// Guest query-param SSE must also be rejected 401
		sseReq := httptest.NewRequest(http.MethodGet, "/api/minigames/"+slug+"/rooms/ABC123/stream?guestToken="+guest.GuestToken, nil)
		sseRec := httptest.NewRecorder()
		mux.ServeHTTP(sseRec, sseReq)
		if sseRec.Code != http.StatusUnauthorized {
			t.Fatalf("guest SSE %s = %d, want 401", slug, sseRec.Code)
		}
		// Signed-in member passes auth guard on GET /rooms and GET /leaderboard (200 OK)
		if rec := doJSON(t, mux, http.MethodGet, "/api/minigames/"+slug+"/rooms", nil, member.Hdrs); rec.Code != http.StatusOK {
			t.Fatalf("member GET /%s/rooms = %d %s", slug, rec.Code, rec.Body.String())
		}
		if rec := doJSON(t, mux, http.MethodGet, "/api/minigames/"+slug+"/leaderboard", nil, member.Hdrs); rec.Code != http.StatusOK {
			t.Fatalf("member GET /%s/leaderboard = %d %s", slug, rec.Code, rec.Body.String())
		}
	}

	// 2. Public games remain 100% accessible to both anonymous and signed Guest callers!
	for _, slug := range publicSlugs {
		if rec := doJSON(t, mux, http.MethodGet, "/api/minigames/"+slug+"/rooms", nil, nil); rec.Code != http.StatusOK {
			t.Fatalf("anon GET /%s/rooms = %d, want 200", slug, rec.Code)
		}
		if rec := doJSON(t, mux, http.MethodGet, "/api/minigames/"+slug+"/leaderboard", nil, guestHdrs); rec.Code != http.StatusOK {
			t.Fatalf("guest GET /%s/leaderboard = %d, want 200", slug, rec.Code)
		}
		if rec := doJSON(t, mux, http.MethodGet, "/api/minigames/leaderboard?game="+slug, nil, guestHdrs); rec.Code != http.StatusOK {
			t.Fatalf("guest global leaderboard ?game=%s = %d, want 200", slug, rec.Code)
		}
	}

	// 3. Member creates a restricted Bau Cua waiting room; anon & guest lobby summary MUST hide it completely!
	cRec := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms", map[string]any{
		"mode": "classic_tet", "maxPlayers": 4,
	}, member.Hdrs)
	if cRec.Code != http.StatusCreated {
		t.Fatalf("member create baucua = %d %s", cRec.Code, cRec.Body.String())
	}

	for label, hdrs := range map[string]map[string]string{"anon": nil, "guest": guestHdrs} {
		rec := doJSON(t, mux, http.MethodGet, "/api/minigames/lobby", nil, hdrs)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s GET /lobby = %d", label, rec.Code)
		}
		var sum ArcadeLobbySummaryDTO
		_ = json.Unmarshal(rec.Body.Bytes(), &sum)
		if len(sum.Games) != len(mgmodel.PublicArcadeGames) || sum.TotalOpenRooms != 0 || sum.TotalOnlinePlayers != 0 {
			t.Fatalf("%s lobby summary leaked restricted game metrics: %+v", label, sum)
		}
		for _, slug := range restrictedSlugs {
			if _, exists := sum.Games[slug]; exists {
				t.Fatalf("%s lobby summary leaked restricted key %q", label, slug)
			}
		}
	}

	// Signed-in member sees all 12 games and the live Bau Cua room!
	recMemLobby := doJSON(t, mux, http.MethodGet, "/api/minigames/lobby", nil, member.Hdrs)
	var memSum ArcadeLobbySummaryDTO
	_ = json.Unmarshal(recMemLobby.Body.Bytes(), &memSum)
	if len(memSum.Games) != 12 || memSum.Games["baucua"].OpenRooms != 1 || memSum.TotalOpenRooms != 1 {
		t.Fatalf("member lobby summary missing baucua room: %+v", memSum)
	}
}
