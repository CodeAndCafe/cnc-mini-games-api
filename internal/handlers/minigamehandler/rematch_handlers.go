package minigamehandler

import (
	"fmt"
	"net/http"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/kittens"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/uno"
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
	oldRoom.mu.Lock()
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

	// Idempotent convergence if another player already created the rematch room.
	if oldRoom.RematchRoomID != nil {
		existingID := *oldRoom.RematchRoomID
		oldRoom.mu.Unlock()
		if succ := mgr.getRoom(existingID.String()); succ != nil {
			succ.mu.Lock()
			alreadySeated := false
			for i := range succ.Players {
				if succ.Players[i].ID == callerID {
					succ.Players[i].Connected = true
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
				succ.Version++
				succ.UpdatedAt = time.Now().UTC()
				joined = true
			}
			snap := succ.snapshotLocked()
			succVer := succ.Version
			succ.mu.Unlock()
			if joined {
				publishMinigameWakeup(st, succ.ID, succVer, "state_update", "")
			}
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, monopolyRematchResponse{
				RematchRoomID: succ.ID.String(),
				Room:          snap,
			})
			return
		}
		oldRoom.mu.Lock()
		oldRoom.RematchRoomID = nil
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
	now := time.Now().UTC()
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
			newRoom.mu.Unlock()
			oldRoom.mu.Unlock()
			mgr.deleteRoom(newRoom)
			startErr.WriteResponse(w)
			return
		}
		newSnap := newRoom.snapshotLocked()
		newRoom.mu.Unlock()

		oldRoom.RematchRoomID = &newID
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
	newSnap := newRoom.snapshotLocked()
	newRoom.mu.Unlock()

	oldRoom.RematchRoomID = &newID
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
	oldRoom.mu.Lock()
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

	if oldRoom.RematchRoomID != nil {
		existingID := *oldRoom.RematchRoomID
		oldRoom.mu.Unlock()
		if succ := mgr.getRoom(existingID.String()); succ != nil {
			succ.mu.Lock()
			alreadySeated := false
			for i := range succ.Players {
				if succ.Players[i].ID == callerID {
					succ.Players[i].Connected = true
					alreadySeated = true
					break
				}
			}
			joined := false
			if !alreadySeated && succ.Status == "waiting" && len(succ.Players) < succ.MaxPlayers {
				wID := gunny.WeaponLuudan
				aID := gunny.AvatarRanger
				team := balancedGunnyTeam(succ.Players, succ.Mode)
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
				succ.Version++
				succ.UpdatedAt = time.Now().UTC()
				joined = true
			}
			snap := succ.snapshotLocked(callerID)
			succVer := succ.Version
			succ.mu.Unlock()
			if joined {
				publishMinigameWakeup(st, succ.ID, succVer, "state_update", "")
			}
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, gunnyRematchResponse{
				RematchRoomID: succ.ID.String(),
				Room:          snap,
			})
			return
		}
		oldRoom.mu.Lock()
		oldRoom.RematchRoomID = nil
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
	now := time.Now().UTC()
	newRoom := &gunnyRoom{
		ID:            newID,
		Code:          newCode,
		HostActorID:   callerID,
		Status:        "waiting",
		Mode:          oldRoom.Mode,
		MapID:         oldRoom.MapID,
		BossID:        oldRoom.BossID,
		MaxPlayers:    oldRoom.MaxPlayers,
		IsPrivate:     oldRoom.IsPrivate,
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
	mgr.byID[newID] = newRoom
	mgr.byCode[newCode] = newRoom
	mgr.mu.Unlock()

	if isSolo {
		newRoom.mu.Lock()
		if newRoom.Mode == gunny.ModeSoloPvP {
			appendGunnyBotsLocked(newRoom, newRoom.MaxPlayers)
		} else if newRoom.Mode == gunny.ModeBossRaid && botCount > 0 && newRoom.MaxPlayers >= 2 {
			appendGunnyBotsLocked(newRoom, 2)
		}
		if startErr := startGunnyGameLocked(r.Context(), st, newRoom); startErr != nil {
			newRoom.mu.Unlock()
			oldRoom.mu.Unlock()
			mgr.deleteRoom(newRoom)
			startErr.WriteResponse(w)
			return
		}
		newSnap := newRoom.snapshotLocked(callerID)
		newRoom.mu.Unlock()

		oldRoom.RematchRoomID = &newID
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
	oldRoom.mu.Lock()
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

	if oldRoom.RematchRoomID != nil {
		existingID := *oldRoom.RematchRoomID
		oldRoom.mu.Unlock()
		if succ := mgr.getRoom(existingID.String()); succ != nil {
			succ.mu.Lock()
			alreadySeated := false
			for i := range succ.Players {
				if succ.Players[i].ID == callerID {
					succ.Players[i].Connected = true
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
				succ.Version++
				succ.UpdatedAt = time.Now().UTC()
				joined = true
			}
			snap := succ.snapshotLocked(callerID)
			succVer := succ.Version
			succ.mu.Unlock()
			if joined {
				publishMinigameWakeup(st, succ.ID, succVer, "state_update", "")
			}
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, unoRematchResponse{
				RematchRoomID: succ.ID.String(),
				Room:          snap,
			})
			return
		}
		oldRoom.mu.Lock()
		oldRoom.RematchRoomID = nil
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
	now := time.Now().UTC()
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
			newRoom.mu.Unlock()
			oldRoom.mu.Unlock()
			mgr.deleteRoom(newRoom)
			startErr.WriteResponse(w)
			return
		}
		newSnap := newRoom.snapshotLocked(callerID)
		newRoom.mu.Unlock()

		oldRoom.RematchRoomID = &newID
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
	oldRoom.mu.Lock()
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

	if oldRoom.RematchRoomID != nil {
		existingID := *oldRoom.RematchRoomID
		oldRoom.mu.Unlock()
		if succ := mgr.getRoom(existingID.String()); succ != nil {
			succ.mu.Lock()
			alreadySeated := false
			for i := range succ.Players {
				if succ.Players[i].ID == callerID {
					succ.Players[i].Connected = true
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
				succ.Version++
				succ.UpdatedAt = time.Now().UTC()
				joined = true
			}
			snap := succ.snapshotLocked(callerID)
			succVer := succ.Version
			succ.mu.Unlock()
			if joined {
				publishMinigameWakeup(st, succ.ID, succVer, "state_update", "")
			}
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, kittensRematchResponse{
				RematchRoomID: succ.ID.String(),
				Room:          snap,
			})
			return
		}
		oldRoom.mu.Lock()
		oldRoom.RematchRoomID = nil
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
	now := time.Now().UTC()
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
			newRoom.mu.Unlock()
			oldRoom.mu.Unlock()
			mgr.deleteRoom(newRoom)
			startErr.WriteResponse(w)
			return
		}
		newSnap := newRoom.snapshotLocked(callerID)
		newRoom.mu.Unlock()

		oldRoom.RematchRoomID = &newID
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
