package minigamehandler

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// --- Ludo managedRoom adapter ---

func (rm *ludoRoom) lock()                         { rm.mu.Lock() }
func (rm *ludoRoom) unlock()                       { rm.mu.Unlock() }
func (rm *ludoRoom) id() uuid.UUID                 { return rm.ID }
func (rm *ludoRoom) code() string                  { return rm.Code }
func (rm *ludoRoom) isClosedLocked() bool          { return rm.closed }
func (rm *ludoRoom) statusLocked() string          { return rm.Status }
func (rm *ludoRoom) updatedAtLocked() time.Time    { return rm.UpdatedAt }
func (rm *ludoRoom) startedAtLocked() time.Time    { return rm.StartedAt }
func (rm *ludoRoom) finishedAtLocked() *time.Time  { return rm.FinishedAt }
func (rm *ludoRoom) presenceLocked() *roomPresence { return &rm.presence }
func (rm *ludoRoom) hostIDLocked() string          { return rm.HostActorID }
func (rm *ludoRoom) versionLocked() int64          { return rm.Version }
func (rm *ludoRoom) bumpVersionLocked() int64      { rm.Version++; return rm.Version }
func (rm *ludoRoom) closeLocked(reason string) {
	rm.closed = true
	rm.closedReason = reason
	rm.presence.clear()
}
func (rm *ludoRoom) bumpVersionAndTouchLocked(t time.Time) int64 {
	rm.Version++
	rm.UpdatedAt = t
	return rm.Version
}

func (rm *ludoRoom) humanIDsLocked() []string {
	out := make([]string, 0, len(rm.Players))
	for i := range rm.Players {
		if !rm.Players[i].IsBot {
			out = append(out, rm.Players[i].ID)
		}
	}
	return out
}

func (rm *ludoRoom) isSeatedHumanLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && !rm.Players[i].IsBot {
			return true
		}
	}
	return false
}

func (rm *ludoRoom) isConnectedLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			return rm.Players[i].Connected
		}
	}
	return false
}

func (rm *ludoRoom) setConnectedLocked(playerID string, connected bool) {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].Connected = connected
			return
		}
	}
}

func (rm *ludoRoom) removeWaitingHumansLocked(stale map[string]bool) {
	next := make([]LudoRoomPlayerSummaryDTO, 0, len(rm.Players))
	for _, p := range rm.Players {
		if !p.IsBot && stale[p.ID] {
			continue
		}
		p.SeatIndex = len(next)
		next = append(next, p)
	}
	rm.Players = next
	reassignLudoSeatColorsLocked(rm)
}

func (rm *ludoRoom) convertPlayingHumansToBotsLocked(stale map[string]bool) {
	if rm.disconnectedBotOrigin == nil {
		rm.disconnectedBotOrigin = make(map[string]ludo.PlayerType, len(stale))
	}
	for i := range rm.Players {
		if !rm.Players[i].IsBot && stale[rm.Players[i].ID] {
			rm.disconnectedBotOrigin[rm.Players[i].ID] = rm.Players[i].PlayerType
			rm.Players[i].Connected = false
			rm.Players[i].IsHost = false
			rm.Players[i].IsBot = true
			rm.Players[i].PlayerType = ludo.PlayerTypeBot
			rm.Players[i].BotDifficulty = ludo.AIMedium
			rm.Players[i].IsBotTakeover = true
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if stale[rm.Game.Players[j].ID] {
				rm.Game.Players[j].IsBot = true
				rm.Game.Players[j].PlayerType = ludo.PlayerTypeBot
				rm.Game.Players[j].BotDifficulty = ludo.AIMedium
			}
		}
	}
}

func (rm *ludoRoom) pickReplacementHostLocked() string {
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

func (rm *ludoRoom) assignHostLocked(hostID string) {
	rm.HostActorID = hostID
	for i := range rm.Players {
		rm.Players[i].IsHost = rm.Players[i].ID == hostID && !rm.Players[i].IsBot
	}
}

func (rm *ludoRoom) touchSeatedPlayerLocked(playerID string, now time.Time) bool {
	return touchManagedSeatedPlayerLocked(rm, playerID, now)
}
func (rm *ludoRoom) touchAllHumansLocked(now time.Time) { touchManagedAllHumansLocked(rm, now) }
func (rm *ludoRoom) onSSEConnect(st *state.AppState, id string) bool {
	return onManagedSSEConnect(st, rm, id)
}
func (rm *ludoRoom) onSSEDisconnect(st *state.AppState, id string) {
	onManagedSSEDisconnect(st, rm, id)
}
func (m *LudoRoomManager) deleteSoleHostWaitingRooms(st *state.AppState, h string) {
	deleteSoleHostWaitingManagedRooms(st, &m.roomIndex, h)
}
func (m *LudoRoomManager) sweepExpiredWithState(st *state.AppState, now time.Time) {
	sweepManagedRooms(st, &m.roomIndex, now)
}

// DELETE /api/minigames/ludo/rooms/{id}
func deleteLudoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleDeleteManagedRoom(w, r, st, "mg:ludo:room:delete", "Không tìm thấy phòng chơi Cờ Cá Ngựa", &ludoManagerForState(st).roomIndex)
}
