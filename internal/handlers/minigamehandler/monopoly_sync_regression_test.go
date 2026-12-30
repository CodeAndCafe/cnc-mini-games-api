package minigamehandler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/realtime"
)

func TestMonopolyDisconnectBotTakeoverReclaimVsPermanentLeave(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	p1 := createTestGuest(t, mux, "HostHuman")
	p2 := createTestGuest(t, mux, "PeerHuman")
	outsider := createTestGuest(t, mux, "Spectator")
	p1Hdrs := map[string]string{guestTokenHeader: p1.GuestToken}
	p2Hdrs := map[string]string{guestTokenHeader: p2.GuestToken}
	outHdrs := map[string]string{guestTokenHeader: outsider.GuestToken}

	recCreate := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms", map[string]any{
		"mode":       "online_pvp",
		"maxPlayers": 2,
		"tokenId":    "dragon",
	}, p1Hdrs)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create room = %d %s", recCreate.Code, recCreate.Body.String())
	}
	var created roomEnvelopeResponse
	_ = json.Unmarshal(recCreate.Body.Bytes(), &created)
	if created.Room.MyActorID == nil || *created.Room.MyActorID != p1.Profile.ID {
		t.Fatalf("expected myActorId=%s on create, got %v", p1.Profile.ID, created.Room.MyActorID)
	}

	doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+created.Room.Code+"/join", map[string]any{"tokenId": "lotus"}, p2Hdrs)
	doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+created.Room.ID+"/start", map[string]any{}, p1Hdrs)

	// Outsider receives nil myActorId.
	var outView roomEnvelopeResponse
	_ = json.Unmarshal(doJSON(t, mux, http.MethodGet, "/api/minigames/monopoly/rooms/"+created.Room.ID, nil, outHdrs).Body.Bytes(), &outView)
	if outView.Room.MyActorID != nil {
		t.Fatalf("expected nil myActorId for outsider, got %v", *outView.Room.MyActorID)
	}

	// Both connect SSE, then P1 drops SSE for >60s -> reversible bot takeover!
	_, cancelP1, doneP1 := startTrackedSSE(t, mux, "/api/minigames/monopoly/rooms/"+created.Room.ID+"/stream?guestToken="+url.QueryEscape(p1.GuestToken), nil)
	_, cancelP2, doneP2 := startTrackedSSE(t, mux, "/api/minigames/monopoly/rooms/"+created.Room.ID+"/stream?guestToken="+url.QueryEscape(p2.GuestToken), nil)
	defer cancelP2()

	cancelP1()
	waitDone(t, doneP1, "p1 SSE close")
	p1DiscAt := time.Now().UTC()
	sweepAllRooms(st, p1DiscAt.Add(61*time.Second))

	var p2View roomEnvelopeResponse
	_ = json.Unmarshal(doJSON(t, mux, http.MethodGet, "/api/minigames/monopoly/rooms/"+created.Room.ID, nil, p2Hdrs).Body.Bytes(), &p2View)
	if p2View.Room.Players[0].PlayerType != monopoly.PlayerTypeBot || !p2View.Room.Players[0].IsBotTakeover {
		t.Fatalf("expected P1 in reversible bot takeover state, got %+v", p2View.Room.Players[0])
	}
	var gp1 *PlayerStateDTO
	for i := range p2View.Room.GameState.Players {
		if p2View.Room.GameState.Players[i].ID == p1.Profile.ID {
			gp1 = &p2View.Room.GameState.Players[i]
		}
	}
	if gp1 == nil || gp1.PlayerType != monopoly.PlayerTypeBot || !gp1.IsBotTakeover {
		t.Fatalf("expected GameState P1 isBotTakeover=true, got %+v", gp1)
	}

	// P1 still sees the playing room in GET /rooms so they can reconnect!
	var p1List roomsListResponse
	_ = json.Unmarshal(doJSON(t, mux, http.MethodGet, "/api/minigames/monopoly/rooms", nil, p1Hdrs).Body.Bytes(), &p1List)
	if len(p1List.Rooms) != 1 || p1List.Rooms[0].ID != created.Room.ID {
		t.Fatalf("expected disconnect-swept P1 to still see active room in GET /rooms, got %+v", p1List.Rooms)
	}

	// P1 reconnects via authenticated SSE -> AUTOMATICALLY restores human control + system notice!
	_, cancelP1Back, doneP1Back := startTrackedSSE(t, mux, "/api/minigames/monopoly/rooms/"+created.Room.ID+"/stream?guestToken="+url.QueryEscape(p1.GuestToken), nil)
	defer func() {
		cancelP1Back()
		waitDone(t, doneP1Back, "p1 reconnect SSE close")
	}()

	var afterReclaim roomEnvelopeResponse
	_ = json.Unmarshal(doJSON(t, mux, http.MethodGet, "/api/minigames/monopoly/rooms/"+created.Room.ID, nil, p1Hdrs).Body.Bytes(), &afterReclaim)
	if afterReclaim.Room.MyActorID == nil || *afterReclaim.Room.MyActorID != p1.Profile.ID {
		t.Fatalf("expected myActorId=%s after reclaim, got %v", p1.Profile.ID, afterReclaim.Room.MyActorID)
	}
	if afterReclaim.Room.Players[0].PlayerType != monopoly.PlayerTypeGuest || afterReclaim.Room.Players[0].IsBotTakeover || !afterReclaim.Room.Players[0].Connected {
		t.Fatalf("expected P1 restored to guest human after SSE reconnect, got %+v", afterReclaim.Room.Players[0])
	}
	foundNotice := false
	for _, ev := range afterReclaim.Room.GameState.Events {
		if ev.Type == "system_notice" && strings.Contains(ev.MessageVi, "tiếp quản quyền điều khiển") {
			foundNotice = true
			break
		}
	}
	if !foundNotice {
		t.Fatalf("expected system_notice on human reclaim, got %+v", afterReclaim.Room.GameState.Events)
	}

	// Fast-path stepAI returns acted=false when all seated players are human!
	recStep := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+created.Room.ID+"/step-ai", map[string]any{}, p1Hdrs)
	var stepRes stepAIResponse
	_ = json.Unmarshal(recStep.Body.Bytes(), &stepRes)
	if recStep.Code != http.StatusOK || stepRes.Acted {
		t.Fatalf("expected step-ai acted=false when P1 is reclaimed human, code=%d res=%+v", recStep.Code, stepRes)
	}

	// Explicit POST /leave is PERMANENT (cannot be reclaimed via GET/join/action and hidden from GET /rooms)!
	doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+created.Room.ID+"/leave", map[string]any{}, p1Hdrs)
	var afterLeave roomEnvelopeResponse
	_ = json.Unmarshal(doJSON(t, mux, http.MethodGet, "/api/minigames/monopoly/rooms/"+created.Room.ID, nil, p1Hdrs).Body.Bytes(), &afterLeave)
	if afterLeave.Room.Players[0].PlayerType != monopoly.PlayerTypeBot || afterLeave.Room.Players[0].IsBotTakeover {
		t.Fatalf("explicit /leave must permanently convert P1 to non-takeover bot, got %+v", afterLeave.Room.Players[0])
	}
	recActAfterLeave := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+created.Room.ID+"/action", map[string]any{"type": "roll_dice"}, p1Hdrs)
	if recActAfterLeave.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when permanently left player submits action, got %d", recActAfterLeave.Code)
	}

	cancelP2()
	waitDone(t, doneP2, "p2 SSE close")
}

func TestMonopolyLaggedSSEEmitsDirectSnapshotAndDTOStabilityAndCaching(t *testing.T) {
	// 1. Lagged SSE subscriber receives direct state_update snapshot (NOT event: resync)!
	hub := realtime.NewRealtimeHub()
	roomID := uuid.New()
	sub := hub.SubscribeMinigameRoom(roomID)
	defer sub.Close()

	// Overflow subscriber buffer (>48 events) so lagged > 0!
	for v := int64(2); v <= 65; v++ {
		hub.PublishMinigameRoom(realtime.MinigameRoomEvent{
			RoomID:  roomID,
			Kind:    "state_update",
			Version: v,
		})
	}

	var buf bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		writeProjectedSSELoop(
			ctx,
			&buf,
			func() {},
			roomID.String(),
			map[string]any{"version": 1},
			1,
			func() (map[string]any, int64, string) {
				return map[string]any{"version": 65, "fresh": true}, 65, ""
			},
			sub,
			hub.ShutdownChan(),
			0,
		)
	}()

	time.Sleep(30 * time.Millisecond)
	cancel()
	<-done

	out := buf.String()
	if strings.Contains(out, "event: resync") {
		t.Fatalf("lagged SSE must emit direct state_update snapshot instead of event: resync, got:\n%s", out)
	}
	if !strings.Contains(out, "event: state_update") || !strings.Contains(out, `"version":65`) || !strings.Contains(out, `"fresh":true`) {
		t.Fatalf("expected fresh state_update v65 over SSE after lag, got:\n%s", out)
	}

	// 2. DTO caching per Version, 50-event wire tail cap, stable event timestamps & HasRolledThisTurn!
	st := newTestState(t)
	mux := newTestMux(st)
	p1 := createTestGuest(t, mux, "CacheHost")
	p1Hdrs := map[string]string{guestTokenHeader: p1.GuestToken}
	rec := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms", map[string]any{
		"mode":       "solo_ai",
		"maxPlayers": 2,
		"tokenId":    "dragon",
	}, p1Hdrs)
	var env roomEnvelopeResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &env)

	rm := managerForState(st).getRoom(env.Room.ID)
	rm.mu.Lock()
	for i := 0; i < 75; i++ {
		rm.Game.AppendSystemNotice(p1.Profile.ID, "Event tick")
	}
	rm.Game.HasRolledThisTurn = true
	rm.Game.Phase = monopoly.PhasePostRoll
	rm.Game.PendingTrade = &monopoly.TradeOffer{
		ID: "tr-1", FromPlayerID: p1.Profile.ID, ToPlayerID: rm.Game.Players[1].ID,
		OfferCash: 100, Status: "pending", CreatedAt: "2026-12-30T00:00:00.000Z",
	}
	rm.Version++
	rm.cachedGameDTO = nil
	snap1 := rm.snapshotLockedFor(p1.Profile.ID)
	snap2 := rm.snapshotLockedFor("")
	if snap1.GameState != snap2.GameState {
		rm.mu.Unlock()
		t.Fatal("expected MonopolyGameStateDTO pointer cached and reused at same room Version")
	}
	if len(snap1.GameState.Events) != 50 {
		rm.mu.Unlock()
		t.Fatalf("expected wire Events capped at 50, got %d", len(snap1.GameState.Events))
	}
	if snap1.GameState.NextEventSeq != rm.Game.EventSeq+1 {
		rm.mu.Unlock()
		t.Fatalf("expected NextEventSeq=%d preserved despite 50-event cap, got %d", rm.Game.EventSeq+1, snap1.GameState.NextEventSeq)
	}
	if snap1.GameState.Phase != "trade_pending" || !snap1.GameState.HasRolledThisTurn {
		rm.mu.Unlock()
		t.Fatalf("expected HasRolledThisTurn=true during post-roll trade_pending, phase=%s rolled=%v",
			snap1.GameState.Phase, snap1.GameState.HasRolledThisTurn)
	}
	firstEvTS := snap1.GameState.Events[0].Timestamp
	rm.UpdatedAt = rm.UpdatedAt.Add(5 * time.Minute)
	rm.Version++
	rm.cachedGameDTO = nil
	snap3 := rm.snapshotLockedFor(p1.Profile.ID)
	rm.mu.Unlock()

	if snap3.GameState.Events[0].Timestamp != firstEvTS {
		t.Fatalf("historical Event.Timestamp mutated across room.UpdatedAt advance: %q -> %q", firstEvTS, snap3.GameState.Events[0].Timestamp)
	}
	if snap3.GameState.ActiveTrade == nil || snap3.GameState.ActiveTrade.CreatedAt != "2026-12-30T00:00:00.000Z" {
		t.Fatalf("expected stable ActiveTrade.CreatedAt, got %+v", snap3.GameState.ActiveTrade)
	}
}
