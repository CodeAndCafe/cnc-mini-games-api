package minigamehandler

import (
	"net/http"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// GET /api/minigames/gunny/rooms/{id}/stream
// Accepts Authorization: Bearer, ?token=, X-Guest-Token, ?guestToken=, or cnc_mg_guest cookie.
// Each connection projects its OWN viewer-scoped snapshot so stealthed enemy coordinates
// and per-viewer myActorId never leak across subscribers.
func streamGunnyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, true)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := gunnyManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}

	viewerID := ""
	if ident != nil {
		viewerID = ident.PlayerID.String()
	}

	serveProjectedSSE(w, r, st, "mg:gunny:stream", rm.ID, func() (GunnyRoomSnapshotDTO, int64, string) {
		rm.mu.Lock()
		if rm.closed {
			reason := rm.closedReason
			if reason == "" {
				reason = "deleted"
			}
			rm.mu.Unlock()
			return GunnyRoomSnapshotDTO{}, 0, reason
		}
		snap := rm.snapshotLocked(viewerID)
		ver := rm.Version
		rm.mu.Unlock()
		return snap, ver, ""
	}, sseLifecycleHooks{
		notFoundMessage: "Không tìm thấy phòng chơi Gunny",
		onConnect:       func() bool { return rm.onSSEConnect(st, viewerID) },
		onDisconnect:    func() { rm.onSSEDisconnect(st, viewerID) },
	})
}
