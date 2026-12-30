package db

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestStandaloneSchemasHaveNoBlogUsersFKAndIncludeTrigramIndexes(t *testing.T) {
	if !strings.Contains(BaseSchemaSQL, "cnc_uuidv7") {
		t.Fatal("BaseSchemaSQL must define cnc_uuidv7()")
	}
	if !strings.Contains(BaseSchemaSQL, "pg_trgm") {
		t.Fatal("BaseSchemaSQL must enable pg_trgm extension")
	}
	if strings.Contains(MinigameSchemaSQL, "REFERENCES users(") {
		t.Fatal("MinigameSchemaSQL must NOT have a hard FK to blog users table")
	}
	if strings.Contains(MinigameBomberSchemaSQL, "REFERENCES users(") {
		t.Fatal("MinigameBomberSchemaSQL must NOT have a hard FK to blog users table")
	}
	if strings.Contains(MinigameLudoSchemaSQL, "REFERENCES users(") {
		t.Fatal("MinigameLudoSchemaSQL must NOT have a hard FK to blog users table")
	}
	for _, want := range []string{
		"minigame_ludo_matches",
		"minigame_ludo_match_players",
		"minigame_ludo_leaderboard",
		"verified_result_json",
		"idx_minigame_ludo_lb_elo",
		"idx_minigame_ludo_lb_display_name_trgm",
		"idx_minigame_ludo_lb_username_trgm",
	} {
		if !strings.Contains(MinigameLudoSchemaSQL, want) {
			t.Errorf("MinigameLudoSchemaSQL missing %q", want)
		}
	}
	for _, want := range []string{
		"minigame_bomber_matches",
		"minigame_bomber_match_players",
		"minigame_bomber_leaderboard",
		"verified_result_json",
		"idx_minigame_bomber_lb_elo",
		"idx_minigame_bomber_lb_display_name_trgm",
		"idx_minigame_bomber_lb_username_trgm",
	} {
		if !strings.Contains(MinigameBomberSchemaSQL, want) {
			t.Errorf("MinigameBomberSchemaSQL missing %q", want)
		}
	}
	for _, want := range []string{
		"pve_mode",
		"pvp_format",
		"idx_minigame_gunny_matches_pve_mode",
	} {
		if !strings.Contains(MinigameGunnyV2SchemaSQL, want) {
			t.Errorf("MinigameGunnyV2SchemaSQL missing %q", want)
		}
	}
	if strings.Contains(MinigameBauCuaSchemaSQL, "REFERENCES users(") {
		t.Fatal("MinigameBauCuaSchemaSQL must NOT have a hard FK to blog users table")
	}
	if strings.Contains(MinigameSkyGardenSchemaSQL, "REFERENCES users(") {
		t.Fatal("MinigameSkyGardenSchemaSQL must NOT have a hard FK to blog users table")
	}
	if strings.Contains(MinigameBoardSchemaSQL, "REFERENCES users(") {
		t.Fatal("MinigameBoardSchemaSQL must NOT have a hard FK to blog users table")
	}
	for _, want := range []string{
		"minigame_board_rooms",
		"minigame_board_matches",
		"minigame_board_match_players",
		"minigame_board_stats",
		"idx_minigame_board_stats_elo",
		"idx_minigame_board_stats_display_name_trgm",
		"idx_minigame_board_stats_username_trgm",
		"idx_minigame_board_mp_player_match",
	} {
		if !strings.Contains(MinigameBoardSchemaSQL, want) {
			t.Errorf("MinigameBoardSchemaSQL missing %q", want)
		}
	}
	for _, want := range []string{
		"minigame_skygarden_gardens",
		"minigame_skygarden_matches",
		"minigame_skygarden_match_players",
		"minigame_skygarden_leaderboard",
		"verified_result_json",
		"idx_minigame_skygarden_lb_elo",
		"idx_minigame_skygarden_lb_display_name_trgm",
		"idx_minigame_skygarden_lb_username_trgm",
		"idx_minigame_skygarden_mp_player_match",
	} {
		if !strings.Contains(MinigameSkyGardenSchemaSQL, want) {
			t.Errorf("MinigameSkyGardenSchemaSQL missing %q", want)
		}
	}
	for _, want := range []string{
		"minigame_baucua_matches",
		"minigame_baucua_match_players",
		"minigame_baucua_leaderboard",
		"verified_result_json",
		"idx_minigame_baucua_lb_elo",
		"idx_minigame_baucua_lb_display_name_trgm",
		"idx_minigame_baucua_lb_username_trgm",
		"idx_minigame_baucua_mp_player_match",
	} {
		if !strings.Contains(MinigameBauCuaSchemaSQL, want) {
			t.Errorf("MinigameBauCuaSchemaSQL missing %q", want)
		}
	}
	if strings.Contains(MinigameLeaderboardV2SchemaSQL, "REFERENCES users(") {
		t.Fatal("MinigameLeaderboardV2SchemaSQL must NOT have a hard FK to blog users table")
	}
	for _, want := range []string{
		"idx_minigame_monopoly_lb_display_name_trgm",
		"idx_minigame_monopoly_lb_username_trgm",
		"idx_minigame_gunny_lb_display_name_trgm",
		"idx_minigame_gunny_lb_username_trgm",
		"total_kills",
		"pvp_wins",
		"boss_rush_clears",
		"classic_vn_wins",
		"turbo_arcade_wins",
		"idx_minigame_monopoly_mp_player_match",
		"idx_minigame_gunny_mp_player_match",
		"idx_minigame_uno_mp_player_match",
		"idx_minigame_kittens_mp_player_match",
		"idx_minigame_bomber_mp_player_match",
		"idx_minigame_ludo_mp_player_match",
	} {
		if !strings.Contains(MinigameLeaderboardV2SchemaSQL, want) {
			t.Errorf("MinigameLeaderboardV2SchemaSQL missing %q", want)
		}
	}
	for _, want := range []string{
		"idx_minigame_uno_lb_display_name_trgm",
		"idx_minigame_uno_lb_username_trgm",
		"idx_minigame_kittens_lb_display_name_trgm",
		"idx_minigame_kittens_lb_username_trgm",
		"official_elo",
		"verified_result_json",
	} {
		if !strings.Contains(MinigameHardeningSchemaSQL, want) {
			t.Errorf("MinigameHardeningSchemaSQL missing %q", want)
		}
	}
}

func openTestPGConn(t *testing.T) (context.Context, *PgPool, func()) {
	t.Helper()
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		dbURL = "postgres://cnc_blog:cnc_blog_pw@127.0.0.1:54329/cnc_blog?connect_timeout=2"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	pool, err := CreateLazyPool(ctx, dbURL)
	if err != nil {
		cancel()
		t.Skipf("skipping live PG schema test: %v", err)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		pool.Close()
		cancel()
		t.Skipf("skipping live PG schema test (unreachable): %v", err)
	}
	conn.Release()
	return ctx, &pool, func() {
		pool.Close()
		cancel()
	}
}

func TestEnsureSchemaStandalonePostgresIdempotency(t *testing.T) {
	ctx, poolPtr, cleanup := openTestPGConn(t)
	defer cleanup()
	pool := *poolPtr

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer conn.Release()

	tmpSchema := fmt.Sprintf("test_mg_schema_%d", time.Now().UnixNano())
	if _, err := conn.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", tmpSchema)); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanCancel()
		_, _ = pool.Exec(cleanCtx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", tmpSchema))
	})

	if _, err := conn.Exec(ctx, fmt.Sprintf("SET search_path TO %s, public", tmpSchema)); err != nil {
		t.Fatalf("set search_path: %v", err)
	}
	if err := EnsureSchema(ctx, conn); err != nil {
		t.Fatalf("first EnsureSchema failed: %v", err)
	}
	// Second invocation hits warm-boot fast path cleanly.
	if err := EnsureSchema(ctx, conn); err != nil {
		t.Fatalf("second EnsureSchema failed: %v", err)
	}

	var migCount int
	if err := conn.QueryRow(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&migCount); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if migCount != 13 {
		t.Fatalf("schema_migrations count = %d, want 13", migCount)
	}
}

func TestEnsureSchemaUpgradesPreExistingSharedBlogDatabase(t *testing.T) {
	ctx, poolPtr, cleanup := openTestPGConn(t)
	defer cleanup()
	pool := *poolPtr

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer conn.Release()

	tmpSchema := fmt.Sprintf("test_mg_shared_%d", time.Now().UnixNano())
	if _, err := conn.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", tmpSchema)); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanCancel()
		_, _ = pool.Exec(cleanCtx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", tmpSchema))
	})

	if _, err := conn.Exec(ctx, fmt.Sprintf("SET search_path TO %s, public", tmpSchema)); err != nil {
		t.Fatalf("set search_path: %v", err)
	}

	// Simulate pre-existing production cnc-blog PostgreSQL 18 DB:
	// 1) Blog users table + schema_migrations with old 20261229_* / 0004..0007 rows.
	// 2) Legacy minigame_guest_profiles WITH FK REFERENCES users(id).
	// 3) Legacy minigame tables WITHOUT verified_result_json, WITHOUT official_elo columns,
	//    and WITHOUT pg_trgm GIN indexes.
	legacySetup := `
		CREATE TABLE schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		INSERT INTO schema_migrations (version) VALUES
			('20261229_01_schema_ddl_v2'),
			('20261229_02_uuid_v4_to_v7'),
			('20261229_03_profile_avatar_backfill'),
			('0004_minigame_monopoly'),
			('0005_minigame_gunny'),
			('0006_minigame_uno'),
			('0007_minigame_kittens');

		CREATE TABLE users (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			username TEXT NOT NULL,
			email TEXT UNIQUE NOT NULL,
			full_name TEXT NOT NULL DEFAULT '',
			avatar_image_url TEXT
		);
		INSERT INTO users (id, username, email, full_name, avatar_image_url)
		VALUES ('01900000-0000-7000-8000-000000000001', 'hieulm', 'hieu@codeandcafe.com', 'Le Minh Hieu', 'https://cdn.codeandcafe.com/av.webp');

		CREATE TABLE minigame_guest_profiles (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			display_name TEXT NOT NULL,
			avatar_seed TEXT NOT NULL,
			claimed_by_user_id UUID NULL REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
	`
	if _, err := conn.Exec(ctx, legacySetup); err != nil {
		t.Fatalf("seed legacy blog tables: %v", err)
	}
	// Create the 4 legacy game table sets (lacking verified_result_json, official_elo, and trigram GIN indexes).
	for _, stmt := range []string{
		BaseSchemaSQL,
		MinigameSchemaSQL,
		MinigameGunnySchemaSQL,
		MinigameUnoSchemaSQL,
		MinigameKittensSchemaSQL,
	} {
		if _, err := conn.Exec(ctx, stmt); err != nil {
			t.Fatalf("seed legacy minigame tables: %v", err)
		}
	}

	// Seed an existing Official Monopoly player to verify lossless historical backfill.
	if _, err := conn.Exec(ctx, `
		INSERT INTO minigame_monopoly_leaderboard (
			player_type, player_id, display_name, username, elo, best_score,
			total_score, games_played, official_games_played, wins, peak_net_worth
		) VALUES (
			'user', '01900000-0000-7000-8000-000000000001', 'Le Minh Hieu', 'hieulm',
			1380, 42000, 150000, 5, 5, 4, 38500
		)
	`); err != nil {
		t.Fatalf("seed legacy monopoly leaderboard row: %v", err)
	}

	// Run EnsureSchema (must upgrade cleanly without skipping MigrationMinigameHardening!).
	if err := EnsureSchema(ctx, conn); err != nil {
		t.Fatalf("EnsureSchema on shared blog DB failed: %v", err)
	}
	// Second call hits warm-boot fast path cleanly.
	if err := EnsureSchema(ctx, conn); err != nil {
		t.Fatalf("EnsureSchema warm-boot on shared blog DB failed: %v", err)
	}

	// 1. Verify old blog migrations + users table + guest FK to users are all preserved untouched.
	var preservedUser string
	if err := conn.QueryRow(ctx, "SELECT full_name FROM users WHERE id = '01900000-0000-7000-8000-000000000001'").Scan(&preservedUser); err != nil || preservedUser != "Le Minh Hieu" {
		t.Fatalf("blog users table corrupted: name=%q err=%v", preservedUser, err)
	}
	var fkExists bool
	if err := conn.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pg_constraint c
			JOIN pg_class t ON t.oid = c.conrelid
			JOIN pg_namespace n ON n.oid = t.relnamespace
			WHERE n.nspname = $1
			  AND t.relname = 'minigame_guest_profiles'
			  AND c.contype = 'f'
		)
	`, tmpSchema).Scan(&fkExists); err != nil || !fkExists {
		t.Fatalf("existing FK on minigame_guest_profiles should remain untouched: exists=%v err=%v", fkExists, err)
	}

	// 2. Verify new migration versions recorded AND old 7 migration rows preserved (7 + 13 = 20).
	var totalMigs int
	if err := conn.QueryRow(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&totalMigs); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if totalMigs != 20 {
		t.Fatalf("schema_migrations count = %d, want 20 (7 legacy + 13 minigame)", totalMigs)
	}
	var boardRecorded bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)", MigrationMinigameBoardSchema).Scan(&boardRecorded); err != nil || !boardRecorded {
		t.Fatalf("board migration %q not recorded: %v %v", MigrationMinigameBoardSchema, boardRecorded, err)
	}
	var skyGardenRecorded bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)", MigrationMinigameSkyGardenSchema).Scan(&skyGardenRecorded); err != nil || !skyGardenRecorded {
		t.Fatalf("skygarden migration %q not recorded: %v %v", MigrationMinigameSkyGardenSchema, skyGardenRecorded, err)
	}
	var bauCuaRecorded bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)", MigrationMinigameBauCuaSchema).Scan(&bauCuaRecorded); err != nil || !bauCuaRecorded {
		t.Fatalf("baucua migration %q not recorded: %v %v", MigrationMinigameBauCuaSchema, bauCuaRecorded, err)
	}
	var leaderboardV2Recorded bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)", MigrationMinigameLeaderboardV2).Scan(&leaderboardV2Recorded); err != nil || !leaderboardV2Recorded {
		t.Fatalf("leaderboard v2 migration %q not recorded: %v %v", MigrationMinigameLeaderboardV2, leaderboardV2Recorded, err)
	}
	var gunnyV2Recorded bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)", MigrationMinigameGunnyV2).Scan(&gunnyV2Recorded); err != nil || !gunnyV2Recorded {
		t.Fatalf("gunny v2 migration %q not recorded: %v %v", MigrationMinigameGunnyV2, gunnyV2Recorded, err)
	}
	var hardeningRecorded bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)", MigrationMinigameHardening).Scan(&hardeningRecorded); err != nil || !hardeningRecorded {
		t.Fatalf("hardening migration %q not recorded: %v %v", MigrationMinigameHardening, hardeningRecorded, err)
	}
	var bomberRecorded bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)", MigrationMinigameBomberSchema).Scan(&bomberRecorded); err != nil || !bomberRecorded {
		t.Fatalf("bomber migration %q not recorded: %v %v", MigrationMinigameBomberSchema, bomberRecorded, err)
	}
	var ludoRecorded bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)", MigrationMinigameLudoSchema).Scan(&ludoRecorded); err != nil || !ludoRecorded {
		t.Fatalf("ludo migration %q not recorded: %v %v", MigrationMinigameLudoSchema, ludoRecorded, err)
	}

	// 3. Verify verified_result_json exists on ALL 8 match tables.
	for _, tbl := range []string{
		"minigame_monopoly_matches",
		"minigame_gunny_matches",
		"minigame_uno_matches",
		"minigame_kittens_matches",
		"minigame_bomber_matches",
		"minigame_ludo_matches",
		"minigame_baucua_matches",
		"minigame_skygarden_matches",
	} {
		var hasCol bool
		if err := conn.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = $1 AND table_name = $2 AND column_name = 'verified_result_json'
			)
		`, tmpSchema, tbl).Scan(&hasCol); err != nil || !hasCol {
			t.Fatalf("table %s missing verified_result_json after upgrade: %v %v", tbl, hasCol, err)
		}
	}

	// 4. Verify Monopoly official & v2 columns were added AND existing player stats backfilled!
	var offELO, offBest, offWins, offPeak, monoPeakElo, monoLosses int
	if err := conn.QueryRow(ctx, `
		SELECT official_elo, official_best_score, official_wins, official_peak_net_worth, peak_elo, losses
		FROM minigame_monopoly_leaderboard
		WHERE player_type = 'user' AND player_id = '01900000-0000-7000-8000-000000000001'
	`).Scan(&offELO, &offBest, &offWins, &offPeak, &monoPeakElo, &monoLosses); err != nil {
		t.Fatalf("query backfilled official columns: %v", err)
	}
	if offELO != 1380 || offBest != 42000 || offWins != 4 || offPeak != 38500 || monoPeakElo != 1380 || monoLosses != 1 {
		t.Fatalf("unexpected official/v2 backfill: elo=%d best=%d wins=%d peak=%d peakElo=%d losses=%d", offELO, offBest, offWins, offPeak, monoPeakElo, monoLosses)
	}

	// 5. Verify all new indexes exist (Official Monopoly + UNO/Kittens/Bomber/Ludo + Leaderboard v2 indexes).
	for _, idx := range []string{
		"idx_minigame_lb_official_elo",
		"idx_minigame_monopoly_lb_display_name_trgm",
		"idx_minigame_monopoly_lb_username_trgm",
		"idx_minigame_gunny_lb_display_name_trgm",
		"idx_minigame_gunny_lb_username_trgm",
		"idx_minigame_uno_lb_display_name_trgm",
		"idx_minigame_uno_lb_username_trgm",
		"idx_minigame_kittens_lb_display_name_trgm",
		"idx_minigame_kittens_lb_username_trgm",
		"idx_minigame_bomber_lb_elo",
		"idx_minigame_bomber_lb_display_name_trgm",
		"idx_minigame_bomber_lb_username_trgm",
		"idx_minigame_ludo_lb_elo",
		"idx_minigame_ludo_lb_display_name_trgm",
		"idx_minigame_ludo_lb_username_trgm",
		"idx_minigame_gunny_matches_pve_mode",
		"idx_minigame_monopoly_mp_player_match",
		"idx_minigame_gunny_mp_player_match",
		"idx_minigame_uno_mp_player_match",
		"idx_minigame_kittens_mp_player_match",
		"idx_minigame_bomber_mp_player_match",
		"idx_minigame_ludo_mp_player_match",
		"idx_minigame_baucua_lb_elo",
		"idx_minigame_baucua_lb_display_name_trgm",
		"idx_minigame_baucua_lb_username_trgm",
		"idx_minigame_baucua_mp_player_match",
		"idx_minigame_skygarden_lb_elo",
		"idx_minigame_skygarden_lb_display_name_trgm",
		"idx_minigame_skygarden_lb_username_trgm",
		"idx_minigame_skygarden_mp_player_match",
		"idx_minigame_board_stats_elo",
		"idx_minigame_board_stats_display_name_trgm",
		"idx_minigame_board_stats_username_trgm",
		"idx_minigame_board_mp_player_match",
	} {
		var hasIdx bool
		if err := conn.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM pg_indexes
				WHERE schemaname = $1 AND indexname = $2
			)
		`, tmpSchema, idx).Scan(&hasIdx); err != nil || !hasIdx {
			t.Fatalf("index %s missing after upgrade: %v %v", idx, hasIdx, err)
		}
	}
}
