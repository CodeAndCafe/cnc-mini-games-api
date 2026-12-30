package minigame

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
)

func monopolyModeExistsClause(mode string) string {
	switch mode {
	case "solo_ai":
		return `EXISTS (
			SELECT 1
			FROM minigame_monopoly_match_players mp
			JOIN minigame_monopoly_matches m ON m.id = mp.match_id
			WHERE mp.player_type = minigame_monopoly_leaderboard.player_type
			  AND mp.player_id = minigame_monopoly_leaderboard.player_id
			  AND m.mode = 'solo_ai'
		)`
	case "online_pvp":
		return `EXISTS (
			SELECT 1
			FROM minigame_monopoly_match_players mp
			JOIN minigame_monopoly_matches m ON m.id = mp.match_id
			WHERE mp.player_type = minigame_monopoly_leaderboard.player_type
			  AND mp.player_id = minigame_monopoly_leaderboard.player_id
			  AND m.mode IN ('online', 'online_pvp')
		)`
	case "online_mixed":
		return `EXISTS (
			SELECT 1
			FROM minigame_monopoly_match_players mp
			JOIN minigame_monopoly_matches m ON m.id = mp.match_id
			WHERE mp.player_type = minigame_monopoly_leaderboard.player_type
			  AND mp.player_id = minigame_monopoly_leaderboard.player_id
			  AND m.mode = 'online_mixed'
		)`
	default:
		return ""
	}
}

func leaderboardColumnsAndOrder(params LeaderboardQuery, argStart int) (selectCols, whereClause, orderClause string, args []any) {
	whereParts := []string{}
	eloCol, scoreCol, winsCol, nwCol, gamesCol := "elo", "best_score", "wins", "peak_net_worth", "games_played"
	lossesExpr := "losses"
	if params.RuleMode == "official" {
		whereParts = append(whereParts, "official_games_played > 0")
		eloCol, scoreCol, winsCol, nwCol, gamesCol = "official_elo", "official_best_score", "official_wins", "official_peak_net_worth", "official_games_played"
		lossesExpr = "GREATEST(0, official_games_played - official_wins)"
	} else {
		whereParts = append(whereParts, "games_played > 0")
	}
	switch params.Filter {
	case "registered":
		whereParts = append(whereParts, "player_type = 'user'")
	case "guest":
		whereParts = append(whereParts, "player_type = 'guest'")
	}
	if modeCond := monopolyModeExistsClause(params.Mode); modeCond != "" {
		whereParts = append(whereParts, modeCond)
	}
	if params.Search != "" {
		ph := fmt.Sprintf("$%d", argStart)
		whereParts = append(whereParts, fmt.Sprintf("(display_name ILIKE %s ESCAPE '\\' OR username ILIKE %s ESCAPE '\\')", ph, ph))
		args = append(args, escapeLikePattern(params.Search))
	}
	whereClause = strings.Join(whereParts, " AND ")

	selectCols = fmt.Sprintf(
		`player_type, player_id, display_name, username, avatar_url, avatar_seed,
		 %s, GREATEST(peak_elo, %s), %s, total_score, %s, official_games_played,
		 %s, %s, %s, bankruptcies_inflicted, best_turn_win, current_streak, best_streak, last_played_at`,
		eloCol, eloCol, scoreCol, gamesCol, winsCol, lossesExpr, nwCol,
	)

	switch params.Sort {
	case "best_score":
		orderClause = fmt.Sprintf("%s DESC, %s DESC, player_id ASC", scoreCol, eloCol)
	case "wins":
		orderClause = fmt.Sprintf("%s DESC, %s DESC, player_id ASC", winsCol, eloCol)
	case "peak_net_worth":
		orderClause = fmt.Sprintf("%s DESC, %s DESC, player_id ASC", nwCol, eloCol)
	case "best_streak":
		orderClause = fmt.Sprintf("best_streak DESC, %s DESC, player_id ASC", eloCol)
	default:
		orderClause = fmt.Sprintf("%s DESC, %s DESC, player_id ASC", eloCol, scoreCol)
	}
	return selectCols, whereClause, orderClause, args
}

func scanLeaderboardRow(row pgx.Row, rank int) (LeaderboardEntry, error) {
	var (
		e          LeaderboardEntry
		pid        uuid.UUID
		username   string
		avatarURL  string
		avatarSeed string
		lastPlayed *time.Time
	)
	err := row.Scan(
		&e.PlayerType, &pid, &e.DisplayName, &username, &avatarURL, &avatarSeed,
		&e.ELO, &e.PeakElo, &e.BestScore, &e.TotalScore, &e.GamesPlayed, &e.OfficialGamesPlayed,
		&e.Wins, &e.Losses, &e.PeakNetWorth, &e.BankruptciesInflicted, &e.BestTurnWin,
		&e.CurrentStreak, &e.BestStreak, &lastPlayed,
	)
	if err != nil {
		return LeaderboardEntry{}, err
	}
	e.Rank = rank
	e.PlayerID = pid.String()
	if username != "" {
		u := username
		e.Username = &u
	}
	if avatarURL != "" {
		a := avatarURL
		e.AvatarURL = &a
	}
	if avatarSeed != "" {
		s := avatarSeed
		e.AvatarSeed = &s
	}
	if lastPlayed != nil {
		formatted := base.FormatJSISO(lastPlayed.UTC())
		e.LastPlayedAt = &formatted
	}
	e.WinRate = computeWinRate(e.Wins, e.GamesPlayed)
	e.RankTier = ComputeRankTier(e.ELO)
	return e, nil
}

// QueryLeaderboard returns a paginated, filtered, mode-scoped, searchable Monopoly leaderboard page.
func QueryLeaderboard(ctx context.Context, q base.DBTX, rawParams LeaderboardQuery) (LeaderboardPage, *apperr.AppError) {
	params := rawParams.Normalize()
	page := LeaderboardPage{
		Entries:  []LeaderboardEntry{},
		Limit:    params.Limit,
		Offset:   params.Offset,
		Filter:   params.Filter,
		RuleMode: params.RuleMode,
		Mode:     params.Mode,
		Sort:     params.Sort,
		Search:   params.Search,
	}
	if q == nil {
		return page, nil
	}

	_, whereCount, _, countArgs := leaderboardColumnsAndOrder(params, 1)
	if err := q.QueryRow(
		ctx,
		"SELECT COUNT(*) FROM minigame_monopoly_leaderboard WHERE "+whereCount,
		countArgs...,
	).Scan(&page.Total); err != nil {
		return page, apperr.FromError(err)
	}
	if page.Total == 0 {
		return page, nil
	}

	selectCols, whereList, orderClause, filterArgs := leaderboardColumnsAndOrder(params, 3)
	queryArgs := append([]any{params.Limit, params.Offset}, filterArgs...)
	sql := fmt.Sprintf(
		`SELECT %s
		 FROM minigame_monopoly_leaderboard
		 WHERE %s
		 ORDER BY %s
		 LIMIT $1 OFFSET $2`,
		selectCols, whereList, orderClause,
	)
	rows, err := q.Query(ctx, sql, queryArgs...)
	if err != nil {
		return page, apperr.FromError(err)
	}
	defer rows.Close()

	idx := 0
	for rows.Next() {
		entry, scanErr := scanLeaderboardRow(rows, params.Offset+idx+1)
		if scanErr != nil {
			return page, apperr.FromError(scanErr)
		}
		page.Entries = append(page.Entries, entry)
		idx++
	}
	if err := rows.Err(); err != nil {
		return page, apperr.FromError(err)
	}
	return page, nil
}

// QueryMyLeaderboardEntry fetches the viewer's own Monopoly leaderboard entry and exact rank
// unscoped by search text under params.
func QueryMyLeaderboardEntry(
	ctx context.Context,
	q base.DBTX,
	rawParams LeaderboardQuery,
	playerType string,
	playerID uuid.UUID,
) (*LeaderboardEntry, *apperr.AppError) {
	if q == nil || playerID == uuid.Nil || (playerType != "user" && playerType != "guest") {
		return nil, nil
	}
	params := rawParams.Normalize()
	if params.Filter == "registered" && playerType != "user" {
		return nil, nil
	}
	if params.Filter == "guest" && playerType != "guest" {
		return nil, nil
	}

	rankParams := params
	rankParams.Search = ""
	selectCols, whereClause, _, _ := leaderboardColumnsAndOrder(rankParams, 4)

	mySQL := fmt.Sprintf(
		`SELECT %s
		 FROM minigame_monopoly_leaderboard
		 WHERE player_type = $1 AND player_id = $2`,
		selectCols,
	)
	if modeCond := monopolyModeExistsClause(params.Mode); modeCond != "" {
		mySQL += " AND " + modeCond
	}
	row := q.QueryRow(ctx, mySQL, playerType, playerID)
	entry, err := scanLeaderboardRow(row, 1)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.FromError(err)
	}
	if entry.GamesPlayed <= 0 || (params.RuleMode == "official" && entry.OfficialGamesPlayed <= 0) {
		return nil, nil
	}

	eloCol, scoreCol, winsCol, nwCol := "elo", "best_score", "wins", "peak_net_worth"
	if params.RuleMode == "official" {
		eloCol, scoreCol, winsCol, nwCol = "official_elo", "official_best_score", "official_wins", "official_peak_net_worth"
	}
	var rankCond string
	var args []any
	switch params.Sort {
	case "best_score":
		rankCond = fmt.Sprintf("(%s > $1 OR (%s = $1 AND %s > $2) OR (%s = $1 AND %s = $2 AND player_id < $3))", scoreCol, scoreCol, eloCol, scoreCol, eloCol)
		args = []any{entry.BestScore, entry.ELO, playerID}
	case "wins":
		rankCond = fmt.Sprintf("(%s > $1 OR (%s = $1 AND %s > $2) OR (%s = $1 AND %s = $2 AND player_id < $3))", winsCol, winsCol, eloCol, winsCol, eloCol)
		args = []any{entry.Wins, entry.ELO, playerID}
	case "peak_net_worth":
		rankCond = fmt.Sprintf("(%s > $1 OR (%s = $1 AND %s > $2) OR (%s = $1 AND %s = $2 AND player_id < $3))", nwCol, nwCol, eloCol, nwCol, eloCol)
		args = []any{entry.PeakNetWorth, entry.ELO, playerID}
	case "best_streak":
		rankCond = fmt.Sprintf("(best_streak > $1 OR (best_streak = $1 AND %s > $2) OR (best_streak = $1 AND %s = $2 AND player_id < $3))", eloCol, eloCol)
		args = []any{entry.BestStreak, entry.ELO, playerID}
	default:
		rankCond = fmt.Sprintf("(%s > $1 OR (%s = $1 AND %s > $2) OR (%s = $1 AND %s = $2 AND player_id < $3))", eloCol, eloCol, scoreCol, eloCol, scoreCol)
		args = []any{entry.ELO, entry.BestScore, playerID}
	}

	var rank int
	rankSQL := fmt.Sprintf("SELECT 1 + COUNT(*) FROM minigame_monopoly_leaderboard WHERE %s AND %s", whereClause, rankCond)
	if rErr := q.QueryRow(ctx, rankSQL, args...).Scan(&rank); rErr == nil {
		entry.Rank = rank
	}
	return &entry, nil
}
