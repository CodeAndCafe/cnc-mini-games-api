package minigamehandler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/kittens"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/uno"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// sseSettle is how long tests let open streams subscribe or drain before they go on.
// Shorter waits lost frames on busy CI runners.
const sseSettle = 300 * time.Millisecond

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
	{
		name:             "baucua",
		basePath:         "/api/minigames/baucua/rooms",
		createWaitingReq: map[string]any{"mode": "classic_tet", "maxPlayers": 2, "botFill": false},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
	{
		name:             "skygarden",
		basePath:         "/api/minigames/skygarden/rooms",
		createWaitingReq: map[string]any{"mode": "harvest_festival", "maxPlayers": 2, "botFill": false},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
	{
		name:             "chess",
		basePath:         "/api/minigames/chess/rooms",
		createWaitingReq: map[string]any{"mode": "rapid", "maxPlayers": 2},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
	{
		name:             "xiangqi",
		basePath:         "/api/minigames/xiangqi/rooms",
		createWaitingReq: map[string]any{"mode": "rapid", "maxPlayers": 2},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
	{
		name:             "domino",
		basePath:         "/api/minigames/domino/rooms",
		createWaitingReq: map[string]any{"mode": "draw", "maxPlayers": 2},
		joinReq:          map[string]any{},
		startReq:         map[string]any{},
	},
	{
		name:             "go",
		basePath:         "/api/minigames/go/rooms",
		createWaitingReq: map[string]any{"mode": "go_9", "maxPlayers": 2},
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
	case "baucua":
		mgr := bauCuaManagerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.Round = rm.Game.TotalRounds
		rm.Game.Players[0].Coins = 2200
		rm.Game.Players[1].Coins = 800
		rm.Game.Phase = baucua.PhaseMatchOver
		rm.Game.FinalStandings = baucua.ComputeFinalStandings(rm.Game)
		rm.Game.WinnerID = rm.Game.FinalStandings[0].PlayerID
		persistCompletedBauCuaMatchIfNeeded(ctx, st, mgr, rm)
		rm.mu.Unlock()
	case "skygarden":
		mgr := skyGardenManagerForState(st)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		rm.Game.Finish("time_up", time.Now().Unix())
		persistCompletedSkyGardenMatchIfNeeded(ctx, st, mgr, rm)
		rm.mu.Unlock()
	case "chess", "xiangqi", "domino", "go":
		slug := boardgame.GameSlug(gameName)
		mgr := boardManagerForState(st, slug)
		rm := mgr.getRoom(roomID)
		rm.mu.Lock()
		_ = rm.Engine.ForceResign(1)
		persistCompletedBoardMatchIfNeeded(ctx, st, mgr, rm)
		rm.mu.Unlock()
	}
}
