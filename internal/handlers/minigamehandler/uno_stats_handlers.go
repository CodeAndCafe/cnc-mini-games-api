package minigamehandler

import (
	"net/http"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// GET /api/minigames/uno/leaderboard
func getUnoLeaderboard(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:uno:leaderboard", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	params := mgmodel.UnoLeaderboardQuery{
		Filter: r.URL.Query().Get("filter"),
		Mode:   r.URL.Query().Get("mode"),
		Sort:   r.URL.Query().Get("sort"),
		Search: r.URL.Query().Get("search"),
		Limit:  parseIntQueryParam(r, "limit", mgmodel.DefaultUnoLeaderboardSize),
		Offset: parseIntQueryParam(r, "offset", 0),
	}.Normalize()

	mgr := unoManagerForState(st)
	if st == nil || st.DB == nil {
		resp := mgr.queryMemUnoLeaderboard(params, ident)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, resp)
		return
	}

	ctx := r.Context()
	page, qErr := cachedLeaderboardPage(
		ctx, st,
		redisclient.KeyMinigameUnoLeaderboardVersion,
		func(ver uint64) string { return redisclient.KeyMinigameUnoLeaderboard(ver, params.CacheSignature()) },
		func() (mgmodel.UnoLeaderboardPage, *apperr.AppError) {
			return mgmodel.QueryUnoLeaderboard(ctx, st.DB, params)
		},
	)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}

	var myEntry *mgmodel.UnoLeaderboardEntry
	if ident != nil {
		me, meErr := mgmodel.QueryMyUnoLeaderboardEntry(ctx, st.DB, params, ident.PlayerType, ident.PlayerID)
		if meErr == nil {
			myEntry = me
		}
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, mgmodel.UnoLeaderboardResponse{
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

// GET /api/minigames/uno/history
func getUnoHistory(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:uno:history", 120, time.Minute) {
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
		apperr.WriteExpressJSON(w, http.StatusOK, unoHistoryResponse{Matches: []mgmodel.UnoMatchHistoryItem{}, Total: 0})
		return
	}

	mgr := unoManagerForState(st)
	if st == nil || st.DB == nil {
		key := ident.PlayerType + ":" + ident.PlayerID.String()
		mgr.memMu.RLock()
		all := mgr.memHistory[key]
		mgr.memMu.RUnlock()
		slice, total := paginateSlice(all, limit, offset)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, unoHistoryResponse{Matches: slice, Total: total})
		return
	}

	matches, total, qErr := mgmodel.QueryUnoMatchHistory(r.Context(), st.DB, ident.PlayerType, ident.PlayerID, limit, offset)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, unoHistoryResponse{
		Matches: matches,
		Total:   total,
	})
}
