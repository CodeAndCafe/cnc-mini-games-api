package minigamehandler

import (
	"net/http"
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func derefOptString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func parseOptTimeISO(p *string) time.Time {
	if p == nil || strings.TrimSpace(*p) == "" {
		return time.Time{}
	}
	if ts, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*p)); err == nil {
		return ts.UTC()
	}
	if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(*p)); err == nil {
		return ts.UTC()
	}
	return time.Time{}
}

// collectMemArcadeGameRows snapshots played leaderboard rows across all 6 in-memory room managers
// when st.DB == nil (used in unit tests and DB-less dev runs).
func collectMemArcadeGameRows(st *state.AppState) []mgmodel.ArcadeGameRow {
	rows := make([]mgmodel.ArcadeGameRow, 0, 32)

	monopolyMgr := managerForState(st)
	monopolyMgr.memMu.RLock()
	for _, r := range monopolyMgr.memLB {
		e := r.entry
		if e.GamesPlayed <= 0 {
			continue
		}
		peak := e.PeakElo
		if peak < e.ELO {
			peak = e.ELO
		}
		losses := e.Losses
		if losses == 0 && e.GamesPlayed > e.Wins {
			losses = e.GamesPlayed - e.Wins
		}
		rows = append(rows, mgmodel.ArcadeGameRow{
			Game:          "monopoly",
			PlayerType:    e.PlayerType,
			PlayerID:      e.PlayerID,
			DisplayName:   e.DisplayName,
			Username:      derefOptString(e.Username),
			AvatarURL:     derefOptString(e.AvatarURL),
			AvatarSeed:    derefOptString(e.AvatarSeed),
			Elo:           e.ELO,
			PeakElo:       peak,
			Matches:       e.GamesPlayed,
			Wins:          e.Wins,
			Losses:        losses,
			BestStreak:    e.BestStreak,
			TieBreakScore: e.BestScore,
			LastPlayedAt:  parseOptTimeISO(e.LastPlayedAt),
		})
	}
	monopolyMgr.memMu.RUnlock()

	gunnyMgr := gunnyManagerForState(st)
	gunnyMgr.memMu.RLock()
	for _, r := range gunnyMgr.memLB {
		e := r.entry
		if e.GamesPlayed <= 0 {
			continue
		}
		peak := e.PeakElo
		if peak < e.EloRating {
			peak = e.EloRating
		}
		losses := e.Losses
		if losses == 0 && e.GamesPlayed > e.Wins {
			losses = e.GamesPlayed - e.Wins
		}
		rows = append(rows, mgmodel.ArcadeGameRow{
			Game:          "gunny",
			PlayerType:    e.PlayerType,
			PlayerID:      e.PlayerID,
			DisplayName:   e.DisplayName,
			Username:      derefOptString(e.Username),
			AvatarURL:     derefOptString(e.AvatarURL),
			AvatarSeed:    derefOptString(e.AvatarSeed),
			Elo:           e.EloRating,
			PeakElo:       peak,
			Matches:       e.GamesPlayed,
			Wins:          e.Wins,
			Losses:        losses,
			BestStreak:    e.BestStreak,
			TieBreakScore: e.BestScore,
			LastPlayedAt:  parseOptTimeISO(e.LastPlayedAt),
		})
	}
	gunnyMgr.memMu.RUnlock()

	unoMgr := unoManagerForState(st)
	unoMgr.memMu.RLock()
	for _, r := range unoMgr.memLB {
		e := r.entry
		if e.MatchesPlayed <= 0 {
			continue
		}
		rows = append(rows, mgmodel.ArcadeGameRow{
			Game:          "uno",
			PlayerType:    e.PlayerType,
			PlayerID:      e.PlayerID,
			DisplayName:   e.DisplayName,
			Username:      derefOptString(e.Username),
			AvatarURL:     derefOptString(e.AvatarURL),
			AvatarSeed:    derefOptString(e.AvatarSeed),
			Elo:           e.EloRating,
			PeakElo:       e.PeakElo,
			Matches:       e.MatchesPlayed,
			Wins:          e.Wins,
			Losses:        e.Losses,
			BestStreak:    e.BestStreak,
			TieBreakScore: e.BestRoundScore,
			LastPlayedAt:  parseOptTimeISO(e.LastPlayedAt),
		})
	}
	unoMgr.memMu.RUnlock()

	kittensMgr := kittensManagerForState(st)
	kittensMgr.memMu.RLock()
	for _, r := range kittensMgr.memLB {
		e := r.entry
		if e.MatchesPlayed <= 0 {
			continue
		}
		rows = append(rows, mgmodel.ArcadeGameRow{
			Game:          "kittens",
			PlayerType:    e.PlayerType,
			PlayerID:      e.PlayerID,
			DisplayName:   e.DisplayName,
			Username:      derefOptString(e.Username),
			AvatarURL:     derefOptString(e.AvatarURL),
			AvatarSeed:    derefOptString(e.AvatarSeed),
			Elo:           e.EloRating,
			PeakElo:       e.PeakElo,
			Matches:       e.MatchesPlayed,
			Wins:          e.Wins,
			Losses:        e.Losses,
			BestStreak:    e.BestStreak,
			TieBreakScore: e.Wins,
			LastPlayedAt:  parseOptTimeISO(e.LastPlayedAt),
		})
	}
	kittensMgr.memMu.RUnlock()

	bomberMgr := bomberManagerForState(st)
	bomberMgr.memMu.RLock()
	for _, r := range bomberMgr.memLB {
		e := r.entry
		if e.MatchesPlayed <= 0 {
			continue
		}
		rows = append(rows, mgmodel.ArcadeGameRow{
			Game:          "bomber",
			PlayerType:    e.PlayerType,
			PlayerID:      e.PlayerID,
			DisplayName:   e.DisplayName,
			Username:      derefOptString(e.Username),
			AvatarURL:     derefOptString(e.AvatarURL),
			AvatarSeed:    derefOptString(e.AvatarSeed),
			Elo:           e.EloRating,
			PeakElo:       e.PeakElo,
			Matches:       e.MatchesPlayed,
			Wins:          e.Wins,
			Losses:        e.Losses,
			BestStreak:    e.BestStreak,
			TieBreakScore: e.Wins,
			LastPlayedAt:  parseOptTimeISO(e.LastPlayedAt),
		})
	}
	bomberMgr.memMu.RUnlock()

	ludoMgr := ludoManagerForState(st)
	ludoMgr.memMu.RLock()
	for _, r := range ludoMgr.memLB {
		e := r.entry
		if e.MatchesPlayed <= 0 {
			continue
		}
		rows = append(rows, mgmodel.ArcadeGameRow{
			Game:          "ludo",
			PlayerType:    e.PlayerType,
			PlayerID:      e.PlayerID,
			DisplayName:   e.DisplayName,
			Username:      derefOptString(e.Username),
			AvatarURL:     derefOptString(e.AvatarURL),
			AvatarSeed:    derefOptString(e.AvatarSeed),
			Elo:           e.EloRating,
			PeakElo:       e.PeakElo,
			Matches:       e.MatchesPlayed,
			Wins:          e.Wins,
			Losses:        e.Losses,
			BestStreak:    e.BestStreak,
			TieBreakScore: e.Wins,
			LastPlayedAt:  parseOptTimeISO(e.LastPlayedAt),
		})
	}
	ludoMgr.memMu.RUnlock()

	bauCuaMgr := bauCuaManagerForState(st)
	bauCuaMgr.memMu.RLock()
	for _, r := range bauCuaMgr.memLB {
		e := r.entry
		if e.GamesPlayed <= 0 {
			continue
		}
		rows = append(rows, mgmodel.ArcadeGameRow{
			Game:          "baucua",
			PlayerType:    e.PlayerType,
			PlayerID:      e.PlayerID,
			DisplayName:   e.DisplayName,
			Username:      derefOptString(e.Username),
			AvatarURL:     derefOptString(e.AvatarURL),
			AvatarSeed:    derefOptString(e.AvatarSeed),
			Elo:           e.EloRating,
			PeakElo:       e.PeakElo,
			Matches:       e.GamesPlayed,
			Wins:          e.Wins,
			Losses:        e.Losses,
			BestStreak:    e.BestStreak,
			TieBreakScore: e.BestCoins,
			LastPlayedAt:  parseOptTimeISO(e.LastPlayedAt),
		})
	}
	bauCuaMgr.memMu.RUnlock()

	skyMgr := skyGardenManagerForState(st)
	skyMgr.memMu.RLock()
	for _, r := range skyMgr.memLB {
		e := r.entry
		if e.GamesPlayed <= 0 {
			continue
		}
		rows = append(rows, mgmodel.ArcadeGameRow{
			Game:          "skygarden",
			PlayerType:    e.PlayerType,
			PlayerID:      e.PlayerID,
			DisplayName:   e.DisplayName,
			Username:      derefOptString(e.Username),
			AvatarURL:     derefOptString(e.AvatarURL),
			AvatarSeed:    derefOptString(e.AvatarSeed),
			Elo:           e.EloRating,
			PeakElo:       e.PeakElo,
			Matches:       e.GamesPlayed,
			Wins:          e.Wins,
			Losses:        e.Losses,
			BestStreak:    e.BestStreak,
			TieBreakScore: e.BestProsperity,
			LastPlayedAt:  parseOptTimeISO(e.LastPlayedAt),
		})
	}
	skyMgr.memMu.RUnlock()

	rows = append(rows, collectMemBoardArcadeRows(st)...)

	return rows
}

func resolveGuestQueryParam(r *http.Request, st *state.AppState) (*CallerIdentity, *apperr.AppError) {
	rawGuest := strings.TrimSpace(r.URL.Query().Get("guestToken"))
	if rawGuest == "" {
		return nil, nil
	}
	guestID, ok := verifyGuestToken(st, rawGuest)
	if !ok {
		return nil, nil
	}
	mgr := managerForState(st)
	var doc *mgmodel.GuestProfileDoc
	if st != nil && st.DB != nil {
		loaded, appErr := mgmodel.FindGuestProfileByID(r.Context(), st.DB, guestID)
		if appErr != nil {
			return nil, appErr
		}
		doc = loaded
	} else {
		doc = mgr.getMemGuest(guestID)
	}
	if doc == nil {
		return nil, nil
	}
	if doc.ClaimedByUserID != nil {
		return nil, apperr.StatusMessage(http.StatusUnauthorized, "Phiên khách này đã được liên kết với tài khoản, vui lòng đăng nhập")
	}
	return &CallerIdentity{
		PlayerType:  "guest",
		PlayerID:    doc.ID,
		DisplayName: doc.DisplayName,
		AvatarSeed:  doc.AvatarSeed,
		GuestToken:  rawGuest,
	}, nil
}

// GET /api/minigames/leaderboard
func getArcadeLeaderboard(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:global:leaderboard", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	includeRestricted := isRegisteredMember(ident)
	params := mgmodel.ArcadeLeaderboardQuery{
		Filter: r.URL.Query().Get("filter"),
		Sort:   r.URL.Query().Get("sort"),
		Game:   r.URL.Query().Get("game"),
		Search: r.URL.Query().Get("search"),
		Limit:  parseIntQueryParam(r, "limit", mgmodel.DefaultArcadeLeaderboardSize),
		Offset: parseIntQueryParam(r, "offset", 0),
	}.Normalize()

	if !includeRestricted && isAuthRequiredGame(params.Game) {
		apperr.StatusMessage(http.StatusUnauthorized, memberOnlyGameErrorMsg).WriteResponse(w)
		return
	}

	viewerType := ""
	viewerID := ""
	if ident != nil {
		viewerType = ident.PlayerType
		viewerID = ident.PlayerID.String()
	}

	if st == nil || st.DB == nil {
		rows := collectMemArcadeGameRows(st)
		if !includeRestricted {
			rows = mgmodel.FilterPublicArcadeRows(rows)
		}
		resp := mgmodel.AggregateArcadeLeaderboard(rows, params, viewerType, viewerID)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, resp)
		return
	}

	ctx := r.Context()
	cacheKey := ""
	scopeTag := "public|"
	if includeRestricted {
		scopeTag = "member|"
	}
	if st.Redis != nil {
		ver := redisclient.GetVersion(ctx, st.Redis, redisclient.KeyMinigameGlobalLeaderboardVersion)
		cacheKey = redisclient.KeyMinigameGlobalLeaderboard(ver, scopeTag+params.CacheSignature())
		if cached, ok := redisclient.GetJSON[mgmodel.ArcadeLeaderboardPage](ctx, st.Redis, cacheKey); ok {
			var myEntry *mgmodel.ArcadeLeaderboardEntry
			if viewerID != "" {
				if params.Search == "" {
					for i := range cached.Entries {
						if cached.Entries[i].PlayerType == viewerType && cached.Entries[i].PlayerID == viewerID {
							cp := cached.Entries[i]
							myEntry = &cp
							break
						}
					}
				}
				if myEntry == nil {
					if full, qErr := mgmodel.QueryArcadeLeaderboardScoped(ctx, st.DB, params, viewerType, viewerID, includeRestricted); qErr == nil {
						myEntry = full.MyEntry
					}
				}
			}
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, mgmodel.ArcadeLeaderboardResponse{
				Entries: cached.Entries,
				MyEntry: myEntry,
				Total:   cached.Total,
				Filter:  cached.Filter,
				Sort:    cached.Sort,
				Game:    cached.Game,
				Search:  cached.Search,
				Limit:   cached.Limit,
				Offset:  cached.Offset,
			})
			return
		}
	}

	resp, qErr := mgmodel.QueryArcadeLeaderboardScoped(ctx, st.DB, params, viewerType, viewerID, includeRestricted)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}
	if st.Redis != nil && cacheKey != "" {
		page := mgmodel.ArcadeLeaderboardPage{
			Entries: resp.Entries,
			Total:   resp.Total,
			Filter:  resp.Filter,
			Sort:    resp.Sort,
			Game:    resp.Game,
			Search:  resp.Search,
			Limit:   resp.Limit,
			Offset:  resp.Offset,
		}
		redisclient.SetJSONExactAsync(st.Redis, cacheKey, page, redisclient.TTLMinigameLeaderboard)
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, resp)
}

// GET /api/minigames/profile/ranks
func getArcadeProfileRanks(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:profile:ranks", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	if ident == nil {
		ident, appErr = resolveGuestQueryParam(r, st)
		if appErr != nil {
			appErr.WriteResponse(w)
			return
		}
	}

	includeRestricted := isRegisteredMember(ident)
	viewerType := ""
	viewerID := ""
	if ident != nil {
		viewerType = ident.PlayerType
		viewerID = ident.PlayerID.String()
	}

	if st == nil || st.DB == nil {
		rows := collectMemArcadeGameRows(st)
		resp := mgmodel.BuildProfileRanksScoped(rows, viewerType, viewerID, includeRestricted)
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, resp)
		return
	}

	resp, qErr := mgmodel.QueryProfileRanksScoped(r.Context(), st.DB, viewerType, viewerID, includeRestricted)
	if qErr != nil {
		qErr.WriteResponse(w)
		return
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, resp)
}
