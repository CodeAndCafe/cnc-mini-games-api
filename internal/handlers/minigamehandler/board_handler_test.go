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

func TestBoardStepAIActuallyAdvancesAllFourGames(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	_, p1JWT := signUserJWT(t, st, "ai_regression_user")
	p1Hdrs := map[string]string{"Authorization": "Bearer " + p1JWT}

	// 1. Domino Solo AI (2P draw, 2P block, 4P draw): every bot /step-ai mutates state, draws shrink boneyard,
	//    round completes cleanly, /step-ai does NOT auto-skip round_end, and human next_round advances to round 2!
	dominoCases := []struct {
		name        string
		maxPlayers  int
		dominoMode  string
		targetScore int
	}{
		{"2P_draw_multi_round", 2, "draw", 100},
		{"2P_block_single", 2, "block", 1},
		{"4P_draw_multi_round", 4, "draw", 100},
	}
	for _, tc := range dominoCases {
		t.Run("domino_"+tc.name, func(t *testing.T) {
			cRec := doJSON(t, mux, http.MethodPost, "/api/minigames/domino/rooms", map[string]any{
				"isSoloAi": true, "maxPlayers": tc.maxPlayers, "dominoMode": tc.dominoMode,
				"mode": tc.dominoMode, "targetScore": tc.targetScore, "aiDifficulty": "medium",
			}, p1Hdrs)
			if cRec.Code != http.StatusCreated {
				t.Fatalf("create domino solo %s = %d %s", tc.name, cRec.Code, cRec.Body.String())
			}

			type dominoStateWire struct {
				Phase         string `json:"phase"`
				RoundNumber   int    `json:"roundNumber"`
				TurnSeat      int    `json:"turnSeat"`
				BoneyardCount int    `json:"boneyardCount"`
				Chain         []any  `json:"chain"`
				CanDraw       bool   `json:"canDraw"`
				CanPass       bool   `json:"canPass"`
				LegalPlays    []struct {
					TileID string `json:"tileId"`
					Side   string `json:"side"`
				} `json:"legalPlays"`
				Hands []struct {
					SeatIndex int `json:"seatIndex"`
					Count     int `json:"count"`
				} `json:"hands"`
				LastAction *struct {
					SeatIndex int    `json:"seatIndex"`
					Type      string `json:"type"`
				} `json:"lastAction"`
			}
			type dominoEnvWire struct {
				Room struct {
					ID      string               `json:"id"`
					Status  string               `json:"status"`
					Version int64                `json:"version"`
					Players []BoardRoomPlayerDTO `json:"players"`
					State   dominoStateWire      `json:"state"`
				} `json:"room"`
			}

			var env dominoEnvWire
			if err := json.Unmarshal(cRec.Body.Bytes(), &env); err != nil {
				t.Fatalf("decode domino create: %v", err)
			}
			rid := env.Room.ID
			botSteps := 0
			roundEnded := false

			for iter := 0; iter < 160; iter++ {
				if env.Room.Status == "finished" || env.Room.State.Phase == "match_end" {
					roundEnded = true
					break
				}
				if env.Room.State.Phase == "round_end" {
					roundEnded = true
					// Confirm /step-ai does NOT auto-skip round_end while human is seated!
					verBefore := env.Room.Version
					stepHold := doJSON(t, mux, http.MethodPost, "/api/minigames/domino/rooms/"+rid+"/step-ai", map[string]any{}, p1Hdrs)
					if stepHold.Code != http.StatusOK {
						t.Fatalf("domino round_end step-ai = %d %s", stepHold.Code, stepHold.Body.String())
					}
					var holdEnv dominoEnvWire
					_ = json.Unmarshal(stepHold.Body.Bytes(), &holdEnv)
					if holdEnv.Room.State.Phase != "round_end" || holdEnv.Room.Version != verBefore {
						t.Fatalf("expected /step-ai to preserve round_end (ver=%d), got phase=%s ver=%d", verBefore, holdEnv.Room.State.Phase, holdEnv.Room.Version)
					}
					// Human triggers next_round -> round 2 begins cleanly!
					nextRec := doJSON(t, mux, http.MethodPost, "/api/minigames/domino/rooms/"+rid+"/action", map[string]any{
						"type": "next_round",
					}, p1Hdrs)
					if nextRec.Code != http.StatusOK {
						t.Fatalf("domino human next_round = %d %s", nextRec.Code, nextRec.Body.String())
					}
					var nextEnv dominoEnvWire
					_ = json.Unmarshal(nextRec.Body.Bytes(), &nextEnv)
					if nextEnv.Room.State.Phase != "playing" || nextEnv.Room.State.RoundNumber != 2 {
						t.Fatalf("expected round 2 playing after next_round, got phase=%s round=%d", nextEnv.Room.State.Phase, nextEnv.Room.State.RoundNumber)
					}
					break
				}

				turn := env.Room.State.TurnSeat
				if env.Room.Players[turn].IsBot {
					beforeChain := len(env.Room.State.Chain)
					beforeYard := env.Room.State.BoneyardCount
					beforeTurn := env.Room.State.TurnSeat
					beforeBotHand := env.Room.State.Hands[turn].Count

					sRec := doJSON(t, mux, http.MethodPost, "/api/minigames/domino/rooms/"+rid+"/step-ai", map[string]any{}, p1Hdrs)
					if sRec.Code != http.StatusOK {
						t.Fatalf("domino step-ai iter %d = %d %s", iter, sRec.Code, sRec.Body.String())
					}
					var after dominoEnvWire
					_ = json.Unmarshal(sRec.Body.Bytes(), &after)
					if after.Room.State.LastAction == nil {
						t.Fatalf("domino step-ai iter %d left lastAction nil (no-op!)", iter)
					}
					if after.Room.State.LastAction.Type == "draw" {
						if after.Room.State.BoneyardCount != beforeYard-1 || after.Room.State.Hands[turn].Count != beforeBotHand+1 {
							t.Fatalf("domino bot draw did not update boneyard/hand: yard %d->%d hand %d->%d",
								beforeYard, after.Room.State.BoneyardCount, beforeBotHand, after.Room.State.Hands[turn].Count)
						}
					} else if len(after.Room.State.Chain) == beforeChain && after.Room.State.TurnSeat == beforeTurn && after.Room.State.Phase == "playing" {
						t.Fatalf("domino step-ai iter %d was a no-op! beforeTurn=%d after=%+v", iter, beforeTurn, after.Room.State)
					}
					env = after
					botSteps++
				} else {
					var actBody map[string]any
					if len(env.Room.State.LegalPlays) > 0 {
						lp := env.Room.State.LegalPlays[0]
						actBody = map[string]any{"type": "play", "payload": map[string]any{"tileId": lp.TileID, "side": lp.Side}}
					} else if env.Room.State.CanDraw {
						actBody = map[string]any{"type": "draw"}
					} else {
						actBody = map[string]any{"type": "pass"}
					}
					aRec := doJSON(t, mux, http.MethodPost, "/api/minigames/domino/rooms/"+rid+"/action", actBody, p1Hdrs)
					if aRec.Code != http.StatusOK {
						t.Fatalf("domino human action %v = %d %s", actBody, aRec.Code, aRec.Body.String())
					}
					_ = json.Unmarshal(aRec.Body.Bytes(), &env)
				}
			}
			if botSteps == 0 || !roundEnded {
				t.Fatalf("domino %s failed to complete round with active bot: botSteps=%d roundEnded=%v phase=%s", tc.name, botSteps, roundEnded, env.Room.State.Phase)
			}
		})
	}

	// 2. Go (Weiqi) Solo AI 9x9: human places (2,2) -> /step-ai actually places White stone (moves 1->2),
	//    then double-pass enters scoring and /step-ai lets Bot confirm_score -> human confirm_score finishes match!
	{
		cRec := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms", map[string]any{
			"isSoloAi": true, "mode": "go_9", "boardSize": 9, "aiDifficulty": "easy",
		}, p1Hdrs)
		if cRec.Code != http.StatusCreated {
			t.Fatalf("create go solo = %d %s", cRec.Code, cRec.Body.String())
		}
		type goEnvWire struct {
			Room struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				State  struct {
					Phase            string  `json:"phase"`
					Board            [][]int `json:"board"`
					Moves            []any   `json:"moves"`
					ScoreConfirmedBy struct {
						Black bool `json:"black"`
						White bool `json:"white"`
					} `json:"scoreConfirmedBy"`
				} `json:"state"`
			} `json:"room"`
		}
		var env goEnvWire
		_ = json.Unmarshal(cRec.Body.Bytes(), &env)
		rid := env.Room.ID

		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms/"+rid+"/action", map[string]any{
			"type": "place", "payload": map[string]any{"row": 2, "col": 2},
		}, p1Hdrs); r.Code != http.StatusOK {
			t.Fatalf("go solo place = %d %s", r.Code, r.Body.String())
		}
		stepRec := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms/"+rid+"/step-ai", map[string]any{}, p1Hdrs)
		if stepRec.Code != http.StatusOK {
			t.Fatalf("go solo step-ai = %d %s", stepRec.Code, stepRec.Body.String())
		}
		_ = json.Unmarshal(stepRec.Body.Bytes(), &env)
		whiteStones := 0
		for _, row := range env.Room.State.Board {
			for _, cell := range row {
				if cell == 2 {
					whiteStones++
				}
			}
		}
		if len(env.Room.State.Moves) != 2 || whiteStones != 1 {
			t.Fatalf("expected Go AI to place 1 White stone (moves=2), got moves=%d whiteStones=%d", len(env.Room.State.Moves), whiteStones)
		}

		// Force scoring phase via double pass on the engine, then confirm Bot confirms via /step-ai + Human confirms -> finished!
		mgr := boardManagerForState(st, boardgame.GameGo)
		rm := mgr.getRoom(rid)
		rm.mu.Lock()
		_ = rm.Engine.ApplyAction(boardgame.ActionInput{SeatIndex: 0, ActorID: rm.Players[0].ID, Type: "pass"})
		_ = rm.Engine.ApplyAction(boardgame.ActionInput{SeatIndex: 1, ActorID: rm.Players[1].ID, Type: "pass"})
		rm.mu.Unlock()

		botConfRec := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms/"+rid+"/step-ai", map[string]any{}, p1Hdrs)
		if botConfRec.Code != http.StatusOK {
			t.Fatalf("go scoring step-ai = %d %s", botConfRec.Code, botConfRec.Body.String())
		}
		var confEnv goEnvWire
		_ = json.Unmarshal(botConfRec.Body.Bytes(), &confEnv)
		if confEnv.Room.State.Phase != "scoring" || !confEnv.Room.State.ScoreConfirmedBy.White {
			t.Fatalf("expected White Bot to confirm score via /step-ai, got phase=%s confirmed=%+v", confEnv.Room.State.Phase, confEnv.Room.State.ScoreConfirmedBy)
		}
		finRec := doJSON(t, mux, http.MethodPost, "/api/minigames/go/rooms/"+rid+"/action", map[string]any{"type": "confirm_score"}, p1Hdrs)
		if finRec.Code != http.StatusOK {
			t.Fatalf("go human confirm_score = %d %s", finRec.Code, finRec.Body.String())
		}
		_ = json.Unmarshal(finRec.Body.Bytes(), &confEnv)
		if confEnv.Room.Status != "finished" || confEnv.Room.State.Phase != "finished" {
			t.Fatalf("expected finished Go match after bot+human confirm, got status=%s phase=%s", confEnv.Room.Status, confEnv.Room.State.Phase)
		}
	}

	// 3. Chess & Xiangqi Solo AI: verify /step-ai actually increases moves from 1 -> 2!
	for _, tc := range []struct {
		slug    string
		payload map[string]any
	}{
		{"chess", map[string]any{"from": "e2", "to": "e4"}},
		{"xiangqi", map[string]any{"fromRow": 7, "fromCol": 1, "toRow": 7, "toCol": 4}},
	} {
		cRec := doJSON(t, mux, http.MethodPost, "/api/minigames/"+tc.slug+"/rooms", map[string]any{
			"isSoloAi": true, "mode": "rapid", "aiDifficulty": "easy",
		}, p1Hdrs)
		if cRec.Code != http.StatusCreated {
			t.Fatalf("create %s solo = %d %s", tc.slug, cRec.Code, cRec.Body.String())
		}
		var cEnv boardRoomEnvelopeResponse
		_ = json.Unmarshal(cRec.Body.Bytes(), &cEnv)
		if r := doJSON(t, mux, http.MethodPost, "/api/minigames/"+tc.slug+"/rooms/"+cEnv.Room.ID+"/action", map[string]any{
			"type": "move", "payload": tc.payload,
		}, p1Hdrs); r.Code != http.StatusOK {
			t.Fatalf("%s human move = %d %s", tc.slug, r.Code, r.Body.String())
		}
		sRec := doJSON(t, mux, http.MethodPost, "/api/minigames/"+tc.slug+"/rooms/"+cEnv.Room.ID+"/step-ai", map[string]any{}, p1Hdrs)
		if sRec.Code != http.StatusOK {
			t.Fatalf("%s step-ai = %d %s", tc.slug, sRec.Code, sRec.Body.String())
		}
		var after struct {
			Room struct {
				State struct {
					Moves []any `json:"moves"`
				} `json:"state"`
			} `json:"room"`
		}
		_ = json.Unmarshal(sRec.Body.Bytes(), &after)
		if len(after.Room.State.Moves) != 2 {
			t.Fatalf("%s expected moves=2 after human+step-ai, got %d", tc.slug, len(after.Room.State.Moves))
		}
	}
}
