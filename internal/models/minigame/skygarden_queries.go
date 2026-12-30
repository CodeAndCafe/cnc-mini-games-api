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

// LoadSkyGardenState fetches one player's persisted Zen Garden JSONB record from PostgreSQL.
func LoadSkyGardenState(ctx context.Context, q base.DBTX, playerType string, playerID uuid.UUID) (*SkyGardenStoredGarden, *apperr.AppError) {
	if q == nil || playerID == uuid.Nil || (playerType != "user" && playerType != "guest") {
		return nil, nil
	}
	var doc SkyGardenStoredGarden
	err := q.QueryRow(
		ctx,
		`SELECT player_type, player_id, display_name, avatar_seed, level, unlocked_tiers, prosperity_score, state_json, updated_at
		 FROM minigame_skygarden_gardens
		 WHERE player_type = $1 AND player_id = $2`,
		playerType, playerID,
	).Scan(&doc.PlayerType, &doc.PlayerID, &doc.DisplayName, &doc.AvatarSeed, &doc.Level, &doc.UnlockedTiers, &doc.ProsperityScore, &doc.StateJSON, &doc.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.FromError(err)
	}
	return &doc, nil
}

// UpsertSkyGardenState atomically persists a player's Zen Garden state JSONB snapshot.
func UpsertSkyGardenState(ctx context.Context, q base.DBTX, doc SkyGardenStoredGarden) *apperr.AppError {
	if q == nil || doc.PlayerID == uuid.Nil || (doc.PlayerType != "user" && doc.PlayerType != "guest") {
		return nil
	}
	raw := doc.StateJSON
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	_, err := q.Exec(
		ctx,
		`INSERT INTO minigame_skygarden_gardens (
		     player_type, player_id, display_name, avatar_seed,
		     level, unlocked_tiers, prosperity_score, state_json, updated_at, created_at
		 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), NOW())
		 ON CONFLICT (player_type, player_id) DO UPDATE SET
		     display_name = EXCLUDED.display_name,
		     avatar_seed = CASE WHEN EXCLUDED.avatar_seed <> '' THEN EXCLUDED.avatar_seed ELSE minigame_skygarden_gardens.avatar_seed END,
		     level = EXCLUDED.level,
		     unlocked_tiers = EXCLUDED.unlocked_tiers,
		     prosperity_score = EXCLUDED.prosperity_score,
		     state_json = EXCLUDED.state_json,
		     updated_at = NOW()`,
		doc.PlayerType, doc.PlayerID, doc.DisplayName, doc.AvatarSeed,
		doc.Level, doc.UnlockedTiers, doc.ProsperityScore, raw,
	)
	if err != nil {
		return apperr.FromError(err)
	}
	return nil
}

// ListOnlineSkyGardens returns up to limit recently active real players' gardens for neighbor discovery.
func ListOnlineSkyGardens(ctx context.Context, q base.DBTX, excludePlayerID uuid.UUID, limit int) ([]SkyGardenStoredGarden, *apperr.AppError) {
	if q == nil {
		return []SkyGardenStoredGarden{}, nil
	}
	if limit <= 0 || limit > 24 {
		limit = 12
	}
	rows, err := q.Query(
		ctx,
		`SELECT player_type, player_id, display_name, avatar_seed, level, unlocked_tiers, prosperity_score, state_json, updated_at
		 FROM minigame_skygarden_gardens
		 WHERE player_id <> $1
		 ORDER BY updated_at DESC, prosperity_score DESC
		 LIMIT $2`,
		excludePlayerID, limit,
	)
	if err != nil {
		return nil, apperr.FromError(err)
	}
	defer rows.Close()
	out := make([]SkyGardenStoredGarden, 0, limit)
	for rows.Next() {
		var d SkyGardenStoredGarden
		if scanErr := rows.Scan(&d.PlayerType, &d.PlayerID, &d.DisplayName, &d.AvatarSeed, &d.Level, &d.UnlockedTiers, &d.ProsperityScore, &d.StateJSON, &d.UpdatedAt); scanErr != nil {
			return nil, apperr.FromError(scanErr)
		}
		out = append(out, d)
	}
	return out, nil
}

// FindSkyGardenByPlayerID looks up a player's persisted garden by UUID (user or guest) for neighbor visits.
func FindSkyGardenByPlayerID(ctx context.Context, q base.DBTX, playerID uuid.UUID) (*SkyGardenStoredGarden, *apperr.AppError) {
	if q == nil || playerID == uuid.Nil {
		return nil, nil
	}
	var doc SkyGardenStoredGarden
	err := q.QueryRow(
		ctx,
		`SELECT player_type, player_id, display_name, avatar_seed, level, unlocked_tiers, prosperity_score, state_json, updated_at
		 FROM minigame_skygarden_gardens
		 WHERE player_id = $1
		 ORDER BY updated_at DESC
		 LIMIT 1`,
		playerID,
	).Scan(&doc.PlayerType, &doc.PlayerID, &doc.DisplayName, &doc.AvatarSeed, &doc.Level, &doc.UnlockedTiers, &doc.ProsperityScore, &doc.StateJSON, &doc.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.FromError(err)
	}
	return &doc, nil
}

// LookupSkyGardenPlayerStats batch-fetches current ELO ratings and games played from minigame_skygarden_leaderboard.
func LookupSkyGardenPlayerStats(ctx context.Context, q base.DBTX, keys []PlayerKey) map[PlayerKey]SkyGardenPlayerStats {
	out := make(map[PlayerKey]SkyGardenPlayerStats, len(keys))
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
		 FROM minigame_skygarden_leaderboard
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
			out[PlayerKey{PlayerType: pt, PlayerID: pid}] = SkyGardenPlayerStats{
				EloRating:   elo,
				GamesPlayed: played,
			}
		}
	}
	return out
}

// RecordCompletedSkyGardenMatch persists a finished Sky Garden match/solo session and upserts leaderboard stats.
func RecordCompletedSkyGardenMatch(ctx context.Context, pool *pgxpool.Pool, rec SkyGardenMatchRecordInput) *apperr.AppError {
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
	case "zen_garden", "harvest_festival", "coop_beanstalk":
	default:
		mode = "zen_garden"
	}

	tag, err := tx.Exec(
		ctx,
		`INSERT INTO minigame_skygarden_matches (
		     id, room_code, mode, is_solo,
		     winner_player_type, winner_player_id, winner_name, winning_score,
		     duration_sec, verified_result_json, started_at, finished_at, created_at
		 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12)
		 ON CONFLICT (id) DO NOTHING`,
		rec.MatchID, rec.RoomCode, mode, rec.IsSolo,
		rec.WinnerPlayerType, rec.WinnerPlayerID, rec.WinnerName, rec.WinningScore,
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
			`INSERT INTO minigame_skygarden_match_players (
			     id, match_id, seat_index, player_type, player_id, display_name,
			     placement, prosperity_score, final_gold, garden_level,
			     total_harvests, rare_harvests, hybrids_bred, products_crafted,
			     airships_launched, peak_pot_level,
			     elo_before, elo_after, elo_delta, is_bot, created_at
			 ) VALUES (
			     $1, $2, $3, $4, $5, $6,
			     $7, $8, $9, $10,
			     $11, $12, $13, $14,
			     $15, $16,
			     $17, $18, $19, $20, $21
			 )`,
			base.GenerateUUID(), rec.MatchID, pl.SeatIndex, pl.PlayerType, pl.PlayerID, pl.DisplayName,
			pl.Placement, pl.ProsperityScore, pl.FinalGold, pl.GardenLevel,
			pl.TotalHarvests, pl.RareHarvests, pl.HybridsBred, pl.ProductsCrafted,
			pl.AirshipsLaunched, pl.PeakPotLevel,
			pl.EloBefore, pl.EloAfter, pl.EloDelta, pl.IsBot, rec.FinishedAt.UTC(),
		); err != nil {
			return apperr.FromError(err)
		}

		if pl.IsBot || (pl.PlayerType != "user" && pl.PlayerType != "guest") || pl.PlayerID == nil || *pl.PlayerID == uuid.Nil {
			continue
		}

		winInc, lossInc := 0, 1
		zenInc, festWin, coopClear := 0, 0, 0
		if mode == "zen_garden" {
			zenInc = 1
		}
		if pl.Placement == 1 {
			winInc = 1
			lossInc = 0
			if mode == "harvest_festival" {
				festWin = 1
			} else if mode == "coop_beanstalk" {
				coopClear = 1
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
			`INSERT INTO minigame_skygarden_leaderboard (
			     player_type, player_id, display_name, username, avatar_seed, avatar_url,
			     elo_rating, peak_elo, games_played, wins, losses,
			     current_streak, best_streak, best_prosperity,
			     total_harvests, rare_harvests, hybrids_bred, products_crafted,
			     airships_launched, peak_pot_level,
			     zen_sessions, festival_wins, coop_clears,
			     last_played_at, updated_at
			 ) VALUES (
			     $1, $2, $3, $4, $5, $6,
			     $7, $8, 1, $9, $10,
			     $9, $9, $11,
			     $12, $13, $14, $15,
			     $16, $17,
			     $18, $19, $20,
			     $21, NOW()
			 )
			 ON CONFLICT (player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE minigame_skygarden_leaderboard.username END,
			     avatar_seed = CASE WHEN EXCLUDED.avatar_seed <> '' THEN EXCLUDED.avatar_seed ELSE minigame_skygarden_leaderboard.avatar_seed END,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_skygarden_leaderboard.avatar_url END,
			     elo_rating = GREATEST(100, minigame_skygarden_leaderboard.elo_rating + $22),
			     peak_elo = GREATEST(minigame_skygarden_leaderboard.peak_elo, GREATEST(100, minigame_skygarden_leaderboard.elo_rating + $22)),
			     games_played = minigame_skygarden_leaderboard.games_played + 1,
			     wins = minigame_skygarden_leaderboard.wins + EXCLUDED.wins,
			     losses = minigame_skygarden_leaderboard.losses + EXCLUDED.losses,
			     current_streak = CASE WHEN EXCLUDED.wins > 0 THEN minigame_skygarden_leaderboard.current_streak + 1 ELSE 0 END,
			     best_streak = GREATEST(
			         minigame_skygarden_leaderboard.best_streak,
			         CASE WHEN EXCLUDED.wins > 0 THEN minigame_skygarden_leaderboard.current_streak + 1 ELSE 0 END
			     ),
			     best_prosperity = GREATEST(minigame_skygarden_leaderboard.best_prosperity, EXCLUDED.best_prosperity),
			     total_harvests = minigame_skygarden_leaderboard.total_harvests + EXCLUDED.total_harvests,
			     rare_harvests = minigame_skygarden_leaderboard.rare_harvests + EXCLUDED.rare_harvests,
			     hybrids_bred = GREATEST(minigame_skygarden_leaderboard.hybrids_bred, EXCLUDED.hybrids_bred),
			     products_crafted = minigame_skygarden_leaderboard.products_crafted + EXCLUDED.products_crafted,
			     airships_launched = minigame_skygarden_leaderboard.airships_launched + EXCLUDED.airships_launched,
			     peak_pot_level = GREATEST(minigame_skygarden_leaderboard.peak_pot_level, EXCLUDED.peak_pot_level),
			     zen_sessions = minigame_skygarden_leaderboard.zen_sessions + EXCLUDED.zen_sessions,
			     festival_wins = minigame_skygarden_leaderboard.festival_wins + EXCLUDED.festival_wins,
			     coop_clears = minigame_skygarden_leaderboard.coop_clears + EXCLUDED.coop_clears,
			     last_played_at = EXCLUDED.last_played_at,
			     updated_at = NOW()`,
			pl.PlayerType, *pl.PlayerID, pl.DisplayName, pl.Username, pl.AvatarSeed, pl.AvatarURL,
			initialELO, initialPeak, winInc, lossInc,
			pl.ProsperityScore,
			int64(pl.TotalHarvests), pl.RareHarvests, pl.HybridsBred, pl.ProductsCrafted,
			pl.AirshipsLaunched, pl.PeakPotLevel,
			zenInc, festWin, coopClear,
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

func renameSkyGardenGuestInTx(ctx context.Context, runner base.DBTX, guestID uuid.UUID, cleanName string) error {
	if _, err := runner.Exec(
		ctx,
		`UPDATE minigame_skygarden_leaderboard
		 SET display_name = $1, updated_at = NOW()
		 WHERE player_type = 'guest' AND player_id = $2`,
		cleanName, guestID,
	); err != nil {
		return err
	}
	_, err := runner.Exec(
		ctx,
		`UPDATE minigame_skygarden_gardens
		 SET display_name = $1, updated_at = NOW()
		 WHERE player_type = 'guest' AND player_id = $2`,
		cleanName, guestID,
	)
	return err
}

func claimSkyGardenGuestInTx(
	ctx context.Context,
	tx pgx.Tx,
	guestID, userID uuid.UUID,
	username, displayName, avatarURL string,
) (int, error) {
	// Migrate guest Zen Garden to user if user doesn't yet have a higher-prosperity garden.
	_, _ = tx.Exec(
		ctx,
		`INSERT INTO minigame_skygarden_gardens (
		     player_type, player_id, display_name, avatar_seed, level, unlocked_tiers, prosperity_score, state_json, updated_at, created_at
		 )
		 SELECT 'user', $1, $2, avatar_seed, level, unlocked_tiers, prosperity_score, state_json, NOW(), created_at
		 FROM minigame_skygarden_gardens
		 WHERE player_type = 'guest' AND player_id = $3
		 ON CONFLICT (player_type, player_id) DO UPDATE SET
		     level = CASE WHEN EXCLUDED.prosperity_score > minigame_skygarden_gardens.prosperity_score THEN EXCLUDED.level ELSE minigame_skygarden_gardens.level END,
		     unlocked_tiers = CASE WHEN EXCLUDED.prosperity_score > minigame_skygarden_gardens.prosperity_score THEN EXCLUDED.unlocked_tiers ELSE minigame_skygarden_gardens.unlocked_tiers END,
		     prosperity_score = GREATEST(minigame_skygarden_gardens.prosperity_score, EXCLUDED.prosperity_score),
		     state_json = CASE WHEN EXCLUDED.prosperity_score > minigame_skygarden_gardens.prosperity_score THEN EXCLUDED.state_json ELSE minigame_skygarden_gardens.state_json END,
		     updated_at = NOW()`,
		userID, displayName, guestID,
	)
	_, _ = tx.Exec(ctx, `DELETE FROM minigame_skygarden_gardens WHERE player_type = 'guest' AND player_id = $1`, guestID)

	tag, err := tx.Exec(
		ctx,
		`UPDATE minigame_skygarden_match_players
		 SET player_type = 'user', player_id = $1, display_name = $2
		 WHERE player_type = 'guest' AND player_id = $3`,
		userID, displayName, guestID,
	)
	if err != nil {
		return 0, err
	}
	_, _ = tx.Exec(
		ctx,
		`UPDATE minigame_skygarden_matches
		 SET winner_player_type = 'user', winner_player_id = $1, winner_name = $2
		 WHERE winner_player_type = 'guest' AND winner_player_id = $3`,
		userID, displayName, guestID,
	)

	var (
		gELO, gPeak, gGames, gWins, gLosses, gCurStr, gBestStr, gBestProsp int
		gHarvests                                                          int64
		gRare, gHyb, gProd, gAir, gPot, gZen, gFest, gCoop                 int
		gAvatarSeed                                                        string
		gLastPlayed                                                        time.Time
	)
	err = tx.QueryRow(
		ctx,
		`SELECT elo_rating, peak_elo, games_played, wins, losses,
		        current_streak, best_streak, best_prosperity,
		        total_harvests, rare_harvests, hybrids_bred, products_crafted,
		        airships_launched, peak_pot_level, zen_sessions, festival_wins, coop_clears,
		        avatar_seed, last_played_at
		 FROM minigame_skygarden_leaderboard
		 WHERE player_type = 'guest' AND player_id = $1`,
		guestID,
	).Scan(
		&gELO, &gPeak, &gGames, &gWins, &gLosses,
		&gCurStr, &gBestStr, &gBestProsp,
		&gHarvests, &gRare, &gHyb, &gProd,
		&gAir, &gPot, &gZen, &gFest, &gCoop,
		&gAvatarSeed, &gLastPlayed,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return int(tag.RowsAffected()), nil
	}
	if err != nil {
		return 0, err
	}

	if _, err := tx.Exec(
		ctx,
		`INSERT INTO minigame_skygarden_leaderboard (
		     player_type, player_id, display_name, username, avatar_seed, avatar_url,
		     elo_rating, peak_elo, games_played, wins, losses,
		     current_streak, best_streak, best_prosperity,
		     total_harvests, rare_harvests, hybrids_bred, products_crafted,
		     airships_launched, peak_pot_level, zen_sessions, festival_wins, coop_clears,
		     last_played_at, updated_at
		 ) VALUES (
		     'user', $1, $2, $3, $4, $5,
		     $6, $7, $8, $9, $10,
		     $11, $12, $13,
		     $14, $15, $16, $17,
		     $18, $19, $20, $21, $22,
		     $23, NOW()
		 )
		 ON CONFLICT (player_type, player_id) DO UPDATE SET
		     display_name = EXCLUDED.display_name,
		     username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE minigame_skygarden_leaderboard.username END,
		     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_skygarden_leaderboard.avatar_url END,
		     elo_rating = GREATEST(100, ROUND(
		         (minigame_skygarden_leaderboard.elo_rating::numeric * GREATEST(minigame_skygarden_leaderboard.games_played, 1) +
		          EXCLUDED.elo_rating::numeric * GREATEST(EXCLUDED.games_played, 1))
		         / (GREATEST(minigame_skygarden_leaderboard.games_played, 1) + GREATEST(EXCLUDED.games_played, 1))
		     )::int),
		     peak_elo = GREATEST(minigame_skygarden_leaderboard.peak_elo, EXCLUDED.peak_elo),
		     games_played = minigame_skygarden_leaderboard.games_played + EXCLUDED.games_played,
		     wins = minigame_skygarden_leaderboard.wins + EXCLUDED.wins,
		     losses = minigame_skygarden_leaderboard.losses + EXCLUDED.losses,
		     best_streak = GREATEST(minigame_skygarden_leaderboard.best_streak, EXCLUDED.best_streak),
		     best_prosperity = GREATEST(minigame_skygarden_leaderboard.best_prosperity, EXCLUDED.best_prosperity),
		     total_harvests = minigame_skygarden_leaderboard.total_harvests + EXCLUDED.total_harvests,
		     rare_harvests = minigame_skygarden_leaderboard.rare_harvests + EXCLUDED.rare_harvests,
		     hybrids_bred = GREATEST(minigame_skygarden_leaderboard.hybrids_bred, EXCLUDED.hybrids_bred),
		     products_crafted = minigame_skygarden_leaderboard.products_crafted + EXCLUDED.products_crafted,
		     airships_launched = minigame_skygarden_leaderboard.airships_launched + EXCLUDED.airships_launched,
		     peak_pot_level = GREATEST(minigame_skygarden_leaderboard.peak_pot_level, EXCLUDED.peak_pot_level),
		     zen_sessions = minigame_skygarden_leaderboard.zen_sessions + EXCLUDED.zen_sessions,
		     festival_wins = minigame_skygarden_leaderboard.festival_wins + EXCLUDED.festival_wins,
		     coop_clears = minigame_skygarden_leaderboard.coop_clears + EXCLUDED.coop_clears,
		     last_played_at = GREATEST(minigame_skygarden_leaderboard.last_played_at, EXCLUDED.last_played_at),
		     updated_at = NOW()`,
		userID, displayName, username, gAvatarSeed, avatarURL,
		gELO, gPeak, gGames, gWins, gLosses,
		gCurStr, gBestStr, gBestProsp,
		gHarvests, gRare, gHyb, gProd,
		gAir, gPot, gZen, gFest, gCoop,
		gLastPlayed,
	); err != nil {
		return 0, err
	}

	if _, err := tx.Exec(ctx, `DELETE FROM minigame_skygarden_leaderboard WHERE player_type = 'guest' AND player_id = $1`, guestID); err != nil {
		return 0, err
	}
	return gGames, nil
}

const skyGardenLeaderboardSelectCols = `
	player_type, player_id, display_name, username, avatar_seed, avatar_url,
	elo_rating, GREATEST(peak_elo, elo_rating), games_played, wins, losses,
	current_streak, best_streak, best_prosperity, total_harvests,
	rare_harvests, hybrids_bred, products_crafted, airships_launched, peak_pot_level,
	zen_sessions, festival_wins, coop_clears, last_played_at
`

func skyGardenModeFilterClause(mode string) string {
	switch mode {
	case "zen_garden", "harvest_festival", "coop_beanstalk":
		return fmt.Sprintf(`EXISTS (
			SELECT 1 FROM minigame_skygarden_match_players mp
			JOIN minigame_skygarden_matches m ON m.id = mp.match_id
			WHERE mp.player_type = minigame_skygarden_leaderboard.player_type
			  AND mp.player_id = minigame_skygarden_leaderboard.player_id
			  AND m.mode = '%s'
		)`, mode)
	default:
		return ""
	}
}

func skyGardenLeaderboardWhereAndOrder(params SkyGardenLeaderboardQuery, argStart int) (string, string, []any) {
	whereParts := []string{"games_played > 0"}
	var args []any
	switch params.Filter {
	case "member":
		whereParts = append(whereParts, "player_type = 'user'")
	case "guest":
		whereParts = append(whereParts, "player_type = 'guest'")
	}
	if modeCond := skyGardenModeFilterClause(params.Mode); modeCond != "" {
		whereParts = append(whereParts, modeCond)
	}
	if params.Search != "" {
		ph := fmt.Sprintf("$%d", argStart)
		whereParts = append(whereParts, fmt.Sprintf("(display_name ILIKE %s ESCAPE '\\' OR username ILIKE %s ESCAPE '\\')", ph, ph))
		args = append(args, escapeLikePattern(params.Search))
	}
	whereClause := strings.Join(whereParts, " AND ")

	var orderClause string
	switch params.Sort {
	case "wins":
		orderClause = "wins DESC, elo_rating DESC, player_id ASC"
	case "best_prosperity":
		orderClause = "best_prosperity DESC, elo_rating DESC, player_id ASC"
	case "total_harvests":
		orderClause = "total_harvests DESC, elo_rating DESC, player_id ASC"
	case "airships_launched":
		orderClause = "airships_launched DESC, elo_rating DESC, player_id ASC"
	case "hybrids_bred":
		orderClause = "hybrids_bred DESC, elo_rating DESC, player_id ASC"
	case "best_streak":
		orderClause = "best_streak DESC, elo_rating DESC, player_id ASC"
	default:
		orderClause = "elo_rating DESC, best_prosperity DESC, player_id ASC"
	}
	return whereClause, orderClause, args
}

func scanSkyGardenLeaderboardRow(row pgx.Row, rank int) (SkyGardenLeaderboardEntry, error) {
	var (
		e            SkyGardenLeaderboardEntry
		pid          uuid.UUID
		username     string
		avatarSeed   string
		avatarURL    string
		lastPlayedAt *time.Time
	)
	err := row.Scan(
		&e.PlayerType, &pid, &e.DisplayName, &username, &avatarSeed, &avatarURL,
		&e.EloRating, &e.PeakElo, &e.GamesPlayed, &e.Wins, &e.Losses,
		&e.CurrentStreak, &e.BestStreak, &e.BestProsperity, &e.TotalHarvests,
		&e.RareHarvests, &e.HybridsBred, &e.ProductsCrafted, &e.AirshipsLaunched, &e.PeakPotLevel,
		&e.ZenSessions, &e.FestivalWins, &e.CoopClears, &lastPlayedAt,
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

// QuerySkyGardenLeaderboard returns a paginated, filtered, mode-scoped, searchable leaderboard page.
func QuerySkyGardenLeaderboard(ctx context.Context, q base.DBTX, rawParams SkyGardenLeaderboardQuery) (SkyGardenLeaderboardPage, *apperr.AppError) {
	params := rawParams.Normalize()
	page := SkyGardenLeaderboardPage{
		Entries: []SkyGardenLeaderboardEntry{},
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

	whereCount, _, countArgs := skyGardenLeaderboardWhereAndOrder(params, 1)
	if err := q.QueryRow(ctx, "SELECT COUNT(*) FROM minigame_skygarden_leaderboard WHERE "+whereCount, countArgs...).Scan(&page.Total); err != nil {
		return page, apperr.FromError(err)
	}
	if page.Total == 0 {
		return page, nil
	}

	whereList, orderClause, filterArgs := skyGardenLeaderboardWhereAndOrder(params, 3)
	queryArgs := append([]any{params.Limit, params.Offset}, filterArgs...)
	sql := fmt.Sprintf(
		`SELECT %s FROM minigame_skygarden_leaderboard WHERE %s ORDER BY %s LIMIT $1 OFFSET $2`,
		skyGardenLeaderboardSelectCols, whereList, orderClause,
	)
	rows, err := q.Query(ctx, sql, queryArgs...)
	if err != nil {
		return page, apperr.FromError(err)
	}
	defer rows.Close()

	idx := 0
	for rows.Next() {
		entry, scanErr := scanSkyGardenLeaderboardRow(rows, params.Offset+idx+1)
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

// QueryMySkyGardenLeaderboardEntry fetches the viewer's own entry and unscoped rank.
func QueryMySkyGardenLeaderboardEntry(
	ctx context.Context,
	q base.DBTX,
	rawParams SkyGardenLeaderboardQuery,
	playerType string,
	playerID uuid.UUID,
) (*SkyGardenLeaderboardEntry, *apperr.AppError) {
	if q == nil || playerID == uuid.Nil || (playerType != "user" && playerType != "guest") {
		return nil, nil
	}
	params := rawParams.Normalize()
	if (params.Filter == "member" && playerType != "user") || (params.Filter == "guest" && playerType != "guest") {
		return nil, nil
	}
	mySQL := fmt.Sprintf(`SELECT %s FROM minigame_skygarden_leaderboard WHERE player_type = $1 AND player_id = $2`, skyGardenLeaderboardSelectCols)
	if modeCond := skyGardenModeFilterClause(params.Mode); modeCond != "" {
		mySQL += " AND " + modeCond
	}
	entry, err := scanSkyGardenLeaderboardRow(q.QueryRow(ctx, mySQL, playerType, playerID), 1)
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
	whereClause, _, _ := skyGardenLeaderboardWhereAndOrder(rankParams, 4)

	var rankCond string
	var args []any
	switch params.Sort {
	case "wins":
		rankCond = "(wins > $1 OR (wins = $1 AND elo_rating > $2) OR (wins = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.Wins, entry.EloRating, playerID}
	case "best_prosperity":
		rankCond = "(best_prosperity > $1 OR (best_prosperity = $1 AND elo_rating > $2) OR (best_prosperity = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.BestProsperity, entry.EloRating, playerID}
	case "total_harvests":
		rankCond = "(total_harvests > $1 OR (total_harvests = $1 AND elo_rating > $2) OR (total_harvests = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.TotalHarvests, entry.EloRating, playerID}
	case "airships_launched":
		rankCond = "(airships_launched > $1 OR (airships_launched = $1 AND elo_rating > $2) OR (airships_launched = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.AirshipsLaunched, entry.EloRating, playerID}
	case "hybrids_bred":
		rankCond = "(hybrids_bred > $1 OR (hybrids_bred = $1 AND elo_rating > $2) OR (hybrids_bred = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.HybridsBred, entry.EloRating, playerID}
	case "best_streak":
		rankCond = "(best_streak > $1 OR (best_streak = $1 AND elo_rating > $2) OR (best_streak = $1 AND elo_rating = $2 AND player_id < $3))"
		args = []any{entry.BestStreak, entry.EloRating, playerID}
	default:
		rankCond = "(elo_rating > $1 OR (elo_rating = $1 AND best_prosperity > $2) OR (elo_rating = $1 AND best_prosperity = $2 AND player_id < $3))"
		args = []any{entry.EloRating, entry.BestProsperity, playerID}
	}

	var rank int
	rankSQL := fmt.Sprintf("SELECT 1 + COUNT(*) FROM minigame_skygarden_leaderboard WHERE %s AND %s", whereClause, rankCond)
	if rErr := q.QueryRow(ctx, rankSQL, args...).Scan(&rank); rErr == nil {
		entry.Rank = rank
	}
	return &entry, nil
}

// QuerySkyGardenMatchHistory returns paginated finished Sky Garden sessions and total count.
func QuerySkyGardenMatchHistory(
	ctx context.Context,
	q base.DBTX,
	playerType string,
	playerID uuid.UUID,
	limit, offset int,
) ([]SkyGardenMatchHistoryItem, int, *apperr.AppError) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	out := []SkyGardenMatchHistoryItem{}
	if q == nil || playerID == uuid.Nil || (playerType != "user" && playerType != "guest") {
		return out, 0, nil
	}
	rows, err := q.Query(
		ctx,
		`SELECT m.id, m.room_code, m.mode, m.is_solo,
		        m.winner_name, m.winner_player_type, m.winning_score, m.duration_sec,
		        mp.seat_index, mp.placement, mp.prosperity_score, mp.final_gold, mp.garden_level,
		        mp.total_harvests, mp.rare_harvests, mp.hybrids_bred, mp.products_crafted,
		        mp.airships_launched, mp.peak_pot_level,
		        mp.elo_before, mp.elo_after, mp.elo_delta, m.finished_at,
		        COUNT(*) OVER() AS total_count
		 FROM minigame_skygarden_match_players mp
		 JOIN minigame_skygarden_matches m ON m.id = mp.match_id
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
			item       SkyGardenMatchHistoryItem
			matchID    uuid.UUID
			finishedAt time.Time
		)
		if scanErr := rows.Scan(
			&matchID, &item.RoomCode, &item.Mode, &item.IsSolo,
			&item.WinnerName, &item.WinnerPlayerType, &item.WinningScore, &item.DurationSec,
			&item.SeatIndex, &item.Placement, &item.ProsperityScore, &item.FinalGold, &item.GardenLevel,
			&item.TotalHarvests, &item.RareHarvests, &item.HybridsBred, &item.ProductsCrafted,
			&item.AirshipsLaunched, &item.PeakPotLevel,
			&item.EloBefore, &item.EloAfter, &item.EloDelta, &finishedAt,
			&total,
		); scanErr != nil {
			return out, 0, apperr.FromError(scanErr)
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
	return out, total, nil
}
