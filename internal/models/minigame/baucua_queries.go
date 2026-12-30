package minigame

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
)

// LookupBauCuaPlayerStats batch-fetches current ELO ratings and games played
// from minigame_baucua_leaderboard.
func LookupBauCuaPlayerStats(ctx context.Context, q base.DBTX, keys []PlayerKey) map[PlayerKey]BauCuaPlayerStats {
	out := make(map[PlayerKey]BauCuaPlayerStats, len(keys))
	if q == nil || len(keys) == 0 {
		return out
	}
	ids := make([]uuid.UUID, 0, len(keys))
	for _, k := range keys {
		if k.PlayerID != uuid.Nil {
			ids = append(ids, k.PlayerID)
		}
	}
	if len(ids) == 0 {
		return out
	}
	rows, err := q.Query(
		ctx,
		`SELECT player_type, player_id, elo_rating, games_played
		 FROM minigame_baucua_leaderboard
		 WHERE player_id = ANY($1)`,
		ids,
	)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var pt string
		var pid uuid.UUID
		var elo, played int
		if rows.Scan(&pt, &pid, &elo, &played) == nil {
			out[PlayerKey{PlayerType: pt, PlayerID: pid}] = BauCuaPlayerStats{
				EloRating:   elo,
				GamesPlayed: played,
			}
		}
	}
	return out
}

// RecordCompletedBauCuaMatch persists a finished Bau Cua match, all player rows,
// and atomically upserts minigame_baucua_leaderboard for every human participant.
func RecordCompletedBauCuaMatch(ctx context.Context, pool *pgxpool.Pool, rec BauCuaMatchRecordInput) *apperr.AppError {
	if pool == nil {
		return nil
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return apperr.FromError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	verifiedRaw := rec.VerifiedResultJSON
	if len(verifiedRaw) == 0 {
		verifiedRaw = []byte("{}")
	}
	mode := rec.Mode
	switch mode {
	case "classic_tet", "festival_chaos", "dealer_duel":
	default:
		mode = "classic_tet"
	}

	tag, err := tx.Exec(
		ctx,
		`INSERT INTO minigame_baucua_matches (
		     id, room_code, mode, is_solo, rounds_played,
		     winner_player_type, winner_player_id, winner_name, winning_coins,
		     duration_sec, verified_result_json, started_at, finished_at, created_at
		 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13)
		 ON CONFLICT (id) DO NOTHING`,
		rec.MatchID, rec.RoomCode, mode, rec.IsSolo, rec.RoundsPlayed,
		rec.WinnerPlayerType, rec.WinnerPlayerID, rec.WinnerName, rec.WinningCoins,
		rec.DurationSec, verifiedRaw, rec.StartedAt.UTC(), rec.FinishedAt.UTC(),
	)
	if err != nil {
		return apperr.FromError(err)
	}
	if tag.RowsAffected() == 0 {
		if err := tx.Commit(ctx); err != nil {
			return apperr.FromError(err)
		}
		return nil
	}

	for _, pl := range rec.Players {
		if _, err := tx.Exec(
			ctx,
			`INSERT INTO minigame_baucua_match_players (
			     id, match_id, seat_index, player_type, player_id, display_name,
			     placement, final_coins, starting_coins, rescues_used, net_profit,
			     rounds_won, triple_hits, jackpots_won, dealer_wins, best_round_gain,
			     elo_before, elo_after, elo_delta, is_bot, created_at
			 ) VALUES (
			     $1, $2, $3, $4, $5, $6,
			     $7, $8, $9, $10, $11,
			     $12, $13, $14, $15, $16,
			     $17, $18, $19, $20, $21
			 )`,
			base.GenerateUUID(), rec.MatchID, pl.SeatIndex, pl.PlayerType, pl.PlayerID, pl.DisplayName,
			pl.Placement, pl.FinalCoins, pl.StartingCoins, pl.RescuesUsed, pl.NetProfit,
			pl.RoundsWon, pl.TripleHits, pl.JackpotsWon, pl.DealerWins, pl.BestRoundGain,
			pl.EloBefore, pl.EloAfter, pl.EloDelta, pl.IsBot, rec.FinishedAt.UTC(),
		); err != nil {
			return apperr.FromError(err)
		}

		if pl.IsBot || (pl.PlayerType != "user" && pl.PlayerType != "guest") || pl.PlayerID == nil || *pl.PlayerID == uuid.Nil {
			continue
		}

		winInc := 0
		lossInc := 1
		classicWin := 0
		festivalWin := 0
		dealerDuelWin := 0
		if pl.Placement == 1 {
			winInc = 1
			lossInc = 0
			switch mode {
			case "festival_chaos":
				festivalWin = 1
			case "dealer_duel":
				dealerDuelWin = 1
			default:
				classicWin = 1
			}
		}

		initialELO := pl.EloAfter
		if initialELO <= 0 {
			initialELO = 1200 + pl.EloDelta
		}
		if initialELO < 100 {
			initialELO = 100
		}
		initialPeak := initialELO
		if initialPeak < 1200 {
			initialPeak = 1200
		}

		if _, err := tx.Exec(
			ctx,
			`INSERT INTO minigame_baucua_leaderboard (
			     player_type, player_id, display_name, username, avatar_seed, avatar_url,
			     elo_rating, peak_elo, games_played, wins, losses,
			     current_streak, best_streak, best_coins, total_profit,
			     triple_hits, jackpots_won, dealer_wins,
			     classic_wins, festival_wins, dealer_duel_wins,
			     last_played_at, updated_at
			 ) VALUES (
			     $1, $2, $3, $4, $5, $6,
			     $7, $8, 1, $9, $10,
			     $9, $9, $11, $12,
			     $13, $14, $15,
			     $16, $17, $18,
			     $19, NOW()
			 )
			 ON CONFLICT (player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE minigame_baucua_leaderboard.username END,
			     avatar_seed = CASE WHEN EXCLUDED.avatar_seed <> '' THEN EXCLUDED.avatar_seed ELSE minigame_baucua_leaderboard.avatar_seed END,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_baucua_leaderboard.avatar_url END,
			     elo_rating = GREATEST(100, minigame_baucua_leaderboard.elo_rating + $20),
			     peak_elo = GREATEST(minigame_baucua_leaderboard.peak_elo, GREATEST(100, minigame_baucua_leaderboard.elo_rating + $20)),
			     games_played = minigame_baucua_leaderboard.games_played + 1,
			     wins = minigame_baucua_leaderboard.wins + EXCLUDED.wins,
			     losses = minigame_baucua_leaderboard.losses + EXCLUDED.losses,
			     current_streak = CASE WHEN EXCLUDED.wins > 0 THEN minigame_baucua_leaderboard.current_streak + 1 ELSE 0 END,
			     best_streak = GREATEST(
			         minigame_baucua_leaderboard.best_streak,
			         CASE WHEN EXCLUDED.wins > 0 THEN minigame_baucua_leaderboard.current_streak + 1 ELSE 0 END
			     ),
			     best_coins = GREATEST(minigame_baucua_leaderboard.best_coins, EXCLUDED.best_coins),
			     total_profit = minigame_baucua_leaderboard.total_profit + EXCLUDED.total_profit,
			     triple_hits = minigame_baucua_leaderboard.triple_hits + EXCLUDED.triple_hits,
			     jackpots_won = minigame_baucua_leaderboard.jackpots_won + EXCLUDED.jackpots_won,
			     dealer_wins = minigame_baucua_leaderboard.dealer_wins + EXCLUDED.dealer_wins,
			     classic_wins = minigame_baucua_leaderboard.classic_wins + EXCLUDED.classic_wins,
			     festival_wins = minigame_baucua_leaderboard.festival_wins + EXCLUDED.festival_wins,
			     dealer_duel_wins = minigame_baucua_leaderboard.dealer_duel_wins + EXCLUDED.dealer_duel_wins,
			     last_played_at = EXCLUDED.last_played_at,
			     updated_at = NOW()`,
			pl.PlayerType, *pl.PlayerID, pl.DisplayName, pl.Username, pl.AvatarSeed, pl.AvatarURL,
			initialELO, initialPeak, winInc, lossInc,
			pl.FinalCoins, int64(pl.NetProfit),
			pl.TripleHits, pl.JackpotsWon, pl.DealerWins,
			classicWin, festivalWin, dealerDuelWin,
			rec.FinishedAt.UTC(), pl.EloDelta,
		); err != nil {
			return apperr.FromError(err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return apperr.FromError(err)
	}
	return nil
}

// renameBauCuaGuestInTx syncs a guest's display_name on minigame_baucua_leaderboard inside UpdateGuestDisplayName.
func renameBauCuaGuestInTx(ctx context.Context, runner base.DBTX, guestID uuid.UUID, cleanName string) error {
	_, err := runner.Exec(
		ctx,
		`UPDATE minigame_baucua_leaderboard
		 SET display_name = $1, updated_at = NOW()
		 WHERE player_type = 'guest' AND player_id = $2`,
		cleanName, guestID,
	)
	return err
}

// claimBauCuaGuestInTx atomically reassigns Bau Cua match rows and merges leaderboard stats
// inside ClaimGuestProfileToUser. Returns (0, nil) cleanly when the guest has no Bau Cua rows.
func claimBauCuaGuestInTx(
	ctx context.Context,
	tx pgx.Tx,
	guestID, userID uuid.UUID,
	username, displayName, avatarURL string,
) (int, error) {
	tag, err := tx.Exec(
		ctx,
		`UPDATE minigame_baucua_match_players
		 SET player_type = 'user', player_id = $1, display_name = $2
		 WHERE player_type = 'guest' AND player_id = $3`,
		userID, displayName, guestID,
	)
	if err != nil {
		return 0, err
	}
	merged := int(tag.RowsAffected())

	if _, err := tx.Exec(
		ctx,
		`UPDATE minigame_baucua_matches
		 SET winner_player_type = 'user', winner_player_id = $1, winner_name = $2
		 WHERE winner_player_type = 'guest' AND winner_player_id = $3`,
		userID, displayName, guestID,
	); err != nil {
		return 0, err
	}

	var (
		bELO, bPeak, bGames, bWins, bLosses       int
		bCurStreak, bBestStreak, bBestCoins       int
		bTriples, bJackpots, bDealerWins          int
		bClassicWins, bFestivalWins, bDealerDuelW int
		bTotalProfit                              int64
		bLastPlayed                               time.Time
	)
	lbErr := tx.QueryRow(
		ctx,
		`SELECT elo_rating, peak_elo, games_played, wins, losses,
		        current_streak, best_streak, best_coins, total_profit,
		        triple_hits, jackpots_won, dealer_wins,
		        classic_wins, festival_wins, dealer_duel_wins, last_played_at
		 FROM minigame_baucua_leaderboard
		 WHERE player_type = 'guest' AND player_id = $1 FOR UPDATE`,
		guestID,
	).Scan(
		&bELO, &bPeak, &bGames, &bWins, &bLosses,
		&bCurStreak, &bBestStreak, &bBestCoins, &bTotalProfit,
		&bTriples, &bJackpots, &bDealerWins,
		&bClassicWins, &bFestivalWins, &bDealerDuelW, &bLastPlayed,
	)
	if lbErr == nil {
		if merged < bGames {
			merged = bGames
		}
		_, err = tx.Exec(
			ctx,
			`INSERT INTO minigame_baucua_leaderboard (
			     player_type, player_id, display_name, username, avatar_seed, avatar_url,
			     elo_rating, peak_elo, games_played, wins, losses,
			     current_streak, best_streak, best_coins, total_profit,
			     triple_hits, jackpots_won, dealer_wins,
			     classic_wins, festival_wins, dealer_duel_wins,
			     last_played_at, updated_at
			 ) VALUES (
			     'user', $1, $2, $3, '', $4,
			     $5, $6, $7, $8, $9,
			     $10, $11, $12, $13,
			     $14, $15, $16,
			     $17, $18, $19,
			     $20, NOW()
			 )
			 ON CONFLICT (player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = EXCLUDED.username,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_baucua_leaderboard.avatar_url END,
			     elo_rating = GREATEST(100, ROUND((
			         minigame_baucua_leaderboard.elo_rating * GREATEST(minigame_baucua_leaderboard.games_played, 1) +
			         EXCLUDED.elo_rating * GREATEST(EXCLUDED.games_played, 1)
			     )::numeric / GREATEST(minigame_baucua_leaderboard.games_played + EXCLUDED.games_played, 1))::int),
			     peak_elo = GREATEST(
			         minigame_baucua_leaderboard.peak_elo,
			         EXCLUDED.peak_elo,
			         ROUND((
			             minigame_baucua_leaderboard.elo_rating * GREATEST(minigame_baucua_leaderboard.games_played, 1) +
			             EXCLUDED.elo_rating * GREATEST(EXCLUDED.games_played, 1)
			         )::numeric / GREATEST(minigame_baucua_leaderboard.games_played + EXCLUDED.games_played, 1))::int
			     ),
			     games_played = minigame_baucua_leaderboard.games_played + EXCLUDED.games_played,
			     wins = minigame_baucua_leaderboard.wins + EXCLUDED.wins,
			     losses = minigame_baucua_leaderboard.losses + EXCLUDED.losses,
			     current_streak = CASE
			         WHEN EXCLUDED.last_played_at > minigame_baucua_leaderboard.last_played_at THEN EXCLUDED.current_streak
			         ELSE minigame_baucua_leaderboard.current_streak
			     END,
			     best_streak = GREATEST(minigame_baucua_leaderboard.best_streak, EXCLUDED.best_streak),
			     best_coins = GREATEST(minigame_baucua_leaderboard.best_coins, EXCLUDED.best_coins),
			     total_profit = minigame_baucua_leaderboard.total_profit + EXCLUDED.total_profit,
			     triple_hits = minigame_baucua_leaderboard.triple_hits + EXCLUDED.triple_hits,
			     jackpots_won = minigame_baucua_leaderboard.jackpots_won + EXCLUDED.jackpots_won,
			     dealer_wins = minigame_baucua_leaderboard.dealer_wins + EXCLUDED.dealer_wins,
			     classic_wins = minigame_baucua_leaderboard.classic_wins + EXCLUDED.classic_wins,
			     festival_wins = minigame_baucua_leaderboard.festival_wins + EXCLUDED.festival_wins,
			     dealer_duel_wins = minigame_baucua_leaderboard.dealer_duel_wins + EXCLUDED.dealer_duel_wins,
			     last_played_at = GREATEST(minigame_baucua_leaderboard.last_played_at, EXCLUDED.last_played_at),
			     updated_at = NOW()`,
			userID, displayName, username, avatarURL,
			bELO, bPeak, bGames, bWins, bLosses,
			bCurStreak, bBestStreak, bBestCoins, bTotalProfit,
			bTriples, bJackpots, bDealerWins,
			bClassicWins, bFestivalWins, bDealerDuelW, bLastPlayed,
		)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(
			ctx,
			`DELETE FROM minigame_baucua_leaderboard WHERE player_type = 'guest' AND player_id = $1`,
			guestID,
		); err != nil {
			return 0, err
		}
	} else if !errors.Is(lbErr, pgx.ErrNoRows) {
		return 0, lbErr
	}
	return merged, nil
}

const bauCuaLeaderboardSelectCols = `player_type, player_id, display_name, username, avatar_seed, avatar_url,
	elo_rating, peak_elo, games_played, wins, losses,
	current_streak, best_streak, best_coins, total_profit,
	triple_hits, jackpots_won, dealer_wins,
	classic_wins, festival_wins, dealer_duel_wins, last_played_at`

func bauCuaModeFilterClause(mode string) string {
	switch mode {
	case "classic_tet":
		return `(classic_wins > 0 OR EXISTS (
			SELECT 1
			FROM minigame_baucua_match_players mp
			JOIN minigame_baucua_matches m ON m.id = mp.match_id
			WHERE mp.player_type = minigame_baucua_leaderboard.player_type
			  AND mp.player_id = minigame_baucua_leaderboard.player_id
			  AND NOT mp.is_bot
			  AND m.mode = 'classic_tet'
		))`
	case "festival_chaos":
		return `(festival_wins > 0 OR EXISTS (
			SELECT 1
			FROM minigame_baucua_match_players mp
			JOIN minigame_baucua_matches m ON m.id = mp.match_id
			WHERE mp.player_type = minigame_baucua_leaderboard.player_type
			  AND mp.player_id = minigame_baucua_leaderboard.player_id
			  AND NOT mp.is_bot
			  AND m.mode = 'festival_chaos'
		))`
	case "dealer_duel":
		return `(dealer_duel_wins > 0 OR EXISTS (
			SELECT 1
			FROM minigame_baucua_match_players mp
			JOIN minigame_baucua_matches m ON m.id = mp.match_id
			WHERE mp.player_type = minigame_baucua_leaderboard.player_type
			  AND mp.player_id = minigame_baucua_leaderboard.player_id
			  AND NOT mp.is_bot
			  AND m.mode = 'dealer_duel'
		))`
	default:
		return ""
	}
}

func bauCuaLeaderboardWhereAndOrder(params BauCuaLeaderboardQuery, argStart int) (whereClause, orderClause string, args []any) {
	whereParts := []string{"games_played > 0"}
	switch params.Filter {
	case "member":
		whereParts = append(whereParts, "player_type = 'user'")
	case "guest":
		whereParts = append(whereParts, "player_type = 'guest'")
	}
	if modeCond := bauCuaModeFilterClause(params.Mode); modeCond != "" {
		whereParts = append(whereParts, modeCond)
	}
	if params.Search != "" {
		ph := fmt.Sprintf("$%d", argStart)
		whereParts = append(whereParts, fmt.Sprintf("(display_name ILIKE %s ESCAPE '\\' OR username ILIKE %s ESCAPE '\\')", ph, ph))
		args = append(args, escapeLikePattern(params.Search))
	}
	whereClause = strings.Join(whereParts, " AND ")

	switch params.Sort {
	case "wins":
		orderClause = "wins DESC, elo_rating DESC, player_id ASC"
	case "best_coins":
		orderClause = "best_coins DESC, elo_rating DESC, player_id ASC"
	case "total_profit":
		orderClause = "total_profit DESC, elo_rating DESC, player_id ASC"
	case "triple_hits":
		orderClause = "triple_hits DESC, elo_rating DESC, player_id ASC"
	case "jackpots_won":
		orderClause = "jackpots_won DESC, elo_rating DESC, player_id ASC"
	case "best_streak":
		orderClause = "best_streak DESC, elo_rating DESC, player_id ASC"
	default:
		orderClause = "elo_rating DESC, best_coins DESC, player_id ASC"
	}
	return whereClause, orderClause, args
}

func scanBauCuaLeaderboardRow(row pgx.Row, rank int) (BauCuaLeaderboardEntry, error) {
	var (
		e            BauCuaLeaderboardEntry
		pid          uuid.UUID
		username     string
		avatarSeed   string
		avatarURL    string
		lastPlayedAt *time.Time
	)
	err := row.Scan(
		&e.PlayerType, &pid, &e.DisplayName, &username, &avatarSeed, &avatarURL,
		&e.EloRating, &e.PeakElo, &e.GamesPlayed, &e.Wins, &e.Losses,
		&e.CurrentStreak, &e.BestStreak, &e.BestCoins, &e.TotalProfit,
		&e.TripleHits, &e.JackpotsWon, &e.DealerWins,
		&e.ClassicWins, &e.FestivalWins, &e.DealerDuelWins, &lastPlayedAt,
	)
	if err != nil {
		return e, err
	}
	e.Rank = rank
	e.PlayerID = pid.String()
	if username != "" {
		u := username
		e.Username = &u
	}
	if avatarSeed != "" {
		s := avatarSeed
		e.AvatarSeed = &s
	}
	if avatarURL != "" {
		a := avatarURL
		e.AvatarURL = &a
	}
	if lastPlayedAt != nil {
		formatted := base.FormatJSISO(lastPlayedAt.UTC())
		e.LastPlayedAt = &formatted
	}
	e.WinRate = computeWinRate(e.Wins, e.GamesPlayed)
	e.RankTier = ComputeRankTier(e.EloRating)
	return e, nil
}

// QueryBauCuaLeaderboard returns a paginated, filtered, mode-scoped, searchable Bau Cua leaderboard page.
func QueryBauCuaLeaderboard(ctx context.Context, q base.DBTX, rawParams BauCuaLeaderboardQuery) (BauCuaLeaderboardPage, *apperr.AppError) {
	params := rawParams.Normalize()
	page := BauCuaLeaderboardPage{
		Entries: []BauCuaLeaderboardEntry{},
		Limit:   params.Limit,
		Offset:  params.Offset,
		Filter:  params.Filter,
		Mode:    params.Mode,
		Sort:    params.Sort,
		Search:  params.Search,
	}
	if q == nil {
		return page, nil
	}

	whereCount, _, countArgs := bauCuaLeaderboardWhereAndOrder(params, 1)
	if err := q.QueryRow(
		ctx,
		"SELECT COUNT(*) FROM minigame_baucua_leaderboard WHERE "+whereCount,
		countArgs...,
	).Scan(&page.Total); err != nil {
		return page, apperr.FromError(err)
	}
	if page.Total == 0 {
		return page, nil
	}

	whereList, orderClause, filterArgs := bauCuaLeaderboardWhereAndOrder(params, 3)
	queryArgs := append([]any{params.Limit, params.Offset}, filterArgs...)
	sql := fmt.Sprintf(
		`SELECT %s
		 FROM minigame_baucua_leaderboard
		 WHERE %s
		 ORDER BY %s
		 LIMIT $1 OFFSET $2`,
		bauCuaLeaderboardSelectCols, whereList, orderClause,
	)
	rows, err := q.Query(ctx, sql, queryArgs...)
	if err != nil {
		return page, apperr.FromError(err)
	}
	defer rows.Close()

	idx := 0
	for rows.Next() {
		entry, scanErr := scanBauCuaLeaderboardRow(rows, params.Offset+idx+1)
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

// QueryMyBauCuaLeaderboardEntry fetches the viewer's own Bau Cua leaderboard entry and exact rank
// unscoped by search text.
func QueryMyBauCuaLeaderboardEntry(
	ctx context.Context,
	q base.DBTX,
	rawParams BauCuaLeaderboardQuery,
	playerType string,
	playerID uuid.UUID,
) (*BauCuaLeaderboardEntry, *apperr.AppError) {
	if q == nil || playerID == uuid.Nil || (playerType != "user" && playerType != "guest") {
		return nil, nil
	}
	params := rawParams.Normalize()
	if params.Filter == "member" && playerType != "user" {
		return nil, nil
	}
	if params.Filter == "guest" && playerType != "guest" {
		return nil, nil
	}

	mySQL := fmt.Sprintf(
		`SELECT %s
		 FROM minigame_baucua_leaderboard
		 WHERE player_type = $1 AND player_id = $2`,
		bauCuaLeaderboardSelectCols,
	)
	if modeCond := bauCuaModeFilterClause(params.Mode); modeCond != "" {
		mySQL += " AND " + modeCond
	}
	row := q.QueryRow(ctx, mySQL, playerType, playerID)
	entry, err := scanBauCuaLeaderboardRow(row, 1)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.FromError(err)
	}
	if entry.GamesPlayed <= 0 {
		return nil, nil
	}

	rankParams := params
	rankParams.Search = ""
	whereClause, _, _ := bauCuaLeaderboardWhereAndOrder(rankParams, 4)

	var rankCond string
	var args []any
	switch params.Sort {
	case "wins":
		rankCond = "(wins > $1 OR (wins = $1 AND elo_rating > $2) OR (wins = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.Wins, entry.EloRating, playerID}
	case "best_coins":
		rankCond = "(best_coins > $1 OR (best_coins = $1 AND elo_rating > $2) OR (best_coins = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.BestCoins, entry.EloRating, playerID}
	case "total_profit":
		rankCond = "(total_profit > $1 OR (total_profit = $1 AND elo_rating > $2) OR (total_profit = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.TotalProfit, entry.EloRating, playerID}
	case "triple_hits":
		rankCond = "(triple_hits > $1 OR (triple_hits = $1 AND elo_rating > $2) OR (triple_hits = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.TripleHits, entry.EloRating, playerID}
	case "jackpots_won":
		rankCond = "(jackpots_won > $1 OR (jackpots_won = $1 AND elo_rating > $2) OR (jackpots_won = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.JackpotsWon, entry.EloRating, playerID}
	case "best_streak":
		rankCond = "(best_streak > $1 OR (best_streak = $1 AND elo_rating > $2) OR (best_streak = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.BestStreak, entry.EloRating, playerID}
	default:
		rankCond = "(elo_rating > $1 OR (elo_rating = $1 AND best_coins > $2) OR (elo_rating = $1 AND best_coins = $2 AND player_id < $3))"
		args = []any{entry.EloRating, entry.BestCoins, playerID}
	}

	var rank int
	rankSQL := fmt.Sprintf("SELECT 1 + COUNT(*) FROM minigame_baucua_leaderboard WHERE %s AND %s", whereClause, rankCond)
	if rErr := q.QueryRow(ctx, rankSQL, args...).Scan(&rank); rErr == nil {
		entry.Rank = rank
	}
	return &entry, nil
}

// QueryBauCuaMatchHistory returns paginated finished Bau Cua matches and true total count.
func QueryBauCuaMatchHistory(
	ctx context.Context,
	q base.DBTX,
	playerType string,
	playerID uuid.UUID,
	limit, offset int,
) ([]BauCuaMatchHistoryItem, int, *apperr.AppError) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	out := []BauCuaMatchHistoryItem{}
	if q == nil || playerID == uuid.Nil || (playerType != "user" && playerType != "guest") {
		return out, 0, nil
	}

	rows, err := q.Query(
		ctx,
		`SELECT m.id, m.room_code, m.mode, m.is_solo, m.rounds_played,
		        m.winner_name, m.winner_player_type, m.winning_coins, m.duration_sec,
		        mp.seat_index, mp.placement, mp.final_coins, mp.starting_coins,
		        mp.rescues_used, mp.net_profit, mp.rounds_won, mp.triple_hits,
		        mp.jackpots_won, mp.dealer_wins, mp.best_round_gain,
		        mp.elo_before, mp.elo_after, mp.elo_delta, m.finished_at,
		        COUNT(*) OVER() AS total_count
		 FROM minigame_baucua_match_players mp
		 JOIN minigame_baucua_matches m ON m.id = mp.match_id
		 WHERE mp.player_type = $1 AND mp.player_id = $2
		 ORDER BY m.finished_at DESC, m.id DESC
		 LIMIT $3 OFFSET $4`,
		playerType, playerID, limit, offset,
	)
	if err != nil {
		return out, 0, apperr.FromError(err)
	}
	defer rows.Close()

	total := 0
	for rows.Next() {
		var (
			item       BauCuaMatchHistoryItem
			matchID    uuid.UUID
			finishedAt time.Time
		)
		if err := rows.Scan(
			&matchID, &item.RoomCode, &item.Mode, &item.IsSolo, &item.RoundsPlayed,
			&item.WinnerName, &item.WinnerPlayerType, &item.WinningCoins, &item.DurationSec,
			&item.SeatIndex, &item.Placement, &item.FinalCoins, &item.StartingCoins,
			&item.RescuesUsed, &item.NetProfit, &item.RoundsWon, &item.TripleHits,
			&item.JackpotsWon, &item.DealerWins, &item.BestRoundGain,
			&item.EloBefore, &item.EloAfter, &item.EloDelta, &finishedAt,
			&total,
		); err != nil {
			return out, 0, apperr.FromError(err)
		}
		item.ID = matchID.String()
		item.MatchID = matchID.String()
		item.Won = item.Placement == 1
		item.FinishedAt = base.FormatJSISO(finishedAt.UTC())
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return out, 0, apperr.FromError(err)
	}
	if len(out) == 0 && offset > 0 {
		_ = q.QueryRow(
			ctx,
			`SELECT COUNT(*) FROM minigame_baucua_match_players WHERE player_type = $1 AND player_id = $2`,
			playerType, playerID,
		).Scan(&total)
	}
	return out, total, nil
}
