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

// LookupBomberPlayerStats batch-fetches current ELO ratings and matches played
// from minigame_bomber_leaderboard.
func LookupBomberPlayerStats(ctx context.Context, q base.DBTX, keys []PlayerKey) map[PlayerKey]BomberPlayerStats {
	out := make(map[PlayerKey]BomberPlayerStats, len(keys))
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
		 FROM minigame_bomber_leaderboard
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
			out[PlayerKey{PlayerType: pt, PlayerID: pid}] = BomberPlayerStats{
				EloRating:     elo,
				MatchesPlayed: played,
			}
		}
	}
	return out
}

// LookupBomberPlayerELOs batch-fetches current ELO ratings from minigame_bomber_leaderboard.
func LookupBomberPlayerELOs(ctx context.Context, q base.DBTX, keys []PlayerKey) map[PlayerKey]int {
	stats := LookupBomberPlayerStats(ctx, q, keys)
	out := make(map[PlayerKey]int, len(stats))
	for k, v := range stats {
		out[k] = v.EloRating
	}
	return out
}

// RecordCompletedBomberMatch persists a finished Bomber match or solo run, all player rows,
// and atomically upserts minigame_bomber_leaderboard for every human participant.
func RecordCompletedBomberMatch(ctx context.Context, pool *pgxpool.Pool, rec BomberMatchRecordInput) *apperr.AppError {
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
	case "campaign", "survival", "ai_battle", "online_pvp", "online_mixed":
	default:
		mode = "ai_battle"
	}
	mapID := rec.MapID
	if mapID == "" {
		mapID = "cafe_plaza"
	}
	stageReached := rec.StageReached
	if stageReached < 1 {
		stageReached = 1
	}

	tag, err := tx.Exec(
		ctx,
		`INSERT INTO minigame_bomber_matches (
		     id, room_code, mode, map_id, stage_reached,
		     winner_player_type, winner_player_id, winner_name,
		     duration_sec, verified_result_json, started_at, finished_at, created_at
		 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12)
		 ON CONFLICT (id) DO NOTHING`,
		rec.MatchID, rec.RoomCode, mode, mapID, stageReached,
		rec.WinnerPlayerType, rec.WinnerPlayerID, rec.WinnerName,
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
		charID := pl.CharacterID
		if charID == "" {
			charID = "classic"
		}
		if _, err := tx.Exec(
			ctx,
			`INSERT INTO minigame_bomber_match_players (
			     id, match_id, seat_index, player_type, player_id, display_name,
			     character_id, placement, score, kills, monsters_killed,
			     crates_broken, powerups_collected, stage_cleared, boss_killed,
			     easter_eggs_found, elo_before, elo_after, elo_delta, is_bot, created_at
			 ) VALUES (
			     $1, $2, $3, $4, $5, $6,
			     $7, $8, $9, $10, $11,
			     $12, $13, $14, $15,
			     $16, $17, $18, $19, $20, $21
			 )`,
			base.GenerateUUID(), rec.MatchID, pl.SeatIndex, pl.PlayerType, pl.PlayerID, pl.DisplayName,
			charID, pl.Placement, pl.Score, pl.Kills, pl.MonstersKilled,
			pl.CratesBroken, pl.PowerupsCollected, pl.StageCleared, pl.BossKilled,
			pl.EasterEggsFound, pl.EloBefore, pl.EloAfter, pl.EloDelta, pl.IsBot, rec.FinishedAt.UTC(),
		); err != nil {
			return apperr.FromError(err)
		}

		if pl.IsBot || (pl.PlayerType != "user" && pl.PlayerType != "guest") || pl.PlayerID == nil || *pl.PlayerID == uuid.Nil {
			continue
		}

		winInc := 0
		lossInc := 1
		if pl.Placement == 1 {
			winInc = 1
			lossInc = 0
		}
		campaignClearInc := 0
		if mode == "campaign" && pl.Placement == 1 && pl.StageCleared > 0 {
			campaignClearInc = 1
		}
		campaignBest := 0
		if mode == "campaign" {
			campaignBest = pl.StageCleared
		}
		survivalBest := 0
		if mode == "survival" {
			survivalBest = pl.Score
		}
		bossInc := 0
		if pl.BossKilled {
			bossInc = 1
		}
		totalKillsInc := pl.Kills + pl.MonstersKilled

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
			`INSERT INTO minigame_bomber_leaderboard (
			     player_type, player_id, display_name, username, avatar_seed, avatar_url,
			     elo_rating, peak_elo, matches_played, wins, losses,
			     campaign_best_stage, campaign_clears, survival_best_score, best_score,
			     total_kills, boss_kills, easter_eggs_total,
			     current_streak, best_streak, last_played_at, updated_at
			 ) VALUES (
			     $1, $2, $3, $4, $5, $6,
			     $7, $8, 1, $9, $10,
			     $11, $12, $13, $14,
			     $15, $16, $17,
			     $9, $9, $18, NOW()
			 )
			 ON CONFLICT (player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE minigame_bomber_leaderboard.username END,
			     avatar_seed = CASE WHEN EXCLUDED.avatar_seed <> '' THEN EXCLUDED.avatar_seed ELSE minigame_bomber_leaderboard.avatar_seed END,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_bomber_leaderboard.avatar_url END,
			     elo_rating = GREATEST(100, minigame_bomber_leaderboard.elo_rating + $19),
			     peak_elo = GREATEST(minigame_bomber_leaderboard.peak_elo, GREATEST(100, minigame_bomber_leaderboard.elo_rating + $19)),
			     matches_played = minigame_bomber_leaderboard.matches_played + 1,
			     wins = minigame_bomber_leaderboard.wins + EXCLUDED.wins,
			     losses = minigame_bomber_leaderboard.losses + EXCLUDED.losses,
			     campaign_best_stage = GREATEST(minigame_bomber_leaderboard.campaign_best_stage, EXCLUDED.campaign_best_stage),
			     campaign_clears = minigame_bomber_leaderboard.campaign_clears + EXCLUDED.campaign_clears,
			     survival_best_score = GREATEST(minigame_bomber_leaderboard.survival_best_score, EXCLUDED.survival_best_score),
			     best_score = GREATEST(minigame_bomber_leaderboard.best_score, EXCLUDED.best_score),
			     total_kills = minigame_bomber_leaderboard.total_kills + EXCLUDED.total_kills,
			     boss_kills = minigame_bomber_leaderboard.boss_kills + EXCLUDED.boss_kills,
			     easter_eggs_total = LEAST(12, GREATEST(minigame_bomber_leaderboard.easter_eggs_total, EXCLUDED.easter_eggs_total)),
			     current_streak = CASE WHEN EXCLUDED.wins > 0 THEN minigame_bomber_leaderboard.current_streak + 1 ELSE 0 END,
			     best_streak = GREATEST(
			         minigame_bomber_leaderboard.best_streak,
			         CASE WHEN EXCLUDED.wins > 0 THEN minigame_bomber_leaderboard.current_streak + 1 ELSE 0 END
			     ),
			     last_played_at = EXCLUDED.last_played_at,
			     updated_at = NOW()`,
			pl.PlayerType, *pl.PlayerID, pl.DisplayName, pl.Username, pl.AvatarSeed, pl.AvatarURL,
			initialELO, initialPeak, winInc, lossInc,
			campaignBest, campaignClearInc, survivalBest, pl.Score,
			totalKillsInc, bossInc, pl.EasterEggsFound,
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

// claimBomberGuestInTx atomically reassigns Bomber match rows and merges leaderboard stats
// inside the parent ClaimGuestProfileToUser transaction. Returns 0 cleanly when the guest has
// no Bomber rows so existing 2/3/4-game claim counts remain unaffected.
func claimBomberGuestInTx(
	ctx context.Context,
	tx pgx.Tx,
	guestID, userID uuid.UUID,
	username, displayName, avatarURL string,
) (int, error) {
	bTag, err := tx.Exec(
		ctx,
		`UPDATE minigame_bomber_match_players
		 SET player_type = 'user', player_id = $1, display_name = $2
		 WHERE player_type = 'guest' AND player_id = $3`,
		userID, displayName, guestID,
	)
	if err != nil {
		return 0, err
	}
	bMerged := int(bTag.RowsAffected())

	if _, err := tx.Exec(
		ctx,
		`UPDATE minigame_bomber_matches
		 SET winner_player_type = 'user', winner_player_id = $1, winner_name = $2
		 WHERE winner_player_type = 'guest' AND winner_player_id = $3`,
		userID, displayName, guestID,
	); err != nil {
		return 0, err
	}

	var (
		bELO, bPeak, bMatches, bWins, bLosses     int
		bCampStage, bCampClears, bSurvBest, bBest int
		bKills, bBosses, bEggs                    int
		bCurStreak, bBestStreak                   int
		bLastPlayed                               time.Time
	)
	lbErr := tx.QueryRow(
		ctx,
		`SELECT elo_rating, peak_elo, matches_played, wins, losses,
		        campaign_best_stage, campaign_clears, survival_best_score, best_score,
		        total_kills, boss_kills, easter_eggs_total,
		        current_streak, best_streak, last_played_at
		 FROM minigame_bomber_leaderboard
		 WHERE player_type = 'guest' AND player_id = $1 FOR UPDATE`,
		guestID,
	).Scan(
		&bELO, &bPeak, &bMatches, &bWins, &bLosses,
		&bCampStage, &bCampClears, &bSurvBest, &bBest,
		&bKills, &bBosses, &bEggs,
		&bCurStreak, &bBestStreak, &bLastPlayed,
	)
	if lbErr == nil {
		if bMerged < bMatches {
			bMerged = bMatches
		}
		_, err = tx.Exec(
			ctx,
			`INSERT INTO minigame_bomber_leaderboard (
			     player_type, player_id, display_name, username, avatar_seed, avatar_url,
			     elo_rating, peak_elo, matches_played, wins, losses,
			     campaign_best_stage, campaign_clears, survival_best_score, best_score,
			     total_kills, boss_kills, easter_eggs_total,
			     current_streak, best_streak, last_played_at, updated_at
			 ) VALUES (
			     'user', $1, $2, $3, '', $4,
			     $5, $6, $7, $8, $9,
			     $10, $11, $12, $13,
			     $14, $15, $16,
			     $17, $18, $19, NOW()
			 )
			 ON CONFLICT (player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = EXCLUDED.username,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_bomber_leaderboard.avatar_url END,
			     elo_rating = GREATEST(100, ROUND((
			         minigame_bomber_leaderboard.elo_rating * GREATEST(minigame_bomber_leaderboard.matches_played, 1) +
			         EXCLUDED.elo_rating * GREATEST(EXCLUDED.matches_played, 1)
			     )::numeric / GREATEST(minigame_bomber_leaderboard.matches_played + EXCLUDED.matches_played, 1))::int),
			     peak_elo = GREATEST(
			         minigame_bomber_leaderboard.peak_elo,
			         EXCLUDED.peak_elo,
			         ROUND((
			             minigame_bomber_leaderboard.elo_rating * GREATEST(minigame_bomber_leaderboard.matches_played, 1) +
			             EXCLUDED.elo_rating * GREATEST(EXCLUDED.matches_played, 1)
			         )::numeric / GREATEST(minigame_bomber_leaderboard.matches_played + EXCLUDED.matches_played, 1))::int
			     ),
			     matches_played = minigame_bomber_leaderboard.matches_played + EXCLUDED.matches_played,
			     wins = minigame_bomber_leaderboard.wins + EXCLUDED.wins,
			     losses = minigame_bomber_leaderboard.losses + EXCLUDED.losses,
			     campaign_best_stage = GREATEST(minigame_bomber_leaderboard.campaign_best_stage, EXCLUDED.campaign_best_stage),
			     campaign_clears = minigame_bomber_leaderboard.campaign_clears + EXCLUDED.campaign_clears,
			     survival_best_score = GREATEST(minigame_bomber_leaderboard.survival_best_score, EXCLUDED.survival_best_score),
			     best_score = GREATEST(minigame_bomber_leaderboard.best_score, EXCLUDED.best_score),
			     total_kills = minigame_bomber_leaderboard.total_kills + EXCLUDED.total_kills,
			     boss_kills = minigame_bomber_leaderboard.boss_kills + EXCLUDED.boss_kills,
			     easter_eggs_total = LEAST(12, GREATEST(minigame_bomber_leaderboard.easter_eggs_total, EXCLUDED.easter_eggs_total)),
			     current_streak = CASE
			         WHEN EXCLUDED.last_played_at > minigame_bomber_leaderboard.last_played_at THEN EXCLUDED.current_streak
			         ELSE minigame_bomber_leaderboard.current_streak
			     END,
			     best_streak = GREATEST(minigame_bomber_leaderboard.best_streak, EXCLUDED.best_streak),
			     last_played_at = GREATEST(minigame_bomber_leaderboard.last_played_at, EXCLUDED.last_played_at),
			     updated_at = NOW()`,
			userID, displayName, username, avatarURL,
			bELO, bPeak, bMatches, bWins, bLosses,
			bCampStage, bCampClears, bSurvBest, bBest,
			bKills, bBosses, bEggs,
			bCurStreak, bBestStreak, bLastPlayed,
		)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(
			ctx,
			`DELETE FROM minigame_bomber_leaderboard WHERE player_type = 'guest' AND player_id = $1`,
			guestID,
		); err != nil {
			return 0, err
		}
	} else if !errors.Is(lbErr, pgx.ErrNoRows) {
		return 0, lbErr
	}
	return bMerged, nil
}

func bomberLeaderboardOrderClause(sortBy string) string {
	switch sortBy {
	case "wins":
		return "wins DESC, elo_rating DESC, player_id ASC"
	case "best_score":
		return "best_score DESC, elo_rating DESC, player_id ASC"
	case "campaign_best_stage":
		return "campaign_best_stage DESC, best_score DESC, elo_rating DESC, player_id ASC"
	case "survival_best_score":
		return "survival_best_score DESC, elo_rating DESC, player_id ASC"
	case "total_kills":
		return "total_kills DESC, elo_rating DESC, player_id ASC"
	case "boss_kills":
		return "boss_kills DESC, elo_rating DESC, player_id ASC"
	case "easter_eggs_total":
		return "easter_eggs_total DESC, elo_rating DESC, player_id ASC"
	case "best_streak":
		return "best_streak DESC, elo_rating DESC, player_id ASC"
	default:
		return "elo_rating DESC, wins DESC, player_id ASC"
	}
}

func bomberModeFilterClause(mode string) string {
	switch mode {
	case "campaign":
		return "(campaign_best_stage > 0 OR campaign_clears > 0)"
	case "survival":
		return "survival_best_score > 0"
	case "ai_battle":
		return `EXISTS (
			SELECT 1
			FROM minigame_bomber_match_players mp
			JOIN minigame_bomber_matches m ON m.id = mp.match_id
			WHERE mp.player_type = minigame_bomber_leaderboard.player_type
			  AND mp.player_id = minigame_bomber_leaderboard.player_id
			  AND NOT mp.is_bot
			  AND m.mode = 'ai_battle'
		)`
	case "online_pvp":
		return `EXISTS (
			SELECT 1
			FROM minigame_bomber_match_players mp
			JOIN minigame_bomber_matches m ON m.id = mp.match_id
			WHERE mp.player_type = minigame_bomber_leaderboard.player_type
			  AND mp.player_id = minigame_bomber_leaderboard.player_id
			  AND NOT mp.is_bot
			  AND m.mode IN ('online_pvp', 'online_mixed')
		)`
	default:
		return ""
	}
}

func bomberLeaderboardWhereClause(params BomberLeaderboardQuery) (string, []any) {
	conds := []string{"matches_played > 0"}
	args := []any{}
	switch params.Filter {
	case "member":
		conds = append(conds, "player_type = 'user'")
	case "guest":
		conds = append(conds, "player_type = 'guest'")
	}
	if modeCond := bomberModeFilterClause(params.Mode); modeCond != "" {
		conds = append(conds, modeCond)
	}
	if params.Search != "" {
		args = append(args, escapeLikePattern(params.Search))
		placeholder := fmt.Sprintf("$%d", len(args))
		conds = append(conds, fmt.Sprintf("(display_name ILIKE %s ESCAPE '\\' OR username ILIKE %s ESCAPE '\\')", placeholder, placeholder))
	}
	return strings.Join(conds, " AND "), args
}

func scanBomberLeaderboardRow(row pgx.Row, rank int) (BomberLeaderboardEntry, error) {
	var (
		e            BomberLeaderboardEntry
		pid          uuid.UUID
		username     string
		avatarSeed   string
		avatarURL    string
		lastPlayedAt *time.Time
	)
	err := row.Scan(
		&e.PlayerType, &pid, &e.DisplayName, &username, &avatarSeed, &avatarURL,
		&e.EloRating, &e.PeakElo, &e.MatchesPlayed, &e.Wins, &e.Losses,
		&e.CampaignBestStage, &e.CampaignClears, &e.SurvivalBestScore, &e.BestScore,
		&e.TotalKills, &e.BossKills, &e.EasterEggsTotal,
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

const bomberLeaderboardSelectCols = `player_type, player_id, display_name, username, avatar_seed, avatar_url,
	elo_rating, peak_elo, matches_played, wins, losses,
	campaign_best_stage, campaign_clears, survival_best_score, best_score,
	total_kills, boss_kills, easter_eggs_total,
	current_streak, best_streak, last_played_at`

// QueryBomberLeaderboard returns a paginated, filtered, sorted Bomber leaderboard page.
func QueryBomberLeaderboard(ctx context.Context, q base.DBTX, rawParams BomberLeaderboardQuery) (BomberLeaderboardPage, *apperr.AppError) {
	params := rawParams.Normalize()
	page := BomberLeaderboardPage{
		Entries: []BomberLeaderboardEntry{},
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

	whereClause, args := bomberLeaderboardWhereClause(params)
	if err := q.QueryRow(
		ctx,
		"SELECT COUNT(*) FROM minigame_bomber_leaderboard WHERE "+whereClause,
		args...,
	).Scan(&page.Total); err != nil {
		return page, apperr.FromError(err)
	}
	if page.Total == 0 {
		return page, nil
	}

	limitPlaceholder := fmt.Sprintf("$%d", len(args)+1)
	offsetPlaceholder := fmt.Sprintf("$%d", len(args)+2)
	queryArgs := append(append([]any{}, args...), params.Limit, params.Offset)
	sql := fmt.Sprintf(
		`SELECT %s
		 FROM minigame_bomber_leaderboard
		 WHERE %s
		 ORDER BY %s
		 LIMIT %s OFFSET %s`,
		bomberLeaderboardSelectCols, whereClause, bomberLeaderboardOrderClause(params.Sort), limitPlaceholder, offsetPlaceholder,
	)
	rows, err := q.Query(ctx, sql, queryArgs...)
	if err != nil {
		return page, apperr.FromError(err)
	}
	defer rows.Close()

	idx := 0
	for rows.Next() {
		entry, scanErr := scanBomberLeaderboardRow(rows, params.Offset+idx+1)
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

// QueryMyBomberLeaderboardEntry fetches the viewer's own Bomber leaderboard entry and exact rank.
func QueryMyBomberLeaderboardEntry(
	ctx context.Context,
	q base.DBTX,
	rawParams BomberLeaderboardQuery,
	playerType string,
	playerID uuid.UUID,
) (*BomberLeaderboardEntry, *apperr.AppError) {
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
		 FROM minigame_bomber_leaderboard
		 WHERE player_type = $1 AND player_id = $2`,
		bomberLeaderboardSelectCols,
	)
	if modeCond := bomberModeFilterClause(params.Mode); modeCond != "" {
		mySQL += " AND " + modeCond
	}
	row := q.QueryRow(ctx, mySQL, playerType, playerID)
	entry, err := scanBomberLeaderboardRow(row, 1)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.FromError(err)
	}
	if entry.MatchesPlayed <= 0 {
		return nil, nil
	}

	whereClause, baseArgs := bomberLeaderboardWhereClause(BomberLeaderboardQuery{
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
	case "best_score":
		rankCond = fmt.Sprintf("(best_score > %s OR (best_score = %s AND elo_rating > %s) OR (best_score = %s AND elo_rating = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.BestScore, entry.EloRating, playerID}
	case "campaign_best_stage":
		p4 := fmt.Sprintf("$%d", len(baseArgs)+4)
		rankCond = fmt.Sprintf(
			"(campaign_best_stage > %s OR (campaign_best_stage = %s AND best_score > %s) OR (campaign_best_stage = %s AND best_score = %s AND elo_rating > %s) OR (campaign_best_stage = %s AND best_score = %s AND elo_rating = %s AND player_id < %s))",
			p1, p1, p2, p1, p2, p3, p1, p2, p3, p4,
		)
		extraArgs = []any{entry.CampaignBestStage, entry.BestScore, entry.EloRating, playerID}
	case "survival_best_score":
		rankCond = fmt.Sprintf("(survival_best_score > %s OR (survival_best_score = %s AND elo_rating > %s) OR (survival_best_score = %s AND elo_rating = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.SurvivalBestScore, entry.EloRating, playerID}
	case "total_kills":
		rankCond = fmt.Sprintf("(total_kills > %s OR (total_kills = %s AND elo_rating > %s) OR (total_kills = %s AND elo_rating = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.TotalKills, entry.EloRating, playerID}
	case "boss_kills":
		rankCond = fmt.Sprintf("(boss_kills > %s OR (boss_kills = %s AND elo_rating > %s) OR (boss_kills = %s AND elo_rating = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.BossKills, entry.EloRating, playerID}
	case "easter_eggs_total":
		rankCond = fmt.Sprintf("(easter_eggs_total > %s OR (easter_eggs_total = %s AND elo_rating > %s) OR (easter_eggs_total = %s AND elo_rating = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.EasterEggsTotal, entry.EloRating, playerID}
	case "best_streak":
		rankCond = fmt.Sprintf("(best_streak > %s OR (best_streak = %s AND elo_rating > %s) OR (best_streak = %s AND elo_rating = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.BestStreak, entry.EloRating, playerID}
	default:
		rankCond = fmt.Sprintf("(elo_rating > %s OR (elo_rating = %s AND wins > %s) OR (elo_rating = %s AND wins = %s AND player_id < %s))", p1, p1, p2, p1, p2, p3)
		extraArgs = []any{entry.EloRating, entry.Wins, playerID}
	}

	var rank int
	rankSQL := fmt.Sprintf("SELECT 1 + COUNT(*) FROM minigame_bomber_leaderboard WHERE %s AND %s", whereClause, rankCond)
	if rErr := q.QueryRow(ctx, rankSQL, append(baseArgs, extraArgs...)...).Scan(&rank); rErr == nil {
		entry.Rank = rank
	}
	return &entry, nil
}

// QueryBomberMatchHistory returns paginated finished Bomber matches/runs and the total count.
func QueryBomberMatchHistory(
	ctx context.Context,
	q base.DBTX,
	playerType string,
	playerID uuid.UUID,
	limit, offset int,
) ([]BomberMatchHistoryItem, int, *apperr.AppError) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	out := []BomberMatchHistoryItem{}
	if q == nil || playerID == uuid.Nil || (playerType != "user" && playerType != "guest") {
		return out, 0, nil
	}

	rows, err := q.Query(
		ctx,
		`SELECT m.id, m.room_code, m.mode, m.map_id, m.stage_reached,
		        m.winner_name, m.winner_player_type, m.duration_sec,
		        mp.seat_index, mp.character_id, mp.placement, mp.score,
		        mp.kills, mp.monsters_killed, mp.crates_broken, mp.powerups_collected,
		        mp.stage_cleared, mp.boss_killed, mp.easter_eggs_found,
		        mp.elo_before, mp.elo_after, mp.elo_delta, m.finished_at,
		        COUNT(*) OVER() AS total_count
		 FROM minigame_bomber_match_players mp
		 JOIN minigame_bomber_matches m ON m.id = mp.match_id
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
			item       BomberMatchHistoryItem
			matchID    uuid.UUID
			finishedAt time.Time
		)
		if err := rows.Scan(
			&matchID, &item.RoomCode, &item.Mode, &item.MapID, &item.StageReached,
			&item.WinnerName, &item.WinnerPlayerType, &item.DurationSec,
			&item.SeatIndex, &item.CharacterID, &item.Placement, &item.Score,
			&item.Kills, &item.MonstersKilled, &item.CratesBroken, &item.PowerupsCollected,
			&item.StageCleared, &item.BossKilled, &item.EasterEggsFound,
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
			`SELECT COUNT(*) FROM minigame_bomber_match_players WHERE player_type = $1 AND player_id = $2`,
			playerType, playerID,
		).Scan(&total)
	}
	return out, total, nil
}
