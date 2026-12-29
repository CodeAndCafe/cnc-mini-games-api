package db

// BaseSchemaSQL initializes standalone or shared PostgreSQL primitives for cnc-mini-games-api:
// schema_migrations tracking, pg_trgm extension for leaderboard trigram search, and
// RFC 9562 UUID v7 generator cnc_uuidv7() (preserving any existing definition on shared DBs).
const BaseSchemaSQL = `
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_trgm') THEN
        CREATE EXTENSION IF NOT EXISTS pg_trgm;
    END IF;
END
$$;

CREATE TABLE IF NOT EXISTS schema_migrations (
    version TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

DO $$
BEGIN
    IF to_regprocedure('cnc_uuidv7(timestamp with time zone)') IS NULL THEN
        CREATE FUNCTION cnc_uuidv7(ts TIMESTAMPTZ DEFAULT clock_timestamp())
        RETURNS UUID
        LANGUAGE sql
        VOLATILE
        AS $fn$
            WITH ms AS (
                SELECT
                    LEAST(
                        GREATEST(floor(extract(epoch FROM COALESCE(ts, clock_timestamp())) * 1000)::bigint, 0),
                        281474976710655::bigint
                    ) AS val,
                    uuid_send(gen_random_uuid()) AS rnd
            ),
            patched AS (
                SELECT overlay(
                    rnd
                    placing substring(int8send(val) FROM 3 FOR 6)
                    from 1 for 6
                ) AS b
                FROM ms
            )
            SELECT encode(
                set_byte(
                    set_byte(b, 6, (get_byte(b, 6) & 15) | 112),
                    8, (get_byte(b, 8) & 63) | 128
                ),
                'hex'
            )::uuid
            FROM patched;
        $fn$;
    END IF;
END
$$;
`

// MinigameHardeningSchemaSQL applies v2 verifier & index enhancements idempotently
// on both fresh standalone databases and pre-existing shared cnc-blog PostgreSQL databases:
// - Ensures pg_trgm extension exists
// - Adds verified_result_json audit column on all 4 match tables
// - Adds & backfills Official vs House Rule Monopoly leaderboard separation columns + index
// - Adds pg_trgm GIN indexes on UNO & Exploding Kittens display_name/username search
const MinigameHardeningSchemaSQL = `
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_trgm') THEN
        CREATE EXTENSION IF NOT EXISTS pg_trgm;
    END IF;
END
$$;

ALTER TABLE minigame_monopoly_matches
    ADD COLUMN IF NOT EXISTS verified_result_json JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE minigame_gunny_matches
    ADD COLUMN IF NOT EXISTS verified_result_json JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE minigame_uno_matches
    ADD COLUMN IF NOT EXISTS verified_result_json JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE minigame_kittens_matches
    ADD COLUMN IF NOT EXISTS verified_result_json JSONB NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE minigame_monopoly_leaderboard
    ADD COLUMN IF NOT EXISTS official_elo INT NOT NULL DEFAULT 1200,
    ADD COLUMN IF NOT EXISTS official_best_score INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS official_wins INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS official_peak_net_worth INT NOT NULL DEFAULT 0;

UPDATE minigame_monopoly_leaderboard
SET official_elo = elo,
    official_best_score = best_score,
    official_wins = wins,
    official_peak_net_worth = peak_net_worth
WHERE official_games_played > 0
  AND official_best_score = 0
  AND official_wins = 0
  AND official_peak_net_worth = 0
  AND (best_score > 0 OR wins > 0 OR peak_net_worth > 0 OR elo <> 1200);

CREATE INDEX IF NOT EXISTS idx_minigame_lb_official_elo
    ON minigame_monopoly_leaderboard (official_elo DESC, official_best_score DESC, player_id ASC)
    WHERE official_games_played > 0;

CREATE INDEX IF NOT EXISTS idx_minigame_uno_lb_display_name_trgm
    ON minigame_uno_leaderboard USING gin (display_name gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_minigame_uno_lb_username_trgm
    ON minigame_uno_leaderboard USING gin (username gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_minigame_kittens_lb_display_name_trgm
    ON minigame_kittens_leaderboard USING gin (display_name gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_minigame_kittens_lb_username_trgm
    ON minigame_kittens_leaderboard USING gin (username gin_trgm_ops);
`
