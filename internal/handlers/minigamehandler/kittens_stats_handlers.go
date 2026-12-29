package minigamehandler

import (
	"net/http"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// GET /api/minigames/kittens/leaderboard
func getKittensLeaderboard(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:kittens:leaderboard", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	params := mgmodel.KittensLeaderboardQuery{
		Filter: r.URL.Query().Get("filter"),
		Mode:   r.URL.Query().Get("mode"),
		Sort:   r.URL.Query().Get("sort"),
		Search: r.URL.Query().Get("search"),
		Limit:  parseIntQueryParam(r, "limit", mgmodel.DefaultKittensLeaderboardSize),
		Offset: parseIntQueryParam(r, "offset", 0),
	}.Normalize()

	mgr := kittensManagerForState(st)
	if st == nil || st.DB == nil {
		resp := mgr.queryMemKittensLeaderboard(params, ident)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, resp)
		return
	}

	ctx := r.Context()
	page, qErr := cachedLeaderboardPage(
		ctx, st,
		redisclient.KeyMinigameKittensLeaderboardVersion,
		func(ver uint64) string {
			return redisclient.KeyMinigameKittensLeaderboard(ver, params.CacheSignature())
		},
		func() (mgmodel.KittensLeaderboardPage, *apperr.AppError) {
			return mgmodel.QueryKittensLeaderboard(ctx, st.DB, params)
		},
	)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}

	var myEntry *mgmodel.KittensLeaderboardEntry
	if ident != nil {
		me, meErr := mgmodel.QueryMyKittensLeaderboardEntry(ctx, st.DB, params, ident.PlayerType, ident.PlayerID)
		if meErr == nil {
			myEntry = me
		}
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, mgmodel.KittensLeaderboardResponse{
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

// GET /api/minigames/kittens/history
func getKittensHistory(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:kittens:history", 120, time.Minute) {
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
		apperr.WriteExpressJSON(w, http.StatusOK, kittensHistoryResponse{Matches: []mgmodel.KittensMatchHistoryItem{}, Total: 0})
		return
	}

	mgr := kittensManagerForState(st)
	if st == nil || st.DB == nil {
		key := ident.PlayerType + ":" + ident.PlayerID.String()
		mgr.memMu.RLock()
		all := mgr.memHistory[key]
		mgr.memMu.RUnlock()
		slice, total := paginateSlice(all, limit, offset)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, kittensHistoryResponse{Matches: slice, Total: total})
		return
	}

	matches, total, qErr := mgmodel.QueryKittensMatchHistory(r.Context(), st.DB, ident.PlayerType, ident.PlayerID, limit, offset)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, kittensHistoryResponse{
		Matches: matches,
		Total:   total,
	})
}
