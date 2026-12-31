package minigamehandler

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/skygarden"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

func TestSkyGardenPersistentGardenAndNeighborSocialInteractions(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)

	// Unauthenticated garden request -> 401
	if rec := doJSON(t, mux, http.MethodGet, "/api/minigames/skygarden/garden", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon GET /garden = %d, want 401", rec.Code)
	}

	p1ID, p1JWT := signUserJWT(t, st, "skygarden_owner")
	p1Hdrs := map[string]string{"Authorization": "Bearer " + p1JWT}

	gRec := doJSON(t, mux, http.MethodPost, "/api/minigames/guest-session", map[string]any{"displayName": "Hàng Xóm Mây"}, nil)
	if gRec.Code != http.StatusCreated {
		t.Fatalf("create guest = %d %s", gRec.Code, gRec.Body.String())
	}
	var guestSess guestSessionResponse
	_ = json.Unmarshal(gRec.Body.Bytes(), &guestSess)
	p2Hdrs := map[string]string{"X-Guest-Token": guestSess.GuestToken}

	// 1. Load initial persistent Zen Garden for P1
	getRec := doJSON(t, mux, http.MethodGet, "/api/minigames/skygarden/garden", nil, p1Hdrs)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /garden = %d %s", getRec.Code, getRec.Body.String())
	}
	var gResp skyGardenGardenResponse
	if err := json.Unmarshal(getRec.Body.Bytes(), &gResp); err != nil {
		t.Fatalf("decode /garden: %v", err)
	}
	if gResp.Garden == nil || gResp.Garden.OwnerID != p1ID.String() || len(gResp.MarketPrices) != 60 || len(gResp.HotDealItems) != 2 || gResp.ServerNowSec <= 0 {
		t.Fatalf("unexpected initial garden response: %+v", gResp)
	}
	if len(gResp.Garden.Plots) != skygarden.TotalPlots || gResp.Garden.SchemaVersion != skygarden.SchemaVersionV2 {
		t.Fatalf("expected 80-plot v2 garden, got plots=%d schema=%d", len(gResp.Garden.Plots), gResp.Garden.SchemaVersion)
	}

	// Verify v2 actions work cleanly via HTTP endpoint (claim_streak + complete_campaign_stage)
	streakRec := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/garden/action", map[string]any{
		"actionId": "act-streak-1",
		"type":     "claim_streak",
	}, p1Hdrs)
	if streakRec.Code != http.StatusOK {
		t.Fatalf("POST /garden/action claim_streak = %d %s", streakRec.Code, streakRec.Body.String())
	}
	campRec := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/garden/action", map[string]any{
		"actionId": "act-camp-1-1",
		"type":     "complete_campaign_stage",
		"stageId":  "1-1",
		"stars":    3,
		"score":    1800,
	}, p1Hdrs)
	if campRec.Code != http.StatusOK {
		t.Fatalf("POST /garden/action complete_campaign_stage = %d %s", campRec.Code, campRec.Body.String())
	}

	// Verify legacy 48-plot in-memory garden seamlessly hydrates to 80 plots on GET /garden
	mgrHyd := skyGardenManagerForState(st)
	mgrHyd.gardenMu.Lock()
	if rec := mgrHyd.memGardens["user:"+p1ID.String()]; rec != nil && rec.Garden != nil {
		rec.Garden.Plots = rec.Garden.Plots[:skygarden.LegacyTotalPlots]
		rec.Garden.SchemaVersion = 1
	}
	mgrHyd.gardenMu.Unlock()
	hydRec := doJSON(t, mux, http.MethodGet, "/api/minigames/skygarden/garden", nil, p1Hdrs)
	if hydRec.Code != http.StatusOK {
		t.Fatalf("GET /garden after legacy truncation = %d %s", hydRec.Code, hydRec.Body.String())
	}
	var hydResp skyGardenGardenResponse
	_ = json.Unmarshal(hydRec.Body.Bytes(), &hydResp)
	if hydResp.Garden == nil || len(hydResp.Garden.Plots) != skygarden.TotalPlots || hydResp.Garden.SchemaVersion != skygarden.SchemaVersionV2 || hydResp.Garden.Campaign.StarsByStage["1-1"] != 3 {
		t.Fatalf("expected hydrated 80-plot garden preserving campaign stars, got %+v", hydResp.Garden)
	}

	// 2. Plant starter seed ("sunflower") in empty potted slot 2 with actionId + replay for idempotency!
	plantBody := map[string]any{
		"actionId":  "act-plant-2",
		"type":      "plant",
		"plotIndex": 2,
		"plantId":   "sunflower",
	}
	actRec := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/garden/action", plantBody, p1Hdrs)
	if actRec.Code != http.StatusOK {
		t.Fatalf("POST /garden/action plant = %d %s", actRec.Code, actRec.Body.String())
	}
	var actResp skyGardenGardenActionResponse
	_ = json.Unmarshal(actRec.Body.Bytes(), &actResp)
	if !actResp.Result.Success || actResp.Garden.Plots[2].PlantID != "sunflower" {
		t.Fatalf("expected sunflower planted at plot 2, got %+v", actResp)
	}
	seedsAfterFirst := actResp.Garden.Seeds["sunflower"]

	replayRec := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/garden/action", plantBody, p1Hdrs)
	if replayRec.Code != http.StatusOK {
		t.Fatalf("idempotent replay = %d %s", replayRec.Code, replayRec.Body.String())
	}
	var replayResp skyGardenGardenActionResponse
	_ = json.Unmarshal(replayRec.Body.Bytes(), &replayResp)
	if !replayResp.Result.Deduplicated || replayResp.Garden.Seeds["sunflower"] != seedsAfterFirst {
		t.Fatalf("idempotent replay failed: deduplicated=%v before=%d after=%d", replayResp.Result.Deduplicated, seedsAfterFirst, replayResp.Garden.Seeds["sunflower"])
	}

	// Buy additional sunflower seed (weather-independent) + water planted slot 2 when not auto-watered by rain
	buyRec := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/garden/action", map[string]any{
		"actionId": "act-buy-sunflower-1",
		"type":     "buy_item",
		"itemKind": "seed",
		"itemId":   "sunflower",
		"quantity": 1,
	}, p1Hdrs)
	if buyRec.Code != http.StatusOK {
		t.Fatalf("buy seed action = %d %s", buyRec.Code, buyRec.Body.String())
	}
	if !actResp.Garden.Plots[2].Watered {
		waterRec := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/garden/action", map[string]any{
			"actionId":  "act-water-2",
			"type":      "water",
			"plotIndex": 2,
		}, p1Hdrs)
		if waterRec.Code != http.StatusOK {
			t.Fatalf("water action = %d %s", waterRec.Code, waterRec.Body.String())
		}
	}

	// 3. Load P2's garden so P2 is registered as a live neighbor too, and prepare P1 plot 2 as ripe+pest for neighbor tests!
	if r := doJSON(t, mux, http.MethodGet, "/api/minigames/skygarden/garden", nil, p2Hdrs); r.Code != http.StatusOK {
		t.Fatalf("P2 GET /garden = %d %s", r.Code, r.Body.String())
	}
	mgr := skyGardenManagerForState(st)
	mgr.gardenMu.Lock()
	if p1Mem := mgr.memGardens["user:"+p1ID.String()]; p1Mem != nil && p1Mem.Garden != nil {
		pl := &p1Mem.Garden.Plots[2]
		pl.Progress = 10000
		pl.Pest = skygarden.PestBug
		pl.StealLocked = false
		pl.StolenCount = 0
		p1Mem.Garden.ActivePetID = ""
	}
	mgr.gardenMu.Unlock()

	// 4. List neighbors as P2 -> includes 4 canonical NPCs + P1's online garden
	nbRec := doJSON(t, mux, http.MethodGet, "/api/minigames/skygarden/neighbors", nil, p2Hdrs)
	if nbRec.Code != http.StatusOK {
		t.Fatalf("GET /neighbors = %d %s", nbRec.Code, nbRec.Body.String())
	}
	var nbResp skyGardenNeighborsResponse
	_ = json.Unmarshal(nbRec.Body.Bytes(), &nbResp)
	if len(nbResp.Neighbors) < 5 {
		t.Fatalf("expected >=5 neighbors (4 NPCs + P1), got %d: %+v", len(nbResp.Neighbors), nbResp.Neighbors)
	}
	foundNPC := false
	foundP1 := false
	for _, nb := range nbResp.Neighbors {
		if nb.TargetID == "npc_cloud_grandma" && nb.IsNPC {
			foundNPC = true
		}
		if nb.TargetID == p1ID.String() && !nb.IsNPC {
			foundP1 = true
		}
	}
	if !foundNPC || !foundP1 {
		t.Fatalf("missing expected NPC or P1 in neighbors: foundNPC=%v foundP1=%v", foundNPC, foundP1)
	}

	// 5. Inspect NPC detail + interact on a valid plot
	npcDetailRec := doJSON(t, mux, http.MethodGet, "/api/minigames/skygarden/neighbors/npc_cloud_grandma", nil, p2Hdrs)
	if npcDetailRec.Code != http.StatusOK {
		t.Fatalf("GET /neighbors/npc_cloud_grandma = %d %s", npcDetailRec.Code, npcDetailRec.Body.String())
	}
	var npcDetail skyGardenNeighborDetailResponse
	_ = json.Unmarshal(npcDetailRec.Body.Bytes(), &npcDetail)
	if npcDetail.Garden == nil || !npcDetail.Summary.IsNPC {
		t.Fatalf("unexpected npc detail: %+v", npcDetail)
	}
	for _, pl := range npcDetail.Garden.Plots {
		if pl.PlantID != "" && !pl.Watered && pl.Progress < 10000 {
			npcWaterRec := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/neighbors/npc_cloud_grandma/interact", map[string]any{
				"action":    "water",
				"plotIndex": pl.PlotIndex,
			}, p2Hdrs)
			if npcWaterRec.Code != http.StatusOK {
				t.Fatalf("POST /neighbors/npc_cloud_grandma/interact water = %d %s", npcWaterRec.Code, npcWaterRec.Body.String())
			}
			break
		}
	}

	// 6. Visit P1 -> clear pest, steal once (200), then double-steal same harvest cycle -> 409!
	targetP1 := p1ID.String()
	clearRec := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/neighbors/"+targetP1+"/interact", map[string]any{
		"action":    "clear_pest",
		"plotIndex": 2,
	}, p2Hdrs)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear_pest on P1 = %d %s", clearRec.Code, clearRec.Body.String())
	}
	steal1 := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/neighbors/"+targetP1+"/interact", map[string]any{
		"action":    "steal",
		"plotIndex": 2,
	}, p2Hdrs)
	if steal1.Code != http.StatusOK {
		t.Fatalf("first steal on P1 = %d %s", steal1.Code, steal1.Body.String())
	}
	var stealResp skyGardenNeighborInteractResponse
	_ = json.Unmarshal(steal1.Body.Bytes(), &stealResp)
	if !stealResp.Result.Success || stealResp.Result.StolenItemID != "sunflower" {
		t.Fatalf("unexpected steal response: %+v", stealResp.Result)
	}
	steal2 := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/neighbors/"+targetP1+"/interact", map[string]any{
		"action":    "steal",
		"plotIndex": 2,
	}, p2Hdrs)
	if steal2.Code != http.StatusConflict {
		t.Fatalf("expected 409 on double-steal same harvest cycle, got %d %s", steal2.Code, steal2.Body.String())
	}
}

func TestSkyGardenOnlineRoomLifecycleSoloLeaderboardAndGuestClaim(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)

	p1ID, p1JWT := signUserJWT(t, st, "skygarden_host")
	p1Hdrs := map[string]string{"Authorization": "Bearer " + p1JWT}

	gRec := doJSON(t, mux, http.MethodPost, "/api/minigames/guest-session", map[string]any{"displayName": "Khách Vườn Mây"}, nil)
	if gRec.Code != http.StatusCreated {
		t.Fatalf("create guest = %d %s", gRec.Code, gRec.Body.String())
	}
	var guestSess guestSessionResponse
	_ = json.Unmarshal(gRec.Body.Bytes(), &guestSess)
	p2Hdrs := map[string]string{"X-Guest-Token": guestSess.GuestToken}

	// 1. Create room (harvest_festival, 4P, botFill=true)
	cRec := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/rooms", map[string]any{
		"mode":       "harvest_festival",
		"maxPlayers": 4,
		"botFill":    true,
	}, p1Hdrs)
	if cRec.Code != http.StatusCreated {
		t.Fatalf("create skygarden room = %d %s", cRec.Code, cRec.Body.String())
	}
	var created skyGardenRoomEnvelopeResponse
	_ = json.Unmarshal(cRec.Body.Bytes(), &created)
	roomCode := created.Room.RoomCode
	roomID := created.Room.ID

	// 2. Join + Ready + Config
	if r := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/rooms/"+roomCode+"/join", map[string]any{}, p2Hdrs); r.Code != http.StatusOK {
		t.Fatalf("join skygarden room = %d %s", r.Code, r.Body.String())
	}
	if r := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/rooms/"+roomCode+"/ready", map[string]any{"ready": true}, p2Hdrs); r.Code != http.StatusOK {
		t.Fatalf("ready skygarden room = %d %s", r.Code, r.Body.String())
	}
	if r := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/rooms/"+roomCode+"/config", map[string]any{
		"mode":       "harvest_festival",
		"maxPlayers": 4,
		"botFill":    true,
	}, p1Hdrs); r.Code != http.StatusOK {
		t.Fatalf("config skygarden room = %d %s", r.Code, r.Body.String())
	}

	// 3. Attach SSE stream, start room, submit room plant action, verify SSE state_update
	sseRec, cancelSSE, doneSSE := startTrackedSSE(t, mux, "/api/minigames/skygarden/rooms/"+roomCode+"/stream?guestToken="+url.QueryEscape(guestSess.GuestToken), nil)
	sRec := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/rooms/"+roomCode+"/start", map[string]any{}, p1Hdrs)
	if sRec.Code != http.StatusOK {
		cancelSSE()
		<-doneSSE
		t.Fatalf("start skygarden room = %d %s", sRec.Code, sRec.Body.String())
	}
	var started skyGardenRoomEnvelopeResponse
	_ = json.Unmarshal(sRec.Body.Bytes(), &started)
	if started.Room.Status != "playing" || len(started.Room.Players) != 4 || started.Room.GameState == nil {
		cancelSSE()
		<-doneSSE
		t.Fatalf("unexpected started skygarden room: %+v", started.Room)
	}

	actRec := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/rooms/"+roomCode+"/action", map[string]any{
		"actionId":  "room-plant-2",
		"type":      "plant",
		"plotIndex": 2,
		"plantId":   "sunflower",
	}, p1Hdrs)
	if actRec.Code != http.StatusOK {
		cancelSSE()
		<-doneSSE
		t.Fatalf("room action plant = %d %s", actRec.Code, actRec.Body.String())
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(sseRec.BodyString(), "event: state_update") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancelSSE()
	<-doneSSE
	if !strings.Contains(sseRec.BodyString(), "event: state_update") {
		t.Fatalf("expected SSE state_update for skygarden room, got:\n%s", sseRec.BodyString())
	}

	// 4. Force finish room -> persists verified match & ELO -> rematch works for both P1 and P2
	forceFinishAnyGameRoom(st, "skygarden", roomID)
	afterRec := doJSON(t, mux, http.MethodGet, "/api/minigames/skygarden/rooms/"+roomCode, nil, p1Hdrs)
	var afterEnv skyGardenRoomEnvelopeResponse
	_ = json.Unmarshal(afterRec.Body.Bytes(), &afterEnv)
	if afterEnv.Room.Status != "finished" || afterEnv.Room.VerifiedResult == nil || !afterEnv.Room.VerifiedResult.IntegrityPassed {
		t.Fatalf("expected verified finished skygarden room, got status=%s verified=%+v", afterEnv.Room.Status, afterEnv.Room.VerifiedResult)
	}

	if r := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/rooms/"+roomCode+"/rematch", map[string]any{}, p1Hdrs); r.Code != http.StatusOK {
		t.Fatalf("rematch p1 = %d %s", r.Code, r.Body.String())
	}
	if r := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/rooms/"+roomCode+"/rematch", map[string]any{}, p2Hdrs); r.Code != http.StatusOK {
		t.Fatalf("rematch p2 = %d %s", r.Code, r.Body.String())
	}

	// 5. Solo submit valid + forged anti-cheat rejection
	soloOK := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/solo", map[string]any{
		"mode":             "zen_garden",
		"durationSec":      240,
		"prosperityScore":  3800,
		"gold":             1850,
		"level":            6,
		"totalHarvests":    28,
		"rareHarvests":     4,
		"hybridsBred":      1,
		"productsCrafted":  5,
		"airshipsLaunched": 2,
		"peakPotLevel":     4,
		"won":              true,
	}, p1Hdrs)
	if soloOK.Code != http.StatusOK {
		t.Fatalf("solo submit valid = %d %s", soloOK.Code, soloOK.Body.String())
	}
	var soloResp skyGardenSoloSubmitResponse
	_ = json.Unmarshal(soloOK.Body.Bytes(), &soloResp)
	if !soloResp.VerifiedResult.IntegrityPassed || !soloResp.VerifiedResult.RankedEligible || soloResp.EloDelta <= 0 {
		t.Fatalf("unexpected solo submit response: %+v", soloResp)
	}

	soloForged := doJSON(t, mux, http.MethodPost, "/api/minigames/skygarden/solo", map[string]any{
		"mode":            "zen_garden",
		"durationSec":     5,
		"prosperityScore": 99999999,
		"gold":            99999999,
		"level":           99,
		"totalHarvests":   5000,
		"won":             true,
	}, p1Hdrs)
	if soloForged.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for forged solo skygarden record, got %d %s", soloForged.Code, soloForged.Body.String())
	}

	// 6. Leaderboard, history, and 8-game global profile ranks
	lbRec := doJSON(t, mux, http.MethodGet, "/api/minigames/skygarden/leaderboard?mode=harvest_festival&sort=elo", nil, p1Hdrs)
	if lbRec.Code != http.StatusOK {
		t.Fatalf("skygarden leaderboard = %d %s", lbRec.Code, lbRec.Body.String())
	}
	var lb mgmodel.SkyGardenLeaderboardResponse
	_ = json.Unmarshal(lbRec.Body.Bytes(), &lb)
	if lb.Total != 2 || lb.MyEntry == nil || lb.MyEntry.PlayerID != p1ID.String() || lb.MyEntry.RankTier.ID == "" {
		t.Fatalf("unexpected skygarden leaderboard: %+v", lb)
	}

	histRec := doJSON(t, mux, http.MethodGet, "/api/minigames/skygarden/history?limit=10", nil, p1Hdrs)
	var hist skyGardenHistoryResponse
	_ = json.Unmarshal(histRec.Body.Bytes(), &hist)
	if histRec.Code != http.StatusOK || hist.Total != 2 || len(hist.Matches) != 2 {
		t.Fatalf("unexpected skygarden history: %d %+v", histRec.Code, hist)
	}

	profRec := doJSON(t, mux, http.MethodGet, "/api/minigames/profile/ranks", nil, p1Hdrs)
	var prof mgmodel.ProfileRanksResponse
	_ = json.Unmarshal(profRec.Body.Bytes(), &prof)
	if len(prof.Games) != 12 || !prof.Games["skygarden"].Ranked || prof.Games["skygarden"].Matches != 2 {
		t.Fatalf("unexpected 12-game profile ranks with skygarden: %+v", prof)
	}

	// 7. Guest rename + claim propagates cleanly to Sky Garden leaderboard
	if r := doJSON(t, mux, http.MethodPatch, "/api/minigames/guest-session", map[string]any{"displayName": "Khách Mây Xanh"}, p2Hdrs); r.Code != http.StatusOK {
		t.Fatalf("rename guest = %d %s", r.Code, r.Body.String())
	}
	lbSearch := doJSON(t, mux, http.MethodGet, "/api/minigames/skygarden/leaderboard?search=M%C3%A2y+Xanh", nil, nil)
	if lbSearch.Code != http.StatusOK || !strings.Contains(lbSearch.Body.String(), "Khách Mây Xanh") {
		t.Fatalf("renamed guest missing on skygarden leaderboard: %d %s", lbSearch.Code, lbSearch.Body.String())
	}
	_, claimJWT := signUserJWT(t, st, "skygarden_claimed_user")
	clRec := doJSON(t, mux, http.MethodPost, "/api/minigames/guest-session/claim", map[string]any{"guestToken": guestSess.GuestToken}, map[string]string{"Authorization": "Bearer " + claimJWT})
	var clResp claimGuestResponse
	_ = json.Unmarshal(clRec.Body.Bytes(), &clResp)
	if clRec.Code != http.StatusOK || !clResp.Claimed || clResp.MergedGames != 1 {
		t.Fatalf("expected 1 merged skygarden game on claim, got %d %+v", clRec.Code, clResp)
	}
}
