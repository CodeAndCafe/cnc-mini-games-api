package minigame

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
)

const (
	DefaultArcadeLeaderboardSize = 25
	MaxArcadeLeaderboardSize     = 100
	MaxArcadeSearchRunes         = 40
	DefaultArcadeInitialELO      = 1200
)

// AllArcadeGames defines the canonical ordering of all 12 supported mini-games.
var AllArcadeGames = []string{
	"monopoly", "gunny", "uno", "kittens", "bomber", "ludo", "baucua", "skygarden",
	"chess", "xiangqi", "domino", "go",
}

// PublicArcadeGames lists traditional public-domain games accessible without login.
var PublicArcadeGames = []string{
	"ludo", "chess", "xiangqi", "domino", "go",
}

// IsAuthRequiredArcadeGame reports whether a mini-game must be hidden behind login.
func IsAuthRequiredArcadeGame(game string) bool {
	switch strings.ToLower(strings.TrimSpace(game)) {
	case "monopoly", "gunny", "uno", "kittens", "bomber", "baucua", "skygarden":
		return true
	default:
		return false
	}
}

// FilterPublicArcadeRows keeps only rows belonging to public (non-auth-gated) games.
func FilterPublicArcadeRows(rows []ArcadeGameRow) []ArcadeGameRow {
	out := make([]ArcadeGameRow, 0, len(rows))
	for _, r := range rows {
		if !IsAuthRequiredArcadeGame(r.Game) {
			out = append(out, r)
		}
	}
	return out
}

// ArcadeGameRow carries one player's single-game aggregate snapshot from DB or in-memory stores.
type ArcadeGameRow struct {
	Game          string
	PlayerType    string
	PlayerID      string
	DisplayName   string
	Username      string
	AvatarURL     string
	AvatarSeed    string
	Elo           int
	PeakElo       int
	Matches       int
	Wins          int
	Losses        int
	BestStreak    int
	TieBreakScore int
	LastPlayedAt  time.Time
}

// ArcadeGameSnapshot is one per-game breakdown item inside ArcadeLeaderboardEntry.Games.
type ArcadeGameSnapshot struct {
	Game     string   `json:"game"`
	Elo      int      `json:"elo"`
	PeakElo  int      `json:"peakElo"`
	Matches  int      `json:"matches"`
	Wins     int      `json:"wins"`
	WinRate  float64  `json:"winRate"`
	RankTier RankTier `json:"rankTier"`
}

// ArcadeLeaderboardEntry is one ranked row returned by GET /api/minigames/leaderboard.
type ArcadeLeaderboardEntry struct {
	Rank             int                           `json:"rank"`
	PlayerType       string                        `json:"playerType"` // "user" | "guest"
	PlayerID         string                        `json:"playerId"`
	DisplayName      string                        `json:"displayName"`
	Username         *string                       `json:"username"`
	AvatarURL        *string                       `json:"avatarUrl"`
	AvatarSeed       *string                       `json:"avatarSeed"`
	ArcadePower      int                           `json:"arcadePower"`
	AvgElo           int                           `json:"avgElo"`
	BestElo          int                           `json:"bestElo"`
	PeakElo          int                           `json:"peakElo"`
	TotalMatches     int                           `json:"totalMatches"`
	TotalWins        int                           `json:"totalWins"`
	TotalLosses      int                           `json:"totalLosses"`
	WinRate          float64                       `json:"winRate"`
	GamesPlayedCount int                           `json:"gamesPlayedCount"`
	BestGame         string                        `json:"bestGame"`
	RankTier         RankTier                      `json:"rankTier"`
	Games            map[string]ArcadeGameSnapshot `json:"games"`
	LastPlayedAt     *string                       `json:"lastPlayedAt"`
}

// ArcadeLeaderboardQuery encapsulates validated filter, sort, game, search, and pagination params.
type ArcadeLeaderboardQuery struct {
	Filter string // "all" | "member" | "guest" (accepts "registered" alias)
	Sort   string // "arcade_power" | "avg_elo" | "total_wins" | "total_matches" | "games_played"
	Game   string // "all" | "monopoly" | "gunny" | "uno" | "kittens" | "bomber" | "ludo"
	Search string
	Limit  int
	Offset int
}

// Normalize clamps and validates ArcadeLeaderboardQuery fields to safe allow-listed values.
func (q ArcadeLeaderboardQuery) Normalize() ArcadeLeaderboardQuery {
	switch strings.ToLower(strings.TrimSpace(q.Filter)) {
	case "member", "members", "registered", "user", "users":
		q.Filter = "member"
	case "guest", "guests":
		q.Filter = "guest"
	default:
		q.Filter = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Sort)) {
	case "avg_elo", "elo":
		q.Sort = "avg_elo"
	case "total_wins", "wins":
		q.Sort = "total_wins"
	case "total_matches", "matches":
		q.Sort = "total_matches"
	case "games_played", "games":
		q.Sort = "games_played"
	default:
		q.Sort = "arcade_power"
	}
	switch strings.ToLower(strings.TrimSpace(q.Game)) {
	case "monopoly", "gunny", "uno", "kittens", "bomber", "ludo", "baucua", "skygarden", "chess", "xiangqi", "domino", "go":
		q.Game = strings.ToLower(strings.TrimSpace(q.Game))
	default:
		q.Game = "all"
	}
	q.Search = strings.TrimSpace(q.Search)
	if runes := []rune(q.Search); len(runes) > MaxArcadeSearchRunes {
		q.Search = string(runes[:MaxArcadeSearchRunes])
	}
	if q.Limit <= 0 {
		q.Limit = DefaultArcadeLeaderboardSize
	}
	if q.Limit > MaxArcadeLeaderboardSize {
		q.Limit = MaxArcadeLeaderboardSize
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return q
}

// CacheSignature returns a deterministic key string for Valkey caching.
func (q ArcadeLeaderboardQuery) CacheSignature() string {
	return fmt.Sprintf("%s|%s|%s|%s|%d|%d", q.Filter, q.Sort, q.Game, strings.ToLower(q.Search), q.Limit, q.Offset)
}

// ArcadeLeaderboardPage is the cacheable shared page of global Arcade entries.
type ArcadeLeaderboardPage struct {
	Entries []ArcadeLeaderboardEntry `json:"entries"`
	Total   int                      `json:"total"`
	Filter  string                   `json:"filter"`
	Sort    string                   `json:"sort"`
	Game    string                   `json:"game"`
	Search  string                   `json:"search"`
	Limit   int                      `json:"limit"`
	Offset  int                      `json:"offset"`
}

// ArcadeLeaderboardResponse is the full JSON envelope returned by GET /api/minigames/leaderboard.
type ArcadeLeaderboardResponse struct {
	Entries []ArcadeLeaderboardEntry `json:"entries"`
	MyEntry *ArcadeLeaderboardEntry  `json:"myEntry"`
	Total   int                      `json:"total"`
	Filter  string                   `json:"filter"`
	Sort    string                   `json:"sort"`
	Game    string                   `json:"game"`
	Search  string                   `json:"search"`
	Limit   int                      `json:"limit"`
	Offset  int                      `json:"offset"`
}

// ProfileGameRankSummary captures one game's rank, rating, and stats inside GET /api/minigames/profile/ranks.
type ProfileGameRankSummary struct {
	Game         string   `json:"game"`
	Ranked       bool     `json:"ranked"`
	Rank         int      `json:"rank"`
	TotalPlayers int      `json:"totalPlayers"`
	Elo          int      `json:"elo"`
	PeakElo      int      `json:"peakElo"`
	Matches      int      `json:"matches"`
	Wins         int      `json:"wins"`
	Losses       int      `json:"losses"`
	WinRate      float64  `json:"winRate"`
	BestStreak   int      `json:"bestStreak"`
	RankTier     RankTier `json:"rankTier"`
}

// ProfileRanksResponse is returned by GET /api/minigames/profile/ranks.
type ProfileRanksResponse struct {
	Overall            *ArcadeLeaderboardEntry           `json:"overall"`
	TotalArcadePlayers int                               `json:"totalArcadePlayers"`
	Games              map[string]ProfileGameRankSummary `json:"games"`
}

// ComputeArcadePower computes the locked deterministic cross-game Arcade Power formula:
//
//	avgElo = round(sum(gameElo) / K)
//	bestElo = max(gameElo)
//	arcadePower = round(avgElo * 0.65 + bestElo * 0.35) + (K - 1) * 45 + min(150, totalWins * 2)
func ComputeArcadePower(avgElo, bestElo, gamesPlayedCount, totalWins int) int {
	if gamesPlayedCount <= 0 {
		return DefaultArcadeInitialELO
	}
	basePower := int(math.Round(float64(avgElo)*0.65 + float64(bestElo)*0.35))
	diversityBonus := (gamesPlayedCount - 1) * 45
	winBonus := totalWins * 2
	if winBonus > 150 {
		winBonus = 150
	}
	if winBonus < 0 {
		winBonus = 0
	}
	return basePower + diversityBonus + winBonus
}

func gameOrderIndex(game string) int {
	for i, g := range AllArcadeGames {
		if g == game {
			return i
		}
	}
	return len(AllArcadeGames)
}

// AggregateArcadeLeaderboard deterministically builds the unified Hall of Fame leaderboard
// and optional viewer myEntry from raw per-game rows (100% shared between PostgreSQL and in-memory).
func AggregateArcadeLeaderboard(
	rows []ArcadeGameRow,
	rawParams ArcadeLeaderboardQuery,
	viewerType string,
	viewerID string,
) ArcadeLeaderboardResponse {
	params := rawParams.Normalize()

	type playerAgg struct {
		playerType   string
		playerID     string
		displayName  string
		username     string
		avatarURL    string
		avatarSeed   string
		lastPlayedAt time.Time
		games        map[string]ArcadeGameRow
	}

	byPlayer := make(map[string]*playerAgg)
	for _, r := range rows {
		if r.Matches <= 0 || r.PlayerID == "" || (r.PlayerType != "user" && r.PlayerType != "guest") {
			continue
		}
		if params.Filter == "member" && r.PlayerType != "user" {
			continue
		}
		if params.Filter == "guest" && r.PlayerType != "guest" {
			continue
		}
		key := r.PlayerType + ":" + r.PlayerID
		agg, ok := byPlayer[key]
		if !ok {
			agg = &playerAgg{
				playerType:   r.PlayerType,
				playerID:     r.PlayerID,
				displayName:  r.DisplayName,
				username:     r.Username,
				avatarURL:    r.AvatarURL,
				avatarSeed:   r.AvatarSeed,
				lastPlayedAt: r.LastPlayedAt,
				games:        make(map[string]ArcadeGameRow, 8),
			}
			byPlayer[key] = agg
		} else {
			if r.LastPlayedAt.After(agg.lastPlayedAt) {
				agg.lastPlayedAt = r.LastPlayedAt
				if r.DisplayName != "" {
					agg.displayName = r.DisplayName
				}
			}
			if agg.username == "" && r.Username != "" {
				agg.username = r.Username
			} else if r.Username != "" && !r.LastPlayedAt.Before(agg.lastPlayedAt) {
				agg.username = r.Username
			}
			if agg.avatarURL == "" && r.AvatarURL != "" {
				agg.avatarURL = r.AvatarURL
			} else if r.AvatarURL != "" && !r.LastPlayedAt.Before(agg.lastPlayedAt) {
				agg.avatarURL = r.AvatarURL
			}
			if agg.avatarSeed == "" && r.AvatarSeed != "" {
				agg.avatarSeed = r.AvatarSeed
			}
		}
		agg.games[r.Game] = r
	}

	allEntries := make([]ArcadeLeaderboardEntry, 0, len(byPlayer))
	for _, agg := range byPlayer {
		if params.Game != "all" {
			if _, played := agg.games[params.Game]; !played {
				continue
			}
		}
		k := len(agg.games)
		if k == 0 {
			continue
		}

		sumElo := 0
		bestElo := 0
		peakElo := 0
		totalMatches := 0
		totalWins := 0
		totalLosses := 0
		bestGame := ""
		bestGameElo := -1
		bestGameWins := -1
		gameMap := make(map[string]ArcadeGameSnapshot, k)

		for _, gName := range AllArcadeGames {
			gr, ok := agg.games[gName]
			if !ok {
				continue
			}
			gPeak := gr.PeakElo
			if gPeak < gr.Elo {
				gPeak = gr.Elo
			}
			sumElo += gr.Elo
			if gr.Elo > bestElo {
				bestElo = gr.Elo
			}
			if gPeak > peakElo {
				peakElo = gPeak
			}
			totalMatches += gr.Matches
			totalWins += gr.Wins
			gLosses := gr.Losses
			if gLosses < 0 {
				gLosses = 0
			}
			totalLosses += gLosses

			if gr.Elo > bestGameElo ||
				(gr.Elo == bestGameElo && gr.Wins > bestGameWins) ||
				(gr.Elo == bestGameElo && gr.Wins == bestGameWins && gameOrderIndex(gName) < gameOrderIndex(bestGame)) {
				bestGame = gName
				bestGameElo = gr.Elo
				bestGameWins = gr.Wins
			}

			gameMap[gName] = ArcadeGameSnapshot{
				Game:     gName,
				Elo:      gr.Elo,
				PeakElo:  gPeak,
				Matches:  gr.Matches,
				Wins:     gr.Wins,
				WinRate:  computeWinRate(gr.Wins, gr.Matches),
				RankTier: ComputeRankTier(gr.Elo),
			}
		}

		avgElo := int(math.Round(float64(sumElo) / float64(k)))
		arcadePower := ComputeArcadePower(avgElo, bestElo, k, totalWins)

		entry := ArcadeLeaderboardEntry{
			PlayerType:       agg.playerType,
			PlayerID:         agg.playerID,
			DisplayName:      agg.displayName,
			ArcadePower:      arcadePower,
			AvgElo:           avgElo,
			BestElo:          bestElo,
			PeakElo:          peakElo,
			TotalMatches:     totalMatches,
			TotalWins:        totalWins,
			TotalLosses:      totalLosses,
			WinRate:          computeWinRate(totalWins, totalMatches),
			GamesPlayedCount: k,
			BestGame:         bestGame,
			RankTier:         ComputeRankTier(arcadePower),
			Games:            gameMap,
		}
		if agg.username != "" {
			u := agg.username
			entry.Username = &u
		}
		if agg.avatarURL != "" {
			a := agg.avatarURL
			entry.AvatarURL = &a
		}
		if agg.avatarSeed != "" {
			s := agg.avatarSeed
			entry.AvatarSeed = &s
		}
		if !agg.lastPlayedAt.IsZero() {
			ts := base.FormatJSISO(agg.lastPlayedAt.UTC())
			entry.LastPlayedAt = &ts
		}
		allEntries = append(allEntries, entry)
	}

	sort.Slice(allEntries, func(i, j int) bool {
		a, b := allEntries[i], allEntries[j]
		switch params.Sort {
		case "avg_elo":
			if a.AvgElo != b.AvgElo {
				return a.AvgElo > b.AvgElo
			}
			if a.ArcadePower != b.ArcadePower {
				return a.ArcadePower > b.ArcadePower
			}
		case "total_wins":
			if a.TotalWins != b.TotalWins {
				return a.TotalWins > b.TotalWins
			}
			if a.ArcadePower != b.ArcadePower {
				return a.ArcadePower > b.ArcadePower
			}
		case "total_matches":
			if a.TotalMatches != b.TotalMatches {
				return a.TotalMatches > b.TotalMatches
			}
			if a.ArcadePower != b.ArcadePower {
				return a.ArcadePower > b.ArcadePower
			}
		case "games_played":
			if a.GamesPlayedCount != b.GamesPlayedCount {
				return a.GamesPlayedCount > b.GamesPlayedCount
			}
			if a.ArcadePower != b.ArcadePower {
				return a.ArcadePower > b.ArcadePower
			}
		default:
			if a.ArcadePower != b.ArcadePower {
				return a.ArcadePower > b.ArcadePower
			}
			if a.AvgElo != b.AvgElo {
				return a.AvgElo > b.AvgElo
			}
		}
		if a.TotalWins != b.TotalWins {
			return a.TotalWins > b.TotalWins
		}
		return a.PlayerID < b.PlayerID
	})

	// Assign true global ranks unscoped by search text, capture myEntry, then filter by search.
	var myEntry *ArcadeLeaderboardEntry
	searchLower := strings.ToLower(params.Search)
	filtered := make([]ArcadeLeaderboardEntry, 0, len(allEntries))
	for i := range allEntries {
		allEntries[i].Rank = i + 1
		if viewerID != "" && allEntries[i].PlayerType == viewerType && allEntries[i].PlayerID == viewerID {
			cp := allEntries[i]
			myEntry = &cp
		}
		if searchLower != "" {
			nameMatch := strings.Contains(strings.ToLower(allEntries[i].DisplayName), searchLower)
			userMatch := allEntries[i].Username != nil && strings.Contains(strings.ToLower(*allEntries[i].Username), searchLower)
			if !nameMatch && !userMatch {
				continue
			}
		}
		filtered = append(filtered, allEntries[i])
	}

	total := len(filtered)
	start := params.Offset
	if start > total {
		start = total
	}
	end := start + params.Limit
	if end > total {
		end = total
	}
	entries := make([]ArcadeLeaderboardEntry, end-start)
	copy(entries, filtered[start:end])

	return ArcadeLeaderboardResponse{
		Entries: entries,
		MyEntry: myEntry,
		Total:   total,
		Filter:  params.Filter,
		Sort:    params.Sort,
		Game:    params.Game,
		Search:  params.Search,
		Limit:   params.Limit,
		Offset:  params.Offset,
	}
}

// BuildProfileRanks constructs GET /api/minigames/profile/ranks from raw per-game rows
// (100% shared between PostgreSQL and in-memory fallback).
func BuildProfileRanks(rows []ArcadeGameRow, viewerType, viewerID string) ProfileRanksResponse {
	return BuildProfileRanksScoped(rows, viewerType, viewerID, true)
}

// BuildProfileRanksScoped builds profile ranks for all 12 games (member) or only the 5 public games (guest/anonymous).
func BuildProfileRanksScoped(rows []ArcadeGameRow, viewerType, viewerID string, includeRestricted bool) ProfileRanksResponse {
	scopedRows := rows
	gameList := AllArcadeGames
	if !includeRestricted {
		scopedRows = FilterPublicArcadeRows(rows)
		gameList = PublicArcadeGames
	}
	overallResp := AggregateArcadeLeaderboard(
		scopedRows,
		ArcadeLeaderboardQuery{Filter: "all", Sort: "arcade_power", Game: "all", Limit: 1, Offset: 0},
		viewerType,
		viewerID,
	)

	byGame := make(map[string][]ArcadeGameRow, len(gameList))
	for _, g := range gameList {
		byGame[g] = []ArcadeGameRow{}
	}
	for _, r := range scopedRows {
		if r.Matches <= 0 || r.PlayerID == "" {
			continue
		}
		if _, known := byGame[r.Game]; known {
			byGame[r.Game] = append(byGame[r.Game], r)
		}
	}

	gameSummaries := make(map[string]ProfileGameRankSummary, len(gameList))
	for _, g := range gameList {
		list := byGame[g]
		sort.Slice(list, func(i, j int) bool {
			a, b := list[i], list[j]
			if a.Elo != b.Elo {
				return a.Elo > b.Elo
			}
			if a.TieBreakScore != b.TieBreakScore {
				return a.TieBreakScore > b.TieBreakScore
			}
			return a.PlayerID < b.PlayerID
		})

		summary := ProfileGameRankSummary{
			Game:         g,
			Ranked:       false,
			Rank:         0,
			TotalPlayers: len(list),
			Elo:          DefaultArcadeInitialELO,
			PeakElo:      DefaultArcadeInitialELO,
			Matches:      0,
			Wins:         0,
			Losses:       0,
			WinRate:      0,
			BestStreak:   0,
			RankTier:     ComputeRankTier(DefaultArcadeInitialELO),
		}
		if viewerID != "" {
			for idx, r := range list {
				if r.PlayerType == viewerType && r.PlayerID == viewerID {
					peak := r.PeakElo
					if peak < r.Elo {
						peak = r.Elo
					}
					summary = ProfileGameRankSummary{
						Game:         g,
						Ranked:       true,
						Rank:         idx + 1,
						TotalPlayers: len(list),
						Elo:          r.Elo,
						PeakElo:      peak,
						Matches:      r.Matches,
						Wins:         r.Wins,
						Losses:       r.Losses,
						WinRate:      computeWinRate(r.Wins, r.Matches),
						BestStreak:   r.BestStreak,
						RankTier:     ComputeRankTier(r.Elo),
					}
					break
				}
			}
		}
		gameSummaries[g] = summary
	}

	return ProfileRanksResponse{
		Overall:            overallResp.MyEntry,
		TotalArcadePlayers: overallResp.Total,
		Games:              gameSummaries,
	}
}

// FetchAllArcadeGameRows loads all played leaderboard rows across all 6 mini-game tables in one SQL UNION ALL.
func FetchAllArcadeGameRows(ctx context.Context, q base.DBTX, filter string) ([]ArcadeGameRow, *apperr.AppError) {
	if q == nil {
		return []ArcadeGameRow{}, nil
	}

	typeFilter := ""
	switch filter {
	case "member":
		typeFilter = " AND player_type = 'user'"
	case "guest":
		typeFilter = " AND player_type = 'guest'"
	}

	sql := fmt.Sprintf(`
		SELECT 'monopoly' AS game, player_type, player_id, display_name, username, avatar_url, avatar_seed,
		       elo, GREATEST(peak_elo, elo), games_played, wins, losses, best_streak, best_score, last_played_at
		FROM minigame_monopoly_leaderboard
		WHERE games_played > 0%s
		UNION ALL
		SELECT 'gunny' AS game, player_type, player_id, display_name, username, avatar_url, avatar_seed,
		       elo_rating, GREATEST(peak_elo, elo_rating), games_played, wins, losses, best_streak, best_score, last_played_at
		FROM minigame_gunny_leaderboard
		WHERE games_played > 0%s
		UNION ALL
		SELECT 'uno' AS game, player_type, player_id, display_name, username, avatar_url, avatar_seed,
		       elo_rating, GREATEST(peak_elo, elo_rating), matches_played, wins, losses, best_streak, best_round_score, last_played_at
		FROM minigame_uno_leaderboard
		WHERE matches_played > 0%s
		UNION ALL
		SELECT 'kittens' AS game, player_type, player_id, display_name, username, avatar_url, avatar_seed,
		       elo_rating, GREATEST(peak_elo, elo_rating), matches_played, wins, losses, best_streak, wins, last_played_at
		FROM minigame_kittens_leaderboard
		WHERE matches_played > 0%s
		UNION ALL
		SELECT 'bomber' AS game, player_type, player_id, display_name, username, avatar_url, avatar_seed,
		       elo_rating, GREATEST(peak_elo, elo_rating), matches_played, wins, losses, best_streak, wins, last_played_at
		FROM minigame_bomber_leaderboard
		WHERE matches_played > 0%s
		UNION ALL
		SELECT 'ludo' AS game, player_type, player_id, display_name, username, avatar_url, avatar_seed,
		       elo_rating, GREATEST(peak_elo, elo_rating), matches_played, wins, losses, best_streak, wins, last_played_at
		FROM minigame_ludo_leaderboard
		WHERE matches_played > 0%s
		UNION ALL
		SELECT 'baucua' AS game, player_type, player_id, display_name, username, avatar_url, avatar_seed,
		       elo_rating, GREATEST(peak_elo, elo_rating), games_played, wins, losses, best_streak, best_coins, last_played_at
		FROM minigame_baucua_leaderboard
		WHERE games_played > 0%s
		UNION ALL
		SELECT 'skygarden' AS game, player_type, player_id, display_name, username, avatar_url, avatar_seed,
		       elo_rating, GREATEST(peak_elo, elo_rating), games_played, wins, losses, best_streak, best_prosperity, last_played_at
		FROM minigame_skygarden_leaderboard
		WHERE games_played > 0%s
		UNION ALL
		SELECT game_type AS game, player_type, player_id, display_name, username, avatar_url, avatar_seed,
		       elo_rating, GREATEST(peak_elo, elo_rating), games_played, wins, losses, best_streak, best_score, last_played_at
		FROM minigame_board_stats
		WHERE games_played > 0%s`,
		typeFilter, typeFilter, typeFilter, typeFilter, typeFilter, typeFilter, typeFilter, typeFilter, typeFilter,
	)

	rows, err := q.Query(ctx, sql)
	if err != nil {
		return nil, apperr.FromError(err)
	}
	defer rows.Close()

	out := make([]ArcadeGameRow, 0, 64)
	for rows.Next() {
		var (
			r          ArcadeGameRow
			pid        uuid.UUID
			lastPlayed *time.Time
		)
		if scanErr := rows.Scan(
			&r.Game, &r.PlayerType, &pid, &r.DisplayName, &r.Username, &r.AvatarURL, &r.AvatarSeed,
			&r.Elo, &r.PeakElo, &r.Matches, &r.Wins, &r.Losses, &r.BestStreak, &r.TieBreakScore, &lastPlayed,
		); scanErr != nil {
			return nil, apperr.FromError(scanErr)
		}
		r.PlayerID = pid.String()
		if lastPlayed != nil {
			r.LastPlayedAt = lastPlayed.UTC()
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.FromError(err)
	}
	return out, nil
}

// QueryArcadeLeaderboard computes the global Arcade Hall of Fame response from PostgreSQL.
func QueryArcadeLeaderboard(
	ctx context.Context,
	q base.DBTX,
	rawParams ArcadeLeaderboardQuery,
	viewerType string,
	viewerID string,
) (ArcadeLeaderboardResponse, *apperr.AppError) {
	return QueryArcadeLeaderboardScoped(ctx, q, rawParams, viewerType, viewerID, true)
}

// QueryArcadeLeaderboardScoped computes the global Arcade Hall of Fame for members (all 12) or public callers (5 safe games).
func QueryArcadeLeaderboardScoped(
	ctx context.Context,
	q base.DBTX,
	rawParams ArcadeLeaderboardQuery,
	viewerType string,
	viewerID string,
	includeRestricted bool,
) (ArcadeLeaderboardResponse, *apperr.AppError) {
	params := rawParams.Normalize()
	rows, appErr := FetchAllArcadeGameRows(ctx, q, params.Filter)
	if appErr != nil {
		return ArcadeLeaderboardResponse{}, appErr
	}
	if !includeRestricted {
		rows = FilterPublicArcadeRows(rows)
	}
	return AggregateArcadeLeaderboard(rows, params, viewerType, viewerID), nil
}

// QueryProfileRanks loads the viewer's overall Arcade standing and all per-game rank summaries from PostgreSQL.
func QueryProfileRanks(
	ctx context.Context,
	q base.DBTX,
	viewerType string,
	viewerID string,
) (ProfileRanksResponse, *apperr.AppError) {
	return QueryProfileRanksScoped(ctx, q, viewerType, viewerID, true)
}

// QueryProfileRanksScoped loads profile ranks for members (all 12) or public callers (5 safe games).
func QueryProfileRanksScoped(
	ctx context.Context,
	q base.DBTX,
	viewerType string,
	viewerID string,
	includeRestricted bool,
) (ProfileRanksResponse, *apperr.AppError) {
	rows, appErr := FetchAllArcadeGameRows(ctx, q, "all")
	if appErr != nil {
		return ProfileRanksResponse{}, appErr
	}
	return BuildProfileRanksScoped(rows, viewerType, viewerID, includeRestricted), nil
}
