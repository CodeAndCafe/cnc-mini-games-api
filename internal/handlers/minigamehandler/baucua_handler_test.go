package minigamehandler

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

func TestBauCuaOnlineRoomLifecycleRematchAndLeaderboard(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)

	p1ID, p1JWT := signUserJWT(t, st, "baucua_host")
	p1Hdrs := map[string]string{"Authorization": "Bearer " + p1JWT}

	// Signed-in member P2 (Bau Cua is member-only)
	_, p2JWT := signUserJWT(t, st, "baucua_challenger")
	p2Hdrs := map[string]string{"Authorization": "Bearer " + p2JWT}

	// 1. Create room (festival_chaos, 4P, botFill=true)
	cRec := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms", map[string]any{
		"mode":       "festival_chaos",
		"maxPlayers": 4,
		"botFill":    true,
	}, p1Hdrs)
	if cRec.Code != http.StatusCreated {
		t.Fatalf("create baucua room = %d %s", cRec.Code, cRec.Body.String())
	}
	var created bauCuaRoomEnvelopeResponse
	_ = json.Unmarshal(cRec.Body.Bytes(), &created)
	roomCode := created.Room.RoomCode

	// 2. Join + Ready + Config
	jRec := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms/"+roomCode+"/join", map[string]any{}, p2Hdrs)
	if jRec.Code != http.StatusOK {
		t.Fatalf("join baucua room = %d %s", jRec.Code, jRec.Body.String())
	}
	rRec := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms/"+roomCode+"/ready", map[string]any{"ready": true}, p2Hdrs)
	if rRec.Code != http.StatusOK {
		t.Fatalf("ready baucua room = %d %s", rRec.Code, rRec.Body.String())
	}
	cfgRec := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms/"+roomCode+"/config", map[string]any{
		"mode":       "classic_tet",
		"maxPlayers": 4,
		"botFill":    true,
	}, p1Hdrs)
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("config baucua room = %d %s", cfgRec.Code, cfgRec.Body.String())
	}

	// 3. Start room (fills remaining 2 seats with unique Vietnamese Tet bots)
	sRec := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms/"+roomCode+"/start", map[string]any{}, p1Hdrs)
	if sRec.Code != http.StatusOK {
		t.Fatalf("start baucua room = %d %s", sRec.Code, sRec.Body.String())
	}
	var started bauCuaRoomEnvelopeResponse
	_ = json.Unmarshal(sRec.Body.Bytes(), &started)
	if started.Room.Status != "playing" || len(started.Room.Players) != 4 || started.Room.GameState == nil {
		t.Fatalf("unexpected started baucua room: %+v", started.Room)
	}

	// 4. Play all 8 rounds through HTTP actions (bet, lock_bets, shake_reveal, next_round)
	for round := 1; round <= 8; round++ {
		if b1 := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms/"+roomCode+"/action", map[string]any{
			"type": "bet", "face": "bau", "amount": 100,
		}, p1Hdrs); b1.Code != http.StatusOK {
			t.Fatalf("round %d p1 bet = %d %s", round, b1.Code, b1.Body.String())
		}
		if b2 := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms/"+roomCode+"/action", map[string]any{
			"type": "bet", "face": "cua", "amount": 100,
		}, p2Hdrs); b2.Code != http.StatusOK {
			t.Fatalf("round %d p2 bet = %d %s", round, b2.Code, b2.Body.String())
		}
		if l2 := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms/"+roomCode+"/action", map[string]any{
			"type": "lock_bets",
		}, p2Hdrs); l2.Code != http.StatusOK {
			t.Fatalf("round %d p2 lock = %d %s", round, l2.Code, l2.Body.String())
		}
		shk := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms/"+roomCode+"/action", map[string]any{
			"type": "shake_reveal",
		}, p1Hdrs)
		if shk.Code != http.StatusOK {
			t.Fatalf("round %d shake_reveal = %d %s", round, shk.Code, shk.Body.String())
		}
		var env bauCuaRoomEnvelopeResponse
		_ = json.Unmarshal(shk.Body.Bytes(), &env)
		if round < 8 {
			if env.Room.GameState.Phase != baucua.PhaseReveal {
				t.Fatalf("round %d expected reveal phase, got %s", round, env.Room.GameState.Phase)
			}
			nxt := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms/"+roomCode+"/action", map[string]any{
				"type": "next_round",
			}, p1Hdrs)
			if nxt.Code != http.StatusOK {
				t.Fatalf("round %d next_round = %d %s", round, nxt.Code, nxt.Body.String())
			}
		} else {
			if env.Room.Status != "finished" || env.Room.VerifiedResult == nil || !env.Room.VerifiedResult.IntegrityPassed {
				t.Fatalf("expected verified finished baucua room on round 8, got status=%s verified=%+v", env.Room.Status, env.Room.VerifiedResult)
			}
		}
	}

	// 5. Verify Rematch creates successor room and lets P2 join it
	rm1 := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms/"+roomCode+"/rematch", map[string]any{}, p1Hdrs)
	if rm1.Code != http.StatusOK {
		t.Fatalf("rematch p1 = %d %s", rm1.Code, rm1.Body.String())
	}
	rm2 := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/rooms/"+roomCode+"/rematch", map[string]any{}, p2Hdrs)
	if rm2.Code != http.StatusOK {
		t.Fatalf("rematch p2 join = %d %s", rm2.Code, rm2.Body.String())
	}

	// 6. Verify Leaderboard (rankTier + 0-win mode inclusion + history) & 7-game Global Leaderboard + Profile Ranks
	lbRec := doJSON(t, mux, http.MethodGet, "/api/minigames/baucua/leaderboard?mode=classic_tet&sort=elo", nil, p1Hdrs)
	if lbRec.Code != http.StatusOK {
		t.Fatalf("baucua leaderboard = %d %s", lbRec.Code, lbRec.Body.String())
	}
	var lb mgmodel.BauCuaLeaderboardResponse
	_ = json.Unmarshal(lbRec.Body.Bytes(), &lb)
	if lb.Total != 2 || lb.MyEntry == nil || lb.MyEntry.PlayerID != p1ID.String() || lb.MyEntry.RankTier.ID == "" {
		t.Fatalf("unexpected baucua leaderboard: %+v", lb)
	}

	histRec := doJSON(t, mux, http.MethodGet, "/api/minigames/baucua/history?limit=10", nil, p1Hdrs)
	var hist bauCuaHistoryResponse
	_ = json.Unmarshal(histRec.Body.Bytes(), &hist)
	if histRec.Code != http.StatusOK || hist.Total != 1 || len(hist.Matches) != 1 || hist.Matches[0].Mode != "classic_tet" {
		t.Fatalf("unexpected baucua history: %d %+v", histRec.Code, hist)
	}

	// 7. Solo record valid & forged anti-cheat rejection
	soloOK := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/solo/record", map[string]any{
		"mode": "festival_chaos", "botDifficulty": "hard", "playerCount": 4, "roundsPlayed": 10,
		"durationSec": 95, "placement": 1, "finalCoins": 3600, "roundsWon": 6, "tripleHits": 1, "jackpotsWon": 1,
	}, p1Hdrs)
	if soloOK.Code != http.StatusOK {
		t.Fatalf("solo record valid = %d %s", soloOK.Code, soloOK.Body.String())
	}
	var soloResp bauCuaSoloRecordResponse
	_ = json.Unmarshal(soloOK.Body.Bytes(), &soloResp)
	if !soloResp.VerifiedResult.IntegrityPassed || !soloResp.VerifiedResult.RankedEligible || soloResp.EloDelta <= 0 {
		t.Fatalf("unexpected solo record response: %+v", soloResp)
	}

	soloForged := doJSON(t, mux, http.MethodPost, "/api/minigames/baucua/solo/record", map[string]any{
		"mode": "classic_tet", "playerCount": 4, "roundsPlayed": 8,
		"durationSec": 50, "placement": 1, "finalCoins": 9999999, "jackpotsWon": 2,
	}, p1Hdrs)
	if soloForged.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for forged solo baucua record, got %d %s", soloForged.Code, soloForged.Body.String())
	}

	// 8. Global Hall of Fame & Profile Ranks include baucua among all 12 games
	profRec := doJSON(t, mux, http.MethodGet, "/api/minigames/profile/ranks", nil, p1Hdrs)
	var prof mgmodel.ProfileRanksResponse
	_ = json.Unmarshal(profRec.Body.Bytes(), &prof)
	if len(prof.Games) != 12 || !prof.Games["baucua"].Ranked || prof.Games["baucua"].Matches != 2 {
		t.Fatalf("unexpected 12-game profile ranks with baucua: %+v", prof)
	}

	// 9. Member leaderboard search succeeds while anonymous/guest is blocked (401)
	lbSearch := doJSON(t, mux, http.MethodGet, "/api/minigames/baucua/leaderboard?search=baucua_challenger", nil, p1Hdrs)
	if lbSearch.Code != http.StatusOK || !strings.Contains(lbSearch.Body.String(), "baucua_challenger") {
		t.Fatalf("member missing on baucua leaderboard: %d %s", lbSearch.Code, lbSearch.Body.String())
	}
	if anonLB := doJSON(t, mux, http.MethodGet, "/api/minigames/baucua/leaderboard", nil, nil); anonLB.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anonymous baucua leaderboard, got %d", anonLB.Code)
	}
}
