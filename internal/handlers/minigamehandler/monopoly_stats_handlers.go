package minigamehandler

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func parseIntQueryParam(r *http.Request, name string, fallback int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

// GET /api/minigames/monopoly/leaderboard
func getLeaderboard(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:leaderboard", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	params := mgmodel.LeaderboardQuery{
		Filter:   r.URL.Query().Get("filter"),
		RuleMode: r.URL.Query().Get("ruleMode"),
		Mode:     r.URL.Query().Get("mode"),
		Sort:     r.URL.Query().Get("sort"),
		Search:   r.URL.Query().Get("search"),
		Limit:    parseIntQueryParam(r, "limit", mgmodel.DefaultLeaderboardSize),
		Offset:   parseIntQueryParam(r, "offset", 0),
	}.Normalize()

	mgr := managerForState(st)
	if st == nil || st.DB == nil {
		resp := mgr.queryMemLeaderboard(params, ident)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, resp)
		return
	}

	ctx := r.Context()
	page, qErr := cachedLeaderboardPage(
		ctx, st,
		redisclient.KeyMinigameLeaderboardVersion,
		func(ver uint64) string { return redisclient.KeyMinigameLeaderboard(ver, params.CacheSignature()) },
		func() (mgmodel.LeaderboardPage, *apperr.AppError) {
			return mgmodel.QueryLeaderboard(ctx, st.DB, params)
		},
	)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}

	var myEntry *mgmodel.LeaderboardEntry
	if ident != nil {
		me, meErr := mgmodel.QueryMyLeaderboardEntry(ctx, st.DB, params, ident.PlayerType, ident.PlayerID)
		if meErr == nil {
			myEntry = me
		}
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, mgmodel.LeaderboardResponse{
		Entries:  page.Entries,
		Total:    page.Total,
		Limit:    page.Limit,
		Offset:   page.Offset,
		Filter:   page.Filter,
		RuleMode: page.RuleMode,
		Mode:     page.Mode,
		Sort:     page.Sort,
		Search:   page.Search,
		MyEntry:  myEntry,
	})
}

type historyResponse struct {
	Items []mgmodel.MatchHistoryItem `json:"items"`
	Total int                        `json:"total"`
}

// GET /api/minigames/monopoly/history
func getHistory(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:history", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	limit := parseIntQueryParam(r, "limit", 15)
	offset := parseIntQueryParam(r, "offset", 0)
	if ident == nil {
		apperr.WriteExpressJSON(w, http.StatusOK, historyResponse{Items: []mgmodel.MatchHistoryItem{}, Total: 0})
		return
	}

	mgr := managerForState(st)
	if st == nil || st.DB == nil {
		key := ident.PlayerType + ":" + ident.PlayerID.String()
		mgr.memMu.RLock()
		all := mgr.memHistory[key]
		mgr.memMu.RUnlock()
		slice, total := paginateSlice(all, limit, offset)
		apperr.WriteExpressJSON(w, http.StatusOK, historyResponse{Items: slice, Total: total})
		return
	}

	items, total, qErr := mgmodel.QueryMatchHistory(r.Context(), st.DB, ident.PlayerType, ident.PlayerID, limit, offset)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, historyResponse{
		Items: items,
		Total: total,
	})
}
