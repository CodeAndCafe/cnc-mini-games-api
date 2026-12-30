package minigamehandler

import (
	"fmt"
	"net/http"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

type monopolyRematchResponse struct {
	RematchRoomID string          `json:"rematchRoomId"`
	Room          RoomSnapshotDTO `json:"room"`
}

type gunnyRematchResponse struct {
	RematchRoomID string               `json:"rematchRoomId"`
	Room          GunnyRoomSnapshotDTO `json:"room"`
}

type unoRematchResponse struct {
	RematchRoomID string             `json:"rematchRoomId"`
	Room          UnoRoomSnapshotDTO `json:"room"`
}

type kittensRematchResponse struct {
	RematchRoomID string                 `json:"rematchRoomId"`
	Room          KittensRoomSnapshotDTO `json:"room"`
}

// POST /api/minigames/monopoly/rooms/{id}/rematch
func rematchMonopolyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "mg:room:rematch", redisclient.ClientIP(r), 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := managerForState(st)
	oldRoom := mgr.getRoom(r.PathValue("id"))
	if oldRoom == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	oldRoom.mu.Lock()
	if oldRoom.closed {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi").WriteResponse(w)
		return
	}
	oldRoom.touchSeatedPlayerLocked(callerID, now)
	var callerSeat *RoomPlayerSummaryDTO
	humanCount := 0
	for i := range oldRoom.Players {
		if oldRoom.Players[i].PlayerType != monopoly.PlayerTypeBot {
			humanCount++
		}
		if oldRoom.Players[i].ID == callerID {
			cp := oldRoom.Players[i]
			callerSeat = &cp
		}
	}
	isAuthorized := oldRoom.HostPlayerID == callerID || (callerSeat != nil && callerSeat.PlayerType != monopoly.PlayerTypeBot)
	if !isAuthorized {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ người chơi trong phòng mới có thể tái đấu").WriteResponse(w)
		return
	}
	if oldRoom.Status != "finished" {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván đấu chưa kết thúc nên chưa thể tái đấu").WriteResponse(w)
		return
	}

	// Idempotent convergence if another player already created the rematch room,
	// plus sole-host waiting-room cleanup before allocating a new rematch room.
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
							if succ.Players[i].PlayerType != monopoly.PlayerTypeBot {
								succ.Players[i].Connected = true
							}
							alreadySeated = true
							break
						}
					}
					joined := false
					if !alreadySeated && succ.Status == "waiting" && len(succ.Players) < succ.MaxPlayers {
						prefTok := monopoly.TokenID("")
						if callerSeat != nil {
							prefTok = callerSeat.TokenID
						}
						succ.Players = append(succ.Players, RoomPlayerSummaryDTO{
							ID:          callerID,
							PlayerType:  monopoly.PlayerType(ident.PlayerType),
							PlayerID:    &callerID,
							DisplayName: ident.DisplayName,
							Username:    optStringPtr(ident.Username),
							AvatarURL:   optStringPtr(ident.AvatarURL),
							AvatarSeed:  optStringPtr(ident.AvatarSeed),
							TokenID:     pickUnusedToken(succ.Players, prefTok),
							IsHost:      false,
							Ready:       true,
							Connected:   true,
						})
						succ.presence.initPlayer(callerID, now)
						succ.Version++
						succ.UpdatedAt = now
						joined = true
					}
					snap := succ.snapshotLockedFor(callerID)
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
					apperr.WriteExpressJSON(w, http.StatusOK, monopolyRematchResponse{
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi").WriteResponse(w)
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi").WriteResponse(w)
				return
			}
			continue
		}
		break
	}

	isSolo := oldRoom.WireMode == "solo_ai" || (oldRoom.Mode == monopoly.ModeSoloAI && humanCount <= 1)
	prefTok := monopoly.TokenID("")
	if callerSeat != nil {
		prefTok = callerSeat.TokenID
	}

	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	newID := base.GenerateUUID()
	newCode := mgr.allocateUniqueCodeLocked()
	now = time.Now().UTC()
	newRoom := &monopolyRoom{
		ID:            newID,
		Code:          newCode,
		Name:          fmt.Sprintf("Bàn Tỷ Phú %s", newCode),
		HostPlayerID:  callerID,
		Status:        "waiting",
		Mode:          oldRoom.Mode,
		WireMode:      oldRoom.WireMode,
		Rules:         oldRoom.Rules,
		MaxPlayers:    oldRoom.MaxPlayers,
		IsPrivate:     oldRoom.IsPrivate,
		Password:      oldRoom.Password,
		RequestedBots: oldRoom.RequestedBots,
		BotDifficulty: oldRoom.BotDifficulty,
		Players: []RoomPlayerSummaryDTO{{
			ID:          callerID,
			PlayerType:  monopoly.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			TokenID:     pickUnusedToken(nil, prefTok),
			IsHost:      true,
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
		newRoom.Version = 0 // startGameLocked increments to version=1
	}
	newRoom.presence.initPlayer(callerID, now)
	mgr.byID[newID] = newRoom
	mgr.byCode[newCode] = newRoom
	mgr.mu.Unlock()

	if isSolo {
		newRoom.mu.Lock()
		botsNeeded := newRoom.RequestedBots
		if botsNeeded <= 0 {
			botsNeeded = newRoom.MaxPlayers - 1
		}
		appendBotsLocked(newRoom, botsNeeded)
		if startErr := startGameLocked(r.Context(), st, newRoom); startErr != nil {
			newRoom.closed = true
			newRoom.presence.clear()
			newRoom.mu.Unlock()
			oldRoom.mu.Unlock()
			mgr.deleteRoom(newRoom)
			startErr.WriteResponse(w)
			return
		}
		newSnap := newRoom.snapshotLockedFor(callerID)
		newRoom.mu.Unlock()

		oldRoom.RematchRoomID = &newID
		oldRoom.markLeftFinishedLocked(callerID, now)
		oldRoom.Version++
		oldRoom.UpdatedAt = now
		oldVer := oldRoom.Version
		oldRoom.mu.Unlock()

		publishMinigameWakeup(st, oldRoom.ID, oldVer, "rematch", newID.String())
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, monopolyRematchResponse{
			RematchRoomID: newID.String(),
			Room:          newSnap,
		})
		return
	}

	newRoom.mu.Lock()
	newSnap := newRoom.snapshotLockedFor(callerID)
	newRoom.mu.Unlock()

	oldRoom.RematchRoomID = &newID
	oldRoom.markLeftFinishedLocked(callerID, now)
	oldRoom.Version++
	oldRoom.UpdatedAt = now
	oldVer := oldRoom.Version
	oldRoom.mu.Unlock()

	publishMinigameWakeup(st, oldRoom.ID, oldVer, "rematch", newID.String())
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, monopolyRematchResponse{
		RematchRoomID: newID.String(),
		Room:          newSnap,
	})
}

// POST /api/minigames/gunny/rooms/{id}/rematch
func rematchGunnyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "mg:gunny:room:rematch", redisclient.ClientIP(r), 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := gunnyManagerForState(st)
	oldRoom := mgr.getRoom(r.PathValue("id"))
	if oldRoom == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	oldRoom.mu.Lock()
	if oldRoom.closed {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}
	oldRoom.touchSeatedPlayerLocked(callerID, now)
	var callerSeat *GunnyRoomPlayerSummaryDTO
	humanCount := 0
	botCount := 0
	for i := range oldRoom.Players {
		if oldRoom.Players[i].IsBot {
			botCount++
		} else {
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
		apperr.StatusMessage(http.StatusForbidden, "Chỉ xạ thủ trong phòng mới có thể tái đấu").WriteResponse(w)
		return
	}
	if oldRoom.Status != "finished" {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Trận đấu chưa kết thúc nên chưa thể tái đấu").WriteResponse(w)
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
						wID := gunny.WeaponLuudan
						aID := gunny.AvatarRanger
						team := balancedGunnyTeam(succ.Players, succ.Mode, succ.PvPFormat)
						if callerSeat != nil {
							if gunny.IsValidWeaponID(callerSeat.WeaponID) {
								wID = callerSeat.WeaponID
							}
							if gunny.IsValidAvatarID(callerSeat.AvatarID) {
								aID = callerSeat.AvatarID
							}
							if succ.Mode == gunny.ModeBossRaid {
								team = 1
							}
						}
						succ.Players = append(succ.Players, GunnyRoomPlayerSummaryDTO{
							ID:          callerID,
							PlayerType:  gunny.PlayerType(ident.PlayerType),
							PlayerID:    &callerID,
							DisplayName: ident.DisplayName,
							Username:    optStringPtr(ident.Username),
							AvatarURL:   optStringPtr(ident.AvatarURL),
							AvatarSeed:  optStringPtr(ident.AvatarSeed),
							Team:        team,
							WeaponID:    wID,
							AvatarID:    aID,
							IsHost:      false,
							IsBot:       false,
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
					apperr.WriteExpressJSON(w, http.StatusOK, gunnyRematchResponse{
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
				return
			}
			continue
		}
		break
	}

	isSolo := oldRoom.Mode == gunny.ModeSoloPvP || (oldRoom.Mode == gunny.ModeBossRaid && humanCount <= 1)
	wID := gunny.WeaponLuudan
	aID := gunny.AvatarKnight
	if callerSeat != nil {
		if gunny.IsValidWeaponID(callerSeat.WeaponID) {
			wID = callerSeat.WeaponID
		}
		if gunny.IsValidAvatarID(callerSeat.AvatarID) {
			aID = callerSeat.AvatarID
		}
	}

	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi Gunny đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	newID := base.GenerateUUID()
	newCode := mgr.allocateUniqueCodeLocked()
	now = time.Now().UTC()
	newRoom := &gunnyRoom{
		ID:            newID,
		Code:          newCode,
		Name:          fmt.Sprintf("Đấu Trường Gunny %s", newCode),
		HostActorID:   callerID,
		Status:        "waiting",
		Mode:          oldRoom.Mode,
		PvPFormat:     oldRoom.PvPFormat,
		PvEMode:       oldRoom.PvEMode,
		BossRushCount: oldRoom.BossRushCount,
		AllyBotCount:  oldRoom.AllyBotCount,
		MapID:         oldRoom.MapID,
		BossID:        oldRoom.BossID,
		MaxPlayers:    oldRoom.MaxPlayers,
		IsPrivate:     oldRoom.IsPrivate,
		IsSoloAI:      oldRoom.IsSoloAI,
		Password:      oldRoom.Password,
		BotDifficulty: oldRoom.BotDifficulty,
		Players: []GunnyRoomPlayerSummaryDTO{{
			ID:          callerID,
			PlayerType:  gunny.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			Team:        1,
			WeaponID:    wID,
			AvatarID:    aID,
			IsHost:      true,
			IsBot:       false,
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
		newRoom.Version = 0 // startGunnyGameLocked increments to version=1
	}
	newRoom.presence.initPlayer(callerID, now)
	mgr.byID[newID] = newRoom
	mgr.byCode[newCode] = newRoom
	mgr.mu.Unlock()

	if isSolo {
		newRoom.mu.Lock()
		if newRoom.Mode == gunny.ModeSoloPvP {
			appendGunnyBotsLocked(newRoom, newRoom.MaxPlayers)
		} else if newRoom.Mode == gunny.ModeBossRaid && botCount > 0 && newRoom.MaxPlayers >= 2 {
			target := 1 + botCount
			if target > newRoom.MaxPlayers {
				target = newRoom.MaxPlayers
			}
			appendGunnyBotsLocked(newRoom, target)
		}
		if startErr := startGunnyGameLocked(r.Context(), st, newRoom); startErr != nil {
			newRoom.closed = true
			newRoom.presence.clear()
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
		apperr.WriteExpressJSON(w, http.StatusOK, gunnyRematchResponse{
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
	apperr.WriteExpressJSON(w, http.StatusOK, gunnyRematchResponse{
		RematchRoomID: newID.String(),
		Room:          newSnap,
	})
}
