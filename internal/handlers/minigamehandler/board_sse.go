package minigamehandler

import (
	"fmt"
	"net/http"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func registerBoardSSERoutes(mux *http.ServeMux, st *state.AppState) {
	for _, slug := range boardgame.AllSlugs {
		s := slug
		mux.HandleFunc(fmt.Sprintf("GET /api/minigames/%s/rooms/{id}/stream", s), func(w http.ResponseWriter, r *http.Request) {
			streamBoardRoom(w, r, st, s)
		})
	}
}

// GET /api/minigames/{game}/rooms/{id}/stream
// Emits connected, room_snapshot (and state_update alias for shared arcade helpers), room_kicked, room_closed.
func streamBoardRoom(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:stream", slug), 60, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, true)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := boardManagerForState(st, slug)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, boardNotFoundMsg(slug)).WriteResponse(w)
		return
	}

	viewerActorID := ""
	if ident != nil {
		viewerActorID = ident.PlayerID.String()
	}

	snapshotFn := func() (BoardRoomSnapshotDTO, int64, string) {
		rm.mu.RLock()
		if rm.closed {
			reason := rm.closedReason
			if reason == "" {
				reason = "deleted"
			}
			rm.mu.RUnlock()
			return BoardRoomSnapshotDTO{}, 0, reason
		}
		snap := rm.snapshotLocked(viewerActorID)
		rm.mu.RUnlock()
		return snap, snap.Version, ""
	}

	if st == nil || st.Realtime == nil {
		apperr.StatusMessage(http.StatusServiceUnavailable, "Kênh thời gian thực chưa sẵn sàng").WriteResponse(w)
		return
	}

	sub := st.Realtime.SubscribeMinigameRoom(rm.ID)
	defer sub.Close()

	if r.Method != http.MethodHead {
		if !rm.onSSEConnect(st, viewerActorID) {
			apperr.StatusMessage(http.StatusNotFound, boardNotFoundMsg(slug)).WriteResponse(w)
			return
		}
		defer rm.onSSEDisconnect(st, viewerActorID)
	}

	initial, initialVer, closedReason := snapshotFn()
	if closedReason != "" {
		apperr.StatusMessage(http.StatusNotFound, boardNotFoundMsg(slug)).WriteResponse(w)
		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", cacheControlSSE)
	h.Set("X-Accel-Buffering", "no")
	h.Del("ETag")
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)
	flush := func() { _ = rc.Flush() }

	roomIDStr := rm.ID.String()
	emitSnapshot := func(eventName string, snap BoardRoomSnapshotDTO, ver int64, rematchID string) bool {
		encoded, err := apperr.MarshalJSONNoEscape(projectedSSEEnvelope[BoardRoomSnapshotDTO]{
			RoomID:        roomIDStr,
			Kind:          eventName,
			Version:       ver,
			RematchRoomID: rematchID,
			Room:          snap,
		})
		if err != nil {
			return false
		}
		return writeMinigameSSEEvent(w, flush, eventName, string(encoded)) == nil
	}
	emitClosed := func(reason string) {
		if reason == "" {
			reason = "deleted"
		}
		encoded, _ := apperr.MarshalJSONNoEscape(roomClosedSSEPayload{RoomID: roomIDStr, Reason: reason})
		_ = writeMinigameSSEEvent(w, flush, "room_closed", string(encoded))
	}

	if !emitSnapshot("connected", initial, initialVer, "") {
		return
	}
	if !emitSnapshot("room_snapshot", initial, initialVer, "") {
		return
	}

	lastVer := initialVer
	ticker := time.NewTicker(minigameSSEKeepAlive)
	defer ticker.Stop()
	shutdownCh := st.Realtime.ShutdownChan()
	ctx := r.Context()

	notify := sub.Notify()
	for {
		select {
		case <-ctx.Done():
			return
		case <-shutdownCh:
			return
		case <-ticker.C:
			if err := writeMinigameSSEPing(w, flush); err != nil {
				return
			}
		case <-notify:
			closedSeen := false
			closedWhy := ""
			needEmit := false
			rematchID := ""
			var kicks []roomKickedSSEPayload

			for {
				ev, lagged, ok := sub.TryRecv()
				if lagged > 0 {
					needEmit = true
					continue
				}
				if !ok {
					break
				}
				switch ev.Kind {
				case "room_closed":
					closedSeen = true
					if ev.Reason != "" {
						closedWhy = ev.Reason
					}
				case "room_kicked":
					reason := ev.Reason
					if reason == "" {
						reason = defaultKickReasonVi
					}
					kicks = append(kicks, roomKickedSSEPayload{RoomID: roomIDStr, KickedActorID: ev.KickedActorID, Reason: reason})
					needEmit = true
				case "rematch":
					needEmit = true
					rematchID = ev.RematchRoomID
				default:
					if ev.Version > lastVer {
						needEmit = true
					}
				}
			}

			for _, ke := range kicks {
				if raw, err := apperr.MarshalJSONNoEscape(ke); err == nil {
					if writeMinigameSSEEvent(w, flush, "room_kicked", string(raw)) != nil {
						return
					}
				}
			}
			if closedSeen {
				emitClosed(closedWhy)
				return
			}
			if !needEmit {
				continue
			}
			snap, curVer, why := snapshotFn()
			if why != "" {
				emitClosed(why)
				return
			}
			if curVer > lastVer {
				lastVer = curVer
			}
			if !emitSnapshot("room_snapshot", snap, curVer, rematchID) {
				return
			}
			if !emitSnapshot("state_update", snap, curVer, rematchID) {
				return
			}
		}
	}
}
