package minigamehandler

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// POST /api/minigames/baucua/solo/record
// Verifies a completed solo-vs-AI Bau Cua 3D match, computes server-authoritative ELO,
// persists idempotently, invalidates Bau Cua + Global leaderboard caches, and returns updated standing.
func recordBauCuaSoloMatch(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:solo:record", 40, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[bauCuaSoloRecordRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	mode := baucua.Mode(strings.ToLower(strings.TrimSpace(body.Mode)))
	if !baucua.IsValidMode(mode) {
		apperr.StatusMessage(http.StatusBadRequest, "Chế độ Bầu Cua không hợp lệ").WriteResponse(w)
		return
	}
	spec := baucua.SpecForMode(mode)
	diff := baucua.ParseAIDifficulty(body.BotDifficulty)

	playerCount := body.PlayerCount
	if playerCount <= 0 {
		playerCount = baucua.DefaultMaxPlayers
	}
	roundsPlayed := body.RoundsPlayed
	if roundsPlayed <= 0 {
		roundsPlayed = spec.TotalRounds
	}
	placement := body.Placement
	if placement <= 0 {
		if body.Won {
			placement = 1
		} else {
			placement = 2
		}
	}

	matchID := base.GenerateUUID()
	if rawID := strings.TrimSpace(body.MatchID); rawID != "" {
		if parsed, err := uuid.Parse(rawID); err == nil && parsed != uuid.Nil {
			matchID = parsed
		}
	}

	mgr := bauCuaManagerForState(st)
	now := mgr.nowUTC()

	eloBefore := baucua.DefaultELO
	if st != nil && st.DB != nil {
		key := mgmodel.PlayerKey{PlayerType: ident.PlayerType, PlayerID: ident.PlayerID}
		stats := mgmodel.LookupBauCuaPlayerStats(r.Context(), st.DB, []mgmodel.PlayerKey{key})
		if s, exists := stats[key]; exists && s.EloRating > 0 {
			eloBefore = s.EloRating
		}
	} else {
		s := mgr.lookupMemBauCuaStats(ident.PlayerType, ident.PlayerID)
		if s.EloRating > 0 {
			eloBefore = s.EloRating
		}
	}

	eloAfter, eloDelta := baucua.ComputeSoloELODelta(mode, diff, playerCount, placement, eloBefore)
	verified := verifier.VerifyBauCuaSoloMatch(verifier.BauCuaSoloVerifyInput{
		MatchID:      matchID.String(),
		PlayerID:     ident.PlayerID.String(),
		DisplayName:  ident.DisplayName,
		Mode:         mode,
		PlayerCount:  playerCount,
		RoundsPlayed: roundsPlayed,
		DurationSec:  body.DurationSec,
		Placement:    placement,
		FinalCoins:   body.FinalCoins,
		RescuesUsed:  body.RescuesUsed,
		RoundsWon:    body.RoundsWon,
		TripleHits:   body.TripleHits,
		JackpotsWon:  body.JackpotsWon,
		DealerWins:   body.DealerWins,
		EloBefore:    eloBefore,
		EloAfter:     eloAfter,
		EloDelta:     eloDelta,
	}, now)

	if !verified.IntegrityPassed {
		apperr.StatusMessage(http.StatusBadRequest, "Kết quả Bầu Cua không vượt qua kiểm tra hợp lệ của máy chủ").WriteResponse(w)
		return
	}
	if !verified.RankedEligible {
		eloDelta = 0
		eloAfter = eloBefore
	}

	verifiedJSON, _ := json.Marshal(verified)
	pid := ident.PlayerID
	netProfit := body.FinalCoins - spec.StartingCoins - body.RescuesUsed*baucua.RescueAmount

	winnerType := "bot"
	var winnerID *uuid.UUID
	winnerName := baucua.BotNames[0]
	winningCoins := body.FinalCoins
	if placement == 1 {
		winnerType = ident.PlayerType
		winnerID = &pid
		winnerName = ident.DisplayName
	}

	startedAt := now.Add(-time.Duration(body.DurationSec) * time.Second)
	rec := mgmodel.BauCuaMatchRecordInput{
		MatchID:            matchID,
		RoomCode:           "SOLO",
		Mode:               string(mode),
		IsSolo:             true,
		RoundsPlayed:       roundsPlayed,
		VerifiedResultJSON: verifiedJSON,
		WinnerPlayerType:   winnerType,
		WinnerPlayerID:     winnerID,
		WinnerName:         winnerName,
		WinningCoins:       winningCoins,
		DurationSec:        body.DurationSec,
		StartedAt:          startedAt,
		FinishedAt:         now,
		Players: []mgmodel.BauCuaMatchPlayerInput{{
			SeatIndex:     0,
			PlayerType:    ident.PlayerType,
			PlayerID:      &pid,
			DisplayName:   ident.DisplayName,
			Username:      ident.Username,
			AvatarURL:     ident.AvatarURL,
			AvatarSeed:    ident.AvatarSeed,
			Placement:     placement,
			FinalCoins:    body.FinalCoins,
			StartingCoins: spec.StartingCoins,
			RescuesUsed:   body.RescuesUsed,
			NetProfit:     netProfit,
			RoundsWon:     body.RoundsWon,
			TripleHits:    body.TripleHits,
			JackpotsWon:   body.JackpotsWon,
			DealerWins:    body.DealerWins,
			BestRoundGain: body.BestRoundGain,
			EloBefore:     eloBefore,
			EloAfter:      eloAfter,
			EloDelta:      eloDelta,
			IsBot:         false,
		}},
	}

	var lbEntry *mgmodel.BauCuaLeaderboardEntry
	if st != nil && st.DB != nil {
		if recErr := mgmodel.RecordCompletedBauCuaMatch(r.Context(), st.DB, rec); recErr != nil {
			slog.Warn("Failed to persist solo Bau Cua match", "matchId", rec.MatchID, "error", recErr.Message)
			recErr.WriteResponse(w)
			return
		}
		bumpGameLeaderboardVersion(r.Context(), st, redisclient.KeyMinigameBauCuaLeaderboardVersion)
		if me, err := mgmodel.QueryMyBauCuaLeaderboardEntry(r.Context(), st.DB, mgmodel.BauCuaLeaderboardQuery{}, ident.PlayerType, ident.PlayerID); err == nil {
			lbEntry = me
		}
	} else {
		mgr.recordMemBauCuaMatch(rec)
		resp := mgr.queryMemBauCuaLeaderboard(mgmodel.BauCuaLeaderboardQuery{}.Normalize(), ident)
		lbEntry = resp.MyEntry
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bauCuaSoloRecordResponse{
		MatchID:          matchID.String(),
		EloBefore:        eloBefore,
		EloAfter:         eloAfter,
		EloDelta:         eloDelta,
		VerifiedResult:   verified,
		LeaderboardEntry: lbEntry,
	})
}

// GET /api/minigames/baucua/leaderboard
func getBauCuaLeaderboard(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:leaderboard", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	params := mgmodel.BauCuaLeaderboardQuery{
		Filter: r.URL.Query().Get("filter"),
		Mode:   r.URL.Query().Get("mode"),
		Sort:   r.URL.Query().Get("sort"),
		Search: r.URL.Query().Get("search"),
		Limit:  parseIntQueryParam(r, "limit", mgmodel.DefaultBauCuaLeaderboardSize),
		Offset: parseIntQueryParam(r, "offset", 0),
	}.Normalize()

	mgr := bauCuaManagerForState(st)
	if st == nil || st.DB == nil {
		resp := mgr.queryMemBauCuaLeaderboard(params, ident)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, resp)
		return
	}

	ctx := r.Context()
	page, qErr := cachedLeaderboardPage(
		ctx, st,
		redisclient.KeyMinigameBauCuaLeaderboardVersion,
		func(ver uint64) string {
			return redisclient.KeyMinigameBauCuaLeaderboard(ver, params.CacheSignature())
		},
		func() (mgmodel.BauCuaLeaderboardPage, *apperr.AppError) {
			return mgmodel.QueryBauCuaLeaderboard(ctx, st.DB, params)
		},
	)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}

	var myEntry *mgmodel.BauCuaLeaderboardEntry
	if ident != nil {
		if me, meErr := mgmodel.QueryMyBauCuaLeaderboardEntry(ctx, st.DB, params, ident.PlayerType, ident.PlayerID); meErr == nil {
			myEntry = me
		}
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, mgmodel.BauCuaLeaderboardResponse{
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

// GET /api/minigames/baucua/history
func getBauCuaHistory(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:history", 120, time.Minute) {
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
		apperr.WriteExpressJSON(w, http.StatusOK, bauCuaHistoryResponse{Matches: []mgmodel.BauCuaMatchHistoryItem{}, Total: 0})
		return
	}

	mgr := bauCuaManagerForState(st)
	if st == nil || st.DB == nil {
		key := ident.PlayerType + ":" + ident.PlayerID.String()
		mgr.memMu.RLock()
		all := mgr.memHistory[key]
		mgr.memMu.RUnlock()
		slice, total := paginateSlice(all, limit, offset)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bauCuaHistoryResponse{Matches: slice, Total: total})
		return
	}

	matches, total, qErr := mgmodel.QueryBauCuaMatchHistory(r.Context(), st.DB, ident.PlayerType, ident.PlayerID, limit, offset)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bauCuaHistoryResponse{
		Matches: matches,
		Total:   total,
	})
}
