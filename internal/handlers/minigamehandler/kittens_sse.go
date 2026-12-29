package minigamehandler

import (
	"net/http"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

type kittensSSEEnvelope = projectedSSEEnvelope[KittensRoomSnapshotDTO]

// GET /api/minigames/kittens/rooms/{id}/stream
// Accepts Authorization: Bearer, ?token=, X-Guest-Token, ?guestToken=, or cnc_mg_guest cookie.
// Each connection projects its OWN viewer-scoped snapshot on connect and every wake-up.
func streamKittensRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, true)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := kittensManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Mèo Nổ").WriteResponse(w)
		return
	}

	viewerActorID := ""
	if ident != nil {
		viewerActorID = ident.PlayerID.String()
	}

	serveProjectedSSE(w, r, st, "mg:kittens:stream", rm.ID, func() (KittensRoomSnapshotDTO, int64, string) {
		rm.mu.RLock()
		if rm.closed {
			reason := rm.closedReason
			if reason == "" {
				reason = "deleted"
			}
			rm.mu.RUnlock()
			return KittensRoomSnapshotDTO{}, 0, reason
		}
		snap := rm.snapshotLocked(viewerActorID)
		rm.mu.RUnlock()
		return snap, snap.Version, ""
	}, sseLifecycleHooks{
		notFoundMessage: "Không tìm thấy phòng chơi Mèo Nổ",
		onConnect:       func() bool { return rm.onSSEConnect(st, viewerActorID) },
		onDisconnect:    func() { rm.onSSEDisconnect(st, viewerActorID) },
	})
}
