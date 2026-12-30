package minigame

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
)

// CreateGuestProfile inserts a new signed guest profile into minigame_guest_profiles.
func CreateGuestProfile(ctx context.Context, q base.DBTX, displayName string) (*GuestProfileDoc, *apperr.AppError) {
	seed := GenerateAvatarSeed()
	cleanName := SanitizeGuestDisplayName(displayName)
	if len([]rune(cleanName)) < MinGuestNameRunes {
		cleanName = GenerateDefaultGuestName(seed)
	}
	id := base.GenerateUUID()
	now := time.Now().UTC()

	doc := &GuestProfileDoc{
		ID:          id,
		DisplayName: cleanName,
		AvatarSeed:  seed,
		Stats:       &GuestStats{ELO: 1200},
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if q == nil {
		return doc, nil
	}

	err := q.QueryRow(
		ctx,
		`INSERT INTO minigame_guest_profiles (id, display_name, avatar_seed, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $4)
		 RETURNING id, display_name, avatar_seed, claimed_by_user_id, created_at, updated_at`,
		doc.ID, doc.DisplayName, doc.AvatarSeed, now,
	).Scan(&doc.ID, &doc.DisplayName, &doc.AvatarSeed, &doc.ClaimedByUserID, &doc.CreatedAt, &doc.UpdatedAt)
	if err != nil {
		return nil, apperr.FromError(err)
	}
	doc.CreatedAt = doc.CreatedAt.UTC()
	doc.UpdatedAt = doc.UpdatedAt.UTC()
	return doc, nil
}

// FindGuestProfileByID loads a guest profile and its optional leaderboard summary.
func FindGuestProfileByID(ctx context.Context, q base.DBTX, guestID uuid.UUID) (*GuestProfileDoc, *apperr.AppError) {
	if q == nil || guestID == uuid.Nil {
		return nil, nil
	}
	var doc GuestProfileDoc
	err := q.QueryRow(
		ctx,
		`SELECT id, display_name, avatar_seed, claimed_by_user_id, created_at, updated_at
		 FROM minigame_guest_profiles
		 WHERE id = $1 LIMIT 1`,
		guestID,
	).Scan(&doc.ID, &doc.DisplayName, &doc.AvatarSeed, &doc.ClaimedByUserID, &doc.CreatedAt, &doc.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.FromError(err)
	}
	doc.CreatedAt = doc.CreatedAt.UTC()
	doc.UpdatedAt = doc.UpdatedAt.UTC()

	stats := &GuestStats{ELO: 1200}
	var elo, bestScore, gamesPlayed, wins int
	lbErr := q.QueryRow(
		ctx,
		`SELECT elo, best_score, games_played, wins
		 FROM minigame_monopoly_leaderboard
		 WHERE player_type = 'guest' AND player_id = $1`,
		guestID,
	).Scan(&elo, &bestScore, &gamesPlayed, &wins)
	if lbErr == nil {
		stats.ELO = elo
		stats.BestScore = bestScore
		stats.GamesPlayed = gamesPlayed
		stats.Wins = wins
		var rank int
		if rErr := q.QueryRow(
			ctx,
			`SELECT 1 + COUNT(*)
			 FROM minigame_monopoly_leaderboard
			 WHERE games_played > 0
			   AND (elo > $1 OR (elo = $1 AND best_score > $2) OR (elo = $1 AND best_score = $2 AND player_id < $3))`,
			elo, bestScore, guestID,
		).Scan(&rank); rErr == nil {
			stats.Rank = &rank
		}
	}
	doc.Stats = stats
	return &doc, nil
}

// UpdateGuestDisplayName renames a guest profile and atomically syncs
// Monopoly, Gunny, and UNO leaderboard rows inside one transaction when backed by a pool.
func UpdateGuestDisplayName(ctx context.Context, q base.DBTX, guestID uuid.UUID, displayName string) (*GuestProfileDoc, *apperr.AppError) {
	cleanName := SanitizeGuestDisplayName(displayName)
	if len([]rune(cleanName)) < MinGuestNameRunes {
		return nil, apperr.StatusMessage(http.StatusBadRequest, "Tên hiển thị phải từ 2 đến 28 ký tự")
	}
	if q == nil {
		return &GuestProfileDoc{
			ID:          guestID,
			DisplayName: cleanName,
			AvatarSeed:  base.UUIDRandomSuffix(guestID, 8),
			Stats:       &GuestStats{ELO: 1200},
			CreatedAt:   time.Now().UTC(),
			UpdatedAt:   time.Now().UTC(),
		}, nil
	}

	execRename := func(runner base.DBTX) *apperr.AppError {
		var doc GuestProfileDoc
		err := runner.QueryRow(
			ctx,
			`UPDATE minigame_guest_profiles
			 SET display_name = $1, updated_at = NOW()
			 WHERE id = $2
			 RETURNING id, display_name, avatar_seed, claimed_by_user_id, created_at, updated_at`,
			cleanName, guestID,
		).Scan(&doc.ID, &doc.DisplayName, &doc.AvatarSeed, &doc.ClaimedByUserID, &doc.CreatedAt, &doc.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy hồ sơ khách")
		}
		if err != nil {
			return apperr.FromError(err)
		}
		if _, err := runner.Exec(
			ctx,
			`UPDATE minigame_monopoly_leaderboard
			 SET display_name = $1, updated_at = NOW()
			 WHERE player_type = 'guest' AND player_id = $2`,
			cleanName, guestID,
		); err != nil {
			return apperr.FromError(err)
		}
		if _, err := runner.Exec(
			ctx,
			`UPDATE minigame_gunny_leaderboard
			 SET display_name = $1, updated_at = NOW()
			 WHERE player_type = 'guest' AND player_id = $2`,
			cleanName, guestID,
		); err != nil {
			return apperr.FromError(err)
		}
		if _, err := runner.Exec(
			ctx,
			`UPDATE minigame_uno_leaderboard
			 SET display_name = $1, updated_at = NOW()
			 WHERE player_type = 'guest' AND player_id = $2`,
			cleanName, guestID,
		); err != nil {
			return apperr.FromError(err)
		}
		if _, err := runner.Exec(
			ctx,
			`UPDATE minigame_kittens_leaderboard
			 SET display_name = $1, updated_at = NOW()
			 WHERE player_type = 'guest' AND player_id = $2`,
			cleanName, guestID,
		); err != nil {
			return apperr.FromError(err)
		}
		if _, err := runner.Exec(
			ctx,
			`UPDATE minigame_bomber_leaderboard
			 SET display_name = $1, updated_at = NOW()
			 WHERE player_type = 'guest' AND player_id = $2`,
			cleanName, guestID,
		); err != nil {
			return apperr.FromError(err)
		}
		if err := renameLudoGuestInTx(ctx, runner, guestID, cleanName); err != nil {
			return apperr.FromError(err)
		}
		if err := renameBauCuaGuestInTx(ctx, runner, guestID, cleanName); err != nil {
			return apperr.FromError(err)
		}
		if err := renameSkyGardenGuestInTx(ctx, runner, guestID, cleanName); err != nil {
			return apperr.FromError(err)
		}
		if err := renameBoardGuestInTx(ctx, runner, guestID, cleanName); err != nil {
			return apperr.FromError(err)
		}
		return nil
	}

	if pool, ok := q.(*pgxpool.Pool); ok {
		tx, err := pool.Begin(ctx)
		if err != nil {
			return nil, apperr.FromError(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if appErr := execRename(tx); appErr != nil {
			return nil, appErr
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, apperr.FromError(err)
		}
	} else if appErr := execRename(q); appErr != nil {
		return nil, appErr
	}

	return FindGuestProfileByID(ctx, q, guestID)
}

// ClaimGuestProfileToUser atomically merges a signed guest's Monopoly stats and match history
// into an authenticated registered user's account.
func ClaimGuestProfileToUser(
	ctx context.Context,
	pool *pgxpool.Pool,
	guestID, userID uuid.UUID,
	username, displayName, avatarURL string,
) (int, *apperr.AppError) {
	if pool == nil {
		return 0, nil
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, apperr.FromError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var claimedBy *uuid.UUID
	err = tx.QueryRow(
		ctx,
		`SELECT claimed_by_user_id FROM minigame_guest_profiles WHERE id = $1 FOR UPDATE`,
		guestID,
	).Scan(&claimedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phiên khách để liên kết")
	}
	if err != nil {
		return 0, apperr.FromError(err)
	}
	if claimedBy != nil {
		if *claimedBy == userID {
			if err := tx.Commit(ctx); err != nil {
				return 0, apperr.FromError(err)
			}
			return 0, nil
		}
		return 0, apperr.StatusMessage(http.StatusConflict, "Phiên khách này đã được liên kết với tài khoản khác")
	}

	if _, err := tx.Exec(
		ctx,
		`UPDATE minigame_guest_profiles SET claimed_by_user_id = $1, updated_at = NOW() WHERE id = $2`,
		userID, guestID,
	); err != nil {
		return 0, apperr.FromError(err)
	}

	if displayName == "" {
		displayName = username
	}

	// Reassign guest match records to the registered user.
	tag, err := tx.Exec(
		ctx,
		`UPDATE minigame_monopoly_match_players
		 SET player_type = 'user', player_id = $1, display_name = $2
		 WHERE player_type = 'guest' AND player_id = $3`,
		userID, displayName, guestID,
	)
	if err != nil {
		return 0, apperr.FromError(err)
	}
	mergedGames := int(tag.RowsAffected())

	if _, err := tx.Exec(
		ctx,
		`UPDATE minigame_monopoly_matches
		 SET winner_player_type = 'user', winner_player_id = $1, winner_name = $2
		 WHERE winner_player_type = 'guest' AND winner_player_id = $3`,
		userID, displayName, guestID,
	); err != nil {
		return 0, apperr.FromError(err)
	}

	// Merge guest leaderboard stats into user's leaderboard row and remove standalone guest row.
	var (
		gELO, gPeakELO, gBest, gGames, gOffGames, gWins, gLosses, gPeakNW, gBankrupt int
		gOffELO, gOffBest, gOffWins, gOffPeakNW, gCurStreak, gBestStreak             int
		gTotal                                                                       int64
		gBestTurn                                                                    *int
		gLastPlayed                                                                  time.Time
	)
	lbErr := tx.QueryRow(
		ctx,
		`SELECT elo, peak_elo, best_score, total_score, games_played, official_games_played,
		        wins, losses, peak_net_worth, bankruptcies_inflicted, best_turn_win,
		        current_streak, best_streak, last_played_at,
		        official_elo, official_best_score, official_wins, official_peak_net_worth
		 FROM minigame_monopoly_leaderboard
		 WHERE player_type = 'guest' AND player_id = $1 FOR UPDATE`,
		guestID,
	).Scan(&gELO, &gPeakELO, &gBest, &gTotal, &gGames, &gOffGames, &gWins, &gLosses, &gPeakNW, &gBankrupt, &gBestTurn,
		&gCurStreak, &gBestStreak, &gLastPlayed,
		&gOffELO, &gOffBest, &gOffWins, &gOffPeakNW)
	if lbErr == nil {
		if mergedGames < gGames {
			mergedGames = gGames
		}
		_, err = tx.Exec(
			ctx,
			`INSERT INTO minigame_monopoly_leaderboard (
			     player_type, player_id, display_name, username, avatar_url, avatar_seed,
			     elo, peak_elo, best_score, total_score, games_played, official_games_played,
			     wins, losses, peak_net_worth, bankruptcies_inflicted, best_turn_win,
			     current_streak, best_streak, last_played_at,
			     official_elo, official_best_score, official_wins, official_peak_net_worth, updated_at
			 ) VALUES (
			     'user', $1, $2, $3, $4, '',
			     $5, $6, $7, $8, $9, $10,
			     $11, $12, $13, $14, $15,
			     $16, $17, $18,
			     $19, $20, $21, $22, NOW()
			 )
			 ON CONFLICT (player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = EXCLUDED.username,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_monopoly_leaderboard.avatar_url END,
			     elo = GREATEST(100, ROUND((
			         minigame_monopoly_leaderboard.elo * GREATEST(minigame_monopoly_leaderboard.games_played, 1) +
			         EXCLUDED.elo * GREATEST(EXCLUDED.games_played, 1)
			     )::numeric / GREATEST(minigame_monopoly_leaderboard.games_played + EXCLUDED.games_played, 1))::int),
			     peak_elo = GREATEST(
			         minigame_monopoly_leaderboard.peak_elo,
			         EXCLUDED.peak_elo,
			         ROUND((
			             minigame_monopoly_leaderboard.elo * GREATEST(minigame_monopoly_leaderboard.games_played, 1) +
			             EXCLUDED.elo * GREATEST(EXCLUDED.games_played, 1)
			         )::numeric / GREATEST(minigame_monopoly_leaderboard.games_played + EXCLUDED.games_played, 1))::int
			     ),
			     official_elo = CASE
			         WHEN EXCLUDED.official_games_played <= 0 THEN minigame_monopoly_leaderboard.official_elo
			         WHEN minigame_monopoly_leaderboard.official_games_played <= 0 THEN EXCLUDED.official_elo
			         ELSE GREATEST(100, ROUND((
			             minigame_monopoly_leaderboard.official_elo * minigame_monopoly_leaderboard.official_games_played +
			             EXCLUDED.official_elo * EXCLUDED.official_games_played
			         )::numeric / GREATEST(minigame_monopoly_leaderboard.official_games_played + EXCLUDED.official_games_played, 1))::int)
			     END,
			     best_score = GREATEST(minigame_monopoly_leaderboard.best_score, EXCLUDED.best_score),
			     official_best_score = GREATEST(minigame_monopoly_leaderboard.official_best_score, EXCLUDED.official_best_score),
			     total_score = minigame_monopoly_leaderboard.total_score + EXCLUDED.total_score,
			     games_played = minigame_monopoly_leaderboard.games_played + EXCLUDED.games_played,
			     official_games_played = minigame_monopoly_leaderboard.official_games_played + EXCLUDED.official_games_played,
			     wins = minigame_monopoly_leaderboard.wins + EXCLUDED.wins,
			     losses = minigame_monopoly_leaderboard.losses + EXCLUDED.losses,
			     official_wins = minigame_monopoly_leaderboard.official_wins + EXCLUDED.official_wins,
			     peak_net_worth = GREATEST(minigame_monopoly_leaderboard.peak_net_worth, EXCLUDED.peak_net_worth),
			     official_peak_net_worth = GREATEST(minigame_monopoly_leaderboard.official_peak_net_worth, EXCLUDED.official_peak_net_worth),
			     bankruptcies_inflicted = minigame_monopoly_leaderboard.bankruptcies_inflicted + EXCLUDED.bankruptcies_inflicted,
			     best_turn_win = CASE
			         WHEN EXCLUDED.best_turn_win IS NULL THEN minigame_monopoly_leaderboard.best_turn_win
			         WHEN minigame_monopoly_leaderboard.best_turn_win IS NULL THEN EXCLUDED.best_turn_win
			         ELSE LEAST(minigame_monopoly_leaderboard.best_turn_win, EXCLUDED.best_turn_win)
			     END,
			     current_streak = CASE
			         WHEN EXCLUDED.last_played_at > minigame_monopoly_leaderboard.last_played_at THEN EXCLUDED.current_streak
			         ELSE minigame_monopoly_leaderboard.current_streak
			     END,
			     best_streak = GREATEST(minigame_monopoly_leaderboard.best_streak, EXCLUDED.best_streak),
			     last_played_at = GREATEST(minigame_monopoly_leaderboard.last_played_at, EXCLUDED.last_played_at),
			     updated_at = NOW()`,
			userID, displayName, username, avatarURL,
			gELO, gPeakELO, gBest, gTotal, gGames, gOffGames,
			gWins, gLosses, gPeakNW, gBankrupt, gBestTurn,
			gCurStreak, gBestStreak, gLastPlayed,
			gOffELO, gOffBest, gOffWins, gOffPeakNW,
		)
		if err != nil {
			return 0, apperr.FromError(err)
		}
		if _, err := tx.Exec(
			ctx,
			`DELETE FROM minigame_monopoly_leaderboard WHERE player_type = 'guest' AND player_id = $1`,
			guestID,
		); err != nil {
			return 0, apperr.FromError(err)
		}
	} else if !errors.Is(lbErr, pgx.ErrNoRows) {
		return 0, apperr.FromError(lbErr)
	}

	// Reassign Gunny II match history and merge Gunny leaderboard rows in the same transaction.
	gunnyTag, err := tx.Exec(
		ctx,
		`UPDATE minigame_gunny_match_players
		 SET player_type = 'user', player_id = $1, display_name = $2
		 WHERE player_type = 'guest' AND player_id = $3`,
		userID, displayName, guestID,
	)
	if err != nil {
		return 0, apperr.FromError(err)
	}
	gunnyMerged := int(gunnyTag.RowsAffected())

	if _, err := tx.Exec(
		ctx,
		`UPDATE minigame_gunny_matches
		 SET winner_player_type = 'user', winner_player_id = $1, winner_name = $2
		 WHERE winner_player_type = 'guest' AND winner_player_id = $3`,
		userID, displayName, guestID,
	); err != nil {
		return 0, apperr.FromError(err)
	}

	var (
		ggELO, ggPeak, ggGames, ggWins, ggLosses, ggBoss, ggPitKOs, ggBestHit, ggBestScore int
		ggKills, ggPvPWins, ggBossRush, ggCurStreak, ggBestStreak                          int
		ggTotalDmg                                                                         int64
		ggLastPlayed                                                                       time.Time
	)
	glbErr := tx.QueryRow(
		ctx,
		`SELECT elo_rating, peak_elo, games_played, wins, losses, boss_clears,
		        total_kills, pvp_wins, boss_rush_clears,
		        total_damage, pit_kos, best_hit, best_score,
		        current_streak, best_streak, last_played_at
		 FROM minigame_gunny_leaderboard
		 WHERE player_type = 'guest' AND player_id = $1 FOR UPDATE`,
		guestID,
	).Scan(&ggELO, &ggPeak, &ggGames, &ggWins, &ggLosses, &ggBoss,
		&ggKills, &ggPvPWins, &ggBossRush,
		&ggTotalDmg, &ggPitKOs, &ggBestHit, &ggBestScore,
		&ggCurStreak, &ggBestStreak, &ggLastPlayed)
	if glbErr == nil {
		if gunnyMerged < ggGames {
			gunnyMerged = ggGames
		}
		_, err = tx.Exec(
			ctx,
			`INSERT INTO minigame_gunny_leaderboard (
			     player_type, player_id, display_name, username, avatar_url, avatar_seed,
			     elo_rating, peak_elo, games_played, wins, losses, boss_clears,
			     total_kills, pvp_wins, boss_rush_clears,
			     total_damage, pit_kos, best_hit, best_score,
			     current_streak, best_streak, last_played_at, updated_at
			 ) VALUES (
			     'user', $1, $2, $3, $4, '',
			     $5, $6, $7, $8, $9, $10,
			     $11, $12, $13,
			     $14, $15, $16, $17,
			     $18, $19, $20, NOW()
			 )
			 ON CONFLICT (player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = EXCLUDED.username,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_gunny_leaderboard.avatar_url END,
			     elo_rating = GREATEST(100, ROUND((
			         minigame_gunny_leaderboard.elo_rating * GREATEST(minigame_gunny_leaderboard.games_played, 1) +
			         EXCLUDED.elo_rating * GREATEST(EXCLUDED.games_played, 1)
			     )::numeric / GREATEST(minigame_gunny_leaderboard.games_played + EXCLUDED.games_played, 1))::int),
			     peak_elo = GREATEST(
			         minigame_gunny_leaderboard.peak_elo,
			         EXCLUDED.peak_elo,
			         ROUND((
			             minigame_gunny_leaderboard.elo_rating * GREATEST(minigame_gunny_leaderboard.games_played, 1) +
			             EXCLUDED.elo_rating * GREATEST(EXCLUDED.games_played, 1)
			         )::numeric / GREATEST(minigame_gunny_leaderboard.games_played + EXCLUDED.games_played, 1))::int
			     ),
			     games_played = minigame_gunny_leaderboard.games_played + EXCLUDED.games_played,
			     wins = minigame_gunny_leaderboard.wins + EXCLUDED.wins,
			     losses = minigame_gunny_leaderboard.losses + EXCLUDED.losses,
			     boss_clears = minigame_gunny_leaderboard.boss_clears + EXCLUDED.boss_clears,
			     total_kills = minigame_gunny_leaderboard.total_kills + EXCLUDED.total_kills,
			     pvp_wins = minigame_gunny_leaderboard.pvp_wins + EXCLUDED.pvp_wins,
			     boss_rush_clears = minigame_gunny_leaderboard.boss_rush_clears + EXCLUDED.boss_rush_clears,
			     total_damage = minigame_gunny_leaderboard.total_damage + EXCLUDED.total_damage,
			     pit_kos = minigame_gunny_leaderboard.pit_kos + EXCLUDED.pit_kos,
			     best_hit = GREATEST(minigame_gunny_leaderboard.best_hit, EXCLUDED.best_hit),
			     best_score = GREATEST(minigame_gunny_leaderboard.best_score, EXCLUDED.best_score),
			     current_streak = CASE
			         WHEN EXCLUDED.last_played_at > minigame_gunny_leaderboard.last_played_at THEN EXCLUDED.current_streak
			         ELSE minigame_gunny_leaderboard.current_streak
			     END,
			     best_streak = GREATEST(minigame_gunny_leaderboard.best_streak, EXCLUDED.best_streak),
			     last_played_at = GREATEST(minigame_gunny_leaderboard.last_played_at, EXCLUDED.last_played_at),
			     updated_at = NOW()`,
			userID, displayName, username, avatarURL,
			ggELO, ggPeak, ggGames, ggWins, ggLosses, ggBoss,
			ggKills, ggPvPWins, ggBossRush,
			ggTotalDmg, ggPitKOs, ggBestHit, ggBestScore,
			ggCurStreak, ggBestStreak, ggLastPlayed,
		)
		if err != nil {
			return 0, apperr.FromError(err)
		}
		if _, err := tx.Exec(
			ctx,
			`DELETE FROM minigame_gunny_leaderboard WHERE player_type = 'guest' AND player_id = $1`,
			guestID,
		); err != nil {
			return 0, apperr.FromError(err)
		}
	} else if !errors.Is(glbErr, pgx.ErrNoRows) {
		return 0, apperr.FromError(glbErr)
	}
	mergedGames += gunnyMerged

	unoMerged, err := claimUnoGuestInTx(ctx, tx, guestID, userID, username, displayName, avatarURL)
	if err != nil {
		return 0, apperr.FromError(err)
	}
	mergedGames += unoMerged

	kittensMerged, err := claimKittensGuestInTx(ctx, tx, guestID, userID, username, displayName, avatarURL)
	if err != nil {
		return 0, apperr.FromError(err)
	}
	mergedGames += kittensMerged

	bomberMerged, err := claimBomberGuestInTx(ctx, tx, guestID, userID, username, displayName, avatarURL)
	if err != nil {
		return 0, apperr.FromError(err)
	}
	mergedGames += bomberMerged

	ludoMerged, err := claimLudoGuestInTx(ctx, tx, guestID, userID, username, displayName, avatarURL)
	if err != nil {
		return 0, apperr.FromError(err)
	}
	mergedGames += ludoMerged

	bauCuaMerged, err := claimBauCuaGuestInTx(ctx, tx, guestID, userID, username, displayName, avatarURL)
	if err != nil {
		return 0, apperr.FromError(err)
	}
	mergedGames += bauCuaMerged

	skyGardenMerged, err := claimSkyGardenGuestInTx(ctx, tx, guestID, userID, username, displayName, avatarURL)
	if err != nil {
		return 0, apperr.FromError(err)
	}
	mergedGames += skyGardenMerged

	boardMerged, err := claimBoardGuestInTx(ctx, tx, guestID, userID, username, displayName, avatarURL)
	if err != nil {
		return 0, apperr.FromError(err)
	}
	mergedGames += boardMerged

	if err := tx.Commit(ctx); err != nil {
		return 0, apperr.FromError(err)
	}
	return mergedGames, nil
}

// LookupPlayerELOs batch-fetches current ELO ratings from minigame_monopoly_leaderboard.
func LookupPlayerELOs(ctx context.Context, q base.DBTX, keys []PlayerKey) map[PlayerKey]int {
	out := make(map[PlayerKey]int, len(keys))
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
		`SELECT player_type, player_id, elo
		 FROM minigame_monopoly_leaderboard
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
		var elo int
		if rows.Scan(&pt, &pid, &elo) == nil {
			out[PlayerKey{PlayerType: pt, PlayerID: pid}] = elo
		}
	}
	return out
}

// RecordCompletedMatch persists a finished Monopoly match, all player results, and
// atomically upserts minigame_monopoly_leaderboard for every human (registered user or guest).
func RecordCompletedMatch(ctx context.Context, pool *pgxpool.Pool, rec MatchRecordInput) *apperr.AppError {
	if pool == nil {
		return nil
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return apperr.FromError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rulesRaw := rec.RulesJSON
	if len(rulesRaw) == 0 {
		rulesRaw = []byte("{}")
	}
	verifiedRaw := rec.VerifiedResultJSON
	if len(verifiedRaw) == 0 {
		verifiedRaw = []byte("{}")
	}
	tag, err := tx.Exec(
		ctx,
		`INSERT INTO minigame_monopoly_matches (
		     id, room_code, mode, rule_mode, bot_difficulty, rules_json, verified_result_json,
		     winner_player_type, winner_player_id, winner_name,
		     total_turns, duration_seconds, created_at, finished_at
		 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		 ON CONFLICT (id) DO NOTHING`,
		rec.MatchID, rec.RoomCode, rec.Mode, rec.RuleMode, rec.BotDifficulty, rulesRaw, verifiedRaw,
		rec.WinnerPlayerType, rec.WinnerPlayerID, rec.WinnerName,
		rec.TotalTurns, rec.DurationSeconds, rec.CreatedAt.UTC(), rec.FinishedAt.UTC(),
	)
	if err != nil {
		return apperr.FromError(err)
	}
	if tag.RowsAffected() == 0 {
		// Idempotent replay guard: match was already persisted, never double-insert players or double-bump leaderboard.
		if err := tx.Commit(ctx); err != nil {
			return apperr.FromError(err)
		}
		return nil
	}

	isOfficial := 0
	if rec.RuleMode == "official" {
		isOfficial = 1
	}

	for _, pl := range rec.Players {
		if _, err := tx.Exec(
			ctx,
			`INSERT INTO minigame_monopoly_match_players (
			     id, match_id, player_type, player_id, display_name, token_id,
			     placement, net_worth, final_cash, properties_owned,
			     monopolies_count, bankruptcies_inflicted, score, elo_delta, created_at
			 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
			base.GenerateUUID(), rec.MatchID, pl.PlayerType, pl.PlayerID, pl.DisplayName, pl.TokenID,
			pl.Placement, pl.NetWorth, pl.FinalCash, pl.PropertiesOwned,
			pl.MonopoliesCount, pl.BankruptciesInflicted, pl.Score, pl.EloDelta, rec.FinishedAt.UTC(),
		); err != nil {
			return apperr.FromError(err)
		}

		if (pl.PlayerType != "user" && pl.PlayerType != "guest") || pl.PlayerID == nil || *pl.PlayerID == uuid.Nil {
			continue
		}

		winInc := 0
		lossInc := 1
		var bestTurnWin *int
		if pl.Placement == 1 {
			winInc = 1
			lossInc = 0
			if rec.TotalTurns > 0 {
				t := rec.TotalTurns
				bestTurnWin = &t
			}
		}
		initialELO := 1200 + pl.EloDelta
		if initialELO < 100 {
			initialELO = 100
		}
		initialPeak := initialELO
		if initialPeak < 1200 {
			initialPeak = 1200
		}
		initOffELO := 1200
		initOffScore := 0
		initOffWins := 0
		initOffPeakNW := 0
		offDelta := 0
		if isOfficial == 1 {
			initOffELO = initialELO
			initOffScore = pl.Score
			initOffWins = winInc
			initOffPeakNW = pl.NetWorth
			offDelta = pl.EloDelta
		}

		if _, err := tx.Exec(
			ctx,
			`INSERT INTO minigame_monopoly_leaderboard (
			     player_type, player_id, display_name, username, avatar_url, avatar_seed,
			     elo, peak_elo, best_score, total_score, games_played, official_games_played,
			     wins, losses, peak_net_worth, bankruptcies_inflicted, best_turn_win,
			     current_streak, best_streak, last_played_at,
			     official_elo, official_best_score, official_wins, official_peak_net_worth, updated_at
			 ) VALUES (
			     $1, $2, $3, $4, $5, $6,
			     $7, $8, $9, $10, 1, $11,
			     $12, $13, $14, $15, $16,
			     $12, $12, $17,
			     $19, $20, $21, $22, NOW()
			 )
			 ON CONFLICT (player_type, player_id) DO UPDATE SET
			     display_name = EXCLUDED.display_name,
			     username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE minigame_monopoly_leaderboard.username END,
			     avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE minigame_monopoly_leaderboard.avatar_url END,
			     avatar_seed = CASE WHEN EXCLUDED.avatar_seed <> '' THEN EXCLUDED.avatar_seed ELSE minigame_monopoly_leaderboard.avatar_seed END,
			     elo = GREATEST(100, minigame_monopoly_leaderboard.elo + $18),
			     peak_elo = GREATEST(
			         minigame_monopoly_leaderboard.peak_elo,
			         GREATEST(100, minigame_monopoly_leaderboard.elo + $18),
			         CASE WHEN EXCLUDED.official_games_played > 0 THEN GREATEST(100, minigame_monopoly_leaderboard.official_elo + $23) ELSE minigame_monopoly_leaderboard.official_elo END
			     ),
			     official_elo = CASE WHEN EXCLUDED.official_games_played > 0 THEN GREATEST(100, minigame_monopoly_leaderboard.official_elo + $23) ELSE minigame_monopoly_leaderboard.official_elo END,
			     best_score = GREATEST(minigame_monopoly_leaderboard.best_score, EXCLUDED.best_score),
			     official_best_score = CASE WHEN EXCLUDED.official_games_played > 0 THEN GREATEST(minigame_monopoly_leaderboard.official_best_score, EXCLUDED.official_best_score) ELSE minigame_monopoly_leaderboard.official_best_score END,
			     total_score = minigame_monopoly_leaderboard.total_score + EXCLUDED.total_score,
			     games_played = minigame_monopoly_leaderboard.games_played + 1,
			     official_games_played = minigame_monopoly_leaderboard.official_games_played + EXCLUDED.official_games_played,
			     wins = minigame_monopoly_leaderboard.wins + EXCLUDED.wins,
			     losses = minigame_monopoly_leaderboard.losses + EXCLUDED.losses,
			     official_wins = minigame_monopoly_leaderboard.official_wins + EXCLUDED.official_wins,
			     peak_net_worth = GREATEST(minigame_monopoly_leaderboard.peak_net_worth, EXCLUDED.peak_net_worth),
			     official_peak_net_worth = CASE WHEN EXCLUDED.official_games_played > 0 THEN GREATEST(minigame_monopoly_leaderboard.official_peak_net_worth, EXCLUDED.official_peak_net_worth) ELSE minigame_monopoly_leaderboard.official_peak_net_worth END,
			     bankruptcies_inflicted = minigame_monopoly_leaderboard.bankruptcies_inflicted + EXCLUDED.bankruptcies_inflicted,
			     best_turn_win = CASE
			         WHEN EXCLUDED.best_turn_win IS NULL THEN minigame_monopoly_leaderboard.best_turn_win
			         WHEN minigame_monopoly_leaderboard.best_turn_win IS NULL THEN EXCLUDED.best_turn_win
			         ELSE LEAST(minigame_monopoly_leaderboard.best_turn_win, EXCLUDED.best_turn_win)
			     END,
			     current_streak = CASE WHEN EXCLUDED.wins > 0 THEN minigame_monopoly_leaderboard.current_streak + 1 ELSE 0 END,
			     best_streak = GREATEST(
			         minigame_monopoly_leaderboard.best_streak,
			         CASE WHEN EXCLUDED.wins > 0 THEN minigame_monopoly_leaderboard.current_streak + 1 ELSE 0 END
			     ),
			     last_played_at = EXCLUDED.last_played_at,
			     updated_at = NOW()`,
			pl.PlayerType, *pl.PlayerID, pl.DisplayName, pl.Username, pl.AvatarURL, pl.AvatarSeed,
			initialELO, initialPeak, pl.Score, int64(pl.Score), isOfficial,
			winInc, lossInc, pl.NetWorth, pl.BankruptciesInflicted, bestTurnWin, rec.FinishedAt.UTC(), pl.EloDelta,
			initOffELO, initOffScore, initOffWins, initOffPeakNW, offDelta,
		); err != nil {
			return apperr.FromError(err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return apperr.FromError(err)
	}
	return nil
}

// QueryMatchHistory returns paginated finished Monopoly matches and the true total count.
func QueryMatchHistory(
	ctx context.Context,
	q base.DBTX,
	playerType string,
	playerID uuid.UUID,
	limit, offset int,
) ([]MatchHistoryItem, int, *apperr.AppError) {
	if limit <= 0 {
		limit = 15
	}
	if limit > 50 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	out := []MatchHistoryItem{}
	if q == nil || playerID == uuid.Nil || (playerType != "user" && playerType != "guest") {
		return out, 0, nil
	}

	rows, err := q.Query(
		ctx,
		`SELECT m.id, m.room_code, m.mode, m.rule_mode, m.bot_difficulty,
		        m.winner_name, m.winner_player_type, m.total_turns, m.duration_seconds,
		        mp.placement, mp.score, mp.net_worth, mp.elo_delta, mp.token_id, m.finished_at,
		        COUNT(*) OVER() AS total_count
		 FROM minigame_monopoly_match_players mp
		 JOIN minigame_monopoly_matches m ON m.id = mp.match_id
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
			item       MatchHistoryItem
			matchID    uuid.UUID
			botDiff    string
			finishedAt time.Time
		)
		if err := rows.Scan(
			&matchID, &item.RoomCode, &item.Mode, &item.RuleMode, &botDiff,
			&item.WinnerName, &item.WinnerPlayerType, &item.TotalTurns, &item.DurationSeconds,
			&item.MyPlacement, &item.MyScore, &item.MyNetWorth, &item.MyEloDelta, &item.MyTokenID, &finishedAt,
			&total,
		); err != nil {
			return out, 0, apperr.FromError(err)
		}
		item.MatchID = matchID.String()
		if botDiff != "" {
			bd := botDiff
			item.BotDifficulty = &bd
		}
		item.FinishedAt = base.FormatJSISO(finishedAt.UTC())
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return out, 0, apperr.FromError(err)
	}
	if len(out) == 0 && offset > 0 {
		_ = q.QueryRow(
			ctx,
			`SELECT COUNT(*) FROM minigame_monopoly_match_players WHERE player_type = $1 AND player_id = $2`,
			playerType, playerID,
		).Scan(&total)
	}
	return out, total, nil
}
