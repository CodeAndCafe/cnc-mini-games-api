package db

// MinigameBomberSchemaSQL creates the PostgreSQL tables, covering btree indexes, and pg_trgm
// search indexes for Dat Boom Dai Chien HD (bomber) idempotently with RFC 9562 UUID v7 defaults.
const MinigameBomberSchemaSQL = `
CREATE TABLE IF NOT EXISTS minigame_bomber_matches (
    id UUID PRIMARY KEY DEFAULT cnc_uuidv7(),
    room_code TEXT NOT NULL DEFAULT '',
    mode TEXT NOT NULL CHECK (mode IN ('campaign', 'survival', 'ai_battle', 'online_pvp', 'online_mixed')),
    map_id TEXT NOT NULL DEFAULT 'cafe_plaza',
    stage_reached INT NOT NULL DEFAULT 1,
    winner_player_type TEXT NOT NULL DEFAULT '',
    winner_player_id UUID NULL,
    winner_name TEXT NOT NULL DEFAULT '',
    duration_sec INT NOT NULL DEFAULT 0,
    verified_result_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_matches_finished
    ON minigame_bomber_matches (finished_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS minigame_bomber_match_players (
    id UUID PRIMARY KEY DEFAULT cnc_uuidv7(),
    match_id UUID NOT NULL REFERENCES minigame_bomber_matches(id) ON DELETE CASCADE,
    seat_index INT NOT NULL DEFAULT 0,
    player_type TEXT NOT NULL CHECK (player_type IN ('user', 'guest', 'bot')),
    player_id UUID NULL,
    display_name TEXT NOT NULL,
    character_id TEXT NOT NULL DEFAULT 'classic',
    placement INT NOT NULL DEFAULT 1,
    score INT NOT NULL DEFAULT 0,
    kills INT NOT NULL DEFAULT 0,
    monsters_killed INT NOT NULL DEFAULT 0,
    crates_broken INT NOT NULL DEFAULT 0,
    powerups_collected INT NOT NULL DEFAULT 0,
    stage_cleared INT NOT NULL DEFAULT 0,
    boss_killed BOOLEAN NOT NULL DEFAULT FALSE,
    easter_eggs_found INT NOT NULL DEFAULT 0,
    elo_before INT NOT NULL DEFAULT 1200,
    elo_after INT NOT NULL DEFAULT 1200,
    elo_delta INT NOT NULL DEFAULT 0,
    is_bot BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_match_players_match
    ON minigame_bomber_match_players (match_id, placement ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_match_players_player
    ON minigame_bomber_match_players (player_type, player_id, created_at DESC)
    WHERE player_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS minigame_bomber_leaderboard (
    player_type TEXT NOT NULL CHECK (player_type IN ('user', 'guest')),
    player_id UUID NOT NULL,
    display_name TEXT NOT NULL,
    username TEXT NOT NULL DEFAULT '',
    avatar_seed TEXT NOT NULL DEFAULT '',
    avatar_url TEXT NOT NULL DEFAULT '',
    elo_rating INT NOT NULL DEFAULT 1200,
    peak_elo INT NOT NULL DEFAULT 1200,
    matches_played INT NOT NULL DEFAULT 0,
    wins INT NOT NULL DEFAULT 0,
    losses INT NOT NULL DEFAULT 0,
    campaign_best_stage INT NOT NULL DEFAULT 0,
    campaign_clears INT NOT NULL DEFAULT 0,
    survival_best_score INT NOT NULL DEFAULT 0,
    best_score INT NOT NULL DEFAULT 0,
    total_kills INT NOT NULL DEFAULT 0,
    boss_kills INT NOT NULL DEFAULT 0,
    easter_eggs_total INT NOT NULL DEFAULT 0,
    current_streak INT NOT NULL DEFAULT 0,
    best_streak INT NOT NULL DEFAULT 0,
    last_played_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (player_type, player_id)
);

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_lb_elo
    ON minigame_bomber_leaderboard (elo_rating DESC, wins DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_lb_wins
    ON minigame_bomber_leaderboard (wins DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_lb_score
    ON minigame_bomber_leaderboard (best_score DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_lb_stage
    ON minigame_bomber_leaderboard (campaign_best_stage DESC, best_score DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_lb_kills
    ON minigame_bomber_leaderboard (total_kills DESC, elo_rating DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_lb_type_elo
    ON minigame_bomber_leaderboard (player_type, elo_rating DESC, wins DESC, player_id ASC);

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_lb_display_name_trgm
    ON minigame_bomber_leaderboard USING gin (display_name gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_minigame_bomber_lb_username_trgm
    ON minigame_bomber_leaderboard USING gin (username gin_trgm_ops);

ALTER TABLE minigame_bomber_matches ALTER COLUMN id SET DEFAULT cnc_uuidv7();
ALTER TABLE minigame_bomber_match_players ALTER COLUMN id SET DEFAULT cnc_uuidv7();
`
