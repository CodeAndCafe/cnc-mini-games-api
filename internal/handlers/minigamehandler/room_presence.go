package minigamehandler

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

const (
	roomWaitingTTL             = 30 * time.Minute
	roomPlayingTTL             = 4 * time.Hour
	roomFinishedTTL            = 30 * time.Minute
	roomSweepPeriod            = 5 * time.Second
	roomWaitingDisconnectGrace = 20 * time.Second
	roomWaitingUnattachedGrace = 30 * time.Second
	roomPlayingDisconnectGrace = 60 * time.Second
	roomFinishedInactiveTTL    = 2 * time.Minute
)

type deleteRoomResponse struct {
	OK     bool   `json:"ok"`
	RoomID string `json:"roomId"`
}

type playerPresence struct {
	ActiveSSE      int
	EverConnected  bool
	DisconnectedAt time.Time
	LastSeenAt     time.Time
}

// roomPresence tracks per-player SSE connection refcounts and HTTP polling liveness
// inside a single room. Callers must hold the enclosing room's write mutex.
type roomPresence struct {
	players map[string]*playerPresence
}

func (p *roomPresence) ensure(playerID string) *playerPresence {
	if p.players == nil {
		p.players = make(map[string]*playerPresence, 4)
	}
	entry, ok := p.players[playerID]
	if !ok {
		entry = &playerPresence{}
		p.players[playerID] = entry
	}
	return entry
}

func (p *roomPresence) initPlayer(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	entry := p.ensure(playerID)
	entry.LastSeenAt = now
	if entry.ActiveSSE == 0 {
		entry.DisconnectedAt = time.Time{}
	}
}

func (p *roomPresence) remove(playerID string) {
	if p.players == nil || playerID == "" {
		return
	}
	delete(p.players, playerID)
}

func (p *roomPresence) clear() {
	p.players = nil
}

func (p *roomPresence) touch(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	entry := p.ensure(playerID)
	entry.LastSeenAt = now
	if entry.ActiveSSE > 0 {
		entry.DisconnectedAt = time.Time{}
	}
}

func (p *roomPresence) sseConnect(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	entry := p.ensure(playerID)
	entry.ActiveSSE++
	entry.EverConnected = true
	entry.DisconnectedAt = time.Time{}
	entry.LastSeenAt = now
}

// sseDisconnect decrements the player's active SSE count and returns true when it drops to zero.
func (p *roomPresence) sseDisconnect(playerID string, now time.Time) bool {
	if playerID == "" || p.players == nil {
		return false
	}
	entry, ok := p.players[playerID]
	if !ok {
		return false
	}
	if entry.ActiveSSE > 0 {
		entry.ActiveSSE--
	}
	if entry.ActiveSSE == 0 {
		entry.DisconnectedAt = now
		return true
	}
	return false
}

func (p *roomPresence) markLeft(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	entry := p.ensure(playerID)
	entry.LastSeenAt = now
	if entry.ActiveSSE == 0 {
		entry.DisconnectedAt = now
	}
}

func (p *roomPresence) isStale(playerID string, now, fallback time.Time, connectedGrace, unattachedGrace time.Duration) bool {
	var entry *playerPresence
	if p.players != nil {
		entry = p.players[playerID]
	}
	if entry == nil {
		return !fallback.IsZero() && now.Sub(fallback) >= unattachedGrace
	}
	if entry.ActiveSSE > 0 {
		return false
	}
	if entry.EverConnected {
		if entry.DisconnectedAt.IsZero() || now.Sub(entry.DisconnectedAt) < connectedGrace {
			return false
		}
		if !entry.LastSeenAt.IsZero() && now.Sub(entry.LastSeenAt) < connectedGrace {
			return false
		}
		return true
	}
	last := entry.LastSeenAt
	if last.IsZero() {
		last = fallback
	}
	return !last.IsZero() && now.Sub(last) >= unattachedGrace
}

func (p *roomPresence) isStaleWaiting(playerID string, now, fallback time.Time) bool {
	return p.isStale(playerID, now, fallback, roomWaitingDisconnectGrace, roomWaitingUnattachedGrace)
}

func (p *roomPresence) isStalePlaying(playerID string, now, fallback time.Time) bool {
	return p.isStale(playerID, now, fallback, roomPlayingDisconnectGrace, roomPlayingDisconnectGrace)
}

func (p *roomPresence) isInactiveFinished(playerID string, now, finishedAt time.Time) bool {
	var entry *playerPresence
	if p.players != nil {
		entry = p.players[playerID]
	}
	if entry == nil {
		return !finishedAt.IsZero() && now.Sub(finishedAt) >= roomFinishedInactiveTTL
	}
	if entry.ActiveSSE > 0 {
		return false
	}
	if !entry.DisconnectedAt.IsZero() && now.Sub(entry.DisconnectedAt) < roomFinishedInactiveTTL {
		return false
	}
	effectiveLast := entry.LastSeenAt
	if finishedAt.After(effectiveLast) {
		effectiveLast = finishedAt
	}
	return !effectiveLast.IsZero() && now.Sub(effectiveLast) >= roomFinishedInactiveTTL
}

func isHardExpired(status string, updatedAt, now time.Time) bool {
	age := now.Sub(updatedAt)
	return (status == "waiting" && age > roomWaitingTTL) ||
		(status == "playing" && age > roomPlayingTTL) ||
		(status == "finished" && age > roomFinishedTTL)
}

type roomSweepNotification struct {
	roomID  uuid.UUID
	closed  bool
	reason  string
	version int64
}

func emitRoomSweepNotifications(st *state.AppState, notes []roomSweepNotification) {
	if st == nil || len(notes) == 0 {
		return
	}
	for _, n := range notes {
		if n.closed {
			publishMinigameRoomClosed(st, n.roomID, n.reason)
		} else {
			publishMinigameWakeup(st, n.roomID, n.version, "state_update", "")
		}
	}
}

// managedRoom unifies lifecycle and disconnect-reclaim operations across all 7 mini-game rooms.
type managedRoom interface {
	lock()
	unlock()
	id() uuid.UUID
	code() string
	isClosedLocked() bool
	closeLocked(reason string)
	statusLocked() string
	updatedAtLocked() time.Time
	startedAtLocked() time.Time
	finishedAtLocked() *time.Time
	versionLocked() int64
	bumpVersionLocked() int64
	bumpVersionAndTouchLocked(now time.Time) int64
	presenceLocked() *roomPresence
	hostIDLocked() string
	assignHostLocked(hostID string)
	pickReplacementHostLocked() string
	humanIDsLocked() []string
	isSeatedHumanLocked(playerID string) bool
	isConnectedLocked(playerID string) bool
	setConnectedLocked(playerID string, connected bool)
	reclaimDisconnectedHumanLocked(playerID string, now time.Time) bool
	removeWaitingHumansLocked(stale map[string]bool)
	convertPlayingHumansToBotsLocked(stale map[string]bool)
}

func touchManagedSeatedPlayerLocked(rm managedRoom, playerID string, now time.Time) bool {
	if playerID == "" {
		return false
	}
	reclaimed := rm.reclaimDisconnectedHumanLocked(playerID, now)
	if !rm.isSeatedHumanLocked(playerID) {
		return reclaimed
	}
	rm.presenceLocked().touch(playerID, now)
	if rm.statusLocked() != "finished" && !rm.isConnectedLocked(playerID) {
		rm.setConnectedLocked(playerID, true)
		rm.bumpVersionAndTouchLocked(now)
		return true
	}
	return reclaimed
}

func touchManagedAllHumansLocked(rm managedRoom, now time.Time) {
	pres := rm.presenceLocked()
	for _, pid := range rm.humanIDsLocked() {
		pres.touch(pid, now)
	}
}

func onManagedSSEConnect(st *state.AppState, rm managedRoom, playerID string) bool {
	now := time.Now().UTC()
	rm.lock()
	if rm.isClosedLocked() {
		rm.unlock()
		return false
	}
	reclaimed := rm.reclaimDisconnectedHumanLocked(playerID, now)
	changed := reclaimed
	ver := rm.versionLocked()
	if playerID != "" && rm.isSeatedHumanLocked(playerID) {
		rm.presenceLocked().sseConnect(playerID, now)
		if rm.statusLocked() != "finished" && !rm.isConnectedLocked(playerID) {
			rm.setConnectedLocked(playerID, true)
			ver = rm.bumpVersionAndTouchLocked(now)
			changed = true
		}
	}
	roomID := rm.id()
	rm.unlock()
	if changed {
		publishMinigameWakeup(st, roomID, ver, "state_update", "")
	}
	return true
}

func onManagedSSEDisconnect(st *state.AppState, rm managedRoom, playerID string) {
	if playerID == "" {
		return
	}
	now := time.Now().UTC()
	rm.lock()
	if rm.isClosedLocked() {
		rm.unlock()
		return
	}
	changed := false
	var ver int64
	if rm.isSeatedHumanLocked(playerID) && rm.presenceLocked().sseDisconnect(playerID, now) && rm.isConnectedLocked(playerID) {
		rm.setConnectedLocked(playerID, false)
		ver = rm.bumpVersionLocked()
		changed = true
	}
	roomID := rm.id()
	rm.unlock()
	if changed {
		publishMinigameWakeup(st, roomID, ver, "state_update", "")
	}
}

func deleteSoleHostWaitingManagedRooms[R managedRoom](st *state.AppState, idx *roomIndex[R], hostID string) {
	if hostID == "" {
		return
	}
	var closedIDs []uuid.UUID
	for _, rm := range idx.snapshotList() {
		rm.lock()
		if rm.isClosedLocked() || rm.statusLocked() != "waiting" || rm.hostIDLocked() != hostID {
			rm.unlock()
			continue
		}
		humans := rm.humanIDsLocked()
		if len(humans) == 1 && humans[0] == hostID {
			rm.closeLocked("deleted")
			roomID := rm.id()
			roomCode := rm.code()
			rm.unlock()
			idx.delete(roomID, roomCode)
			closedIDs = append(closedIDs, roomID)
			continue
		}
		rm.unlock()
	}
	for _, id := range closedIDs {
		publishMinigameRoomClosed(st, id, "deleted")
	}
}

func sweepManagedRooms[R managedRoom](st *state.AppState, idx *roomIndex[R], now time.Time) {
	var notes []roomSweepNotification
	for _, rm := range idx.snapshotList() {
		rm.lock()
		if rm.isClosedLocked() {
			rm.unlock()
			continue
		}
		status := rm.statusLocked()
		if isHardExpired(status, rm.updatedAtLocked(), now) {
			rm.closeLocked("expired")
			roomID, roomCode := rm.id(), rm.code()
			rm.unlock()
			idx.delete(roomID, roomCode)
			notes = append(notes, roomSweepNotification{roomID: roomID, closed: true, reason: "expired"})
			continue
		}

		switch status {
		case "waiting":
			pres := rm.presenceLocked()
			fallback := rm.updatedAtLocked()
			var stale map[string]bool
			for _, pid := range rm.humanIDsLocked() {
				if pres.isStaleWaiting(pid, now, fallback) {
					if stale == nil {
						stale = make(map[string]bool)
					}
					stale[pid] = true
				}
			}
			if len(stale) == 0 {
				rm.unlock()
				continue
			}
			rm.removeWaitingHumansLocked(stale)
			for pid := range stale {
				pres.remove(pid)
			}
			remaining := rm.humanIDsLocked()
			if len(remaining) == 0 {
				rm.closeLocked("empty")
				roomID, roomCode := rm.id(), rm.code()
				rm.unlock()
				idx.delete(roomID, roomCode)
				notes = append(notes, roomSweepNotification{roomID: roomID, closed: true, reason: "empty"})
				continue
			}
			if stale[rm.hostIDLocked()] {
				rm.assignHostLocked(rm.pickReplacementHostLocked())
			}
			ver := rm.bumpVersionAndTouchLocked(now)
			roomID := rm.id()
			rm.unlock()
			notes = append(notes, roomSweepNotification{roomID: roomID, version: ver})

		case "playing":
			pres := rm.presenceLocked()
			fallback := rm.startedAtLocked()
			if fallback.IsZero() {
				fallback = rm.updatedAtLocked()
			}
			var stale map[string]bool
			for _, pid := range rm.humanIDsLocked() {
				if pres.isStalePlaying(pid, now, fallback) {
					if stale == nil {
						stale = make(map[string]bool)
					}
					stale[pid] = true
				}
			}
			if len(stale) == 0 {
				rm.unlock()
				continue
			}
			rm.convertPlayingHumansToBotsLocked(stale)
			for pid := range stale {
				pres.remove(pid)
			}
			remaining := rm.humanIDsLocked()
			if len(remaining) == 0 {
				rm.closeLocked("empty")
				roomID, roomCode := rm.id(), rm.code()
				rm.unlock()
				idx.delete(roomID, roomCode)
				notes = append(notes, roomSweepNotification{roomID: roomID, closed: true, reason: "empty"})
				continue
			}
			if stale[rm.hostIDLocked()] {
				rm.assignHostLocked(rm.pickReplacementHostLocked())
			}
			ver := rm.bumpVersionAndTouchLocked(now)
			roomID := rm.id()
			rm.unlock()
			notes = append(notes, roomSweepNotification{roomID: roomID, version: ver})

		case "finished":
			finAt := rm.updatedAtLocked()
			if f := rm.finishedAtLocked(); f != nil && !f.IsZero() {
				finAt = *f
			}
			pres := rm.presenceLocked()
			humans := rm.humanIDsLocked()
			allInactive := true
			if len(humans) == 0 {
				allInactive = now.Sub(finAt) >= roomFinishedInactiveTTL
			} else {
				for _, pid := range humans {
					if !pres.isInactiveFinished(pid, now, finAt) {
						allInactive = false
						break
					}
				}
			}
			if allInactive {
				rm.closeLocked("expired")
				roomID, roomCode := rm.id(), rm.code()
				rm.unlock()
				idx.delete(roomID, roomCode)
				notes = append(notes, roomSweepNotification{roomID: roomID, closed: true, reason: "expired"})
				continue
			}
			rm.unlock()

		default:
			rm.unlock()
		}
	}
	emitRoomSweepNotifications(st, notes)
}

func handleDeleteManagedRoom[R managedRoom](
	w http.ResponseWriter,
	r *http.Request,
	st *state.AppState,
	rateLimitScope string,
	notFoundMsg string,
	idx *roomIndex[R],
) {
	if !allowLimit(w, r, st, rateLimitScope, 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	rm, found := idx.get(r.PathValue("id"))
	if !found {
		apperr.StatusMessage(http.StatusNotFound, notFoundMsg).WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	rm.lock()
	if rm.isClosedLocked() {
		rm.unlock()
		apperr.StatusMessage(http.StatusNotFound, notFoundMsg).WriteResponse(w)
		return
	}
	if rm.hostIDLocked() != callerID {
		rm.unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng mới có quyền xóa phòng").WriteResponse(w)
		return
	}
	rm.closeLocked("deleted")
	roomID, roomCode := rm.id(), rm.code()
	rm.unlock()

	idx.delete(roomID, roomCode)
	publishMinigameRoomClosed(st, roomID, "deleted")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, deleteRoomResponse{OK: true, RoomID: roomID.String()})
}

// sweepAllRooms runs presence reaping and hard TTL expiry across all 12 game stores.
func sweepAllRooms(st *state.AppState, now time.Time) {
	if st == nil {
		return
	}
	managerForState(st).sweepExpiredWithState(st, now)
	gunnyManagerForState(st).sweepExpiredWithState(st, now)
	unoManagerForState(st).sweepExpiredWithState(st, now)
	kittensManagerForState(st).sweepExpiredWithState(st, now)
	bomberManagerForState(st).sweepExpiredWithState(st, now)
	ludoManagerForState(st).sweepExpiredWithState(st, now)
	bauCuaManagerForState(st).sweepExpiredWithState(st, now)
	skyGardenManagerForState(st).sweepExpiredWithState(st, now)
	for _, slug := range boardgame.AllSlugs {
		boardManagerForState(st, slug).sweepExpiredWithState(st, now)
	}
}
