package state

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/config"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
)

func TestDeriveCookieKeyAndUserCache(t *testing.T) {
	signer := DeriveCookieKey("default-session-secret")
	if signer == nil || len(signer.SigningKey()) != 32 {
		t.Fatal("expected valid CookieSigner")
	}
	InitLogging()

	cache := NewUserProfileCache()
	uid := uuid.Must(uuid.NewV7())
	cache.Set(CachedUserProfile{
		ID:             uid,
		Username:       "player1",
		FullName:       "Player One",
		AvatarImageURL: "https://cdn.example.com/a.webp",
	})
	got, ok := cache.Get(uid)
	if !ok || got.FullName != "Player One" {
		t.Fatalf("unexpected cached profile: ok=%v got=%+v", ok, got)
	}
}

func TestBuildStateFailsFastOnUnreachablePostgres(t *testing.T) {
	cfg := &config.AppConfig{
		Port:              3001,
		HostName:          "127.0.0.1",
		DatabaseURL:       "postgres://postgres:postgres@127.0.0.1:1/test?connect_timeout=1",
		AccessTokenSecret: "test-secret",
		SessionSecret:     "test-session",
		CorsOrigin:        "http://localhost:3000",
		AppURL:            "http://localhost:3000",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := BuildStateWithConfig(ctx, cfg)
	if err == nil || !strings.Contains(err.Error(), "failed to connect to PostgreSQL") {
		t.Fatalf("expected PostgreSQL error, got %v", err)
	}
}

func TestAppStateCloseHandlesNilAndRedisClient(t *testing.T) {
	var nilState *AppState
	nilState.Close()

	rc, err := redisclient.New(config.RedisConfig{URL: "redis://127.0.0.1:6389/0"})
	if err != nil {
		t.Fatalf("redisclient.New failed: %v", err)
	}
	st := &AppState{Redis: rc}
	st.Close()
	st.Close()
}
