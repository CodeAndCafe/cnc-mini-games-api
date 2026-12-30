package minigamehandler

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func bomberStageMapID(stage int) string {
	switch stage {
	case 2:
		return string(bomber.MapIceCavern)
	case 3:
		return string(bomber.MapConveyorFactory)
	case 4, 7:
		return string(bomber.MapPortalLab)
	case 5, 10:
		return string(bomber.MapLavaForge)
	case 8, 9:
		return string(bomber.MapNeonCyber)
	case 11:
		return string(bomber.MapServer404)
	default:
		return string(bomber.MapCafePlaza)
	}
}

func randomSeedInt64() int64 {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err == nil {
		v := int64(binary.LittleEndian.Uint64(buf[:]) & 0x7fffffffffffffff)
		if v > 0 {
			return v
		}
	}
	return time.Now().UnixNano()
}

// POST /api/minigames/bomber/runs
// Issues a single-use server-tracked run token for Campaign (stages 1..11) or Survival.
func createBomberRun(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:run:create", 60, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[createBomberRunRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	mode := bomber.GameMode(strings.ToLower(strings.TrimSpace(body.Mode)))
	if mode != bomber.ModeCampaign && mode != bomber.ModeSurvival {
		mode = bomber.ModeCampaign
	}
	stage := body.Stage
	if stage < 1 {
		stage = 1
	}
	if stage > bomber.MaxCampaignStage {
		apperr.StatusMessage(http.StatusBadRequest, "Màn chơi Chiến Dịch phải từ 1 đến 11").WriteResponse(w)
		return
	}
	charID := bomber.CharacterID(strings.ToLower(strings.TrimSpace(body.CharacterID)))
	if !bomber.IsValidCharacterID(charID) {
		charID = bomber.CharClassic
	}
	diff := bomber.AIDifficulty(strings.ToLower(strings.TrimSpace(body.Difficulty)))
	if !bomber.IsValidDifficulty(diff) {
		diff = bomber.AIMedium
	}

	mgr := bomberManagerForState(st)
	now := mgr.nowUTC()
	runID := base.GenerateUUID()
	matchID := base.GenerateUUID()
	seed := randomSeedInt64()
	expiresAt := now.Add(bomberRunTTL)

	mgr.runsMu.Lock()
	if len(mgr.runs) >= maxActiveBomberRuns {
		for k, existing := range mgr.runs {
			if existing.Consumed || now.After(existing.ExpiresAt) {
				delete(mgr.runs, k)
			}
		}
		if len(mgr.runs) >= maxActiveBomberRuns {
			mgr.runsMu.Unlock()
			apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống đang bận, vui lòng thử lại sau").WriteResponse(w)
			return
		}
	}
	mgr.runs[runID] = &bomberRunSession{
		RunID:       runID,
		MatchID:     matchID,
		Seed:        seed,
		Mode:        mode,
		Stage:       stage,
		CharacterID: charID,
		Difficulty:  diff,
		PlayerType:  ident.PlayerType,
		PlayerID:    ident.PlayerID,
		DisplayName: ident.DisplayName,
		Username:    ident.Username,
		AvatarURL:   ident.AvatarURL,
		AvatarSeed:  ident.AvatarSeed,
		StartedAt:   now,
		ExpiresAt:   expiresAt,
	}
	mgr.runsMu.Unlock()

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusCreated, createBomberRunResponse{
		RunID:       runID.String(),
		Seed:        seed,
		Mode:        string(mode),
		Stage:       stage,
		CharacterID: string(charID),
		Difficulty:  string(diff),
		StartedAt:   formatTimeISO(now),
		ExpiresAt:   formatTimeISO(expiresAt),
	})
}

// POST /api/minigames/bomber/runs/{id}/complete
// Atomically consumes a single-use run token, verifies plausibility, computes authoritative
// score & logistic-capped PvE ELO, persists idempotently, and returns updated leaderboard stats.
func completeBomberRun(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:run:complete", 60, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	runID, parseErr := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if parseErr != nil || runID == uuid.Nil {
		apperr.StatusMessage(http.StatusBadRequest, "Mã lượt chơi không hợp lệ").WriteResponse(w)
		return
	}
	body, appErr := apperr.DecodeAppJSON[completeBomberRunRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	if body.MonstersKilled < 0 || body.CratesBroken < 0 || body.PowerupsCollected < 0 ||
		body.EasterEggsFound < 0 || body.ComboMax < 0 || body.SurvivalTimeSec < 0 ||
		body.DurationSec < 0 || body.StageCleared < 0 || body.StageReached < 0 {
		apperr.StatusMessage(http.StatusBadRequest, "Thông số kết quả không được âm").WriteResponse(w)
		return
	}
	victory := body.Victory || body.Won

	mgr := bomberManagerForState(st)
	now := mgr.nowUTC()

	mgr.runsMu.Lock()
	run, exists := mgr.runs[runID]
	if !exists {
		mgr.runsMu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phiên lượt chơi hoặc phiên đã hết hạn").WriteResponse(w)
		return
	}
	if run.PlayerType != ident.PlayerType || run.PlayerID != ident.PlayerID {
		mgr.runsMu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Lượt chơi này thuộc về người chơi khác").WriteResponse(w)
		return
	}
	if run.Consumed {
		mgr.runsMu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Lượt chơi này đã được ghi nhận trước đó").WriteResponse(w)
		return
	}
	if now.After(run.ExpiresAt) {
		delete(mgr.runs, runID)
		mgr.runsMu.Unlock()
		apperr.StatusMessage(http.StatusGone, "Phiên lượt chơi đã hết hạn").WriteResponse(w)
		return
	}
	// Atomically consume the single-use run token under lock before any I/O.
	run.Consumed = true
	runSnap := *run
	mgr.runsMu.Unlock()

	elapsedSec := formatBomberDurationSecs(runSnap.StartedAt, now)
	effectiveDuration := elapsedSec
	reportedDur := body.SurvivalTimeSec
	if reportedDur == 0 {
		reportedDur = body.DurationSec
	}
	if runSnap.Mode == bomber.ModeSurvival && reportedDur > 0 && reportedDur <= elapsedSec+15 {
		effectiveDuration = reportedDur
	}

	easterEggs := body.EasterEggsFound
	if len(body.EasterEggIDs) > easterEggs {
		uniq := make(map[string]struct{}, len(body.EasterEggIDs))
		for _, id := range body.EasterEggIDs {
			if t := strings.TrimSpace(id); t != "" {
				uniq[t] = struct{}{}
			}
		}
		if len(uniq) > easterEggs {
			easterEggs = len(uniq)
		}
	}

	stageCleared := 0
	if runSnap.Mode == bomber.ModeCampaign && victory {
		stageCleared = runSnap.Stage
	}
	stageReached := body.StageReached
	if stageReached < runSnap.Stage {
		stageReached = runSnap.Stage
	}
	if stageReached > bomber.MaxCampaignStage {
		stageReached = bomber.MaxCampaignStage
	}

	// Stage-bounded plausibility caps (prevents forged high counts).
	maxMonsters, maxCrates, maxPowerups := 60, 120, 40
	if runSnap.Mode == bomber.ModeSurvival {
		maxMonsters, maxCrates, maxPowerups = 500, 600, 200
	}
	bossAllowed := runSnap.Mode == bomber.ModeSurvival || runSnap.Stage == 5 || runSnap.Stage == 10 || runSnap.Stage == 11
	if body.MonstersKilled > maxMonsters || body.CratesBroken > maxCrates ||
		body.PowerupsCollected > maxPowerups || easterEggs > 12 ||
		body.ComboMax > 50 || (body.BossKilled && !bossAllowed) {
		apperr.StatusMessage(http.StatusBadRequest, "Thông số lượt chơi vượt quá giới hạn hợp lệ của màn chơi").WriteResponse(w)
		return
	}

	// Lookup current player ELO and matches played for logistic PvE ELO computation.
	currentELO := bomber.DefaultELO
	matchesPlayed := 0
	if st != nil && st.DB != nil {
		key := mgmodel.PlayerKey{PlayerType: ident.PlayerType, PlayerID: ident.PlayerID}
		stats := mgmodel.LookupBomberPlayerStats(r.Context(), st.DB, []mgmodel.PlayerKey{key})
		if s, ok := stats[key]; ok {
			currentELO = s.EloRating
			matchesPlayed = s.MatchesPlayed
		}
	} else {
		s := mgr.lookupMemBomberStats(ident.PlayerType, ident.PlayerID)
		currentELO = s.EloRating
		matchesPlayed = s.MatchesPlayed
	}

	score, eloBefore, eloAfter, eloDelta := bomber.ComputeRunScoreAndELO(bomber.RunScoreInput{
		Mode:              runSnap.Mode,
		Stage:             runSnap.Stage,
		Victory:           victory,
		StageCleared:      stageCleared,
		MonstersKilled:    body.MonstersKilled,
		CratesBroken:      body.CratesBroken,
		PowerupsCollected: body.PowerupsCollected,
		BossKilled:        body.BossKilled,
		EasterEggsFound:   easterEggs,
		ComboMax:          body.ComboMax,
		DurationSec:       effectiveDuration,
		CurrentELO:        currentELO,
		MatchesPlayed:     matchesPlayed,
	})

	verified := verifier.VerifyBomberRun(verifier.BomberRunVerifyInput{
		MatchID:           runSnap.MatchID.String(),
		PlayerID:          ident.PlayerID.String(),
		DisplayName:       ident.DisplayName,
		Mode:              runSnap.Mode,
		Stage:             runSnap.Stage,
		Victory:           victory,
		StageCleared:      stageCleared,
		MonstersKilled:    body.MonstersKilled,
		CratesBroken:      body.CratesBroken,
		PowerupsCollected: body.PowerupsCollected,
		BossKilled:        body.BossKilled,
		EasterEggsFound:   easterEggs,
		ComboMax:          body.ComboMax,
		DurationSec:       effectiveDuration,
		RunTokenValid:     true,
		Score:             score,
		EloBefore:         eloBefore,
		EloAfter:          eloAfter,
		EloDelta:          eloDelta,
		MatchesPlayed:     matchesPlayed,
	}, now)

	// Refuse match/leaderboard persistence when server-side integrity verification fails
	// (e.g. impossible 0s campaign victory or implausible metrics).
	if !verified.IntegrityPassed {
		apperr.StatusMessage(http.StatusBadRequest, "Lượt chơi không vượt qua kiểm tra hợp lệ của máy chủ").WriteResponse(w)
		return
	}
	if !verified.RankedEligible {
		eloDelta = 0
		eloAfter = eloBefore
	}
	verifiedJSON, _ := json.Marshal(verified)

	pid := ident.PlayerID
	placement := 2
	winnerType := ""
	var winnerID *uuid.UUID
	winnerName := ""
	if victory {
		placement = 1
		winnerType = ident.PlayerType
		winnerID = &pid
		winnerName = ident.DisplayName
	}

	rec := mgmodel.BomberMatchRecordInput{
		MatchID:            runSnap.MatchID,
		RoomCode:           "RUN",
		Mode:               string(runSnap.Mode),
		MapID:              bomberStageMapID(runSnap.Stage),
		StageReached:       stageReached,
		VerifiedResultJSON: verifiedJSON,
		WinnerPlayerType:   winnerType,
		WinnerPlayerID:     winnerID,
		WinnerName:         winnerName,
		DurationSec:        effectiveDuration,
		StartedAt:          runSnap.StartedAt,
		FinishedAt:         now,
		Players: []mgmodel.BomberMatchPlayerInput{{
			SeatIndex:         0,
			PlayerType:        ident.PlayerType,
			PlayerID:          &pid,
			DisplayName:       ident.DisplayName,
			Username:          ident.Username,
			AvatarURL:         ident.AvatarURL,
			AvatarSeed:        ident.AvatarSeed,
			CharacterID:       string(runSnap.CharacterID),
			Placement:         placement,
			Score:             score,
			MonstersKilled:    body.MonstersKilled,
			CratesBroken:      body.CratesBroken,
			PowerupsCollected: body.PowerupsCollected,
			StageCleared:      stageCleared,
			BossKilled:        body.BossKilled,
			EasterEggsFound:   easterEggs,
			EloBefore:         eloBefore,
			EloAfter:          eloAfter,
			EloDelta:          eloDelta,
			IsBot:             false,
		}},
	}

	var lbEntry *mgmodel.BomberLeaderboardEntry
	if st != nil && st.DB != nil {
		if recErr := mgmodel.RecordCompletedBomberMatch(r.Context(), st.DB, rec); recErr != nil {
			slog.Warn("Failed to persist completed Bomber run", "matchId", rec.MatchID, "error", recErr.Message)
			recErr.WriteResponse(w)
			return
		}
		if st.Redis != nil {
			redisclient.BumpVersion(r.Context(), st.Redis, redisclient.KeyMinigameBomberLeaderboardVersion)
		}
		if me, err := mgmodel.QueryMyBomberLeaderboardEntry(r.Context(), st.DB, mgmodel.BomberLeaderboardQuery{}, ident.PlayerType, ident.PlayerID); err == nil {
			lbEntry = me
		}
	} else {
		mgr.recordMemBomberMatch(rec)
		resp := mgr.queryMemBomberLeaderboard(mgmodel.BomberLeaderboardQuery{}.Normalize(), ident)
		lbEntry = resp.MyEntry
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, completeBomberRunResponse{
		MatchID:          runSnap.MatchID.String(),
		Score:            score,
		EloDelta:         eloDelta,
		VerifiedResult:   verified,
		LeaderboardEntry: lbEntry,
	})
}

// GET /api/minigames/bomber/leaderboard
func getBomberLeaderboard(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:leaderboard", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	params := mgmodel.BomberLeaderboardQuery{
		Filter: r.URL.Query().Get("filter"),
		Mode:   r.URL.Query().Get("mode"),
		Sort:   r.URL.Query().Get("sort"),
		Search: r.URL.Query().Get("search"),
		Limit:  parseIntQueryParam(r, "limit", mgmodel.DefaultBomberLeaderboardSize),
		Offset: parseIntQueryParam(r, "offset", 0),
	}.Normalize()

	mgr := bomberManagerForState(st)
	if st == nil || st.DB == nil {
		resp := mgr.queryMemBomberLeaderboard(params, ident)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, resp)
		return
	}

	ctx := r.Context()
	page, qErr := cachedLeaderboardPage(
		ctx, st,
		redisclient.KeyMinigameBomberLeaderboardVersion,
		func(ver uint64) string {
			return redisclient.KeyMinigameBomberLeaderboard(ver, params.CacheSignature())
		},
		func() (mgmodel.BomberLeaderboardPage, *apperr.AppError) {
			return mgmodel.QueryBomberLeaderboard(ctx, st.DB, params)
		},
	)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}

	var myEntry *mgmodel.BomberLeaderboardEntry
	if ident != nil {
		if me, meErr := mgmodel.QueryMyBomberLeaderboardEntry(ctx, st.DB, params, ident.PlayerType, ident.PlayerID); meErr == nil {
			myEntry = me
		}
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, mgmodel.BomberLeaderboardResponse{
		Entries: page.Entries,
		MyEntry: myEntry,
		Total:   page.Total,
		Limit:   page.Limit,
		Offset:  page.Offset,
		Filter:  page.Filter,
		Mode:    page.Mode,
		Sort:    page.Sort,
		Search:  page.Search,
	})
}

// GET /api/minigames/bomber/history
func getBomberHistory(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:history", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	limit := parseIntQueryParam(r, "limit", 20)
	offset := parseIntQueryParam(r, "offset", 0)
	if ident == nil {
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bomberHistoryResponse{Matches: []mgmodel.BomberMatchHistoryItem{}, Total: 0})
		return
	}

	mgr := bomberManagerForState(st)
	if st == nil || st.DB == nil {
		key := ident.PlayerType + ":" + ident.PlayerID.String()
		mgr.memMu.RLock()
		all := mgr.memHistory[key]
		mgr.memMu.RUnlock()
		slice, total := paginateSlice(all, limit, offset)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bomberHistoryResponse{Matches: slice, Total: total})
		return
	}

	matches, total, qErr := mgmodel.QueryBomberMatchHistory(r.Context(), st.DB, ident.PlayerType, ident.PlayerID, limit, offset)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bomberHistoryResponse{
		Matches: matches,
		Total:   total,
	})
}
