package minigamehandler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

type sevenGameSpec struct {
	name             string
	basePath         string
	createWaitingReq map[string]any
	createSoloReq    map[string]any
	joinReq          map[string]any
	startReq         map[string]any
}

var allSevenLobbyGames = []sevenGameSpec{
	{
		name:             "monopoly",
		basePath:         "/api/minigames/monopoly/rooms",
		createWaitingReq: map[string]any{"mode": "online_pvp", "maxPlayers": 4},
		createSoloReq:    map[string]any{"mode": "solo_ai", "maxPlayers": 2},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
	{
		name:             "gunny",
		basePath:         "/api/minigames/gunny/rooms",
		createWaitingReq: map[string]any{"mode": "online_pvp", "mapId": "bridge", "maxPlayers": 4},
		createSoloReq:    map[string]any{"mode": "solo_pvp", "mapId": "bridge", "maxPlayers": 2, "autoStart": false},
		joinReq:          map[string]any{"team": 2},
		startReq:         map[string]any{},
	},
	{
		name:             "uno",
		basePath:         "/api/minigames/uno/rooms",
		createWaitingReq: map[string]any{"mode": "classic", "maxPlayers": 4},
		createSoloReq:    map[string]any{"mode": "classic", "maxPlayers": 2, "isSoloAi": true, "autoStart": false},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
	{
		name:             "kittens",
		basePath:         "/api/minigames/kittens/rooms",
		createWaitingReq: map[string]any{"mode": "classic", "maxPlayers": 4},
		createSoloReq:    map[string]any{"mode": "classic", "maxPlayers": 2, "isSoloAi": true, "autoStart": false},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
	{
		name:             "bomber",
		basePath:         "/api/minigames/bomber/rooms",
		createWaitingReq: map[string]any{"mode": "online_pvp", "mapId": "cafe_plaza", "maxPlayers": 4},
		createSoloReq:    map[string]any{"mode": "ai_battle", "mapId": "cafe_plaza", "maxPlayers": 2, "isSoloAi": true, "autoStart": false},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
	{
		name:             "ludo",
		basePath:         "/api/minigames/ludo/rooms",
		createWaitingReq: map[string]any{"mode": "classic_vn", "maxPlayers": 4},
		createSoloReq:    map[string]any{"mode": "classic_vn", "maxPlayers": 2, "isSoloAi": true, "autoStart": false},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
	{
		name:             "baucua",
		basePath:         "/api/minigames/baucua/rooms",
		createWaitingReq: map[string]any{"mode": "quick_tet", "maxPlayers": 4},
		createSoloReq:    map[string]any{"mode": "quick_tet", "maxPlayers": 2, "isSoloAi": true},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
	{
		name:             "skygarden",
		basePath:         "/api/minigames/skygarden/rooms",
		createWaitingReq: map[string]any{"mode": "harvest_festival", "maxPlayers": 4},
		createSoloReq:    map[string]any{"mode": "harvest_festival", "maxPlayers": 2, "isSoloAi": true},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
}

func cloneBody(src map[string]any, overrides map[string]any) map[string]any {
	out := make(map[string]any, len(src)+len(overrides))
	for k, v := range src {
		out[k] = v
	}
	for k, v := range overrides {
		out[k] = v
	}
	return out
}

func forceFinishAnyGameRoom(st *state.AppState, gameName, roomID string) {
	switch gameName {
	case "monopoly", "gunny", "uno", "kittens":
		forceFinishRoomForGame(st, gameName, roomID)
	case "bomber":
		mgr := bomberManagerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.Phase = bomber.PhaseMatchOver
		rm.Game.WinnerID = rm.Game.Players[0].ID
		persistCompletedBomberMatchIfNeeded(context.Background(), st, mgr, rm)
		rm.mu.Unlock()
	case "ludo":
		mgr := ludoManagerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.Phase = ludo.PhaseMatchOver
		rm.Game.WinnerID = rm.Game.Players[0].ID
		persistCompletedLudoMatchIfNeeded(context.Background(), st, mgr, rm)
		rm.mu.Unlock()
	case "baucua":
		mgr := bauCuaManagerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.Phase = baucua.PhaseMatchOver
		rm.Game.WinnerID = rm.Game.Players[0].ID
		persistCompletedBauCuaMatchIfNeeded(context.Background(), st, mgr, rm)
		rm.mu.Unlock()
	case "skygarden":
		mgr := skyGardenManagerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.Finish("time_up", time.Now().Unix())
		persistCompletedSkyGardenMatchIfNeeded(context.Background(), st, mgr, rm)
		rm.mu.Unlock()
	}
}

func TestArcadeLobbySummaryAndSSEStreamAllSevenGames(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	p1 := createTestGuest(t, mux, "LobbySummaryHost")
	p2 := createTestGuest(t, mux, "LobbySummaryGuest")
	p1Hdrs := map[string]string{guestTokenHeader: p1.GuestToken}
	p2Hdrs := map[string]string{guestTokenHeader: p2.GuestToken}

	// 1. Anonymous GET /api/minigames/lobby returns all 7 game keys with zeros and [] myRooms.
	recAnon := doJSON(t, mux, http.MethodGet, "/api/minigames/lobby", nil, nil)
	if recAnon.Code != http.StatusOK {
		t.Fatalf("GET /api/minigames/lobby anon = %d %s", recAnon.Code, recAnon.Body.String())
	}
	if !strings.Contains(recAnon.Body.String(), `"myRooms":[]`) {
		t.Fatalf("expected myRooms as empty JSON array [], got %s", recAnon.Body.String())
	}
	var anonSummary ArcadeLobbySummaryDTO
	if err := json.Unmarshal(recAnon.Body.Bytes(), &anonSummary); err != nil {
		t.Fatalf("decode anon summary: %v", err)
	}
	for _, key := range arcadeLobbyGameOrder {
		if _, ok := anonSummary.Games[key]; !ok {
			t.Fatalf("missing game key %q in lobby summary", key)
		}
	}
	if anonSummary.TotalOpenRooms != 0 || anonSummary.TotalOnlinePlayers != 0 {
		t.Fatalf("expected empty summary totals, got %+v", anonSummary)
	}

	// 2. Start lobby SSE stream authenticated as p1 -> receives initial lobby_update.
	ctx, cancel := context.WithCancel(context.Background())
	sseRec := newThreadSafeRecorder()
	sseReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "/api/minigames/lobby/stream?guestToken="+url.QueryEscape(p1.GuestToken), nil)
	sseDone := make(chan struct{})
	go func() {
		defer close(sseDone)
		mux.ServeHTTP(sseRec, sseReq)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(sseRec.BodyString(), "event: lobby_update") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(sseRec.BodyString(), "event: lobby_update") {
		cancel()
		<-sseDone
		t.Fatalf("expected initial event: lobby_update on /api/minigames/lobby/stream, got %q", sseRec.BodyString())
	}

	// 3. Create one public waiting room in each of the 8 games (monopoly locked with password).
	createdIDs := make(map[string]string, 8)
	for _, g := range allSevenLobbyGames {
		body := cloneBody(g.createWaitingReq, nil)
		if g.name == "monopoly" {
			body["password"] = "7788"
		}
		rec := doJSON(t, mux, http.MethodPost, g.basePath, body, p1Hdrs)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s = %d %s", g.name, rec.Code, rec.Body.String())
		}
		env := decodeGenericRoomEnvelope(t, rec.Body.Bytes())
		createdIDs[g.name] = env.ID
	}

	// Also create a private room & a solo AI room by p2 -> neither should increase openRooms!
	doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms", map[string]any{"mode": "classic", "isPrivate": true}, p2Hdrs)
	doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms", map[string]any{"mode": "solo_ai", "maxPlayers": 2}, p2Hdrs)

	recP1 := doJSON(t, mux, http.MethodGet, "/api/minigames/lobby", nil, p1Hdrs)
	var p1Summary ArcadeLobbySummaryDTO
	if err := json.Unmarshal(recP1.Body.Bytes(), &p1Summary); err != nil {
		t.Fatalf("decode p1 summary: %v", err)
	}
	if p1Summary.TotalOpenRooms != 8 {
		t.Fatalf("expected totalOpenRooms=8 (excluding private & solo), got %d (%+v)", p1Summary.TotalOpenRooms, p1Summary.Games)
	}
	if p1Summary.TotalOnlinePlayers != 10 {
		t.Fatalf("expected totalOnlinePlayers=10 (8 p1 + 2 p2), got %d", p1Summary.TotalOnlinePlayers)
	}
	if len(p1Summary.MyRooms) != 8 {
		t.Fatalf("expected 8 myRooms for p1, got %d", len(p1Summary.MyRooms))
	}
	foundLockedMonopoly := false
	for _, mr := range p1Summary.MyRooms {
		if mr.Game == "monopoly" && mr.HasPassword && mr.IsHost && mr.RoomID == createdIDs["monopoly"] {
			foundLockedMonopoly = true
		}
	}
	if !foundLockedMonopoly {
		t.Fatalf("expected password-locked monopoly room in p1 myRooms, got %+v", p1Summary.MyRooms)
	}

	// Verify lobby SSE stream received live updates showing totalOpenRooms:8.
	waitDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(waitDeadline) {
		if strings.Contains(sseRec.BodyString(), `"totalOpenRooms":8`) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	cancel()
	<-sseDone
	if !strings.Contains(sseRec.BodyString(), `"totalOpenRooms":8`) {
		t.Fatalf("expected lobby SSE stream to push totalOpenRooms:8, got:\n%s", sseRec.BodyString())
	}
}

func TestQuickJoinAllSevenGames(t *testing.T) {
	for _, g := range allSevenLobbyGames {
		t.Run(g.name, func(t *testing.T) {
			st := newTestState(t)
			mux := newTestMux(st)
			hostA := createTestGuest(t, mux, "QJHostA")
			hostB := createTestGuest(t, mux, "QJHostB")
			soloOwner := createTestGuest(t, mux, "QJSoloOwner")
			creator := createTestGuest(t, mux, "QJCreator")
			joiner1 := createTestGuest(t, mux, "QJJoiner1")
			joiner2 := createTestGuest(t, mux, "QJJoiner2")
			hA := map[string]string{guestTokenHeader: hostA.GuestToken}
			hB := map[string]string{guestTokenHeader: hostB.GuestToken}
			hSolo := map[string]string{guestTokenHeader: soloOwner.GuestToken}
			hCreator := map[string]string{guestTokenHeader: creator.GuestToken}
			hJ1 := map[string]string{guestTokenHeader: joiner1.GuestToken}
			hJ2 := map[string]string{guestTokenHeader: joiner2.GuestToken}

			// Create private, password-protected, and solo rooms -> none eligible for quick-join!
			doJSON(t, mux, http.MethodPost, g.basePath, cloneBody(g.createWaitingReq, map[string]any{"isPrivate": true}), hA)
			doJSON(t, mux, http.MethodPost, g.basePath, cloneBody(g.createWaitingReq, map[string]any{"password": "9999"}), hB)
			doJSON(t, mux, http.MethodPost, g.basePath, g.createSoloReq, hSolo)

			// 1. Quick-join without createIfNone -> 404 JSON { "error": "Hiện chưa có phòng công khai đang chờ" }
			rec404 := doJSON(t, mux, http.MethodPost, g.basePath+"/quick-join", map[string]any{}, hJ2)
			if rec404.Code != http.StatusNotFound {
				t.Fatalf("quick-join 404 = %d %s", rec404.Code, rec404.Body.String())
			}
			var errBody map[string]any
			_ = json.Unmarshal(rec404.Body.Bytes(), &errBody)
			if errBody["error"] != quickJoinNotFoundMsg {
				t.Fatalf("expected error=%q, got %+v", quickJoinNotFoundMsg, errBody)
			}

			// 2. Quick-join with createIfNone=true (fresh caller) -> 201 Created { room, joined: true, created: true }
			recCreate := doJSON(t, mux, http.MethodPost, g.basePath+"/quick-join", map[string]any{"createIfNone": true}, hCreator)
			if recCreate.Code != http.StatusCreated {
				t.Fatalf("quick-join createIfNone = %d %s", recCreate.Code, recCreate.Body.String())
			}
			var qjCreated struct {
				Room    genericRoom `json:"room"`
				Joined  bool        `json:"joined"`
				Created bool        `json:"created"`
			}
			_ = json.Unmarshal(recCreate.Body.Bytes(), &qjCreated)
			if !qjCreated.Joined || !qjCreated.Created || qjCreated.Room.ID == "" || qjCreated.Room.Status != "waiting" {
				t.Fatalf("unexpected createIfNone payload: %+v", qjCreated)
			}
			roomA := qjCreated.Room.ID

			// 3. Create public Room B (by hostB, auto-deleting hostB's prior locked waiting room) and joiner1 joins Room B (2 humans vs Room A's 1 human).
			recRoomB := doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, hB)
			roomB := decodeGenericRoomEnvelope(t, recRoomB.Body.Bytes()).ID
			if r := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomB+"/join", g.joinReq, hJ1); r.Code != http.StatusOK {
				t.Fatalf("joiner1 join roomB = %d %s", r.Code, r.Body.String())
			}

			// 4. joiner2 quick-joins -> MUST pick fuller Room B (2 humans > Room A's 1 human)!
			recJoin := doJSON(t, mux, http.MethodPost, g.basePath+"/quick-join", map[string]any{}, hJ2)
			if recJoin.Code != http.StatusOK {
				t.Fatalf("quick-join fuller room = %d %s", recJoin.Code, recJoin.Body.String())
			}
			var qjJoined struct {
				Room    genericRoom `json:"room"`
				Joined  bool        `json:"joined"`
				Created bool        `json:"created"`
			}
			_ = json.Unmarshal(recJoin.Body.Bytes(), &qjJoined)
			if !qjJoined.Joined || qjJoined.Created || qjJoined.Room.ID != roomB || len(qjJoined.Room.Players) != 3 {
				t.Fatalf("expected quick-join to pick fuller roomB=%s (3 players), got %+v (roomA=%s)", roomB, qjJoined, roomA)
			}

			// 5. Already-seated caller calling quick-join returns their existing waiting room (200, created=false).
			recSeated := doJSON(t, mux, http.MethodPost, g.basePath+"/quick-join", map[string]any{}, hCreator)
			if recSeated.Code != http.StatusOK {
				t.Fatalf("quick-join already seated = %d %s", recSeated.Code, recSeated.Body.String())
			}
			var qjSeated struct {
				Room    genericRoom `json:"room"`
				Joined  bool        `json:"joined"`
				Created bool        `json:"created"`
			}
			_ = json.Unmarshal(recSeated.Body.Bytes(), &qjSeated)
			if !qjSeated.Joined || qjSeated.Created || qjSeated.Room.ID != roomA {
				t.Fatalf("expected already-seated creator to get roomA=%s, got %+v", roomA, qjSeated)
			}
		})
	}
}

func TestRoomPasswordNameSanitizationAndConfigClearAllSevenGames(t *testing.T) {
	for _, g := range allSevenLobbyGames {
		t.Run(g.name, func(t *testing.T) {
			st := newTestState(t)
			mux := newTestMux(st)
			host := createTestGuest(t, mux, "PwHost")
			guest := createTestGuest(t, mux, "PwGuest")
			guest2 := createTestGuest(t, mux, "PwGuest2")
			hHost := map[string]string{guestTokenHeader: host.GuestToken}
			hGuest := map[string]string{guestTokenHeader: guest.GuestToken}
			hGuest2 := map[string]string{guestTokenHeader: guest2.GuestToken}

			recCreate := doJSON(t, mux, http.MethodPost, g.basePath, cloneBody(g.createWaitingReq, map[string]any{
				"name":     "  Phòng VIP " + g.name + "  ",
				"password": "  4321  ",
			}), hHost)
			if recCreate.Code != http.StatusCreated {
				t.Fatalf("create locked %s = %d %s", g.name, recCreate.Code, recCreate.Body.String())
			}
			raw := recCreate.Body.String()
			if strings.Contains(raw, "4321") {
				t.Fatalf("room JSON leaked raw password: %s", raw)
			}
			if !strings.Contains(raw, `"hasPassword":true`) {
				t.Fatalf("expected hasPassword:true in snapshot, got %s", raw)
			}
			if !strings.Contains(raw, `"name":"Phòng VIP `+g.name+`"`) {
				t.Fatalf("expected sanitized room name in snapshot, got %s", raw)
			}
			roomID := decodeGenericRoomEnvelope(t, recCreate.Body.Bytes()).ID

			// Wrong or missing password -> 403 JSON { "error": "Mật khẩu phòng không đúng" }
			recWrong := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/join", cloneBody(g.joinReq, map[string]any{"password": "0000"}), hGuest)
			if recWrong.Code != http.StatusForbidden {
				t.Fatalf("wrong password = %d %s, want 403", recWrong.Code, recWrong.Body.String())
			}
			var errBody map[string]any
			_ = json.Unmarshal(recWrong.Body.Bytes(), &errBody)
			if errBody["error"] != wrongRoomPasswordMsg {
				t.Fatalf("expected error=%q, got %+v", wrongRoomPasswordMsg, errBody)
			}

			// Correct password -> 200 OK
			recOK := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/join", cloneBody(g.joinReq, map[string]any{"password": "4321"}), hGuest)
			if recOK.Code != http.StatusOK {
				t.Fatalf("correct password join = %d %s", recOK.Code, recOK.Body.String())
			}

			// Already-seated guest rejoining without password -> 200 OK
			recRejoin := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/join", g.joinReq, hGuest)
			if recRejoin.Code != http.StatusOK {
				t.Fatalf("already-seated rejoin without password = %d %s", recRejoin.Code, recRejoin.Body.String())
			}

			// Host clears password and renames room via /config -> hasPassword becomes false
			recCfg := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/config", map[string]any{
				"name":          "Phòng Mới",
				"clearPassword": true,
			}, hHost)
			if recCfg.Code != http.StatusOK {
				t.Fatalf("config clearPassword = %d %s", recCfg.Code, recCfg.Body.String())
			}
			if !strings.Contains(recCfg.Body.String(), `"hasPassword":false`) || !strings.Contains(recCfg.Body.String(), `"name":"Phòng Mới"`) {
				t.Fatalf("expected cleared password and new name, got %s", recCfg.Body.String())
			}

			// Guest2 can now join without password -> 200 OK
			recJoin2 := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/join", g.joinReq, hGuest2)
			if recJoin2.Code != http.StatusOK {
				t.Fatalf("join after clearPassword = %d %s", recJoin2.Code, recJoin2.Body.String())
			}
		})
	}
}

func TestReadyToggleStartGateAndHostKickSSEAllSevenGames(t *testing.T) {
	for _, g := range allSevenLobbyGames {
		t.Run(g.name, func(t *testing.T) {
			st := newTestState(t)
			mux := newTestMux(st)
			host := createTestGuest(t, mux, "KickHost")
			p2 := createTestGuest(t, mux, "KickGuest")
			outsider := createTestGuest(t, mux, "KickOutsider")
			hHost := map[string]string{guestTokenHeader: host.GuestToken}
			hP2 := map[string]string{guestTokenHeader: p2.GuestToken}
			hOut := map[string]string{guestTokenHeader: outsider.GuestToken}

			roomID := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, hHost).Body.Bytes()).ID
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/join", g.joinReq, hP2)

			// 1. Ready toggle
			recFalse := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/ready", map[string]any{"ready": false}, hP2)
			if recFalse.Code != http.StatusOK {
				t.Fatalf("ready false = %d %s", recFalse.Code, recFalse.Body.String())
			}
			// Outsider ready -> 403
			if r := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/ready", map[string]any{"ready": true}, hOut); r.Code != http.StatusForbidden {
				t.Fatalf("outsider ready = %d, want 403", r.Code)
			}

			// Optional requireAllReady=true blocks /start when P2 is not ready!
			recBlocked := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/start", cloneBody(g.startReq, map[string]any{"requireAllReady": true}), hHost)
			if recBlocked.Code != http.StatusConflict {
				t.Fatalf("start requireAllReady with unready player = %d %s, want 409", recBlocked.Code, recBlocked.Body.String())
			}

			// Toggle ready true -> verify response
			recTrue := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/ready", map[string]any{"ready": true}, hP2)
			if recTrue.Code != http.StatusOK {
				t.Fatalf("ready true = %d %s", recTrue.Code, recTrue.Body.String())
			}

			// 2. Kick authorization & edge cases
			if r := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/kick", map[string]any{"actorId": host.Profile.ID}, hP2); r.Code != http.StatusForbidden {
				t.Fatalf("non-host kick = %d, want 403", r.Code)
			}
			if r := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/kick", map[string]any{"actorId": host.Profile.ID}, hHost); r.Code != http.StatusBadRequest {
				t.Fatalf("host self-kick = %d, want 400", r.Code)
			}
			if r := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/kick", map[string]any{"actorId": outsider.Profile.ID}, hHost); r.Code != http.StatusNotFound {
				t.Fatalf("kick missing target = %d, want 404", r.Code)
			}

			// 3. Attach P2 SSE stream -> host kicks P2 -> P2 receives event: room_kicked + updated state_update!
			p2SSE, cancelP2, doneP2 := startTrackedSSE(t, mux, g.basePath+"/"+roomID+"/stream?guestToken="+url.QueryEscape(p2.GuestToken), nil)
			recKick := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/kick", map[string]any{"actorId": p2.Profile.ID}, hHost)
			if recKick.Code != http.StatusOK {
				cancelP2()
				<-doneP2
				t.Fatalf("host kick P2 = %d %s", recKick.Code, recKick.Body.String())
			}
			afterKick := decodeGenericRoomEnvelope(t, recKick.Body.Bytes())
			if len(afterKick.Players) != 1 || afterKick.Players[0].ID != host.Profile.ID {
				cancelP2()
				<-doneP2
				t.Fatalf("expected only host remaining after kick, got %+v", afterKick.Players)
			}

			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if strings.Contains(p2SSE.BodyString(), "event: room_kicked") && strings.Contains(p2SSE.BodyString(), "event: state_update") {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			cancelP2()
			<-doneP2
			sseRaw := p2SSE.BodyString()
			if !strings.Contains(sseRaw, "event: room_kicked") || !strings.Contains(sseRaw, p2.Profile.ID) || !strings.Contains(sseRaw, defaultKickReasonVi) {
				t.Fatalf("expected room_kicked SSE with kickedActorId & reason, got:\n%s", sseRaw)
			}

			// 4. Rejoin P2, set ready=false, verify default /start (requireAllReady omitted) does NOT block!
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/join", g.joinReq, hP2)
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/ready", map[string]any{"ready": false}, hP2)
			recStart := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/start", g.startReq, hHost)
			if recStart.Code != http.StatusOK {
				t.Fatalf("default /start with unready player = %d %s, want 200", recStart.Code, recStart.Body.String())
			}
		})
	}
}

func TestMonopolyConfigAndGunnyDefaultNameConfig(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	host := createTestGuest(t, mux, "CfgHost")
	guest := createTestGuest(t, mux, "CfgGuest")
	hHost := map[string]string{guestTokenHeader: host.GuestToken}
	hGuest := map[string]string{guestTokenHeader: guest.GuestToken}

	// Monopoly /config
	recM := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms", map[string]any{
		"mode":       "online_pvp",
		"maxPlayers": 4,
		"tokenId":    "dragon",
	}, hHost)
	var mEnv roomEnvelopeResponse
	_ = json.Unmarshal(recM.Body.Bytes(), &mEnv)
	mID := mEnv.Room.ID
	doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+mID+"/join", map[string]any{"tokenId": "nonla"}, hGuest)

	recMCfg := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+mID+"/config", map[string]any{
		"name":          "Tỷ Phú Sài Gòn",
		"mode":          "online_mixed",
		"maxPlayers":    3,
		"isPrivate":     true,
		"password":      "8888",
		"botDifficulty": "hard",
		"tokenId":       "lotus",
	}, hHost)
	if recMCfg.Code != http.StatusOK {
		t.Fatalf("monopoly host config = %d %s", recMCfg.Code, recMCfg.Body.String())
	}
	var mAfter roomEnvelopeResponse
	_ = json.Unmarshal(recMCfg.Body.Bytes(), &mAfter)
	if mAfter.Room.Name != "Tỷ Phú Sài Gòn" || mAfter.Room.Mode != "online_mixed" || mAfter.Room.MaxPlayers != 3 ||
		!mAfter.Room.IsPrivate || !mAfter.Room.HasPassword || mAfter.Room.BotDifficulty != "hard" || mAfter.Room.Players[0].TokenID != "lotus" {
		t.Fatalf("unexpected monopoly room after host config: %+v", mAfter.Room)
	}

	// Non-host updates own unused token + ready, cannot overwrite host settings or steal host token.
	recGuestCfg := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+mID+"/config", map[string]any{
		"name":       "Hacked",
		"isPrivate":  false,
		"tokenId":    "lotus", // taken by host -> ignored
		"ready":      false,
		"maxPlayers": 2,
	}, hGuest)
	if recGuestCfg.Code != http.StatusOK {
		t.Fatalf("monopoly guest config = %d %s", recGuestCfg.Code, recGuestCfg.Body.String())
	}
	var mGuestAfter roomEnvelopeResponse
	_ = json.Unmarshal(recGuestCfg.Body.Bytes(), &mGuestAfter)
	if mGuestAfter.Room.Name != "Tỷ Phú Sài Gòn" || !mGuestAfter.Room.IsPrivate || mGuestAfter.Room.MaxPlayers != 3 ||
		mGuestAfter.Room.Players[1].TokenID != "nonla" || mGuestAfter.Room.Players[1].Ready {
		t.Fatalf("guest mutated host fields or stole token: %+v", mGuestAfter.Room)
	}

	// Gunny default name & /config alias
	recG := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms", map[string]any{
		"mode":       "online_pvp",
		"mapId":      "bridge",
		"maxPlayers": 2,
	}, hHost)
	var gEnv gunnyRoomEnvelopeResponse
	_ = json.Unmarshal(recG.Body.Bytes(), &gEnv)
	if gEnv.Room.Name != "Đấu Trường Gunny "+gEnv.Room.RoomCode {
		t.Fatalf("expected default Gunny room name, got %q", gEnv.Room.Name)
	}
	recGCfg := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+gEnv.Room.ID+"/config", map[string]any{
		"name":          "Pháo Đài Đỉnh Cao",
		"isPrivate":     true,
		"password":      "pin99",
		"botDifficulty": "hard",
	}, hHost)
	if recGCfg.Code != http.StatusOK {
		t.Fatalf("gunny /config = %d %s", recGCfg.Code, recGCfg.Body.String())
	}
	var gAfter gunnyRoomEnvelopeResponse
	_ = json.Unmarshal(recGCfg.Body.Bytes(), &gAfter)
	if gAfter.Room.Name != "Pháo Đài Đỉnh Cao" || !gAfter.Room.IsPrivate || !gAfter.Room.HasPassword || gAfter.Room.BotDifficulty != "hard" {
		t.Fatalf("unexpected gunny room after /config: %+v", gAfter.Room)
	}
}

func TestBomberStepAISecurityGuardAndSoloFilterHygiene(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	host := createTestGuest(t, mux, "SecHost")
	outsider := createTestGuest(t, mux, "SecOutsider")
	hHost := map[string]string{guestTokenHeader: host.GuestToken}
	hOut := map[string]string{guestTokenHeader: outsider.GuestToken}

	// 1. Bomber step-ai & action reject non-members with 403!
	recCreate := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms", map[string]any{
		"mode":       "ai_battle",
		"mapId":      "cafe_plaza",
		"maxPlayers": 2,
		"isSoloAi":   true,
	}, hHost)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create bomber solo = %d %s", recCreate.Code, recCreate.Body.String())
	}
	roomID := decodeGenericRoomEnvelope(t, recCreate.Body.Bytes()).ID

	if r := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+roomID+"/step-ai", map[string]any{}, hOut); r.Code != http.StatusForbidden {
		t.Fatalf("outsider bomber step-ai = %d %s, want 403", r.Code, r.Body.String())
	}
	if r := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+roomID+"/action", map[string]any{"action": "plant_bomb"}, hOut); r.Code != http.StatusForbidden {
		t.Fatalf("outsider bomber action = %d %s, want 403", r.Code, r.Body.String())
	}
	if r := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+roomID+"/step-ai", map[string]any{}, hHost); r.Code != http.StatusOK {
		t.Fatalf("seated host bomber step-ai = %d %s, want 200", r.Code, r.Body.String())
	}

	// 2. Solo waiting rooms are NEVER exposed in public listRooms for other users across Gunny/UNO/Kittens/Bomber/Ludo/BauCua!
	for _, g := range allSevenLobbyGames {
		if g.name == "monopoly" {
			continue
		}
		st2 := newTestState(t)
		mux2 := newTestMux(st2)
		h1 := createTestGuest(t, mux2, "SoloOwner")
		h2 := createTestGuest(t, mux2, "OtherViewer")
		doJSON(t, mux2, http.MethodPost, g.basePath, g.createSoloReq, map[string]string{guestTokenHeader: h1.GuestToken})

		viewerList := decodeGenericRoomList(t, doJSON(t, mux2, http.MethodGet, g.basePath, nil, map[string]string{guestTokenHeader: h2.GuestToken}).Body.Bytes())
		if len(viewerList) != 0 {
			t.Fatalf("%s leaked solo AI waiting room to other viewer: %+v", g.name, viewerList)
		}
	}
}

func TestDisconnectReclaimAndPermanentLeaveAcrossSixGames(t *testing.T) {
	sixGames := allSevenLobbyGames[1:] // gunny, uno, kittens, bomber, ludo, baucua
	for _, g := range sixGames {
		t.Run(g.name, func(t *testing.T) {
			st := newTestState(t)
			mux := newTestMux(st)
			p1 := createTestGuest(t, mux, "ReclaimHost")
			p2 := createTestGuest(t, mux, "ReclaimGuest")
			h1 := map[string]string{guestTokenHeader: p1.GuestToken}
			h2 := map[string]string{guestTokenHeader: p2.GuestToken}

			roomID := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, h1).Body.Bytes()).ID
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/join", g.joinReq, h2)
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/start", g.startReq, h1)

			// Attach P1 & P2 SSE; P2 disconnects -> sweep at +61s converts P2 to reclaimable bot takeover!
			_, cancel1, done1 := startTrackedSSE(t, mux, g.basePath+"/"+roomID+"/stream?guestToken="+url.QueryEscape(p1.GuestToken), nil)
			defer func() { cancel1(); <-done1 }()
			_, cancel2, done2 := startTrackedSSE(t, mux, g.basePath+"/"+roomID+"/stream?guestToken="+url.QueryEscape(p2.GuestToken), nil)
			cancel2()
			<-done2

			sweepAllRooms(st, time.Now().UTC().Add(61*time.Second))

			// Verify P2 is bot takeover while still visible in P2's lobby myRooms!
			snapBot := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodGet, g.basePath+"/"+roomID, nil, h1).Body.Bytes())
			if !snapBot.Players[1].isAutomated() {
				t.Fatalf("%s expected P2 bot takeover after 61s disconnect, got %+v", g.name, snapBot.Players[1])
			}
			var lobbyP2 ArcadeLobbySummaryDTO
			_ = json.Unmarshal(doJSON(t, mux, http.MethodGet, "/api/minigames/lobby", nil, h2).Body.Bytes(), &lobbyP2)
			if len(lobbyP2.MyRooms) != 1 || lobbyP2.MyRooms[0].RoomID != roomID {
				t.Fatalf("%s expected reclaimable room in P2 myRooms, got %+v", g.name, lobbyP2.MyRooms)
			}

			// Reclaim via /join -> restores P2 as connected human!
			recReclaim := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/join", g.joinReq, h2)
			if recReclaim.Code != http.StatusOK {
				t.Fatalf("%s reclaim join = %d %s", g.name, recReclaim.Code, recReclaim.Body.String())
			}
			snapReclaimed := decodeGenericRoomEnvelope(t, recReclaim.Body.Bytes())
			if snapReclaimed.Players[1].isAutomated() || !snapReclaimed.Players[1].Connected {
				t.Fatalf("%s expected P2 reclaimed as connected human, got %+v", g.name, snapReclaimed.Players[1])
			}

			// Voluntary /leave is permanent: subsequent /join must NOT reclaim or set Connected=true on bot seat!
			if r := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/leave", map[string]any{}, h2); r.Code != http.StatusOK {
				t.Fatalf("%s voluntary leave = %d %s", g.name, r.Code, r.Body.String())
			}
			recJoinAfterLeave := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomID+"/join", g.joinReq, h2)
			if recJoinAfterLeave.Code != http.StatusOK {
				t.Fatalf("%s join after voluntary leave = %d %s", g.name, recJoinAfterLeave.Code, recJoinAfterLeave.Body.String())
			}
			snapAfterLeave := decodeGenericRoomEnvelope(t, recJoinAfterLeave.Body.Bytes())
			if !snapAfterLeave.Players[1].isAutomated() || snapAfterLeave.Players[1].Connected {
				t.Fatalf("%s voluntary leave seat must remain disconnected bot, got %+v", g.name, snapAfterLeave.Players[1])
			}
		})
	}
}

func TestRematchGhostRoomCleanupAllSevenGames(t *testing.T) {
	for _, g := range allSevenLobbyGames {
		t.Run(g.name, func(t *testing.T) {
			st := newTestState(t)
			mux := newTestMux(st)
			p1 := createTestGuest(t, mux, "GhostHost")
			p2 := createTestGuest(t, mux, "GhostGuest")
			h1 := map[string]string{guestTokenHeader: p1.GuestToken}
			h2 := map[string]string{guestTokenHeader: p2.GuestToken}

			// Finish 2-player match F1.
			f1ID := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, h1).Body.Bytes()).ID
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+f1ID+"/join", g.joinReq, h2)
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+f1ID+"/start", g.startReq, h1)
			forceFinishAnyGameRoom(st, g.name, f1ID)

			// P1 also leaves behind an unrelated sole-host waiting room W1.
			w1ID := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, h1).Body.Bytes()).ID

			// P1 triggers rematch on F1 -> W1 must be deleted AND P1 marked disconnected in F1!
			recRem1 := doJSON(t, mux, http.MethodPost, g.basePath+"/"+f1ID+"/rematch", map[string]any{}, h1)
			if recRem1.Code != http.StatusOK {
				t.Fatalf("%s rematch p1 = %d %s", g.name, recRem1.Code, recRem1.Body.String())
			}
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+w1ID, nil, h1); r.Code != http.StatusNotFound {
				t.Fatalf("%s expected sole-host waiting room W1 cleaned up on rematch, got %d", g.name, r.Code)
			}

			// P1 should not see finished F1 in GET /rooms anymore (only the new rematch room).
			p1Rooms := decodeGenericRoomList(t, doJSON(t, mux, http.MethodGet, g.basePath, nil, h1).Body.Bytes())
			for _, rm := range p1Rooms {
				if rm.ID == f1ID {
					t.Fatalf("%s expected finished F1 hidden after P1 moved to rematch", g.name)
				}
			}

			// P2 converges to rematch -> P2 also marked disconnected in F1 -> F1 reaps after 2m inactivity!
			recRem2 := doJSON(t, mux, http.MethodPost, g.basePath+"/"+f1ID+"/rematch", map[string]any{}, h2)
			if recRem2.Code != http.StatusOK {
				t.Fatalf("%s rematch p2 = %d %s", g.name, recRem2.Code, recRem2.Body.String())
			}
			sweepAllRooms(st, time.Now().UTC().Add(125*time.Second))
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+f1ID, nil, nil); r.Code != http.StatusNotFound {
				t.Fatalf("%s expected old finished F1 reaped after 2m inactivity once players moved to rematch, got %d", g.name, r.Code)
			}
		})
	}
}

func TestLobbyUpgradeFilesZeroEmEnDashes(t *testing.T) {
	files := []string{
		"lobby_summary_handlers.go",
		"lobby_controls_handlers.go",
		"lobby_quickjoin_handlers.go",
		"lobby_quickjoin_arcade_handlers.go",
		"room_reclaim_adapters.go",
		"lobby_upgrade_test.go",
		"bomber_handlers.go",
		"ludo_handlers.go",
		"baucua_handlers.go",
		"gunny_handlers.go",
		"uno_handlers.go",
		"kittens_handlers.go",
		"handlers.go",
		"bomber_rematch_handlers.go",
		"ludo_rematch_handlers.go",
		"baucua_rematch_handlers.go",
		"skygarden_dto.go",
		"skygarden_room_store.go",
		"skygarden_room_presence_adapter.go",
		"skygarden_garden_handlers.go",
		"skygarden_handlers.go",
		"skygarden_rematch_handlers.go",
		"skygarden_stats_handlers.go",
		"skygarden_sse.go",
		"board_dto.go",
		"board_engine_adapter.go",
		"board_room_presence_adapter.go",
		"board_room_store.go",
		"board_handlers.go",
		"board_rematch_handlers.go",
		"board_stats_handlers.go",
		"board_sse.go",
	}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if strings.ContainsAny(string(raw), "\u2014\u2013") {
			t.Errorf("%s contains forbidden Unicode em-dash or en-dash", path)
		}
	}
}
