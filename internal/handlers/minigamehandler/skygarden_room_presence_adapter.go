package minigamehandler

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/skygarden"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// --- Sky Garden managedRoom adapter ---

func (rm *skyGardenRoom) lock()                         { rm.mu.Lock() }
func (rm *skyGardenRoom) unlock()                       { rm.mu.Unlock() }
func (rm *skyGardenRoom) id() uuid.UUID                 { return rm.ID }
func (rm *skyGardenRoom) code() string                  { return rm.Code }
func (rm *skyGardenRoom) isClosedLocked() bool          { return rm.closed }
func (rm *skyGardenRoom) statusLocked() string          { return rm.Status }
func (rm *skyGardenRoom) updatedAtLocked() time.Time    { return rm.UpdatedAt }
func (rm *skyGardenRoom) startedAtLocked() time.Time    { return rm.StartedAt }
func (rm *skyGardenRoom) finishedAtLocked() *time.Time  { return rm.FinishedAt }
func (rm *skyGardenRoom) presenceLocked() *roomPresence { return &rm.presence }
func (rm *skyGardenRoom) hostIDLocked() string          { return rm.HostActorID }
func (rm *skyGardenRoom) versionLocked() int64          { return rm.Version }
func (rm *skyGardenRoom) bumpVersionLocked() int64      { rm.Version++; return rm.Version }
func (rm *skyGardenRoom) closeLocked(reason string) {
	rm.closed = true
	rm.closedReason = reason
	rm.presence.clear()
}
func (rm *skyGardenRoom) bumpVersionAndTouchLocked(t time.Time) int64 {
	rm.Version++
	rm.UpdatedAt = t
	return rm.Version
}

func (rm *skyGardenRoom) humanIDsLocked() []string {
	out := make([]string, 0, len(rm.Players))
	for i := range rm.Players {
		if !rm.Players[i].IsBot {
			out = append(out, rm.Players[i].ID)
		}
	}
	return out
}

func (rm *skyGardenRoom) isSeatedHumanLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && !rm.Players[i].IsBot {
			return true
		}
	}
	return false
}

func (rm *skyGardenRoom) isConnectedLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			return rm.Players[i].Connected
		}
	}
	return false
}

func (rm *skyGardenRoom) setConnectedLocked(playerID string, connected bool) {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].Connected = connected
			return
		}
	}
}

func (rm *skyGardenRoom) removeWaitingHumansLocked(stale map[string]bool) {
	next := make([]SkyGardenRoomPlayerSummaryDTO, 0, len(rm.Players))
	for _, p := range rm.Players {
		if !p.IsBot && stale[p.ID] {
			continue
		}
		p.SeatIndex = len(next)
		next = append(next, p)
	}
	rm.Players = next
}

func (rm *skyGardenRoom) convertPlayingHumansToBotsLocked(stale map[string]bool) {
	if rm.disconnectedBotOrigin == nil {
		rm.disconnectedBotOrigin = make(map[string]skygarden.PlayerType, len(stale))
	}
	for i := range rm.Players {
		if !rm.Players[i].IsBot && stale[rm.Players[i].ID] {
			rm.disconnectedBotOrigin[rm.Players[i].ID] = rm.Players[i].PlayerType
			rm.Players[i].Connected = false
			rm.Players[i].IsHost = false
			rm.Players[i].IsBot = true
			rm.Players[i].PlayerType = skygarden.PlayerTypeBot
			rm.Players[i].BotDifficulty = skygarden.AIMedium
			rm.Players[i].IsBotTakeover = true
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if stale[rm.Game.Players[j].ID] {
				rm.Game.Players[j].IsBot = true
				rm.Game.Players[j].PlayerType = skygarden.PlayerTypeBot
				rm.Game.Players[j].BotDifficulty = skygarden.AIMedium
			}
		}
	}
}

func (rm *skyGardenRoom) isDisconnectedBotTakeoverLocked(playerID string) bool {
	if playerID == "" || rm.disconnectedBotOrigin == nil {
		return false
	}
	_, ok := rm.disconnectedBotOrigin[playerID]
	return ok
}

func (rm *skyGardenRoom) reclaimDisconnectedHumanLocked(playerID string, now time.Time) bool {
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
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if rm.Game.Players[j].ID == playerID {
				rm.Game.Players[j].IsBot = false
				rm.Game.Players[j].PlayerType = origType
				rm.Game.Players[j].BotDifficulty = ""
				break
			}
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

func (rm *skyGardenRoom) markLeftFinishedLocked(playerID string, now time.Time) {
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

func (rm *skyGardenRoom) pickReplacementHostLocked() string {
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

func (rm *skyGardenRoom) assignHostLocked(hostID string) {
	rm.HostActorID = hostID
	for i := range rm.Players {
		rm.Players[i].IsHost = rm.Players[i].ID == hostID && !rm.Players[i].IsBot
	}
}

func (rm *skyGardenRoom) touchSeatedPlayerLocked(playerID string, now time.Time) bool {
	return touchManagedSeatedPlayerLocked(rm, playerID, now)
}
func (rm *skyGardenRoom) touchAllHumansLocked(now time.Time) { touchManagedAllHumansLocked(rm, now) }
func (rm *skyGardenRoom) onSSEConnect(st *state.AppState, id string) bool {
	return onManagedSSEConnect(st, rm, id)
}
func (rm *skyGardenRoom) onSSEDisconnect(st *state.AppState, id string) {
	onManagedSSEDisconnect(st, rm, id)
}
func (m *SkyGardenRoomManager) deleteSoleHostWaitingRooms(st *state.AppState, h string) {
	deleteSoleHostWaitingManagedRooms(st, &m.roomIndex, h)
}
func (m *SkyGardenRoomManager) sweepExpiredWithState(st *state.AppState, now time.Time) {
	sweepManagedRooms(st, &m.roomIndex, now)
}

// DELETE /api/minigames/skygarden/rooms/{id}
func deleteSkyGardenRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleDeleteManagedRoom(w, r, st, "mg:skygarden:room:delete", "Không tìm thấy phòng chơi Vườn Mây", &skyGardenManagerForState(st).roomIndex)
}
