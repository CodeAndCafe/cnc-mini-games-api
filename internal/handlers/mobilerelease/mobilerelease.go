// Package mobilerelease implements GET/HEAD /api/mobile-app/release for serving the
// Android APK release manifest from S3 (or an optional public HTTPS manifest URL fallback),
// with in-process L1 precompressed caching, singleflight coalescing, and Redis L2 caching.
package mobilerelease

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/andybalholm/brotli"
	"golang.org/x/sync/singleflight"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/config"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/middleware"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	s3pkg "github.com/CodeAndCafe/cnc-mini-games-api/internal/s3"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

const (
	// mobileReleaseFetchTimeout bounds upstream S3 / manifest URL reads.
	mobileReleaseFetchTimeout = 3 * time.Second

	// mobileReleaseL1TTL bounds in-process L1 cache freshness before re-checking Redis/S3.
	mobileReleaseL1TTL = 60 * time.Second

	// maxMobileReleaseBytes caps Android release manifest JSON payloads at 64 KiB.
	maxMobileReleaseBytes = 64 * 1024

	// mobileReleaseCacheControl matches S3 public cache semantics with SWR fallback.
	mobileReleaseCacheControl = "public, max-age=300, stale-while-revalidate=3600"

	// mobileReleaseUserAgent identifies upstream requests for Cloudflare WAF compatibility.
	mobileReleaseUserAgent = "cnc-mini-games-api/1.0"

	// brotliPrecompressLevel balances compression ratio and CPU for small JSON manifests.
	brotliPrecompressLevel = 4
)

type cachedPayload struct {
	body      []byte
	etag      string
	expiresAt time.Time

	gzipOnce   sync.Once
	gzipData   []byte
	brotliOnce sync.Once
	brotliData []byte
}

func newCachedPayload(body []byte, expiresAt time.Time) *cachedPayload {
	cp := append([]byte(nil), body...)
	return &cachedPayload{
		body:      cp,
		etag:      apperr.ComputeWeakETag(cp),
		expiresAt: expiresAt,
	}
}

func (p *cachedPayload) gzipBytes() []byte {
	if p == nil || len(p.body) == 0 {
		return nil
	}
	p.gzipOnce.Do(func() {
		var buf bytes.Buffer
		gw, err := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
		if err != nil {
			return
		}
		if _, err = gw.Write(p.body); err != nil {
			_ = gw.Close()
			return
		}
		if err = gw.Close(); err != nil {
			return
		}
		p.gzipData = buf.Bytes()
	})
	return p.gzipData
}

func (p *cachedPayload) brotliBytes() []byte {
	if p == nil || len(p.body) == 0 {
		return nil
	}
	p.brotliOnce.Do(func() {
		var buf bytes.Buffer
		bw := brotli.NewWriterLevel(&buf, brotliPrecompressLevel)
		if _, err := bw.Write(p.body); err != nil {
			_ = bw.Close()
			return
		}
		if err := bw.Close(); err != nil {
			return
		}
		p.brotliData = buf.Bytes()
	})
	return p.brotliData
}

type handler struct {
	st           *state.AppState
	mu           sync.RWMutex
	cached       *cachedPayload
	sf           singleflight.Group
	manifestHTTP *http.Client
	nowFn        func() time.Time
}

func newManifestHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   mobileReleaseFetchTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        16,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: mobileReleaseFetchTimeout,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func newHandler(st *state.AppState) *handler {
	return &handler{
		st:           st,
		manifestHTTP: newManifestHTTPClient(),
		nowFn:        time.Now,
	}
}

// RegisterRoutes registers public mobile release routes on mux:
//   - GET /api/mobile-app/release (Go 1.22+ ServeMux also dispatches HEAD /api/mobile-app/release)
func RegisterRoutes(mux *http.ServeMux, st *state.AppState) {
	h := newHandler(st)
	mux.HandleFunc("GET /api/mobile-app/release", h.serveMobileRelease)
}

func (h *handler) now() time.Time {
	if h != nil && h.nowFn != nil {
		return h.nowFn()
	}
	return time.Now()
}

func (h *handler) getL1() (*cachedPayload, bool) {
	h.mu.RLock()
	p := h.cached
	h.mu.RUnlock()
	if p == nil || len(p.body) == 0 {
		return nil, false
	}
	if !p.expiresAt.IsZero() && h.now().After(p.expiresAt) {
		return nil, false
	}
	return p, true
}

func (h *handler) putL1(p *cachedPayload) {
	if p == nil || len(p.body) == 0 {
		return
	}
	h.mu.Lock()
	h.cached = p
	h.mu.Unlock()
}

func writeReleasePayload(w http.ResponseWriter, r *http.Request, p *cachedPayload) {
	apperr.SetCacheControl(w, mobileReleaseCacheControl)
	middleware.WritePrecompressedJSON(
		w,
		r,
		http.StatusOK,
		p.body,
		p.etag,
		p.gzipBytes,
		p.brotliBytes,
	)
}

func compactManifestJSON(raw []byte) ([]byte, bool) {
	if len(raw) == 0 || len(raw) > maxMobileReleaseBytes {
		return nil, false
	}
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, raw); err != nil {
		return nil, false
	}
	out := compacted.Bytes()
	if !bytes.HasPrefix(out, []byte("{")) {
		return nil, false
	}
	return append([]byte(nil), out...), true
}

func (h *handler) fetchFromS3(ctx context.Context) ([]byte, *apperr.AppError) {
	s3Key := config.DefaultMobileReleaseS3Key
	if h.st.Config != nil && h.st.Config.MobileReleaseS3Key != "" {
		normKey, valid := config.NormalizeS3ObjectKey(h.st.Config.MobileReleaseS3Key)
		if !valid {
			slog.Warn("Invalid MOBILE_RELEASE_S3_KEY configured; refusing S3 read", "key", h.st.Config.MobileReleaseS3Key)
			return nil, apperr.StatusMessage(http.StatusBadGateway, "Unable to load mobile release manifest")
		}
		s3Key = normKey
	}

	fetchCtx, cancel := context.WithTimeout(ctx, mobileReleaseFetchTimeout)
	defer cancel()

	stream, err := h.st.S3.GetObjectStream(fetchCtx, h.st.S3.Bucket(), s3Key)
	if err != nil {
		if errors.Is(err, s3pkg.ErrNotFound) {
			return nil, apperr.StatusMessage(http.StatusNotFound, "Mobile release manifest not found")
		}
		slog.Warn("Failed to fetch mobile release manifest from S3", "bucket", h.st.S3.Bucket(), "key", s3Key, "error", err)
		return nil, apperr.StatusMessage(http.StatusBadGateway, "Unable to load mobile release manifest")
	}
	defer stream.Body.Close()

	raw, readErr := io.ReadAll(io.LimitReader(stream.Body, maxMobileReleaseBytes+1))
	if readErr != nil {
		slog.Warn("Failed reading mobile release manifest stream from S3", "key", s3Key, "error", readErr)
		return nil, apperr.StatusMessage(http.StatusBadGateway, "Invalid mobile release manifest")
	}
	return raw, nil
}

func (h *handler) fetchFromManifestURL(ctx context.Context, rawURL string) ([]byte, *apperr.AppError) {
	manifestURL, valid := config.NormalizeHTTPSURL(rawURL)
	if !valid {
		slog.Warn("Invalid MOBILE_RELEASE_MANIFEST_URL configured; refusing fetch")
		return nil, apperr.StatusMessage(http.StatusBadGateway, "Unable to load mobile release manifest")
	}

	fetchCtx, cancel := context.WithTimeout(ctx, mobileReleaseFetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, apperr.StatusMessage(http.StatusBadGateway, "Unable to load mobile release manifest")
	}
	req.Header.Set("User-Agent", mobileReleaseUserAgent)
	req.Header.Set("Accept", "application/json")

	client := h.manifestHTTP
	if client == nil {
		client = newManifestHTTPClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		slog.Warn("Failed to fetch public mobile release manifest URL", "url", manifestURL, "error", err)
		return nil, apperr.StatusMessage(http.StatusBadGateway, "Unable to load mobile release manifest")
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, apperr.StatusMessage(http.StatusNotFound, "Mobile release manifest not found")
	}
	if resp.StatusCode != http.StatusOK {
		slog.Warn("Public mobile release manifest URL returned non-200 status", "url", manifestURL, "status", resp.StatusCode)
		return nil, apperr.StatusMessage(http.StatusBadGateway, "Unable to load mobile release manifest")
	}

	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxMobileReleaseBytes+1))
	if readErr != nil {
		slog.Warn("Failed reading public mobile release manifest body", "url", manifestURL, "error", readErr)
		return nil, apperr.StatusMessage(http.StatusBadGateway, "Invalid mobile release manifest")
	}
	return raw, nil
}

func (h *handler) load(sfCtx context.Context) (*cachedPayload, *apperr.AppError) {
	if existing, ok := h.getL1(); ok {
		return existing, nil
	}

	if h.st.Redis != nil {
		if raw, ok := redisclient.GetBytesFast(sfCtx, h.st.Redis, redisclient.KeyMobileReleaseAndroid); ok {
			if body, valid := compactManifestJSON(raw); valid {
				p := newCachedPayload(body, h.now().Add(mobileReleaseL1TTL))
				h.putL1(p)
				return p, nil
			}
		}
	}

	var (
		raw    []byte
		appErr *apperr.AppError
	)
	switch {
	case h.st.S3 != nil:
		raw, appErr = h.fetchFromS3(sfCtx)
	case h.st.Config != nil && h.st.Config.MobileReleaseManifestURL != "":
		raw, appErr = h.fetchFromManifestURL(sfCtx, h.st.Config.MobileReleaseManifestURL)
	default:
		return nil, apperr.StatusMessage(http.StatusNotFound, "Mobile release manifest not available")
	}
	if appErr != nil {
		return nil, appErr
	}

	body, valid := compactManifestJSON(raw)
	if !valid {
		return nil, apperr.StatusMessage(http.StatusBadGateway, "Invalid mobile release manifest")
	}

	p := newCachedPayload(body, h.now().Add(mobileReleaseL1TTL))
	h.putL1(p)
	if h.st.Redis != nil {
		redisclient.SetBytesAsync(h.st.Redis, redisclient.KeyMobileReleaseAndroid, body, redisclient.TTLMobileRelease)
	}
	return p, nil
}

func (h *handler) serveMobileRelease(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.st == nil {
		apperr.Internal("Application state unavailable").WriteResponse(w)
		return
	}
	if p, ok := h.getL1(); ok {
		writeReleasePayload(w, r, p)
		return
	}

	ctx := r.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	ch := h.sf.DoChan("android", func() (any, error) {
		sfCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mobileReleaseFetchTimeout+time.Second)
		defer cancel()
		p, appErr := h.load(sfCtx)
		if appErr != nil {
			return nil, appErr
		}
		return p, nil
	})

	select {
	case <-ctx.Done():
		apperr.Internal(fmt.Sprintf("request canceled: %v", ctx.Err())).WriteResponse(w)
		return
	case res := <-ch:
		if res.Err != nil {
			if appErr, ok := res.Err.(*apperr.AppError); ok {
				appErr.WriteResponse(w)
				return
			}
			apperr.Internal(res.Err.Error()).WriteResponse(w)
			return
		}
		p, ok := res.Val.(*cachedPayload)
		if !ok || p == nil {
			apperr.Internal("Mobile release payload unavailable").WriteResponse(w)
			return
		}
		writeReleasePayload(w, r, p)
	}
}
