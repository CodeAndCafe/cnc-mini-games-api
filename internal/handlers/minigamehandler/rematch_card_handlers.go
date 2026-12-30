package minigamehandler

import (
	"fmt"
	"net/http"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/kittens"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/uno"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// POST /api/minigames/uno/rooms/{id}/rematch
func rematchUnoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "mg:uno:room:rematch", redisclient.ClientIP(r), 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := unoManagerForState(st)
	oldRoom := mgr.getRoom(r.PathValue("id"))
	if oldRoom == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi UNO").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	oldRoom.mu.Lock()
	if oldRoom.closed {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi UNO").WriteResponse(w)
		return
	}
	oldRoom.touchSeatedPlayerLocked(callerID, now)
	var callerSeat *UnoRoomPlayerSummaryDTO
	humanCount := 0
	for i := range oldRoom.Players {
		if !oldRoom.Players[i].IsAI {
			humanCount++
		}
		if oldRoom.Players[i].ID == callerID {
			cp := oldRoom.Players[i]
			callerSeat = &cp
		}
	}
	isAuthorized := oldRoom.HostActorID == callerID || (callerSeat != nil && !callerSeat.IsAI)
	if !isAuthorized {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ người chơi trong phòng UNO mới có thể tái đấu").WriteResponse(w)
		return
	}
	if oldRoom.Status != "finished" {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván đấu UNO chưa kết thúc nên chưa thể tái đấu").WriteResponse(w)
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
							if !succ.Players[i].IsAI {
								succ.Players[i].Connected = true
							}
							alreadySeated = true
							break
						}
					}
					joined := false
					if !alreadySeated && succ.Status == "waiting" && len(succ.Players) < succ.MaxPlayers {
						prefAv := uno.AvatarID("")
						if callerSeat != nil {
							prefAv = callerSeat.AvatarID
						}
						succ.Players = append(succ.Players, UnoRoomPlayerSummaryDTO{
							ID:          callerID,
							SeatIndex:   len(succ.Players),
							PlayerType:  uno.PlayerType(ident.PlayerType),
							PlayerID:    &callerID,
							DisplayName: ident.DisplayName,
							Username:    optStringPtr(ident.Username),
							AvatarURL:   optStringPtr(ident.AvatarURL),
							AvatarSeed:  optStringPtr(ident.AvatarSeed),
							AvatarID:    pickUnusedUnoAvatar(succ.Players, prefAv),
							IsHost:      false,
							IsAI:        false,
							Ready:       true,
							Connected:   true,
						})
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
					apperr.WriteExpressJSON(w, http.StatusOK, unoRematchResponse{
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi UNO").WriteResponse(w)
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi UNO").WriteResponse(w)
				return
			}
			continue
		}
		break
	}

	isSolo := oldRoom.IsSoloAI || humanCount <= 1
	prefAv := uno.AvatarFox
	if callerSeat != nil && uno.IsValidAvatarID(callerSeat.AvatarID) {
		prefAv = callerSeat.AvatarID
	}

	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi UNO đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	newID := base.GenerateUUID()
	newCode := mgr.allocateUniqueCodeLocked()
	now = time.Now().UTC()
	newRoom := &unoRoom{
		ID:           newID,
		Code:         newCode,
		Name:         fmt.Sprintf("Bàn UNO %s", newCode),
		HostActorID:  callerID,
		Status:       "waiting",
		Mode:         oldRoom.Mode,
		Rules:        oldRoom.Rules,
		TableTheme:   oldRoom.TableTheme,
		MaxPlayers:   oldRoom.MaxPlayers,
		IsPrivate:    oldRoom.IsPrivate,
		Password:     oldRoom.Password,
		IsSoloAI:     oldRoom.IsSoloAI,
		RequestedAI:  oldRoom.RequestedAI,
		AIDifficulty: oldRoom.AIDifficulty,
		Players: []UnoRoomPlayerSummaryDTO{{
			ID:          callerID,
			SeatIndex:   0,
			PlayerType:  uno.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			AvatarID:    prefAv,
			IsHost:      true,
			IsAI:        false,
			Ready:       true,
			Connected:   true,
		}},
		Version:       1,
		CreatedAt:     now,
		StartedAt:     now,
		TurnStartedAt: now,
		UpdatedAt:     now,
	}
	if isSolo {
		newRoom.Version = 0 // startUnoGameLocked increments to version=1
	}
	newRoom.presence.initPlayer(callerID, now)
	mgr.byID[newID] = newRoom
	mgr.byCode[newCode] = newRoom
	mgr.mu.Unlock()

	if isSolo {
		newRoom.mu.Lock()
		targetTotal := 1 + newRoom.RequestedAI
		if targetTotal < uno.MinPlayers {
			targetTotal = newRoom.MaxPlayers
		}
		if targetTotal > newRoom.MaxPlayers {
			targetTotal = newRoom.MaxPlayers
		}
		appendUnoBotsLocked(newRoom, targetTotal)
		if startErr := startUnoGameLocked(r.Context(), st, newRoom); startErr != nil {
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
		apperr.WriteExpressJSON(w, http.StatusOK, unoRematchResponse{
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
	apperr.WriteExpressJSON(w, http.StatusOK, unoRematchResponse{
		RematchRoomID: newID.String(),
		Room:          newSnap,
	})
}

// POST /api/minigames/kittens/rooms/{id}/rematch
func rematchKittensRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "mg:kittens:room:rematch", redisclient.ClientIP(r), 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := kittensManagerForState(st)
	oldRoom := mgr.getRoom(r.PathValue("id"))
	if oldRoom == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Mèo Nổ").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	oldRoom.mu.Lock()
	if oldRoom.closed {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Mèo Nổ").WriteResponse(w)
		return
	}
	oldRoom.touchSeatedPlayerLocked(callerID, now)
	var callerSeat *KittensRoomPlayerSummaryDTO
	humanCount := 0
	for i := range oldRoom.Players {
		if !oldRoom.Players[i].IsAI {
			humanCount++
		}
		if oldRoom.Players[i].ID == callerID {
			cp := oldRoom.Players[i]
			callerSeat = &cp
		}
	}
	isAuthorized := oldRoom.HostActorID == callerID || (callerSeat != nil && !callerSeat.IsAI)
	if !isAuthorized {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ người chơi trong phòng Mèo Nổ mới có thể tái đấu").WriteResponse(w)
		return
	}
	if oldRoom.Status != "finished" {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván đấu Mèo Nổ chưa kết thúc nên chưa thể tái đấu").WriteResponse(w)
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
							if !succ.Players[i].IsAI {
								succ.Players[i].Connected = true
							}
							alreadySeated = true
							break
						}
					}
					joined := false
					if !alreadySeated && succ.Status == "waiting" && len(succ.Players) < succ.MaxPlayers {
						prefAv := kittens.AvatarID("")
						if callerSeat != nil {
							prefAv = callerSeat.AvatarID
						}
						succ.Players = append(succ.Players, KittensRoomPlayerSummaryDTO{
							ID:          callerID,
							SeatIndex:   len(succ.Players),
							PlayerType:  kittens.PlayerType(ident.PlayerType),
							PlayerID:    &callerID,
							DisplayName: ident.DisplayName,
							Username:    optStringPtr(ident.Username),
							AvatarURL:   optStringPtr(ident.AvatarURL),
							AvatarSeed:  optStringPtr(ident.AvatarSeed),
							AvatarID:    pickUnusedKittensAvatar(succ.Players, prefAv),
							IsHost:      false,
							IsAI:        false,
							Ready:       true,
							Connected:   true,
						})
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
					apperr.WriteExpressJSON(w, http.StatusOK, kittensRematchResponse{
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Mèo Nổ").WriteResponse(w)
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Mèo Nổ").WriteResponse(w)
				return
			}
			continue
		}
		break
	}

	isSolo := oldRoom.IsSoloAI || humanCount <= 1
	prefAv := kittens.AvatarBomber
	if callerSeat != nil && kittens.IsValidAvatarID(callerSeat.AvatarID) {
		prefAv = callerSeat.AvatarID
	}

	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi Mèo Nổ đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	newID := base.GenerateUUID()
	newCode := mgr.allocateUniqueCodeLocked()
	now = time.Now().UTC()
	newRoom := &kittensRoom{
		ID:             newID,
		Code:           newCode,
		Name:           fmt.Sprintf("Bàn Mèo Nổ %s", newCode),
		HostActorID:    callerID,
		Status:         "waiting",
		Mode:           oldRoom.Mode,
		TableTheme:     oldRoom.TableTheme,
		MaxPlayers:     oldRoom.MaxPlayers,
		TurnTimeoutSec: oldRoom.TurnTimeoutSec,
		NopeWindowMs:   oldRoom.NopeWindowMs,
		IsPrivate:      oldRoom.IsPrivate,
		Password:       oldRoom.Password,
		IsSoloAI:       oldRoom.IsSoloAI,
		RequestedAI:    oldRoom.RequestedAI,
		AIDifficulty:   oldRoom.AIDifficulty,
		Players: []KittensRoomPlayerSummaryDTO{{
			ID:          callerID,
			SeatIndex:   0,
			PlayerType:  kittens.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			AvatarID:    prefAv,
			IsHost:      true,
			IsAI:        false,
			Ready:       true,
			Connected:   true,
		}},
		Version:       1,
		CreatedAt:     now,
		StartedAt:     now,
		TurnStartedAt: now,
		UpdatedAt:     now,
	}
	if isSolo {
		newRoom.Version = 0 // startKittensGameLocked increments to version=1
	}
	newRoom.presence.initPlayer(callerID, now)
	mgr.byID[newID] = newRoom
	mgr.byCode[newCode] = newRoom
	mgr.mu.Unlock()

	if isSolo {
		newRoom.mu.Lock()
		targetTotal := 1 + newRoom.RequestedAI
		if targetTotal < kittens.MinPlayers {
			targetTotal = newRoom.MaxPlayers
		}
		if targetTotal > newRoom.MaxPlayers {
			targetTotal = newRoom.MaxPlayers
		}
		appendKittensBotsLocked(newRoom, targetTotal)
		if startErr := startKittensGameLocked(r.Context(), st, newRoom); startErr != nil {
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
		apperr.WriteExpressJSON(w, http.StatusOK, kittensRematchResponse{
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
	apperr.WriteExpressJSON(w, http.StatusOK, kittensRematchResponse{
		RematchRoomID: newID.String(),
		Room:          newSnap,
	})
}
