package minigamehandler

import (
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/kittens"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/uno"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// --- Monopoly managedRoom adapter ---

func (rm *monopolyRoom) lock()                         { rm.mu.Lock() }
func (rm *monopolyRoom) unlock()                       { rm.mu.Unlock() }
func (rm *monopolyRoom) id() uuid.UUID                 { return rm.ID }
func (rm *monopolyRoom) code() string                  { return rm.Code }
func (rm *monopolyRoom) isClosedLocked() bool          { return rm.closed }
func (rm *monopolyRoom) statusLocked() string          { return rm.Status }
func (rm *monopolyRoom) updatedAtLocked() time.Time    { return rm.UpdatedAt }
func (rm *monopolyRoom) startedAtLocked() time.Time    { return rm.StartedAt }
func (rm *monopolyRoom) finishedAtLocked() *time.Time  { return rm.FinishedAt }
func (rm *monopolyRoom) presenceLocked() *roomPresence { return &rm.presence }
func (rm *monopolyRoom) hostIDLocked() string          { return rm.HostPlayerID }
func (rm *monopolyRoom) versionLocked() int64          { return rm.Version }
func (rm *monopolyRoom) bumpVersionLocked() int64 {
	rm.Version++
	rm.cachedGameDTO = nil
	return rm.Version
}
func (rm *monopolyRoom) closeLocked(reason string) {
	rm.closed = true
	rm.closedReason = reason
	rm.presence.clear()
	rm.cachedGameDTO = nil
}
func (rm *monopolyRoom) bumpVersionAndTouchLocked(t time.Time) int64 {
	rm.Version++
	rm.UpdatedAt = t
	rm.cachedGameDTO = nil
	return rm.Version
}

func (rm *monopolyRoom) humanIDsLocked() []string {
	out := make([]string, 0, len(rm.Players))
	for i := range rm.Players {
		if rm.Players[i].PlayerType != monopoly.PlayerTypeBot {
			out = append(out, rm.Players[i].ID)
		}
	}
	return out
}

func (rm *monopolyRoom) isSeatedHumanLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && rm.Players[i].PlayerType != monopoly.PlayerTypeBot {
			return true
		}
	}
	return false
}

func (rm *monopolyRoom) isConnectedLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			return rm.Players[i].Connected
		}
	}
	return false
}

func (rm *monopolyRoom) setConnectedLocked(playerID string, connected bool) {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].Connected = connected
			return
		}
	}
}

func (rm *monopolyRoom) removeWaitingHumansLocked(stale map[string]bool) {
	next := make([]RoomPlayerSummaryDTO, 0, len(rm.Players))
	for _, p := range rm.Players {
		if p.PlayerType != monopoly.PlayerTypeBot && stale[p.ID] {
			continue
		}
		next = append(next, p)
	}
	rm.Players = next
}

func (rm *monopolyRoom) convertPlayingHumansToBotsLocked(stale map[string]bool) {
	if rm.disconnectedBotOrigin == nil {
		rm.disconnectedBotOrigin = make(map[string]monopoly.PlayerType, len(stale))
	}
	for i := range rm.Players {
		if rm.Players[i].PlayerType != monopoly.PlayerTypeBot && stale[rm.Players[i].ID] {
			rm.disconnectedBotOrigin[rm.Players[i].ID] = rm.Players[i].PlayerType
			rm.Players[i].Connected = false
			rm.Players[i].IsHost = false
			rm.Players[i].PlayerType = monopoly.PlayerTypeBot
			rm.Players[i].BotDifficulty = monopoly.BotMedium
			rm.Players[i].IsBotTakeover = true
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if stale[rm.Game.Players[j].ID] {
				rm.Game.Players[j].PlayerType = monopoly.PlayerTypeBot
				rm.Game.Players[j].BotDifficulty = monopoly.BotMedium
				rm.Game.Players[j].IsBotTakeover = true
			}
		}
	}
	rm.cachedGameDTO = nil
}

func (rm *monopolyRoom) isDisconnectedBotTakeoverLocked(playerID string) bool {
	if playerID == "" || rm.disconnectedBotOrigin == nil {
		return false
	}
	_, ok := rm.disconnectedBotOrigin[playerID]
	return ok
}

func (rm *monopolyRoom) reclaimDisconnectedHumanLocked(playerID string, now time.Time) bool {
	if playerID == "" || rm.closed || rm.Status != "playing" || rm.disconnectedBotOrigin == nil {
		return false
	}
	origType, ok := rm.disconnectedBotOrigin[playerID]
	if !ok {
		return false
	}
	delete(rm.disconnectedBotOrigin, playerID)
	displayName := ""
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].PlayerType = origType
			rm.Players[i].BotDifficulty = ""
			rm.Players[i].Connected = true
			rm.Players[i].IsBotTakeover = false
			displayName = rm.Players[i].DisplayName
			break
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if rm.Game.Players[j].ID == playerID {
				rm.Game.Players[j].PlayerType = origType
				rm.Game.Players[j].BotDifficulty = ""
				rm.Game.Players[j].IsBotTakeover = false
				if displayName == "" {
					displayName = rm.Game.Players[j].DisplayName
				}
				break
			}
		}
		if displayName != "" {
			rm.Game.AppendSystemNotice(playerID, fmt.Sprintf("%s đã kết nối lại và tiếp quản quyền điều khiển!", displayName))
		}
	}
	if rm.HostPlayerID == "" {
		rm.assignHostLocked(playerID)
	}
	rm.presence.initPlayer(playerID, now)
	rm.Version++
	rm.UpdatedAt = now
	rm.cachedGameDTO = nil
	return true
}

func (rm *monopolyRoom) pickReplacementHostLocked() string {
	fallback := ""
	for i := range rm.Players {
		if rm.Players[i].PlayerType == monopoly.PlayerTypeBot {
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

func (rm *monopolyRoom) assignHostLocked(hostID string) {
	rm.HostPlayerID = hostID
	for i := range rm.Players {
		rm.Players[i].IsHost = rm.Players[i].ID == hostID && rm.Players[i].PlayerType != monopoly.PlayerTypeBot
	}
}

func (rm *monopolyRoom) touchSeatedPlayerLocked(playerID string, now time.Time) bool {
	changed := touchManagedSeatedPlayerLocked(rm, playerID, now)
	if changed {
		rm.cachedGameDTO = nil
	}
	return changed
}
func (rm *monopolyRoom) touchAllHumansLocked(now time.Time) { touchManagedAllHumansLocked(rm, now) }
func (rm *monopolyRoom) onSSEConnect(st *state.AppState, id string) bool {
	return onManagedSSEConnect(st, rm, id)
}
func (rm *monopolyRoom) onSSEDisconnect(st *state.AppState, id string) {
	onManagedSSEDisconnect(st, rm, id)
}
func (m *RoomManager) deleteSoleHostWaitingRooms(st *state.AppState, h string) {
	deleteSoleHostWaitingManagedRooms(st, &m.roomIndex, h)
}
func (m *RoomManager) sweepExpiredWithState(st *state.AppState, now time.Time) {
	sweepManagedRooms(st, &m.roomIndex, now)
}

// DELETE /api/minigames/monopoly/rooms/{id}
func deleteMonopolyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleDeleteManagedRoom(w, r, st, "mg:room:delete", "Không tìm thấy phòng chơi", &managerForState(st).roomIndex)
}

// --- Gunny managedRoom adapter ---

func (rm *gunnyRoom) lock()                         { rm.mu.Lock() }
func (rm *gunnyRoom) unlock()                       { rm.mu.Unlock() }
func (rm *gunnyRoom) id() uuid.UUID                 { return rm.ID }
func (rm *gunnyRoom) code() string                  { return rm.Code }
func (rm *gunnyRoom) isClosedLocked() bool          { return rm.closed }
func (rm *gunnyRoom) statusLocked() string          { return rm.Status }
func (rm *gunnyRoom) updatedAtLocked() time.Time    { return rm.UpdatedAt }
func (rm *gunnyRoom) startedAtLocked() time.Time    { return rm.StartedAt }
func (rm *gunnyRoom) finishedAtLocked() *time.Time  { return rm.FinishedAt }
func (rm *gunnyRoom) presenceLocked() *roomPresence { return &rm.presence }
func (rm *gunnyRoom) hostIDLocked() string          { return rm.HostActorID }
func (rm *gunnyRoom) versionLocked() int64          { return rm.Version }
func (rm *gunnyRoom) bumpVersionLocked() int64      { rm.Version++; return rm.Version }
func (rm *gunnyRoom) closeLocked(reason string) {
	rm.closed = true
	rm.closedReason = reason
	rm.presence.clear()
}
func (rm *gunnyRoom) bumpVersionAndTouchLocked(t time.Time) int64 {
	rm.Version++
	rm.UpdatedAt = t
	return rm.Version
}

func (rm *gunnyRoom) humanIDsLocked() []string {
	out := make([]string, 0, len(rm.Players))
	for i := range rm.Players {
		if !rm.Players[i].IsBot {
			out = append(out, rm.Players[i].ID)
		}
	}
	return out
}

func (rm *gunnyRoom) isSeatedHumanLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && !rm.Players[i].IsBot {
			return true
		}
	}
	return false
}

func (rm *gunnyRoom) isConnectedLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			return rm.Players[i].Connected
		}
	}
	return false
}

func (rm *gunnyRoom) setConnectedLocked(playerID string, connected bool) {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].Connected = connected
			return
		}
	}
}

func (rm *gunnyRoom) removeWaitingHumansLocked(stale map[string]bool) {
	next := make([]GunnyRoomPlayerSummaryDTO, 0, len(rm.Players))
	for _, p := range rm.Players {
		if !p.IsBot && stale[p.ID] {
			continue
		}
		next = append(next, p)
	}
	rm.Players = next
}

func (rm *gunnyRoom) convertPlayingHumansToBotsLocked(stale map[string]bool) {
	if rm.disconnectedBotOrigin == nil {
		rm.disconnectedBotOrigin = make(map[string]gunny.PlayerType, len(stale))
	}
	for i := range rm.Players {
		if !rm.Players[i].IsBot && stale[rm.Players[i].ID] {
			rm.disconnectedBotOrigin[rm.Players[i].ID] = rm.Players[i].PlayerType
			rm.Players[i].Connected = false
			rm.Players[i].IsHost = false
			rm.Players[i].IsBot = true
			rm.Players[i].PlayerType = gunny.PlayerTypeBot
			rm.Players[i].BotDifficulty = gunny.BotMedium
			rm.Players[i].IsBotTakeover = true
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Actors {
			if stale[rm.Game.Actors[j].ID] {
				rm.Game.Actors[j].IsBot = true
				rm.Game.Actors[j].PlayerType = gunny.PlayerTypeBot
				rm.Game.Actors[j].BotDifficulty = gunny.BotMedium
			}
		}
	}
}

func (rm *gunnyRoom) pickReplacementHostLocked() string {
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

func (rm *gunnyRoom) assignHostLocked(hostID string) {
	rm.HostActorID = hostID
	for i := range rm.Players {
		rm.Players[i].IsHost = rm.Players[i].ID == hostID && !rm.Players[i].IsBot
	}
}

func (rm *gunnyRoom) touchSeatedPlayerLocked(playerID string, now time.Time) bool {
	return touchManagedSeatedPlayerLocked(rm, playerID, now)
}
func (rm *gunnyRoom) touchAllHumansLocked(now time.Time) { touchManagedAllHumansLocked(rm, now) }
func (rm *gunnyRoom) onSSEConnect(st *state.AppState, id string) bool {
	return onManagedSSEConnect(st, rm, id)
}
func (rm *gunnyRoom) onSSEDisconnect(st *state.AppState, id string) {
	onManagedSSEDisconnect(st, rm, id)
}
func (m *GunnyRoomManager) deleteSoleHostWaitingRooms(st *state.AppState, h string) {
	deleteSoleHostWaitingManagedRooms(st, &m.roomIndex, h)
}
func (m *GunnyRoomManager) sweepExpiredWithState(st *state.AppState, now time.Time) {
	m.skipExpiredTurns(st, now)
	sweepManagedRooms(st, &m.roomIndex, now)
}

// DELETE /api/minigames/gunny/rooms/{id}
func deleteGunnyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleDeleteManagedRoom(w, r, st, "mg:gunny:room:delete", "Không tìm thấy phòng chơi Gunny", &gunnyManagerForState(st).roomIndex)
}

// --- UNO managedRoom adapter ---

func (rm *unoRoom) lock()                         { rm.mu.Lock() }
func (rm *unoRoom) unlock()                       { rm.mu.Unlock() }
func (rm *unoRoom) id() uuid.UUID                 { return rm.ID }
func (rm *unoRoom) code() string                  { return rm.Code }
func (rm *unoRoom) isClosedLocked() bool          { return rm.closed }
func (rm *unoRoom) statusLocked() string          { return rm.Status }
func (rm *unoRoom) updatedAtLocked() time.Time    { return rm.UpdatedAt }
func (rm *unoRoom) startedAtLocked() time.Time    { return rm.StartedAt }
func (rm *unoRoom) finishedAtLocked() *time.Time  { return rm.FinishedAt }
func (rm *unoRoom) presenceLocked() *roomPresence { return &rm.presence }
func (rm *unoRoom) hostIDLocked() string          { return rm.HostActorID }
func (rm *unoRoom) versionLocked() int64          { return rm.Version }
func (rm *unoRoom) bumpVersionLocked() int64      { rm.Version++; return rm.Version }
func (rm *unoRoom) closeLocked(reason string) {
	rm.closed = true
	rm.closedReason = reason
	rm.presence.clear()
}
func (rm *unoRoom) bumpVersionAndTouchLocked(t time.Time) int64 {
	rm.Version++
	rm.UpdatedAt = t
	return rm.Version
}

func (rm *unoRoom) humanIDsLocked() []string {
	out := make([]string, 0, len(rm.Players))
	for i := range rm.Players {
		if !rm.Players[i].IsAI {
			out = append(out, rm.Players[i].ID)
		}
	}
	return out
}

func (rm *unoRoom) isSeatedHumanLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && !rm.Players[i].IsAI {
			return true
		}
	}
	return false
}

func (rm *unoRoom) isConnectedLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			return rm.Players[i].Connected
		}
	}
	return false
}

func (rm *unoRoom) setConnectedLocked(playerID string, connected bool) {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].Connected = connected
			return
		}
	}
}

func (rm *unoRoom) removeWaitingHumansLocked(stale map[string]bool) {
	next := make([]UnoRoomPlayerSummaryDTO, 0, len(rm.Players))
	for _, p := range rm.Players {
		if !p.IsAI && stale[p.ID] {
			continue
		}
		p.SeatIndex = len(next)
		next = append(next, p)
	}
	rm.Players = next
}

func (rm *unoRoom) convertPlayingHumansToBotsLocked(stale map[string]bool) {
	if rm.disconnectedBotOrigin == nil {
		rm.disconnectedBotOrigin = make(map[string]uno.PlayerType, len(stale))
	}
	for i := range rm.Players {
		if !rm.Players[i].IsAI && stale[rm.Players[i].ID] {
			rm.disconnectedBotOrigin[rm.Players[i].ID] = rm.Players[i].PlayerType
			rm.Players[i].Connected = false
			rm.Players[i].IsHost = false
			rm.Players[i].IsAI = true
			rm.Players[i].PlayerType = uno.PlayerTypeBot
			rm.Players[i].AIDifficulty = uno.AIMedium
			rm.Players[i].IsBotTakeover = true
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if stale[rm.Game.Players[j].ID] {
				rm.Game.Players[j].IsAI = true
				rm.Game.Players[j].PlayerType = uno.PlayerTypeBot
				rm.Game.Players[j].AIDifficulty = uno.AIMedium
			}
		}
	}
}

func (rm *unoRoom) pickReplacementHostLocked() string {
	fallback := ""
	for i := range rm.Players {
		if rm.Players[i].IsAI {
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

func (rm *unoRoom) assignHostLocked(hostID string) {
	rm.HostActorID = hostID
	for i := range rm.Players {
		rm.Players[i].IsHost = rm.Players[i].ID == hostID && !rm.Players[i].IsAI
	}
}

func (rm *unoRoom) touchSeatedPlayerLocked(playerID string, now time.Time) bool {
	return touchManagedSeatedPlayerLocked(rm, playerID, now)
}
func (rm *unoRoom) touchAllHumansLocked(now time.Time) { touchManagedAllHumansLocked(rm, now) }
func (rm *unoRoom) onSSEConnect(st *state.AppState, id string) bool {
	return onManagedSSEConnect(st, rm, id)
}
func (rm *unoRoom) onSSEDisconnect(st *state.AppState, id string) { onManagedSSEDisconnect(st, rm, id) }
func (m *UnoRoomManager) deleteSoleHostWaitingRooms(st *state.AppState, h string) {
	deleteSoleHostWaitingManagedRooms(st, &m.roomIndex, h)
}
func (m *UnoRoomManager) sweepExpiredWithState(st *state.AppState, now time.Time) {
	sweepManagedRooms(st, &m.roomIndex, now)
}

// DELETE /api/minigames/uno/rooms/{id}
func deleteUnoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleDeleteManagedRoom(w, r, st, "mg:uno:room:delete", "Không tìm thấy phòng chơi UNO", &unoManagerForState(st).roomIndex)
}

// --- Exploding Kittens managedRoom adapter ---

func (rm *kittensRoom) lock()                         { rm.mu.Lock() }
func (rm *kittensRoom) unlock()                       { rm.mu.Unlock() }
func (rm *kittensRoom) id() uuid.UUID                 { return rm.ID }
func (rm *kittensRoom) code() string                  { return rm.Code }
func (rm *kittensRoom) isClosedLocked() bool          { return rm.closed }
func (rm *kittensRoom) statusLocked() string          { return rm.Status }
func (rm *kittensRoom) updatedAtLocked() time.Time    { return rm.UpdatedAt }
func (rm *kittensRoom) startedAtLocked() time.Time    { return rm.StartedAt }
func (rm *kittensRoom) finishedAtLocked() *time.Time  { return rm.FinishedAt }
func (rm *kittensRoom) presenceLocked() *roomPresence { return &rm.presence }
func (rm *kittensRoom) hostIDLocked() string          { return rm.HostActorID }
func (rm *kittensRoom) versionLocked() int64          { return rm.Version }
func (rm *kittensRoom) bumpVersionLocked() int64      { rm.Version++; return rm.Version }
func (rm *kittensRoom) closeLocked(reason string) {
	rm.closed = true
	rm.closedReason = reason
	rm.presence.clear()
}
func (rm *kittensRoom) bumpVersionAndTouchLocked(t time.Time) int64 {
	rm.Version++
	rm.UpdatedAt = t
	return rm.Version
}

func (rm *kittensRoom) humanIDsLocked() []string {
	out := make([]string, 0, len(rm.Players))
	for i := range rm.Players {
		if !rm.Players[i].IsAI {
			out = append(out, rm.Players[i].ID)
		}
	}
	return out
}

func (rm *kittensRoom) isSeatedHumanLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && !rm.Players[i].IsAI {
			return true
		}
	}
	return false
}

func (rm *kittensRoom) isConnectedLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			return rm.Players[i].Connected
		}
	}
	return false
}

func (rm *kittensRoom) setConnectedLocked(playerID string, connected bool) {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].Connected = connected
			return
		}
	}
}

func (rm *kittensRoom) removeWaitingHumansLocked(stale map[string]bool) {
	next := make([]KittensRoomPlayerSummaryDTO, 0, len(rm.Players))
	for _, p := range rm.Players {
		if !p.IsAI && stale[p.ID] {
			continue
		}
		p.SeatIndex = len(next)
		next = append(next, p)
	}
	rm.Players = next
}

func (rm *kittensRoom) convertPlayingHumansToBotsLocked(stale map[string]bool) {
	if rm.disconnectedBotOrigin == nil {
		rm.disconnectedBotOrigin = make(map[string]kittens.PlayerType, len(stale))
	}
	for i := range rm.Players {
		if !rm.Players[i].IsAI && stale[rm.Players[i].ID] {
			rm.disconnectedBotOrigin[rm.Players[i].ID] = rm.Players[i].PlayerType
			rm.Players[i].Connected = false
			rm.Players[i].IsHost = false
			rm.Players[i].IsAI = true
			rm.Players[i].PlayerType = kittens.PlayerTypeBot
			rm.Players[i].AIDifficulty = kittens.AIMedium
			rm.Players[i].IsBotTakeover = true
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if stale[rm.Game.Players[j].ID] {
				rm.Game.Players[j].IsAI = true
				rm.Game.Players[j].PlayerType = kittens.PlayerTypeBot
				rm.Game.Players[j].AIDifficulty = kittens.AIMedium
			}
		}
	}
}

func (rm *kittensRoom) pickReplacementHostLocked() string {
	fallback := ""
	for i := range rm.Players {
		if rm.Players[i].IsAI {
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

func (rm *kittensRoom) assignHostLocked(hostID string) {
	rm.HostActorID = hostID
	for i := range rm.Players {
		rm.Players[i].IsHost = rm.Players[i].ID == hostID && !rm.Players[i].IsAI
	}
}

func (rm *kittensRoom) touchSeatedPlayerLocked(playerID string, now time.Time) bool {
	return touchManagedSeatedPlayerLocked(rm, playerID, now)
}
func (rm *kittensRoom) touchAllHumansLocked(now time.Time) { touchManagedAllHumansLocked(rm, now) }
func (rm *kittensRoom) onSSEConnect(st *state.AppState, id string) bool {
	return onManagedSSEConnect(st, rm, id)
}
func (rm *kittensRoom) onSSEDisconnect(st *state.AppState, id string) {
	onManagedSSEDisconnect(st, rm, id)
}
func (m *KittensRoomManager) deleteSoleHostWaitingRooms(st *state.AppState, h string) {
	deleteSoleHostWaitingManagedRooms(st, &m.roomIndex, h)
}
func (m *KittensRoomManager) sweepExpiredWithState(st *state.AppState, now time.Time) {
	sweepManagedRooms(st, &m.roomIndex, now)
}

// DELETE /api/minigames/kittens/rooms/{id}
func deleteKittensRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleDeleteManagedRoom(w, r, st, "mg:kittens:room:delete", "Không tìm thấy phòng chơi Mèo Nổ", &kittensManagerForState(st).roomIndex)
}

// --- Bomber managedRoom adapter ---

func (rm *bomberRoom) lock()                         { rm.mu.Lock() }
func (rm *bomberRoom) unlock()                       { rm.mu.Unlock() }
func (rm *bomberRoom) id() uuid.UUID                 { return rm.ID }
func (rm *bomberRoom) code() string                  { return rm.Code }
func (rm *bomberRoom) isClosedLocked() bool          { return rm.closed }
func (rm *bomberRoom) statusLocked() string          { return rm.Status }
func (rm *bomberRoom) updatedAtLocked() time.Time    { return rm.UpdatedAt }
func (rm *bomberRoom) startedAtLocked() time.Time    { return rm.StartedAt }
func (rm *bomberRoom) finishedAtLocked() *time.Time  { return rm.FinishedAt }
func (rm *bomberRoom) presenceLocked() *roomPresence { return &rm.presence }
func (rm *bomberRoom) hostIDLocked() string          { return rm.HostActorID }
func (rm *bomberRoom) versionLocked() int64          { return rm.Version }
func (rm *bomberRoom) bumpVersionLocked() int64      { rm.Version++; return rm.Version }
func (rm *bomberRoom) closeLocked(reason string) {
	rm.closed = true
	rm.closedReason = reason
	rm.presence.clear()
	if rm.tickCancel != nil {
		rm.tickCancel()
		rm.tickCancel = nil
	}
}
func (rm *bomberRoom) bumpVersionAndTouchLocked(t time.Time) int64 {
	rm.Version++
	rm.UpdatedAt = t
	return rm.Version
}

func (rm *bomberRoom) humanIDsLocked() []string {
	out := make([]string, 0, len(rm.Players))
	for i := range rm.Players {
		if !rm.Players[i].IsBot {
			out = append(out, rm.Players[i].ID)
		}
	}
	return out
}

func (rm *bomberRoom) isSeatedHumanLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && !rm.Players[i].IsBot {
			return true
		}
	}
	return false
}

func (rm *bomberRoom) isConnectedLocked(playerID string) bool {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			return rm.Players[i].Connected
		}
	}
	return false
}

func (rm *bomberRoom) setConnectedLocked(playerID string, connected bool) {
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].Connected = connected
			return
		}
	}
}

func (rm *bomberRoom) removeWaitingHumansLocked(stale map[string]bool) {
	next := make([]BomberRoomPlayerSummaryDTO, 0, len(rm.Players))
	for _, p := range rm.Players {
		if !p.IsBot && stale[p.ID] {
			continue
		}
		p.SeatIndex = len(next)
		next = append(next, p)
	}
	rm.Players = next
}

func (rm *bomberRoom) convertPlayingHumansToBotsLocked(stale map[string]bool) {
	if rm.disconnectedBotOrigin == nil {
		rm.disconnectedBotOrigin = make(map[string]bomber.PlayerType, len(stale))
	}
	for i := range rm.Players {
		if !rm.Players[i].IsBot && stale[rm.Players[i].ID] {
			rm.disconnectedBotOrigin[rm.Players[i].ID] = rm.Players[i].PlayerType
			rm.Players[i].Connected = false
			rm.Players[i].IsHost = false
			rm.Players[i].IsBot = true
			rm.Players[i].PlayerType = bomber.PlayerTypeBot
			rm.Players[i].BotDifficulty = bomber.AIMedium
			rm.Players[i].IsBotTakeover = true
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if stale[rm.Game.Players[j].ID] {
				rm.Game.Players[j].IsBot = true
				rm.Game.Players[j].PlayerType = bomber.PlayerTypeBot
				rm.Game.Players[j].BotDifficulty = bomber.AIMedium
			}
		}
	}
}

func (rm *bomberRoom) pickReplacementHostLocked() string {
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

func (rm *bomberRoom) assignHostLocked(hostID string) {
	rm.HostActorID = hostID
	for i := range rm.Players {
		rm.Players[i].IsHost = rm.Players[i].ID == hostID && !rm.Players[i].IsBot
	}
}

func (rm *bomberRoom) touchSeatedPlayerLocked(playerID string, now time.Time) bool {
	return touchManagedSeatedPlayerLocked(rm, playerID, now)
}
func (rm *bomberRoom) touchAllHumansLocked(now time.Time) { touchManagedAllHumansLocked(rm, now) }
func (rm *bomberRoom) onSSEConnect(st *state.AppState, id string) bool {
	return onManagedSSEConnect(st, rm, id)
}
func (rm *bomberRoom) onSSEDisconnect(st *state.AppState, id string) {
	onManagedSSEDisconnect(st, rm, id)
}
func (m *BomberRoomManager) deleteSoleHostWaitingRooms(st *state.AppState, h string) {
	deleteSoleHostWaitingManagedRooms(st, &m.roomIndex, h)
}
func (m *BomberRoomManager) sweepExpiredWithState(st *state.AppState, now time.Time) {
	sweepManagedRooms(st, &m.roomIndex, now)
}

// DELETE /api/minigames/bomber/rooms/{id}
func deleteBomberRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleDeleteManagedRoom(w, r, st, "mg:bomber:room:delete", "Không tìm thấy phòng chơi Đặt Boom", &bomberManagerForState(st).roomIndex)
}
