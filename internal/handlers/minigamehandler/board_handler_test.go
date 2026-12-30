package minigamehandler

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

func TestBoardSuiteAllFourGamesRESTSSEAIAndLeaderboards(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)

	p1ID, p1JWT := signUserJWT(t, st, "atelier_master")
	p1Hdrs := map[string]string{"Authorization": "Bearer " + p1JWT}

	gRec := doJSON(t, mux, http.MethodPost, "/api/minigames/guest-session", map[string]any{"displayName": "Khách Kỳ Thủ"}, nil)
	if gRec.Code != http.StatusCreated {
		t.Fatalf("create guest = %d %s", gRec.Code, gRec.Body.String())
	}
	var guestSess guestSessionResponse
	_ = json.Unmarshal(gRec.Body.Bytes(), &guestSess)
	p2Hdrs := map[string]string{"X-Guest-Token": guestSess.GuestToken}

	// 1. Chess: Create locked room, wrong password 403, correct password join, ready, config, start, SSE stream, move e2->e4, resign, rematch
	{
		cRec := doJSON(t, mux, http.MethodPost, "/api/minigames/chess/rooms", map[string]any{
			"name": "Salon Cờ Vua", "mode": "rapid", "boardTheme": "royal_walnut", "password": "2027",
		}, p1Hdrs)
		if cRec.Code != http.StatusCreated {
			t.Fatalf("create chess room = %d %s", cRec.Code, cRec.Body.String())
		}
		var env boardRoomEnvelopeResponse
		_ = json.Unmarshal(cRec.Body.Bytes(), &env)
		if !env.Room.HasPassword || env.Room.BoardTheme != "royal_walnut" {
			t.Fatalf("unexpected chess room: %+v", env.Room)
		}
		code := env.Room.RoomCode

		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/chess/rooms/"+code+"/join", map[string]any{"password": "wrong"}, p2Hdrs); r.Code != http.StatusForbidden {
			t.Fatalf("expected 403 wrong password, got %d", r.Code)
		}
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/chess/rooms/"+code+"/join", map[string]any{"password": "2027"}, p2Hdrs); r.Code != http.StatusOK {
			t.Fatalf("join chess = %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/chess/rooms/"+code+"/ready", map[string]any{"ready": true}, p2Hdrs); r.Code != http.StatusOK {
			t.Fatalf("ready chess = %d %s", r.Code, r.Body.String())
		}
		sseRec, cancelSSE, doneSSE := startTrackedSSE(t, mux, "/api/minigames/chess/rooms/"+code+"/stream?guestToken="+url.QueryEscape(guestSess.GuestToken), nil)

		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/chess/rooms/"+code+"/start", map[string]any{"requireAllReady": true}, p1Hdrs); r.Code != http.StatusOK {
			cancelSSE()
			<-doneSSE
			t.Fatalf("start chess = %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/chess/rooms/"+code+"/action", map[string]any{
			"type": "move", "payload": map[string]any{"from": "e2", "to": "e4"},
		}, p1Hdrs); r.Code != http.StatusOK {
			cancelSSE()
			<-doneSSE
			t.Fatalf("chess move e2->e4 = %d %s", r.Code, r.Body.String())
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if strings.Contains(sseRec.BodyString(), "event: room_snapshot") {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancelSSE()
		<-doneSSE
		if !strings.Contains(sseRec.BodyString(), "event: room_snapshot") {
			t.Fatalf("expected room_snapshot SSE frame for chess, got %s", sseRec.BodyString())
		}

		resRec := doJSON(t, mux, http.MethodPost, "/api/minigames/chess/rooms/"+code+"/action", map[string]any{"type": "resign"}, p2Hdrs)
		if resRec.Code != http.StatusOK {
			t.Fatalf("chess resign = %d %s", resRec.Code, resRec.Body.String())
		}
		var finEnv boardRoomEnvelopeResponse
		_ = json.Unmarshal(resRec.Body.Bytes(), &finEnv)
		if finEnv.Room.Status != "finished" || finEnv.Room.Outcome == nil || finEnv.Room.Outcome.WinnerSeat != 0 {
			t.Fatalf("expected chess seat 0 victory, got %+v", finEnv.Room)
		}

		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/chess/rooms/"+code+"/rematch", map[string]any{}, p1Hdrs); r.Code != http.StatusOK {
			t.Fatalf("chess rematch p1 = %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/chess/rooms/"+code+"/rematch", map[string]any{}, p2Hdrs); r.Code != http.StatusOK {
			t.Fatalf("chess rematch p2 = %d %s", r.Code, r.Body.String())
		}
	}

	// 2. Xiangqi: Solo AI auto-start, Red plays central cannon (7,1)->(7,4), step-ai responds cleanly
	{
		cRec := doJSON(t, mux, http.MethodPost, "/api/minigames/xiangqi/rooms", map[string]any{
			"mode": "rapid", "isSoloAi": true, "aiDifficulty": "easy",
		}, p1Hdrs)
		if cRec.Code != http.StatusCreated {
			t.Fatalf("create xiangqi solo = %d %s", cRec.Code, cRec.Body.String())
		}
		var env boardRoomEnvelopeResponse
		_ = json.Unmarshal(cRec.Body.Bytes(), &env)
		if env.Room.Status != "playing" || len(env.Room.Players) != 2 || !env.Room.Players[1].IsBot {
			t.Fatalf("unexpected xiangqi solo room: %+v", env.Room)
		}
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/xiangqi/rooms/"+env.Room.ID+"/action", map[string]any{
			"type": "move", "payload": map[string]any{"fromRow": 7, "fromCol": 1, "toRow": 7, "toCol": 4},
		}, p1Hdrs); r.Code != http.StatusOK {
			t.Fatalf("xiangqi central cannon = %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/xiangqi/rooms/"+env.Room.ID+"/step-ai", map[string]any{}, p1Hdrs); r.Code != http.StatusOK {
			t.Fatalf("xiangqi step-ai = %d %s", r.Code, r.Body.String())
		}
	}

	// 3. Domino: 3-player room with anti-cheat viewer hand masking + quick-join + kick
	{
		q404 := doJSON(t, mux, http.MethodPost, "/api/minigames/domino/rooms/quick-join", map[string]any{}, p1Hdrs)
		if q404.Code != http.StatusNotFound {
			t.Fatalf("expected domino quick-join 404, got %d", q404.Code)
		}
		qCreate := doJSON(t, mux, http.MethodPost, "/api/minigames/domino/rooms/quick-join", map[string]any{
			"createIfNone": true, "maxPlayers": 3, "mode": "draw",
		}, p1Hdrs)
		if qCreate.Code != http.StatusCreated {
			t.Fatalf("domino quick-join create = %d %s", qCreate.Code, qCreate.Body.String())
		}
		var qEnv struct {
			Room    BoardRoomSnapshotDTO `json:"room"`
			Joined  bool                 `json:"joined"`
			Created bool                 `json:"created"`
		}
		_ = json.Unmarshal(qCreate.Body.Bytes(), &qEnv)
		if !qEnv.Created || qEnv.Room.MaxPlayers != 3 {
			t.Fatalf("unexpected domino quick-join payload: %+v", qEnv)
		}
		qJoin := doJSON(t, mux, http.MethodPost, "/api/minigames/domino/rooms/quick-join", map[string]any{}, p2Hdrs)
		if qJoin.Code != http.StatusOK {
			t.Fatalf("domino quick-join p2 = %d %s", qJoin.Code, qJoin.Body.String())
		}
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/domino/rooms/"+qEnv.Room.ID+"/start", map[string]any{"fillBots": true}, p1Hdrs); r.Code != http.StatusOK {
			t.Fatalf("start domino 3P = %d %s", r.Code, r.Body.String())
		}
		// Fetch as P1 -> verify P2's tiles are masked (hidden) during playing!
		p1Get := doJSON(t, mux, http.MethodGet, "/api/minigames/domino/rooms/"+qEnv.Room.ID, nil, p1Hdrs)
		var p1Snap struct {
			Room struct {
				State struct {
					Hands []struct {
						SeatIndex int   `json:"seatIndex"`
						Count     int   `json:"count"`
						Tiles     []any `json:"tiles"`
					} `json:"hands"`
				} `json:"state"`
			} `json:"room"`
		}
		_ = json.Unmarshal(p1Get.Body.Bytes(), &p1Snap)
		if len(p1Snap.Room.State.Hands) != 3 || len(p1Snap.Room.State.Hands[0].Tiles) == 0 || len(p1Snap.Room.State.Hands[1].Tiles) != 0 {
			t.Fatalf("domino anti-cheat hand masking failed: %+v", p1Snap.Room.State.Hands)
		}
	}

	// 4. Go (Weiqi): 9x9 PvP -> place stone, double pass -> scoring phase -> confirm_score -> finished!
	{
		cRec := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms", map[string]any{
			"mode": "go_9", "boardSize": 9, "komi": 6.5,
		}, p1Hdrs)
		if cRec.Code != http.StatusCreated {
			t.Fatalf("create go room = %d %s", cRec.Code, cRec.Body.String())
		}
		var env boardRoomEnvelopeResponse
		_ = json.Unmarshal(cRec.Body.Bytes(), &env)
		rid := env.Room.ID
		doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms/"+rid+"/join", map[string]any{}, p2Hdrs)
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms/"+rid+"/start", map[string]any{}, p1Hdrs); r.Code != http.StatusOK {
			t.Fatalf("start go room = %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms/"+rid+"/action", map[string]any{
			"type": "place", "payload": map[string]any{"row": 2, "col": 2},
		}, p1Hdrs); r.Code != http.StatusOK {
			t.Fatalf("go place (2,2) = %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms/"+rid+"/action", map[string]any{"type": "pass"}, p2Hdrs); r.Code != http.StatusOK {
			t.Fatalf("go pass p2 = %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms/"+rid+"/action", map[string]any{"type": "pass"}, p1Hdrs); r.Code != http.StatusOK {
			t.Fatalf("go pass p1 -> scoring = %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms/"+rid+"/action", map[string]any{"type": "confirm_score"}, p1Hdrs); r.Code != http.StatusOK {
			t.Fatalf("go confirm p1 = %d %s", r.Code, r.Body.String())
		}
		finRec := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms/"+rid+"/action", map[string]any{"type": "confirm_score"}, p2Hdrs)
		if finRec.Code != http.StatusOK {
			t.Fatalf("go confirm p2 = %d %s", finRec.Code, finRec.Body.String())
		}
		var finEnv boardRoomEnvelopeResponse
		_ = json.Unmarshal(finRec.Body.Bytes(), &finEnv)
		if finEnv.Room.Status != "finished" || finEnv.Room.Outcome == nil || !finEnv.Room.Outcome.Finished {
			t.Fatalf("expected finished Go match after double confirm, got %+v", finEnv.Room)
		}
	}

	// 5. Solo record + per-game Leaderboard + History + 12-game Lobby + 12-game Global Hall of Fame & Profile Ranks
	for _, slug := range boardgame.AllSlugs {
		sRec := doJSON(t, mux, http.MethodPost, "/api/minigames/"+string(slug)+"/solo/record", map[string]any{
			"aiDifficulty": "medium", "durationSeconds": 120, "outcome": "win", "score": 100,
		}, p1Hdrs)
		if sRec.Code != http.StatusOK {
			t.Fatalf("%s solo/record = %d %s", slug, sRec.Code, sRec.Body.String())
		}
		lbRec := doJSON(t, mux, http.MethodGet, "/api/minigames/"+string(slug)+"/leaderboard", nil, p1Hdrs)
		if lbRec.Code != http.StatusOK {
			t.Fatalf("%s leaderboard = %d %s", slug, lbRec.Code, lbRec.Body.String())
		}
		var lb mgmodel.BoardLeaderboardResponse
		_ = json.Unmarshal(lbRec.Body.Bytes(), &lb)
		if lb.MyEntry == nil || lb.MyEntry.PlayerID != p1ID.String() || lb.MyEntry.Wins < 1 {
			t.Fatalf("%s unexpected leaderboard myEntry: %+v", slug, lb)
		}
		hRec := doJSON(t, mux, http.MethodGet, "/api/minigames/"+string(slug)+"/history", nil, p1Hdrs)
		var hist boardHistoryResponse
		_ = json.Unmarshal(hRec.Body.Bytes(), &hist)
		if hRec.Code != http.StatusOK || hist.Total < 1 {
			t.Fatalf("%s history failed: %d %+v", slug, hRec.Code, hist)
		}
	}

	// Verify optional JSON aliases (result, movesCount, durationSec) on /solo/record
	aliasRec := doJSON(t, mux, http.MethodPost, "/api/minigames/chess/solo/record", map[string]any{
		"aiDifficulty": "medium", "durationSec": 180, "result": "draw", "movesCount": 42, "score": 50,
	}, p1Hdrs)
	if aliasRec.Code != http.StatusOK {
		t.Fatalf("chess solo/record alias = %d %s", aliasRec.Code, aliasRec.Body.String())
	}
	var aliasResp boardSoloRecordResponse
	_ = json.Unmarshal(aliasRec.Body.Bytes(), &aliasResp)
	if aliasResp.LeaderboardEntry == nil || aliasResp.LeaderboardEntry.Draws < 1 {
		t.Fatalf("expected chess draw recorded via result alias, got %+v", aliasResp)
	}

	// Lobby summary contains all 12 games
	lobbyRec := doJSON(t, mux, http.MethodGet, "/api/minigames/lobby", nil, p1Hdrs)
	var lobby ArcadeLobbySummaryDTO
	_ = json.Unmarshal(lobbyRec.Body.Bytes(), &lobby)
	if len(lobby.Games) != 12 {
		t.Fatalf("expected 12 games in lobby summary, got %d", len(lobby.Games))
	}

	// Profile ranks contains all 12 games and ranks P1 in all 4 board games
	profRec := doJSON(t, mux, http.MethodGet, "/api/minigames/profile/ranks", nil, p1Hdrs)
	var prof mgmodel.ProfileRanksResponse
	_ = json.Unmarshal(profRec.Body.Bytes(), &prof)
	if len(prof.Games) != 12 {
		t.Fatalf("expected 12 games in profile ranks, got %d", len(prof.Games))
	}
	for _, slug := range boardgame.AllSlugs {
		if !prof.Games[string(slug)].Ranked || prof.Games[string(slug)].Matches < 1 {
			t.Fatalf("expected P1 ranked in %s, got %+v", slug, prof.Games[string(slug)])
		}
	}

	// Guest rename + claim propagates across board leaderboards
	if r := doJSON(t, mux, http.MethodPatch, "/api/minigames/guest-session", map[string]any{"displayName": "Kỳ Thủ Mới"}, p2Hdrs); r.Code != http.StatusOK {
		t.Fatalf("rename guest = %d %s", r.Code, r.Body.String())
	}
	lbSearch := doJSON(t, mux, http.MethodGet, "/api/minigames/chess/leaderboard?search=K%E1%BB%B3+Th%E1%BB%A7+M%E1%BB%9Bi", nil, nil)
	if lbSearch.Code != http.StatusOK || !strings.Contains(lbSearch.Body.String(), "Kỳ Thủ Mới") {
		t.Fatalf("renamed guest missing on chess leaderboard: %d %s", lbSearch.Code, lbSearch.Body.String())
	}
	_, claimJWT := signUserJWT(t, st, "board_claimed_user")
	clRec := doJSON(t, mux, http.MethodPost, "/api/minigames/guest-session/claim", map[string]any{"guestToken": guestSess.GuestToken}, map[string]string{"Authorization": "Bearer " + claimJWT})
	var clResp claimGuestResponse
	_ = json.Unmarshal(clRec.Body.Bytes(), &clResp)
	if clRec.Code != http.StatusOK || !clResp.Claimed || clResp.MergedGames < 2 {
		t.Fatalf("expected >=2 merged board games (chess + go) on claim, got %d %+v", clRec.Code, clResp)
	}
}
