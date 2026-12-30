package minigamehandler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/realtime"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

const (
	minigameSSEKeepAlive = 15 * time.Second
	cacheControlSSE      = "private, no-cache, no-store, no-transform"
)

// projectedSSEEnvelope is the unified wire payload emitted over all 4 mini-game SSE streams.
type projectedSSEEnvelope[S any] struct {
	RoomID        string `json:"roomId"`
	Kind          string `json:"kind,omitempty"`
	Version       int64  `json:"version"`
	RematchRoomID string `json:"rematchRoomId,omitempty"`
	Room          S      `json:"room"`
}

// roomClosedSSEPayload is emitted on event: room_closed right before terminating the SSE stream.
type roomClosedSSEPayload struct {
	RoomID string `json:"roomId"`
	Reason string `json:"reason"`
}

// roomKickedSSEPayload is emitted on event: room_kicked whenever the host kicks a seated player.
type roomKickedSSEPayload struct {
	RoomID        string `json:"roomId"`
	KickedActorID string `json:"kickedActorId"`
	Reason        string `json:"reason"`
}

type sseLifecycleHooks struct {
	notFoundMessage string
	onConnect       func() bool
	onDisconnect    func()
}

func writeMinigameSSEEvent(w io.Writer, flush func(), eventName, data string) error {
	if eventName != "" {
		if _, err := fmt.Fprintf(w, "event: %s\n", eventName); err != nil {
			return err
		}
	}
	if strings.ContainsAny(data, "\r\n") {
		normalized := strings.ReplaceAll(strings.ReplaceAll(data, "\r\n", "\n"), "\r", "\n")
		for _, line := range strings.Split(normalized, "\n") {
			if _, err := fmt.Fprintf(w, "data: %s\n", line); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(w, "\n"); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return err
		}
	}
	if flush != nil {
		flush()
	}
	return nil
}

func writeMinigameSSEPing(w io.Writer, flush func()) error {
	if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
		return err
	}
	if flush != nil {
		flush()
	}
	return nil
}

func isClosed(ch <-chan struct{}) bool {
	if ch == nil {
		return false
	}
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// publishMinigameWakeup publishes a lightweight, zero-secret room wake-up event over RealtimeHub
// and notifies arcade-wide lobby summary subscribers.
func publishMinigameWakeup(st *state.AppState, roomID uuid.UUID, version int64, kind string, rematchRoomID string) {
	publishMinigameWakeupQuiet(st, roomID, version, kind, rematchRoomID)
	notifyLobbyChanged(st)
}

// publishMinigameWakeupQuiet publishes a room wake-up without nudging arcade-wide lobby SSE
// subscribers (used for high-frequency in-match simulation ticks such as Bomber 12Hz ticks).
func publishMinigameWakeupQuiet(st *state.AppState, roomID uuid.UUID, version int64, kind string, rematchRoomID string) {
	if st == nil || st.Realtime == nil {
		return
	}
	if kind == "" {
		kind = "state_update"
	}
	st.Realtime.PublishMinigameRoom(realtime.MinigameRoomEvent{
		RoomID:        roomID,
		Kind:          kind,
		Version:       version,
		RematchRoomID: rematchRoomID,
		Room:          nil,
	})
}

// publishMinigameRoomKicked notifies all active SSE streams for roomID that kickedActorID was removed,
// triggering an event: room_kicked frame followed by the updated room state_update snapshot.
func publishMinigameRoomKicked(st *state.AppState, roomID uuid.UUID, version int64, kickedActorID, reason string) {
	if st != nil && st.Realtime != nil {
		if reason == "" {
			reason = "Chủ phòng đã mời bạn rời phòng"
		}
		st.Realtime.PublishMinigameRoom(realtime.MinigameRoomEvent{
			RoomID:        roomID,
			Kind:          "room_kicked",
			Version:       version,
			KickedActorID: kickedActorID,
			Reason:        reason,
		})
	}
	notifyLobbyChanged(st)
}

// publishMinigameRoomClosed notifies all active SSE streams for roomID that the room closed.
func publishMinigameRoomClosed(st *state.AppState, roomID uuid.UUID, reason string) {
	if st != nil && st.Realtime != nil {
		if reason == "" {
			reason = "deleted"
		}
		st.Realtime.PublishMinigameRoom(realtime.MinigameRoomEvent{
			RoomID: roomID,
			Kind:   "room_closed",
			Reason: reason,
		})
	}
	notifyLobbyChanged(st)
}

func writeProjectedSSELoop[S any](
	ctx context.Context,
	w io.Writer,
	flush func(),
	roomID string,
	initial S,
	initialVersion int64,
	snapshotFn func() (S, int64, string),
	sub *realtime.Subscription[realtime.MinigameRoomEvent],
	shutdownCh <-chan struct{},
	keepAlive time.Duration,
) {
	if isClosed(shutdownCh) || ctx.Err() != nil {
		return
	}

	connBytes, err := apperr.MarshalJSONNoEscape(projectedSSEEnvelope[S]{
		RoomID:  roomID,
		Kind:    "connected",
		Version: initialVersion,
		Room:    initial,
	})
	connPayload := "{}"
	if err == nil {
		connPayload = string(connBytes)
	}
	if err := writeMinigameSSEEvent(w, flush, "connected", connPayload); err != nil {
		return
	}
	lastVersion := initialVersion

	var ticker *time.Ticker
	var tickCh <-chan time.Time
	if keepAlive > 0 {
		ticker = time.NewTicker(keepAlive)
		defer ticker.Stop()
		tickCh = ticker.C
	}

	emitRoomClosed := func(reason string) {
		if reason == "" {
			reason = "deleted"
		}
		payload := `{"roomId":"` + roomID + `","reason":"` + reason + `"}`
		if encoded, encErr := apperr.MarshalJSONNoEscape(roomClosedSSEPayload{
			RoomID: roomID,
			Reason: reason,
		}); encErr == nil {
			payload = string(encoded)
		}
		_ = writeMinigameSSEEvent(w, flush, "room_closed", payload)
	}

	drain := func() bool {
		needEmit := false
		laggedSeen := false
		closedSeen := false
		closedReason := ""
		emitKind := ""
		rematchID := ""
		var kickedEvents []roomKickedSSEPayload

		for {
			if isClosed(shutdownCh) || ctx.Err() != nil {
				return false
			}
			ev, lagged, ok := sub.TryRecv()
			if lagged > 0 {
				laggedSeen = true
				continue
			}
			if !ok {
				break
			}
			if ev.Kind == "room_closed" {
				closedSeen = true
				if ev.Reason != "" {
					closedReason = ev.Reason
				}
				continue
			}
			if ev.Kind == "room_kicked" {
				reason := ev.Reason
				if reason == "" {
					reason = "Chủ phòng đã mời bạn rời phòng"
				}
				kickedEvents = append(kickedEvents, roomKickedSSEPayload{
					RoomID:        roomID,
					KickedActorID: ev.KickedActorID,
					Reason:        reason,
				})
				needEmit = true
				if emitKind != "rematch" {
					emitKind = "state_update"
				}
				continue
			}
			if ev.Kind == "rematch" {
				needEmit = true
				emitKind = "rematch"
				if ev.RematchRoomID != "" {
					rematchID = ev.RematchRoomID
				}
				continue
			}
			if ev.Kind == "emote" {
				if ev.Version > lastVersion || emitKind == "" {
					needEmit = true
					if emitKind != "rematch" {
						emitKind = "emote"
					}
				}
				continue
			}
			if ev.Version > lastVersion {
				needEmit = true
				if emitKind != "rematch" {
					emitKind = "state_update"
				}
			}
		}

		for _, ke := range kickedEvents {
			encodedKick, encErr := apperr.MarshalJSONNoEscape(ke)
			if encErr == nil {
				if err := writeMinigameSSEEvent(w, flush, "room_kicked", string(encodedKick)); err != nil {
					return false
				}
			}
		}

		if closedSeen {
			emitRoomClosed(closedReason)
			return false
		}

		// When subscriber lagged, send the freshly projected state_update snapshot directly
		// instead of discarding it and relying on a separate client REST resync round-trip.
		if laggedSeen {
			needEmit = true
			if emitKind != "rematch" {
				emitKind = "state_update"
			}
		}

		if !needEmit {
			return true
		}

		snap, curVer, snapClosedReason := snapshotFn()
		if snapClosedReason != "" {
			emitRoomClosed(snapClosedReason)
			return false
		}
		if !laggedSeen && emitKind != "emote" && emitKind != "rematch" && curVer <= lastVersion {
			return true
		}
		if curVer > lastVersion {
			lastVersion = curVer
		}

		eventName := emitKind
		if eventName == "" || eventName == "state_changed" {
			eventName = "state_update"
		}

		encoded, encErr := apperr.MarshalJSONNoEscape(projectedSSEEnvelope[S]{
			RoomID:        roomID,
			Kind:          eventName,
			Version:       curVer,
			RematchRoomID: rematchID,
			Room:          snap,
		})
		if encErr != nil {
			return true
		}
		if err := writeMinigameSSEEvent(w, flush, eventName, string(encoded)); err != nil {
			return false
		}
		return true
	}

	if !drain() {
		return
	}
	notify := sub.Notify()

	for {
		if isClosed(shutdownCh) || ctx.Err() != nil {
			return
		}
		select {
		case <-shutdownCh:
			return
		case <-ctx.Done():
			return
		case <-notify:
			if !drain() {
				return
			}
		case <-tickCh:
			if isClosed(shutdownCh) || ctx.Err() != nil {
				return
			}
			if err := writeMinigameSSEPing(w, flush); err != nil {
				return
			}
		}
	}
}

func serveProjectedSSE[S any](
	w http.ResponseWriter,
	r *http.Request,
	st *state.AppState,
	rateLimitKey string,
	roomUUID uuid.UUID,
	snapshotFn func() (S, int64, string),
	hooks sseLifecycleHooks,
) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, rateLimitKey, redisclient.ClientIP(r), 60, time.Minute) {
		return
	}
	if st == nil || st.Realtime == nil {
		apperr.Internal("Realtime hub is not initialized").WriteResponse(w)
		return
	}

	notFoundMsg := hooks.notFoundMessage
	if notFoundMsg == "" {
		notFoundMsg = "Không tìm thấy phòng chơi"
	}

	// Subscribe BEFORE initial snapshot so zero mutations or room_closed events are missed.
	sub := st.Realtime.SubscribeMinigameRoom(roomUUID)
	defer sub.Close()
	shutdownCh := st.Realtime.ShutdownChan()

	if r.Method != http.MethodHead && hooks.onConnect != nil {
		if !hooks.onConnect() {
			apperr.StatusMessage(http.StatusNotFound, notFoundMsg).WriteResponse(w)
			return
		}
		if hooks.onDisconnect != nil {
			defer hooks.onDisconnect()
		}
	}

	initial, initialVer, closedReason := snapshotFn()
	if closedReason != "" {
		apperr.StatusMessage(http.StatusNotFound, notFoundMsg).WriteResponse(w)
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
	flush()
	if r.Method == http.MethodHead {
		return
	}

	writeProjectedSSELoop(r.Context(), w, flush, roomUUID.String(), initial, initialVer, snapshotFn, sub, shutdownCh, minigameSSEKeepAlive)
}
