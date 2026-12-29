package ssoauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/middleware"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/realtime"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// RegisterRoutes mounts Rauthy OIDC SSO, profile lookup, and JWT-revoking logout routes.
func RegisterRoutes(mux *http.ServeMux, st *state.AppState) {
	mux.HandleFunc("GET /auth/rauthy", func(w http.ResponseWriter, r *http.Request) {
		rauthyLogin(w, r, st)
	})
	mux.HandleFunc("GET /auth/rauthy/login", func(w http.ResponseWriter, r *http.Request) {
		rauthyLogin(w, r, st)
	})
	mux.HandleFunc("GET /auth/rauthy/callback", func(w http.ResponseWriter, r *http.Request) {
		rauthyCallback(w, r, st)
	})
	mux.HandleFunc("GET /auth/sso-callback", func(w http.ResponseWriter, r *http.Request) {
		ssoCallback(w, r)
	})
	mux.HandleFunc("GET /auth/logout", func(w http.ResponseWriter, r *http.Request) {
		logout(w, r, st)
	})
	mux.HandleFunc("POST /auth/logout", func(w http.ResponseWriter, r *http.Request) {
		logout(w, r, st)
	})
	mux.HandleFunc("POST /api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		logout(w, r, st)
	})
	mux.HandleFunc("POST /api/users/login", func(w http.ResponseWriter, r *http.Request) {
		login(w, r, st)
	})
	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		login(w, r, st)
	})
	mux.HandleFunc("GET /api/users/profile", func(w http.ResponseWriter, r *http.Request) {
		profile(w, r, st)
	})
	mux.HandleFunc("GET /api/auth/me", func(w http.ResponseWriter, r *http.Request) {
		profile(w, r, st)
	})
}

func httpClientFor(st *state.AppState) *http.Client {
	if st != nil && st.HTTPClient != nil {
		return st.HTTPClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func isUndefinedTableErr(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42P01"
}

// GET /auth/rauthy (and GET /auth/rauthy/login) - initiates Rauthy OIDC Auth Code + PKCE (S256).
func rauthyLogin(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st == nil || st.Config == nil || st.Config.Rauthy == nil {
		unconfiguredRauthyErr().WriteResponse(w)
		return
	}
	cfg := st.Config.Rauthy

	csrfState, err := generateCSRFState()
	if err != nil {
		apperr.Internal(fmt.Sprintf("Failed to generate CSRF state: %v", err)).WriteResponse(w)
		return
	}
	pkceVerifier, err := generatePKCEVerifier()
	if err != nil {
		apperr.Internal(fmt.Sprintf("Failed to generate PKCE verifier: %v", err)).WriteResponse(w)
		return
	}
	pkceChallenge := computePKCEChallenge(pkceVerifier)

	q := parseQueryOrEmpty(r)
	safeRedirect := sanitizeSafeRelativeRedirect(q.Get("redirect"))

	nowUnix := time.Now().UTC().Unix()
	var exp int64
	if nowUnix > math.MaxInt64-stateTTLSecs {
		exp = math.MaxInt64
	} else {
		exp = nowUnix + stateTTLSecs
	}
	cookiePayload := buildStateCookiePayload(csrfState, pkceVerifier, exp, safeRedirect)
	cookieMaxAge := stateTTLSecs
	if st.Redis != nil {
		if redisclient.SetString(r.Context(), st.Redis, redisclient.KeyOIDCState(csrfState), pkceVerifier, redisclient.TTLOIDCState) {
			oidcExp := nowUnix + int64(redisclient.TTLOIDCState.Seconds())
			cookiePayload = buildStateCookiePayload(csrfState, "", oidcExp, safeRedirect)
			cookieMaxAge = int(redisclient.TTLOIDCState.Seconds())
		}
	}

	authURL, err := url.Parse(cfg.AuthorizationURL)
	if err != nil || authURL.Scheme == "" {
		errMsg := "missing URL scheme"
		if err != nil {
			errMsg = err.Error()
		}
		apperr.Internal(fmt.Sprintf("Invalid Rauthy authorization URL: %s", errMsg)).WriteResponse(w)
		return
	}

	pairs := []queryPair{
		{key: "response_type", val: "code"},
		{key: "client_id", val: cfg.ClientID},
	}
	if cfg.CallbackURL != nil {
		pairs = append(pairs, queryPair{key: "redirect_uri", val: *cfg.CallbackURL})
	}
	pairs = append(pairs,
		queryPair{key: "scope", val: "openid profile email"},
		queryPair{key: "state", val: csrfState},
		queryPair{key: "code_challenge", val: pkceChallenge},
		queryPair{key: "code_challenge_method", val: "S256"},
	)
	encoded := encodeFormPairs(pairs)
	if authURL.RawQuery != "" {
		authURL.RawQuery += "&" + encoded
	} else {
		authURL.RawQuery = encoded
	}

	location := authURL.String()
	if appErr := validateRedirectLocation(location); appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	if st.CookieSigner == nil {
		apperr.Internal("Failed to sign state cookie: nil cookie signer").WriteResponse(w)
		return
	}
	signed := st.CookieSigner.Sign(cookiePayload)
	w.Header().Add("Set-Cookie", formatStateCookieHeader(encodeCookieValue(signed), st.Config.IsProduction, cookieMaxAge))
	w.Header().Set("Location", location)
	w.WriteHeader(http.StatusFound)
}

type sharedUserRow struct {
	ID             uuid.UUID
	Username       string
	Email          string
	FullName       string
	AvatarImageURL *string
	AuthProvider   *string
	EmailVerified  bool
}

func upsertSharedSSOUser(ctx context.Context, st *state.AppState, prof ssoProfile) (middleware.JwtUser, *apperr.AppError) {
	if st == nil || st.DB == nil {
		// In-memory / DB-less dev or test mode: issue JWT directly from verified OIDC profile.
		return middleware.JwtUser{
			ID:             base.GenerateUUID(),
			Username:       prof.username,
			Email:          strings.ToLower(strings.TrimSpace(prof.email)),
			FullName:       prof.fullName,
			AvatarImageURL: "https://api.dicebear.com/7.x/avataaars/svg?seed=" + prof.username,
		}, nil
	}

	var existing sharedUserRow
	err := st.DB.QueryRow(
		ctx,
		"SELECT id, username, email, COALESCE(full_name, ''), avatar_image_url, auth_provider, email_verified "+
			"FROM users WHERE LOWER(email) = LOWER($1) ORDER BY (email = $1) DESC LIMIT 1",
		prof.email,
	).Scan(
		&existing.ID,
		&existing.Username,
		&existing.Email,
		&existing.FullName,
		&existing.AvatarImageURL,
		&existing.AuthProvider,
		&existing.EmailVerified,
	)

	if err != nil && isUndefinedTableErr(err) {
		// Standalone isolated DB without blog users table: issue deterministic claim-bearing JWT cleanly.
		return middleware.JwtUser{
			ID:             base.GenerateUUID(),
			Username:       prof.username,
			Email:          strings.ToLower(strings.TrimSpace(prof.email)),
			FullName:       prof.fullName,
			AvatarImageURL: "https://api.dicebear.com/7.x/avataaars/svg?seed=" + prof.username,
		}, nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return middleware.JwtUser{}, apperr.Internal(err.Error())
	}

	if errors.Is(err, pgx.ErrNoRows) {
		finalUsername := prof.username
		if isReservedSSOUsername(finalUsername) {
			finalUsername = "user_" + base.UUIDRandomSuffix(base.GenerateUUID(), 6)
		} else {
			var exists bool
			if uErr := st.DB.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE LOWER(username) = LOWER($1))", finalUsername).Scan(&exists); uErr == nil && exists {
				finalUsername = finalUsername + "_" + base.UUIDRandomSuffix(base.GenerateUUID(), 6)
			}
		}

		placeholderPW, pwErr := generateSSOPlaceholderPassword()
		if pwErr != nil {
			return middleware.JwtUser{}, apperr.Internal(fmt.Sprintf("Failed to generate placeholder password: %v", pwErr))
		}
		hashedPW, appErr := middleware.HashPassword(placeholderPW)
		if appErr != nil {
			return middleware.JwtUser{}, appErr
		}

		now := time.Now().UTC()
		newID := base.GenerateUUID()
		normEmail := strings.ToLower(strings.TrimSpace(prof.email))
		dob := "2000-01-01"
		avatarURL := "https://api.dicebear.com/7.x/avataaars/svg?seed=" + finalUsername

		if _, insErr := st.DB.Exec(
			ctx,
			"INSERT INTO users ("+
				"id, username, email, password, full_name, date_of_birth, "+
				"avatar_image_url, auth_provider, auth_provider_id, is_sso_user, "+
				"email_verified, email_verified_at, created_at, updated_at, version"+
				") VALUES ($1, $2, $3, $4, $5, $6, $7, 'rauthy', $8, TRUE, TRUE, $9, $9, $9, 0)",
			newID, finalUsername, normEmail, hashedPW, prof.fullName, dob, avatarURL, prof.profileID, now,
		); insErr != nil {
			return middleware.JwtUser{}, apperr.Internal(insErr.Error())
		}

		return middleware.JwtUser{
			ID:             newID,
			Username:       finalUsername,
			Email:          normEmail,
			FullName:       prof.fullName,
			AvatarImageURL: avatarURL,
		}, nil
	}

	// Existing user in shared users table.
	if !existing.EmailVerified {
		// Pre-account-takeover defense: clear any unverified local password and pending tokens
		// before promoting this account to verified SSO ownership.
		tx, txErr := st.DB.Begin(ctx)
		if txErr != nil {
			return middleware.JwtUser{}, apperr.Internal(txErr.Error())
		}
		defer func() { _ = tx.Rollback(ctx) }()

		now := time.Now().UTC()
		if _, upErr := tx.Exec(
			ctx,
			"UPDATE users SET full_name = $1, auth_provider = 'rauthy', auth_provider_id = $2, "+
				"is_sso_user = TRUE, password = NULL, email_verified = TRUE, "+
				"email_verified_at = COALESCE(email_verified_at, $3), updated_at = $3, version = version + 1 "+
				"WHERE id = $4",
			prof.fullName, prof.profileID, now, existing.ID,
		); upErr != nil {
			return middleware.JwtUser{}, apperr.Internal(upErr.Error())
		}
		// Safely invalidate pending local verification/reset tokens if those blog tables exist.
		for _, tokSQL := range []string{
			"UPDATE email_verification_tokens SET used_at = $1 WHERE user_id = $2 AND used_at IS NULL",
			"UPDATE password_reset_tokens SET used_at = $1 WHERE user_id = $2 AND used_at IS NULL",
		} {
			if _, spErr := tx.Exec(ctx, "SAVEPOINT sp_tok"); spErr == nil {
				if _, execErr := tx.Exec(ctx, tokSQL, now, existing.ID); execErr != nil {
					if isUndefinedTableErr(execErr) {
						_, _ = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT sp_tok")
					} else {
						return middleware.JwtUser{}, apperr.Internal(execErr.Error())
					}
				}
				_, _ = tx.Exec(ctx, "RELEASE SAVEPOINT sp_tok")
			}
		}
		if cErr := tx.Commit(ctx); cErr != nil {
			return middleware.JwtUser{}, apperr.Internal(cErr.Error())
		}
	} else {
		shouldLinkRauthy := existing.AuthProvider == nil ||
			*existing.AuthProvider == "" ||
			*existing.AuthProvider == "authentik" ||
			*existing.AuthProvider == "local"
		var upErr error
		if shouldLinkRauthy {
			_, upErr = st.DB.Exec(
				ctx,
				"UPDATE users SET full_name = $1, auth_provider = 'rauthy', auth_provider_id = $2, updated_at = NOW() WHERE id = $3",
				prof.fullName, prof.profileID, existing.ID,
			)
		} else {
			_, upErr = st.DB.Exec(
				ctx,
				"UPDATE users SET full_name = $1, updated_at = NOW() WHERE id = $2",
				prof.fullName, existing.ID,
			)
		}
		if upErr != nil {
			return middleware.JwtUser{}, apperr.Internal(upErr.Error())
		}
	}

	if st.UserCache != nil {
		st.UserCache.Delete(existing.ID)
	}
	if st.Redis != nil {
		redisclient.Delete(ctx, st.Redis, redisclient.KeyUserProfile(existing.ID))
	}

	av := ""
	if existing.AvatarImageURL != nil {
		av = sanitizeImageURL(*existing.AvatarImageURL)
	}
	return middleware.JwtUser{
		ID:             existing.ID,
		Username:       existing.Username,
		Email:          existing.Email,
		FullName:       prof.fullName,
		AvatarImageURL: av,
	}, nil
}

// GET /auth/rauthy/callback - completes Rauthy OIDC + PKCE login and redirects with JWT.
func rauthyCallback(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st == nil || st.Config == nil || st.Config.Rauthy == nil {
		unconfiguredRauthyErr().WriteResponse(w)
		return
	}
	cfg := st.Config.Rauthy
	q := parseQueryOrEmpty(r)

	appURL := strings.TrimRight(st.Config.AppURL, "/")
	failureRedirect := appURL + "/login?error=auth_failed"
	clearCookie := func() {
		w.Header().Add("Set-Cookie", formatClearStateCookie(st.Config.IsProduction))
	}
	respondClearedErr := func(appErr *apperr.AppError) {
		clearCookie()
		appErr.WriteResponse(w)
	}
	respondClearedRedirect := func(location string) {
		if appErr := validateRedirectLocation(location); appErr != nil {
			appErr.WriteResponse(w)
			return
		}
		clearCookie()
		w.Header().Set("Location", location)
		w.WriteHeader(http.StatusFound)
	}

	if errCode := q.Get("error"); errCode != "" {
		if errCode == "access_denied" {
			respondClearedRedirect(failureRedirect)
			return
		}
		msg := q.Get("error_description")
		if msg == "" {
			msg = errCode
		}
		respondClearedErr(apperr.Internal(msg))
		return
	}

	code := q.Get("code")
	if code == "" {
		rauthyLogin(w, r, st)
		return
	}

	nowUnix := time.Now().UTC().Unix()
	pkceVerifier, safeRedirect, ok := verifyCSRFStateAndPKCEWithRedis(r.Context(), st.Redis, st.CookieSigner, r, q.Get("state"), nowUnix)
	if !ok {
		respondClearedRedirect(failureRedirect)
		return
	}

	formPairs := []queryPair{
		{key: "grant_type", val: "authorization_code"},
		{key: "client_id", val: cfg.ClientID},
		{key: "client_secret", val: cfg.ClientSecret},
		{key: "code", val: code},
		{key: "code_verifier", val: pkceVerifier},
	}
	if cfg.CallbackURL != nil {
		formPairs = append(formPairs, queryPair{key: "redirect_uri", val: *cfg.CallbackURL})
	}
	formBody := encodeFormPairs(formPairs)

	tokenReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, cfg.TokenURL, strings.NewReader(formBody))
	if err != nil {
		slog.Error("Rauthy OIDC token exchange request build error", "error", err)
		respondClearedErr(apperr.Internal("Failed to obtain access token"))
		return
	}
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := httpClientFor(st)
	tokenResp, err := client.Do(tokenReq)
	if err != nil {
		slog.Error("Rauthy OIDC token exchange network error", "error", err)
		respondClearedErr(apperr.Internal("Failed to obtain access token"))
		return
	}
	defer tokenResp.Body.Close()

	if tokenResp.StatusCode < 200 || tokenResp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(tokenResp.Body, 4096))
		slog.Error("Rauthy OIDC token endpoint returned error", "status", tokenResp.Status, "body", string(errBody))
		respondClearedErr(apperr.Internal("Failed to obtain access token"))
		return
	}

	rawTokenBytes, err := io.ReadAll(io.LimitReader(tokenResp.Body, 1<<20))
	if err != nil {
		respondClearedErr(apperr.Internal(fmt.Sprintf("Invalid token response: %v", err)))
		return
	}

	tokenBody, err := parseTokenResponse(rawTokenBytes)
	if err != nil {
		respondClearedErr(apperr.Internal(err.Error()))
		return
	}

	if tokenBody.IDToken == nil || *tokenBody.IDToken == "" {
		respondClearedErr(apperr.Internal("ID token not present in token response"))
		return
	}

	claims, decodeErrMsg, ok := decodeIDTokenClaims(*tokenBody.IDToken)
	if !ok {
		respondClearedErr(apperr.Internal(decodeErrMsg))
		return
	}

	nowSecs := float64(time.Now().UTC().UnixNano()) / 1e9
	validation := validateIDTokenClaims(&claims, cfg.IssuerBase, cfg.ClientID, nowSecs)
	var sub string
	switch validation.kind {
	case idTokenValid:
		sub = validation.sub
	case idTokenMissingRequired:
		respondClearedErr(apperr.Internal(validation.message))
		return
	case idTokenFailed:
		respondClearedRedirect(failureRedirect)
		return
	}

	needsUserinfo := isBlankPtr(claims.Email) ||
		(isBlankPtr(claims.Name) && isBlankPtr(claims.GivenName) && isBlankPtr(claims.FamilyName))
	if needsUserinfo && tokenBody.AccessToken != nil && *tokenBody.AccessToken != "" {
		if uiReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, cfg.UserinfoURL, nil); err == nil {
			uiReq.Header.Set("Authorization", "Bearer "+*tokenBody.AccessToken)
			if uiResp, err := client.Do(uiReq); err == nil {
				func() {
					defer uiResp.Body.Close()
					if uiResp.StatusCode >= 200 && uiResp.StatusCode < 300 {
						var info userInfoClaims
						if err := json.NewDecoder(io.LimitReader(uiResp.Body, 1<<20)).Decode(&info); err == nil {
							mergeUserinfoClaims(&claims, info)
						}
					}
				}()
			}
		}
	}

	prof, appErr := extractSSOProfile(&claims, sub)
	if appErr != nil {
		respondClearedErr(appErr)
		return
	}

	jwtUser, appErr := upsertSharedSSOUser(r.Context(), st, prof)
	if appErr != nil {
		slog.Error("Rauthy SSO user upsert failed", "error", appErr)
		respondClearedErr(appErr)
		return
	}

	token, appErr := middleware.SignJWT(jwtUser, st.Config.AccessTokenSecret)
	if appErr != nil {
		respondClearedErr(appErr)
		return
	}

	successURL := fmt.Sprintf("%s/auth/sso-callback?token=%s&userId=%s", appURL, url.QueryEscape(token), url.QueryEscape(jwtUser.ID.String()))
	if safeRedirect != "" {
		successURL += "&redirect=" + url.QueryEscape(safeRedirect)
	}
	respondClearedRedirect(successURL)
}

type ssoCallbackResponse struct {
	Token   string `json:"token"`
	UserID  string `json:"userId"`
	Success bool   `json:"success"`
}

// GET /auth/sso-callback - JSON helper mirroring token/userId query params.
func ssoCallback(w http.ResponseWriter, r *http.Request) {
	q := parseQueryOrEmpty(r)
	token := q.Get("token")
	userID := q.Get("userId")
	if token == "" || userID == "" {
		apperr.AuthError(http.StatusBadRequest, "Missing token or userId").WriteResponse(w)
		return
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, ssoCallbackResponse{
		Token:   token,
		UserID:  userID,
		Success: true,
	})
}

type loginRequest struct {
	Username   string `json:"username"`
	Email      string `json:"email"`
	Identifier string `json:"identifier"`
	Password   string `json:"password"`
}

type loginResponse struct {
	Token          string    `json:"token"`
	UserID         uuid.UUID `json:"userId"`
	Username       string    `json:"username"`
	FullName       string    `json:"fullName,omitempty"`
	AvatarImageURL string    `json:"avatarImageUrl,omitempty"`
}

type verificationRequiredErrorResponse struct {
	Status               int    `json:"status"`
	Code                 string `json:"code"`
	RequiresVerification bool   `json:"requiresVerification"`
	Email                string `json:"email"`
	Message              string `json:"message"`
}

const codeEmailNotVerified = "EMAIL_NOT_VERIFIED"

func maskEmail(email string) string {
	trimmed := strings.TrimSpace(email)
	local, domain, ok := strings.Cut(trimmed, "@")
	if !ok || local == "" || domain == "" {
		return ""
	}
	runes := []rune(local)
	if len(runes) <= 2 {
		return string(runes[:1]) + "***@" + domain
	}
	return string(runes[:2]) + "***@" + domain
}

// POST /api/users/login (and POST /api/auth/login) authenticates an existing cnc-blog user
// (username OR email + bcrypt password) against the shared users table and issues the same 30-day HS256 JWT.
func login(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "login:ip", redisclient.ClientIP(r), 30, 5*time.Minute) {
		return
	}
	body, appErr := apperr.DecodeAppJSON[loginRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	identifier := strings.TrimSpace(body.Username)
	if identifier == "" {
		identifier = strings.TrimSpace(body.Identifier)
	}
	if identifier == "" {
		identifier = strings.TrimSpace(body.Email)
	}
	if identifier == "" || body.Password == "" {
		apperr.StatusMessage(http.StatusBadRequest, "All fields are mandatory!").WriteResponse(w)
		return
	}

	normIdent := strings.ToLower(identifier)
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "login:acct", normIdent, 15, 5*time.Minute) {
		return
	}

	if st == nil || st.DB == nil {
		apperr.StatusMessage(http.StatusServiceUnavailable, "Account login is unavailable on this server").WriteResponse(w)
		return
	}

	var (
		uid           uuid.UUID
		username      string
		email         string
		passwordHash  *string
		fullName      string
		avatarURLPtr  *string
		emailVerified bool
	)
	err := st.DB.QueryRow(
		r.Context(),
		"SELECT id, username, email, password, COALESCE(full_name, ''), avatar_image_url, email_verified "+
			"FROM users "+
			"WHERE LOWER(username) = LOWER($1) OR LOWER(email) = LOWER($1) "+
			"ORDER BY (username = $1) DESC, (email = $1) DESC LIMIT 1",
		identifier,
	).Scan(&uid, &username, &email, &passwordHash, &fullName, &avatarURLPtr, &emailVerified)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			apperr.StatusMessage(http.StatusUnauthorized, "Username or password is not valid").WriteResponse(w)
			return
		}
		if isUndefinedTableErr(err) {
			apperr.StatusMessage(http.StatusServiceUnavailable, "Account login is unavailable on this server").WriteResponse(w)
			return
		}
		apperr.Internal(err.Error()).WriteResponse(w)
		return
	}

	if passwordHash == nil || *passwordHash == "" {
		apperr.StatusMessage(http.StatusUnauthorized, "This account uses SSO login. Please use CNC SSO to sign in.").WriteResponse(w)
		return
	}

	if !middleware.VerifyPassword(body.Password, *passwordHash) {
		apperr.StatusMessage(http.StatusUnauthorized, "Username or password is not valid").WriteResponse(w)
		return
	}

	if !emailVerified {
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusForbidden, verificationRequiredErrorResponse{
			Status:               http.StatusForbidden,
			Code:                 codeEmailNotVerified,
			RequiresVerification: true,
			Email:                maskEmail(email),
			Message:              "Please activate your account via the link sent to your email before signing in.",
		})
		return
	}

	avatarURL := ""
	if avatarURLPtr != nil {
		avatarURL = sanitizeImageURL(*avatarURLPtr)
	}
	cleanFullName := strings.TrimSpace(fullName)

	token, signErr := middleware.SignJWT(middleware.JwtUser{
		Username:       username,
		Email:          email,
		ID:             uid,
		FullName:       cleanFullName,
		AvatarImageURL: avatarURL,
	}, st.Config.AccessTokenSecret)
	if signErr != nil {
		signErr.WriteResponse(w)
		return
	}
	if st.Redis != nil {
		redisclient.Delete(r.Context(), st.Redis, redisclient.KeyRateLimit("login:acct", normIdent))
	}
	if st.UserCache != nil {
		verified := true
		st.UserCache.Set(state.CachedUserProfile{
			ID:             uid,
			Username:       username,
			Email:          email,
			FullName:       cleanFullName,
			AvatarImageURL: avatarURL,
			EmailVerified:  &verified,
			CachedAt:       time.Now().UTC(),
		})
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, loginResponse{
		Token:          token,
		UserID:         uid,
		Username:       username,
		FullName:       cleanFullName,
		AvatarImageURL: avatarURL,
	})
}

type profileResponse struct {
	Username       string    `json:"username"`
	Email          string    `json:"email"`
	ID             uuid.UUID `json:"id"`
	FullName       string    `json:"fullName,omitempty"`
	AvatarImageURL string    `json:"avatarImageUrl,omitempty"`
	EmailVerified  bool      `json:"emailVerified"`
}

// GET /api/users/profile (and GET /api/auth/me) - returns authenticated user profile.
func profile(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	secret := ""
	if st != nil && st.Config != nil {
		secret = st.Config.AccessTokenSecret
	}
	authUser, appErr := middleware.AuthenticateRequest(r, secret)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	fullName := strings.TrimSpace(authUser.FullName)
	if fullName == "" {
		fullName = strings.TrimSpace(authUser.DisplayName)
	}
	avatarURL := sanitizeImageURL(authUser.AvatarImageURL)
	if avatarURL == "" {
		avatarURL = sanitizeImageURL(authUser.AvatarURL)
	}
	resp := profileResponse{
		Username:       authUser.Username,
		Email:          authUser.Email,
		ID:             authUser.ID,
		FullName:       fullName,
		AvatarImageURL: avatarURL,
		EmailVerified:  true,
	}

	if st != nil {
		ctx := r.Context()
		if cached, ok := st.UserCache.Get(authUser.ID); ok && cached.EmailVerified != nil {
			resp.Username = cached.Username
			if cached.Email != "" {
				resp.Email = cached.Email
			}
			resp.FullName = strings.TrimSpace(cached.FullName)
			resp.AvatarImageURL = sanitizeImageURL(cached.AvatarImageURL)
			resp.EmailVerified = *cached.EmailVerified
		} else if st.Redis != nil {
			if cached, ok := redisclient.GetJSON[redisclient.CachedUserProfile](ctx, st.Redis, redisclient.KeyUserProfile(authUser.ID)); ok && cached.EmailVerified != nil {
				resp.Username = cached.Username
				if cached.Email != "" {
					resp.Email = cached.Email
				}
				resp.FullName = strings.TrimSpace(cached.FullName)
				resp.AvatarImageURL = sanitizeImageURL(cached.AvatarImageURL)
				resp.EmailVerified = *cached.EmailVerified
				if st.UserCache != nil {
					v := *cached.EmailVerified
					st.UserCache.Set(state.CachedUserProfile{
						ID:             authUser.ID,
						Username:       resp.Username,
						Email:          resp.Email,
						FullName:       resp.FullName,
						AvatarImageURL: resp.AvatarImageURL,
						EmailVerified:  &v,
						CachedAt:       time.Now().UTC(),
					})
				}
			}
		}

		// Query shared PostgreSQL users table when not satisfied by cache.
		if st.DB != nil && (resp.FullName == "" || resp.AvatarImageURL == "") {
			qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			var dbUser, dbEmail, dbFull, dbAvatar string
			var dbVerified bool
			err := st.DB.QueryRow(
				qCtx,
				"SELECT COALESCE(username, ''), COALESCE(email, ''), COALESCE(full_name, ''), COALESCE(avatar_image_url, ''), email_verified "+
					"FROM users WHERE id = $1 LIMIT 1",
				authUser.ID,
			).Scan(&dbUser, &dbEmail, &dbFull, &dbAvatar, &dbVerified)
			if err == nil {
				if strings.TrimSpace(dbUser) != "" {
					resp.Username = strings.TrimSpace(dbUser)
				}
				if strings.TrimSpace(dbEmail) != "" {
					resp.Email = strings.TrimSpace(dbEmail)
				}
				if strings.TrimSpace(dbFull) != "" {
					resp.FullName = strings.TrimSpace(dbFull)
				}
				if av := sanitizeImageURL(dbAvatar); av != "" {
					resp.AvatarImageURL = av
				}
				resp.EmailVerified = dbVerified
				v := dbVerified
				if st.UserCache != nil {
					st.UserCache.Set(state.CachedUserProfile{
						ID:             authUser.ID,
						Username:       resp.Username,
						Email:          resp.Email,
						FullName:       resp.FullName,
						AvatarImageURL: resp.AvatarImageURL,
						EmailVerified:  &v,
						CachedAt:       time.Now().UTC(),
					})
				}
				if st.Redis != nil {
					redisclient.SetJSONExactAsync(st.Redis, redisclient.KeyUserProfile(authUser.ID), redisclient.CachedUserProfile{
						ID:             authUser.ID,
						Username:       resp.Username,
						Email:          resp.Email,
						FullName:       resp.FullName,
						AvatarImageURL: resp.AvatarImageURL,
						EmailVerified:  &v,
					}, redisclient.TTLUserProfile)
				}
			}
		}
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, resp)
}

type messageResponse struct {
	Message string `json:"message"`
}

// GET/POST /auth/logout (and POST /api/auth/logout) - revokes JWT jti and clears SSO cookies.
func logout(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	isProd := false
	if st != nil && st.Config != nil {
		isProd = st.Config.IsProduction
		if tok, ok := middleware.ExtractBearerToken(r.Header.Get("Authorization")); ok {
			if claims, err := middleware.VerifyJWTClaims(tok, st.Config.AccessTokenSecret); err == nil &&
				claims.Jti != "" && claims.Exp != nil {
				if remaining := time.Until(time.Unix(*claims.Exp, 0)); remaining > 0 {
					middleware.MarkJTIRevoked(claims.Jti, *claims.Exp)
					if st.Redis != nil {
						_ = redisclient.SetString(r.Context(), st.Redis, redisclient.KeyJWTRevoked(claims.Jti), "1", remaining)
					}
					if st.Realtime != nil {
						st.Realtime.PublishJWTRevocation(realtime.JWTRevocationEvent{
							Jti:     claims.Jti,
							ExpUnix: *claims.Exp,
						})
					}
				}
			}
		}
	}

	if isProd {
		w.Header().Add("Set-Cookie", connectSIDClearProd)
	} else {
		w.Header().Add("Set-Cookie", connectSIDClearDev)
	}
	if _, err := r.Cookie(stateCookieName); err == nil {
		w.Header().Add("Set-Cookie", formatClearStateCookie(isProd))
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, messageResponse{
		Message: "Logged out successfully",
	})
}
