package minigamehandler

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// --- Bau Cua managedRoom adapter ---

func (rm *bauCuaRoom) lock()                         { rm.mu.Lock() }
func (rm *bauCuaRoom) unlock()                       { rm.mu.Unlock() }
func (rm *bauCuaRoom) id() uuid.UUID                 { return rm.ID }
func (rm *bauCuaRoom) code() string                  { return rm.Code }
func (rm *bauCuaRoom) isClosedLocked() bool          { return rm.closed }
func (rm *bauCuaRoom) statusLocked() string          { return rm.Status }
func (rm *bauCuaRoom) updatedAtLocked() time.Time    { return rm.UpdatedAt }
func (rm *bauCuaRoom) startedAtLocked() time.Time    { return rm.StartedAt }
func (rm *bauCuaRoom) finishedAtLocked() *time.Time  { return rm.FinishedAt }
func (rm *bauCuaRoom) presenceLocked() *roomPresence { return &rm.presence }
func (rm *bauCuaRoom) hostIDLocked() string          { return rm.HostActorID }
func (rm *bauCuaRoom) versionLocked() int64          { return rm.Version }
func (rm *bauCuaRoom) bumpVersionLocked() int64      { rm.Version++; return rm.Version }
func (rm *bauCuaRoom) closeLocked(reason string) {
	rm.closed = true
	rm.closedReason = reason
	rm.presence.clear()
}
func (rm *bauCuaRoom) bumpVersionAndTouchLocked(t time.Time) int64 {
	rm.Version++
	rm.UpdatedAt = t
	return rm.Version
}

func (rm *bauCuaRoom) humanIDsLocked() []string {
	out := make([]string, 0, len(rm.Players))
	for i := range rm.Players {
		if !rm.Players[i].IsBot {
			out = append(out, rm.Players[i].ID)
		}
	}
	return out
}

func (rm *bauCuaRoom) isSeatedHumanLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && !rm.Players[i].IsBot {
			return true
		}
	}
	return false
}

func (rm *bauCuaRoom) isConnectedLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			return rm.Players[i].Connected
		}
	}
	return false
}

func (rm *bauCuaRoom) setConnectedLocked(playerID string, connected bool) {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].Connected = connected
			return
		}
	}
}

func (rm *bauCuaRoom) removeWaitingHumansLocked(stale map[string]bool) {
	next := make([]BauCuaRoomPlayerSummaryDTO, 0, len(rm.Players))
	for _, p := range rm.Players {
		if !p.IsBot && stale[p.ID] {
			continue
		}
		p.SeatIndex = len(next)
		next = append(next, p)
	}
	rm.Players = next
}

func (rm *bauCuaRoom) convertPlayingHumansToBotsLocked(stale map[string]bool) {
	if rm.disconnectedBotOrigin == nil {
		rm.disconnectedBotOrigin = make(map[string]baucua.PlayerType, len(stale))
	}
	for i := range rm.Players {
		if !rm.Players[i].IsBot && stale[rm.Players[i].ID] {
			rm.disconnectedBotOrigin[rm.Players[i].ID] = rm.Players[i].PlayerType
			rm.Players[i].Connected = false
			rm.Players[i].IsHost = false
			rm.Players[i].IsBot = true
			rm.Players[i].PlayerType = baucua.PlayerTypeBot
			rm.Players[i].BotDifficulty = baucua.AIMedium
			rm.Players[i].IsBotTakeover = true
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if stale[rm.Game.Players[j].ID] {
				rm.Game.Players[j].IsBot = true
				rm.Game.Players[j].PlayerType = baucua.PlayerTypeBot
				rm.Game.Players[j].BotDifficulty = baucua.AIMedium
			}
		}
	}
}

func (rm *bauCuaRoom) pickReplacementHostLocked() string {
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

func (rm *bauCuaRoom) assignHostLocked(hostID string) {
	rm.HostActorID = hostID
	for i := range rm.Players {
		rm.Players[i].IsHost = rm.Players[i].ID == hostID && !rm.Players[i].IsBot
	}
}

func (rm *bauCuaRoom) touchSeatedPlayerLocked(playerID string, now time.Time) bool {
	return touchManagedSeatedPlayerLocked(rm, playerID, now)
}
func (rm *bauCuaRoom) touchAllHumansLocked(now time.Time) { touchManagedAllHumansLocked(rm, now) }
func (rm *bauCuaRoom) onSSEConnect(st *state.AppState, id string) bool {
	return onManagedSSEConnect(st, rm, id)
}
func (rm *bauCuaRoom) onSSEDisconnect(st *state.AppState, id string) {
	onManagedSSEDisconnect(st, rm, id)
}
func (m *BauCuaRoomManager) deleteSoleHostWaitingRooms(st *state.AppState, h string) {
	deleteSoleHostWaitingManagedRooms(st, &m.roomIndex, h)
}
func (m *BauCuaRoomManager) sweepExpiredWithState(st *state.AppState, now time.Time) {
	sweepManagedRooms(st, &m.roomIndex, now)
}

// DELETE /api/minigames/baucua/rooms/{id}
func deleteBauCuaRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleDeleteManagedRoom(w, r, st, "mg:baucua:room:delete", "Không tìm thấy phòng chơi Bầu Cua 3D", &bauCuaManagerForState(st).roomIndex)
}
