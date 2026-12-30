package minigamehandler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// POST /api/minigames/{game}/solo/record
func recordBoardSolo(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:solo", slug), 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[boardSoloRecordRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	dur := body.DurationSeconds
	if dur <= 0 {
		dur = body.DurationSec
	}
	if dur < 1 || dur > 86400 {
		apperr.StatusMessage(http.StatusBadRequest, "Thời lượng trận đấu không hợp lệ").WriteResponse(w)
		return
	}
	if body.Score < 0 || body.Score > 100000 {
		apperr.StatusMessage(http.StatusBadRequest, "Điểm số trận đấu không hợp lệ").WriteResponse(w)
		return
	}

	normCfg := normalizeBoardConfig(slug, boardgame.MatchConfig{
		Mode:         body.Mode,
		BoardTheme:   body.BoardTheme,
		AIDifficulty: boardgame.AIDifficulty(body.AIDifficulty),
	})

	won := false
	draw := body.Draw
	rawOutcome := strings.TrimSpace(body.Outcome)
	if rawOutcome == "" {
		rawOutcome = strings.TrimSpace(body.Result)
	}
	if body.MovesPlayed <= 0 && body.MovesCount > 0 {
		body.MovesPlayed = body.MovesCount
	}
	switch strings.ToLower(rawOutcome) {
	case "win", "won":
		won, draw = true, false
	case "draw", "tie":
		won, draw = false, true
	case "loss", "lose", "lost":
		won, draw = false, false
	default:
		if body.Won != nil {
			won = *body.Won
		}
	}

	gameStr := string(slug)
	mgr := boardManagerForState(st, slug)
	key := mgmodel.PlayerKey{PlayerType: ident.PlayerType, PlayerID: ident.PlayerID}
	eloBefore := mgmodel.BoardInitialELO
	if st != nil && st.DB != nil {
		if m := mgmodel.LookupBoardPlayerStats(r.Context(), st.DB, gameStr, []mgmodel.PlayerKey{key}); m[key].EloRating > 0 {
			eloBefore = m[key].EloRating
		}
	} else {
		if s := mgr.lookupMemBoardStats(ident.PlayerType, ident.PlayerID); s.EloRating > 0 {
			eloBefore = s.EloRating
		}
	}

	botElo := 1150
	if normCfg.AIDifficulty == boardgame.AIEasy {
		botElo = 1000
	} else if normCfg.AIDifficulty == boardgame.AIHard {
		botElo = 1350
	}
	resVal := 0.0
	if won {
		resVal = 1.0
	} else if draw {
		resVal = 0.5
	}
	eloDelta := computeBoardEloDelta(eloBefore, botElo, resVal, 14.0)
	eloAfter := eloBefore + eloDelta
	if eloAfter < mgmodel.BoardMinELO {
		eloAfter = mgmodel.BoardMinELO
	}

	matchID := base.GenerateUUID()
	if parsed, err := uuid.Parse(strings.TrimSpace(body.MatchID)); err == nil && parsed != uuid.Nil {
		matchID = parsed
	}
	now := mgr.nowUTC()
	pid := ident.PlayerID
	winnerType := "bot"
	var winnerID *uuid.UUID
	winnerName := "AI " + boardGameTitleVi(slug)
	placement := 2
	if won {
		winnerType = ident.PlayerType
		winnerID = &pid
		winnerName = ident.DisplayName
		placement = 1
	} else if draw {
		winnerType = "draw"
		winnerName = "Hòa"
		placement = 1
	}
	reason := strings.TrimSpace(body.Reason)
	if reason == "" {
		if draw {
			reason = "draw"
		} else {
			reason = "solo_completed"
		}
	}
	summary := strings.TrimSpace(body.SummaryText)
	if summary == "" {
		if won {
			summary = fmt.Sprintf("Thắng AI %s (%s)", boardGameTitleVi(slug), normCfg.AIDifficulty)
		} else if draw {
			summary = fmt.Sprintf("Hòa AI %s (%s)", boardGameTitleVi(slug), normCfg.AIDifficulty)
		} else {
			summary = fmt.Sprintf("Thua AI %s (%s)", boardGameTitleVi(slug), normCfg.AIDifficulty)
		}
	}
	outJSON, _ := json.Marshal(boardgame.MatchOutcome{
		Finished:    true,
		WinnerSeat:  map[bool]int{true: 0, false: -1}[won],
		Reason:      reason,
		Scores:      []int{body.Score, 0},
		SummaryText: summary,
	})

	rec := mgmodel.BoardMatchRecordInput{
		MatchID:          matchID,
		Game:             gameStr,
		RoomCode:         "SOLO",
		Mode:             normCfg.Mode,
		BoardTheme:       normCfg.BoardTheme,
		AIDifficulty:     string(normCfg.AIDifficulty),
		WinnerPlayerType: winnerType,
		WinnerPlayerID:   winnerID,
		WinnerName:       winnerName,
		Reason:           reason,
		SummaryText:      summary,
		DurationSeconds:  dur,
		OutcomeJSON:      outJSON,
		CreatedAt:        now.Add(-time.Duration(dur) * time.Second),
		FinishedAt:       now,
		Players: []mgmodel.BoardMatchPlayerInput{{
			SeatIndex:   0,
			PlayerType:  ident.PlayerType,
			PlayerID:    &pid,
			DisplayName: ident.DisplayName,
			Username:    ident.Username,
			AvatarURL:   ident.AvatarURL,
			AvatarSeed:  ident.AvatarSeed,
			SeatSide:    boardSeatSide(slug, 0),
			Placement:   placement,
			Score:       body.Score,
			EloBefore:   eloBefore,
			EloAfter:    eloAfter,
			EloDelta:    eloDelta,
			Won:         won,
			Draw:        draw,
		}},
	}

	var lbEntry *mgmodel.BoardLeaderboardEntry
	if st != nil && st.DB != nil {
		if err := mgmodel.RecordCompletedBoardMatch(r.Context(), st.DB, rec); err != nil {
			err.WriteResponse(w)
			return
		}
		lbEntry, _ = mgmodel.QueryMyBoardLeaderboardEntry(r.Context(), st.DB, mgmodel.BoardLeaderboardQuery{Game: gameStr}, ident.PlayerType, ident.PlayerID)
	} else {
		mgr.recordMemBoardMatch(rec)
		resp := mgr.queryMemBoardLeaderboard(mgmodel.BoardLeaderboardQuery{Game: gameStr}, ident)
		lbEntry = resp.MyEntry
	}

	bumpGameLeaderboardVersion(r.Context(), st, redisclient.KeyMinigameBoardLeaderboardVersion(gameStr))
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, boardSoloRecordResponse{
		MatchID:          matchID.String(),
		Game:             slug,
		EloBefore:        eloBefore,
		EloAfter:         eloAfter,
		EloDelta:         eloDelta,
		LeaderboardEntry: lbEntry,
	})
}

// GET /api/minigames/{game}/leaderboard
func getBoardLeaderboard(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:lb", slug), 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	params := (mgmodel.BoardLeaderboardQuery{
		Game:   string(slug),
		Filter: q.Get("filter"),
		Mode:   q.Get("mode"),
		Sort:   q.Get("sort"),
		Search: q.Get("search"),
		Limit:  limit,
		Offset: offset,
	}).Normalize()

	if st == nil || st.DB == nil {
		resp := boardManagerForState(st, slug).queryMemBoardLeaderboard(params, ident)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, resp)
		return
	}

	verKey := redisclient.KeyMinigameBoardLeaderboardVersion(string(slug))
	var page mgmodel.BoardLeaderboardPage
	cached := false
	if st.Redis != nil {
		ver := redisclient.GetVersion(r.Context(), st.Redis, verKey)
		cacheKey := redisclient.KeyMinigameBoardLeaderboard(string(slug), ver, params.CacheSignature())
		if hit, ok := redisclient.GetJSON[mgmodel.BoardLeaderboardPage](r.Context(), st.Redis, cacheKey); ok {
			page = hit
			cached = true
		}
	}
	if !cached {
		loaded, qErr := mgmodel.QueryBoardLeaderboard(r.Context(), st.DB, params)
		if qErr != nil {
			qErr.WriteResponse(w)
			return
		}
		page = loaded
		if st.Redis != nil {
			ver := redisclient.GetVersion(r.Context(), st.Redis, verKey)
			cacheKey := redisclient.KeyMinigameBoardLeaderboard(string(slug), ver, params.CacheSignature())
			redisclient.SetJSON(r.Context(), st.Redis, cacheKey, page, redisclient.TTLMinigameLeaderboard)
		}
	}

	var myEntry *mgmodel.BoardLeaderboardEntry
	if ident != nil {
		for i := range page.Entries {
			if page.Entries[i].PlayerType == ident.PlayerType && page.Entries[i].PlayerID == ident.PlayerID.String() && params.Search == "" {
				cp := page.Entries[i]
				myEntry = &cp
				break
			}
		}
		if myEntry == nil {
			if me, err := mgmodel.QueryMyBoardLeaderboardEntry(r.Context(), st.DB, params, ident.PlayerType, ident.PlayerID); err == nil {
				myEntry = me
			}
		}
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, mgmodel.BoardLeaderboardResponse{
		Game:    page.Game,
		Entries: page.Entries,
		MyEntry: myEntry,
		Total:   page.Total,
		Filter:  page.Filter,
		Mode:    page.Mode,
		Sort:    page.Sort,
		Search:  page.Search,
		Limit:   page.Limit,
		Offset:  page.Offset,
	})
}

// GET /api/minigames/{game}/history
func getBoardHistory(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:history", slug), 90, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))

	if st == nil || st.DB == nil {
		items, total := boardManagerForState(st, slug).queryMemBoardHistory(ident.PlayerType, ident.PlayerID, limit, offset)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, boardHistoryResponse{Game: slug, Matches: items, Total: total})
		return
	}

	items, total, appErr := mgmodel.QueryBoardMatchHistory(r.Context(), st.DB, string(slug), ident.PlayerType, ident.PlayerID, limit, offset)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, boardHistoryResponse{Game: slug, Matches: items, Total: total})
}
