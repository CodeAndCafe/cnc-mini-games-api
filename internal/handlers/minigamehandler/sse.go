package minigamehandler

import (
	"net/http"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// GET /api/minigames/monopoly/rooms/{id}/stream
// Accepts Authorization: Bearer, ?token=, X-Guest-Token, ?guestToken=, or cnc_mg_guest cookie.
func streamRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if _, appErr := resolveCallerIdentity(r, st, true); appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := managerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi").WriteResponse(w)
		return
	}

	serveProjectedSSE(w, r, st, "mg:stream", rm.ID, func() (RoomSnapshotDTO, int64) {
		rm.mu.Lock()
		snap := rm.snapshotLocked()
		ver := rm.Version
		rm.mu.Unlock()
		return snap, ver
	})
}
