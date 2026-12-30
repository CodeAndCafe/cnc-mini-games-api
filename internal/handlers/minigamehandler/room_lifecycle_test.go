package minigamehandler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/middleware"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/kittens"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/uno"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

type gameTestSpec struct {
	name             string
	basePath         string
	createWaitingReq map[string]any
	joinReq          map[string]any
	startReq         map[string]any
}

var allFourGames = []gameTestSpec{
	{
		name:             "monopoly",
		basePath:         "/api/minigames/monopoly/rooms",
		createWaitingReq: map[string]any{"mode": "online_pvp", "maxPlayers": 2, "tokenId": "dragon"},
		joinReq:          map[string]any{"tokenId": "lotus"},
		startReq:         map[string]any{},
	},
	{
		name:             "gunny",
		basePath:         "/api/minigames/gunny/rooms",
		createWaitingReq: map[string]any{"mode": "online_pvp", "mapId": "bridge", "maxPlayers": 2, "weaponId": "luudan", "avatarId": "knight"},
		joinReq:          map[string]any{"weaponId": "samset", "avatarId": "ranger"},
		startReq:         map[string]any{},
	},
	{
		name:             "uno",
		basePath:         "/api/minigames/uno/rooms",
		createWaitingReq: map[string]any{"mode": "classic", "maxPlayers": 2, "aiCount": 0, "autoStart": false},
		joinReq:          map[string]any{"avatarId": "shiba"},
		startReq:         map[string]any{},
	},
	{
		name:             "kittens",
		basePath:         "/api/minigames/kittens/rooms",
		createWaitingReq: map[string]any{"mode": "classic", "maxPlayers": 2, "aiCount": 0, "autoStart": false},
		joinReq:          map[string]any{"avatarId": "ninja"},
		startReq:         map[string]any{},
	},
	{
		name:             "bomber",
		basePath:         "/api/minigames/bomber/rooms",
		createWaitingReq: map[string]any{"mode": "online_pvp", "mapId": "cafe_plaza", "maxPlayers": 2, "aiCount": 0, "autoStart": false},
		joinReq:          map[string]any{"characterId": "cyber"},
		startReq:         map[string]any{},
	},
	{
		name:             "ludo",
		basePath:         "/api/minigames/ludo/rooms",
		createWaitingReq: map[string]any{"mode": "classic_vn", "boardTheme": "royal_wood", "maxPlayers": 2, "aiCount": 0, "autoStart": false},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
}

type genericRoomPlayer struct {
	ID         string `json:"id"`
	PlayerType string `json:"playerType"`
	IsHost     bool   `json:"isHost"`
	IsBot      bool   `json:"isBot"`
	IsAI       bool   `json:"isAi"`
	Connected  bool   `json:"connected"`
}

type genericRoom struct {
	ID           string              `json:"id"`
	Status       string              `json:"status"`
	HostPlayerID string              `json:"hostPlayerId"`
	HostActorID  string              `json:"hostActorId"`
	IsHost       bool                `json:"isHost"`
	Version      int64               `json:"version"`
	UpdatedAt    string              `json:"updatedAt"`
	Players      []genericRoomPlayer `json:"players"`
}

func (r genericRoom) hostID() string {
	if r.HostPlayerID != "" {
		return r.HostPlayerID
	}
	return r.HostActorID
}

func (p genericRoomPlayer) isAutomated() bool {
	return p.IsBot || p.IsAI || p.PlayerType == "bot"
}

func decodeGenericRoomEnvelope(t *testing.T, raw []byte) genericRoom {
	t.Helper()
	var env struct {
		Room genericRoom `json:"room"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("decode room envelope: %v (raw=%s)", err, string(raw))
	}
	return env.Room
}

func decodeGenericRoomList(t *testing.T, raw []byte) []genericRoom {
	t.Helper()
	var env struct {
		Rooms []genericRoom `json:"rooms"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("decode room list: %v (raw=%s)", err, string(raw))
	}
	return env.Rooms
}

func startTrackedSSE(t *testing.T, mux http.Handler, path string, headers map[string]string) (*threadSafeRecorder, context.CancelFunc, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := newThreadSafeRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		mux.ServeHTTP(rec, req)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(rec.BodyString(), "event: connected") {
			return rec, cancel, done
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for SSE connected frame on %s; got=%q", path, rec.BodyString())
	return rec, cancel, done
}

func waitDone(t *testing.T, done <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", label)
	}
}

func extractRoomClosedPayload(raw string) (roomClosedSSEPayload, bool) {
	for _, block := range strings.Split(raw, "\n\n") {
		if !strings.Contains(block, "event: room_closed") {
			continue
		}
		for _, line := range strings.Split(block, "\n") {
			if strings.HasPrefix(line, "data: ") {
				var p roomClosedSSEPayload
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &p); err == nil {
					return p, true
				}
			}
		}
	}
	return roomClosedSSEPayload{}, false
}

func forceFinishRoomForGame(st *state.AppState, gameName, roomID string) {
	ctx := context.Background()
	switch gameName {
	case "monopoly":
		mgr := managerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.Players[1].Cash = 0
		rm.Game.Players[1].Bankrupt = true
		rm.Game.Players[1].EliminationOrder = 1
		rm.Game.Phase = monopoly.PhaseGameOver
		rm.Game.WinnerID = rm.Game.Players[0].ID
		rm.Game.EndReason = "last_survivor"
		rm.Game.FinalStandings = monopoly.ComputeFinalStandings(rm.Game)
		persistCompletedMatchIfNeeded(ctx, st, mgr, rm)
		rm.mu.Unlock()
	case "gunny":
		mgr := gunnyManagerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.Actors[1].HP = 0
		rm.Game.Actors[1].Alive = false
		rm.Game.Actors[1].KOReason = "damage"
		rm.Game.Phase = gunny.PhaseGameOver
		rm.Game.WinnerTeam = 1
		rm.Game.EndReason = "team_eliminated"
		rm.Game.FinalStandings = gunny.ComputeFinalStandings(rm.Game)
		rm.Game.WinnerID = rm.Game.FinalStandings[0].PlayerID
		persistCompletedGunnyMatchIfNeeded(ctx, st, mgr, rm)
		rm.mu.Unlock()
	case "uno":
		mgr := unoManagerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.DiscardPile = append(rm.Game.DiscardPile, rm.Game.Players[0].Hand...)
		rm.Game.Players[0].Hand = nil
		pts := uno.HandPoints(rm.Game.Players[1].Hand)
		rm.Game.Players[0].RoundPoints = pts
		rm.Game.Players[0].Score = pts
		rm.Game.RoundWinnerID = rm.Game.Players[0].ID
		rm.Game.MatchWinnerID = rm.Game.Players[0].ID
		rm.Game.RoundEndReason = "empty_hand"
		rm.Game.Phase = uno.PhaseMatchOver
		rm.Game.FinalStandings = uno.ComputeFinalStandings(rm.Game)
		persistCompletedUnoMatchIfNeeded(ctx, st, mgr, rm)
		rm.mu.Unlock()
	case "kittens":
		mgr := kittensManagerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.DiscardPile = append(rm.Game.DiscardPile, rm.Game.Players[1].Hand...)
		rm.Game.Players[1].Hand = nil
		rm.Game.Players[1].Alive = false
		rm.Game.Players[1].Eliminated = true
		rm.Game.Players[1].EliminatedOrder = 1
		rm.Game.Players[1].EliminatedBy = "exploding_kitten"
		rm.Game.WinnerID = rm.Game.Players[0].ID
		rm.Game.Phase = kittens.PhaseMatchOver
		rm.Game.FinalStandings = kittens.ComputeFinalStandings(rm.Game)
		persistCompletedKittensMatchIfNeeded(ctx, st, mgr, rm)
		rm.mu.Unlock()
	case "bomber":
		mgr := bomberManagerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.Players[1].Alive = false
		rm.Game.Players[1].EliminatedOrder = 1
		rm.Game.Players[1].EliminatedBy = rm.Game.Players[0].ID
		rm.Game.Players[0].Kills = 1
		rm.Game.Players[0].Score = 2500
		rm.Game.WinnerID = rm.Game.Players[0].ID
		rm.Game.EndReason = "last_survivor"
		rm.Game.Phase = bomber.PhaseMatchOver
		rm.Game.FinalStandings = bomber.ComputeFinalStandings(rm.Game)
		persistCompletedBomberMatchIfNeeded(ctx, st, mgr, rm)
		rm.mu.Unlock()
	case "ludo":
		mgr := ludoManagerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.Players[0].Horses[0] = ludo.HorseState{Index: 0, Location: ludo.LocationHome, TrackPos: -1, Steps: 61, HomeRank: 6, Locked: true}
		rm.Game.Players[0].Horses[1] = ludo.HorseState{Index: 1, Location: ludo.LocationHome, TrackPos: -1, Steps: 60, HomeRank: 5, Locked: true}
		rm.Game.Players[0].Horses[2] = ludo.HorseState{Index: 2, Location: ludo.LocationHome, TrackPos: -1, Steps: 59, HomeRank: 4, Locked: true}
		rm.Game.Players[0].Horses[3] = ludo.HorseState{Index: 3, Location: ludo.LocationHome, TrackPos: -1, Steps: 58, HomeRank: 3, Locked: true}
		rm.Game.Players[0].HorsesFinished = 4
		rm.Game.TurnNumber = 24
		rm.Game.WinnerID = rm.Game.Players[0].ID
		rm.Game.EndReason = "all_horses_crowned"
		rm.Game.Phase = ludo.PhaseMatchOver
		rm.Game.FinalStandings = ludo.ComputeFinalStandings(rm.Game)
		persistCompletedLudoMatchIfNeeded(ctx, st, mgr, rm)
		rm.mu.Unlock()
	}
}

func TestRoomDeleteEndpointIsHostAndCORSPreflightAllFourGames(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	expressApp := middleware.NewExpressApp(mux, st.Config.CorsOrigin)

	// Verify CORS preflight allows DELETE with Authorization + X-Guest-Token and credentials.
	preflight := httptest.NewRequest(http.MethodOptions, "/api/minigames/monopoly/rooms/ABC123", nil)
	preflight.Header.Set("Origin", "http://localhost:3000")
	preflight.Header.Set("Access-Control-Request-Method", http.MethodDelete)
	preflight.Header.Set("Access-Control-Request-Headers", "Authorization, X-Guest-Token, Content-Type")
	preRec := httptest.NewRecorder()
	expressApp.ServeHTTP(preRec, preflight)
	if preRec.Code != http.StatusNoContent {
		t.Fatalf("CORS preflight status = %d, want 204", preRec.Code)
	}
	if !strings.Contains(preRec.Header().Get("Access-Control-Allow-Methods"), "DELETE") ||
		preRec.Header().Get("Access-Control-Allow-Credentials") != "true" ||
		!strings.Contains(preRec.Header().Get("Access-Control-Allow-Headers"), "X-Guest-Token") {
		t.Fatalf("unexpected CORS preflight headers: %+v", preRec.Header())
	}

	_, userJWT := signUserJWT(t, st, "delete_host_user")
	userHdrs := map[string]string{"Authorization": "Bearer " + userJWT}
	guest := createTestGuest(t, mux, "DeleteOtherGuest")
	guestHdrs := map[string]string{guestTokenHeader: guest.GuestToken}

	for _, g := range allFourGames {
		t.Run(g.name, func(t *testing.T) {
			// Registered host creates waiting room.
			recCreate := doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, userHdrs)
			if recCreate.Code != http.StatusCreated {
				t.Fatalf("create %s = %d %s", g.name, recCreate.Code, recCreate.Body.String())
			}
			created := decodeGenericRoomEnvelope(t, recCreate.Body.Bytes())
			if !created.IsHost {
				t.Fatalf("expected created room isHost=true for host")
			}

			// List rooms: isHost=true for host, false for guest and anonymous.
			listHost := decodeGenericRoomList(t, doJSON(t, mux, http.MethodGet, g.basePath, nil, userHdrs).Body.Bytes())
			listGuest := decodeGenericRoomList(t, doJSON(t, mux, http.MethodGet, g.basePath, nil, guestHdrs).Body.Bytes())
			listAnon := decodeGenericRoomList(t, doJSON(t, mux, http.MethodGet, g.basePath, nil, nil).Body.Bytes())
			if len(listHost) != 1 || !listHost[0].IsHost {
				t.Fatalf("expected host list isHost=true, got %+v", listHost)
			}
			if len(listGuest) != 1 || listGuest[0].IsHost {
				t.Fatalf("expected guest list isHost=false, got %+v", listGuest)
			}
			if len(listAnon) != 1 || listAnon[0].IsHost {
				t.Fatalf("expected anon list isHost=false, got %+v", listAnon)
			}

			// Unauthenticated DELETE -> 401; non-host DELETE -> 403.
			if r := doJSON(t, mux, http.MethodDelete, g.basePath+"/"+created.ID, nil, nil); r.Code != http.StatusUnauthorized {
				t.Fatalf("anon DELETE = %d, want 401", r.Code)
			}
			if r := doJSON(t, mux, http.MethodDelete, g.basePath+"/"+created.ID, nil, guestHdrs); r.Code != http.StatusForbidden {
				t.Fatalf("non-host DELETE = %d, want 403", r.Code)
			}

			// Attach spectator/guest SSE stream and verify host DELETE emits room_closed + terminates stream.
			sseRec, sseCancel, sseDone := startTrackedSSE(t, mux, g.basePath+"/"+created.ID+"/stream?guestToken="+url.QueryEscape(guest.GuestToken), nil)
			defer sseCancel()

			recDel := doJSON(t, mux, http.MethodDelete, g.basePath+"/"+created.ID, nil, userHdrs)
			if recDel.Code != http.StatusOK {
				t.Fatalf("host DELETE = %d %s", recDel.Code, recDel.Body.String())
			}
			var delResp deleteRoomResponse
			if err := json.Unmarshal(recDel.Body.Bytes(), &delResp); err != nil || !delResp.OK || delResp.RoomID != created.ID {
				t.Fatalf("unexpected DELETE response: %s", recDel.Body.String())
			}

			waitDone(t, sseDone, g.name+" SSE termination on DELETE")
			closedEv, ok := extractRoomClosedPayload(sseRec.BodyString())
			if !ok || closedEv.RoomID != created.ID || closedEv.Reason != "deleted" {
				t.Fatalf("expected room_closed reason=deleted, got ok=%v ev=%+v raw=%q", ok, closedEv, sseRec.BodyString())
			}

			// Deleted room returns 404 on GET, DELETE, and SSE /stream.
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+created.ID, nil, userHdrs); r.Code != http.StatusNotFound {
				t.Fatalf("GET after delete = %d, want 404", r.Code)
			}
			if r := doJSON(t, mux, http.MethodDelete, g.basePath+"/"+created.ID, nil, userHdrs); r.Code != http.StatusNotFound {
				t.Fatalf("second DELETE = %d, want 404", r.Code)
			}
			streamReq := httptest.NewRequest(http.MethodGet, g.basePath+"/"+created.ID+"/stream", nil)
			streamRec := httptest.NewRecorder()
			mux.ServeHTTP(streamRec, streamReq)
			if streamRec.Code != http.StatusNotFound {
				t.Fatalf("SSE /stream on deleted room = %d, want 404", streamRec.Code)
			}

			// Guest host can also see isHost=true and DELETE their own room.
			recGuestCreate := doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, guestHdrs)
			guestRoom := decodeGenericRoomEnvelope(t, recGuestCreate.Body.Bytes())
			listGuestHost := decodeGenericRoomList(t, doJSON(t, mux, http.MethodGet, g.basePath, nil, guestHdrs).Body.Bytes())
			if len(listGuestHost) != 1 || !listGuestHost[0].IsHost {
				t.Fatalf("expected guest host list isHost=true, got %+v", listGuestHost)
			}
			if r := doJSON(t, mux, http.MethodDelete, g.basePath+"/"+guestRoom.ID, nil, guestHdrs); r.Code != http.StatusOK {
				t.Fatalf("guest host DELETE = %d %s", r.Code, r.Body.String())
			}
		})
	}
}

func TestUnattachedWaitingRoomReaperAndMobilePollingLivenessAllFourGames(t *testing.T) {
	for _, g := range allFourGames {
		t.Run(g.name, func(t *testing.T) {
			st := newTestState(t)
			mux := newTestMux(st)
			host := createTestGuest(t, mux, "MobileHost")
			hostHdrs := map[string]string{guestTokenHeader: host.GuestToken}

			recCreate := doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, hostHdrs)
			if recCreate.Code != http.StatusCreated {
				t.Fatalf("create %s = %d %s", g.name, recCreate.Code, recCreate.Body.String())
			}
			created := decodeGenericRoomEnvelope(t, recCreate.Body.Bytes())
			t0 := time.Now().UTC()

			// Spectator SSE (anonymous) watches without keeping host alive.
			specRec, specCancel, specDone := startTrackedSSE(t, mux, g.basePath+"/"+created.ID+"/stream", nil)
			defer specCancel()

			// Before 30s unattached threshold -> room remains alive.
			sweepAllRooms(st, t0.Add(25*time.Second))
			recPoll := doJSON(t, mux, http.MethodGet, g.basePath+"/"+created.ID, nil, hostHdrs)
			if recPoll.Code != http.StatusOK {
				t.Fatalf("expected mobile polling GET to keep room alive, got %d", recPoll.Code)
			}
			polled := decodeGenericRoomEnvelope(t, recPoll.Body.Bytes())
			if polled.Version != created.Version {
				t.Fatalf("connected mobile GET poll should not bump version: got %d want %d", polled.Version, created.Version)
			}

			// Authenticated GET refreshed lastSeenAt -> sweeping 25s after poll still keeps room alive!
			pollTime := time.Now().UTC()
			sweepAllRooms(st, pollTime.Add(25*time.Second))
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+created.ID, nil, nil); r.Code != http.StatusOK {
				t.Fatalf("expected room still alive 25s after authenticated poll, got %d", r.Code)
			}

			// Stop polling; 31s after last authenticated poll -> room reaped with room_closed reason=empty!
			sweepAllRooms(st, pollTime.Add(31*time.Second))
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+created.ID, nil, hostHdrs); r.Code != http.StatusNotFound {
				t.Fatalf("expected unattached waiting room reaped after 30s, got %d", r.Code)
			}

			waitDone(t, specDone, g.name+" spectator SSE termination on unattached reap")
			closedEv, ok := extractRoomClosedPayload(specRec.BodyString())
			if !ok || closedEv.RoomID != created.ID || closedEv.Reason != "empty" {
				t.Fatalf("expected room_closed reason=empty, got ok=%v ev=%+v", ok, closedEv)
			}
		})
	}
}

func TestWaitingRoomSSEDisconnectGraceMultiTabReconnectAndHostTransferAllFourGames(t *testing.T) {
	for _, g := range allFourGames {
		t.Run(g.name, func(t *testing.T) {
			st := newTestState(t)
			mux := newTestMux(st)
			p1 := createTestGuest(t, mux, "LobbyHostP1")
			p2 := createTestGuest(t, mux, "LobbyGuestP2")
			p1Hdrs := map[string]string{guestTokenHeader: p1.GuestToken}
			p2Hdrs := map[string]string{guestTokenHeader: p2.GuestToken}

			// Part A: Sole host opens 2 SSE tabs, closes 1 (stays connected), closes 2nd, reconnects within 20s, then leaves past 20s.
			recSolo := doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, p1Hdrs)
			soloRoom := decodeGenericRoomEnvelope(t, recSolo.Body.Bytes())

			_, cancelTab1, doneTab1 := startTrackedSSE(t, mux, g.basePath+"/"+soloRoom.ID+"/stream?guestToken="+url.QueryEscape(p1.GuestToken), nil)
			_, cancelTab2, doneTab2 := startTrackedSSE(t, mux, g.basePath+"/"+soloRoom.ID+"/stream?guestToken="+url.QueryEscape(p1.GuestToken), nil)

			// Close tab 1 -> tab 2 keeps player connected.
			cancelTab1()
			waitDone(t, doneTab1, "tab1 close")
			afterTab1 := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodGet, g.basePath+"/"+soloRoom.ID, nil, nil).Body.Bytes())
			if !afterTab1.Players[0].Connected {
				t.Fatalf("expected player still connected while 2nd SSE tab is open")
			}

			// Close tab 2 -> immediately flips Connected=false, survives 15s grace.
			cancelTab2()
			waitDone(t, doneTab2, "tab2 close")
			discTime := time.Now().UTC()
			afterTab2 := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodGet, g.basePath+"/"+soloRoom.ID, nil, nil).Body.Bytes())
			if afterTab2.Players[0].Connected {
				t.Fatalf("expected player Connected=false after all SSE tabs closed")
			}

			sweepAllRooms(st, discTime.Add(15*time.Second))
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+soloRoom.ID, nil, nil); r.Code != http.StatusOK {
				t.Fatalf("room should survive within 20s grace period, got %d", r.Code)
			}

			// Reconnect SSE (simulating F5 refresh) -> flips Connected=true and survives past 25s!
			_, cancelRefresh, doneRefresh := startTrackedSSE(t, mux, g.basePath+"/"+soloRoom.ID+"/stream?guestToken="+url.QueryEscape(p1.GuestToken), nil)
			afterRefresh := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodGet, g.basePath+"/"+soloRoom.ID, nil, nil).Body.Bytes())
			if !afterRefresh.Players[0].Connected {
				t.Fatalf("expected player Connected=true after SSE reconnect")
			}
			sweepAllRooms(st, discTime.Add(25*time.Second))
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+soloRoom.ID, nil, nil); r.Code != http.StatusOK {
				t.Fatalf("room should stay alive after SSE reconnect, got %d", r.Code)
			}

			// Close SSE permanently -> reaped after 20s!
			cancelRefresh()
			waitDone(t, doneRefresh, "refresh SSE close")
			sweepAllRooms(st, time.Now().UTC().Add(21*time.Second))
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+soloRoom.ID, nil, nil); r.Code != http.StatusNotFound {
				t.Fatalf("expected abandoned sole-host room deleted after 20s, got %d", r.Code)
			}

			// Part B: 2-player waiting room -> host P1 disconnects past 20s -> P1 removed & host transferred to P2!
			rec2P := doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, p1Hdrs)
			room2P := decodeGenericRoomEnvelope(t, rec2P.Body.Bytes())
			if r := doJSON(t, mux, http.MethodPost, g.basePath+"/"+room2P.ID+"/join", g.joinReq, p2Hdrs); r.Code != http.StatusOK {
				t.Fatalf("p2 join = %d %s", r.Code, r.Body.String())
			}
			_, cancelP1, doneP1 := startTrackedSSE(t, mux, g.basePath+"/"+room2P.ID+"/stream?guestToken="+url.QueryEscape(p1.GuestToken), nil)
			p2Rec, cancelP2, doneP2 := startTrackedSSE(t, mux, g.basePath+"/"+room2P.ID+"/stream?guestToken="+url.QueryEscape(p2.GuestToken), nil)
			defer func() {
				cancelP2()
				waitDone(t, doneP2, "p2 SSE close")
			}()

			cancelP1()
			waitDone(t, doneP1, "p1 SSE close")

			sweepAllRooms(st, time.Now().UTC().Add(21*time.Second))

			afterTransfer := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodGet, g.basePath+"/"+room2P.ID, nil, p2Hdrs).Body.Bytes())
			if len(afterTransfer.Players) != 1 || afterTransfer.Players[0].ID != p2.Profile.ID || !afterTransfer.Players[0].IsHost ||
				afterTransfer.hostID() != p2.Profile.ID || !afterTransfer.IsHost {
				t.Fatalf("expected host transfer to P2, got %+v", afterTransfer)
			}

			time.Sleep(30 * time.Millisecond)
			if !strings.Contains(p2Rec.BodyString(), "event: state_update") {
				t.Fatalf("expected P2 SSE to receive state_update on host transfer, got %q", p2Rec.BodyString())
			}
		})
	}
}

func TestPlayingRoomSSEDisconnectBotTakeoverHostTransferAndEmptyCleanupAllFourGames(t *testing.T) {
	for _, g := range allFourGames {
		t.Run(g.name, func(t *testing.T) {
			st := newTestState(t)
			mux := newTestMux(st)
			p1 := createTestGuest(t, mux, "PlayHostP1")
			p2 := createTestGuest(t, mux, "PlayGuestP2")
			p1Hdrs := map[string]string{guestTokenHeader: p1.GuestToken}
			p2Hdrs := map[string]string{guestTokenHeader: p2.GuestToken}

			recCreate := doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, p1Hdrs)
			room := decodeGenericRoomEnvelope(t, recCreate.Body.Bytes())
			if r := doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/join", g.joinReq, p2Hdrs); r.Code != http.StatusOK {
				t.Fatalf("p2 join = %d %s", r.Code, r.Body.String())
			}
			if r := doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/start", g.startReq, p1Hdrs); r.Code != http.StatusOK {
				t.Fatalf("p1 start = %d %s", r.Code, r.Body.String())
			}

			_, cancelP1, doneP1 := startTrackedSSE(t, mux, g.basePath+"/"+room.ID+"/stream?guestToken="+url.QueryEscape(p1.GuestToken), nil)
			_, cancelP2, doneP2 := startTrackedSSE(t, mux, g.basePath+"/"+room.ID+"/stream?guestToken="+url.QueryEscape(p2.GuestToken), nil)

			// P1 closes SSE mid-game -> Connected becomes false in Room.Players AND GameState DTO (Monopoly/Gunny).
			cancelP1()
			waitDone(t, doneP1, "p1 playing SSE close")
			p1DiscAt := time.Now().UTC()

			recAfterDisc := doJSON(t, mux, http.MethodGet, g.basePath+"/"+room.ID, nil, nil)
			snapAfterDisc := decodeGenericRoomEnvelope(t, recAfterDisc.Body.Bytes())
			if snapAfterDisc.Players[0].Connected {
				t.Fatalf("expected P1 Players[0].Connected=false after SSE close")
			}
			if g.name == "monopoly" {
				var mEnv roomEnvelopeResponse
				_ = json.Unmarshal(recAfterDisc.Body.Bytes(), &mEnv)
				if mEnv.Room.GameState == nil {
					t.Fatalf("expected non-nil Monopoly GameState")
				}
				foundP1 := false
				for _, gp := range mEnv.Room.GameState.Players {
					if gp.ID == p1.Profile.ID {
						foundP1 = true
						if gp.Connected {
							t.Fatalf("expected Monopoly GameState player P1 Connected=false, got %+v", gp)
						}
					}
					if gp.ID == p2.Profile.ID && !gp.Connected {
						t.Fatalf("expected Monopoly GameState player P2 Connected=true, got %+v", gp)
					}
				}
				if !foundP1 {
					t.Fatalf("P1 missing from Monopoly GameState.Players")
				}
			}
			if g.name == "gunny" {
				var gEnv gunnyRoomEnvelopeResponse
				_ = json.Unmarshal(recAfterDisc.Body.Bytes(), &gEnv)
				if gEnv.Room.GameState == nil {
					t.Fatalf("expected non-nil Gunny GameState")
				}
				foundP1 := false
				for _, ga := range gEnv.Room.GameState.Actors {
					if ga.ID == p1.Profile.ID {
						foundP1 = true
						if ga.Connected {
							t.Fatalf("expected Gunny GameState actor P1 Connected=false, got %+v", ga)
						}
					}
					if ga.ID == p2.Profile.ID && !ga.Connected {
						t.Fatalf("expected Gunny GameState actor P2 Connected=true, got %+v", ga)
					}
				}
				if !foundP1 {
					t.Fatalf("P1 missing from Gunny GameState.Actors")
				}
			}

			// At +45s (< 60s playing grace), P1 must NOT be converted to bot yet.
			sweepAllRooms(st, p1DiscAt.Add(45*time.Second))
			snapAt45 := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodGet, g.basePath+"/"+room.ID, nil, nil).Body.Bytes())
			if snapAt45.Players[0].isAutomated() {
				t.Fatalf("P1 converted to bot prematurely at 45s: %+v", snapAt45.Players[0])
			}

			// At +61s (>= 60s playing grace), P1 converts to bot takeover & host transfers to P2!
			sweepAllRooms(st, p1DiscAt.Add(61*time.Second))
			snapAt61 := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodGet, g.basePath+"/"+room.ID, nil, p2Hdrs).Body.Bytes())
			if !snapAt61.Players[0].isAutomated() || snapAt61.hostID() != p2.Profile.ID || !snapAt61.IsHost {
				t.Fatalf("expected P1 bot takeover + host transfer to P2, got %+v", snapAt61)
			}

			// Now P2 closes SSE -> 61s later 0 humans remain -> room deleted + spectator receives room_closed!
			specRec, specCancel, specDone := startTrackedSSE(t, mux, g.basePath+"/"+room.ID+"/stream", nil)
			defer specCancel()

			cancelP2()
			waitDone(t, doneP2, "p2 playing SSE close")
			sweepAllRooms(st, time.Now().UTC().Add(61*time.Second))

			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+room.ID, nil, p2Hdrs); r.Code != http.StatusNotFound {
				t.Fatalf("expected empty playing room deleted after 60s, got %d", r.Code)
			}
			waitDone(t, specDone, "spectator SSE termination on empty playing room")
			closedEv, ok := extractRoomClosedPayload(specRec.BodyString())
			if !ok || closedEv.RoomID != room.ID || closedEv.Reason != "empty" {
				t.Fatalf("expected room_closed reason=empty, got ok=%v ev=%+v", ok, closedEv)
			}
		})
	}
}

func TestFinishedRoomCleanupListVisibilityAndRematchPreservedAllFourGames(t *testing.T) {
	for _, g := range allFourGames {
		t.Run(g.name, func(t *testing.T) {
			st := newTestState(t)
			mux := newTestMux(st)
			p1 := createTestGuest(t, mux, "FinHostP1")
			p2 := createTestGuest(t, mux, "FinGuestP2")
			p1Hdrs := map[string]string{guestTokenHeader: p1.GuestToken}
			p2Hdrs := map[string]string{guestTokenHeader: p2.GuestToken}

			recCreate := doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, p1Hdrs)
			room := decodeGenericRoomEnvelope(t, recCreate.Body.Bytes())
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/join", g.joinReq, p2Hdrs)
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/start", g.startReq, p1Hdrs)

			forceFinishRoomForGame(st, g.name, room.ID)

			// Before leaving, finished room appears in caller's list.
			listBefore := decodeGenericRoomList(t, doJSON(t, mux, http.MethodGet, g.basePath, nil, p1Hdrs).Body.Bytes())
			if len(listBefore) != 1 {
				t.Fatalf("expected 1 finished room before leave, got %d", len(listBefore))
			}

			// P1 leaves finished room -> returns Room != nil (rematch preserved) and stays human.
			recLeave1 := doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/leave", map[string]any{}, p1Hdrs)
			if recLeave1.Code != http.StatusOK {
				t.Fatalf("leave finished = %d %s", recLeave1.Code, recLeave1.Body.String())
			}
			left1 := decodeGenericRoomEnvelope(t, recLeave1.Body.Bytes())
			if left1.ID != room.ID || left1.Players[0].isAutomated() {
				t.Fatalf("finished leave corrupted room: %+v", left1)
			}

			// Calling leave a second time on already-left finished seat must NOT bump version.
			recLeaveDup := doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/leave", map[string]any{}, p1Hdrs)
			leftDup := decodeGenericRoomEnvelope(t, recLeaveDup.Body.Bytes())
			if leftDup.Version != left1.Version {
				t.Fatalf("duplicate finished leave bumped version: %d -> %d", left1.Version, leftDup.Version)
			}

			// After leaving, finished room is excluded from P1's room listing!
			listAfter := decodeGenericRoomList(t, doJSON(t, mux, http.MethodGet, g.basePath, nil, p1Hdrs).Body.Bytes())
			if len(listAfter) != 0 {
				t.Fatalf("expected left finished room hidden from GET /rooms, got %+v", listAfter)
			}

			// P2 also leaves; at +90s (< 2m) room still alive for rematch; at +125s (>= 2m) swept with reason=expired!
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/leave", map[string]any{}, p2Hdrs)
			leftAt := time.Now().UTC()

			specRec, specCancel, specDone := startTrackedSSE(t, mux, g.basePath+"/"+room.ID+"/stream", nil)
			defer specCancel()

			sweepAllRooms(st, leftAt.Add(90*time.Second))
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+room.ID, nil, nil); r.Code != http.StatusOK {
				t.Fatalf("finished room should survive 90s for rematch, got %d", r.Code)
			}

			sweepAllRooms(st, leftAt.Add(125*time.Second))
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+room.ID, nil, nil); r.Code != http.StatusNotFound {
				t.Fatalf("expected finished room reaped after 2m inactivity, got %d", r.Code)
			}

			waitDone(t, specDone, "spectator SSE termination on finished expiry")
			closedEv, ok := extractRoomClosedPayload(specRec.BodyString())
			if !ok || closedEv.RoomID != room.ID || closedEv.Reason != "expired" {
				t.Fatalf("expected room_closed reason=expired, got ok=%v ev=%+v", ok, closedEv)
			}
		})
	}
}

func TestNonMemberLeaveHardTTLCreateAutoCleanupAndPlayingLeaveHostTransferAllFourGames(t *testing.T) {
	for _, g := range allFourGames {
		t.Run(g.name, func(t *testing.T) {
			st := newTestState(t)
			mux := newTestMux(st)
			p1 := createTestGuest(t, mux, "HostP1")
			p2 := createTestGuest(t, mux, "GuestP2")
			outsider := createTestGuest(t, mux, "OutsiderP3")
			p1Hdrs := map[string]string{guestTokenHeader: p1.GuestToken}
			p2Hdrs := map[string]string{guestTokenHeader: p2.GuestToken}
			outHdrs := map[string]string{guestTokenHeader: outsider.GuestToken}

			// 1. Non-member /leave must NOT bump Version or UpdatedAt!
			roomA := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, p1Hdrs).Body.Bytes())
			time.Sleep(5 * time.Millisecond)
			recOutLeave := doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomA.ID+"/leave", map[string]any{}, outHdrs)
			if recOutLeave.Code != http.StatusOK {
				t.Fatalf("outsider leave = %d %s", recOutLeave.Code, recOutLeave.Body.String())
			}
			afterOut := decodeGenericRoomEnvelope(t, recOutLeave.Body.Bytes())
			if afterOut.Version != roomA.Version || afterOut.UpdatedAt != roomA.UpdatedAt {
				t.Fatalf("non-member leave mutated room: ver %d->%d updatedAt %s->%s",
					roomA.Version, afterOut.Version, roomA.UpdatedAt, afterOut.UpdatedAt)
			}

			// 2. Host creating Room B auto-deletes sole-host waiting Room A (with room_closed reason=deleted).
			specA, cancelSpecA, doneSpecA := startTrackedSSE(t, mux, g.basePath+"/"+roomA.ID+"/stream", nil)
			defer cancelSpecA()

			roomB := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, p1Hdrs).Body.Bytes())
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+roomA.ID, nil, p1Hdrs); r.Code != http.StatusNotFound {
				t.Fatalf("expected prior sole-host waiting room A auto-deleted, got %d", r.Code)
			}
			waitDone(t, doneSpecA, "room A spectator SSE close on create replacement")
			if closedEv, ok := extractRoomClosedPayload(specA.BodyString()); !ok || closedEv.Reason != "deleted" {
				t.Fatalf("expected room A room_closed reason=deleted, got ok=%v ev=%+v", ok, closedEv)
			}

			// 3. When Room B has 2 humans, creating Room C must NOT delete Room B.
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomB.ID+"/join", g.joinReq, p2Hdrs)
			roomC := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, p1Hdrs).Body.Bytes())
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+roomB.ID, nil, p2Hdrs); r.Code != http.StatusOK {
				t.Fatalf("expected 2-human waiting room B preserved, got %d", r.Code)
			}

			// 4. Hard 30m idle waiting TTL sweeps Room C even if SSE is still open!
			sseC, cancelC, doneC := startTrackedSSE(t, mux, g.basePath+"/"+roomC.ID+"/stream?guestToken="+url.QueryEscape(p1.GuestToken), nil)
			defer cancelC()
			sweepAllRooms(st, time.Now().UTC().Add(31*time.Minute))
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+roomC.ID, nil, p1Hdrs); r.Code != http.StatusNotFound {
				t.Fatalf("expected idle waiting room C deleted at 31m hard cap, got %d", r.Code)
			}
			waitDone(t, doneC, "room C SSE close on hard TTL")
			if closedEv, ok := extractRoomClosedPayload(sseC.BodyString()); !ok || closedEv.Reason != "expired" {
				t.Fatalf("expected room C room_closed reason=expired, got ok=%v ev=%+v", ok, closedEv)
			}

			// 5. Playing room /leave: host P1 leaves -> transfers host to P2; P2 leaves -> deleted + room_closed reason=empty.
			// Re-create fresh 2P room (Room B was also >31m in synthetic sweep above).
			roomPlay := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, p1Hdrs).Body.Bytes())
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomPlay.ID+"/join", g.joinReq, p2Hdrs)
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomPlay.ID+"/start", g.startReq, p1Hdrs)

			doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomPlay.ID+"/leave", map[string]any{}, p1Hdrs)
			afterP1Leave := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodGet, g.basePath+"/"+roomPlay.ID, nil, p2Hdrs).Body.Bytes())
			if afterP1Leave.hostID() != p2.Profile.ID || !afterP1Leave.IsHost {
				t.Fatalf("expected playing leave to transfer host to P2, got %+v", afterP1Leave)
			}
			// P1 (now bot) should no longer see the room in their GET /rooms list.
			p1List := decodeGenericRoomList(t, doJSON(t, mux, http.MethodGet, g.basePath, nil, p1Hdrs).Body.Bytes())
			if len(p1List) != 0 {
				t.Fatalf("expected P1 converted to bot not to see playing room in GET /rooms, got %+v", p1List)
			}

			specPlay, cancelSpecPlay, doneSpecPlay := startTrackedSSE(t, mux, g.basePath+"/"+roomPlay.ID+"/stream", nil)
			defer cancelSpecPlay()
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+roomPlay.ID+"/leave", map[string]any{}, p2Hdrs)
			if r := doJSON(t, mux, http.MethodGet, g.basePath+"/"+roomPlay.ID, nil, p2Hdrs); r.Code != http.StatusNotFound {
				t.Fatalf("expected playing room deleted after last human left, got %d", r.Code)
			}
			waitDone(t, doneSpecPlay, "playing room spectator SSE close on last leave")
			if closedEv, ok := extractRoomClosedPayload(specPlay.BodyString()); !ok || closedEv.Reason != "empty" {
				t.Fatalf("expected playing room_closed reason=empty, got ok=%v ev=%+v", ok, closedEv)
			}
		})
	}
}

func TestRematchAfterDeletedSuccessorConcurrentConvergenceAndClosedOldRoomAllFourGames(t *testing.T) {
	for _, g := range allFourGames {
		t.Run(g.name, func(t *testing.T) {
			st := newTestState(t)
			mux := newTestMux(st)
			p1 := createTestGuest(t, mux, "RemHostP1")
			p2 := createTestGuest(t, mux, "RemGuestP2")
			p1Hdrs := map[string]string{guestTokenHeader: p1.GuestToken}
			p2Hdrs := map[string]string{guestTokenHeader: p2.GuestToken}

			room := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodPost, g.basePath, g.createWaitingReq, p1Hdrs).Body.Bytes())
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/join", g.joinReq, p2Hdrs)
			doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/start", g.startReq, p1Hdrs)
			forceFinishRoomForGame(st, g.name, room.ID)

			// P1 creates rematch successor #1, then deletes it so oldRoom.RematchRoomID points to a closed/deleted room.
			recRem1 := doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/rematch", map[string]any{}, p1Hdrs)
			if recRem1.Code != http.StatusOK {
				t.Fatalf("initial rematch = %d %s", recRem1.Code, recRem1.Body.String())
			}
			var rem1 struct {
				RematchRoomID string `json:"rematchRoomId"`
			}
			_ = json.Unmarshal(recRem1.Body.Bytes(), &rem1)
			if r := doJSON(t, mux, http.MethodDelete, g.basePath+"/"+rem1.RematchRoomID, nil, p1Hdrs); r.Code != http.StatusOK {
				t.Fatalf("delete rematch successor #1 = %d %s", r.Code, r.Body.String())
			}

			// Concurrent rematch calls from P1 and P2 against oldRoom with dead successor must converge to ONE fresh successor!
			var wg sync.WaitGroup
			startGate := make(chan struct{})
			codes := make([]int, 2)
			remIDs := make([]string, 2)
			hdrsList := []map[string]string{p1Hdrs, p2Hdrs}
			for i := 0; i < 2; i++ {
				wg.Add(1)
				go func(idx int) {
					defer wg.Done()
					<-startGate
					rec := doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/rematch", map[string]any{}, hdrsList[idx])
					codes[idx] = rec.Code
					var body struct {
						RematchRoomID string `json:"rematchRoomId"`
					}
					_ = json.Unmarshal(rec.Body.Bytes(), &body)
					remIDs[idx] = body.RematchRoomID
				}(i)
			}
			close(startGate)
			wg.Wait()

			if codes[0] != http.StatusOK || codes[1] != http.StatusOK {
				t.Fatalf("concurrent rematch statuses = %v, want [200 200]", codes)
			}
			if remIDs[0] == "" || remIDs[0] == rem1.RematchRoomID || remIDs[0] != remIDs[1] {
				t.Fatalf("expected concurrent rematchers to converge on one fresh successor != %s, got %v", rem1.RematchRoomID, remIDs)
			}
			converged := decodeGenericRoomEnvelope(t, doJSON(t, mux, http.MethodGet, g.basePath+"/"+remIDs[0], nil, p1Hdrs).Body.Bytes())
			if len(converged.Players) != 2 {
				t.Fatalf("expected 2 players in converged successor room, got %d", len(converged.Players))
			}

			// Deleting oldRoom makes subsequent rematch return 404.
			if r := doJSON(t, mux, http.MethodDelete, g.basePath+"/"+room.ID, nil, p1Hdrs); r.Code != http.StatusOK {
				t.Fatalf("delete oldRoom = %d %s", r.Code, r.Body.String())
			}
			if r := doJSON(t, mux, http.MethodPost, g.basePath+"/"+room.ID+"/rematch", map[string]any{}, p2Hdrs); r.Code != http.StatusNotFound {
				t.Fatalf("rematch on deleted oldRoom = %d, want 404", r.Code)
			}
		})
	}
}

func TestRoomPresenceFilesZeroEmEnDashes(t *testing.T) {
	for _, path := range []string{
		"room_presence.go",
		"room_presence_adapters.go",
		"room_leave_handlers.go",
		"room_lifecycle_test.go",
		"sse_common.go",
		"sse.go",
		"dto.go",
		"rematch_handlers.go",
		"rematch_card_handlers.go",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if strings.ContainsAny(string(raw), "\u2014\u2013") {
			t.Errorf("%s contains forbidden Unicode em-dash or en-dash", path)
		}
	}
}
