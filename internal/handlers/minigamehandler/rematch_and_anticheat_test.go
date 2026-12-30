package minigamehandler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/kittens"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/uno"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
)

func createTestGuest(t *testing.T, mux http.Handler, name string) guestSessionResponse {
	t.Helper()
	rec := doJSON(t, mux, http.MethodPost, "/api/minigames/guest-session", map[string]any{
		"displayName": name,
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createTestGuest %q failed: %d %s", name, rec.Code, rec.Body.String())
	}
	var out guestSessionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode guest session: %v", err)
	}
	return out
}

func startSSESubscriber(t *testing.T, mux http.Handler, path string, headers map[string]string) (*httptest.ResponseRecorder, context.CancelFunc, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		mux.ServeHTTP(rec, req)
	}()
	// Wait briefly until initial connected frame is flushed.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(rec.Body.String(), "event: connected") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return rec, cancel, done
}

func TestMonopolySoloAndPvPRematchAndFinishedLeave(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	p1 := createTestGuest(t, mux, "TyPhuHost")
	p2 := createTestGuest(t, mux, "TyPhuGuest")

	// 1. Solo AI: Match 1 -> Finish -> verifiedResult -> /rematch -> Match 2 Turn 1
	recCreate := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms", map[string]any{
		"mode":          "solo_ai",
		"maxPlayers":    2,
		"botDifficulty": "medium",
		"tokenId":       "dragon",
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create monopoly solo = %d %s", recCreate.Code, recCreate.Body.String())
	}
	var created roomEnvelopeResponse
	_ = json.Unmarshal(recCreate.Body.Bytes(), &created)
	oldRoomID := created.Room.ID
	oldGameID := created.Room.GameState.GameID

	// Force clean finish of Match 1 and run persistence + verifier.
	mgr := managerForState(st)
	rm := mgr.getRoom(oldRoomID)
	rm.mu.Lock()
	rm.Game.TurnNumber = 12
	for i := range rm.Game.Players {
		if rm.Game.Players[i].ID == p1.Profile.ID {
			rm.Game.Players[i].Cash = 20000
			rm.Game.Players[i].Bankrupt = false
			rm.Game.Players[i].EliminationOrder = 0
		} else {
			rm.Game.Players[i].Cash = 0
			rm.Game.Players[i].Bankrupt = true
			rm.Game.Players[i].EliminationOrder = 1
		}
	}
	rm.Game.Phase = monopoly.PhaseGameOver
	rm.Game.WinnerID = p1.Profile.ID
	rm.Game.EndReason = "last_survivor"
	rm.Game.FinalStandings = monopoly.ComputeFinalStandings(rm.Game)
	persistCompletedMatchIfNeeded(context.Background(), st, mgr, rm)
	rm.mu.Unlock()

	// Verify GET returns verifiedResult.
	recGet := doJSON(t, mux, http.MethodGet, "/api/minigames/monopoly/rooms/"+oldRoomID, nil, map[string]string{guestTokenHeader: p1.GuestToken})
	var finishedSnap roomEnvelopeResponse
	_ = json.Unmarshal(recGet.Body.Bytes(), &finishedSnap)
	if finishedSnap.Room.VerifiedResult == nil || !finishedSnap.Room.VerifiedResult.IntegrityPassed || finishedSnap.Room.VerifiedResult.Outcome != verifier.OutcomeWin {
		t.Fatalf("expected verifiedResult on finished monopoly room, got %+v", finishedSnap.Room.VerifiedResult)
	}

	// Verify leave on finished room does NOT convert human to bot.
	recLeave := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+oldRoomID+"/leave", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recLeave.Code != http.StatusOK {
		t.Fatalf("leave finished monopoly = %d %s", recLeave.Code, recLeave.Body.String())
	}
	var leftResp leaveRoomResponse
	_ = json.Unmarshal(recLeave.Body.Bytes(), &leftResp)
	if leftResp.Room == nil || leftResp.Room.Players[0].PlayerType == monopoly.PlayerTypeBot {
		t.Fatalf("leave on finished monopoly corrupted player type: %+v", leftResp.Room)
	}

	// Rematch Solo AI -> immediate playing room, version=1, fresh gameId.
	recRematch := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+oldRoomID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recRematch.Code != http.StatusOK {
		t.Fatalf("monopoly solo rematch = %d %s", recRematch.Code, recRematch.Body.String())
	}
	var rem monopolyRematchResponse
	_ = json.Unmarshal(recRematch.Body.Bytes(), &rem)
	if rem.RematchRoomID == "" || rem.RematchRoomID == oldRoomID {
		t.Fatalf("expected new rematchRoomId, got %q", rem.RematchRoomID)
	}
	if rem.Room.Status != "playing" || rem.Room.Version != 1 || rem.Room.GameState == nil || rem.Room.GameState.GameID == oldGameID {
		t.Fatalf("unexpected solo rematch room state: status=%s ver=%d game=%+v", rem.Room.Status, rem.Room.Version, rem.Room.GameState)
	}

	// Play Match 2 Turn 1 (step AI if bot goes first, then human rolls dice).
	for i := 0; i < 20; i++ {
		if rem.Room.GameState.Players[rem.Room.GameState.CurrentPlayerIndex].ID == p1.Profile.ID && rem.Room.GameState.Phase == string(monopoly.PhasePreRoll) {
			break
		}
		recStep := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+rem.RematchRoomID+"/step-ai", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
		var stepResp stepAIResponse
		_ = json.Unmarshal(recStep.Body.Bytes(), &stepResp)
		rem.Room = stepResp.Room
	}
	recRoll := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+rem.RematchRoomID+"/action", map[string]any{
		"type": "roll_dice",
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recRoll.Code != http.StatusOK {
		t.Fatalf("monopoly Match 2 Turn 1 roll_dice = %d %s", recRoll.Code, recRoll.Body.String())
	}

	// 2. Online PvP: linked waiting rematch + SSE event: rematch + idempotent convergence.
	recPvP := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms", map[string]any{
		"mode":       "online_pvp",
		"maxPlayers": 2,
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	var pvpCreated roomEnvelopeResponse
	_ = json.Unmarshal(recPvP.Body.Bytes(), &pvpCreated)
	pvpID := pvpCreated.Room.ID

	doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+pvpID+"/join", map[string]any{}, map[string]string{guestTokenHeader: p2.GuestToken})
	doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+pvpID+"/start", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})

	pvpRm := mgr.getRoom(pvpID)
	pvpRm.mu.Lock()
	pvpRm.Game.Players[1].Cash = 0
	pvpRm.Game.Players[1].Bankrupt = true
	pvpRm.Game.Players[1].EliminationOrder = 1
	pvpRm.Game.Phase = monopoly.PhaseGameOver
	pvpRm.Game.WinnerID = pvpRm.Game.Players[0].ID
	pvpRm.Game.EndReason = "last_survivor"
	pvpRm.Game.FinalStandings = monopoly.ComputeFinalStandings(pvpRm.Game)
	persistCompletedMatchIfNeeded(context.Background(), st, mgr, pvpRm)
	pvpRm.mu.Unlock()

	sseRec, sseCancel, sseDone := startSSESubscriber(t, mux, "/api/minigames/monopoly/rooms/"+pvpID+"/stream?guestToken="+p2.GuestToken, nil)

	recRem1 := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+pvpID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recRem1.Code != http.StatusOK {
		t.Fatalf("pvp rematch p1 = %d %s", recRem1.Code, recRem1.Body.String())
	}
	var rem1 monopolyRematchResponse
	_ = json.Unmarshal(recRem1.Body.Bytes(), &rem1)
	if rem1.Room.Status != "waiting" {
		t.Fatalf("expected PvP rematch room status=waiting, got %s", rem1.Room.Status)
	}

	// Player 2 clicks rematch on old room -> converges to same successor room and auto-joins.
	recRem2 := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms/"+pvpID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p2.GuestToken})
	if recRem2.Code != http.StatusOK {
		t.Fatalf("pvp rematch p2 = %d %s", recRem2.Code, recRem2.Body.String())
	}
	var rem2 monopolyRematchResponse
	_ = json.Unmarshal(recRem2.Body.Bytes(), &rem2)
	if rem2.RematchRoomID != rem1.RematchRoomID || len(rem2.Room.Players) != 2 {
		t.Fatalf("expected p2 convergence to %s with 2 players, got %s (%d players)", rem1.RematchRoomID, rem2.RematchRoomID, len(rem2.Room.Players))
	}

	time.Sleep(40 * time.Millisecond)
	sseCancel()
	<-sseDone
	sseBody := sseRec.Body.String()
	if !strings.Contains(sseBody, "event: rematch") || !strings.Contains(sseBody, rem1.RematchRoomID) {
		t.Fatalf("expected SSE event: rematch containing %s, got:\n%s", rem1.RematchRoomID, sseBody)
	}
}

func TestGunnyRematchStealthAntiCheatReplayAndDraw(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	p1 := createTestGuest(t, mux, "SniperHost")
	p2 := createTestGuest(t, mux, "SniperGuest")

	// 1. Online PvP match for stealth projection, wire anti-cheat, turnSecondsUsed, POW/Triple, LastShotReplay.
	recCreate := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms", map[string]any{
		"mode":       "online_pvp",
		"mapId":      "bridge",
		"maxPlayers": 2,
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create gunny pvp = %d %s", recCreate.Code, recCreate.Body.String())
	}
	var created gunnyRoomEnvelopeResponse
	_ = json.Unmarshal(recCreate.Body.Bytes(), &created)
	roomID := created.Room.ID

	doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+roomID+"/join", map[string]any{"team": 2}, map[string]string{guestTokenHeader: p2.GuestToken})
	doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+roomID+"/start", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})

	mgr := gunnyManagerForState(st)
	rm := mgr.getRoom(roomID)
	rm.mu.Lock()
	// Ensure p1 is active, has full rage + items, and TurnStartedAt is 4 seconds ago.
	rm.Game.ActiveActorID = p1.Profile.ID
	rm.Game.Actors[0].Dander = 200
	rm.Game.Actors[0].Energy = 240
	rm.Game.Actors[0].ItemCharges[gunny.ItemHide] = 1
	rm.Game.Actors[0].ItemCharges[gunny.ItemTriple] = 1
	rm.Game.LastShotReplay = &gunny.ShotReplay{Seq: 1, ShooterID: p1.Profile.ID}
	origTurnStart := time.Now().UTC().Add(-4 * time.Second)
	rm.TurnStartedAt = origTurnStart
	rm.mu.Unlock()

	// Wire JSON must NOT leak rngState or nextWindTenths.
	recRaw := doJSON(t, mux, http.MethodGet, "/api/minigames/gunny/rooms/"+roomID, nil, map[string]string{guestTokenHeader: p1.GuestToken})
	if strings.Contains(recRaw.Body.String(), "rngState") || strings.Contains(recRaw.Body.String(), "nextWindTenths") {
		t.Fatalf("gunny wire DTO leaked RNG/wind state: %s", recRaw.Body.String())
	}

	// Use ItemHide: clears LastShotReplay and does NOT reset TurnStartedAt.
	recHide := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+roomID+"/action", map[string]any{
		"type":   "use_item",
		"itemId": "hide",
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recHide.Code != http.StatusOK {
		t.Fatalf("use_item hide = %d %s", recHide.Code, recHide.Body.String())
	}
	var afterHide gunnyRoomEnvelopeResponse
	_ = json.Unmarshal(recHide.Body.Bytes(), &afterHide)
	if afterHide.Room.GameState.LastShotReplay != nil {
		t.Fatalf("expected LastShotReplay cleared on use_item, got %+v", afterHide.Room.GameState.LastShotReplay)
	}
	if afterHide.Room.GameState.TurnStartedAt != origTurnStart.UnixMilli() {
		t.Fatalf("TurnStartedAt must not reset on use_item: got %d want %d", afterHide.Room.GameState.TurnStartedAt, origTurnStart.UnixMilli())
	}

	// Stealth projection: owner sees real coords & hideTurns > 0; opponent & spectator see (-1, -1) & hideTurns == 0.
	if afterHide.Room.GameState.Actors[0].X < 0 || afterHide.Room.GameState.Actors[0].Statuses.HideTurns <= 0 {
		t.Fatalf("owner must see own real coords & hideTurns, got %+v", afterHide.Room.GameState.Actors[0])
	}
	for label, hdrs := range map[string]map[string]string{
		"opponent":  {guestTokenHeader: p2.GuestToken},
		"spectator": nil,
	} {
		recView := doJSON(t, mux, http.MethodGet, "/api/minigames/gunny/rooms/"+roomID, nil, hdrs)
		var view gunnyRoomEnvelopeResponse
		_ = json.Unmarshal(recView.Body.Bytes(), &view)
		hiddenActor := view.Room.GameState.Actors[0]
		if hiddenActor.X != -1 || hiddenActor.Y != -1 || hiddenActor.Statuses.HideTurns != 0 {
			t.Fatalf("%s leaked stealthed actor coords/hideTurns: %+v", label, hiddenActor)
		}
	}

	// ItemTriple + TogglePow conflict: TogglePow must be rejected (400) without wiping BallCount == 3.
	recTriple := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+roomID+"/action", map[string]any{
		"type":   "use_item",
		"itemId": "triple",
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recTriple.Code != http.StatusOK {
		t.Fatalf("use_item triple = %d %s", recTriple.Code, recTriple.Body.String())
	}
	recPow := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+roomID+"/action", map[string]any{
		"type": "toggle_pow",
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recPow.Code != http.StatusBadRequest {
		t.Fatalf("toggle_pow after triple must be rejected 400, got %d %s", recPow.Code, recPow.Body.String())
	}
	rm.mu.Lock()
	if rm.Game.TurnMods.BallCount != 3 {
		rm.mu.Unlock()
		t.Fatalf("failed toggle_pow silently destroyed BallCount: got %d want 3", rm.Game.TurnMods.BallCount)
	}
	// Reset TurnStartedAt to 5s ago and verify server ignores client turnSecondsUsed: 0 on fire.
	rm.TurnStartedAt = time.Now().UTC().Add(-5 * time.Second)
	delayBefore := rm.Game.Actors[0].Delay
	rm.mu.Unlock()

	recFire := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+roomID+"/action", map[string]any{
		"type":            "fire",
		"angle":           45,
		"power":           35,
		"turnSecondsUsed": 0,
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recFire.Code != http.StatusOK {
		t.Fatalf("gunny fire = %d %s", recFire.Code, recFire.Body.String())
	}
	rm.mu.Lock()
	delayDelta := rm.Game.Actors[0].Delay - delayBefore
	// Base fire delay (weapon ~90 + triple item delay) + 5s*12 = +60 time penalty.
	if delayDelta < 120 {
		rm.mu.Unlock()
		t.Fatalf("expected server-computed turnSecondsUsed delay penalty, got delta=%d", delayDelta)
	}
	// Force mutual-KO draw to verify draw semantics + finished-room leave + PvP rematch.
	rm.Game.Actors[0].HP = 0
	rm.Game.Actors[0].Alive = false
	rm.Game.Actors[0].KOReason = "damage"
	rm.Game.Actors[1].HP = 0
	rm.Game.Actors[1].Alive = false
	rm.Game.Actors[1].KOReason = "damage"
	rm.Game.Phase = gunny.PhaseGameOver
	rm.Game.WinnerTeam = 0
	rm.Game.WinnerID = ""
	rm.Game.EndReason = "double_ko"
	rm.Game.FinalStandings = gunny.ComputeFinalStandings(rm.Game)
	persistCompletedGunnyMatchIfNeeded(context.Background(), st, mgr, rm)
	rm.mu.Unlock()

	recFin := doJSON(t, mux, http.MethodGet, "/api/minigames/gunny/rooms/"+roomID, nil, map[string]string{guestTokenHeader: p1.GuestToken})
	var finSnap gunnyRoomEnvelopeResponse
	_ = json.Unmarshal(recFin.Body.Bytes(), &finSnap)
	if finSnap.Room.GameState.WinnerTeam != nil {
		t.Fatalf("mutual-KO draw must have winnerTeam=nil, got %v", *finSnap.Room.GameState.WinnerTeam)
	}
	if finSnap.Room.VerifiedResult == nil || !finSnap.Room.VerifiedResult.IsDraw || finSnap.Room.VerifiedResult.Outcome != verifier.OutcomeDraw {
		t.Fatalf("expected verified draw result, got %+v", finSnap.Room.VerifiedResult)
	}

	// Leave on finished Gunny room does NOT mutate human to bot.
	recLeave := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+roomID+"/leave", map[string]any{}, map[string]string{guestTokenHeader: p2.GuestToken})
	var leftResp gunnyLeaveRoomResponse
	_ = json.Unmarshal(recLeave.Body.Bytes(), &leftResp)
	if leftResp.Room == nil || leftResp.Room.Players[1].IsBot {
		t.Fatalf("leave on finished gunny room converted human to bot: %+v", leftResp.Room)
	}

	// PvP Rematch convergence + SSE event: rematch.
	sseRec, sseCancel, sseDone := startSSESubscriber(t, mux, "/api/minigames/gunny/rooms/"+roomID+"/stream?guestToken="+p2.GuestToken, nil)
	recRem1 := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+roomID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
	recRem2 := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+roomID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p2.GuestToken})
	var rem1, rem2 gunnyRematchResponse
	_ = json.Unmarshal(recRem1.Body.Bytes(), &rem1)
	_ = json.Unmarshal(recRem2.Body.Bytes(), &rem2)
	if rem1.RematchRoomID == "" || rem1.RematchRoomID != rem2.RematchRoomID || rem2.Room.Status != "waiting" || len(rem2.Room.Players) != 2 {
		t.Fatalf("gunny pvp rematch convergence failed: rem1=%+v rem2=%+v", rem1, rem2)
	}
	time.Sleep(40 * time.Millisecond)
	sseCancel()
	<-sseDone
	if !strings.Contains(sseRec.Body.String(), "event: rematch") {
		t.Fatalf("expected gunny SSE event: rematch, got:\n%s", sseRec.Body.String())
	}

	// 2. Solo AI Gunny rematch -> auto-start playing version=1 + Match 2 Turn 1 move & fire!
	recSolo := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms", map[string]any{
		"mode":   "solo_pvp",
		"mapId":  "bridge",
		"weapon": "luudan",
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	var soloCreated gunnyRoomEnvelopeResponse
	_ = json.Unmarshal(recSolo.Body.Bytes(), &soloCreated)
	soloRm := mgr.getRoom(soloCreated.Room.ID)
	soloRm.mu.Lock()
	soloRm.Game.Actors[1].HP = 0
	soloRm.Game.Actors[1].Alive = false
	soloRm.Game.Actors[1].KOReason = "damage"
	soloRm.Game.Phase = gunny.PhaseGameOver
	soloRm.Game.WinnerTeam = 1
	soloRm.Game.EndReason = "team_eliminated"
	soloRm.Game.FinalStandings = gunny.ComputeFinalStandings(soloRm.Game)
	soloRm.Game.WinnerID = soloRm.Game.FinalStandings[0].PlayerID
	persistCompletedGunnyMatchIfNeeded(context.Background(), st, mgr, soloRm)
	soloRm.mu.Unlock()

	recSoloRem := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+soloCreated.Room.ID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recSoloRem.Code != http.StatusOK {
		t.Fatalf("gunny solo rematch = %d %s", recSoloRem.Code, recSoloRem.Body.String())
	}
	var soloRem gunnyRematchResponse
	_ = json.Unmarshal(recSoloRem.Body.Bytes(), &soloRem)
	if soloRem.Room.Status != "playing" || soloRem.Room.Version != 1 || soloRem.Room.GameState == nil {
		t.Fatalf("unexpected gunny solo rematch room: %+v", soloRem.Room)
	}
	// Make sure Match 2 Turn 1 works (step AI if bot starts first, then human skips/moves).
	for i := 0; i < 4; i++ {
		if soloRem.Room.GameState.ActiveActorID == p1.Profile.ID {
			break
		}
		recStep := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+soloRem.RematchRoomID+"/step-ai", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
		var stepResp gunnyStepAIResponse
		_ = json.Unmarshal(recStep.Body.Bytes(), &stepResp)
		soloRem.Room = stepResp.Room
	}
	recM2Turn1 := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms/"+soloRem.RematchRoomID+"/action", map[string]any{
		"type": "skip",
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recM2Turn1.Code != http.StatusOK {
		t.Fatalf("gunny Match 2 Turn 1 failed: %d %s", recM2Turn1.Code, recM2Turn1.Body.String())
	}
}

func TestUnoRematchNextRoundGuardSSEEmoteAndFinishedLeave(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	p1 := createTestGuest(t, mux, "UnoHost")
	p2 := createTestGuest(t, mux, "UnoGuest")

	// 1. Online PvP: SSE emote kind, next_round non-host guard, finished leave, PvP rematch.
	recCreate := doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms", map[string]any{
		"mode":       "classic",
		"maxPlayers": 2,
		"aiCount":    0,
		"autoStart":  false,
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	var created unoRoomEnvelopeResponse
	_ = json.Unmarshal(recCreate.Body.Bytes(), &created)
	pvpID := created.Room.ID

	doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms/"+pvpID+"/join", map[string]any{}, map[string]string{guestTokenHeader: p2.GuestToken})
	doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms/"+pvpID+"/start", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})

	sseRec, sseCancel, sseDone := startSSESubscriber(t, mux, "/api/minigames/uno/rooms/"+pvpID+"/stream?guestToken="+p2.GuestToken, nil)

	// Send emote: SSE must emit event: emote (NOT state_update).
	recEmote := doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms/"+pvpID+"/action", map[string]any{
		"action":  "send_emote",
		"emoteId": "gg",
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recEmote.Code != http.StatusOK {
		t.Fatalf("uno emote = %d %s", recEmote.Code, recEmote.Body.String())
	}
	time.Sleep(30 * time.Millisecond)

	// Put game in PhaseRoundOver and verify non-host p2 is rejected 403 on next_round.
	mgr := unoManagerForState(st)
	rm := mgr.getRoom(pvpID)
	rm.mu.Lock()
	rm.Game.Phase = uno.PhaseRoundOver
	rm.Game.RoundWinnerID = p1.Profile.ID
	rm.mu.Unlock()

	recNonHost := doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms/"+pvpID+"/action", map[string]any{
		"action": "next_round",
	}, map[string]string{guestTokenHeader: p2.GuestToken})
	if recNonHost.Code != http.StatusForbidden {
		t.Fatalf("non-host next_round must be 403, got %d %s", recNonHost.Code, recNonHost.Body.String())
	}

	// Finish match cleanly conserving all 108 cards.
	rm.mu.Lock()
	rm.Game.DiscardPile = append(rm.Game.DiscardPile, rm.Game.Players[0].Hand...)
	rm.Game.Players[0].Hand = nil
	pts := uno.HandPoints(rm.Game.Players[1].Hand)
	rm.Game.Players[0].RoundPoints = pts
	rm.Game.Players[0].Score = pts
	rm.Game.RoundWinnerID = p1.Profile.ID
	rm.Game.MatchWinnerID = p1.Profile.ID
	rm.Game.RoundEndReason = "empty_hand"
	rm.Game.Phase = uno.PhaseMatchOver
	rm.Game.FinalStandings = uno.ComputeFinalStandings(rm.Game)
	persistCompletedUnoMatchIfNeeded(context.Background(), st, mgr, rm)
	rm.mu.Unlock()

	// Leave on finished UNO room keeps player human.
	recLeave := doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms/"+pvpID+"/leave", map[string]any{}, map[string]string{guestTokenHeader: p2.GuestToken})
	var leftResp unoLeaveRoomResponse
	_ = json.Unmarshal(recLeave.Body.Bytes(), &leftResp)
	if leftResp.Room == nil || leftResp.Room.Players[1].IsAI {
		t.Fatalf("leave on finished uno room converted human to AI: %+v", leftResp.Room)
	}

	// Rematch convergence + SSE event: rematch.
	recRem1 := doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms/"+pvpID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
	recRem2 := doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms/"+pvpID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p2.GuestToken})
	var rem1, rem2 unoRematchResponse
	_ = json.Unmarshal(recRem1.Body.Bytes(), &rem1)
	_ = json.Unmarshal(recRem2.Body.Bytes(), &rem2)
	if rem1.RematchRoomID == "" || rem1.RematchRoomID != rem2.RematchRoomID || rem2.Room.Status != "waiting" || len(rem2.Room.Players) != 2 {
		t.Fatalf("uno pvp rematch convergence failed: rem1=%+v rem2=%+v", rem1, rem2)
	}

	time.Sleep(40 * time.Millisecond)
	sseCancel()
	<-sseDone
	sseBody := sseRec.Body.String()
	if !strings.Contains(sseBody, "event: emote") || !strings.Contains(sseBody, "event: rematch") {
		t.Fatalf("expected UNO SSE to emit both event: emote and event: rematch, got:\n%s", sseBody)
	}

	// 2. Solo AI UNO rematch -> auto-start playing version=1 + Match 2 Turn 1 draw!
	recSolo := doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms", map[string]any{
		"mode":       "classic",
		"maxPlayers": 2,
		"aiCount":    1,
		"autoStart":  true,
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	var soloCreated unoRoomEnvelopeResponse
	_ = json.Unmarshal(recSolo.Body.Bytes(), &soloCreated)
	soloRm := mgr.getRoom(soloCreated.Room.ID)
	soloRm.mu.Lock()
	soloRm.Game.DiscardPile = append(soloRm.Game.DiscardPile, soloRm.Game.Players[0].Hand...)
	soloRm.Game.Players[0].Hand = nil
	sPts := uno.HandPoints(soloRm.Game.Players[1].Hand)
	soloRm.Game.Players[0].RoundPoints = sPts
	soloRm.Game.Players[0].Score = sPts
	soloRm.Game.RoundWinnerID = p1.Profile.ID
	soloRm.Game.MatchWinnerID = p1.Profile.ID
	soloRm.Game.RoundEndReason = "empty_hand"
	soloRm.Game.Phase = uno.PhaseMatchOver
	soloRm.Game.FinalStandings = uno.ComputeFinalStandings(soloRm.Game)
	persistCompletedUnoMatchIfNeeded(context.Background(), st, mgr, soloRm)
	soloRm.mu.Unlock()

	recSoloRem := doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms/"+soloCreated.Room.ID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
	var soloRem unoRematchResponse
	_ = json.Unmarshal(recSoloRem.Body.Bytes(), &soloRem)
	if soloRem.Room.Status != "playing" || soloRem.Room.Version != 1 || soloRem.Room.GameState == nil {
		t.Fatalf("unexpected uno solo rematch: %+v", soloRem.Room)
	}
	// Step AI if bot has first turn, then human executes a valid Match 2 Turn 1 action for the active phase.
	for i := 0; i < 6; i++ {
		if soloRem.Room.GameState.CurrentPlayerID == p1.Profile.ID {
			break
		}
		recStep := doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms/"+soloRem.RematchRoomID+"/step-ai", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
		var stepResp unoStepAIResponse
		_ = json.Unmarshal(recStep.Body.Bytes(), &stepResp)
		soloRem.Room = stepResp.Room
	}
	m2Body := map[string]any{"action": "draw_card"}
	switch soloRem.Room.GameState.Phase {
	case uno.PhaseAwaitingColor:
		m2Body = map[string]any{"action": "select_color", "chosenColor": "RED"}
	case uno.PhaseAwaitingChallenge:
		m2Body = map[string]any{"action": "accept_draw4"}
	}
	recM2Draw := doJSON(t, mux, http.MethodPost, "/api/minigames/uno/rooms/"+soloRem.RematchRoomID+"/action", m2Body, map[string]string{guestTokenHeader: p1.GuestToken})
	if recM2Draw.Code != http.StatusOK {
		t.Fatalf("uno Match 2 Turn 1 action (%+v, phase=%s) failed: %d %s", m2Body, soloRem.Room.GameState.Phase, recM2Draw.Code, recM2Draw.Body.String())
	}
}

func TestKittensRematchBlindCurseAntiCheatSSEEmoteAndFinishedLeave(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	p1 := createTestGuest(t, mux, "CatHost")
	p2 := createTestGuest(t, mux, "CatGuest")

	// 1. Solo AI Kittens: Blind Curse anti-cheat + Match 1 finish -> /rematch -> Match 2 Turn 1!
	recSolo := doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms", map[string]any{
		"mode":       "chaos",
		"maxPlayers": 2,
		"aiCount":    1,
		"autoStart":  true,
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recSolo.Code != http.StatusCreated {
		t.Fatalf("create kittens solo = %d %s", recSolo.Code, recSolo.Body.String())
	}
	var soloCreated kittensRoomEnvelopeResponse
	_ = json.Unmarshal(recSolo.Body.Bytes(), &soloCreated)
	soloID := soloCreated.Room.ID

	mgr := kittensManagerForState(st)
	rm := mgr.getRoom(soloID)
	rm.mu.Lock()
	rm.Game.CurrentPlayerIndex = 0
	rm.Game.Phase = kittens.PhaseWaitingTurn
	rm.Game.Players[0].IsBlind = true
	// Pick a non-targeted playable action card in p1's hand (e.g., skip/shuffle/see_future) or swap from DrawPile conserving all cards.
	realCardID := ""
	isEasyBlindPlayable := func(code kittens.CardCode) bool {
		return code == kittens.CodeSkip || code == kittens.CodeShuffle || code == kittens.CodeSeeFuture || code == kittens.CodeAttack
	}
	for i, c := range rm.Game.Players[0].Hand {
		if isEasyBlindPlayable(c.Code) {
			rm.Game.Players[0].Hand[0], rm.Game.Players[0].Hand[i] = rm.Game.Players[0].Hand[i], rm.Game.Players[0].Hand[0]
			realCardID = rm.Game.Players[0].Hand[0].ID
			break
		}
	}
	if realCardID == "" {
		for i, c := range rm.Game.DrawPile {
			if isEasyBlindPlayable(c.Code) {
				rm.Game.DrawPile[i], rm.Game.Players[0].Hand[0] = rm.Game.Players[0].Hand[0], rm.Game.DrawPile[i]
				realCardID = rm.Game.Players[0].Hand[0].ID
				break
			}
		}
	}
	rm.mu.Unlock()

	if realCardID != "" {
		// Cached real card ID must be REJECTED (400) while IsBlind == true!
		recBypass := doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms/"+soloID+"/action", map[string]any{
			"action": "play_card",
			"cardId": realCardID,
		}, map[string]string{guestTokenHeader: p1.GuestToken})
		if recBypass.Code != http.StatusBadRequest {
			t.Fatalf("Blind Curse must reject real card ID %q with 400, got %d %s", realCardID, recBypass.Code, recBypass.Body.String())
		}
		// Blind placeholder "blind_0" must be ACCEPTED!
		recBlind := doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms/"+soloID+"/action", map[string]any{
			"action": "play_card",
			"cardId": "blind_0",
		}, map[string]string{guestTokenHeader: p1.GuestToken})
		if recBlind.Code != http.StatusOK {
			t.Fatalf("Blind Curse must accept blind_0, got %d %s", recBlind.Code, recBlind.Body.String())
		}
	}

	// Finish Match 1 cleanly conserving all cards.
	rm.mu.Lock()
	rm.Game.DiscardPile = append(rm.Game.DiscardPile, rm.Game.Players[1].Hand...)
	rm.Game.Players[1].Hand = nil
	rm.Game.Players[1].Alive = false
	rm.Game.Players[1].Eliminated = true
	rm.Game.Players[1].EliminatedOrder = 1
	rm.Game.Players[1].EliminatedBy = "exploding_kitten"
	rm.Game.WinnerID = p1.Profile.ID
	rm.Game.Phase = kittens.PhaseMatchOver
	rm.Game.FinalStandings = kittens.ComputeFinalStandings(rm.Game)
	persistCompletedKittensMatchIfNeeded(context.Background(), st, mgr, rm)
	rm.mu.Unlock()

	// Verify GET returns valid verifiedResult.
	recFin := doJSON(t, mux, http.MethodGet, "/api/minigames/kittens/rooms/"+soloID, nil, map[string]string{guestTokenHeader: p1.GuestToken})
	var finSnap kittensRoomEnvelopeResponse
	_ = json.Unmarshal(recFin.Body.Bytes(), &finSnap)
	if finSnap.Room.VerifiedResult == nil || !finSnap.Room.VerifiedResult.IntegrityPassed {
		t.Fatalf("expected valid verifiedResult on kittens finish, got %+v", finSnap.Room.VerifiedResult)
	}

	// Leave on finished room does not convert human to AI.
	recLeave := doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms/"+soloID+"/leave", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
	var leftResp kittensLeaveRoomResponse
	_ = json.Unmarshal(recLeave.Body.Bytes(), &leftResp)
	if leftResp.Room == nil || leftResp.Room.Players[0].IsAI {
		t.Fatalf("leave on finished kittens room converted human to AI: %+v", leftResp.Room)
	}

	// Solo Rematch -> playing version=1 + Match 2 Turn 1 draw!
	recSoloRem := doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms/"+soloID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recSoloRem.Code != http.StatusOK {
		t.Fatalf("kittens solo rematch = %d %s", recSoloRem.Code, recSoloRem.Body.String())
	}
	var soloRem kittensRematchResponse
	_ = json.Unmarshal(recSoloRem.Body.Bytes(), &soloRem)
	if soloRem.Room.Status != "playing" || soloRem.Room.Version != 1 || soloRem.Room.GameState == nil {
		t.Fatalf("unexpected kittens solo rematch: %+v", soloRem.Room)
	}
	// Put a safe non-kitten card on top of DrawPile so Match 2 Turn 1 draw cleanly transitions.
	remRm := mgr.getRoom(soloRem.RematchRoomID)
	remRm.mu.Lock()
	remRm.Game.CurrentPlayerIndex = 0
	for i := len(remRm.Game.DrawPile) - 1; i >= 0; i-- {
		if remRm.Game.DrawPile[i].Code != kittens.CodeExplodingKitten && remRm.Game.DrawPile[i].Code != kittens.CodeImplodingKitten {
			top := len(remRm.Game.DrawPile) - 1
			remRm.Game.DrawPile[i], remRm.Game.DrawPile[top] = remRm.Game.DrawPile[top], remRm.Game.DrawPile[i]
			break
		}
	}
	remRm.mu.Unlock()
	recDraw := doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms/"+soloRem.RematchRoomID+"/action", map[string]any{
		"action": "draw_card",
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recDraw.Code != http.StatusOK {
		t.Fatalf("kittens Match 2 Turn 1 draw = %d %s", recDraw.Code, recDraw.Body.String())
	}

	// 2. Online PvP: SSE event: emote & event: rematch + convergence.
	recPvP := doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms", map[string]any{
		"mode":       "classic",
		"maxPlayers": 2,
		"aiCount":    0,
		"autoStart":  false,
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	var pvpCreated kittensRoomEnvelopeResponse
	_ = json.Unmarshal(recPvP.Body.Bytes(), &pvpCreated)
	pvpID := pvpCreated.Room.ID

	doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms/"+pvpID+"/join", map[string]any{}, map[string]string{guestTokenHeader: p2.GuestToken})
	doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms/"+pvpID+"/start", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})

	sseRec, sseCancel, sseDone := startSSESubscriber(t, mux, "/api/minigames/kittens/rooms/"+pvpID+"/stream?guestToken="+p2.GuestToken, nil)

	recKittenEmote := doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms/"+pvpID+"/action", map[string]any{
		"action":  "send_emote",
		"emoteId": "cat",
	}, map[string]string{guestTokenHeader: p1.GuestToken})
	if recKittenEmote.Code != http.StatusOK {
		t.Fatalf("kittens send_emote = %d %s", recKittenEmote.Code, recKittenEmote.Body.String())
	}
	time.Sleep(30 * time.Millisecond)

	pvpRm := mgr.getRoom(pvpID)
	pvpRm.mu.Lock()
	pvpRm.Game.DiscardPile = append(pvpRm.Game.DiscardPile, pvpRm.Game.Players[1].Hand...)
	pvpRm.Game.Players[1].Hand = nil
	pvpRm.Game.Players[1].Alive = false
	pvpRm.Game.Players[1].Eliminated = true
	pvpRm.Game.Players[1].EliminatedOrder = 1
	pvpRm.Game.WinnerID = p1.Profile.ID
	pvpRm.Game.Phase = kittens.PhaseMatchOver
	pvpRm.Game.FinalStandings = kittens.ComputeFinalStandings(pvpRm.Game)
	persistCompletedKittensMatchIfNeeded(context.Background(), st, mgr, pvpRm)
	pvpRm.mu.Unlock()

	recRem1 := doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms/"+pvpID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p1.GuestToken})
	recRem2 := doJSON(t, mux, http.MethodPost, "/api/minigames/kittens/rooms/"+pvpID+"/rematch", map[string]any{}, map[string]string{guestTokenHeader: p2.GuestToken})
	var rem1, rem2 kittensRematchResponse
	_ = json.Unmarshal(recRem1.Body.Bytes(), &rem1)
	_ = json.Unmarshal(recRem2.Body.Bytes(), &rem2)
	if rem1.RematchRoomID == "" || rem1.RematchRoomID != rem2.RematchRoomID || rem2.Room.Status != "waiting" || len(rem2.Room.Players) != 2 {
		t.Fatalf("kittens pvp rematch convergence failed: rem1=%+v rem2=%+v", rem1, rem2)
	}

	time.Sleep(40 * time.Millisecond)
	sseCancel()
	<-sseDone
	sseBody := sseRec.Body.String()
	if !strings.Contains(sseBody, "event: emote") || !strings.Contains(sseBody, "event: rematch") {
		t.Fatalf("expected kittens SSE to emit event: emote and event: rematch, got:\n%s", sseBody)
	}
}

func TestSecurityClaimedGuestRejectionWeightedELOAndClientIP(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)

	// 1. Create guest, claim into user, then verify old guest token is REJECTED with 401 everywhere.
	g := createTestGuest(t, mux, "DisposableGuest")
	_, jwtTok := signUserJWT(t, st, "verifieduser")

	recClaim := doJSON(t, mux, http.MethodPost, "/api/minigames/guest-session/claim", map[string]any{
		"guestToken": g.GuestToken,
	}, map[string]string{
		"Authorization": "Bearer " + jwtTok,
	})
	if recClaim.Code != http.StatusOK {
		t.Fatalf("claim guest = %d %s", recClaim.Code, recClaim.Body.String())
	}

	// GET guest-session with claimed token -> 401
	if rec := doJSON(t, mux, http.MethodGet, "/api/minigames/guest-session", nil, map[string]string{guestTokenHeader: g.GuestToken}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET guest-session with claimed token = %d, want 401", rec.Code)
	}
	// PATCH guest-session with claimed token -> 401
	if rec := doJSON(t, mux, http.MethodPatch, "/api/minigames/guest-session", map[string]any{"displayName": "Stolen"}, map[string]string{guestTokenHeader: g.GuestToken}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("PATCH guest-session with claimed token = %d, want 401", rec.Code)
	}
	// Create room with claimed token -> 401
	if rec := doJSON(t, mux, http.MethodPost, "/api/minigames/monopoly/rooms", map[string]any{"mode": "solo_ai"}, map[string]string{guestTokenHeader: g.GuestToken}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST monopoly/rooms with claimed token = %d, want 401", rec.Code)
	}

	// 2. Weighted ELO merge prevents cherry-picking (1100*10 + 1500*1)/11 = 1136 (NOT 1500).
	if got := weightedMergeELO(1100, 10, 1500, 1, 600); got != 1136 {
		t.Fatalf("weightedMergeELO = %d, want 1136", got)
	}

	// 3. Trusted proxy ClientIP checks.
	untrusted := httptest.NewRequest(http.MethodGet, "/health", nil)
	untrusted.RemoteAddr = "198.51.100.77:54321"
	untrusted.Header.Set("CF-Connecting-IP", "1.2.3.4")
	untrusted.Header.Set("X-Forwarded-For", "5.6.7.8")
	if got := redisclient.ClientIP(untrusted); got != "198.51.100.77" {
		t.Fatalf("untrusted proxy ClientIP spoofed: got %q want 198.51.100.77", got)
	}

	trusted := httptest.NewRequest(http.MethodGet, "/health", nil)
	trusted.RemoteAddr = "127.0.0.1:54321"
	trusted.Header.Set("CF-Connecting-IP", "203.0.113.9")
	if got := redisclient.ClientIP(trusted); got != "203.0.113.9" {
		t.Fatalf("trusted loopback proxy ClientIP failed: got %q want 203.0.113.9", got)
	}
}
