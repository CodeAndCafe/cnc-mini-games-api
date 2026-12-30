package db

// MinigameSkyGardenSchemaSQL creates the PostgreSQL tables, covering btree indexes, and pg_trgm
// search indexes for Vuon May (skygarden) idempotently with RFC 9562 UUID v7 defaults
// and zero hard FKs to blog users.
const MinigameSkyGardenSchemaSQL = `
CREATE TABLE IF NOT EXISTS minigame_skygarden_gardens (
    player_type TEXT NOT NULL CHECK (player_type IN ('user', 'guest')),
    player_id UUID NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    avatar_seed TEXT NOT NULL DEFAULT '',
    level INT NOT NULL DEFAULT 1,
    unlocked_tiers INT NOT NULL DEFAULT 1,
    prosperity_score INT NOT NULL DEFAULT 0,
    state_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (player_type, player_id)
);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_gardens_prosperity
    ON minigame_skygarden_gardens (prosperity_score DESC, updated_at DESC);

CREATE TABLE IF NOT EXISTS minigame_skygarden_matches (
    id UUID PRIMARY KEY DEFAULT cnc_uuidv7(),
    room_code TEXT NOT NULL DEFAULT '',
    mode TEXT NOT NULL CHECK (mode IN ('zen_garden', 'harvest_festival', 'coop_beanstalk')),
    is_solo BOOLEAN NOT NULL DEFAULT FALSE,
    winner_player_type TEXT NOT NULL DEFAULT '',
    winner_player_id UUID NULL,
    winner_name TEXT NOT NULL DEFAULT '',
    winning_score INT NOT NULL DEFAULT 0,
    duration_sec INT NOT NULL DEFAULT 0,
    verified_result_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_matches_finished
    ON minigame_skygarden_matches (finished_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS minigame_skygarden_match_players (
    id UUID PRIMARY KEY DEFAULT cnc_uuidv7(),
    match_id UUID NOT NULL REFERENCES minigame_skygarden_matches(id) ON DELETE CASCADE,
    seat_index INT NOT NULL DEFAULT 0,
    player_type TEXT NOT NULL CHECK (player_type IN ('user', 'guest', 'bot')),
    player_id UUID NULL,
    display_name TEXT NOT NULL,
    placement INT NOT NULL DEFAULT 1,
    prosperity_score INT NOT NULL DEFAULT 0,
    final_gold INT NOT NULL DEFAULT 0,
    garden_level INT NOT NULL DEFAULT 1,
    total_harvests INT NOT NULL DEFAULT 0,
    rare_harvests INT NOT NULL DEFAULT 0,
    hybrids_bred INT NOT NULL DEFAULT 0,
    products_crafted INT NOT NULL DEFAULT 0,
    airships_launched INT NOT NULL DEFAULT 0,
    peak_pot_level INT NOT NULL DEFAULT 0,
    elo_before INT NOT NULL DEFAULT 1200,
    elo_after INT NOT NULL DEFAULT 1200,
    elo_delta INT NOT NULL DEFAULT 0,
    is_bot BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_match_players_match
    ON minigame_skygarden_match_players (match_id, placement ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_match_players_player
    ON minigame_skygarden_match_players (player_type, player_id, created_at DESC)
    WHERE player_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_mp_player_match
    ON minigame_skygarden_match_players (player_type, player_id, match_id)
    WHERE player_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS minigame_skygarden_leaderboard (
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
    best_prosperity INT NOT NULL DEFAULT 0,
    total_harvests BIGINT NOT NULL DEFAULT 0,
    rare_harvests INT NOT NULL DEFAULT 0,
    hybrids_bred INT NOT NULL DEFAULT 0,
    products_crafted INT NOT NULL DEFAULT 0,
    airships_launched INT NOT NULL DEFAULT 0,
    peak_pot_level INT NOT NULL DEFAULT 0,
    zen_sessions INT NOT NULL DEFAULT 0,
    festival_wins INT NOT NULL DEFAULT 0,
    coop_clears INT NOT NULL DEFAULT 0,
    last_played_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (player_type, player_id)
);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_lb_elo
    ON minigame_skygarden_leaderboard (elo_rating DESC, best_prosperity DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_lb_wins
    ON minigame_skygarden_leaderboard (wins DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_lb_prosperity
    ON minigame_skygarden_leaderboard (best_prosperity DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_lb_harvests
    ON minigame_skygarden_leaderboard (total_harvests DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_lb_airships
    ON minigame_skygarden_leaderboard (airships_launched DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_lb_type_elo
    ON minigame_skygarden_leaderboard (player_type, elo_rating DESC, best_prosperity DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_lb_display_name_trgm
    ON minigame_skygarden_leaderboard USING gin (display_name gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_minigame_skygarden_lb_username_trgm
    ON minigame_skygarden_leaderboard USING gin (username gin_trgm_ops);

ALTER TABLE minigame_skygarden_matches ALTER COLUMN id SET DEFAULT cnc_uuidv7();
ALTER TABLE minigame_skygarden_match_players ALTER COLUMN id SET DEFAULT cnc_uuidv7();
`
