package mobilerelease

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andybalholm/brotli"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/config"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/middleware"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	s3pkg "github.com/CodeAndCafe/cnc-mini-games-api/internal/s3"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func buildTestMux(h *handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/mobile-app/release", h.serveMobileRelease)
	return middleware.NewExpressApp(
		middleware.CompressionMiddleware(middleware.WrapServeMux(mux)),
		"https://mini-games.codeandcafe.com",
	)
}

func newTestS3Client(t *testing.T, endpoint, bucket string) *s3pkg.S3Client {
	t.Helper()
	client, err := s3pkg.NewS3Client(config.S3Config{
		Endpoint:        endpoint,
		PublicURL:       "https://s3.codeandcafe.com/" + bucket,
		Bucket:          bucket,
		Region:          "us-east-1",
		AccessKeyID:     "AKIAIOSFODNN7EXAMPLE",
		SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
	})
	if err != nil {
		t.Fatalf("NewS3Client: %v", err)
	}
	return client
}

func TestMobileReleaseUnconfiguredReturns404(t *testing.T) {
	st := &state.AppState{
		Config: &config.AppConfig{
			MobileReleaseS3Key: config.DefaultMobileReleaseS3Key,
		},
	}
	app := buildTestMux(newHandler(st))
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body=%q)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Mobile release manifest not available") {
		t.Fatalf("unexpected body: %q", rec.Body.String())
	}
}

func TestMobileReleaseS3SuccessHeadersCachingAndErrors(t *testing.T) {
	var (
		mu         sync.Mutex
		s3Requests int
		s3Mode     = "ok"
		lastPath   string
	)
	const prettyManifest = "{\n  \"appName\": \"Code & Cafe Mini-Games\",\n  \"packageId\": \"com.codeandcafe.minigames\",\n  \"versionName\": \"1.0.0\",\n  \"versionCode\": 1\n}"
	const wantCompacted = `{"appName":"Code & Cafe Mini-Games","packageId":"com.codeandcafe.minigames","versionName":"1.0.0","versionCode":1}`

	mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		s3Requests++
		mode := s3Mode
		lastPath = r.URL.Path
		mu.Unlock()

		if r.Method != http.MethodGet || r.URL.Path != "/cnc-mini-games/releases/android/latest.json" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch mode {
		case "not_found":
			w.WriteHeader(http.StatusNotFound)
		case "server_error":
			w.WriteHeader(http.StatusInternalServerError)
		case "invalid_json":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "not-json")
		case "json_array":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `["not","an","object"]`)
		case "oversized":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"pad":"`+strings.Repeat("a", maxMobileReleaseBytes+100)+`"}`)
		default:
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, prettyManifest)
		}
	}))
	defer mockS3.Close()

	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	st := &state.AppState{
		Config: &config.AppConfig{
			MobileReleaseS3Key: config.DefaultMobileReleaseS3Key,
		},
		S3: newTestS3Client(t, mockS3.URL, "cnc-mini-games"),
	}
	h := newHandler(st)
	h.nowFn = func() time.Time { return now }
	app := buildTestMux(h)

	// 1. GET 200 (identity)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != wantCompacted {
		t.Fatalf("GET = %d body=%q, want 200 %q", rec.Code, rec.Body.String(), wantCompacted)
	}
	if gotCC := rec.Header().Get("Cache-Control"); gotCC != mobileReleaseCacheControl {
		t.Fatalf("Cache-Control = %q, want %q", gotCC, mobileReleaseCacheControl)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected non-empty ETag")
	}

	// 2. If-None-Match -> 304 Not Modified (served from L1)
	condReq := httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil)
	condReq.Header.Set("If-None-Match", etag)
	condRec := httptest.NewRecorder()
	app.ServeHTTP(condRec, condReq)
	if condRec.Code != http.StatusNotModified || condRec.Body.Len() != 0 {
		t.Fatalf("If-None-Match = %d len=%d, want 304 empty", condRec.Code, condRec.Body.Len())
	}

	// 3. HEAD 200 (served from L1)
	headRec := httptest.NewRecorder()
	app.ServeHTTP(headRec, httptest.NewRequest(http.MethodHead, "/api/mobile-app/release", nil))
	if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 {
		t.Fatalf("HEAD = %d len=%d, want 200 empty", headRec.Code, headRec.Body.Len())
	}
	if headRec.Header().Get("ETag") != etag {
		t.Fatalf("HEAD ETag = %q, want %q", headRec.Header().Get("ETag"), etag)
	}
	if headRec.Header().Get("Content-Length") != fmt.Sprintf("%d", len(wantCompacted)) {
		t.Fatalf("HEAD Content-Length = %q, want %d", headRec.Header().Get("Content-Length"), len(wantCompacted))
	}

	// 4. Precompressed Brotli and Gzip hits (served from L1, verified via decompression)
	brReq := httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil)
	brReq.Header.Set("Accept-Encoding", "br")
	brRec := httptest.NewRecorder()
	app.ServeHTTP(brRec, brReq)
	if brRec.Code != http.StatusOK || brRec.Header().Get("Content-Encoding") != "br" {
		t.Fatalf("br response = %d enc=%q", brRec.Code, brRec.Header().Get("Content-Encoding"))
	}
	brPlain, err := io.ReadAll(brotli.NewReader(bytes.NewReader(brRec.Body.Bytes())))
	if err != nil || string(brPlain) != wantCompacted {
		t.Fatalf("br decoded = (%q, %v), want %q", string(brPlain), err, wantCompacted)
	}

	gzReq := httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil)
	gzReq.Header.Set("Accept-Encoding", "gzip")
	gzRec := httptest.NewRecorder()
	app.ServeHTTP(gzRec, gzReq)
	if gzRec.Code != http.StatusOK || gzRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip response = %d enc=%q", gzRec.Code, gzRec.Header().Get("Content-Encoding"))
	}
	gzr, err := gzip.NewReader(bytes.NewReader(gzRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	gzPlain, err := io.ReadAll(gzr)
	_ = gzr.Close()
	if err != nil || string(gzPlain) != wantCompacted {
		t.Fatalf("gzip decoded = (%q, %v), want %q", string(gzPlain), err, wantCompacted)
	}

	// All warm L1 hits above should not have made extra S3 calls.
	mu.Lock()
	warmHits := s3Requests
	mu.Unlock()
	if warmHits != 1 {
		t.Fatalf("expected 1 S3 hit before L1 expiry, got %d", warmHits)
	}

	// 5. Advance clock past 60s L1 TTL and test S3 error mappings
	errorCases := []struct {
		mode     string
		wantCode int
	}{
		{"not_found", http.StatusNotFound},
		{"server_error", http.StatusBadGateway},
		{"invalid_json", http.StatusBadGateway},
		{"json_array", http.StatusBadGateway},
		{"oversized", http.StatusBadGateway},
	}
	for _, tc := range errorCases {
		now = now.Add(mobileReleaseL1TTL + time.Second)
		mu.Lock()
		s3Mode = tc.mode
		mu.Unlock()
		errRec := httptest.NewRecorder()
		app.ServeHTTP(errRec, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
		if errRec.Code != tc.wantCode {
			t.Fatalf("mode %q status = %d, want %d (body=%q)", tc.mode, errRec.Code, tc.wantCode, errRec.Body.String())
		}
	}

	// 6. Verify custom MOBILE_RELEASE_S3_KEY hits exact nested path
	now = now.Add(mobileReleaseL1TTL + time.Second)
	st.Config.MobileReleaseS3Key = "releases/mini-games/android/latest.json"
	customRec := httptest.NewRecorder()
	app.ServeHTTP(customRec, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
	mu.Lock()
	gotPath := lastPath
	mu.Unlock()
	if gotPath != "/cnc-mini-games/releases/mini-games/android/latest.json" {
		t.Fatalf("custom S3 key path = %q, want /cnc-mini-games/releases/mini-games/android/latest.json", gotPath)
	}

	// 7. Invalid traversal key on config is refused without hitting S3
	mu.Lock()
	beforeInvalid := s3Requests
	mu.Unlock()
	st.Config.MobileReleaseS3Key = "../secret.json"
	badKeyRec := httptest.NewRecorder()
	app.ServeHTTP(badKeyRec, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
	if badKeyRec.Code != http.StatusBadGateway {
		t.Fatalf("traversal key status = %d, want 502", badKeyRec.Code)
	}
	mu.Lock()
	afterInvalid := s3Requests
	mu.Unlock()
	if afterInvalid != beforeInvalid {
		t.Fatalf("invalid traversal key must not call S3 (calls %d -> %d)", beforeInvalid, afterInvalid)
	}
}

func TestMobileReleaseSingleflightCoalescing(t *testing.T) {
	const manifest = `{"versionName":"1.0.0","downloadUrl":"https://s3.codeandcafe.com/cnc-mini-games/releases/android/cnc-mini-games-v1.0.0-release.apk"}`
	var (
		mu      sync.Mutex
		s3Hits  int
		started = make(chan struct{})
		release = make(chan struct{})
	)

	mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		s3Hits++
		first := s3Hits == 1
		mu.Unlock()
		if first {
			close(started)
			<-release
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, manifest)
	}))
	defer mockS3.Close()

	st := &state.AppState{
		Config: &config.AppConfig{MobileReleaseS3Key: config.DefaultMobileReleaseS3Key},
		S3:     newTestS3Client(t, mockS3.URL, "cnc-mini-games"),
	}
	app := buildTestMux(newHandler(st))

	const callers = 16
	var wg sync.WaitGroup
	codes := make([]int, callers)
	for i := 0; i < callers; i++ {
		idx := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil)
			req.Header.Set("Accept-Encoding", "br")
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			codes[idx] = rec.Code
		}()
	}

	<-started
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()

	for i, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("caller %d status = %d, want 200", i, code)
		}
	}
	mu.Lock()
	hits := s3Hits
	mu.Unlock()
	if hits != 1 {
		t.Fatalf("expected singleflight to coalesce %d callers into 1 S3 GET, got %d", callers, hits)
	}
}

func TestMobileReleasePublicManifestURLFallback(t *testing.T) {
	var (
		mu     sync.Mutex
		mode   = "ok"
		seenUA string
	)
	const want = `{"versionName":"1.0.0","source":"public-url"}`

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		m := mode
		seenUA = r.Header.Get("User-Agent")
		mu.Unlock()
		switch m {
		case "not_found":
			w.WriteHeader(http.StatusNotFound)
		case "redirect":
			w.Header().Set("Location", "https://example.com/other.json")
			w.WriteHeader(http.StatusFound)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, want)
		}
	}))
	defer tlsSrv.Close()

	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	st := &state.AppState{
		Config: &config.AppConfig{
			MobileReleaseManifestURL: tlsSrv.URL + "/releases/android/latest.json",
		},
	}
	h := newHandler(st)
	h.nowFn = func() time.Time { return now }
	testClient := tlsSrv.Client()
	testClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	h.manifestHTTP = testClient
	app := buildTestMux(h)

	// 1. HTTPS fallback 200 + explicit User-Agent
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Fatalf("public fallback GET = %d body=%q, want 200 %q", rec.Code, rec.Body.String(), want)
	}
	mu.Lock()
	ua := seenUA
	mu.Unlock()
	if ua != mobileReleaseUserAgent {
		t.Fatalf("public fallback User-Agent = %q, want %q", ua, mobileReleaseUserAgent)
	}

	// 2. 404 from public URL -> 404
	now = now.Add(mobileReleaseL1TTL + time.Second)
	mu.Lock()
	mode = "not_found"
	mu.Unlock()
	nfRec := httptest.NewRecorder()
	app.ServeHTTP(nfRec, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
	if nfRec.Code != http.StatusNotFound {
		t.Fatalf("public fallback 404 = %d, want 404", nfRec.Code)
	}

	// 3. Redirect 302 from public URL -> rejected as 502 (never followed)
	now = now.Add(mobileReleaseL1TTL + time.Second)
	mu.Lock()
	mode = "redirect"
	mu.Unlock()
	redirRec := httptest.NewRecorder()
	app.ServeHTTP(redirRec, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
	if redirRec.Code != http.StatusBadGateway {
		t.Fatalf("public fallback 302 = %d, want 502", redirRec.Code)
	}

	// 4. Plaintext http:// manifest URL is refused safely with 502
	now = now.Add(mobileReleaseL1TTL + time.Second)
	st.Config.MobileReleaseManifestURL = "http://s3.codeandcafe.com/cnc-mini-games/releases/android/latest.json"
	httpRec := httptest.NewRecorder()
	app.ServeHTTP(httpRec, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
	if httpRec.Code != http.StatusBadGateway {
		t.Fatalf("http:// manifest URL status = %d, want 502", httpRec.Code)
	}
}

func TestMobileReleaseS3TakesPriorityOverManifestURL(t *testing.T) {
	const s3Body = `{"source":"s3-primary"}`
	publicCalled := false

	tlsPublic := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		publicCalled = true
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"source":"public-url"}`)
	}))
	defer tlsPublic.Close()

	mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, s3Body)
	}))
	defer mockS3.Close()

	st := &state.AppState{
		Config: &config.AppConfig{
			MobileReleaseS3Key:       config.DefaultMobileReleaseS3Key,
			MobileReleaseManifestURL: tlsPublic.URL + "/latest.json",
		},
		S3: newTestS3Client(t, mockS3.URL, "cnc-mini-games"),
	}
	h := newHandler(st)
	h.manifestHTTP = tlsPublic.Client()
	app := buildTestMux(h)

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != s3Body {
		t.Fatalf("GET = %d %q, want 200 %q", rec.Code, rec.Body.String(), s3Body)
	}
	if publicCalled {
		t.Fatal("expected S3 primary to take precedence over MobileReleaseManifestURL")
	}
}

func TestMobileReleaseRedisL2CacheOptional(t *testing.T) {
	testRedisURL := strings.TrimSpace(os.Getenv("TEST_REDIS_URL"))
	if testRedisURL == "" {
		return
	}
	rc, err := redisclient.New(config.RedisConfig{URL: testRedisURL})
	if err != nil {
		t.Fatalf("redisclient.New: %v", err)
	}
	t.Cleanup(func() { _ = rc.Close() })

	bgCtx := context.Background()
	redisclient.Delete(bgCtx, rc, redisclient.KeyMobileReleaseAndroid)
	t.Cleanup(func() { redisclient.Delete(bgCtx, rc, redisclient.KeyMobileReleaseAndroid) })

	var (
		mu     sync.Mutex
		s3Hits int
	)
	const want = `{"versionName":"1.0.0","redis":"ok"}`
	mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		s3Hits++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, want)
	}))
	defer mockS3.Close()

	st := &state.AppState{
		Config: &config.AppConfig{MobileReleaseS3Key: config.DefaultMobileReleaseS3Key},
		S3:     newTestS3Client(t, mockS3.URL, "cnc-mini-games"),
		Redis:  rc,
	}

	// Handler 1 populates Redis L2.
	app1 := buildTestMux(newHandler(st))
	r1 := httptest.NewRecorder()
	app1.ServeHTTP(r1, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
	if r1.Code != http.StatusOK || r1.Body.String() != want {
		t.Fatalf("first GET = %d %q", r1.Code, r1.Body.String())
	}

	// Wait briefly for async Redis write.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := redisclient.GetBytes(bgCtx, rc, redisclient.KeyMobileReleaseAndroid); ok {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Fresh handler 2 (cold L1) must serve from Redis L2 without hitting S3.
	app2 := buildTestMux(newHandler(st))
	r2 := httptest.NewRecorder()
	app2.ServeHTTP(r2, httptest.NewRequest(http.MethodGet, "/api/mobile-app/release", nil))
	if r2.Code != http.StatusOK || r2.Body.String() != want {
		t.Fatalf("second GET = %d %q", r2.Code, r2.Body.String())
	}
	mu.Lock()
	hits := s3Hits
	mu.Unlock()
	if hits != 1 {
		t.Fatalf("expected second handler to hit Redis L2 (s3Hits=%d, want 1)", hits)
	}
}
