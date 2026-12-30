package minigamehandler

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

func TestBomberOnline2PLifecycleActionsRematchAndStats(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)

	p1ID, p1JWT := signUserJWT(t, st, "bomber_host_p1")
	p1Hdrs := map[string]string{"Authorization": "Bearer " + p1JWT}

	guest := createTestGuest(t, mux, "Khách Đặt Boom P2")
	p2Hdrs := map[string]string{guestTokenHeader: guest.GuestToken}

	// 1. P1 creates a waiting online room.
	recCreate := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms", map[string]any{
		"mode":        "online_pvp",
		"mapId":       "portal_lab",
		"maxPlayers":  2,
		"characterId": "classic",
		"autoStart":   false,
	}, p1Hdrs)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create bomber room = %d %s", recCreate.Code, recCreate.Body.String())
	}
	var created bomberRoomEnvelopeResponse
	_ = json.Unmarshal(recCreate.Body.Bytes(), &created)
	if created.Room.Status != "waiting" || len(created.Room.RoomCode) != 6 || created.Room.HostActorID != p1ID.String() {
		t.Fatalf("unexpected created bomber room: %+v", created.Room)
	}

	// 2. Public GET /rooms lists the waiting room.
	recList := doJSON(t, mux, http.MethodGet, "/api/minigames/bomber/rooms", nil, nil)
	if recList.Code != http.StatusOK || !strings.Contains(recList.Body.String(), created.Room.RoomCode) {
		t.Fatalf("list bomber rooms = %d %s", recList.Code, recList.Body.String())
	}

	// 3. P2 joins by room code and updates character via /config.
	recJoin := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+created.Room.RoomCode+"/join", map[string]any{
		"characterId": "cyber",
	}, p2Hdrs)
	if recJoin.Code != http.StatusOK {
		t.Fatalf("join bomber room = %d %s", recJoin.Code, recJoin.Body.String())
	}
	recCfg := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+created.Room.ID+"/config", map[string]any{
		"characterId": "ninja",
		"ready":       true,
	}, p2Hdrs)
	if recCfg.Code != http.StatusOK {
		t.Fatalf("config bomber room = %d %s", recCfg.Code, recCfg.Body.String())
	}

	// 4. Host starts the match and submits movement + bomb + emote + forfeit.
	recStart := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+created.Room.ID+"/start", map[string]any{}, p1Hdrs)
	if recStart.Code != http.StatusOK {
		t.Fatalf("start bomber room = %d %s", recStart.Code, recStart.Body.String())
	}
	if strings.Contains(recStart.Body.String(), "hiddenPowerUps") || strings.Contains(recStart.Body.String(), "rngState") {
		t.Fatalf("start response leaked internal engine state: %s", recStart.Body.String())
	}

	recMove := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+created.Room.ID+"/action", map[string]any{
		"action":    "move",
		"direction": "right",
	}, p1Hdrs)
	if recMove.Code != http.StatusOK {
		t.Fatalf("move action = %d %s", recMove.Code, recMove.Body.String())
	}
	recBomb := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+created.Room.ID+"/action", map[string]any{
		"action": "place_bomb",
	}, p1Hdrs)
	if recBomb.Code != http.StatusOK {
		t.Fatalf("place_bomb action = %d %s", recBomb.Code, recBomb.Body.String())
	}
	recEmote := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+created.Room.ID+"/action", map[string]any{
		"action":  "send_emote",
		"emoteId": "boom",
	}, p2Hdrs)
	if recEmote.Code != http.StatusOK || !strings.Contains(recEmote.Body.String(), `"emoteId":"boom"`) {
		t.Fatalf("send_emote = %d %s", recEmote.Code, recEmote.Body.String())
	}

	// P2 forfeits -> P1 wins with VerifiedResult + leaderboard & history persisted!
	recForfeit := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+created.Room.ID+"/action", map[string]any{
		"action": "forfeit",
	}, p2Hdrs)
	if recForfeit.Code != http.StatusOK {
		t.Fatalf("forfeit = %d %s", recForfeit.Code, recForfeit.Body.String())
	}
	var finished bomberRoomEnvelopeResponse
	_ = json.Unmarshal(recForfeit.Body.Bytes(), &finished)
	if finished.Room.Status != "finished" || finished.Room.VerifiedResult == nil || !finished.Room.VerifiedResult.IntegrityPassed {
		t.Fatalf("expected verified finished bomber room, got %+v", finished.Room)
	}

	// 5. Leaderboard & History reflect the completed match.
	recLB := doJSON(t, mux, http.MethodGet, "/api/minigames/bomber/leaderboard?sort=elo", nil, p1Hdrs)
	if recLB.Code != http.StatusOK {
		t.Fatalf("leaderboard = %d %s", recLB.Code, recLB.Body.String())
	}
	var lb mgmodel.BomberLeaderboardResponse
	_ = json.Unmarshal(recLB.Body.Bytes(), &lb)
	if lb.Total != 2 || lb.MyEntry == nil || lb.MyEntry.Wins != 1 {
		t.Fatalf("unexpected bomber leaderboard: %+v", lb)
	}

	recHist := doJSON(t, mux, http.MethodGet, "/api/minigames/bomber/history", nil, p1Hdrs)
	if recHist.Code != http.StatusOK {
		t.Fatalf("history = %d %s", recHist.Code, recHist.Body.String())
	}
	var hist bomberHistoryResponse
	_ = json.Unmarshal(recHist.Body.Bytes(), &hist)
	if hist.Total != 1 || len(hist.Matches) != 1 || !hist.Matches[0].Won {
		t.Fatalf("unexpected bomber history: %+v", hist)
	}

	// 6. Guest claim merges bomber guest stats into registered account!
	_, claimUserJWT := signUserJWT(t, st, "bomber_claimer")
	claimRec := doJSON(t, mux, http.MethodPost, "/api/minigames/guest-session/claim", map[string]any{
		"guestToken": guest.GuestToken,
	}, map[string]string{"Authorization": "Bearer " + claimUserJWT})
	if claimRec.Code != http.StatusOK {
		t.Fatalf("claim guest = %d %s", claimRec.Code, claimRec.Body.String())
	}
	var claimed claimGuestResponse
	_ = json.Unmarshal(claimRec.Body.Bytes(), &claimed)
	if !claimed.Claimed || claimed.MergedGames < 1 {
		t.Fatalf("expected merged bomber guest games >= 1, got %+v", claimed)
	}
}

func TestBomberSoloCampaignAndSurvivalRunsAntiCheat(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	mgr := bomberManagerForState(st)

	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	mgr.nowFn = func() time.Time { return now }

	_, p1JWT := signUserJWT(t, st, "bomber_runner")
	p1Hdrs := map[string]string{"Authorization": "Bearer " + p1JWT}
	_, p2JWT := signUserJWT(t, st, "bomber_other")
	p2Hdrs := map[string]string{"Authorization": "Bearer " + p2JWT}

	// 1. Create Campaign Stage 5 (Boss stage) run token.
	recRun := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/runs", map[string]any{
		"mode":        "campaign",
		"stage":       5,
		"characterId": "barista",
		"difficulty":  "hard",
	}, p1Hdrs)
	if recRun.Code != http.StatusCreated {
		t.Fatalf("create bomber run = %d %s", recRun.Code, recRun.Body.String())
	}
	var runResp createBomberRunResponse
	_ = json.Unmarshal(recRun.Body.Bytes(), &runResp)
	if runResp.RunID == "" || runResp.Seed <= 0 || runResp.Stage != 5 {
		t.Fatalf("unexpected run response: %+v", runResp)
	}

	// 2. Another user cannot complete P1's run token (403 Forbidden).
	recForbidden := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/runs/"+runResp.RunID+"/complete", map[string]any{
		"victory": true,
	}, p2Hdrs)
	if recForbidden.Code != http.StatusForbidden {
		t.Fatalf("other user complete run = %d, want 403", recForbidden.Code)
	}

	// 3. Advance clock 75s and complete run legitimately -> authoritative score + logistic ELO + verifiedResult!
	now = now.Add(75 * time.Second)
	recComp := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/runs/"+runResp.RunID+"/complete", map[string]any{
		"victory":           true,
		"stageReached":      5,
		"stageCleared":      5,
		"monstersKilled":    9,
		"cratesBroken":      18,
		"powerupsCollected": 6,
		"bossKilled":        true,
		"easterEggsFound":   2,
		"comboMax":          4,
		"clientScore":       99999999, // server must ignore forged clientScore!
	}, p1Hdrs)
	if recComp.Code != http.StatusOK {
		t.Fatalf("complete run = %d %s", recComp.Code, recComp.Body.String())
	}
	var comp completeBomberRunResponse
	_ = json.Unmarshal(recComp.Body.Bytes(), &comp)
	if comp.Score >= 999999 || comp.Score <= 0 || comp.EloDelta <= 0 || comp.EloDelta > bomber.MaxRunEloGain {
		t.Fatalf("unexpected authoritative run score/ELO: %+v", comp)
	}
	if !comp.VerifiedResult.IntegrityPassed || !comp.VerifiedResult.RankedEligible || comp.LeaderboardEntry == nil || comp.LeaderboardEntry.CampaignBestStage != 5 || comp.LeaderboardEntry.BossKills != 1 {
		t.Fatalf("unexpected verified run result or LB entry: %+v", comp)
	}

	// 4. Single-use token replay returns 409 Conflict!
	recReplay := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/runs/"+runResp.RunID+"/complete", map[string]any{
		"victory": true,
	}, p1Hdrs)
	if recReplay.Code != http.StatusConflict {
		t.Fatalf("single-use token replay = %d, want 409", recReplay.Code)
	}

	// 5. Boss claim on non-boss Stage 1 is rejected with 400 Bad Request!
	recRun2 := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/runs", map[string]any{
		"mode": "campaign", "stage": 1, "characterId": "classic",
	}, p1Hdrs)
	var run2 createBomberRunResponse
	_ = json.Unmarshal(recRun2.Body.Bytes(), &run2)
	now = now.Add(30 * time.Second)
	recBadBoss := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/runs/"+run2.RunID+"/complete", map[string]any{
		"victory":    true,
		"bossKilled": true,
	}, p1Hdrs)
	if recBadBoss.Code != http.StatusBadRequest {
		t.Fatalf("boss claim on stage 1 = %d, want 400", recBadBoss.Code)
	}

	// 6. Defeat claiming stageCleared=11 must force stageCleared=0 (never unlock stage 11 on leaderboard).
	_, p3JWT := signUserJWT(t, st, "bomber_defeat_forger")
	p3Hdrs := map[string]string{"Authorization": "Bearer " + p3JWT}
	recRun3 := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/runs", map[string]any{
		"mode": "campaign", "stage": 11, "characterId": "glitch",
	}, p3Hdrs)
	var run3 createBomberRunResponse
	_ = json.Unmarshal(recRun3.Body.Bytes(), &run3)
	recDefeat := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/runs/"+run3.RunID+"/complete", map[string]any{
		"victory":      false,
		"stageCleared": 11,
	}, p3Hdrs)
	if recDefeat.Code != http.StatusOK {
		t.Fatalf("defeat run = %d %s", recDefeat.Code, recDefeat.Body.String())
	}
	var defeatComp completeBomberRunResponse
	_ = json.Unmarshal(recDefeat.Body.Bytes(), &defeatComp)
	if defeatComp.LeaderboardEntry != nil && defeatComp.LeaderboardEntry.CampaignBestStage != 0 {
		t.Fatalf("defeat forged campaignBestStage=%d, want 0", defeatComp.LeaderboardEntry.CampaignBestStage)
	}
	// Mode=campaign leaderboard must exclude players with CampaignBestStage==0 && CampaignClears==0.
	recCampLB := doJSON(t, mux, http.MethodGet, "/api/minigames/bomber/leaderboard?mode=campaign", nil, p3Hdrs)
	var campLB mgmodel.BomberLeaderboardResponse
	_ = json.Unmarshal(recCampLB.Body.Bytes(), &campLB)
	if campLB.MyEntry != nil {
		t.Fatalf("expected nil myEntry for non-qualifying campaign player, got %+v", campLB.MyEntry)
	}

	// 7. 0s campaign victory fails IntegrityPassed -> rejected with 400 and persists ZERO stats!
	_, p4JWT := signUserJWT(t, st, "bomber_0s_cheater")
	p4Hdrs := map[string]string{"Authorization": "Bearer " + p4JWT}
	recRun4 := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/runs", map[string]any{
		"mode": "campaign", "stage": 10, "characterId": "golden",
	}, p4Hdrs)
	var run4 createBomberRunResponse
	_ = json.Unmarshal(recRun4.Body.Bytes(), &run4)
	recZeroSec := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/runs/"+run4.RunID+"/complete", map[string]any{
		"victory":      true,
		"stageCleared": 10,
		"bossKilled":   true,
	}, p4Hdrs)
	if recZeroSec.Code != http.StatusBadRequest {
		t.Fatalf("0s campaign victory = %d, want 400 (body=%s)", recZeroSec.Code, recZeroSec.Body.String())
	}
	recP4Hist := doJSON(t, mux, http.MethodGet, "/api/minigames/bomber/history", nil, p4Hdrs)
	var p4Hist bomberHistoryResponse
	_ = json.Unmarshal(recP4Hist.Body.Bytes(), &p4Hist)
	if p4Hist.Total != 0 {
		t.Fatalf("rejected 0s run must not persist match history, got total=%d", p4Hist.Total)
	}
}

func TestBomberWaitingLeaveReindexesSeatsWithoutCollision(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	g1 := createTestGuest(t, mux, "SeatHost")
	g2 := createTestGuest(t, mux, "SeatSecond")
	g3 := createTestGuest(t, mux, "SeatThird")
	h1 := map[string]string{guestTokenHeader: g1.GuestToken}
	h2 := map[string]string{guestTokenHeader: g2.GuestToken}
	h3 := map[string]string{guestTokenHeader: g3.GuestToken}

	recCreate := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms", map[string]any{
		"mode": "online_pvp", "maxPlayers": 4, "autoStart": false,
	}, h1)
	var created bomberRoomEnvelopeResponse
	_ = json.Unmarshal(recCreate.Body.Bytes(), &created)

	doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+created.Room.ID+"/join", map[string]any{}, h2)
	doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+created.Room.ID+"/leave", map[string]any{}, h1)
	recJoin3 := doJSON(t, mux, http.MethodPost, "/api/minigames/bomber/rooms/"+created.Room.ID+"/join", map[string]any{}, h3)
	var afterJoin bomberRoomEnvelopeResponse
	_ = json.Unmarshal(recJoin3.Body.Bytes(), &afterJoin)
	if len(afterJoin.Room.Players) != 2 {
		t.Fatalf("expected 2 players, got %d", len(afterJoin.Room.Players))
	}
	if afterJoin.Room.Players[0].SeatIndex != 0 || afterJoin.Room.Players[1].SeatIndex != 1 {
		t.Fatalf("expected contiguous seats [0, 1], got [%d, %d]",
			afterJoin.Room.Players[0].SeatIndex, afterJoin.Room.Players[1].SeatIndex)
	}
}

func TestBomberStageMapIDMapping(t *testing.T) {
	want := map[int]string{
		1:  "cafe_plaza",
		2:  "ice_cavern",
		3:  "conveyor_factory",
		4:  "portal_lab",
		5:  "lava_forge",
		6:  "cafe_plaza",
		7:  "portal_lab",
		8:  "neon_cyber",
		9:  "neon_cyber",
		10: "lava_forge",
		11: "server_404",
	}
	for stage, expected := range want {
		if got := bomberStageMapID(stage); got != expected {
			t.Errorf("bomberStageMapID(%d) = %q, want %q", stage, got, expected)
		}
	}
}

func TestBomberBackendInvariantsZeroDashesAndLineLimits(t *testing.T) {
	files := []struct {
		rel      string
		maxLines int
	}{
		{filepath.Join("..", "..", "db", "schema_minigame_bomber.go"), 900},
		{filepath.Join("..", "..", "db", "db.go"), 900},
		{filepath.Join("..", "..", "redisclient", "keys.go"), 900},
		{filepath.Join("..", "..", "models", "minigame", "bomber_models.go"), 900},
		{filepath.Join("..", "..", "models", "minigame", "bomber_queries.go"), 900},
		{filepath.Join("..", "..", "models", "minigame", "queries.go"), 1000},
		{filepath.Join("..", "..", "minigame", "bomber", "types.go"), 900},
		{filepath.Join("..", "..", "minigame", "bomber", "maps.go"), 900},
		{filepath.Join("..", "..", "minigame", "bomber", "engine.go"), 900},
		{filepath.Join("..", "..", "minigame", "bomber", "tick.go"), 900},
		{filepath.Join("..", "..", "minigame", "bomber", "ai_bot.go"), 900},
		{filepath.Join("..", "..", "minigame", "bomber", "scoring.go"), 900},
		{filepath.Join("..", "..", "minigame", "verifier", "bomber.go"), 900},
		{"bomber_dto.go", 900},
		{"bomber_room_store.go", 900},
		{"bomber_handlers.go", 900},
		{"bomber_rematch_handlers.go", 900},
		{"bomber_stats_handlers.go", 900},
		{"bomber_sse.go", 900},
		{"handlers.go", 900},
		{"room_presence.go", 900},
		{"room_presence_adapters.go", 900},
		{"identity.go", 900},
		{"common.go", 900},
	}

	for _, f := range files {
		raw, err := os.ReadFile(f.rel)
		if err != nil {
			t.Fatalf("read %s: %v", f.rel, err)
		}
		text := string(raw)
		if strings.ContainsAny(text, "\u2014\u2013") {
			t.Errorf("%s contains forbidden Unicode em/en dash", f.rel)
		}
		lines := strings.Count(text, "\n") + 1
		if lines > f.maxLines {
			t.Errorf("%s has %d lines (exceeds %d-line cap)", f.rel, lines, f.maxLines)
		}
	}
}
