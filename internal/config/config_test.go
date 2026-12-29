package config

import (
	"strings"
	"testing"
)

func mapLookup(m map[string]string) LookupFunc {
	return func(k string) (string, bool) {
		v, ok := m[k]
		if !ok || v == "" {
			return "", false
		}
		return v, true
	}
}

func TestFromEnvDefaultsAndOverrides(t *testing.T) {
	cfg := FromEnvWithLookup(mapLookup(map[string]string{}))
	if cfg.Port != 3001 || cfg.HostName != "0.0.0.0" || cfg.IsProduction {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.Redis != nil {
		t.Fatalf("expected nil Redis by default, got %+v", cfg.Redis)
	}

	cfg2 := FromEnvWithLookup(mapLookup(map[string]string{
		"PORT":                "3009",
		"HOST_NAME":           "127.0.0.1",
		"NODE_ENV":            "production",
		"DATABASE_URL":        "postgres://u:p@db:5432/cnc_mini_games",
		"VALKEY_URL":          "valkey://default:pw@valkey:6379/0",
		"ACCESS_TOKEN_SECRET": "sec1",
		"SESSION_SECRET":      "sec2",
		"CORS_ORIGIN":         "https://mini-games.codeandcafe.com",
		"APP_URL":             "https://mini-games.codeandcafe.com",
		"BACKEND_URL":         "https://api-mini-games.codeandcafe.com",
	}))
	if cfg2.Port != 3009 || !cfg2.IsProduction || cfg2.Redis == nil || cfg2.Redis.Host() != "valkey:6379" {
		t.Fatalf("unexpected overridden config: %+v", cfg2)
	}
	if strings.Contains(cfg2.String(), "sec1") || strings.Contains(cfg2.String(), "sec2") || strings.Contains(cfg2.String(), "pw") {
		t.Fatalf("String() leaked secret: %s", cfg2.String())
	}
}

func TestValidateProductionLookupFailClosed(t *testing.T) {
	if err := ValidateProductionLookup(mapLookup(map[string]string{"NODE_ENV": "development"})); err != nil {
		t.Fatalf("dev mode should not require prod vars: %v", err)
	}

	err := ValidateProductionLookup(mapLookup(map[string]string{"NODE_ENV": "production"}))
	if err == nil || !strings.Contains(err.Error(), "NODE_ENV=production requires explicit environment variables") {
		t.Fatalf("expected fail-closed prod error, got %v", err)
	}

	valid := map[string]string{
		"NODE_ENV":            "production",
		"PORT":                "3001",
		"HOST_NAME":           "0.0.0.0",
		"DATABASE_URL":        "postgres://u:p@db:5432/cnc_mini_games",
		"ACCESS_TOKEN_SECRET": "jwt-secret",
		"SESSION_SECRET":      "sess-secret",
		"CORS_ORIGIN":         "https://mini-games.codeandcafe.com",
		"APP_URL":             "https://mini-games.codeandcafe.com",
		"BACKEND_URL":         "https://api-mini-games.codeandcafe.com",
	}
	if err := ValidateProductionLookup(mapLookup(valid)); err != nil {
		t.Fatalf("valid prod config rejected: %v", err)
	}

	valid["REDIS_URL"] = "http://invalid-scheme"
	if err := ValidateProductionLookup(mapLookup(valid)); err == nil {
		t.Fatalf("invalid REDIS_URL should be rejected")
	}
	delete(valid, "REDIS_URL")

	// Partial Rauthy config in production must fail closed.
	valid["RAUTHY_ISSUER"] = "https://sso.codeandcafe.com/auth/v1/"
	if err := ValidateProductionLookup(mapLookup(valid)); err == nil {
		t.Fatalf("partial RAUTHY_* config in production must be rejected")
	}

	// Complete Rauthy config in production passes and redacts secret.
	valid["RAUTHY_CLIENT_ID"] = "cnc-mini-games"
	valid["RAUTHY_CLIENT_SECRET"] = "super-secret-rauthy"
	valid["RAUTHY_CALLBACK_URL"] = "https://api-mini-games.codeandcafe.com/auth/rauthy/callback"
	if err := ValidateProductionLookup(mapLookup(valid)); err != nil {
		t.Fatalf("complete RAUTHY_* config rejected: %v", err)
	}
	cfgR := FromEnvWithLookup(mapLookup(valid))
	if cfgR.Rauthy == nil || cfgR.Rauthy.AuthorizationURL != "https://sso.codeandcafe.com/auth/v1/oidc/authorize" {
		t.Fatalf("unexpected Rauthy config: %+v", cfgR.Rauthy)
	}
	if strings.Contains(cfgR.String(), "super-secret-rauthy") {
		t.Fatalf("AppConfig.String() leaked RAUTHY_CLIENT_SECRET: %s", cfgR.String())
	}

	// Bare origin RAUTHY_ISSUER=https://sso.codeandcafe.com/ also normalizes to /auth/v1/oidc/authorize.
	valid["RAUTHY_ISSUER"] = "https://sso.codeandcafe.com/"
	cfgBare := FromEnvWithLookup(mapLookup(valid))
	if cfgBare.Rauthy == nil ||
		cfgBare.Rauthy.IssuerBase != "https://sso.codeandcafe.com/auth/v1" ||
		cfgBare.Rauthy.AuthorizationURL != "https://sso.codeandcafe.com/auth/v1/oidc/authorize" ||
		cfgBare.Rauthy.TokenURL != "https://sso.codeandcafe.com/auth/v1/oidc/token" {
		t.Fatalf("bare RAUTHY_ISSUER failed normalization: %+v", cfgBare.Rauthy)
	}
}
