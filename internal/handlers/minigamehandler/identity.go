// Package minigamehandler implements HTTP REST and SSE handlers for the standalone
// CNC Mini Games platform (Monopoly, Gunny II HD, UNO Studio-HD, Exploding Kittens Studio-HD)
// supporting both Registered Users (shared Code & Cafe HS256 JWT) and Signed Guests.
package minigamehandler

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/middleware"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

const (
	guestCookieName       = "cnc_mg_guest"
	guestTokenHeader      = "X-Guest-Token"
	guestTokenHeaderAlias = "X-Minigame-Guest-Token"
	guestCookieMaxAge     = 30 * 24 * 60 * 60 // 30 days
	maxImageURLChars      = 2048
)

// CallerIdentity unifies an authenticated Registered User or Signed Guest.
type CallerIdentity struct {
	PlayerType  string // "user" | "guest"
	PlayerID    uuid.UUID
	DisplayName string
	Username    string
	AvatarURL   string
	AvatarSeed  string
	GuestToken  string
}

func truncateRunes(s string, maxChars int) string {
	count := 0
	for i := range s {
		if count == maxChars {
			return s[:i]
		}
		count++
	}
	return s
}

func sanitizeImageURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return ""
		}
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		parsed, err := url.Parse(trimmed)
		if err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != "" {
			return truncateRunes(trimmed, maxImageURLChars)
		}
		return ""
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") && !strings.HasPrefix(trimmed, `/\`) {
		return truncateRunes(trimmed, maxImageURLChars)
	}
	return ""
}

func tokenSecret(st *state.AppState) string {
	if st == nil || st.Config == nil {
		return ""
	}
	return st.Config.AccessTokenSecret
}

func isProd(st *state.AppState) bool {
	return st != nil && st.Config != nil && st.Config.IsProduction
}

func setGuestCookie(w http.ResponseWriter, st *state.AppState, guestID uuid.UUID) string {
	if st == nil || st.CookieSigner == nil {
		return ""
	}
	signed := st.CookieSigner.Sign(guestID.String())
	http.SetCookie(w, &http.Cookie{
		Name:     guestCookieName,
		Value:    signed,
		Path:     "/",
		MaxAge:   guestCookieMaxAge,
		HttpOnly: true,
		Secure:   isProd(st),
		SameSite: http.SameSiteLaxMode,
	})
	return signed
}

func clearGuestCookie(w http.ResponseWriter, st *state.AppState) {
	http.SetCookie(w, &http.Cookie{
		Name:     guestCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   isProd(st),
		SameSite: http.SameSiteLaxMode,
	})
}

func extractGuestToken(r *http.Request, allowQuery bool) string {
	if raw := strings.TrimSpace(r.Header.Get(guestTokenHeader)); raw != "" {
		return raw
	}
	if raw := strings.TrimSpace(r.Header.Get(guestTokenHeaderAlias)); raw != "" {
		return raw
	}
	if allowQuery {
		if q := strings.TrimSpace(r.URL.Query().Get("guestToken")); q != "" {
			return q
		}
	}
	if c, err := r.Cookie(guestCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

func verifyGuestToken(st *state.AppState, signed string) (uuid.UUID, bool) {
	trimmed := strings.TrimSpace(signed)
	if st == nil || st.CookieSigner == nil || trimmed == "" {
		return uuid.Nil, false
	}
	rawID, ok := st.CookieSigner.Verify(trimmed)
	if !ok && strings.Contains(trimmed, " ") {
		// Standard base64 MACs may contain '+' which unencoded URL query strings decode as ' '.
		rawID, ok = st.CookieSigner.Verify(strings.ReplaceAll(trimmed, " ", "+"))
	}
	if !ok {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(rawID)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, false
	}
	return id, true
}

func resolveRegisteredProfile(r *http.Request, st *state.AppState, jwtUser middleware.JwtUser) CallerIdentity {
	displayName := strings.TrimSpace(jwtUser.FullName)
	if displayName == "" {
		displayName = strings.TrimSpace(jwtUser.DisplayName)
	}
	if displayName == "" {
		displayName = strings.TrimSpace(jwtUser.Username)
	}
	avatarURL := sanitizeImageURL(jwtUser.AvatarImageURL)
	if avatarURL == "" {
		avatarURL = sanitizeImageURL(jwtUser.AvatarURL)
	}

	id := CallerIdentity{
		PlayerType:  "user",
		PlayerID:    jwtUser.ID,
		DisplayName: displayName,
		Username:    strings.TrimSpace(jwtUser.Username),
		AvatarURL:   avatarURL,
	}
	if st == nil {
		return id
	}

	if st.UserCache != nil {
		if cached, ok := st.UserCache.Get(jwtUser.ID); ok {
			if strings.TrimSpace(cached.FullName) != "" {
				id.DisplayName = strings.TrimSpace(cached.FullName)
			}
			if strings.TrimSpace(cached.Username) != "" {
				id.Username = strings.TrimSpace(cached.Username)
			}
			if av := sanitizeImageURL(cached.AvatarImageURL); av != "" {
				id.AvatarURL = av
			}
			return id
		}
	}

	if st.Redis != nil {
		if cached, ok := redisclient.GetJSON[redisclient.CachedUserProfile](r.Context(), st.Redis, redisclient.KeyUserProfile(jwtUser.ID)); ok {
			if strings.TrimSpace(cached.FullName) != "" {
				id.DisplayName = strings.TrimSpace(cached.FullName)
			}
			if strings.TrimSpace(cached.Username) != "" {
				id.Username = strings.TrimSpace(cached.Username)
			}
			if av := sanitizeImageURL(cached.AvatarImageURL); av != "" {
				id.AvatarURL = av
			}
			if st.UserCache != nil {
				st.UserCache.Set(state.CachedUserProfile{
					ID:             jwtUser.ID,
					Username:       id.Username,
					FullName:       id.DisplayName,
					AvatarImageURL: id.AvatarURL,
					CachedAt:       time.Now().UTC(),
				})
			}
			return id
		}
	}

	// Optional read-only profile lookup when sharing PostgreSQL with cnc-blog-api.
	// Gracefully ignored if the users table does not exist on a standalone DB.
	if st.DB != nil && (id.AvatarURL == "" || id.DisplayName == "" || id.DisplayName == id.Username) {
		qCtx, cancel := context.WithTimeout(r.Context(), 1*time.Second)
		defer cancel()
		var dbUser, dbFull, dbAvatar string
		err := st.DB.QueryRow(
			qCtx,
			"SELECT COALESCE(username, ''), COALESCE(full_name, ''), COALESCE(avatar_image_url, '') FROM users WHERE id = $1",
			jwtUser.ID,
		).Scan(&dbUser, &dbFull, &dbAvatar)
		if err == nil {
			if strings.TrimSpace(dbFull) != "" {
				id.DisplayName = strings.TrimSpace(dbFull)
			} else if strings.TrimSpace(dbUser) != "" && id.DisplayName == "" {
				id.DisplayName = strings.TrimSpace(dbUser)
			}
			if strings.TrimSpace(dbUser) != "" {
				id.Username = strings.TrimSpace(dbUser)
			}
			if av := sanitizeImageURL(dbAvatar); av != "" {
				id.AvatarURL = av
			}
			if st.UserCache != nil {
				st.UserCache.Set(state.CachedUserProfile{
					ID:             jwtUser.ID,
					Username:       id.Username,
					FullName:       id.DisplayName,
					AvatarImageURL: id.AvatarURL,
					CachedAt:       time.Now().UTC(),
				})
			}
		}
	}
	return id
}

// resolveCallerIdentity inspects optional Bearer JWT (highest priority) or Signed Guest token.
// Returns (nil, nil) if caller provided neither.
// Rejects invalid Bearer JWTs and ALREADY-CLAIMED guest tokens with HTTP 401.
func resolveCallerIdentity(r *http.Request, st *state.AppState, allowQueryToken bool) (*CallerIdentity, *apperr.AppError) {
	// 1. Registered user via Bearer JWT (header or SSE query param).
	var bearer string
	if tok, ok := middleware.ExtractBearerToken(r.Header.Get("Authorization")); ok {
		bearer = tok
	} else if allowQueryToken {
		bearer = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if bearer != "" {
		jwtUser, appErr := middleware.VerifyJWT(bearer, tokenSecret(st))
		if appErr != nil {
			return nil, appErr
		}
		ident := resolveRegisteredProfile(r, st, jwtUser)
		return &ident, nil
	}

	// 2. Signed Guest via X-Guest-Token, ?guestToken=, or cnc_mg_guest cookie.
	rawGuest := extractGuestToken(r, allowQueryToken)
	if rawGuest == "" {
		return nil, nil
	}
	guestID, ok := verifyGuestToken(st, rawGuest)
	if !ok {
		return nil, nil
	}

	mgr := managerForState(st)
	var doc *mgmodel.GuestProfileDoc
	if st != nil && st.DB != nil {
		loaded, appErr := mgmodel.FindGuestProfileByID(r.Context(), st.DB, guestID)
		if appErr != nil {
			return nil, appErr
		}
		doc = loaded
	} else {
		doc = mgr.getMemGuest(guestID)
	}
	if doc == nil {
		return nil, nil
	}
	if doc.ClaimedByUserID != nil {
		return nil, apperr.StatusMessage(http.StatusUnauthorized, "Phiên khách này đã được liên kết với tài khoản, vui lòng đăng nhập")
	}
	return &CallerIdentity{
		PlayerType:  "guest",
		PlayerID:    doc.ID,
		DisplayName: doc.DisplayName,
		AvatarSeed:  doc.AvatarSeed,
		GuestToken:  rawGuest,
	}, nil
}

type guestSessionRequest struct {
	DisplayName string `json:"displayName"`
}

type guestSessionResponse struct {
	Profile    mgmodel.GuestProfileJSON `json:"profile"`
	GuestToken string                   `json:"guestToken"`
}

// POST /api/minigames/guest-session
// Reuses an existing valid unclaimed signed guest session if presented, or mints a fresh signed guest profile.
func createOrResumeGuestSession(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "mg:guest:create", redisclient.ClientIP(r), 30, 10*time.Minute) {
		return
	}
	body, appErr := apperr.DecodeAppJSON[guestSessionRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	mgr := managerForState(st)
	if rawTok := extractGuestToken(r, false); rawTok != "" {
		if guestID, ok := verifyGuestToken(st, rawTok); ok {
			var doc *mgmodel.GuestProfileDoc
			if st != nil && st.DB != nil {
				doc, _ = mgmodel.FindGuestProfileByID(r.Context(), st.DB, guestID)
			} else {
				doc = mgr.getMemGuest(guestID)
			}
			if doc != nil && doc.ClaimedByUserID == nil {
				if clean := mgmodel.SanitizeGuestDisplayName(body.DisplayName); len([]rune(clean)) >= mgmodel.MinGuestNameRunes && clean != doc.DisplayName {
					if st != nil && st.DB != nil {
						if updated, err := mgmodel.UpdateGuestDisplayName(r.Context(), st.DB, guestID, clean); err == nil && updated != nil {
							doc = updated
							bumpAllLeaderboardVersions(r.Context(), st)
						}
					} else {
						doc = mgr.updateMemGuestName(guestID, clean)
						gunnyManagerForState(st).updateMemGunnyGuestName(guestID, clean)
						unoManagerForState(st).updateMemUnoGuestName(guestID, clean)
						kittensManagerForState(st).updateMemKittensGuestName(guestID, clean)
						bomberManagerForState(st).updateMemBomberGuestName(guestID, clean)
						ludoManagerForState(st).updateMemLudoGuestName(guestID, clean)
						bauCuaManagerForState(st).updateMemBauCuaGuestName(guestID, clean)
						skyGardenManagerForState(st).updateMemSkyGardenGuestName(guestID, clean)
						updateAllBoardMemGuestNames(st, guestID, clean)
					}
				}
				signed := setGuestCookie(w, st, doc.ID)
				apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
				apperr.WriteExpressJSON(w, http.StatusOK, guestSessionResponse{
					Profile:    doc.ToJSON(signed),
					GuestToken: signed,
				})
				return
			}
		}
	}

	var doc *mgmodel.GuestProfileDoc
	if st != nil && st.DB != nil {
		var createErr *apperr.AppError
		doc, createErr = mgmodel.CreateGuestProfile(r.Context(), st.DB, body.DisplayName)
		if createErr != nil {
			createErr.WriteResponse(w)
			return
		}
	} else {
		doc = mgr.createMemGuest(body.DisplayName)
	}

	signed := setGuestCookie(w, st, doc.ID)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusCreated, guestSessionResponse{
		Profile:    doc.ToJSON(signed),
		GuestToken: signed,
	})
}

// GET /api/minigames/guest-session
func getGuestSession(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	rawTok := extractGuestToken(r, false)
	guestID, ok := verifyGuestToken(st, rawTok)
	if !ok {
		apperr.StatusMessage(http.StatusUnauthorized, "Phiên khách không hợp lệ hoặc đã hết hạn").WriteResponse(w)
		return
	}
	mgr := managerForState(st)
	var doc *mgmodel.GuestProfileDoc
	if st != nil && st.DB != nil {
		loaded, appErr := mgmodel.FindGuestProfileByID(r.Context(), st.DB, guestID)
		if appErr != nil {
			appErr.WriteResponse(w)
			return
		}
		doc = loaded
	} else {
		doc = mgr.getMemGuest(guestID)
	}
	if doc == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy hồ sơ khách").WriteResponse(w)
		return
	}
	if doc.ClaimedByUserID != nil {
		apperr.StatusMessage(http.StatusUnauthorized, "Phiên khách này đã được liên kết với tài khoản, vui lòng đăng nhập").WriteResponse(w)
		return
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, guestSessionResponse{
		Profile:    doc.ToJSON(rawTok),
		GuestToken: rawTok,
	})
}

// PATCH /api/minigames/guest-session
func patchGuestSession(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "mg:guest:patch", redisclient.ClientIP(r), 30, 5*time.Minute) {
		return
	}
	rawTok := extractGuestToken(r, false)
	guestID, ok := verifyGuestToken(st, rawTok)
	if !ok {
		apperr.StatusMessage(http.StatusUnauthorized, "Phiên khách không hợp lệ hoặc đã hết hạn").WriteResponse(w)
		return
	}
	body, appErr := apperr.DecodeAppJSON[guestSessionRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	cleanName := mgmodel.SanitizeGuestDisplayName(body.DisplayName)
	if len([]rune(cleanName)) < mgmodel.MinGuestNameRunes {
		apperr.StatusMessage(http.StatusBadRequest, "Tên hiển thị phải từ 2 đến 28 ký tự").WriteResponse(w)
		return
	}

	mgr := managerForState(st)
	var existing *mgmodel.GuestProfileDoc
	if st != nil && st.DB != nil {
		var findErr *apperr.AppError
		existing, findErr = mgmodel.FindGuestProfileByID(r.Context(), st.DB, guestID)
		if findErr != nil {
			findErr.WriteResponse(w)
			return
		}
	} else {
		existing = mgr.getMemGuest(guestID)
	}
	if existing == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy hồ sơ khách").WriteResponse(w)
		return
	}
	if existing.ClaimedByUserID != nil {
		apperr.StatusMessage(http.StatusUnauthorized, "Phiên khách này đã được liên kết với tài khoản, vui lòng đăng nhập").WriteResponse(w)
		return
	}

	gunnyMgr := gunnyManagerForState(st)
	unoMgr := unoManagerForState(st)
	kittensMgr := kittensManagerForState(st)
	var doc *mgmodel.GuestProfileDoc
	if st != nil && st.DB != nil {
		updated, updErr := mgmodel.UpdateGuestDisplayName(r.Context(), st.DB, guestID, cleanName)
		if updErr != nil {
			updErr.WriteResponse(w)
			return
		}
		doc = updated
		bumpAllLeaderboardVersions(r.Context(), st)
	} else {
		doc = mgr.updateMemGuestName(guestID, cleanName)
		if doc == nil {
			apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy hồ sơ khách").WriteResponse(w)
			return
		}
		gunnyMgr.updateMemGunnyGuestName(guestID, cleanName)
		unoMgr.updateMemUnoGuestName(guestID, cleanName)
		kittensMgr.updateMemKittensGuestName(guestID, cleanName)
		bomberManagerForState(st).updateMemBomberGuestName(guestID, cleanName)
		ludoManagerForState(st).updateMemLudoGuestName(guestID, cleanName)
		bauCuaManagerForState(st).updateMemBauCuaGuestName(guestID, cleanName)
		skyGardenManagerForState(st).updateMemSkyGardenGuestName(guestID, cleanName)
		updateAllBoardMemGuestNames(st, guestID, cleanName)
	}

	signed := setGuestCookie(w, st, doc.ID)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, guestSessionResponse{
		Profile:    doc.ToJSON(signed),
		GuestToken: signed,
	})
}

type claimGuestRequest struct {
	GuestToken string `json:"guestToken"`
}

type claimGuestResponse struct {
	Claimed     bool   `json:"claimed"`
	MergedGames int    `json:"mergedGames"`
	UserID      string `json:"userId"`
}

// POST /api/minigames/guest-session/claim
// Requires Bearer JWT + signed guest token (in JSON body, X-Guest-Token header, or cnc_mg_guest cookie).
func claimGuestSession(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "mg:guest:claim", redisclient.ClientIP(r), 20, 10*time.Minute) {
		return
	}
	jwtUser, authErr := middleware.AuthenticateRequest(r, tokenSecret(st))
	if authErr != nil {
		authErr.WriteResponse(w)
		return
	}
	body, appErr := apperr.DecodeAppJSON[claimGuestRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	rawGuest := strings.TrimSpace(body.GuestToken)
	if rawGuest == "" {
		rawGuest = extractGuestToken(r, false)
	}
	guestID, ok := verifyGuestToken(st, rawGuest)
	if !ok {
		apperr.StatusMessage(http.StatusBadRequest, "Token phiên khách không hợp lệ").WriteResponse(w)
		return
	}

	reg := resolveRegisteredProfile(r, st, jwtUser)
	mgr := managerForState(st)
	gunnyMgr := gunnyManagerForState(st)
	unoMgr := unoManagerForState(st)
	kittensMgr := kittensManagerForState(st)
	mergedGames := 0
	if st != nil && st.DB != nil {
		var claimErr *apperr.AppError
		mergedGames, claimErr = mgmodel.ClaimGuestProfileToUser(
			r.Context(), st.DB, guestID, reg.PlayerID, reg.Username, reg.DisplayName, reg.AvatarURL,
		)
		if claimErr != nil {
			claimErr.WriteResponse(w)
			return
		}
		bumpAllLeaderboardVersions(r.Context(), st)
	} else {
		var claimErr *apperr.AppError
		mergedGames, claimErr = mgr.claimMemGuestToUser(guestID, reg)
		if claimErr != nil {
			claimErr.WriteResponse(w)
			return
		}
		mergedGames += gunnyMgr.claimMemGunnyGuestToUser(guestID, reg)
		mergedGames += unoMgr.claimMemUnoGuestToUser(guestID, reg)
		mergedGames += kittensMgr.claimMemKittensGuestToUser(guestID, reg)
		mergedGames += bomberManagerForState(st).claimMemBomberGuestToUser(guestID, reg)
		mergedGames += ludoManagerForState(st).claimMemLudoGuestToUser(guestID, reg)
		mergedGames += bauCuaManagerForState(st).claimMemBauCuaGuestToUser(guestID, reg)
		mergedGames += skyGardenManagerForState(st).claimMemSkyGardenGuestToUser(guestID, reg)
		mergedGames += claimAllBoardMemGuestToUser(st, guestID, reg)
	}

	clearGuestCookie(w, st)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, claimGuestResponse{
		Claimed:     true,
		MergedGames: mergedGames,
		UserID:      reg.PlayerID.String(),
	})
}

func formatTimeISO(t time.Time) string {
	return base.FormatJSISO(t.UTC())
}
