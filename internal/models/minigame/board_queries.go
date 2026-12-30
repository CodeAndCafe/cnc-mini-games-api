package minigame

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
)

// LookupBoardPlayerStats batch-fetches current ELO and games played from minigame_board_stats.
func LookupBoardPlayerStats(ctx context.Context, q base.DBTX, game string, keys []PlayerKey) map[PlayerKey]BoardPlayerStats {
	out := make(map[PlayerKey]BoardPlayerStats, len(keys))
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
		 FROM minigame_board_stats
		 WHERE game_type = $1 AND player_id = ANY($2)`,
		game, ids,
	)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var (
			pt    string
			pid   uuid.UUID
			stats BoardPlayerStats
		)
		if err := rows.Scan(&pt, &pid, &stats.EloRating, &stats.GamesPlayed); err == nil {
			out[PlayerKey{PlayerType: pt, PlayerID: pid}] = stats
		}
	}
	return out
}

// RecordCompletedBoardMatch atomically inserts a finished board game match, its player rows,
// and upserts minigame_board_stats in one PostgreSQL transaction.
func RecordCompletedBoardMatch(ctx context.Context, pool *pgxpool.Pool, rec BoardMatchRecordInput) *apperr.AppError {
	if pool == nil {
		return nil
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return apperr.FromError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	matchID := rec.MatchID
	if matchID == uuid.Nil {
		matchID = base.GenerateUUID()
	}
	outcomeJSON := rec.OutcomeJSON
	if len(outcomeJSON) == 0 {
		outcomeJSON = []byte("{}")
	}

	tag, err := tx.Exec(
		ctx,
		`INSERT INTO minigame_board_matches (
		     id, game_type, room_code, mode, board_theme, ai_difficulty,
		     winner_player_type, winner_player_id, winner_name,
		     reason, summary_text, duration_seconds, outcome_json, created_at, finished_at
		 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		 ON CONFLICT (id) DO NOTHING`,
		matchID, rec.Game, rec.RoomCode, rec.Mode, rec.BoardTheme, rec.AIDifficulty,
		rec.WinnerPlayerType, rec.WinnerPlayerID, rec.WinnerName,
		rec.Reason, rec.SummaryText, rec.DurationSeconds, outcomeJSON, rec.CreatedAt.UTC(), rec.FinishedAt.UTC(),
	)
	if err != nil {
		return apperr.FromError(err)
	}
	if tag.RowsAffected() == 0 {
		return nil
	}

	for _, pl := range rec.Players {
		if _, err := tx.Exec(
			ctx,
			`INSERT INTO minigame_board_match_players (
			     match_id, game_type, seat_index, player_type, player_id,
			     display_name, username, avatar_url, avatar_seed, seat_side,
			     placement, score, elo_before, elo_after, elo_delta, won, draw, created_at
			 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`,
			matchID, rec.Game, pl.SeatIndex, pl.PlayerType, pl.PlayerID,
			pl.DisplayName, pl.Username, pl.AvatarURL, pl.AvatarSeed, pl.SeatSide,
			pl.Placement, pl.Score, pl.EloBefore, pl.EloAfter, pl.EloDelta, pl.Won, pl.Draw, rec.FinishedAt.UTC(),
		); err != nil {
			return apperr.FromError(err)
		}

		if (pl.PlayerType != "user" && pl.PlayerType != "guest") || pl.PlayerID == nil || *pl.PlayerID == uuid.Nil {
			continue
		}

		winInc, lossInc, drawInc := 0, 0, 0
		if pl.Won {
			winInc = 1
		} else if pl.Draw {
			drawInc = 1
		} else {
			lossInc = 1
		}
		initELO := pl.EloAfter
		if initELO < BoardMinELO {
			initELO = BoardMinELO
		}
		initPeak := initELO
		if initPeak < BoardInitialELO {
			initPeak = BoardInitialELO
		}

		if _, err := tx.Exec(
			ctx,
			`INSERT INTO minigame_board_stats (
			     game_type, player_type, player_id, display_name, username, avatar_url, avatar_seed,
			     elo_rating, peak_elo, games_played, wins, losses, draws,
			     current_streak, best_streak, best_score, last_played_at, updated_at
			 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 1, $10, $11, $12, $10, $10, $13, $14, NOW())
			 ON CONFLICT (game_type, player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE minigame_board_stats.username END,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_board_stats.avatar_url END,
			     avatar_seed = CASE WHEN EXCLUDED.avatar_seed <> '' THEN EXCLUDED.avatar_seed ELSE minigame_board_stats.avatar_seed END,
			     elo_rating = GREATEST(100, minigame_board_stats.elo_rating + $15),
			     peak_elo = GREATEST(minigame_board_stats.peak_elo, GREATEST(100, minigame_board_stats.elo_rating + $15)),
			     games_played = minigame_board_stats.games_played + 1,
			     wins = minigame_board_stats.wins + EXCLUDED.wins,
			     losses = minigame_board_stats.losses + EXCLUDED.losses,
			     draws = minigame_board_stats.draws + EXCLUDED.draws,
			     current_streak = CASE
			         WHEN EXCLUDED.wins > 0 THEN minigame_board_stats.current_streak + 1
			         WHEN EXCLUDED.draws > 0 THEN minigame_board_stats.current_streak
			         ELSE 0
			     END,
			     best_streak = GREATEST(
			         minigame_board_stats.best_streak,
			         CASE WHEN EXCLUDED.wins > 0 THEN minigame_board_stats.current_streak + 1 ELSE minigame_board_stats.best_streak END
			     ),
			     best_score = GREATEST(minigame_board_stats.best_score, EXCLUDED.best_score),
			     last_played_at = EXCLUDED.last_played_at,
			     updated_at = NOW()`,
			rec.Game, pl.PlayerType, *pl.PlayerID, pl.DisplayName, pl.Username, pl.AvatarURL, pl.AvatarSeed,
			initELO, initPeak, winInc, lossInc, drawInc, pl.Score, rec.FinishedAt.UTC(), pl.EloDelta,
		); err != nil {
			return apperr.FromError(err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return apperr.FromError(err)
	}
	return nil
}

func boardLeaderboardOrderBy(sortKey string) string {
	switch sortKey {
	case "wins":
		return "wins DESC, elo_rating DESC, games_played DESC, player_id ASC"
	case "games_played":
		return "games_played DESC, elo_rating DESC, wins DESC, player_id ASC"
	case "best_score":
		return "best_score DESC, elo_rating DESC, wins DESC, player_id ASC"
	case "best_streak":
		return "best_streak DESC, elo_rating DESC, wins DESC, player_id ASC"
	default:
		return "elo_rating DESC, wins DESC, best_score DESC, games_played DESC, player_id ASC"
	}
}

func buildBoardLBWhere(params BoardLeaderboardQuery, includeSearch bool) (string, []any) {
	conds := []string{"s.game_type = $1", "s.games_played > 0"}
	args := []any{params.Game}
	idx := 2

	if params.Filter == "member" {
		conds = append(conds, "s.player_type = 'user'")
	} else if params.Filter == "guest" {
		conds = append(conds, "s.player_type = 'guest'")
	}

	if params.Mode != "" && params.Mode != "all" {
		conds = append(conds, fmt.Sprintf(`EXISTS (
			SELECT 1 FROM minigame_board_match_players mp
			JOIN minigame_board_matches m ON m.id = mp.match_id
			WHERE mp.game_type = s.game_type
			  AND mp.player_type = s.player_type
			  AND mp.player_id = s.player_id
			  AND m.mode = $%d
		)`, idx))
		args = append(args, params.Mode)
		idx++
	}

	if includeSearch && params.Search != "" {
		like := "%" + strings.ToLower(params.Search) + "%"
		conds = append(conds, fmt.Sprintf("(LOWER(s.display_name) LIKE $%d OR LOWER(s.username) LIKE $%d)", idx, idx))
		args = append(args, like)
	}
	return strings.Join(conds, " AND "), args
}

func scanBoardLBEntry(rows pgx.Rows) (BoardLeaderboardEntry, int, error) {
	var (
		e            BoardLeaderboardEntry
		pid          uuid.UUID
		username     string
		avatarURL    string
		avatarSeed   string
		lastPlayedAt *time.Time
		total        int
	)
	err := rows.Scan(
		&e.Rank, &e.Game, &e.PlayerType, &pid, &e.DisplayName, &username, &avatarURL, &avatarSeed,
		&e.EloRating, &e.PeakElo, &e.GamesPlayed, &e.Wins, &e.Losses, &e.Draws,
		&e.CurrentStreak, &e.BestStreak, &e.BestScore, &lastPlayedAt, &total,
	)
	if err != nil {
		return e, 0, err
	}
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
	if e.PeakElo < e.EloRating {
		e.PeakElo = e.EloRating
	}
	if e.GamesPlayed > 0 {
		e.WinRate = math.Round(float64(e.Wins)*1000.0/float64(e.GamesPlayed)) / 10.0
	}
	e.RankTier = ComputeRankTier(e.EloRating)
	if lastPlayedAt != nil {
		iso := base.FormatJSISO(lastPlayedAt.UTC())
		e.LastPlayedAt = &iso
	}
	return e, total, nil
}

// QueryBoardLeaderboard returns one paginated leaderboard page for any of the 4 board games.
func QueryBoardLeaderboard(ctx context.Context, q base.DBTX, rawParams BoardLeaderboardQuery) (BoardLeaderboardPage, *apperr.AppError) {
	params := rawParams.Normalize()
	page := BoardLeaderboardPage{
		Game:    params.Game,
		Entries: []BoardLeaderboardEntry{},
		Filter:  params.Filter,
		Mode:    params.Mode,
		Sort:    params.Sort,
		Search:  params.Search,
		Limit:   params.Limit,
		Offset:  params.Offset,
	}
	if q == nil {
		return page, nil
	}
	whereSQL, args := buildBoardLBWhere(params, true)
	orderSQL := boardLeaderboardOrderBy(params.Sort)
	limitIdx := len(args) + 1
	offsetIdx := len(args) + 2
	args = append(args, params.Limit, params.Offset)

	sql := fmt.Sprintf(`
		WITH ranked AS (
			SELECT ROW_NUMBER() OVER (ORDER BY %s)::int AS rank,
			       s.game_type, s.player_type, s.player_id, s.display_name, s.username, s.avatar_url, s.avatar_seed,
			       s.elo_rating, GREATEST(s.peak_elo, s.elo_rating) AS peak_elo,
			       s.games_played, s.wins, s.losses, s.draws, s.current_streak, s.best_streak, s.best_score,
			       s.last_played_at
			FROM minigame_board_stats s
			WHERE %s
		)
		SELECT rank, game_type, player_type, player_id, display_name, username, avatar_url, avatar_seed,
		       elo_rating, peak_elo, games_played, wins, losses, draws, current_streak, best_streak, best_score,
		       last_played_at, COUNT(*) OVER()::int AS total_count
		FROM ranked
		ORDER BY rank ASC
		LIMIT $%d OFFSET $%d`,
		orderSQL, whereSQL, limitIdx, offsetIdx,
	)
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return page, apperr.FromError(err)
	}
	defer rows.Close()

	for rows.Next() {
		entry, total, scanErr := scanBoardLBEntry(rows)
		if scanErr != nil {
			return page, apperr.FromError(scanErr)
		}
		page.Total = total
		page.Entries = append(page.Entries, entry)
	}
	if err := rows.Err(); err != nil {
		return page, apperr.FromError(err)
	}
	return page, nil
}

// QueryMyBoardLeaderboardEntry returns the viewer's unscoped rank for one board game.
func QueryMyBoardLeaderboardEntry(
	ctx context.Context,
	q base.DBTX,
	rawParams BoardLeaderboardQuery,
	playerType string,
	playerID uuid.UUID,
) (*BoardLeaderboardEntry, *apperr.AppError) {
	if q == nil || playerID == uuid.Nil || (playerType != "user" && playerType != "guest") {
		return nil, nil
	}
	params := rawParams.Normalize()
	whereSQL, args := buildBoardLBWhere(params, false)
	orderSQL := boardLeaderboardOrderBy(params.Sort)
	ptIdx := len(args) + 1
	pidIdx := len(args) + 2
	args = append(args, playerType, playerID)

	sql := fmt.Sprintf(`
		WITH ranked AS (
			SELECT ROW_NUMBER() OVER (ORDER BY %s)::int AS rank,
			       s.game_type, s.player_type, s.player_id, s.display_name, s.username, s.avatar_url, s.avatar_seed,
			       s.elo_rating, GREATEST(s.peak_elo, s.elo_rating) AS peak_elo,
			       s.games_played, s.wins, s.losses, s.draws, s.current_streak, s.best_streak, s.best_score,
			       s.last_played_at
			FROM minigame_board_stats s
			WHERE %s
		)
		SELECT rank, game_type, player_type, player_id, display_name, username, avatar_url, avatar_seed,
		       elo_rating, peak_elo, games_played, wins, losses, draws, current_streak, best_streak, best_score,
		       last_played_at, 1 AS total_count
		FROM ranked
		WHERE player_type = $%d AND player_id = $%d`,
		orderSQL, whereSQL, ptIdx, pidIdx,
	)
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, apperr.FromError(err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, nil
	}
	entry, _, scanErr := scanBoardLBEntry(rows)
	if scanErr != nil {
		return nil, apperr.FromError(scanErr)
	}
	return &entry, nil
}

// QueryBoardMatchHistory returns paginated match history for one player in one board game.
func QueryBoardMatchHistory(
	ctx context.Context,
	q base.DBTX,
	game, playerType string,
	playerID uuid.UUID,
	limit, offset int,
) ([]BoardMatchHistoryItem, int, *apperr.AppError) {
	if limit <= 0 {
		limit = 15
	}
	if limit > 50 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	out := []BoardMatchHistoryItem{}
	if q == nil || playerID == uuid.Nil || (playerType != "user" && playerType != "guest") {
		return out, 0, nil
	}

	rows, err := q.Query(
		ctx,
		`SELECT m.id, m.game_type, m.room_code, m.mode, m.board_theme, m.ai_difficulty,
		        m.winner_name, m.reason, m.summary_text, m.duration_seconds,
		        mp.placement, mp.score, mp.elo_delta, mp.won, mp.draw, m.finished_at,
		        COUNT(*) OVER()::int AS total_count
		 FROM minigame_board_match_players mp
		 JOIN minigame_board_matches m ON m.id = mp.match_id
		 WHERE mp.game_type = $1 AND mp.player_type = $2 AND mp.player_id = $3
		 ORDER BY m.finished_at DESC, m.id DESC
		 LIMIT $4 OFFSET $5`,
		game, playerType, playerID, limit, offset,
	)
	if err != nil {
		return out, 0, apperr.FromError(err)
	}
	defer rows.Close()

	total := 0
	for rows.Next() {
		var (
			item       BoardMatchHistoryItem
			matchID    uuid.UUID
			finishedAt time.Time
		)
		if scanErr := rows.Scan(
			&matchID, &item.Game, &item.RoomCode, &item.Mode, &item.BoardTheme, &item.AIDifficulty,
			&item.WinnerName, &item.Reason, &item.SummaryText, &item.DurationSeconds,
			&item.MyPlacement, &item.MyScore, &item.MyEloDelta, &item.Won, &item.Draw, &finishedAt, &total,
		); scanErr != nil {
			return out, 0, apperr.FromError(scanErr)
		}
		item.MatchID = matchID.String()
		item.FinishedAt = base.FormatJSISO(finishedAt.UTC())
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return out, 0, apperr.FromError(err)
	}
	return out, total, nil
}

func renameBoardGuestInTx(ctx context.Context, runner base.DBTX, guestID uuid.UUID, cleanName string) error {
	if _, err := runner.Exec(
		ctx,
		`UPDATE minigame_board_stats
		 SET display_name = $1, updated_at = NOW()
		 WHERE player_type = 'guest' AND player_id = $2`,
		cleanName, guestID,
	); err != nil {
		return err
	}
	_, err := runner.Exec(
		ctx,
		`UPDATE minigame_board_match_players
		 SET display_name = $1
		 WHERE player_type = 'guest' AND player_id = $2`,
		cleanName, guestID,
	)
	return err
}

func claimBoardGuestInTx(
	ctx context.Context,
	tx pgx.Tx,
	guestID, userID uuid.UUID,
	username, displayName, avatarURL string,
) (int, error) {
	mpTag, err := tx.Exec(
		ctx,
		`UPDATE minigame_board_match_players
		 SET player_type = 'user', player_id = $1, display_name = $2,
		     username = CASE WHEN $3 <> '' THEN $3 ELSE username END,
		     avatar_url = CASE WHEN $4 <> '' THEN $4 ELSE avatar_url END
		 WHERE player_type = 'guest' AND player_id = $5`,
		userID, displayName, username, avatarURL, guestID,
	)
	if err != nil {
		return 0, err
	}
	merged := int(mpTag.RowsAffected())

	if _, err := tx.Exec(
		ctx,
		`UPDATE minigame_board_matches
		 SET winner_player_type = 'user', winner_player_id = $1, winner_name = $2
		 WHERE winner_player_type = 'guest' AND winner_player_id = $3`,
		userID, displayName, guestID,
	); err != nil {
		return 0, err
	}

	rows, err := tx.Query(
		ctx,
		`SELECT game_type, elo_rating, peak_elo, games_played, wins, losses, draws,
		        current_streak, best_streak, best_score, last_played_at
		 FROM minigame_board_stats
		 WHERE player_type = 'guest' AND player_id = $1 FOR UPDATE`,
		guestID,
	)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	type gStat struct {
		game                                  string
		elo, peak, games, wins, losses, draws int
		curStreak, bestStreak, bestScore      int
		lastPlayed                            time.Time
	}
	var stats []gStat
	if rows != nil {
		for rows.Next() {
			var gs gStat
			if scanErr := rows.Scan(
				&gs.game, &gs.elo, &gs.peak, &gs.games, &gs.wins, &gs.losses, &gs.draws,
				&gs.curStreak, &gs.bestStreak, &gs.bestScore, &gs.lastPlayed,
			); scanErr != nil {
				rows.Close()
				return 0, scanErr
			}
			stats = append(stats, gs)
		}
		rows.Close()
	}

	gamesSum := 0
	for _, gs := range stats {
		gamesSum += gs.games
		_, err = tx.Exec(
			ctx,
			`INSERT INTO minigame_board_stats (
			     game_type, player_type, player_id, display_name, username, avatar_url, avatar_seed,
			     elo_rating, peak_elo, games_played, wins, losses, draws,
			     current_streak, best_streak, best_score, last_played_at, updated_at
			 ) VALUES ($1, 'user', $2, $3, $4, $5, '', $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, NOW())
			 ON CONFLICT (game_type, player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE minigame_board_stats.username END,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_board_stats.avatar_url END,
			     elo_rating = GREATEST(100, ROUND((
			         minigame_board_stats.elo_rating * GREATEST(minigame_board_stats.games_played, 1) +
			         EXCLUDED.elo_rating * GREATEST(EXCLUDED.games_played, 1)
			     )::numeric / GREATEST(minigame_board_stats.games_played + EXCLUDED.games_played, 1))::int),
			     peak_elo = GREATEST(minigame_board_stats.peak_elo, EXCLUDED.peak_elo),
			     games_played = minigame_board_stats.games_played + EXCLUDED.games_played,
			     wins = minigame_board_stats.wins + EXCLUDED.wins,
			     losses = minigame_board_stats.losses + EXCLUDED.losses,
			     draws = minigame_board_stats.draws + EXCLUDED.draws,
			     best_streak = GREATEST(minigame_board_stats.best_streak, EXCLUDED.best_streak),
			     best_score = GREATEST(minigame_board_stats.best_score, EXCLUDED.best_score),
			     last_played_at = GREATEST(minigame_board_stats.last_played_at, EXCLUDED.last_played_at),
			     updated_at = NOW()`,
			gs.game, userID, displayName, username, avatarURL,
			gs.elo, gs.peak, gs.games, gs.wins, gs.losses, gs.draws,
			gs.curStreak, gs.bestStreak, gs.bestScore, gs.lastPlayed,
		)
		if err != nil {
			return 0, err
		}
	}
	if gamesSum > merged {
		merged = gamesSum
	}
	if _, err := tx.Exec(
		ctx,
		`DELETE FROM minigame_board_stats WHERE player_type = 'guest' AND player_id = $1`,
		guestID,
	); err != nil {
		return 0, err
	}
	return merged, nil
}
