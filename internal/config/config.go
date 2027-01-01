// Package config loads and validates runtime configuration from environment variables
// and non-overriding .env files for cnc-mini-games-api.
package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/utilrs"
)

// LookupFunc resolves an environment variable value (empty string counts as unset).
type LookupFunc func(key string) (string, bool)

func envNonEmpty(key string) (string, bool) {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return "", false
	}
	return v, true
}

func loadDotenvNonOverriding() {
	dir, err := os.Getwd()
	if err != nil {
		_ = godotenv.Load()
		return
	}
	for {
		candidate := filepath.Join(dir, ".env")
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			_ = godotenv.Load(candidate)
			return
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return
		}
		dir = parent
	}
}

func trimJSWhitespace(s string) string {
	return strings.TrimFunc(s, utilrs.IsJSWhitespace)
}

// NormalizeRauthyIssuer trims whitespace/slashes and appends Rauthy's standard /auth/v1
// issuer path when only a bare origin (e.g. https://sso.codeandcafe.com/) is provided.
func NormalizeRauthyIssuer(raw string) string {
	trimmed := strings.TrimRight(trimJSWhitespace(raw), "/")
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != "" {
		if parsed.Path == "" || parsed.Path == "/" {
			return trimmed + "/auth/v1"
		}
	}
	return trimmed
}

// DefaultMobileReleaseS3Key is the default S3 object key for the Android release manifest inside the shared cnc-blog bucket.
const DefaultMobileReleaseS3Key = "releases/android/mini-games/latest.json"

// DefaultMobileReleaseManifestURL is the public copy of the same manifest. It is read when no S3_*
// credentials are configured, so GET /api/mobile-app/release works without any extra setup.
const DefaultMobileReleaseManifestURL = "https://s3.codeandcafe.com/cnc-blog/" + DefaultMobileReleaseS3Key

// NormalizeHTTPURL validates and normalizes an http:// or https:// URL with a host,
// stripping surrounding JS whitespace and trailing slashes.
func NormalizeHTTPURL(raw string) (string, bool) {
	trimmed := strings.TrimRight(trimJSWhitespace(raw), "/")
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return "", false
	}
	return trimmed, true
}

// NormalizeHTTPSURL validates and normalizes a strict https:// URL with a host and no embedded credentials.
func NormalizeHTTPSURL(raw string) (string, bool) {
	trimmed := trimJSWhitespace(raw)
	if !strings.HasPrefix(trimmed, "https://") {
		return "", false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < 0x20 || trimmed[i] == 0x7f {
			return "", false
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	if parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" {
		return "", false
	}
	return trimmed, true
}

// NormalizeS3ObjectKey validates and normalizes a relative S3 object key (no traversal, query, or empty segments).
func NormalizeS3ObjectKey(raw string) (string, bool) {
	trimmed := strings.TrimLeft(trimJSWhitespace(raw), "/")
	if trimmed == "" || strings.HasSuffix(trimmed, "/") {
		return "", false
	}
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if c < 0x20 || c == 0x7f || c == '\\' || c == '?' || c == '#' {
			return "", false
		}
	}
	segments := strings.Split(trimmed, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return "", false
		}
	}
	return trimmed, true
}

// S3Config holds SeaweedFS / S3-compatible object storage configuration (path-style addressing).
type S3Config struct {
	Endpoint        string
	PublicURL       string
	Bucket          string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
}

func (s S3Config) String() string {
	return fmt.Sprintf(
		"S3Config{Endpoint:%q PublicURL:%q Bucket:%q Region:%q AccessKeyID:%q SecretAccessKey:[REDACTED]}",
		s.Endpoint, s.PublicURL, s.Bucket, s.Region, s.AccessKeyID,
	)
}

func (s S3Config) GoString() string { return s.String() }

func (s S3Config) LogValue() slog.Value {
	return slog.StringValue(s.String())
}

// ParseS3Config parses optional S3Config from lookup. Returns non-nil only when all 6 core S3_*
// variables are present and valid.
func ParseS3Config(lookup LookupFunc) *S3Config {
	if lookup == nil {
		return nil
	}
	trimmedNonEmpty := func(key string) (string, bool) {
		v, ok := lookup(key)
		if !ok {
			return "", false
		}
		t := trimJSWhitespace(v)
		if t == "" {
			return "", false
		}
		return t, true
	}

	rawEndpoint, ok := lookup("S3_ENDPOINT")
	if !ok {
		return nil
	}
	endpoint, ok := NormalizeHTTPURL(rawEndpoint)
	if !ok {
		return nil
	}

	rawPublicURL, ok := lookup("S3_PUBLIC_URL")
	if !ok {
		return nil
	}
	publicURL, ok := NormalizeHTTPURL(rawPublicURL)
	if !ok {
		return nil
	}

	bucket, ok := trimmedNonEmpty("S3_BUCKET")
	if !ok {
		return nil
	}
	region, ok := trimmedNonEmpty("S3_REGION")
	if !ok {
		return nil
	}
	accessKeyID, ok := trimmedNonEmpty("S3_ACCESS_KEY_ID")
	if !ok {
		return nil
	}
	secretAccessKey, ok := trimmedNonEmpty("S3_SECRET_ACCESS_KEY")
	if !ok {
		return nil
	}

	return &S3Config{
		Endpoint:        endpoint,
		PublicURL:       publicURL,
		Bucket:          bucket,
		Region:          region,
		AccessKeyID:     accessKeyID,
		SecretAccessKey: secretAccessKey,
	}
}

// RauthyConfig holds optional Rauthy OIDC SSO client settings.
type RauthyConfig struct {
	IssuerBase       string
	RawIssuer        string
	AuthorizationURL string
	TokenURL         string
	UserinfoURL      string
	LogoutURL        string
	ClientID         string
	ClientSecret     string
	CallbackURL      *string
}

func (r RauthyConfig) String() string {
	cb := "<nil>"
	if r.CallbackURL != nil {
		cb = strconv.Quote(*r.CallbackURL)
	}
	return fmt.Sprintf(
		"RauthyConfig{IssuerBase:%q RawIssuer:%q AuthorizationURL:%q TokenURL:%q UserinfoURL:%q LogoutURL:%q ClientID:%q ClientSecret:[REDACTED] CallbackURL:%s}",
		r.IssuerBase, r.RawIssuer, r.AuthorizationURL, r.TokenURL, r.UserinfoURL, r.LogoutURL, r.ClientID, cb,
	)
}

func (r RauthyConfig) GoString() string { return r.String() }

func (r RauthyConfig) LogValue() slog.Value {
	return slog.StringValue(r.String())
}

// RedisConfig holds optional Redis / Valkey connection settings.
type RedisConfig struct {
	URL string
}

// Host returns the parsed host[:port] without userinfo, or "" if unavailable.
func (r RedisConfig) Host() string {
	norm, ok := NormalizeRedisURL(r.URL)
	if !ok {
		return ""
	}
	parsed, err := url.Parse(norm)
	if err != nil {
		return ""
	}
	return parsed.Host
}

func (r RedisConfig) String() string {
	if host := r.Host(); host != "" {
		return fmt.Sprintf("RedisConfig{URL:[REDACTED] Host:%q}", host)
	}
	return "RedisConfig{URL:[REDACTED]}"
}

func (r RedisConfig) GoString() string { return r.String() }

func (r RedisConfig) LogValue() slog.Value {
	return slog.StringValue(r.String())
}

// NormalizeRedisURL validates and normalizes a redis://, rediss://, valkey://, or valkeys:// URL with a host,
// stripping surrounding JS whitespace and rewriting valkey schemes to redis for go-redis compatibility.
func NormalizeRedisURL(raw string) (string, bool) {
	trimmed := trimJSWhitespace(raw)
	if strings.HasPrefix(trimmed, "valkey://") {
		trimmed = "redis://" + strings.TrimPrefix(trimmed, "valkey://")
	} else if strings.HasPrefix(trimmed, "valkeys://") {
		trimmed = "rediss://" + strings.TrimPrefix(trimmed, "valkeys://")
	} else if !strings.HasPrefix(trimmed, "redis://") && !strings.HasPrefix(trimmed, "rediss://") {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	if (parsed.Scheme != "redis" && parsed.Scheme != "rediss") || parsed.Hostname() == "" {
		return "", false
	}
	return trimmed, true
}

// ParseRedisConfig parses optional RedisConfig from REDIS_URL, falling back to VALKEY_URL.
func ParseRedisConfig(lookup LookupFunc) *RedisConfig {
	if lookup == nil {
		return nil
	}
	raw, ok := lookup("REDIS_URL")
	if !ok {
		raw, ok = lookup("VALKEY_URL")
	}
	if !ok {
		return nil
	}
	norm, valid := NormalizeRedisURL(raw)
	if !valid {
		return nil
	}
	return &RedisConfig{URL: norm}
}

// AppConfig holds runtime application configuration.
type AppConfig struct {
	Port                     uint16
	HostName                 string
	DatabaseURL              string
	AccessTokenSecret        string
	SessionSecret            string
	IsProduction             bool
	CorsOrigin               string
	BackendURL               *string
	AppURL                   string
	Rauthy                   *RauthyConfig
	Redis                    *RedisConfig
	S3                       *S3Config
	MobileReleaseS3Key       string
	MobileReleaseManifestURL string
}

func (c AppConfig) String() string {
	backendURL := "<nil>"
	if c.BackendURL != nil {
		backendURL = strconv.Quote(*c.BackendURL)
	}
	rauthyStr := "<nil>"
	if c.Rauthy != nil {
		rauthyStr = c.Rauthy.String()
	}
	redisStr := "<nil>"
	if c.Redis != nil {
		redisStr = c.Redis.String()
	}
	s3Str := "<nil>"
	if c.S3 != nil {
		s3Str = c.S3.String()
	}
	return fmt.Sprintf(
		"AppConfig{Port:%d HostName:%q DatabaseURL:[REDACTED] AccessTokenSecret:[REDACTED] SessionSecret:[REDACTED] IsProduction:%t CorsOrigin:%q BackendURL:%s AppURL:%q Rauthy:%s Redis:%s S3:%s MobileReleaseS3Key:%q MobileReleaseManifestURL:%q}",
		c.Port, c.HostName, c.IsProduction, c.CorsOrigin, backendURL, c.AppURL, rauthyStr, redisStr, s3Str, c.MobileReleaseS3Key, c.MobileReleaseManifestURL,
	)
}

func (c AppConfig) GoString() string { return c.String() }

func (c AppConfig) LogValue() slog.Value {
	return slog.StringValue(c.String())
}

// FromEnvWithLookup builds an AppConfig from an explicit environment lookup function.
func FromEnvWithLookup(lookup LookupFunc) *AppConfig {
	var port uint16 = 3001
	if rawPort, ok := lookup("PORT"); ok {
		if parsed, err := strconv.ParseUint(rawPort, 10, 16); err == nil {
			port = uint16(parsed)
		}
	}

	hostName := "0.0.0.0"
	if v, ok := lookup("HOST_NAME"); ok {
		hostName = v
	}

	databaseURL := "postgres://cnc_mini_games:cnc_mini_games_pw@127.0.0.1:54330/cnc_mini_games"
	if v, ok := lookup("DATABASE_URL"); ok {
		databaseURL = v
	} else if v, ok := lookup("POSTGRES_URL"); ok {
		databaseURL = v
	}

	accessTokenSecret, _ := lookup("ACCESS_TOKEN_SECRET")

	sessionSecret := "default-session-secret"
	if v, ok := lookup("SESSION_SECRET"); ok {
		sessionSecret = v
	}

	nodeEnv, _ := lookup("NODE_ENV")
	isProduction := nodeEnv == "production"

	corsOrigin := "http://localhost:3000"
	if v, ok := lookup("CORS_ORIGIN"); ok {
		corsOrigin = v
	}

	var backendURL *string
	if v, ok := lookup("BACKEND_URL"); ok {
		cp := v
		backendURL = &cp
	}

	appURL := "http://localhost:3000"
	if v, ok := lookup("APP_URL"); ok {
		appURL = v
	}

	var rauthy *RauthyConfig
	rawIssuerIn, hasIssuer := lookup("RAUTHY_ISSUER")
	clientID, hasClientID := lookup("RAUTHY_CLIENT_ID")
	if hasIssuer && hasClientID {
		issuerTrimmed := NormalizeRauthyIssuer(rawIssuerIn)
		clientSecret, _ := lookup("RAUTHY_CLIENT_SECRET")
		var callbackURL *string
		if cb, ok := lookup("RAUTHY_CALLBACK_URL"); ok {
			cp := trimJSWhitespace(cb)
			if cp != "" {
				callbackURL = &cp
			}
		}
		rauthy = &RauthyConfig{
			IssuerBase:       issuerTrimmed,
			RawIssuer:        issuerTrimmed + "/",
			AuthorizationURL: issuerTrimmed + "/oidc/authorize",
			TokenURL:         issuerTrimmed + "/oidc/token",
			UserinfoURL:      issuerTrimmed + "/oidc/userinfo",
			LogoutURL:        issuerTrimmed + "/oidc/logout",
			ClientID:         trimJSWhitespace(clientID),
			ClientSecret:     clientSecret,
			CallbackURL:      callbackURL,
		}
	}

	redisCfg := ParseRedisConfig(lookup)
	s3Cfg := ParseS3Config(lookup)

	mobileReleaseS3Key := DefaultMobileReleaseS3Key
	if rawKey, ok := lookup("MOBILE_RELEASE_S3_KEY"); ok {
		if normKey, valid := NormalizeS3ObjectKey(rawKey); valid {
			mobileReleaseS3Key = normKey
		} else {
			mobileReleaseS3Key = ""
		}
	}

	mobileReleaseManifestURL := DefaultMobileReleaseManifestURL
	if rawURL, ok := lookup("MOBILE_RELEASE_MANIFEST_URL"); ok && trimJSWhitespace(rawURL) != "" {
		mobileReleaseManifestURL = ""
		if normURL, valid := NormalizeHTTPSURL(rawURL); valid {
			mobileReleaseManifestURL = normURL
		}
	}

	return &AppConfig{
		Port:                     port,
		HostName:                 hostName,
		DatabaseURL:              databaseURL,
		AccessTokenSecret:        accessTokenSecret,
		SessionSecret:            sessionSecret,
		IsProduction:             isProduction,
		CorsOrigin:               corsOrigin,
		BackendURL:               backendURL,
		AppURL:                   appURL,
		Rauthy:                   rauthy,
		Redis:                    redisCfg,
		S3:                       s3Cfg,
		MobileReleaseS3Key:       mobileReleaseS3Key,
		MobileReleaseManifestURL: mobileReleaseManifestURL,
	}
}

// FromEnv loads configuration from process environment variables, falling back to non-overriding .env.
func FromEnv() *AppConfig {
	loadDotenvNonOverriding()
	return FromEnvWithLookup(envNonEmpty)
}

// FromEnvValidated loads configuration and enforces strict explicit env vars when NODE_ENV=production.
func FromEnvValidated() (*AppConfig, error) {
	loadDotenvNonOverriding()
	if err := ValidateProductionLookup(envNonEmpty); err != nil {
		return nil, err
	}
	return FromEnvWithLookup(envNonEmpty), nil
}

// ValidateProductionLookup verifies all mandatory production env vars are explicitly configured.
func ValidateProductionLookup(lookup LookupFunc) error {
	nodeEnv, _ := lookup("NODE_ENV")
	if nodeEnv != "production" {
		return nil
	}

	var missing []string
	if portRaw, ok := lookup("PORT"); !ok {
		missing = append(missing, "PORT")
	} else if _, err := strconv.ParseUint(portRaw, 10, 16); err != nil {
		missing = append(missing, "PORT")
	}
	if _, ok := lookup("HOST_NAME"); !ok {
		missing = append(missing, "HOST_NAME")
	}
	_, hasDB := lookup("DATABASE_URL")
	_, hasPG := lookup("POSTGRES_URL")
	if !hasDB && !hasPG {
		missing = append(missing, "DATABASE_URL")
	}
	for _, key := range []string{
		"ACCESS_TOKEN_SECRET",
		"SESSION_SECRET",
		"CORS_ORIGIN",
		"APP_URL",
		"BACKEND_URL",
	} {
		if _, ok := lookup(key); !ok {
			missing = append(missing, key)
		}
	}

	rauthyKeys := []string{
		"RAUTHY_ISSUER",
		"RAUTHY_CLIENT_ID",
		"RAUTHY_CLIENT_SECRET",
		"RAUTHY_CALLBACK_URL",
	}
	hasAnyRauthy := false
	for _, key := range rauthyKeys {
		if _, ok := lookup(key); ok {
			hasAnyRauthy = true
			break
		}
	}
	if hasAnyRauthy {
		for _, key := range rauthyKeys {
			if v, ok := lookup(key); !ok || trimJSWhitespace(v) == "" {
				missing = append(missing, key)
			}
		}
	}

	s3Keys := []string{
		"S3_ENDPOINT",
		"S3_PUBLIC_URL",
		"S3_BUCKET",
		"S3_REGION",
		"S3_ACCESS_KEY_ID",
		"S3_SECRET_ACCESS_KEY",
	}
	hasAnyS3 := false
	for _, key := range s3Keys {
		if _, ok := lookup(key); ok {
			hasAnyS3 = true
			break
		}
	}
	if hasAnyS3 {
		for _, key := range s3Keys {
			if v, ok := lookup(key); !ok || trimJSWhitespace(v) == "" {
				missing = append(missing, key)
			}
		}
	}

	if len(missing) > 0 {
		return fmt.Errorf(
			"NODE_ENV=production requires explicit environment variables (no hidden defaults): %s",
			strings.Join(missing, ", "),
		)
	}

	if rawIssuer, ok := lookup("RAUTHY_ISSUER"); ok {
		if _, valid := NormalizeHTTPURL(rawIssuer); !valid {
			return fmt.Errorf("RAUTHY_ISSUER must be a valid http:// or https:// URL with a host")
		}
	}
	if rawCB, ok := lookup("RAUTHY_CALLBACK_URL"); ok {
		if _, valid := NormalizeHTTPURL(rawCB); !valid {
			return fmt.Errorf("RAUTHY_CALLBACK_URL must be a valid http:// or https:// URL with a host")
		}
	}

	if rawS3Endpoint, ok := lookup("S3_ENDPOINT"); ok {
		if _, valid := NormalizeHTTPURL(rawS3Endpoint); !valid {
			return fmt.Errorf("S3_ENDPOINT must be a valid http:// or https:// URL with a host")
		}
	}
	if rawS3PublicURL, ok := lookup("S3_PUBLIC_URL"); ok {
		if _, valid := NormalizeHTTPURL(rawS3PublicURL); !valid {
			return fmt.Errorf("S3_PUBLIC_URL must be a valid http:// or https:// URL with a host")
		}
	}
	if rawS3Key, ok := lookup("MOBILE_RELEASE_S3_KEY"); ok {
		if _, valid := NormalizeS3ObjectKey(rawS3Key); !valid {
			return fmt.Errorf("MOBILE_RELEASE_S3_KEY must be a valid relative S3 object key without path traversal")
		}
	}
	if rawManifestURL, ok := lookup("MOBILE_RELEASE_MANIFEST_URL"); ok {
		if _, valid := NormalizeHTTPSURL(rawManifestURL); !valid {
			return fmt.Errorf("MOBILE_RELEASE_MANIFEST_URL must be a valid https:// URL with a host")
		}
	}

	if rawRedisURL, ok := lookup("REDIS_URL"); ok {
		if _, valid := NormalizeRedisURL(rawRedisURL); !valid {
			return fmt.Errorf("REDIS_URL must be a valid redis://, rediss://, valkey://, or valkeys:// URL with a host")
		}
	} else if rawValkeyURL, ok := lookup("VALKEY_URL"); ok {
		if _, valid := NormalizeRedisURL(rawValkeyURL); !valid {
			return fmt.Errorf("VALKEY_URL must be a valid redis://, rediss://, valkey://, or valkeys:// URL with a host")
		}
	}

	return nil
}
