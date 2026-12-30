package minigamehandler

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/skygarden"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// POST /api/minigames/skygarden/rooms/{id}/rematch
func rematchSkyGardenRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:room:rematch", 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := skyGardenManagerForState(st)
	oldRoom := mgr.getRoom(r.PathValue("id"))
	if oldRoom == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()
	oldRoom.mu.Lock()
	if oldRoom.closed {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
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
		apperr.StatusMessage(http.StatusForbidden, "Chỉ người chơi trong phòng Vườn Mây mới có thể tái đấu").WriteResponse(w)
		return
	}
	if oldRoom.Status != "finished" {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván Vườn Mây chưa kết thúc nên chưa thể tái đấu").WriteResponse(w)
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
						succ.Players = append(succ.Players, SkyGardenRoomPlayerSummaryDTO{
							ID:          callerID,
							SeatIndex:   len(succ.Players),
							PlayerType:  skygarden.PlayerType(ident.PlayerType),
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
					apperr.WriteExpressJSON(w, http.StatusOK, skyGardenRematchResponse{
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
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
				apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
				return
			}
			continue
		}
		break
	}

	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng Vườn Mây đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	newID := base.GenerateUUID()
	newCode := mgr.allocateUniqueCodeLocked()
	newRoom := &skyGardenRoom{
		ID:               newID,
		Code:             newCode,
		Name:             fmt.Sprintf("Tái Đấu Vườn Mây %s", newCode),
		HostActorID:      callerID,
		Status:           "waiting",
		Mode:             oldRoom.Mode,
		MaxPlayers:       oldRoom.MaxPlayers,
		IsPrivate:        oldRoom.IsPrivate,
		Password:         oldRoom.Password,
		IsSoloAI:         oldRoom.IsSoloAI,
		BotFill:          oldRoom.BotFill,
		RequestedAI:      oldRoom.RequestedAI,
		AIDifficulty:     oldRoom.AIDifficulty,
		MatchDurationSec: oldRoom.MatchDurationSec,
		Players: []SkyGardenRoomPlayerSummaryDTO{{
			ID:          callerID,
			SeatIndex:   0,
			PlayerType:  skygarden.PlayerType(ident.PlayerType),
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
		StartedAt: now,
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
	oldRoomID := oldRoom.ID
	oldRoom.mu.Unlock()

	newRoom.mu.RLock()
	snap := newRoom.snapshotLocked(callerID)
	newRoom.mu.RUnlock()

	publishMinigameWakeup(st, oldRoomID, oldVer, "state_update", "")
	publishMinigameWakeup(st, newRoom.ID, snap.Version, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenRematchResponse{
		RematchRoomID: newID.String(),
		Room:          snap,
	})
}

// POST /api/minigames/skygarden/rooms/{id}/ready
func readySkyGardenRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleReadyManagedRoom(w, r, st, "mg:skygarden:room:ready", "Không tìm thấy phòng chơi Vườn Mây", "state_update",
		&skyGardenManagerForState(st).roomIndex,
		func(rm *skyGardenRoom, callerID string, ready *bool) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == callerID && !rm.Players[i].IsBot {
					if ready != nil {
						rm.Players[i].Ready = *ready
					} else {
						rm.Players[i].Ready = !rm.Players[i].Ready
					}
					return true
				}
			}
			return false
		},
		func(rm *skyGardenRoom, callerID string) SkyGardenRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

// POST /api/minigames/skygarden/rooms/{id}/kick
func kickSkyGardenRoomPlayer(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleKickManagedRoom(w, r, st, "mg:skygarden:room:kick", "Không tìm thấy phòng chơi Vườn Mây",
		&skyGardenManagerForState(st).roomIndex,
		func(rm *skyGardenRoom, targetID string) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == targetID {
					rm.Players = append(rm.Players[:i], rm.Players[i+1:]...)
					for j := range rm.Players {
						rm.Players[j].SeatIndex = j
					}
					return true
				}
			}
			return false
		},
		func(rm *skyGardenRoom, callerID string) SkyGardenRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

// POST /api/minigames/skygarden/rooms/quick-join
func quickJoinSkyGardenRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:room:quickjoin", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := decodeOptionalJSON[quickJoinRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	mgr := skyGardenManagerForState(st)
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()
	var prefMode skygarden.Mode
	if raw := strings.ToLower(strings.TrimSpace(body.Mode)); raw != "" {
		prefMode = skygarden.ParseMode(raw, skygarden.ModeHarvestFestival)
	}

	var cands []quickJoinCandidate[*skyGardenRoom]
	for _, rm := range mgr.roomIndex.snapshotList() {
		rm.mu.Lock()
		if rm.closed || rm.Status != "waiting" {
			rm.mu.Unlock()
			continue
		}
		if rm.isSeatedHumanLocked(callerID) {
			reconnected := rm.touchSeatedPlayerLocked(callerID, now)
			rm.setConnectedLocked(callerID, true)
			snap := rm.snapshotLocked(callerID)
			rm.mu.Unlock()
			if reconnected {
				publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		if !rm.IsPrivate && !rm.IsSoloAI && rm.Password == "" && len(rm.Players) < rm.MaxPlayers {
			cands = append(cands, quickJoinCandidate[*skyGardenRoom]{
				room:       rm,
				modeMatch:  prefMode != "" && rm.Mode == prefMode,
				humanCount: len(rm.humanIDsLocked()),
				createdAt:  rm.CreatedAt,
			})
		}
		rm.mu.Unlock()
	}

	sortQuickJoinCandidates(cands)
	for _, c := range cands {
		rm := c.room
		rm.mu.Lock()
		if rm.closed || rm.Status != "waiting" || rm.IsPrivate || rm.IsSoloAI || rm.Password != "" || len(rm.Players) >= rm.MaxPlayers {
			rm.mu.Unlock()
			continue
		}
		rm.Players = append(rm.Players, SkyGardenRoomPlayerSummaryDTO{
			ID:          callerID,
			SeatIndex:   len(rm.Players),
			PlayerType:  skygarden.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			IsHost:      false,
			IsBot:       false,
			Ready:       false,
			Connected:   true,
		})
		rm.presence.initPlayer(callerID, now)
		rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
		writeQuickJoinSuccess(w, http.StatusOK, snap, false)
		return
	}

	if !body.CreateIfNone {
		writeLobbyErrorJSON(w, http.StatusNotFound, quickJoinNotFoundMsg)
		return
	}

	mode := prefMode
	if mode == "" {
		mode = skygarden.ModeHarvestFestival
	}
	maxPlayers := body.MaxPlayers
	if maxPlayers < skygarden.MinRoomPlayers {
		maxPlayers = skygarden.MaxRoomPlayers
	}
	if maxPlayers > skygarden.MaxRoomPlayers {
		maxPlayers = skygarden.MaxRoomPlayers
	}

	mgr.deleteSoleHostWaitingRooms(st, callerID)
	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng Vườn Mây đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	rm := &skyGardenRoom{
		ID:               roomID,
		Code:             code,
		Name:             fmt.Sprintf("Vườn Mây %s", code),
		HostActorID:      callerID,
		Status:           "waiting",
		Mode:             mode,
		MaxPlayers:       maxPlayers,
		AIDifficulty:     skygarden.AIMedium,
		MatchDurationSec: skygarden.DefaultMatchSec,
		Players: []SkyGardenRoomPlayerSummaryDTO{{
			ID:          callerID,
			SeatIndex:   0,
			PlayerType:  skygarden.PlayerType(ident.PlayerType),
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
		StartedAt: now,
		UpdatedAt: now,
	}
	rm.presence.initPlayer(callerID, now)
	mgr.byID[roomID] = rm
	mgr.byCode[code] = rm
	mgr.mu.Unlock()

	rm.mu.RLock()
	snap := rm.snapshotLocked(callerID)
	rm.mu.RUnlock()
	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	writeQuickJoinSuccess(w, http.StatusCreated, snap, true)
}
