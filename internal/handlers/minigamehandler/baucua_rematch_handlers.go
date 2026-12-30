package minigamehandler

import (
	"fmt"
	"net/http"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// POST /api/minigames/baucua/rooms/{id}/rematch
func rematchBauCuaRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:room:rematch", 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := bauCuaManagerForState(st)
	oldRoom := mgr.getRoom(r.PathValue("id"))
	if oldRoom == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()
	oldRoom.mu.Lock()
	if oldRoom.closed {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	oldRoom.touchSeatedPlayerLocked(callerID, now)

	isAuthorized := oldRoom.HostActorID == callerID
	for i := range oldRoom.Players {
		if oldRoom.Players[i].ID == callerID && !oldRoom.Players[i].IsBot {
			isAuthorized = true
			break
		}
	}
	if !isAuthorized {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ người chơi trong phòng Bầu Cua mới có thể tái đấu").WriteResponse(w)
		return
	}
	if oldRoom.Status != "finished" {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván Bầu Cua chưa kết thúc nên chưa thể tái đấu").WriteResponse(w)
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
						succ.Players = append(succ.Players, BauCuaRoomPlayerSummaryDTO{
							ID:          callerID,
							SeatIndex:   len(succ.Players),
							PlayerType:  baucua.PlayerType(ident.PlayerType),
							PlayerID:    &callerID,
							DisplayName: ident.DisplayName,
							Username:    optStringPtr(ident.Username),
							AvatarURL:   optStringPtr(ident.AvatarURL),
							AvatarSeed:  optStringPtr(ident.AvatarSeed),
							IsHost:      false,
							IsBot:       false,
							Ready:       true,
							Connected:   true,
						})
						succ.presence.initPlayer(callerID, now)
						succ.bumpVersionAndTouchLocked(now)
						joined = true
					}
					snap := succ.snapshotLocked(callerID)
					succ.mu.Unlock()
					oldRoom.mu.Lock()
					if !oldRoom.closed {
						oldRoom.markLeftFinishedLocked(callerID, now)
					}
					oldRoom.mu.Unlock()
					if joined || reconnected {
						publishMinigameWakeup(st, succ.ID, snap.Version, "state_update", "")
					} else {
						notifyLobbyChanged(st)
					}
					apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
					apperr.WriteExpressJSON(w, http.StatusOK, bauCuaRematchResponse{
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
				return
			}
			continue
		}
		break
	}

	// Create successor room carrying forward mode/settings and caller as host.
	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng Bầu Cua đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	newID := base.GenerateUUID()
	newCode := mgr.allocateUniqueCodeLocked()
	newRoom := &bauCuaRoom{
		ID:           newID,
		Code:         newCode,
		Name:         fmt.Sprintf("Tái Đấu Bầu Cua %s", newCode),
		HostActorID:  callerID,
		Status:       "waiting",
		Mode:         oldRoom.Mode,
		MaxPlayers:   oldRoom.MaxPlayers,
		IsPrivate:    oldRoom.IsPrivate,
		Password:     oldRoom.Password,
		IsSoloAI:     oldRoom.IsSoloAI,
		BotFill:      oldRoom.BotFill,
		RequestedAI:  oldRoom.RequestedAI,
		AIDifficulty: oldRoom.AIDifficulty,
		Players: []BauCuaRoomPlayerSummaryDTO{{
			ID:          callerID,
			SeatIndex:   0,
			PlayerType:  baucua.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			IsHost:      true,
			IsBot:       false,
			Ready:       true,
			Connected:   true,
		}},
		Version:   1,
		CreatedAt: now,
		UpdatedAt: now,
	}
	newRoom.presence.initPlayer(callerID, now)
	mgr.byID[newID] = newRoom
	mgr.byCode[newCode] = newRoom
	mgr.mu.Unlock()

	oldRoom.RematchRoomID = &newID
	oldRoom.markLeftFinishedLocked(callerID, now)
	oldRoom.bumpVersionAndTouchLocked(now)
	oldVer := oldRoom.Version
	oldID := oldRoom.ID
	oldRoom.mu.Unlock()

	publishMinigameWakeup(st, oldID, oldVer, "rematch", newID.String())

	newRoom.mu.RLock()
	snap := newRoom.snapshotLocked(callerID)
	newRoom.mu.RUnlock()

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bauCuaRematchResponse{
		RematchRoomID: newID.String(),
		Room:          snap,
	})
}
