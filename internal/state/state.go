// Package state holds the shared AppState struct and eager startup initialization
// for cnc-mini-games-api.
package state

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/config"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/db"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/middleware"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/realtime"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/s3"
)

// CachedUserProfile holds optional user profile metadata cached in memory
// (e.g. from JWT claims or shared Redis user cache) without querying a blog users table.
type CachedUserProfile struct {
	ID             uuid.UUID
	Username       string
	Email          string
	FullName       string
	AvatarImageURL string
	EmailVerified  *bool
	CachedAt       time.Time
}

// UserProfileCache provides a thread-safe bounded L1 cache for user display metadata.
type UserProfileCache struct {
	mu    sync.RWMutex
	items map[uuid.UUID]CachedUserProfile
}

// NewUserProfileCache creates an empty UserProfileCache.
func NewUserProfileCache() *UserProfileCache {
	return &UserProfileCache{items: make(map[uuid.UUID]CachedUserProfile)}
}

// Get retrieves a cached user profile if present and not expired (10m TTL).
func (c *UserProfileCache) Get(id uuid.UUID) (CachedUserProfile, bool) {
	if c == nil || id == uuid.Nil {
		return CachedUserProfile{}, false
	}
	c.mu.RLock()
	p, ok := c.items[id]
	c.mu.RUnlock()
	if !ok {
		return CachedUserProfile{}, false
	}
	if !p.CachedAt.IsZero() && time.Since(p.CachedAt) > 10*time.Minute {
		return CachedUserProfile{}, false
	}
	return p, true
}

// Set stores a user profile entry in L1 cache.
func (c *UserProfileCache) Set(p CachedUserProfile) {
	if c == nil || p.ID == uuid.Nil {
		return
	}
	if p.CachedAt.IsZero() {
		p.CachedAt = time.Now().UTC()
	}
	c.mu.Lock()
	if len(c.items) >= 10000 {
		for k := range c.items {
			delete(c.items, k)
			if len(c.items) < 9000 {
				break
			}
		}
	}
	c.items[p.ID] = p
	c.mu.Unlock()
}

// Delete evicts a user profile entry from L1 cache.
func (c *UserProfileCache) Delete(id uuid.UUID) {
	if c == nil || id == uuid.Nil {
		return
	}
	c.mu.Lock()
	delete(c.items, id)
	c.mu.Unlock()
}

// AppState is the shared application state injected into every HTTP handler.
type AppState struct {
	Config       *config.AppConfig
	DB           db.PgPool
	CookieSigner *middleware.CookieSigner
	HTTPClient   *http.Client
	StartTime    time.Time
	Realtime     *realtime.RealtimeHub
	Redis        *redisclient.Client
	S3           *s3.S3Client
	UserCache    *UserProfileCache
}

// Close releases pooled database and Redis resources. Safe to call on a partially-initialized AppState.
func (s *AppState) Close() {
	if s == nil {
		return
	}
	if s.Realtime != nil {
		s.Realtime.TriggerShutdown()
	}
	if s.Redis != nil {
		_ = s.Redis.Close()
	}
	if s.DB != nil {
		s.DB.Close()
	}
}

// DeriveCookieKey derives a deterministic CookieSigner from an arbitrarily short SESSION_SECRET.
func DeriveCookieKey(sessionSecret string) *middleware.CookieSigner {
	return middleware.DeriveCookieKey(sessionSecret)
}

var initLoggerOnce sync.Once

// InitLogging initializes the global slog default logger once (idempotent).
func InitLogging() {
	initLoggerOnce.Do(func() {
		level := slog.LevelInfo
		switch os.Getenv("RUST_LOG") {
		case "debug", "trace":
			level = slog.LevelDebug
		case "warn", "warning":
			level = slog.LevelWarn
		case "error":
			level = slog.LevelError
		}
		handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level})
		slog.SetDefault(slog.New(handler))
	})
}

// BuildStateWithConfig initializes logging, connects PostgreSQL (or skips when DatabaseURL is empty
// in non-production memory mode), initializes optional Valkey/Redis, and returns AppState.
func BuildStateWithConfig(ctx context.Context, cfg *config.AppConfig) (*AppState, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config must not be nil")
	}
	InitLogging()

	var pool db.PgPool
	if cfg.DatabaseURL != "" && cfg.DatabaseURL != "memory" {
		var err error
		pool, err = db.ConnectDB(ctx, cfg)
		if err != nil {
			return nil, fmt.Errorf("failed to connect to PostgreSQL: %w", err)
		}
	} else if cfg.IsProduction {
		return nil, fmt.Errorf("DATABASE_URL is required in production")
	}

	var s3Client *s3.S3Client
	if cfg.S3 != nil {
		var err error
		s3Client, err = s3.NewS3Client(*cfg.S3)
		if err != nil {
			if pool != nil {
				pool.Close()
			}
			return nil, fmt.Errorf("failed to initialize S3 client: %w", err)
		}
		slog.Info("Initialized S3 client", "bucket", s3Client.Bucket(), "publicUrl", s3Client.PublicURL())
	}

	var redisClient *redisclient.Client
	if cfg.Redis != nil {
		var err error
		redisClient, err = redisclient.New(*cfg.Redis)
		if err != nil {
			if pool != nil {
				pool.Close()
			}
			return nil, fmt.Errorf("failed to initialize Redis/Valkey client: %w", err)
		}
		pingCtx, cancel := context.WithTimeout(ctx, redisclient.DefaultPingTimeout)
		pingErr := redisClient.Ping(pingCtx)
		cancel()
		if pingErr != nil {
			slog.Warn("Redis/Valkey initial ping failed; continuing with fail-open lazy reconnect",
				"host", redisClient.Host(),
				"error", pingErr,
			)
		} else {
			slog.Info("Connected to Redis/Valkey", "host", redisClient.Host())
		}
	}

	return &AppState{
		Config:       cfg,
		DB:           pool,
		CookieSigner: DeriveCookieKey(cfg.SessionSecret),
		HTTPClient:   &http.Client{Timeout: 15 * time.Second},
		StartTime:    time.Now(),
		Realtime:     realtime.NewRealtimeHub(),
		Redis:        redisClient,
		S3:           s3Client,
		UserCache:    NewUserProfileCache(),
	}, nil
}

// BuildState loads and validates env config, connects PostgreSQL, and builds AppState.
func BuildState(ctx context.Context) (*AppState, error) {
	cfg, err := config.FromEnvValidated()
	if err != nil {
		return nil, err
	}
	return BuildStateWithConfig(ctx, cfg)
}
