package db

// MinigameBauCuaSchemaSQL creates the PostgreSQL tables, covering btree indexes, and pg_trgm
// search indexes for Bau Cua Tom Ca 3D (baucua) idempotently with RFC 9562 UUID v7 defaults
// and zero hard FKs to blog users.
const MinigameBauCuaSchemaSQL = `
CREATE TABLE IF NOT EXISTS minigame_baucua_matches (
    id UUID PRIMARY KEY DEFAULT cnc_uuidv7(),
    room_code TEXT NOT NULL DEFAULT '',
    mode TEXT NOT NULL CHECK (mode IN ('classic_tet', 'festival_chaos', 'dealer_duel')),
    is_solo BOOLEAN NOT NULL DEFAULT FALSE,
    rounds_played INT NOT NULL DEFAULT 0,
    winner_player_type TEXT NOT NULL DEFAULT '',
    winner_player_id UUID NULL,
    winner_name TEXT NOT NULL DEFAULT '',
    winning_coins INT NOT NULL DEFAULT 0,
    duration_sec INT NOT NULL DEFAULT 0,
    verified_result_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_matches_finished
    ON minigame_baucua_matches (finished_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS minigame_baucua_match_players (
    id UUID PRIMARY KEY DEFAULT cnc_uuidv7(),
    match_id UUID NOT NULL REFERENCES minigame_baucua_matches(id) ON DELETE CASCADE,
    seat_index INT NOT NULL DEFAULT 0,
    player_type TEXT NOT NULL CHECK (player_type IN ('user', 'guest', 'bot')),
    player_id UUID NULL,
    display_name TEXT NOT NULL,
    placement INT NOT NULL DEFAULT 1,
    final_coins INT NOT NULL DEFAULT 0,
    starting_coins INT NOT NULL DEFAULT 1000,
    rescues_used INT NOT NULL DEFAULT 0,
    net_profit INT NOT NULL DEFAULT 0,
    rounds_won INT NOT NULL DEFAULT 0,
    triple_hits INT NOT NULL DEFAULT 0,
    jackpots_won INT NOT NULL DEFAULT 0,
    dealer_wins INT NOT NULL DEFAULT 0,
    best_round_gain INT NOT NULL DEFAULT 0,
    elo_before INT NOT NULL DEFAULT 1200,
    elo_after INT NOT NULL DEFAULT 1200,
    elo_delta INT NOT NULL DEFAULT 0,
    is_bot BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_match_players_match
    ON minigame_baucua_match_players (match_id, placement ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_match_players_player
    ON minigame_baucua_match_players (player_type, player_id, created_at DESC)
    WHERE player_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_mp_player_match
    ON minigame_baucua_match_players (player_type, player_id, match_id)
    WHERE player_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS minigame_baucua_leaderboard (
    player_type TEXT NOT NULL CHECK (player_type IN ('user', 'guest')),
    player_id UUID NOT NULL,
    display_name TEXT NOT NULL,
    username TEXT NOT NULL DEFAULT '',
    avatar_seed TEXT NOT NULL DEFAULT '',
    avatar_url TEXT NOT NULL DEFAULT '',
    elo_rating INT NOT NULL DEFAULT 1200,
    peak_elo INT NOT NULL DEFAULT 1200,
    games_played INT NOT NULL DEFAULT 0,
    wins INT NOT NULL DEFAULT 0,
    losses INT NOT NULL DEFAULT 0,
    current_streak INT NOT NULL DEFAULT 0,
    best_streak INT NOT NULL DEFAULT 0,
    best_coins INT NOT NULL DEFAULT 0,
    total_profit BIGINT NOT NULL DEFAULT 0,
    triple_hits INT NOT NULL DEFAULT 0,
    jackpots_won INT NOT NULL DEFAULT 0,
    dealer_wins INT NOT NULL DEFAULT 0,
    classic_wins INT NOT NULL DEFAULT 0,
    festival_wins INT NOT NULL DEFAULT 0,
    dealer_duel_wins INT NOT NULL DEFAULT 0,
    last_played_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (player_type, player_id)
);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_lb_elo
    ON minigame_baucua_leaderboard (elo_rating DESC, best_coins DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_lb_wins
    ON minigame_baucua_leaderboard (wins DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_lb_best_coins
    ON minigame_baucua_leaderboard (best_coins DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_lb_total_profit
    ON minigame_baucua_leaderboard (total_profit DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_lb_triple_hits
    ON minigame_baucua_leaderboard (triple_hits DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_lb_jackpots_won
    ON minigame_baucua_leaderboard (jackpots_won DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_lb_type_elo
    ON minigame_baucua_leaderboard (player_type, elo_rating DESC, best_coins DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_lb_display_name_trgm
    ON minigame_baucua_leaderboard USING gin (display_name gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_minigame_baucua_lb_username_trgm
    ON minigame_baucua_leaderboard USING gin (username gin_trgm_ops);

ALTER TABLE minigame_baucua_matches ALTER COLUMN id SET DEFAULT cnc_uuidv7();
ALTER TABLE minigame_baucua_match_players ALTER COLUMN id SET DEFAULT cnc_uuidv7();
`
