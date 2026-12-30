package minigamehandler

import (
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// --- Unified Board Room managedRoom Adapter (chess, xiangqi, domino, go) ---

func (rm *boardRoom) lock()                         { rm.mu.Lock() }
func (rm *boardRoom) unlock()                       { rm.mu.Unlock() }
func (rm *boardRoom) id() uuid.UUID                 { return rm.ID }
func (rm *boardRoom) code() string                  { return rm.Code }
func (rm *boardRoom) isClosedLocked() bool          { return rm.closed }
func (rm *boardRoom) statusLocked() string          { return rm.Status }
func (rm *boardRoom) updatedAtLocked() time.Time    { return rm.UpdatedAt }
func (rm *boardRoom) startedAtLocked() time.Time    { return rm.StartedAt }
func (rm *boardRoom) finishedAtLocked() *time.Time  { return rm.FinishedAt }
func (rm *boardRoom) presenceLocked() *roomPresence { return &rm.presence }
func (rm *boardRoom) hostIDLocked() string          { return rm.HostActorID }
func (rm *boardRoom) versionLocked() int64          { return rm.Version }
func (rm *boardRoom) bumpVersionLocked() int64      { rm.Version++; return rm.Version }

func (rm *boardRoom) closeLocked(reason string) {
	rm.closed = true
	rm.closedReason = reason
	rm.presence.clear()
}

func (rm *boardRoom) bumpVersionAndTouchLocked(t time.Time) int64 {
	rm.Version++
	rm.UpdatedAt = t
	return rm.Version
}

func (rm *boardRoom) humanIDsLocked() []string {
	out := make([]string, 0, len(rm.Players))
	for i := range rm.Players {
		if !rm.Players[i].IsBot {
			out = append(out, rm.Players[i].ID)
		}
	}
	return out
}

func (rm *boardRoom) isSeatedHumanLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && !rm.Players[i].IsBot {
			return true
		}
	}
	return false
}

func (rm *boardRoom) isConnectedLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			return rm.Players[i].Connected
		}
	}
	return false
}

func (rm *boardRoom) setConnectedLocked(playerID string, connected bool) {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].Connected = connected
			return
		}
	}
}

func (rm *boardRoom) removeWaitingHumansLocked(stale map[string]bool) {
	next := make([]BoardRoomPlayerDTO, 0, len(rm.Players))
	for _, p := range rm.Players {
		if !p.IsBot && stale[p.ID] {
			continue
		}
		p.SeatIndex = len(next)
		p.SeatSide = boardSeatSide(rm.GameSlug, p.SeatIndex)
		next = append(next, p)
	}
	rm.Players = next
}

func (rm *boardRoom) convertPlayingHumansToBotsLocked(stale map[string]bool) {
	if rm.disconnectedBotOrigin == nil {
		rm.disconnectedBotOrigin = make(map[string]string, len(stale))
	}
	for i := range rm.Players {
		if !rm.Players[i].IsBot && stale[rm.Players[i].ID] {
			rm.disconnectedBotOrigin[rm.Players[i].ID] = rm.Players[i].PlayerType
			rm.Players[i].Connected = false
			rm.Players[i].IsHost = false
			rm.Players[i].IsBot = true
			rm.Players[i].PlayerType = "bot"
			rm.Players[i].BotDifficulty = boardgame.AIMedium
			rm.Players[i].IsBotTakeover = true
		}
	}
}

func (rm *boardRoom) isDisconnectedBotTakeoverLocked(playerID string) bool {
	if playerID == "" || rm.disconnectedBotOrigin == nil {
		return false
	}
	_, ok := rm.disconnectedBotOrigin[playerID]
	return ok
}

func (rm *boardRoom) reclaimDisconnectedHumanLocked(playerID string, now time.Time) bool {
	if playerID == "" || rm.closed || rm.Status != "playing" || rm.disconnectedBotOrigin == nil {
		return false
	}
	origType, ok := rm.disconnectedBotOrigin[playerID]
	if !ok {
		return false
	}
	delete(rm.disconnectedBotOrigin, playerID)
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].IsBot = false
			rm.Players[i].PlayerType = origType
			rm.Players[i].BotDifficulty = ""
			rm.Players[i].Connected = true
			rm.Players[i].IsBotTakeover = false
			break
		}
	}
	if rm.HostActorID == "" {
		rm.assignHostLocked(playerID)
	}
	rm.presence.initPlayer(playerID, now)
	rm.Version++
	rm.UpdatedAt = now
	return true
}

func (rm *boardRoom) markLeftFinishedLocked(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && rm.Players[i].Connected {
			rm.Players[i].Connected = false
			break
		}
	}
	rm.presence.markLeft(playerID, now)
}

func (rm *boardRoom) pickReplacementHostLocked() string {
	fallback := ""
	for i := range rm.Players {
		if rm.Players[i].IsBot {
			continue
		}
		if fallback == "" {
			fallback = rm.Players[i].ID
		}
		if rm.Players[i].Connected {
			return rm.Players[i].ID
		}
	}
	return fallback
}

func (rm *boardRoom) assignHostLocked(newHostID string) {
	rm.HostActorID = newHostID
	for i := range rm.Players {
		rm.Players[i].IsHost = newHostID != "" && rm.Players[i].ID == newHostID
	}
}

func (rm *boardRoom) touchSeatedPlayerLocked(playerID string, now time.Time) bool {
	return touchManagedSeatedPlayerLocked(rm, playerID, now)
}

func (rm *boardRoom) onSSEConnect(st *state.AppState, playerID string) bool {
	return onManagedSSEConnect(st, rm, playerID)
}

func (rm *boardRoom) onSSEDisconnect(st *state.AppState, playerID string) {
	onManagedSSEDisconnect(st, rm, playerID)
}
