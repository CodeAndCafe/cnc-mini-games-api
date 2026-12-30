package minigamehandler

import (
	"net/http"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

type ludoSSEEnvelope = projectedSSEEnvelope[LudoRoomSnapshotDTO]

func registerLudoSSERoute(mux *http.ServeMux, st *state.AppState) {
	mux.HandleFunc("GET /api/minigames/ludo/rooms/{id}/stream", func(w http.ResponseWriter, r *http.Request) {
		streamLudoRoom(w, r, st)
	})
}

// GET /api/minigames/ludo/rooms/{id}/stream
// Projects viewer-scoped snapshots via serveProjectedSSE and tracks room presence hooks.
func streamLudoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, true)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := ludoManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}

	viewerActorID := ""
	if ident != nil {
		viewerActorID = ident.PlayerID.String()
	}

	serveProjectedSSE(w, r, st, "mg:ludo:stream", rm.ID, func() (LudoRoomSnapshotDTO, int64, string) {
		rm.mu.RLock()
		if rm.closed {
			reason := rm.closedReason
			if reason == "" {
				reason = "deleted"
			}
			rm.mu.RUnlock()
			return LudoRoomSnapshotDTO{}, 0, reason
		}
		snap := rm.snapshotLocked(viewerActorID)
		rm.mu.RUnlock()
		return snap, snap.Version, ""
	}, sseLifecycleHooks{
		notFoundMessage: "Không tìm thấy phòng chơi Cờ Cá Ngựa",
		onConnect:       func() bool { return rm.onSSEConnect(st, viewerActorID) },
		onDisconnect:    func() { rm.onSSEDisconnect(st, viewerActorID) },
	})
}
