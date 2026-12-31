package minigamehandler

import (
	"net/http"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func registerSkyGardenSSERoute(mux routeRegistrar, st *state.AppState) {
	mux.HandleFunc("GET /api/minigames/skygarden/rooms/{id}/stream", func(w http.ResponseWriter, r *http.Request) {
		streamSkyGardenRoom(w, r, st)
	})
}

// GET /api/minigames/skygarden/rooms/{id}/stream
// Projects viewer-scoped snapshots via serveProjectedSSE and tracks room presence hooks.
func streamSkyGardenRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, true)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := skyGardenManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}

	viewerActorID := ""
	if ident != nil {
		viewerActorID = ident.PlayerID.String()
	}

	serveProjectedSSE(w, r, st, "mg:skygarden:stream", rm.ID, func() (SkyGardenRoomSnapshotDTO, int64, string) {
		rm.mu.RLock()
		if rm.closed {
			reason := rm.closedReason
			if reason == "" {
				reason = "deleted"
			}
			rm.mu.RUnlock()
			return SkyGardenRoomSnapshotDTO{}, 0, reason
		}
		snap := rm.snapshotLocked(viewerActorID)
		rm.mu.RUnlock()
		return snap, snap.Version, ""
	}, sseLifecycleHooks{
		notFoundMessage: "Không tìm thấy phòng chơi Vườn Mây",
		onConnect:       func() bool { return rm.onSSEConnect(st, viewerActorID) },
		onDisconnect:    func() { rm.onSSEDisconnect(st, viewerActorID) },
	})
}
