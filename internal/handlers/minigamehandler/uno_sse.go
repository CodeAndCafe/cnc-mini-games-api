package minigamehandler

import (
	"net/http"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

type unoSSEEnvelope = projectedSSEEnvelope[UnoRoomSnapshotDTO]

// GET /api/minigames/uno/rooms/{id}/stream
// Accepts Authorization: Bearer, ?token=, X-Guest-Token, ?guestToken=, or cnc_mg_guest cookie.
// Each connection projects its OWN viewer-scoped snapshot on connect and every wake-up.
func streamUnoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, true)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := unoManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi UNO").WriteResponse(w)
		return
	}

	viewerActorID := ""
	if ident != nil {
		viewerActorID = ident.PlayerID.String()
	}

	serveProjectedSSE(w, r, st, "mg:uno:stream", rm.ID, func() (UnoRoomSnapshotDTO, int64, string) {
		rm.mu.RLock()
		if rm.closed {
			reason := rm.closedReason
			if reason == "" {
				reason = "deleted"
			}
			rm.mu.RUnlock()
			return UnoRoomSnapshotDTO{}, 0, reason
		}
		snap := rm.snapshotLocked(viewerActorID)
		rm.mu.RUnlock()
		return snap, snap.Version, ""
	}, sseLifecycleHooks{
		notFoundMessage: "Không tìm thấy phòng chơi UNO",
		onConnect:       func() bool { return rm.onSSEConnect(st, viewerActorID) },
		onDisconnect:    func() { rm.onSSEDisconnect(st, viewerActorID) },
	})
}
