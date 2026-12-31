package minigamehandler

import (
	"net/http"
	"strings"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

const memberOnlyGameErrorMsg = "Trò chơi này chỉ dành cho thành viên đã đăng nhập"

// routeRegistrar abstracts *http.ServeMux so member-only game routes can be wrapped
// uniformly without changing any route patterns or ServeMux dispatch behavior.
type routeRegistrar interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

type autoGatedRegistrar struct {
	mux             *http.ServeMux
	st              *state.AppState
	allowQueryToken bool
}

func (g autoGatedRegistrar) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	if !restrictedGameFromPattern(pattern) {
		g.mux.HandleFunc(pattern, handler)
		return
	}
	g.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if !requireRegisteredMember(w, r, g.st, g.allowQueryToken) {
			return
		}
		handler(w, r)
	})
}

func requireRegisteredMember(w http.ResponseWriter, r *http.Request, st *state.AppState, allowQueryToken bool) bool {
	ident, appErr := resolveCallerIdentity(r, st, allowQueryToken)
	if appErr != nil {
		appErr.WriteResponse(w)
		return false
	}
	if ident == nil || ident.PlayerType != "user" {
		apperr.StatusMessage(http.StatusUnauthorized, memberOnlyGameErrorMsg).WriteResponse(w)
		return false
	}
	return true
}

func isAuthRequiredGame(slug string) bool {
	return mgmodel.IsAuthRequiredArcadeGame(slug)
}

func isRegisteredMember(ident *CallerIdentity) bool {
	return ident != nil && ident.PlayerType == "user"
}

func restrictedGameFromPattern(pattern string) bool {
	parts := strings.SplitN(strings.TrimSpace(pattern), " ", 2)
	path := pattern
	if len(parts) == 2 {
		path = parts[1]
	}
	rest, ok := strings.CutPrefix(path, "/api/minigames/")
	if !ok {
		return false
	}
	slug, _, _ := strings.Cut(rest, "/")
	return isAuthRequiredGame(slug)
}
