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

func TestS3AndMobileReleaseConfigValidation(t *testing.T) {
	baseProd := func() map[string]string {
		return map[string]string{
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
	}

	// Default mobile release S3 key and public manifest URL when unset.
	defCfg := FromEnvWithLookup(mapLookup(baseProd()))
	if defCfg.S3 != nil {
		t.Fatalf("expected nil S3 when unset, got %+v", defCfg.S3)
	}
	if defCfg.MobileReleaseS3Key != DefaultMobileReleaseS3Key {
		t.Fatalf("default MobileReleaseS3Key = %q, want %q", defCfg.MobileReleaseS3Key, DefaultMobileReleaseS3Key)
	}
	if defCfg.MobileReleaseManifestURL != DefaultMobileReleaseManifestURL {
		t.Fatalf("default MobileReleaseManifestURL = %q, want %q", defCfg.MobileReleaseManifestURL, DefaultMobileReleaseManifestURL)
	}

	// docker-compose passes unset variables as empty strings: same default.
	blank := baseProd()
	blank["MOBILE_RELEASE_MANIFEST_URL"] = " "
	if got := FromEnvWithLookup(mapLookup(blank)).MobileReleaseManifestURL; got != DefaultMobileReleaseManifestURL {
		t.Fatalf("blank MOBILE_RELEASE_MANIFEST_URL = %q, want %q", got, DefaultMobileReleaseManifestURL)
	}

	// A value that is not https must not fall back silently to the default.
	insecure := baseProd()
	insecure["MOBILE_RELEASE_MANIFEST_URL"] = "http://s3.codeandcafe.com/latest.json"
	if got := FromEnvWithLookup(mapLookup(insecure)).MobileReleaseManifestURL; got != "" {
		t.Fatalf("insecure MOBILE_RELEASE_MANIFEST_URL = %q, want empty", got)
	}

	// Partial S3_* config in production must fail closed.
	partial := baseProd()
	partial["S3_ENDPOINT"] = "https://s3.codeandcafe.com"
	if err := ValidateProductionLookup(mapLookup(partial)); err == nil || !strings.Contains(err.Error(), "S3_BUCKET") {
		t.Fatalf("partial S3_* in production must fail closed, got %v", err)
	}

	// Complete S3_* config passes production validation and redacts secret.
	full := baseProd()
	full["S3_ENDPOINT"] = "https://s3.codeandcafe.com/"
	full["S3_PUBLIC_URL"] = "https://s3.codeandcafe.com/cnc-mini-games/"
	full["S3_BUCKET"] = "cnc-mini-games"
	full["S3_REGION"] = "us-east-1"
	full["S3_ACCESS_KEY_ID"] = "AKIAIOSFODNN7EXAMPLE"
	full["S3_SECRET_ACCESS_KEY"] = "super-secret-s3-key"
	full["MOBILE_RELEASE_S3_KEY"] = "/releases/mini-games/android/latest.json"
	full["MOBILE_RELEASE_MANIFEST_URL"] = "https://s3.codeandcafe.com/cnc-mini-games/releases/android/latest.json"
	if err := ValidateProductionLookup(mapLookup(full)); err != nil {
		t.Fatalf("valid full S3 + mobile release config rejected: %v", err)
	}
	cfg := FromEnvWithLookup(mapLookup(full))
	if cfg.S3 == nil ||
		cfg.S3.Endpoint != "https://s3.codeandcafe.com" ||
		cfg.S3.PublicURL != "https://s3.codeandcafe.com/cnc-mini-games" ||
		cfg.S3.Bucket != "cnc-mini-games" ||
		cfg.S3.Region != "us-east-1" {
		t.Fatalf("unexpected S3Config: %+v", cfg.S3)
	}
	if cfg.MobileReleaseS3Key != "releases/mini-games/android/latest.json" {
		t.Fatalf("MobileReleaseS3Key = %q", cfg.MobileReleaseS3Key)
	}
	if cfg.MobileReleaseManifestURL != "https://s3.codeandcafe.com/cnc-mini-games/releases/android/latest.json" {
		t.Fatalf("MobileReleaseManifestURL = %q", cfg.MobileReleaseManifestURL)
	}
	if strings.Contains(cfg.String(), "super-secret-s3-key") || !strings.Contains(cfg.S3.String(), "SecretAccessKey:[REDACTED]") {
		t.Fatalf("S3 secret redaction failed: %s", cfg.String())
	}

	// Invalid S3_ENDPOINT or S3_PUBLIC_URL fails closed in production.
	badEndpoint := baseProd()
	for k, v := range full {
		badEndpoint[k] = v
	}
	badEndpoint["S3_ENDPOINT"] = "ftp://s3.codeandcafe.com"
	if err := ValidateProductionLookup(mapLookup(badEndpoint)); err == nil {
		t.Fatal("invalid S3_ENDPOINT should be rejected")
	}

	// Traversal / malformed MOBILE_RELEASE_S3_KEY values must be rejected.
	badKeys := []string{
		"   ",
		"/",
		"../secret.json",
		"releases/../secret.json",
		"releases/./latest.json",
		"releases//latest.json",
		"releases/android/",
		`releases\android\latest.json`,
		"releases/android/latest.json?foo=bar",
		"releases/android/latest.json#frag",
	}
	for _, bk := range badKeys {
		if _, ok := NormalizeS3ObjectKey(bk); ok {
			t.Errorf("NormalizeS3ObjectKey(%q) should fail", bk)
		}
		m := baseProd()
		m["MOBILE_RELEASE_S3_KEY"] = bk
		if err := ValidateProductionLookup(mapLookup(m)); err == nil {
			t.Errorf("ValidateProductionLookup should reject MOBILE_RELEASE_S3_KEY=%q", bk)
		}
	}

	// Non-HTTPS or malformed MOBILE_RELEASE_MANIFEST_URL must be rejected.
	badURLs := []string{
		"http://s3.codeandcafe.com/cnc-mini-games/releases/android/latest.json",
		"https://user:pass@s3.codeandcafe.com/latest.json",
		"https:///no-host/latest.json",
		"https://s3.codeandcafe.com/latest.json#frag",
		"file:///etc/passwd",
		"   ",
	}
	for _, bu := range badURLs {
		if _, ok := NormalizeHTTPSURL(bu); ok {
			t.Errorf("NormalizeHTTPSURL(%q) should fail", bu)
		}
		m := baseProd()
		m["MOBILE_RELEASE_MANIFEST_URL"] = bu
		if err := ValidateProductionLookup(mapLookup(m)); err == nil {
			t.Errorf("ValidateProductionLookup should reject MOBILE_RELEASE_MANIFEST_URL=%q", bu)
		}
	}
}
