package minigamehandler

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

func TestLudoOnline2PLifecycleRollMoveStatsAndGuestClaim(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)

	p1ID, p1JWT := signUserJWT(t, st, "ludo_host_p1")
	p1Hdrs := map[string]string{"Authorization": "Bearer " + p1JWT}

	guest := createTestGuest(t, mux, "Khách Cá Ngựa P2")
	p2Hdrs := map[string]string{guestTokenHeader: guest.GuestToken}

	// 1. P1 creates a waiting classic_vn 2P room.
	recCreate := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms", map[string]any{
		"mode":       "classic_vn",
		"boardTheme": "jade_cafe",
		"maxPlayers": 2,
		"autoStart":  false,
	}, p1Hdrs)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create ludo room = %d %s", recCreate.Code, recCreate.Body.String())
	}
	var created ludoRoomEnvelopeResponse
	_ = json.Unmarshal(recCreate.Body.Bytes(), &created)
	if created.Room.Status != "waiting" || len(created.Room.RoomCode) != 6 || created.Room.HostActorID != p1ID.String() {
		t.Fatalf("unexpected created ludo room: %+v", created.Room)
	}

	// 2. Public GET /rooms lists the waiting room.
	recList := doJSON(t, mux, http.MethodGet, "/api/minigames/ludo/rooms", nil, nil)
	if recList.Code != http.StatusOK || !strings.Contains(recList.Body.String(), created.Room.RoomCode) {
		t.Fatalf("list ludo rooms = %d %s", recList.Code, recList.Body.String())
	}

	// 3. P2 joins by room code -> 2P gets canonical opposite red + yellow colors!
	recJoin := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+created.Room.RoomCode+"/join", map[string]any{}, p2Hdrs)
	if recJoin.Code != http.StatusOK {
		t.Fatalf("join ludo room = %d %s", recJoin.Code, recJoin.Body.String())
	}
	var joined ludoRoomEnvelopeResponse
	_ = json.Unmarshal(recJoin.Body.Bytes(), &joined)
	if len(joined.Room.Players) != 2 || joined.Room.Players[0].SeatColor != ludo.ColorRed || joined.Room.Players[1].SeatColor != ludo.ColorYellow {
		t.Fatalf("expected canonical opposite red/yellow colors, got %+v", joined.Room.Players)
	}

	// 4. Host updates boardTheme via /config and starts match.
	recCfg := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+created.Room.ID+"/config", map[string]any{
		"boardTheme": "sakura_festival",
	}, p1Hdrs)
	if recCfg.Code != http.StatusOK || !strings.Contains(recCfg.Body.String(), `"boardTheme":"sakura_festival"`) {
		t.Fatalf("config ludo room = %d %s", recCfg.Code, recCfg.Body.String())
	}

	recStart := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+created.Room.ID+"/start", map[string]any{}, p1Hdrs)
	if recStart.Code != http.StatusOK {
		t.Fatalf("start ludo room = %d %s", recStart.Code, recStart.Body.String())
	}
	if strings.Contains(recStart.Body.String(), "rngState") {
		t.Fatalf("start response leaked rngState: %s", recStart.Body.String())
	}

	// 5. Out-of-turn roll by P2 fails with 403; P1 rolls and emits dice_roll event.
	recWrongTurn := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+created.Room.ID+"/action", map[string]any{
		"action": "roll",
	}, p2Hdrs)
	if recWrongTurn.Code != http.StatusForbidden {
		t.Fatalf("out-of-turn roll = %d, want 403", recWrongTurn.Code)
	}

	recRoll := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+created.Room.ID+"/action", map[string]any{
		"action": "roll",
	}, p1Hdrs)
	if recRoll.Code != http.StatusOK {
		t.Fatalf("p1 roll = %d %s", recRoll.Code, recRoll.Body.String())
	}
	var afterRoll ludoRoomEnvelopeResponse
	_ = json.Unmarshal(recRoll.Body.Bytes(), &afterRoll)
	if afterRoll.Room.GameState == nil || afterRoll.Room.GameState.EventSeq < 1 {
		t.Fatalf("expected dice_roll eventSeq >= 1, got %+v", afterRoll.Room.GameState)
	}

	// If P1 has legal moves, execute the first one cleanly.
	if afterRoll.Room.GameState.Phase == ludo.PhaseAwaitingMove && len(afterRoll.Room.GameState.LegalMoves) > 0 {
		mv := afterRoll.Room.GameState.LegalMoves[0]
		recMv := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+created.Room.ID+"/action", map[string]any{
			"action": "move",
			"moveId": mv.ID,
		}, p1Hdrs)
		if recMv.Code != http.StatusOK {
			t.Fatalf("p1 move %s = %d %s", mv.ID, recMv.Code, recMv.Body.String())
		}
	}

	// Emote works cleanly.
	recEmote := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+created.Room.ID+"/action", map[string]any{
		"action":  "send_emote",
		"emoteId": "horse",
	}, p2Hdrs)
	if recEmote.Code != http.StatusOK || !strings.Contains(recEmote.Body.String(), `"emoteId":"horse"`) {
		t.Fatalf("send_emote = %d %s", recEmote.Code, recEmote.Body.String())
	}

	// 6. P2 forfeits -> P1 wins with VerifiedResult + leaderboard & history persisted!
	recForfeit := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+created.Room.ID+"/action", map[string]any{
		"action": "forfeit",
	}, p2Hdrs)
	if recForfeit.Code != http.StatusOK {
		t.Fatalf("forfeit = %d %s", recForfeit.Code, recForfeit.Body.String())
	}
	var finished ludoRoomEnvelopeResponse
	_ = json.Unmarshal(recForfeit.Body.Bytes(), &finished)
	if finished.Room.Status != "finished" || finished.Room.VerifiedResult == nil || !finished.Room.VerifiedResult.IntegrityPassed {
		t.Fatalf("expected verified finished ludo room, got %+v", finished.Room)
	}

	// 7. Leaderboard & History reflect the completed match.
	recLB := doJSON(t, mux, http.MethodGet, "/api/minigames/ludo/leaderboard?sort=elo", nil, p1Hdrs)
	if recLB.Code != http.StatusOK {
		t.Fatalf("leaderboard = %d %s", recLB.Code, recLB.Body.String())
	}
	var lb mgmodel.LudoLeaderboardResponse
	_ = json.Unmarshal(recLB.Body.Bytes(), &lb)
	if lb.Total != 2 || lb.MyEntry == nil || lb.MyEntry.Wins != 1 {
		t.Fatalf("unexpected ludo leaderboard: %+v", lb)
	}

	recHist := doJSON(t, mux, http.MethodGet, "/api/minigames/ludo/history", nil, p1Hdrs)
	if recHist.Code != http.StatusOK {
		t.Fatalf("history = %d %s", recHist.Code, recHist.Body.String())
	}
	var hist ludoHistoryResponse
	_ = json.Unmarshal(recHist.Body.Bytes(), &hist)
	if hist.Total != 1 || len(hist.Matches) != 1 || !hist.Matches[0].Won {
		t.Fatalf("unexpected ludo history: %+v", hist)
	}

	// 8. Guest claim merges Ludo guest stats into registered user account!
	_, claimUserJWT := signUserJWT(t, st, "ludo_claimer")
	claimRec := doJSON(t, mux, http.MethodPost, "/api/minigames/guest-session/claim", map[string]any{
		"guestToken": guest.GuestToken,
	}, map[string]string{"Authorization": "Bearer " + claimUserJWT})
	if claimRec.Code != http.StatusOK {
		t.Fatalf("claim guest = %d %s", claimRec.Code, claimRec.Body.String())
	}
	var claimed claimGuestResponse
	_ = json.Unmarshal(claimRec.Body.Bytes(), &claimed)
	if !claimed.Claimed || claimed.MergedGames < 1 {
		t.Fatalf("expected merged ludo guest games >= 1, got %+v", claimed)
	}
}

func TestLudoSoloAIStepAndFillWithBots(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	_, jwtTok := signUserJWT(t, st, "ludo_solo_p1")
	hdrs := map[string]string{"Authorization": "Bearer " + jwtTok}

	// Waiting room started with fillWithBots=true fills to maxPlayers and starts!
	recCreate := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms", map[string]any{
		"mode": "turbo_arcade", "maxPlayers": 3, "autoStart": false,
	}, hdrs)
	var created ludoRoomEnvelopeResponse
	_ = json.Unmarshal(recCreate.Body.Bytes(), &created)

	recStart := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+created.Room.ID+"/start", map[string]any{
		"fillWithBots": true,
	}, hdrs)
	if recStart.Code != http.StatusOK {
		t.Fatalf("start fillWithBots = %d %s", recStart.Code, recStart.Body.String())
	}
	var started ludoRoomEnvelopeResponse
	_ = json.Unmarshal(recStart.Body.Bytes(), &started)
	if started.Room.Status != "playing" || len(started.Room.Players) != 3 {
		t.Fatalf("expected playing 3P room, got status=%s players=%d", started.Room.Status, len(started.Room.Players))
	}

	// Roll on human turn, then if bot turn becomes active, step-ai acts cleanly.
	_ = doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+created.Room.ID+"/action", map[string]any{"action": "roll"}, hdrs)
	rStep := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+created.Room.ID+"/step-ai", map[string]any{}, hdrs)
	if rStep.Code != http.StatusOK {
		t.Fatalf("step-ai = %d %s", rStep.Code, rStep.Body.String())
	}
}

func TestLudoAuthorizationAndLeaderboardModeFilterAndTiebreakers(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)

	_, p1JWT := signUserJWT(t, st, "ludo_auth_p1")
	p1Hdrs := map[string]string{"Authorization": "Bearer " + p1JWT}
	p2Guest := createTestGuest(t, mux, "Khách P2 Classic")
	p2Hdrs := map[string]string{guestTokenHeader: p2Guest.GuestToken}
	_, p3JWT := signUserJWT(t, st, "ludo_auth_p3")
	p3Hdrs := map[string]string{"Authorization": "Bearer " + p3JWT}
	p4Guest := createTestGuest(t, mux, "Khách P4 Turbo")
	p4Hdrs := map[string]string{guestTokenHeader: p4Guest.GuestToken}
	_, intruderJWT := signUserJWT(t, st, "ludo_intruder")
	intruderHdrs := map[string]string{"Authorization": "Bearer " + intruderJWT}

	// 1. Classic room (P1 + P2) started: verify non-member gets 403 on send_emote and step-ai!
	recCreate1 := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms", map[string]any{
		"mode": "classic_vn", "maxPlayers": 2, "autoStart": false,
	}, p1Hdrs)
	var room1 ludoRoomEnvelopeResponse
	_ = json.Unmarshal(recCreate1.Body.Bytes(), &room1)
	_ = doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+room1.Room.RoomCode+"/join", map[string]any{}, p2Hdrs)
	recStart1 := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+room1.Room.ID+"/start", map[string]any{}, p1Hdrs)
	var started1 ludoRoomEnvelopeResponse
	_ = json.Unmarshal(recStart1.Body.Bytes(), &started1)
	verBefore := started1.Room.Version

	recIntruderEmote := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+room1.Room.ID+"/action", map[string]any{
		"action": "send_emote", "emoteId": "spam",
	}, intruderHdrs)
	if recIntruderEmote.Code != http.StatusForbidden {
		t.Fatalf("intruder send_emote = %d, want 403", recIntruderEmote.Code)
	}
	recIntruderAI := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+room1.Room.ID+"/step-ai", map[string]any{}, intruderHdrs)
	if recIntruderAI.Code != http.StatusForbidden {
		t.Fatalf("intruder step-ai = %d, want 403", recIntruderAI.Code)
	}
	recGet1 := doJSON(t, mux, http.MethodGet, "/api/minigames/ludo/rooms/"+room1.Room.ID, nil, p1Hdrs)
	var afterIntruder ludoRoomEnvelopeResponse
	_ = json.Unmarshal(recGet1.Body.Bytes(), &afterIntruder)
	if afterIntruder.Room.Version != verBefore || afterIntruder.Room.LastEmote != nil {
		t.Fatalf("intruder mutated room state: ver %d -> %d emote=%+v", verBefore, afterIntruder.Room.Version, afterIntruder.Room.LastEmote)
	}

	// Finish Classic match (P2 forfeits -> P1 wins).
	_ = doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+room1.Room.ID+"/action", map[string]any{"action": "forfeit"}, p2Hdrs)

	// 2. Turbo room (P3 + P4) started and finished (P4 forfeits -> P3 wins).
	recCreate2 := doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms", map[string]any{
		"mode": "turbo_arcade", "maxPlayers": 2, "autoStart": false,
	}, p3Hdrs)
	var room2 ludoRoomEnvelopeResponse
	_ = json.Unmarshal(recCreate2.Body.Bytes(), &room2)
	_ = doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+room2.Room.RoomCode+"/join", map[string]any{}, p4Hdrs)
	_ = doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+room2.Room.ID+"/start", map[string]any{}, p3Hdrs)
	_ = doJSON(t, mux, http.MethodPost, "/api/minigames/ludo/rooms/"+room2.Room.ID+"/action", map[string]any{"action": "forfeit"}, p4Hdrs)

	// 3. Leaderboard mode filter isolates classic_vn vs turbo_arcade (including myEntry).
	recClassicLB := doJSON(t, mux, http.MethodGet, "/api/minigames/ludo/leaderboard?mode=classic_vn", nil, p3Hdrs)
	var classicLB mgmodel.LudoLeaderboardResponse
	_ = json.Unmarshal(recClassicLB.Body.Bytes(), &classicLB)
	if classicLB.Total != 2 || classicLB.MyEntry != nil {
		t.Fatalf("classic_vn LB expected total=2 and myEntry=nil for turbo-only p3, got total=%d myEntry=%+v", classicLB.Total, classicLB.MyEntry)
	}

	recTurboLB := doJSON(t, mux, http.MethodGet, "/api/minigames/ludo/leaderboard?mode=turbo_arcade", nil, p3Hdrs)
	var turboLB mgmodel.LudoLeaderboardResponse
	_ = json.Unmarshal(recTurboLB.Body.Bytes(), &turboLB)
	if turboLB.Total != 2 || turboLB.MyEntry == nil || turboLB.MyEntry.Rank != 1 {
		t.Fatalf("turbo_arcade LB expected total=2 and p3 rank=1, got %+v", turboLB)
	}

	// 4. myEntry.Rank must be computed BEFORE applying search filter.
	recSearchLB := doJSON(t, mux, http.MethodGet, "/api/minigames/ludo/leaderboard?mode=classic_vn&search=ludo_auth_p1", nil, p2Hdrs)
	var searchLB mgmodel.LudoLeaderboardResponse
	_ = json.Unmarshal(recSearchLB.Body.Bytes(), &searchLB)
	if searchLB.Total != 1 || searchLB.MyEntry == nil || searchLB.MyEntry.Rank != 2 {
		t.Fatalf("expected search total=1 with p2 pre-search rank=2, got total=%d myEntry=%+v", searchLB.Total, searchLB.MyEntry)
	}

	// 5. Non-elo sort tiebreaker aligns with Postgres: (metric DESC, elo DESC, player_id ASC) without extra wins DESC.
	mgr := newLudoRoomManager()
	idA := uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	idB := uuid.MustParse("00000000-0000-0000-0000-00000000000b")
	mgr.memLB["user:"+idA.String()] = &memLudoLBRow{entry: mgmodel.LudoLeaderboardEntry{
		PlayerType: "user", PlayerID: idA.String(), DisplayName: "Alpha",
		MatchesPlayed: 3, EloRating: 1200, Wins: 0, TotalCaptures: 5,
	}}
	mgr.memLB["user:"+idB.String()] = &memLudoLBRow{entry: mgmodel.LudoLeaderboardEntry{
		PlayerType: "user", PlayerID: idB.String(), DisplayName: "Beta",
		MatchesPlayed: 3, EloRating: 1200, Wins: 3, TotalCaptures: 5,
	}}
	tieRes := mgr.queryMemLudoLeaderboard(mgmodel.LudoLeaderboardQuery{Sort: "total_captures"}.Normalize(), nil)
	if len(tieRes.Entries) != 2 || tieRes.Entries[0].PlayerID != idA.String() {
		t.Fatalf("non-elo sort tiebreaker must use player_id ASC (not extra wins DESC), got %+v", tieRes.Entries)
	}
}

func TestLudoBackendInvariantsZeroDashesAndLineLimits(t *testing.T) {
	files := []struct {
		rel      string
		maxLines int
	}{
		{filepath.Join("..", "..", "db", "schema_minigame_ludo.go"), 900},
		{filepath.Join("..", "..", "db", "db.go"), 900},
		{filepath.Join("..", "..", "redisclient", "keys.go"), 900},
		{filepath.Join("..", "..", "models", "minigame", "ludo_models.go"), 900},
		{filepath.Join("..", "..", "models", "minigame", "ludo_queries.go"), 900},
		{filepath.Join("..", "..", "models", "minigame", "queries.go"), 1000},
		{filepath.Join("..", "..", "minigame", "ludo", "types.go"), 900},
		{filepath.Join("..", "..", "minigame", "ludo", "rules.go"), 900},
		{filepath.Join("..", "..", "minigame", "ludo", "engine.go"), 900},
		{filepath.Join("..", "..", "minigame", "ludo", "ai_bot.go"), 900},
		{filepath.Join("..", "..", "minigame", "ludo", "scoring.go"), 900},
		{filepath.Join("..", "..", "minigame", "verifier", "ludo.go"), 900},
		{"monopoly_stats_handlers.go", 900},
		{"ludo_dto.go", 900},
		{"ludo_room_store.go", 900},
		{"ludo_room_presence_adapter.go", 900},
		{"ludo_handlers.go", 900},
		{"ludo_rematch_handlers.go", 900},
		{"ludo_stats_handlers.go", 900},
		{"ludo_sse.go", 900},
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
