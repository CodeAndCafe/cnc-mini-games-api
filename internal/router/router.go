// Package router composes all mini-game HTTP handlers, health probes, middleware groups,
// and background workers into the Express-compatible application router for cnc-mini-games-api.
package router

import (
	"context"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/handlers/minigamehandler"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/handlers/mobilerelease"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/handlers/ssoauth"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/middleware"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/realtime"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

const (
	minDecimalUptimeSecs = 0.0001
	readinessTimeout     = 2 * time.Second
)

type healthResponse struct {
	Status string  `json:"status"`
	Uptime float64 `json:"uptime"`
}

type readyResponse struct {
	Status   string `json:"status"`
	Postgres string `json:"postgres"`
	Redis    string `json:"redis"`
}

type routeGroup struct {
	name          string
	mux           *http.ServeMux
	handler       http.Handler
	directHandler http.Handler
	wrapStatic    func(http.Handler) http.Handler
}

func bodyLimitIfHasBody(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if maxBytes > 0 && r.Body != nil && r.Body != http.NoBody {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}
			next.ServeHTTP(w, r)
		})
	}
}

type cachedPatternTarget struct {
	group         *routeGroup
	staticHandler http.Handler
}

var methodProbeWriterPool = sync.Pool{
	New: func() any {
		return &methodProbeWriter{header: make(http.Header, 4)}
	},
}

func formatUptimeSecs(rawSecs float64) float64 {
	if math.IsNaN(rawSecs) || math.IsInf(rawSecs, 0) || rawSecs < minDecimalUptimeSecs {
		return 0.0
	}
	return math.Round(rawSecs*10000) / 10000
}

func registerHealthRoutes(mux *http.ServeMux, st *state.AppState) {
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		var rawSecs float64
		if st != nil && !st.StartTime.IsZero() {
			rawSecs = time.Since(st.StartTime).Seconds()
		}
		apperr.WriteExpressJSON(w, http.StatusOK, healthResponse{
			Status: "ok",
			Uptime: formatUptimeSecs(rawSecs),
		})
	})

	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		parentCtx := context.Background()
		if r != nil && r.Context() != nil {
			parentCtx = r.Context()
		}

		pgStatus := "disabled"
		if st != nil && st.DB != nil {
			pgCtx, cancelPG := context.WithTimeout(parentCtx, readinessTimeout)
			err := st.DB.Ping(pgCtx)
			cancelPG()
			if err != nil {
				pgStatus = "error"
			} else {
				pgStatus = "ok"
			}
		}

		redisStatus := "disabled"
		if st != nil && st.Redis != nil {
			redisCtx, cancelRedis := context.WithTimeout(parentCtx, readinessTimeout)
			err := st.Redis.Ping(redisCtx)
			cancelRedis()
			if err != nil {
				redisStatus = "error"
			} else {
				redisStatus = "ok"
			}
		}

		statusCode := http.StatusOK
		overall := "ok"
		if pgStatus == "error" || redisStatus == "error" {
			statusCode = http.StatusServiceUnavailable
			overall = "degraded"
		}
		apperr.WriteExpressJSON(w, statusCode, readyResponse{
			Status:   overall,
			Postgres: pgStatus,
			Redis:    redisStatus,
		})
	})
}

// BuildAppHandler composes JSON and SSE route groups for cnc-mini-games-api:
//   - json_api_routes (Compression + 100 KiB BodyLimit + RequestDecompression)
//   - sse_routes (uncompressed, no body limit)
//   - Both groups wrapped in MorganCombinedMiddleware (redacting ?token= and ?guestToken=)
func BuildAppHandler(st *state.AppState) http.Handler {
	_, handler := buildAppHandlerWithGroups(st)
	return handler
}

func buildAppHandlerWithGroups(st *state.AppState) ([]routeGroup, http.Handler) {
	combinedMux := http.NewServeMux()
	registerAllGroups := func(jsonMux, sseMux *http.ServeMux) {
		registerHealthRoutes(jsonMux, st)
		ssoauth.RegisterRoutes(jsonMux, st)
		mobilerelease.RegisterRoutes(jsonMux, st)
		minigamehandler.RegisterJSONRoutes(jsonMux, st)
		minigamehandler.RegisterSSERoutes(sseMux, st)
	}
	registerAllGroups(combinedMux, combinedMux)

	jsonMux := http.NewServeMux()
	sseMux := http.NewServeMux()
	registerAllGroups(jsonMux, sseMux)

	wrapJSON := func(inner http.Handler) http.Handler {
		return middleware.RequestDecompressionMiddleware(
			bodyLimitIfHasBody(middleware.JSONBodyLimitBytes)(
				middleware.CompressionMiddleware(inner),
			),
		)
	}
	wrapIdentity := func(inner http.Handler) http.Handler { return inner }

	jsonHandler := wrapJSON(middleware.WrapServeMux(jsonMux))
	sseHandler := middleware.WrapServeMux(sseMux)

	groups := []routeGroup{
		{name: "json_api_routes", mux: jsonMux, handler: jsonHandler, directHandler: wrapJSON(jsonMux), wrapStatic: wrapJSON},
		{name: "sse_routes", mux: sseMux, handler: sseHandler, directHandler: sseMux, wrapStatic: wrapIdentity},
	}

	var patternCache sync.Map // map[string]cachedPatternTarget

	loggedDispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hasServeMuxRedirectPath(r.URL.Path) {
			middleware.ExpressNotFoundHandler(w, r)
			return
		}
		h, pattern := combinedMux.Handler(r)
		if pattern == "" {
			if allow := probeMethodNotAllowedAllowHandler(h, r); allow != "" {
				w.Header().Set("Allow", allow)
			}
			middleware.ExpressNotFoundHandler(w, r)
			return
		}
		if cached, ok := patternCache.Load(pattern); ok {
			target := cached.(cachedPatternTarget)
			if target.staticHandler != nil {
				target.staticHandler.ServeHTTP(w, r)
				return
			}
			target.group.directHandler.ServeHTTP(w, r)
			return
		}
		if g := matchGroup(groups, r); g != nil {
			target := cachedPatternTarget{group: g}
			if !strings.ContainsRune(pattern, '{') {
				target.staticHandler = g.wrapStatic(h)
			}
			patternCache.Store(pattern, target)
			if target.staticHandler != nil {
				target.staticHandler.ServeHTTP(w, r)
				return
			}
			g.directHandler.ServeHTTP(w, r)
			return
		}
		middleware.ExpressNotFoundHandler(w, r)
	})

	return groups, middleware.MorganCombinedMiddleware(loggedDispatch)
}

func matchGroup(groups []routeGroup, r *http.Request) *routeGroup {
	for i := range groups {
		if _, pattern := groups[i].mux.Handler(r); pattern != "" {
			return &groups[i]
		}
	}
	return nil
}

func hasServeMuxRedirectPath(p string) bool {
	if strings.Contains(p, "//") {
		return true
	}
	start := 0
	for i := 0; i <= len(p); i++ {
		if i == len(p) || p[i] == '/' {
			segLen := i - start
			if segLen == 1 && p[start] == '.' {
				return true
			}
			if segLen == 2 && p[start] == '.' && p[start+1] == '.' {
				return true
			}
			start = i + 1
		}
	}
	return false
}

type methodProbeWriter struct {
	header http.Header
	status int
}

func (w *methodProbeWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *methodProbeWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}

func (w *methodProbeWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return len(p), nil
}

func probeMethodNotAllowedAllowHandler(h http.Handler, r *http.Request) string {
	if h == nil {
		return ""
	}
	probe := methodProbeWriterPool.Get().(*methodProbeWriter)
	clear(probe.header)
	probe.status = 0
	h.ServeHTTP(probe, r)
	status := probe.status
	allow := ""
	if status == http.StatusMethodNotAllowed {
		allow = probe.header.Get("Allow")
	}
	clear(probe.header)
	methodProbeWriterPool.Put(probe)
	if allow == "" {
		return ""
	}
	return strings.ReplaceAll(allow, " ", "")
}

// BuildExpressApp wraps BuildAppHandler in middleware.ExpressApp using st.Config.CorsOrigin.
func BuildExpressApp(st *state.AppState) *middleware.ExpressApp {
	corsOrigin := "http://localhost:3000"
	if st != nil && st.Config != nil && st.Config.CorsOrigin != "" {
		corsOrigin = st.Config.CorsOrigin
	}
	return middleware.NewExpressApp(BuildAppHandler(st), corsOrigin)
}

// InitLogging initializes the global slog default logger (idempotent).
func InitLogging() {
	state.InitLogging()
}

// InitExpressApp eagerly initializes AppState (env validation, PostgreSQL + schema, optional Redis),
// spawns the shutdown-aware room sweeper goroutine, and builds the ExpressApp.
func InitExpressApp(ctx context.Context) (*middleware.ExpressApp, *state.AppState, *realtime.RealtimeHub, error) {
	st, err := state.BuildState(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	if st.Redis != nil {
		rc := st.Redis
		hub := st.Realtime
		middleware.ResetRevokedJTICache()

		syncRevokedJTIs := func(syncParent context.Context) {
			if syncParent == nil {
				syncParent = context.Background()
			}
			scanCtx, cancel := context.WithTimeout(syncParent, 2*time.Second)
			defer cancel()
			keys, ok := redisclient.ScanKeysWithTTL(scanCtx, rc, redisclient.KeyJWTRevokedPrefix+"*", 50_000)
			if !ok {
				middleware.SetRevokedJTISynced(false)
				return
			}
			now := time.Now()
			snapshot := make(map[string]int64, len(keys))
			for k, ttl := range keys {
				jti := strings.TrimPrefix(k, redisclient.KeyJWTRevokedPrefix)
				if jti != "" && ttl > 0 {
					snapshot[jti] = now.Add(ttl).Unix()
				}
			}
			middleware.LoadRevokedJTIs(snapshot)
		}

		hub.RegisterJWTRevoker(func(ev realtime.JWTRevocationEvent) {
			middleware.MarkJTIRevoked(ev.Jti, ev.ExpUnix)
		})
		hub.RegisterPubSubReconnectHook(func() {
			go syncRevokedJTIs(ctx)
		})
		hub.StartRedisBridge(ctx, rc)
		syncRevokedJTIs(ctx)

		middleware.SetTokenRevocationChecker(func(checkCtx context.Context, jti string) bool {
			if middleware.IsRevokedJTISynced() && hub.IsPubSubConnected() {
				return false
			}
			return redisclient.Exists(checkCtx, rc, redisclient.KeyJWTRevoked(jti))
		})
	} else {
		middleware.ResetRevokedJTICache()
		middleware.SetTokenRevocationChecker(nil)
	}
	minigamehandler.SpawnRoomSweeper(ctx, st)
	app := BuildExpressApp(st)
	return app, st, st.Realtime, nil
}
