package minigamehandler

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/skygarden"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// POST /api/minigames/skygarden/solo
// Verifies a solo or persistent Zen Garden session, computes server-authoritative ELO,
// persists idempotently, invalidates Sky Garden + Global leaderboard caches, and returns updated standing.
func recordSkyGardenSolo(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:solo", 40, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[skyGardenSoloSubmitRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	mode := skygarden.ParseMode(strings.ToLower(strings.TrimSpace(body.Mode)), skygarden.ModeZenGarden)
	if body.Mode != "" && !skygarden.IsValidMode(skygarden.Mode(strings.ToLower(strings.TrimSpace(body.Mode)))) {
		apperr.StatusMessage(http.StatusBadRequest, "Chế độ Vườn Mây không hợp lệ").WriteResponse(w)
		return
	}

	matchID := base.GenerateUUID()
	if rawID := strings.TrimSpace(body.MatchID); rawID != "" {
		if parsed, err := uuid.Parse(rawID); err == nil && parsed != uuid.Nil {
			matchID = parsed
		}
	}

	mgr := skyGardenManagerForState(st)
	now := mgr.nowUTC()

	eloBefore := skygarden.DefaultELO
	if st != nil && st.DB != nil {
		key := mgmodel.PlayerKey{PlayerType: ident.PlayerType, PlayerID: ident.PlayerID}
		stats := mgmodel.LookupSkyGardenPlayerStats(r.Context(), st.DB, []mgmodel.PlayerKey{key})
		if s, exists := stats[key]; exists && s.EloRating > 0 {
			eloBefore = s.EloRating
		}
	} else {
		if s := mgr.lookupMemSkyGardenStats(ident.PlayerType, ident.PlayerID); s.EloRating > 0 {
			eloBefore = s.EloRating
		}
	}

	level := body.Level
	if level < 1 {
		level = 1
	}
	eloAfter, eloDelta := skygarden.ComputeSoloELODelta(mode, body.ProsperityScore, body.Won, eloBefore)
	verified := verifier.VerifySkyGardenSolo(verifier.SkyGardenSoloVerifyInput{
		MatchID:          matchID.String(),
		PlayerID:         ident.PlayerID.String(),
		DisplayName:      ident.DisplayName,
		Mode:             mode,
		DurationSec:      body.DurationSec,
		ProsperityScore:  body.ProsperityScore,
		Gold:             body.Gold,
		Level:            level,
		TotalHarvests:    body.TotalHarvests,
		RareHarvests:     body.RareHarvests,
		HybridsBred:      body.HybridsBred,
		ProductsCrafted:  body.ProductsCrafted,
		AirshipsLaunched: body.AirshipsLaunched,
		PeakPotLevel:     body.PeakPotLevel,
		Won:              body.Won,
		EloBefore:        eloBefore,
		EloAfter:         eloAfter,
		EloDelta:         eloDelta,
	}, now)

	if !verified.IntegrityPassed {
		apperr.StatusMessage(http.StatusBadRequest, "Kết quả Vườn Mây không vượt qua kiểm tra hợp lệ của máy chủ").WriteResponse(w)
		return
	}
	if !verified.RankedEligible {
		eloDelta = 0
		eloAfter = eloBefore
	}

	verifiedJSON, _ := json.Marshal(verified)
	pid := ident.PlayerID
	placement := 2
	winnerType := "bot"
	var winnerID *uuid.UUID
	winnerName := "Vườn Mây"
	if body.Won || mode == skygarden.ModeZenGarden {
		placement = 1
		winnerType = ident.PlayerType
		winnerID = &pid
		winnerName = ident.DisplayName
	}

	startedAt := now.Add(-time.Duration(body.DurationSec) * time.Second)
	rec := mgmodel.SkyGardenMatchRecordInput{
		MatchID:            matchID,
		RoomCode:           "SOLO",
		Mode:               string(mode),
		IsSolo:             true,
		VerifiedResultJSON: verifiedJSON,
		WinnerPlayerType:   winnerType,
		WinnerPlayerID:     winnerID,
		WinnerName:         winnerName,
		WinningScore:       body.ProsperityScore,
		DurationSec:        body.DurationSec,
		StartedAt:          startedAt,
		FinishedAt:         now,
		Players: []mgmodel.SkyGardenMatchPlayerInput{{
			SeatIndex:        0,
			PlayerType:       ident.PlayerType,
			PlayerID:         &pid,
			DisplayName:      ident.DisplayName,
			Username:         ident.Username,
			AvatarURL:        ident.AvatarURL,
			AvatarSeed:       ident.AvatarSeed,
			Placement:        placement,
			ProsperityScore:  body.ProsperityScore,
			FinalGold:        body.Gold,
			GardenLevel:      level,
			TotalHarvests:    body.TotalHarvests,
			RareHarvests:     body.RareHarvests,
			HybridsBred:      body.HybridsBred,
			ProductsCrafted:  body.ProductsCrafted,
			AirshipsLaunched: body.AirshipsLaunched,
			PeakPotLevel:     body.PeakPotLevel,
			EloBefore:        eloBefore,
			EloAfter:         eloAfter,
			EloDelta:         eloDelta,
			IsBot:            false,
		}},
	}

	var lbEntry *mgmodel.SkyGardenLeaderboardEntry
	if st != nil && st.DB != nil {
		if recErr := mgmodel.RecordCompletedSkyGardenMatch(r.Context(), st.DB, rec); recErr != nil {
			slog.Warn("Failed to persist solo SkyGarden session", "matchId", rec.MatchID, "error", recErr.Message)
			recErr.WriteResponse(w)
			return
		}
		bumpGameLeaderboardVersion(r.Context(), st, redisclient.KeyMinigameSkyGardenLeaderboardVersion)
		if me, err := mgmodel.QueryMySkyGardenLeaderboardEntry(r.Context(), st.DB, mgmodel.SkyGardenLeaderboardQuery{}, ident.PlayerType, ident.PlayerID); err == nil {
			lbEntry = me
		}
	} else {
		mgr.recordMemSkyGardenMatch(rec)
		resp := mgr.queryMemSkyGardenLeaderboard(mgmodel.SkyGardenLeaderboardQuery{}.Normalize(), ident)
		lbEntry = resp.MyEntry
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenSoloSubmitResponse{
		MatchID:          matchID.String(),
		EloBefore:        eloBefore,
		EloAfter:         eloAfter,
		EloDelta:         eloDelta,
		VerifiedResult:   verified,
		LeaderboardEntry: lbEntry,
	})
}

// GET /api/minigames/skygarden/leaderboard
func getSkyGardenLeaderboard(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:leaderboard", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	params := mgmodel.SkyGardenLeaderboardQuery{
		Filter: r.URL.Query().Get("filter"),
		Mode:   r.URL.Query().Get("mode"),
		Sort:   r.URL.Query().Get("sort"),
		Search: r.URL.Query().Get("search"),
		Limit:  parseIntQueryParam(r, "limit", mgmodel.DefaultSkyGardenLeaderboardSize),
		Offset: parseIntQueryParam(r, "offset", 0),
	}.Normalize()

	mgr := skyGardenManagerForState(st)
	if st == nil || st.DB == nil {
		resp := mgr.queryMemSkyGardenLeaderboard(params, ident)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, resp)
		return
	}

	ctx := r.Context()
	page, qErr := cachedLeaderboardPage(
		ctx, st,
		redisclient.KeyMinigameSkyGardenLeaderboardVersion,
		func(ver uint64) string {
			return redisclient.KeyMinigameSkyGardenLeaderboard(ver, params.CacheSignature())
		},
		func() (mgmodel.SkyGardenLeaderboardPage, *apperr.AppError) {
			return mgmodel.QuerySkyGardenLeaderboard(ctx, st.DB, params)
		},
	)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}

	var myEntry *mgmodel.SkyGardenLeaderboardEntry
	if ident != nil {
		if me, meErr := mgmodel.QueryMySkyGardenLeaderboardEntry(ctx, st.DB, params, ident.PlayerType, ident.PlayerID); meErr == nil {
			myEntry = me
		}
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, mgmodel.SkyGardenLeaderboardResponse{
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

// GET /api/minigames/skygarden/history
func getSkyGardenHistory(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:history", 120, time.Minute) {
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
		apperr.WriteExpressJSON(w, http.StatusOK, skyGardenHistoryResponse{Matches: []mgmodel.SkyGardenMatchHistoryItem{}, Total: 0})
		return
	}

	mgr := skyGardenManagerForState(st)
	if st == nil || st.DB == nil {
		key := ident.PlayerType + ":" + ident.PlayerID.String()
		mgr.memMu.RLock()
		all := mgr.memHistory[key]
		mgr.memMu.RUnlock()
		slice, total := paginateSlice(all, limit, offset)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, skyGardenHistoryResponse{Matches: slice, Total: total})
		return
	}

	matches, total, qErr := mgmodel.QuerySkyGardenMatchHistory(r.Context(), st.DB, ident.PlayerType, ident.PlayerID, limit, offset)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenHistoryResponse{
		Matches: matches,
		Total:   total,
	})
}
