package db

// MinigameLeaderboardV2SchemaSQL upgrades all 6 mini-game leaderboards idempotently
// (safe on both fresh standalone databases and pre-existing shared cnc-blog databases,
// with zero hard FKs to blog users):
//   - Adds peak_elo, losses, current_streak, best_streak + pg_trgm search indexes to Monopoly and Gunny
//   - Adds total_kills, pvp_wins, boss_rush_clears to Gunny
//   - Adds classic_vn_wins, turbo_arcade_wins + lossless backfill to Ludo
//   - Adds composite (player_type, player_id, match_id) indexes on all 6 match_players tables
//     for fast EXISTS mode filtering.
const MinigameLeaderboardV2SchemaSQL = `
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_trgm') THEN
        CREATE EXTENSION IF NOT EXISTS pg_trgm;
    END IF;
END
$$;

ALTER TABLE minigame_monopoly_leaderboard
    ADD COLUMN IF NOT EXISTS peak_elo INT NOT NULL DEFAULT 1200,
    ADD COLUMN IF NOT EXISTS losses INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS current_streak INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS best_streak INT NOT NULL DEFAULT 0;

UPDATE minigame_monopoly_leaderboard
SET peak_elo = GREATEST(peak_elo, elo, official_elo, 1200),
    losses = GREATEST(losses, GREATEST(0, games_played - wins))
WHERE peak_elo < GREATEST(elo, official_elo, 1200)
   OR (games_played > wins AND losses = 0);

CREATE INDEX IF NOT EXISTS idx_minigame_monopoly_lb_display_name_trgm
    ON minigame_monopoly_leaderboard USING gin (display_name gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_minigame_monopoly_lb_username_trgm
    ON minigame_monopoly_leaderboard USING gin (username gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_minigame_monopoly_lb_best_streak
    ON minigame_monopoly_leaderboard (best_streak DESC, elo DESC, player_id ASC);

ALTER TABLE minigame_gunny_leaderboard
    ADD COLUMN IF NOT EXISTS peak_elo INT NOT NULL DEFAULT 1200,
    ADD COLUMN IF NOT EXISTS losses INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS current_streak INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS best_streak INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS total_kills INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS pvp_wins INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS boss_rush_clears INT NOT NULL DEFAULT 0;

UPDATE minigame_gunny_leaderboard
SET peak_elo = GREATEST(peak_elo, elo_rating, 1200),
    losses = GREATEST(losses, GREATEST(0, games_played - wins))
WHERE peak_elo < GREATEST(elo_rating, 1200)
   OR (games_played > wins AND losses = 0);

UPDATE minigame_gunny_leaderboard lb
SET total_kills = COALESCE((
        SELECT SUM(mp.kills)
        FROM minigame_gunny_match_players mp
        WHERE mp.player_type = lb.player_type
          AND mp.player_id = lb.player_id
          AND NOT mp.is_bot
    ), 0),
    pvp_wins = COALESCE((
        SELECT COUNT(*)
        FROM minigame_gunny_match_players mp
        JOIN minigame_gunny_matches m ON m.id = mp.match_id
        WHERE mp.player_type = lb.player_type
          AND mp.player_id = lb.player_id
          AND NOT mp.is_bot
          AND mp.placement = 1
          AND m.mode IN ('solo_pvp', 'online_pvp')
    ), 0),
    boss_rush_clears = COALESCE((
        SELECT COUNT(*)
        FROM minigame_gunny_match_players mp
        JOIN minigame_gunny_matches m ON m.id = mp.match_id
        WHERE mp.player_type = lb.player_type
          AND mp.player_id = lb.player_id
          AND NOT mp.is_bot
          AND mp.placement = 1
          AND m.pve_mode = 'boss_rush'
    ), 0)
WHERE lb.games_played > 0
  AND lb.total_kills = 0
  AND lb.pvp_wins = 0
  AND lb.boss_rush_clears = 0;

CREATE INDEX IF NOT EXISTS idx_minigame_gunny_lb_display_name_trgm
    ON minigame_gunny_leaderboard USING gin (display_name gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_minigame_gunny_lb_username_trgm
    ON minigame_gunny_leaderboard USING gin (username gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_minigame_gunny_lb_total_kills
    ON minigame_gunny_leaderboard (total_kills DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_gunny_lb_best_streak
    ON minigame_gunny_leaderboard (best_streak DESC, elo_rating DESC, player_id ASC);

ALTER TABLE minigame_ludo_leaderboard
    ADD COLUMN IF NOT EXISTS classic_vn_wins INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS turbo_arcade_wins INT NOT NULL DEFAULT 0;

UPDATE minigame_ludo_leaderboard lb
SET classic_vn_wins = COALESCE((
        SELECT COUNT(*)
        FROM minigame_ludo_match_players mp
        JOIN minigame_ludo_matches m ON m.id = mp.match_id
        WHERE mp.player_type = lb.player_type
          AND mp.player_id = lb.player_id
          AND NOT mp.is_bot
          AND mp.placement = 1
          AND m.mode = 'classic_vn'
    ), 0),
    turbo_arcade_wins = COALESCE((
        SELECT COUNT(*)
        FROM minigame_ludo_match_players mp
        JOIN minigame_ludo_matches m ON m.id = mp.match_id
        WHERE mp.player_type = lb.player_type
          AND mp.player_id = lb.player_id
          AND NOT mp.is_bot
          AND mp.placement = 1
          AND m.mode = 'turbo_arcade'
    ), 0)
WHERE lb.wins > 0
  AND lb.classic_vn_wins = 0
  AND lb.turbo_arcade_wins = 0;

CREATE INDEX IF NOT EXISTS idx_minigame_monopoly_mp_player_match
    ON minigame_monopoly_match_players (player_type, player_id, match_id)
    WHERE player_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_minigame_gunny_mp_player_match
    ON minigame_gunny_match_players (player_type, player_id, match_id)
    WHERE player_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_minigame_uno_mp_player_match
    ON minigame_uno_match_players (player_type, player_id, match_id)
    WHERE player_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_minigame_kittens_mp_player_match
    ON minigame_kittens_match_players (player_type, player_id, match_id)
    WHERE player_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_mp_player_match
    ON minigame_bomber_match_players (player_type, player_id, match_id)
    WHERE player_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_minigame_ludo_mp_player_match
    ON minigame_ludo_match_players (player_type, player_id, match_id)
    WHERE player_id IS NOT NULL;
`
