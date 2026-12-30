package minigamehandler

import (
	"net/http"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/kittens"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/uno"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// POST /api/minigames/gunny/rooms/{id}/leave
func leaveGunnyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:gunny:room:leave", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := gunnyManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}
	seatIdx := -1
	for i := range rm.Players {
		if rm.Players[i].ID == callerID {
			seatIdx = i
			break
		}
	}
	if seatIdx < 0 {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.WriteExpressJSON(w, http.StatusOK, gunnyLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	if rm.Status == "waiting" {
		rm.removeWaitingHumansLocked(map[string]bool{callerID: true})
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			roomID := rm.ID
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, roomID, "empty")
			apperr.WriteExpressJSON(w, http.StatusOK, gunnyLeaveRoomResponse{OK: true, Room: nil})
			return
		}
		if rm.HostActorID == callerID {
			rm.assignHostLocked(rm.pickReplacementHostLocked())
		}
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked("")
		rm.mu.Unlock()
		publishGunnyRoomUpdate(st, snap)
		apperr.WriteExpressJSON(w, http.StatusOK, gunnyLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	if rm.Status == "finished" {
		// Finished rooms must never mutate a leaving human into a bot or corrupt post-match snapshots.
		if !rm.Players[seatIdx].Connected {
			snap := rm.snapshotLocked(callerID)
			rm.mu.Unlock()
			apperr.WriteExpressJSON(w, http.StatusOK, gunnyLeaveRoomResponse{OK: true, Room: &snap})
			return
		}
		rm.Players[seatIdx].Connected = false
		rm.presence.markLeft(callerID, now)
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		publishGunnyRoomUpdate(st, snap)
		apperr.WriteExpressJSON(w, http.StatusOK, gunnyLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	if rm.Players[seatIdx].IsBot && !rm.isDisconnectedBotTakeoverLocked(callerID) {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.WriteExpressJSON(w, http.StatusOK, gunnyLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	// Active match: permanent voluntary leave -> convert leaving human into bot takeover (cannot be reclaimed).
	delete(rm.disconnectedBotOrigin, callerID)
	rm.Players[seatIdx].Connected = false
	rm.Players[seatIdx].IsHost = false
	rm.Players[seatIdx].IsBot = true
	rm.Players[seatIdx].PlayerType = gunny.PlayerTypeBot
	rm.Players[seatIdx].BotDifficulty = gunny.BotMedium
	rm.Players[seatIdx].IsBotTakeover = false
	rm.presence.remove(callerID)
	if rm.Game != nil {
		for i := range rm.Game.Actors {
			if rm.Game.Actors[i].ID == callerID {
				rm.Game.Actors[i].IsBot = true
				rm.Game.Actors[i].PlayerType = gunny.PlayerTypeBot
				rm.Game.Actors[i].BotDifficulty = gunny.BotMedium
			}
		}
	}
	if len(rm.humanIDsLocked()) == 0 {
		rm.closeLocked("empty")
		roomID := rm.ID
		rm.mu.Unlock()
		mgr.deleteRoom(rm)
		publishMinigameRoomClosed(st, roomID, "empty")
		apperr.WriteExpressJSON(w, http.StatusOK, gunnyLeaveRoomResponse{OK: true, Room: nil})
		return
	}
	if rm.HostActorID == callerID {
		rm.assignHostLocked(rm.pickReplacementHostLocked())
	}
	rm.Version++
	rm.UpdatedAt = now
	snap := rm.snapshotLocked("")
	rm.mu.Unlock()

	publishGunnyRoomUpdate(st, snap)
	apperr.WriteExpressJSON(w, http.StatusOK, gunnyLeaveRoomResponse{OK: true, Room: &snap})
}

// POST /api/minigames/uno/rooms/{id}/leave
func leaveUnoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:uno:room:leave", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := unoManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi UNO").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi UNO").WriteResponse(w)
		return
	}
	seatIdx := -1
	for i := range rm.Players {
		if rm.Players[i].ID == callerID {
			seatIdx = i
			break
		}
	}
	if seatIdx < 0 {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.WriteExpressJSON(w, http.StatusOK, unoLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	if rm.Status == "waiting" {
		rm.removeWaitingHumansLocked(map[string]bool{callerID: true})
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			roomID := rm.ID
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, roomID, "empty")
			apperr.WriteExpressJSON(w, http.StatusOK, unoLeaveRoomResponse{OK: true, Room: nil})
			return
		}
		if rm.HostActorID == callerID {
			rm.assignHostLocked(rm.pickReplacementHostLocked())
		}
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked("")
		ver := rm.Version
		rm.mu.Unlock()

		publishUnoRoomUpdate(st, rm.ID, ver, "state_changed")
		apperr.WriteExpressJSON(w, http.StatusOK, unoLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	if rm.Status == "finished" {
		// Finished rooms must never mutate a leaving human into an AI bot or corrupt post-match snapshots.
		if !rm.Players[seatIdx].Connected {
			snap := rm.snapshotLocked(callerID)
			rm.mu.Unlock()
			apperr.WriteExpressJSON(w, http.StatusOK, unoLeaveRoomResponse{OK: true, Room: &snap})
			return
		}
		rm.Players[seatIdx].Connected = false
		rm.presence.markLeft(callerID, now)
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked(callerID)
		ver := rm.Version
		rm.mu.Unlock()

		publishUnoRoomUpdate(st, rm.ID, ver, "state_changed")
		apperr.WriteExpressJSON(w, http.StatusOK, unoLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	if rm.Players[seatIdx].IsAI && !rm.isDisconnectedBotTakeoverLocked(callerID) {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.WriteExpressJSON(w, http.StatusOK, unoLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	// Active match: permanent voluntary leave -> convert leaving human into AI bot takeover (cannot be reclaimed).
	delete(rm.disconnectedBotOrigin, callerID)
	rm.Players[seatIdx].Connected = false
	rm.Players[seatIdx].IsHost = false
	rm.Players[seatIdx].IsAI = true
	rm.Players[seatIdx].PlayerType = uno.PlayerTypeBot
	rm.Players[seatIdx].AIDifficulty = uno.AIMedium
	rm.Players[seatIdx].IsBotTakeover = false
	rm.presence.remove(callerID)
	if rm.Game != nil {
		for i := range rm.Game.Players {
			if rm.Game.Players[i].ID == callerID {
				rm.Game.Players[i].IsAI = true
				rm.Game.Players[i].PlayerType = uno.PlayerTypeBot
				rm.Game.Players[i].AIDifficulty = uno.AIMedium
			}
		}
	}
	if len(rm.humanIDsLocked()) == 0 {
		rm.closeLocked("empty")
		roomID := rm.ID
		rm.mu.Unlock()
		mgr.deleteRoom(rm)
		publishMinigameRoomClosed(st, roomID, "empty")
		apperr.WriteExpressJSON(w, http.StatusOK, unoLeaveRoomResponse{OK: true, Room: nil})
		return
	}
	if rm.HostActorID == callerID {
		rm.assignHostLocked(rm.pickReplacementHostLocked())
	}
	rm.Version++
	rm.UpdatedAt = now
	snap := rm.snapshotLocked("")
	ver := rm.Version
	rm.mu.Unlock()

	publishUnoRoomUpdate(st, rm.ID, ver, "state_changed")
	apperr.WriteExpressJSON(w, http.StatusOK, unoLeaveRoomResponse{OK: true, Room: &snap})
}

// POST /api/minigames/kittens/rooms/{id}/leave
func leaveKittensRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:kittens:room:leave", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := kittensManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Mèo Nổ").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Mèo Nổ").WriteResponse(w)
		return
	}
	seatIdx := -1
	for i := range rm.Players {
		if rm.Players[i].ID == callerID {
			seatIdx = i
			break
		}
	}
	if seatIdx < 0 {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.WriteExpressJSON(w, http.StatusOK, kittensLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	if rm.Status == "waiting" {
		rm.removeWaitingHumansLocked(map[string]bool{callerID: true})
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			roomID := rm.ID
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, roomID, "empty")
			apperr.WriteExpressJSON(w, http.StatusOK, kittensLeaveRoomResponse{OK: true, Room: nil})
			return
		}
		if rm.HostActorID == callerID {
			rm.assignHostLocked(rm.pickReplacementHostLocked())
		}
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked("")
		ver := rm.Version
		rm.mu.Unlock()

		publishKittensRoomUpdate(st, rm.ID, ver, "state_changed")
		apperr.WriteExpressJSON(w, http.StatusOK, kittensLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	if rm.Status == "finished" {
		// Finished rooms must never mutate a leaving human into an AI bot or corrupt post-match snapshots.
		if !rm.Players[seatIdx].Connected {
			snap := rm.snapshotLocked(callerID)
			rm.mu.Unlock()
			apperr.WriteExpressJSON(w, http.StatusOK, kittensLeaveRoomResponse{OK: true, Room: &snap})
			return
		}
		rm.Players[seatIdx].Connected = false
		rm.presence.markLeft(callerID, now)
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked(callerID)
		ver := rm.Version
		rm.mu.Unlock()

		publishKittensRoomUpdate(st, rm.ID, ver, "state_changed")
		apperr.WriteExpressJSON(w, http.StatusOK, kittensLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	if rm.Players[seatIdx].IsAI && !rm.isDisconnectedBotTakeoverLocked(callerID) {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.WriteExpressJSON(w, http.StatusOK, kittensLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	// Active match: permanent voluntary leave -> convert leaving human into AI bot takeover (cannot be reclaimed).
	delete(rm.disconnectedBotOrigin, callerID)
	rm.Players[seatIdx].Connected = false
	rm.Players[seatIdx].IsHost = false
	rm.Players[seatIdx].IsAI = true
	rm.Players[seatIdx].PlayerType = kittens.PlayerTypeBot
	rm.Players[seatIdx].AIDifficulty = kittens.AIMedium
	rm.Players[seatIdx].IsBotTakeover = false
	rm.presence.remove(callerID)
	if rm.Game != nil {
		for i := range rm.Game.Players {
			if rm.Game.Players[i].ID == callerID {
				rm.Game.Players[i].IsAI = true
				rm.Game.Players[i].PlayerType = kittens.PlayerTypeBot
				rm.Game.Players[i].AIDifficulty = kittens.AIMedium
			}
		}
	}
	if len(rm.humanIDsLocked()) == 0 {
		rm.closeLocked("empty")
		roomID := rm.ID
		rm.mu.Unlock()
		mgr.deleteRoom(rm)
		publishMinigameRoomClosed(st, roomID, "empty")
		apperr.WriteExpressJSON(w, http.StatusOK, kittensLeaveRoomResponse{OK: true, Room: nil})
		return
	}
	if rm.HostActorID == callerID {
		rm.assignHostLocked(rm.pickReplacementHostLocked())
	}
	rm.Version++
	rm.UpdatedAt = now
	snap := rm.snapshotLocked("")
	ver := rm.Version
	rm.mu.Unlock()

	publishKittensRoomUpdate(st, rm.ID, ver, "state_changed")
	apperr.WriteExpressJSON(w, http.StatusOK, kittensLeaveRoomResponse{OK: true, Room: &snap})
}

// POST /api/minigames/bomber/rooms/{id}/leave
func leaveBomberRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:room:leave", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := bomberManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}
	if !rm.isSeatedHumanLocked(callerID) && !rm.isDisconnectedBotTakeoverLocked(callerID) {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	switch rm.Status {
	case "waiting":
		nextPlayers := make([]BomberRoomPlayerSummaryDTO, 0, len(rm.Players))
		for _, p := range rm.Players {
			if p.ID != callerID {
				p.SeatIndex = len(nextPlayers)
				nextPlayers = append(nextPlayers, p)
			}
		}
		rm.Players = nextPlayers
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, rm.ID, "empty")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true})
			return
		}
		if rm.HostActorID == callerID {
			rm.assignHostLocked(rm.pickReplacementHostLocked())
		}
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked(callerID)
		ver := rm.Version
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true, Room: &snap})

	case "playing":
		rm.convertPlayingHumansToBotsLocked(map[string]bool{callerID: true})
		delete(rm.disconnectedBotOrigin, callerID)
		for i := range rm.Players {
			if rm.Players[i].ID == callerID {
				rm.Players[i].IsBotTakeover = false
				break
			}
		}
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, rm.ID, "empty")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true})
			return
		}
		if rm.HostActorID == callerID {
			rm.assignHostLocked(rm.pickReplacementHostLocked())
		}
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked(callerID)
		ver := rm.Version
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true, Room: &snap})

	default:
		changed := false
		for i := range rm.Players {
			if rm.Players[i].ID == callerID && rm.Players[i].Connected {
				rm.Players[i].Connected = false
				changed = true
				break
			}
		}
		rm.presence.markLeft(callerID, now)
		if changed {
			rm.Version++
			rm.UpdatedAt = now
		}
		snap := rm.snapshotLocked(callerID)
		ver := rm.Version
		rm.mu.Unlock()
		if changed {
			publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		}
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true, Room: &snap})
	}
}

// POST /api/minigames/ludo/rooms/{id}/leave
func leaveLudoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:ludo:room:leave", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := ludoManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}
	if !rm.isSeatedHumanLocked(callerID) && !rm.isDisconnectedBotTakeoverLocked(callerID) {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	switch rm.Status {
	case "waiting":
		nextPlayers := make([]LudoRoomPlayerSummaryDTO, 0, len(rm.Players))
		for _, p := range rm.Players {
			if p.ID != callerID {
				p.SeatIndex = len(nextPlayers)
				nextPlayers = append(nextPlayers, p)
			}
		}
		rm.Players = nextPlayers
		reassignLudoSeatColorsLocked(rm)
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, rm.ID, "empty")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true})
			return
		}
		if rm.HostActorID == callerID {
			rm.assignHostLocked(rm.pickReplacementHostLocked())
		}
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked(callerID)
		ver := rm.Version
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true, Room: &snap})

	case "playing":
		rm.convertPlayingHumansToBotsLocked(map[string]bool{callerID: true})
		delete(rm.disconnectedBotOrigin, callerID)
		for i := range rm.Players {
			if rm.Players[i].ID == callerID {
				rm.Players[i].IsBotTakeover = false
				break
			}
		}
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, rm.ID, "empty")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true})
			return
		}
		if rm.HostActorID == callerID {
			rm.assignHostLocked(rm.pickReplacementHostLocked())
		}
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked(callerID)
		ver := rm.Version
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true, Room: &snap})

	default:
		changed := false
		for i := range rm.Players {
			if rm.Players[i].ID == callerID && rm.Players[i].Connected {
				rm.Players[i].Connected = false
				changed = true
				break
			}
		}
		rm.presence.markLeft(callerID, now)
		if changed {
			rm.Version++
			rm.UpdatedAt = now
		}
		snap := rm.snapshotLocked(callerID)
		ver := rm.Version
		rm.mu.Unlock()
		if changed {
			publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		}
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true, Room: &snap})
	}
}
