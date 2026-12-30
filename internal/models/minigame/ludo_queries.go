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

// LookupLudoPlayerStats batch-fetches current ELO ratings and matches played
// from minigame_ludo_leaderboard.
func LookupLudoPlayerStats(ctx context.Context, q base.DBTX, keys []PlayerKey) map[PlayerKey]LudoPlayerStats {
	out := make(map[PlayerKey]LudoPlayerStats, len(keys))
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
		`SELECT player_type, player_id, elo_rating, matches_played
		 FROM minigame_ludo_leaderboard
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
			out[PlayerKey{PlayerType: pt, PlayerID: pid}] = LudoPlayerStats{
				EloRating:     elo,
				MatchesPlayed: played,
			}
		}
	}
	return out
}

// RecordCompletedLudoMatch persists a finished Ludo match, all player rows,
// and atomically upserts minigame_ludo_leaderboard for every human participant.
func RecordCompletedLudoMatch(ctx context.Context, pool *pgxpool.Pool, rec LudoMatchRecordInput) *apperr.AppError {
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
	if mode != "turbo_arcade" {
		mode = "classic_vn"
	}
	theme := rec.BoardTheme
	if theme == "" {
		theme = "royal_wood"
	}

	tag, err := tx.Exec(
		ctx,
		`INSERT INTO minigame_ludo_matches (
		     id, room_code, mode, board_theme,
		     winner_player_type, winner_player_id, winner_name,
		     total_turns, total_captures, duration_sec,
		     verified_result_json, started_at, finished_at, created_at
		 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13)
		 ON CONFLICT (id) DO NOTHING`,
		rec.MatchID, rec.RoomCode, mode, theme,
		rec.WinnerPlayerType, rec.WinnerPlayerID, rec.WinnerName,
		rec.TotalTurns, rec.TotalCaptures, rec.DurationSec,
		verifiedRaw, rec.StartedAt.UTC(), rec.FinishedAt.UTC(),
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
		seatColor := pl.SeatColor
		if seatColor == "" {
			seatColor = "red"
		}
		if _, err := tx.Exec(
			ctx,
			`INSERT INTO minigame_ludo_match_players (
			     id, match_id, seat_index, player_type, player_id, display_name,
			     seat_color, placement, horses_finished, captures, times_captured,
			     double_rolls, score, elo_before, elo_after, elo_delta, is_bot, created_at
			 ) VALUES (
			     $1, $2, $3, $4, $5, $6,
			     $7, $8, $9, $10, $11,
			     $12, $13, $14, $15, $16, $17, $18
			 )`,
			base.GenerateUUID(), rec.MatchID, pl.SeatIndex, pl.PlayerType, pl.PlayerID, pl.DisplayName,
			seatColor, pl.Placement, pl.HorsesFinished, pl.Captures, pl.TimesCaptured,
			pl.DoubleRolls, pl.Score, pl.EloBefore, pl.EloAfter, pl.EloDelta, pl.IsBot, rec.FinishedAt.UTC(),
		); err != nil {
			return apperr.FromError(err)
		}

		if pl.IsBot || (pl.PlayerType != "user" && pl.PlayerType != "guest") || pl.PlayerID == nil || *pl.PlayerID == uuid.Nil {
			continue
		}

		winInc := 0
		lossInc := 1
		classicVNWin := 0
		turboArcadeWin := 0
		if pl.Placement == 1 {
			winInc = 1
			lossInc = 0
			if mode == "turbo_arcade" {
				turboArcadeWin = 1
			} else {
				classicVNWin = 1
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
			`INSERT INTO minigame_ludo_leaderboard (
			     player_type, player_id, display_name, username, avatar_seed, avatar_url,
			     elo_rating, peak_elo, matches_played, wins, losses,
			     total_captures, total_horses_finished, classic_vn_wins, turbo_arcade_wins, best_score,
			     current_streak, best_streak, last_played_at, updated_at
			 ) VALUES (
			     $1, $2, $3, $4, $5, $6,
			     $7, $8, 1, $9, $10,
			     $11, $12, $13, $14, $15,
			     $9, $9, $16, NOW()
			 )
			 ON CONFLICT (player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE minigame_ludo_leaderboard.username END,
			     avatar_seed = CASE WHEN EXCLUDED.avatar_seed <> '' THEN EXCLUDED.avatar_seed ELSE minigame_ludo_leaderboard.avatar_seed END,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_ludo_leaderboard.avatar_url END,
			     elo_rating = GREATEST(100, minigame_ludo_leaderboard.elo_rating + $17),
			     peak_elo = GREATEST(minigame_ludo_leaderboard.peak_elo, GREATEST(100, minigame_ludo_leaderboard.elo_rating + $17)),
			     matches_played = minigame_ludo_leaderboard.matches_played + 1,
			     wins = minigame_ludo_leaderboard.wins + EXCLUDED.wins,
			     losses = minigame_ludo_leaderboard.losses + EXCLUDED.losses,
			     total_captures = minigame_ludo_leaderboard.total_captures + EXCLUDED.total_captures,
			     total_horses_finished = minigame_ludo_leaderboard.total_horses_finished + EXCLUDED.total_horses_finished,
			     classic_vn_wins = minigame_ludo_leaderboard.classic_vn_wins + EXCLUDED.classic_vn_wins,
			     turbo_arcade_wins = minigame_ludo_leaderboard.turbo_arcade_wins + EXCLUDED.turbo_arcade_wins,
			     best_score = GREATEST(minigame_ludo_leaderboard.best_score, EXCLUDED.best_score),
			     current_streak = CASE WHEN EXCLUDED.wins > 0 THEN minigame_ludo_leaderboard.current_streak + 1 ELSE 0 END,
			     best_streak = GREATEST(
			         minigame_ludo_leaderboard.best_streak,
			         CASE WHEN EXCLUDED.wins > 0 THEN minigame_ludo_leaderboard.current_streak + 1 ELSE 0 END
			     ),
			     last_played_at = EXCLUDED.last_played_at,
			     updated_at = NOW()`,
			pl.PlayerType, *pl.PlayerID, pl.DisplayName, pl.Username, pl.AvatarSeed, pl.AvatarURL,
			initialELO, initialPeak, winInc, lossInc,
			pl.Captures, pl.HorsesFinished, classicVNWin, turboArcadeWin, pl.Score,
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

// renameLudoGuestInTx syncs a guest's display_name on minigame_ludo_leaderboard inside UpdateGuestDisplayName.
func renameLudoGuestInTx(ctx context.Context, runner base.DBTX, guestID uuid.UUID, cleanName string) error {
	_, err := runner.Exec(
		ctx,
		`UPDATE minigame_ludo_leaderboard
		 SET display_name = $1, updated_at = NOW()
		 WHERE player_type = 'guest' AND player_id = $2`,
		cleanName, guestID,
	)
	return err
}

// claimLudoGuestInTx atomically reassigns Ludo match rows and merges leaderboard stats
// inside ClaimGuestProfileToUser. Returns (0, nil) cleanly when the guest has no Ludo rows.
func claimLudoGuestInTx(
	ctx context.Context,
	tx pgx.Tx,
	guestID, userID uuid.UUID,
	username, displayName, avatarURL string,
) (int, error) {
	lTag, err := tx.Exec(
		ctx,
		`UPDATE minigame_ludo_match_players
		 SET player_type = 'user', player_id = $1, display_name = $2
		 WHERE player_type = 'guest' AND player_id = $3`,
		userID, displayName, guestID,
	)
	if err != nil {
		return 0, err
	}
	lMerged := int(lTag.RowsAffected())

	if _, err := tx.Exec(
		ctx,
		`UPDATE minigame_ludo_matches
		 SET winner_player_type = 'user', winner_player_id = $1, winner_name = $2
		 WHERE winner_player_type = 'guest' AND winner_player_id = $3`,
		userID, displayName, guestID,
	); err != nil {
		return 0, err
	}

	var (
		lELO, lPeak, lMatches, lWins, lLosses                    int
		lCaptures, lHorses, lClassicWins, lTurboWins, lBestScore int
		lCurStreak, lBestStreak                                  int
		lLastPlayed                                              time.Time
	)
	lbErr := tx.QueryRow(
		ctx,
		`SELECT elo_rating, peak_elo, matches_played, wins, losses,
		        total_captures, total_horses_finished, classic_vn_wins, turbo_arcade_wins, best_score,
		        current_streak, best_streak, last_played_at
		 FROM minigame_ludo_leaderboard
		 WHERE player_type = 'guest' AND player_id = $1 FOR UPDATE`,
		guestID,
	).Scan(
		&lELO, &lPeak, &lMatches, &lWins, &lLosses,
		&lCaptures, &lHorses, &lClassicWins, &lTurboWins, &lBestScore,
		&lCurStreak, &lBestStreak, &lLastPlayed,
	)
	if lbErr == nil {
		if lMerged < lMatches {
			lMerged = lMatches
		}
		_, err = tx.Exec(
			ctx,
			`INSERT INTO minigame_ludo_leaderboard (
			     player_type, player_id, display_name, username, avatar_seed, avatar_url,
			     elo_rating, peak_elo, matches_played, wins, losses,
			     total_captures, total_horses_finished, classic_vn_wins, turbo_arcade_wins, best_score,
			     current_streak, best_streak, last_played_at, updated_at
			 ) VALUES (
			     'user', $1, $2, $3, '', $4,
			     $5, $6, $7, $8, $9,
			     $10, $11, $12, $13, $14,
			     $15, $16, $17, NOW()
			 )
			 ON CONFLICT (player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = EXCLUDED.username,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_ludo_leaderboard.avatar_url END,
			     elo_rating = GREATEST(100, ROUND((
			         minigame_ludo_leaderboard.elo_rating * GREATEST(minigame_ludo_leaderboard.matches_played, 1) +
			         EXCLUDED.elo_rating * GREATEST(EXCLUDED.matches_played, 1)
			     )::numeric / GREATEST(minigame_ludo_leaderboard.matches_played + EXCLUDED.matches_played, 1))::int),
			     peak_elo = GREATEST(
			         minigame_ludo_leaderboard.peak_elo,
			         EXCLUDED.peak_elo,
			         ROUND((
			             minigame_ludo_leaderboard.elo_rating * GREATEST(minigame_ludo_leaderboard.matches_played, 1) +
			             EXCLUDED.elo_rating * GREATEST(EXCLUDED.matches_played, 1)
			         )::numeric / GREATEST(minigame_ludo_leaderboard.matches_played + EXCLUDED.matches_played, 1))::int
			     ),
			     matches_played = minigame_ludo_leaderboard.matches_played + EXCLUDED.matches_played,
			     wins = minigame_ludo_leaderboard.wins + EXCLUDED.wins,
			     losses = minigame_ludo_leaderboard.losses + EXCLUDED.losses,
			     total_captures = minigame_ludo_leaderboard.total_captures + EXCLUDED.total_captures,
			     total_horses_finished = minigame_ludo_leaderboard.total_horses_finished + EXCLUDED.total_horses_finished,
			     classic_vn_wins = minigame_ludo_leaderboard.classic_vn_wins + EXCLUDED.classic_vn_wins,
			     turbo_arcade_wins = minigame_ludo_leaderboard.turbo_arcade_wins + EXCLUDED.turbo_arcade_wins,
			     best_score = GREATEST(minigame_ludo_leaderboard.best_score, EXCLUDED.best_score),
			     current_streak = CASE
			         WHEN EXCLUDED.last_played_at > minigame_ludo_leaderboard.last_played_at THEN EXCLUDED.current_streak
			         ELSE minigame_ludo_leaderboard.current_streak
			     END,
			     best_streak = GREATEST(minigame_ludo_leaderboard.best_streak, EXCLUDED.best_streak),
			     last_played_at = GREATEST(minigame_ludo_leaderboard.last_played_at, EXCLUDED.last_played_at),
			     updated_at = NOW()`,
			userID, displayName, username, avatarURL,
			lELO, lPeak, lMatches, lWins, lLosses,
			lCaptures, lHorses, lClassicWins, lTurboWins, lBestScore,
			lCurStreak, lBestStreak, lLastPlayed,
		)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(
			ctx,
			`DELETE FROM minigame_ludo_leaderboard WHERE player_type = 'guest' AND player_id = $1`,
			guestID,
		); err != nil {
			return 0, err
		}
	} else if !errors.Is(lbErr, pgx.ErrNoRows) {
		return 0, lbErr
	}
	return lMerged, nil
}

func ludoLeaderboardOrderClause(sortBy string) string {
	switch sortBy {
	case "wins":
		return "wins DESC, elo_rating DESC, player_id ASC"
	case "total_captures":
		return "total_captures DESC, elo_rating DESC, player_id ASC"
	case "total_horses_finished":
		return "total_horses_finished DESC, elo_rating DESC, player_id ASC"
	case "best_score":
		return "best_score DESC, elo_rating DESC, player_id ASC"
	case "best_streak":
		return "best_streak DESC, elo_rating DESC, player_id ASC"
	default:
		return "elo_rating DESC, wins DESC, player_id ASC"
	}
}

func ludoLeaderboardWhereClause(params LudoLeaderboardQuery) (string, []any) {
	conds := []string{"matches_played > 0"}
	args := []any{}
	switch params.Filter {
	case "member":
		conds = append(conds, "player_type = 'user'")
	case "guest":
		conds = append(conds, "player_type = 'guest'")
	}
	if params.Mode == "classic_vn" || params.Mode == "turbo_arcade" {
		args = append(args, params.Mode)
		placeholder := fmt.Sprintf("$%d", len(args))
		conds = append(conds, fmt.Sprintf(
			`EXISTS (
				SELECT 1
				FROM minigame_ludo_match_players mp
				JOIN minigame_ludo_matches m ON m.id = mp.match_id
				WHERE mp.player_type = minigame_ludo_leaderboard.player_type
				  AND mp.player_id = minigame_ludo_leaderboard.player_id
				  AND m.mode = %s
			)`,
			placeholder,
		))
	}
	if params.Search != "" {
		args = append(args, escapeLikePattern(params.Search))
		placeholder := fmt.Sprintf("$%d", len(args))
		conds = append(conds, fmt.Sprintf("(display_name ILIKE %s ESCAPE '\\' OR username ILIKE %s ESCAPE '\\')", placeholder, placeholder))
	}
	return strings.Join(conds, " AND "), args
}

func scanLudoLeaderboardRow(row pgx.Row, rank int) (LudoLeaderboardEntry, error) {
	var (
		e            LudoLeaderboardEntry
		pid          uuid.UUID
		username     string
		avatarSeed   string
		avatarURL    string
		lastPlayedAt *time.Time
	)
	err := row.Scan(
		&e.PlayerType, &pid, &e.DisplayName, &username, &avatarSeed, &avatarURL,
		&e.EloRating, &e.PeakElo, &e.MatchesPlayed, &e.Wins, &e.Losses,
		&e.TotalCaptures, &e.TotalHorsesFinished, &e.ClassicVNWins, &e.TurboArcadeWins, &e.BestScore,
		&e.CurrentStreak, &e.BestStreak, &lastPlayedAt,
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
	e.WinRate = computeWinRate(e.Wins, e.MatchesPlayed)
	e.RankTier = ComputeRankTier(e.EloRating)
	return e, nil
}

const ludoLeaderboardSelectCols = `player_type, player_id, display_name, username, avatar_seed, avatar_url,
	elo_rating, peak_elo, matches_played, wins, losses,
	total_captures, total_horses_finished, classic_vn_wins, turbo_arcade_wins, best_score,
	current_streak, best_streak, last_played_at`

// QueryLudoLeaderboard returns a paginated, filtered, sorted Ludo leaderboard page.
func QueryLudoLeaderboard(ctx context.Context, q base.DBTX, rawParams LudoLeaderboardQuery) (LudoLeaderboardPage, *apperr.AppError) {
	params := rawParams.Normalize()
	page := LudoLeaderboardPage{
		Entries: []LudoLeaderboardEntry{},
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

	whereClause, args := ludoLeaderboardWhereClause(params)
	if err := q.QueryRow(
		ctx,
		"SELECT COUNT(*) FROM minigame_ludo_leaderboard WHERE "+whereClause,
		args...,
	).Scan(&page.Total); err != nil {
		return page, apperr.FromError(err)
	}
	if page.Total == 0 {
		return page, nil
	}

	limitPH := fmt.Sprintf("$%d", len(args)+1)
	offsetPH := fmt.Sprintf("$%d", len(args)+2)
	queryArgs := append(append([]any{}, args...), params.Limit, params.Offset)
	sql := fmt.Sprintf(
		`SELECT %s
		 FROM minigame_ludo_leaderboard
		 WHERE %s
		 ORDER BY %s
		 LIMIT %s OFFSET %s`,
		ludoLeaderboardSelectCols, whereClause, ludoLeaderboardOrderClause(params.Sort), limitPH, offsetPH,
	)
	rows, err := q.Query(ctx, sql, queryArgs...)
	if err != nil {
		return page, apperr.FromError(err)
	}
	defer rows.Close()

	idx := 0
	for rows.Next() {
		entry, scanErr := scanLudoLeaderboardRow(rows, params.Offset+idx+1)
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

// QueryMyLudoLeaderboardEntry fetches the viewer's own Ludo leaderboard entry and exact rank.
func QueryMyLudoLeaderboardEntry(
	ctx context.Context,
	q base.DBTX,
	rawParams LudoLeaderboardQuery,
	playerType string,
	playerID uuid.UUID,
) (*LudoLeaderboardEntry, *apperr.AppError) {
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
		 FROM minigame_ludo_leaderboard
		 WHERE player_type = $1 AND player_id = $2`,
		ludoLeaderboardSelectCols,
	)
	myArgs := []any{playerType, playerID}
	if params.Mode == "classic_vn" || params.Mode == "turbo_arcade" {
		mySQL += ` AND EXISTS (
			SELECT 1
			FROM minigame_ludo_match_players mp
			JOIN minigame_ludo_matches m ON m.id = mp.match_id
			WHERE mp.player_type = minigame_ludo_leaderboard.player_type
			  AND mp.player_id = minigame_ludo_leaderboard.player_id
			  AND m.mode = $3
		)`
		myArgs = append(myArgs, params.Mode)
	}
	row := q.QueryRow(ctx, mySQL, myArgs...)
	entry, err := scanLudoLeaderboardRow(row, 1)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.FromError(err)
	}
	if entry.MatchesPlayed <= 0 {
		return nil, nil
	}

	whereClause, baseArgs := ludoLeaderboardWhereClause(LudoLeaderboardQuery{
		Filter: params.Filter,
		Mode:   params.Mode,
	}.Normalize())
	p1 := fmt.Sprintf("$%d", len(baseArgs)+1)
	p2 := fmt.Sprintf("$%d", len(baseArgs)+2)
	p3 := fmt.Sprintf("$%d", len(baseArgs)+3)
	var rankCond string
	var extraArgs []any
	switch params.Sort {
	case "wins":
		rankCond = fmt.Sprintf("(wins > %s OR (wins = %s AND elo_rating > %s) OR (wins = %s AND elo_rating = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.Wins, entry.EloRating, playerID}
	case "total_captures":
		rankCond = fmt.Sprintf("(total_captures > %s OR (total_captures = %s AND elo_rating > %s) OR (total_captures = %s AND elo_rating = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.TotalCaptures, entry.EloRating, playerID}
	case "total_horses_finished":
		rankCond = fmt.Sprintf("(total_horses_finished > %s OR (total_horses_finished = %s AND elo_rating > %s) OR (total_horses_finished = %s AND elo_rating = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.TotalHorsesFinished, entry.EloRating, playerID}
	case "best_score":
		rankCond = fmt.Sprintf("(best_score > %s OR (best_score = %s AND elo_rating > %s) OR (best_score = %s AND elo_rating = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.BestScore, entry.EloRating, playerID}
	case "best_streak":
		rankCond = fmt.Sprintf("(best_streak > %s OR (best_streak = %s AND elo_rating > %s) OR (best_streak = %s AND elo_rating = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.BestStreak, entry.EloRating, playerID}
	default:
		rankCond = fmt.Sprintf("(elo_rating > %s OR (elo_rating = %s AND wins > %s) OR (elo_rating = %s AND wins = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.EloRating, entry.Wins, playerID}
	}

	var rank int
	rankSQL := fmt.Sprintf("SELECT 1 + COUNT(*) FROM minigame_ludo_leaderboard WHERE %s AND %s", whereClause, rankCond)
	if rErr := q.QueryRow(ctx, rankSQL, append(baseArgs, extraArgs...)...).Scan(&rank); rErr == nil {
		entry.Rank = rank
	}
	return &entry, nil
}

// QueryLudoMatchHistory returns paginated finished Ludo matches and the total count.
func QueryLudoMatchHistory(
	ctx context.Context,
	q base.DBTX,
	playerType string,
	playerID uuid.UUID,
	limit, offset int,
) ([]LudoMatchHistoryItem, int, *apperr.AppError) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	out := []LudoMatchHistoryItem{}
	if q == nil || playerID == uuid.Nil || (playerType != "user" && playerType != "guest") {
		return out, 0, nil
	}

	rows, err := q.Query(
		ctx,
		`SELECT m.id, m.room_code, m.mode, m.board_theme,
		        m.winner_name, m.winner_player_type, m.total_turns, m.total_captures, m.duration_sec,
		        mp.seat_index, mp.seat_color, mp.placement, mp.horses_finished,
		        mp.captures, mp.times_captured, mp.double_rolls, mp.score,
		        mp.elo_before, mp.elo_after, mp.elo_delta, m.finished_at,
		        COUNT(*) OVER() AS total_count
		 FROM minigame_ludo_match_players mp
		 JOIN minigame_ludo_matches m ON m.id = mp.match_id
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
			item       LudoMatchHistoryItem
			matchID    uuid.UUID
			finishedAt time.Time
		)
		if err := rows.Scan(
			&matchID, &item.RoomCode, &item.Mode, &item.BoardTheme,
			&item.WinnerName, &item.WinnerPlayerType, &item.TotalTurns, &item.TotalCaptures, &item.DurationSec,
			&item.SeatIndex, &item.SeatColor, &item.Placement, &item.HorsesFinished,
			&item.Captures, &item.TimesCaptured, &item.DoubleRolls, &item.Score,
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
			`SELECT COUNT(*) FROM minigame_ludo_match_players WHERE player_type = $1 AND player_id = $2`,
			playerType, playerID,
		).Scan(&total)
	}
	return out, total, nil
}
