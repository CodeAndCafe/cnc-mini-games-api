package minigamehandler

import (
	"net/http"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// GET /api/minigames/monopoly/rooms/{id}/stream
// Accepts Authorization: Bearer, ?token=, X-Guest-Token, ?guestToken=, or cnc_mg_guest cookie.
func streamRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, true)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := managerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi").WriteResponse(w)
		return
	}

	viewerID := ""
	if ident != nil {
		viewerID = ident.PlayerID.String()
	}

	serveProjectedSSE(w, r, st, "mg:stream", rm.ID, func() (RoomSnapshotDTO, int64, string) {
		rm.mu.Lock()
		if rm.closed {
			reason := rm.closedReason
			if reason == "" {
				reason = "deleted"
			}
			rm.mu.Unlock()
			return RoomSnapshotDTO{}, 0, reason
		}
		snap := rm.snapshotLockedFor(viewerID)
		ver := rm.Version
		rm.mu.Unlock()
		return snap, ver, ""
	}, sseLifecycleHooks{
		notFoundMessage: "Không tìm thấy phòng chơi",
		onConnect:       func() bool { return rm.onSSEConnect(st, viewerID) },
		onDisconnect:    func() { rm.onSSEDisconnect(st, viewerID) },
	})
}
