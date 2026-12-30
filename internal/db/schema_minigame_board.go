package db

// MinigameBoardSchemaSQL creates the unified parameterized PostgreSQL schema for all 4
// Luxury 2027 Board Games (chess, xiangqi, domino, go). Uses cnc_uuidv7() and pg_trgm
// indexes with zero hard foreign keys to blog users.
const MinigameBoardSchemaSQL = `
CREATE TABLE IF NOT EXISTS minigame_board_rooms (
	id UUID PRIMARY KEY DEFAULT cnc_uuidv7(),
	game_type TEXT NOT NULL CHECK (game_type IN ('chess', 'xiangqi', 'domino', 'go')),
	room_code TEXT NOT NULL,
	room_name TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'waiting',
	host_actor_id TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT '',
	board_theme TEXT NOT NULL DEFAULT '',
	ai_difficulty TEXT NOT NULL DEFAULT 'medium',
	max_players INT NOT NULL DEFAULT 2,
	config_json JSONB NOT NULL DEFAULT '{}'::jsonb,
	created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_minigame_board_rooms_game_status
	ON minigame_board_rooms (game_type, status, updated_at DESC);

CREATE TABLE IF NOT EXISTS minigame_board_matches (
	id UUID PRIMARY KEY DEFAULT cnc_uuidv7(),
	game_type TEXT NOT NULL CHECK (game_type IN ('chess', 'xiangqi', 'domino', 'go')),
	room_code TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT '',
	board_theme TEXT NOT NULL DEFAULT '',
	ai_difficulty TEXT NOT NULL DEFAULT 'medium',
	winner_player_type TEXT NOT NULL DEFAULT 'draw',
	winner_player_id UUID NULL,
	winner_name TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL DEFAULT '',
	summary_text TEXT NOT NULL DEFAULT '',
	duration_seconds INT NOT NULL DEFAULT 0,
	outcome_json JSONB NOT NULL DEFAULT '{}'::jsonb,
	created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
	finished_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_minigame_board_matches_game_finished
	ON minigame_board_matches (game_type, finished_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS minigame_board_match_players (
	id UUID PRIMARY KEY DEFAULT cnc_uuidv7(),
	match_id UUID NOT NULL REFERENCES minigame_board_matches(id) ON DELETE CASCADE,
	game_type TEXT NOT NULL CHECK (game_type IN ('chess', 'xiangqi', 'domino', 'go')),
	seat_index INT NOT NULL DEFAULT 0,
	player_type TEXT NOT NULL DEFAULT 'guest',
	player_id UUID NULL,
	display_name TEXT NOT NULL DEFAULT '',
	username TEXT NOT NULL DEFAULT '',
	avatar_url TEXT NOT NULL DEFAULT '',
	avatar_seed TEXT NOT NULL DEFAULT '',
	seat_side TEXT NOT NULL DEFAULT '',
	placement INT NOT NULL DEFAULT 2,
	score INT NOT NULL DEFAULT 0,
	elo_before INT NOT NULL DEFAULT 1200,
	elo_after INT NOT NULL DEFAULT 1200,
	elo_delta INT NOT NULL DEFAULT 0,
	won BOOLEAN NOT NULL DEFAULT FALSE,
	draw BOOLEAN NOT NULL DEFAULT FALSE,
	created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_minigame_board_mp_player_match
	ON minigame_board_match_players (game_type, player_type, player_id, match_id);

CREATE TABLE IF NOT EXISTS minigame_board_stats (
	game_type TEXT NOT NULL CHECK (game_type IN ('chess', 'xiangqi', 'domino', 'go')),
	player_type TEXT NOT NULL CHECK (player_type IN ('user', 'guest')),
	player_id UUID NOT NULL,
	display_name TEXT NOT NULL DEFAULT '',
	username TEXT NOT NULL DEFAULT '',
	avatar_url TEXT NOT NULL DEFAULT '',
	avatar_seed TEXT NOT NULL DEFAULT '',
	elo_rating INT NOT NULL DEFAULT 1200,
	peak_elo INT NOT NULL DEFAULT 1200,
	games_played INT NOT NULL DEFAULT 0,
	wins INT NOT NULL DEFAULT 0,
	losses INT NOT NULL DEFAULT 0,
	draws INT NOT NULL DEFAULT 0,
	current_streak INT NOT NULL DEFAULT 0,
	best_streak INT NOT NULL DEFAULT 0,
	best_score INT NOT NULL DEFAULT 0,
	last_played_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
	PRIMARY KEY (game_type, player_type, player_id)
);

CREATE INDEX IF NOT EXISTS idx_minigame_board_stats_elo
	ON minigame_board_stats (game_type, elo_rating DESC, wins DESC, games_played DESC);

CREATE INDEX IF NOT EXISTS idx_minigame_board_stats_display_name_trgm
	ON minigame_board_stats USING GIN (LOWER(display_name) gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_minigame_board_stats_username_trgm
	ON minigame_board_stats USING GIN (LOWER(username) gin_trgm_ops);
`
