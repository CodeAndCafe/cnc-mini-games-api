package minigamehandler

import (
	"context"
	"crypto/rand"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// roomIndex provides a thread-safe generic lookup table for active rooms indexed by UUID and 6-char code.
type roomIndex[R any] struct {
	mu     sync.RWMutex
	byID   map[uuid.UUID]R
	byCode map[string]R
}

func newRoomIndex[R any]() roomIndex[R] {
	return roomIndex[R]{
		byID:   make(map[uuid.UUID]R),
		byCode: make(map[string]R),
	}
}

func (idx *roomIndex[R]) allocateUniqueCodeLocked() string {
	for i := 0; i < 32; i++ {
		code := generateRoomCode()
		if _, exists := idx.byCode[code]; !exists {
			return code
		}
	}
	return strings.ToUpper(base.UUIDRandomSuffix(base.GenerateUUID(), 6))
}

func (idx *roomIndex[R]) get(idOrCode string) (R, bool) {
	var zero R
	trimmed := strings.TrimSpace(idOrCode)
	if trimmed == "" {
		return zero, false
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if uid, err := uuid.Parse(trimmed); err == nil {
		if rm, ok := idx.byID[uid]; ok {
			return rm, true
		}
	}
	rm, ok := idx.byCode[strings.ToUpper(trimmed)]
	return rm, ok
}

func (idx *roomIndex[R]) delete(id uuid.UUID, code string) {
	idx.mu.Lock()
	delete(idx.byID, id)
	delete(idx.byCode, code)
	idx.mu.Unlock()
}

func (idx *roomIndex[R]) snapshotList() []R {
	idx.mu.RLock()
	out := make([]R, 0, len(idx.byID))
	for _, rm := range idx.byID {
		out = append(out, rm)
	}
	idx.mu.RUnlock()
	return out
}

func generateRoomCode() string {
	var buf [6]byte
	_, _ = rand.Read(buf[:])
	var b strings.Builder
	b.Grow(6)
	for _, v := range buf {
		b.WriteByte(roomCodeAlphabet[int(v)%len(roomCodeAlphabet)])
	}
	return b.String()
}

func allowLimit(w http.ResponseWriter, r *http.Request, st *state.AppState, scope string, max int, window time.Duration) bool {
	if st == nil {
		return true
	}
	return redisclient.EnforceRateLimit(w, r, st.Redis, scope, redisclient.ClientIP(r), max, window)
}

func bumpAllLeaderboardVersions(ctx context.Context, st *state.AppState) {
	if st == nil || st.Redis == nil {
		return
	}
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameGunnyLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameUnoLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameKittensLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameBomberLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameLudoLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameBauCuaLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameSkyGardenLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameChessLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameXiangqiLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameDominoLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameGoLeaderboardVersion)
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameGlobalLeaderboardVersion)
}

func bumpGameLeaderboardVersion(ctx context.Context, st *state.AppState, gameVersionKey string) {
	if st == nil || st.Redis == nil {
		return
	}
	if gameVersionKey != "" {
		redisclient.BumpVersion(ctx, st.Redis, gameVersionKey)
	}
	redisclient.BumpVersion(ctx, st.Redis, redisclient.KeyMinigameGlobalLeaderboardVersion)
}

// weightedMergeELO merges guest and user ELO ratings weighted by games played,
// preventing disposable guest ELO cherry-picking while preserving fair history merges.
func weightedMergeELO(userELO, userGames, guestELO, guestGames, minELO int) int {
	if userGames <= 0 {
		if guestELO < minELO {
			return minELO
		}
		return guestELO
	}
	if guestGames <= 0 {
		if userELO < minELO {
			return minELO
		}
		return userELO
	}
	total := userGames + guestGames
	merged := int(math.Round(float64(userELO*userGames+guestELO*guestGames) / float64(total)))
	if merged < minELO {
		return minELO
	}
	return merged
}

func paginateSlice[T any](all []T, limit, offset int) ([]T, int) {
	total := len(all)
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	out := make([]T, end-offset)
	copy(out, all[offset:end])
	return out, total
}

func cachedLeaderboardPage[P any](
	ctx context.Context,
	st *state.AppState,
	versionKey string,
	cacheKeyFn func(uint64) string,
	loadFn func() (P, *apperr.AppError),
) (P, *apperr.AppError) {
	var zero P
	cacheKey := ""
	if st != nil && st.Redis != nil {
		ver := redisclient.GetVersion(ctx, st.Redis, versionKey)
		cacheKey = cacheKeyFn(ver)
		if cached, ok := redisclient.GetJSON[P](ctx, st.Redis, cacheKey); ok {
			return cached, nil
		}
	}
	loaded, qErr := loadFn()
	if qErr != nil {
		return zero, qErr
	}
	if st != nil && st.Redis != nil && cacheKey != "" {
		redisclient.SetJSONExactAsync(st.Redis, cacheKey, loaded, redisclient.TTLMinigameLeaderboard)
	}
	return loaded, nil
}
