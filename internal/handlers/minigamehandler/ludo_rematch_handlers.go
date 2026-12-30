package minigamehandler

import (
	"fmt"
	"net/http"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// POST /api/minigames/ludo/rooms/{id}/rematch
func rematchLudoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:ludo:room:rematch", 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := ludoManagerForState(st)
	oldRoom := mgr.getRoom(r.PathValue("id"))
	if oldRoom == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	oldRoom.mu.Lock()
	if oldRoom.closed {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}
	oldRoom.touchSeatedPlayerLocked(callerID, now)

	var callerSeat *LudoRoomPlayerSummaryDTO
	humanCount := 0
	for i := range oldRoom.Players {
		if !oldRoom.Players[i].IsBot {
			humanCount++
		}
		if oldRoom.Players[i].ID == callerID {
			cp := oldRoom.Players[i]
			callerSeat = &cp
		}
	}
	isAuthorized := oldRoom.HostActorID == callerID || (callerSeat != nil && !callerSeat.IsBot)
	if !isAuthorized {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ người chơi trong phòng Cờ Cá Ngựa mới có thể tái đấu").WriteResponse(w)
		return
	}
	if oldRoom.Status != "finished" {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván đấu Cờ Cá Ngựa chưa kết thúc nên chưa thể tái đấu").WriteResponse(w)
		return
	}

	cleanedSoleWaiting := false
	for {
		for oldRoom.RematchRoomID != nil {
			existingID := *oldRoom.RematchRoomID
			oldRoom.mu.Unlock()
			if succ := mgr.getRoom(existingID.String()); succ != nil {
				succ.mu.Lock()
				if !succ.closed {
					alreadySeated := false
					reconnected := false
					for i := range succ.Players {
						if succ.Players[i].ID == callerID {
							reconnected = succ.touchSeatedPlayerLocked(callerID, now)
							if !succ.Players[i].IsBot {
								succ.Players[i].Connected = true
							}
							alreadySeated = true
							break
						}
					}
					joined := false
					if !alreadySeated && succ.Status == "waiting" && len(succ.Players) < succ.MaxPlayers {
						succ.Players = append(succ.Players, LudoRoomPlayerSummaryDTO{
							ID:          callerID,
							SeatIndex:   len(succ.Players),
							PlayerType:  ludo.PlayerType(ident.PlayerType),
							PlayerID:    &callerID,
							DisplayName: ident.DisplayName,
							Username:    optStringPtr(ident.Username),
							AvatarURL:   optStringPtr(ident.AvatarURL),
							AvatarSeed:  optStringPtr(ident.AvatarSeed),
							SeatColor:   ludo.ColorRed,
							IsHost:      false,
							IsBot:       false,
							Ready:       true,
							Connected:   true,
						})
						reassignLudoSeatColorsLocked(succ)
						succ.presence.initPlayer(callerID, now)
						succ.Version++
						succ.UpdatedAt = now
						joined = true
					}
					snap := succ.snapshotLocked(callerID)
					succVer := succ.Version
					succ.mu.Unlock()
					oldRoom.mu.Lock()
					if !oldRoom.closed {
						oldRoom.markLeftFinishedLocked(callerID, now)
					}
					oldRoom.mu.Unlock()
					if joined || reconnected {
						publishMinigameWakeup(st, succ.ID, succVer, "state_update", "")
					} else {
						notifyLobbyChanged(st)
					}
					apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
					apperr.WriteExpressJSON(w, http.StatusOK, ludoRematchResponse{
						RematchRoomID: succ.ID.String(),
						Room:          snap,
					})
					return
				}
				succ.mu.Unlock()
			}
			oldRoom.mu.Lock()
			if oldRoom.closed {
				oldRoom.mu.Unlock()
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
				return
			}
			if oldRoom.RematchRoomID != nil && *oldRoom.RematchRoomID == existingID {
				oldRoom.RematchRoomID = nil
			}
		}
		if !cleanedSoleWaiting {
			cleanedSoleWaiting = true
			oldRoom.mu.Unlock()
			mgr.deleteSoleHostWaitingRooms(st, callerID)
			oldRoom.mu.Lock()
			if oldRoom.closed {
				oldRoom.mu.Unlock()
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
				return
			}
			continue
		}
		break
	}

	isSolo := oldRoom.IsSoloAI || humanCount <= 1

	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi Cờ Cá Ngựa đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	newID := base.GenerateUUID()
	newCode := mgr.allocateUniqueCodeLocked()
	now = time.Now().UTC()
	newRoom := &ludoRoom{
		ID:           newID,
		Code:         newCode,
		Name:         fmt.Sprintf("Bàn Cá Ngựa %s", newCode),
		HostActorID:  callerID,
		Status:       "waiting",
		Mode:         oldRoom.Mode,
		BoardTheme:   oldRoom.BoardTheme,
		MaxPlayers:   oldRoom.MaxPlayers,
		IsPrivate:    oldRoom.IsPrivate,
		Password:     oldRoom.Password,
		IsSoloAI:     oldRoom.IsSoloAI,
		RequestedAI:  oldRoom.RequestedAI,
		AIDifficulty: oldRoom.AIDifficulty,
		Players: []LudoRoomPlayerSummaryDTO{{
			ID:          callerID,
			SeatIndex:   0,
			PlayerType:  ludo.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			SeatColor:   ludo.ColorRed,
			IsHost:      true,
			IsBot:       false,
			Ready:       true,
			Connected:   true,
		}},
		Version:   1,
		CreatedAt: now,
		StartedAt: now,
		UpdatedAt: now,
	}
	if isSolo {
		newRoom.Version = 0
	}
	newRoom.presence.initPlayer(callerID, now)
	mgr.byID[newID] = newRoom
	mgr.byCode[newCode] = newRoom
	mgr.mu.Unlock()

	if isSolo {
		newRoom.mu.Lock()
		targetTotal := 1 + newRoom.RequestedAI
		if targetTotal < ludo.MinPlayers {
			targetTotal = newRoom.MaxPlayers
		}
		if targetTotal > newRoom.MaxPlayers {
			targetTotal = newRoom.MaxPlayers
		}
		appendLudoBotsLocked(newRoom, targetTotal)
		if startErr := startLudoGameLocked(r.Context(), st, mgr, newRoom); startErr != nil {
			newRoom.closeLocked("deleted")
			newRoom.mu.Unlock()
			oldRoom.mu.Unlock()
			mgr.deleteRoom(newRoom)
			startErr.WriteResponse(w)
			return
		}
		newSnap := newRoom.snapshotLocked(callerID)
		newRoom.mu.Unlock()

		oldRoom.RematchRoomID = &newID
		oldRoom.markLeftFinishedLocked(callerID, now)
		oldRoom.Version++
		oldRoom.UpdatedAt = now
		oldVer := oldRoom.Version
		oldRoom.mu.Unlock()

		publishMinigameWakeup(st, oldRoom.ID, oldVer, "rematch", newID.String())
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, ludoRematchResponse{
			RematchRoomID: newID.String(),
			Room:          newSnap,
		})
		return
	}

	newRoom.mu.Lock()
	newSnap := newRoom.snapshotLocked(callerID)
	newRoom.mu.Unlock()

	oldRoom.RematchRoomID = &newID
	oldRoom.markLeftFinishedLocked(callerID, now)
	oldRoom.Version++
	oldRoom.UpdatedAt = now
	oldVer := oldRoom.Version
	oldRoom.mu.Unlock()

	publishMinigameWakeup(st, oldRoom.ID, oldVer, "rematch", newID.String())
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, ludoRematchResponse{
		RematchRoomID: newID.String(),
		Room:          newSnap,
	})
}
