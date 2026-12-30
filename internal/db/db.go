// Package db manages the PostgreSQL pgxpool lifecycle, fail-fast health check,
// and idempotent version-gated schema initialization for cnc-mini-games-api.
package db

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/config"
)

// PgPool aliases *pgxpool.Pool.
type PgPool = *pgxpool.Pool

const (
	DefaultConnectTimeout = 5 * time.Second
	KeepalivesIdle        = 30 * time.Second
	KeepalivesInterval    = 10 * time.Second
	KeepalivesRetries     = 3
	PoolWaitTimeout       = 5 * time.Second
	PoolCreateTimeout     = 5 * time.Second
	PoolRecycleTimeout    = 3 * time.Second
	PoolMaxSize           = 16
	SchemaAdvisoryLockID  = 738291046

	MigrationBaseSchema              = "20261230_01_minigames_base_v1"
	MigrationMinigameSchema          = "20261230_02_minigame_monopoly"
	MigrationMinigameGunnySchema     = "20261230_03_minigame_gunny"
	MigrationMinigameUnoSchema       = "20261230_04_minigame_uno"
	MigrationMinigameKittensSchema   = "20261230_05_minigame_kittens"
	MigrationMinigameHardening       = "20261230_08_minigame_verifier_and_indexes"
	MigrationMinigameBomberSchema    = "20261230_09_minigame_bomber"
	MigrationMinigameLudoSchema      = "20261230_10_minigame_ludo"
	MigrationMinigameGunnyV2         = "20261230_11_minigame_gunny_v2"
	MigrationMinigameLeaderboardV2   = "20261230_12_minigame_leaderboard_v2"
	MigrationMinigameBauCuaSchema    = "20261230_13_minigame_baucua"
	MigrationMinigameSkyGardenSchema = "20261230_14_minigame_skygarden"
	MigrationMinigameBoardSchema     = "20261230_15_minigame_board"
)

func hasExplicitConnectTimeout(databaseURL string) bool {
	trimmed := strings.TrimSpace(databaseURL)
	if strings.Contains(trimmed, "://") {
		if u, err := url.Parse(trimmed); err == nil {
			return u.Query().Get("connect_timeout") != ""
		}
	}
	return strings.Contains(trimmed, "connect_timeout=")
}

// BuildPoolConfig parses databaseURL and configures pool sizing, keepalives, and default timeouts.
func BuildPoolConfig(databaseURL string) (*pgxpool.Config, error) {
	poolCfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid PostgreSQL connection URL: %w", err)
	}

	poolCfg.MaxConns = PoolMaxSize
	if !hasExplicitConnectTimeout(databaseURL) {
		poolCfg.ConnConfig.ConnectTimeout = DefaultConnectTimeout
	}

	dialTimeout := poolCfg.ConnConfig.ConnectTimeout
	if dialTimeout <= 0 {
		dialTimeout = DefaultConnectTimeout
	}
	dialer := &net.Dialer{
		Timeout: dialTimeout,
		KeepAliveConfig: net.KeepAliveConfig{
			Enable:   true,
			Idle:     KeepalivesIdle,
			Interval: KeepalivesInterval,
			Count:    KeepalivesRetries,
		},
	}
	poolCfg.ConnConfig.DialFunc = dialer.DialContext

	poolCfg.MinConns = 2
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	poolCfg.MaxConnLifetime = 30 * time.Minute
	poolCfg.HealthCheckPeriod = 30 * time.Second
	poolCfg.BeforeAcquire = func(_ context.Context, conn *pgx.Conn) bool {
		return !conn.IsClosed()
	}

	return poolCfg, nil
}

// CreateLazyPool validates databaseURL and constructs a lazy pgxpool.Pool without opening a socket.
func CreateLazyPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	poolCfg, err := BuildPoolConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("failed to build PostgreSQL pool: %w", err)
	}
	return pool, nil
}

// ConnectDB connects to PostgreSQL, verifies connectivity with a fail-fast SELECT 1,
// and ensures all standalone mini-game tables and indexes exist under an advisory transaction lock.
func ConnectDB(ctx context.Context, cfg *config.AppConfig) (*pgxpool.Pool, error) {
	pool, err := CreateLazyPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}

	acqCtx, cancel := context.WithTimeout(ctx, PoolWaitTimeout)
	defer cancel()
	conn, err := pool.Acquire(acqCtx)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("failed to acquire PostgreSQL connection: %w", err)
	}
	defer conn.Release()

	var one int
	if err := conn.QueryRow(acqCtx, "SELECT 1").Scan(&one); err != nil {
		pool.Close()
		return nil, fmt.Errorf("PostgreSQL health check failed: %w", err)
	}

	if err := EnsureSchema(ctx, conn); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

func loadAppliedMigrations(ctx context.Context, tx pgx.Tx, versions []string) (map[string]bool, error) {
	applied := make(map[string]bool, len(versions))
	var tableExists bool
	err := tx.QueryRow(
		ctx,
		"SELECT EXISTS ( "+
			"SELECT 1 FROM pg_class c "+
			"JOIN pg_namespace n ON n.oid = c.relnamespace "+
			"WHERE n.nspname = current_schema() "+
			"AND c.relname = 'schema_migrations' "+
			"AND c.relkind IN ('r', 'p') "+
			")",
	).Scan(&tableExists)
	if err != nil || !tableExists {
		return applied, err
	}

	rows, err := tx.Query(ctx, "SELECT version FROM schema_migrations WHERE version = ANY($1)", versions)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var v string
		if scanErr := rows.Scan(&v); scanErr != nil {
			return nil, scanErr
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return applied, nil
}

func recordMigration(ctx context.Context, tx pgx.Tx, version string) error {
	_, err := tx.Exec(
		ctx,
		"INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT (version) DO NOTHING",
		version,
	)
	return err
}

// EnsureSchema creates all PostgreSQL tables, trigram/covering indexes, and UUID v7 defaults
// for cnc-mini-games-api under a transaction advisory lock.
func EnsureSchema(ctx context.Context, conn *pgxpool.Conn) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin PostgreSQL schema transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, fmt.Sprintf("SELECT pg_advisory_xact_lock(%d)", SchemaAdvisoryLockID)); err != nil {
		return fmt.Errorf("failed to acquire PostgreSQL schema advisory lock: %w", err)
	}

	migrations := []struct {
		version string
		sql     string
		label   string
	}{
		{MigrationBaseSchema, BaseSchemaSQL, "base"},
		{MigrationMinigameSchema, MinigameSchemaSQL, "monopoly"},
		{MigrationMinigameGunnySchema, MinigameGunnySchemaSQL, "gunny"},
		{MigrationMinigameUnoSchema, MinigameUnoSchemaSQL, "uno"},
		{MigrationMinigameKittensSchema, MinigameKittensSchemaSQL, "kittens"},
		{MigrationMinigameHardening, MinigameHardeningSchemaSQL, "hardening"},
		{MigrationMinigameBomberSchema, MinigameBomberSchemaSQL, "bomber"},
		{MigrationMinigameLudoSchema, MinigameLudoSchemaSQL, "ludo"},
		{MigrationMinigameGunnyV2, MinigameGunnyV2SchemaSQL, "gunny_v2"},
		{MigrationMinigameLeaderboardV2, MinigameLeaderboardV2SchemaSQL, "leaderboard_v2"},
		{MigrationMinigameBauCuaSchema, MinigameBauCuaSchemaSQL, "baucua"},
		{MigrationMinigameSkyGardenSchema, MinigameSkyGardenSchemaSQL, "skygarden"},
		{MigrationMinigameBoardSchema, MinigameBoardSchemaSQL, "board"},
	}

	required := make([]string, len(migrations))
	for i, m := range migrations {
		required[i] = m.version
	}
	applied, err := loadAppliedMigrations(ctx, tx, required)
	if err != nil {
		return fmt.Errorf("failed to inspect schema_migrations: %w", err)
	}

	allApplied := true
	for _, v := range required {
		if !applied[v] {
			allApplied = false
			break
		}
	}
	if allApplied {
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("failed to commit PostgreSQL schema fast-path check: %w", err)
		}
		return nil
	}

	for _, m := range migrations {
		if applied[m.version] {
			continue
		}
		if _, err := tx.Exec(ctx, m.sql); err != nil {
			return fmt.Errorf("failed to initialize %s PostgreSQL schema: %w", m.label, err)
		}
		if err := recordMigration(ctx, tx, m.version); err != nil {
			return fmt.Errorf("failed to record %s schema migration: %w", m.label, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit PostgreSQL schema initialization: %w", err)
	}
	return nil
}

// AcquireWithTimeout acquires a pooled connection bounded by PoolWaitTimeout.
func AcquireWithTimeout(ctx context.Context, pool *pgxpool.Pool) (*pgxpool.Conn, error) {
	acqCtx, cancel := context.WithTimeout(ctx, PoolWaitTimeout)
	defer cancel()
	return pool.Acquire(acqCtx)
}
