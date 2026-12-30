package minigamehandler

import (
	"net/http"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

type bomberSSEEnvelope = projectedSSEEnvelope[BomberRoomSnapshotDTO]

// GET /api/minigames/bomber/rooms/{id}/stream
// Projects viewer-scoped snapshots via serveProjectedSSE and tracks room presence hooks.
func streamBomberRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, true)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bomberManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}

	viewerActorID := ""
	if ident != nil {
		viewerActorID = ident.PlayerID.String()
	}

	serveProjectedSSE(w, r, st, "mg:bomber:stream", rm.ID, func() (BomberRoomSnapshotDTO, int64, string) {
		rm.mu.RLock()
		if rm.closed {
			reason := rm.closedReason
			if reason == "" {
				reason = "deleted"
			}
			rm.mu.RUnlock()
			return BomberRoomSnapshotDTO{}, 0, reason
		}
		snap := rm.snapshotLocked(viewerActorID)
		rm.mu.RUnlock()
		return snap, snap.Version, ""
	}, sseLifecycleHooks{
		notFoundMessage: "Không tìm thấy phòng chơi Đặt Boom",
		onConnect:       func() bool { return rm.onSSEConnect(st, viewerActorID) },
		onDisconnect:    func() { rm.onSSEDisconnect(st, viewerActorID) },
	})
}
