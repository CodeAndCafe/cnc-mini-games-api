package minigamehandler

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// POST /api/minigames/{game}/rooms/{id}/rematch
func rematchBoardRoom(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:room:rematch", slug), 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := boardManagerForState(st, slug)
	oldRoom := mgr.getRoom(r.PathValue("id"))
	if oldRoom == nil {
		apperr.StatusMessage(http.StatusNotFound, boardNotFoundMsg(slug)).WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()
	oldRoom.mu.Lock()
	if oldRoom.closed {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, boardNotFoundMsg(slug)).WriteResponse(w)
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
		apperr.StatusMessage(http.StatusForbidden, "Chỉ người chơi trong phòng mới có thể tái đấu").WriteResponse(w)
		return
	}
	if oldRoom.Status != "finished" {
		oldRoom.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván đấu chưa kết thúc nên chưa thể tái đấu").WriteResponse(w)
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
					if !alreadySeated && succ.Status == "waiting" && len(succ.Players) < succ.Config.MaxPlayers {
						seatIdx := len(succ.Players)
						succ.Players = append(succ.Players, BoardRoomPlayerDTO{
							ID:          callerID,
							ActorID:     callerID,
							DisplayName: ident.DisplayName,
							Username:    optStringPtr(ident.Username),
							AvatarURL:   ident.AvatarURL,
							AvatarSeed:  optStringPtr(ident.AvatarSeed),
							PlayerType:  ident.PlayerType,
							IsHost:      false,
							IsBot:       false,
							IsReady:     true,
							Ready:       true,
							SeatIndex:   seatIdx,
							SeatSide:    boardSeatSide(slug, seatIdx),
							TimeLeftMs:  int64(succ.Config.TimeControlSec) * 1000,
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
						publishMinigameWakeup(st, succ.ID, snap.Version, "room_snapshot", "")
					} else {
						notifyLobbyChanged(st)
					}
					apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
					apperr.WriteExpressJSON(w, http.StatusOK, boardRematchResponse{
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
				apperr.StatusMessage(http.StatusNotFound, boardNotFoundMsg(slug)).WriteResponse(w)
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
				apperr.StatusMessage(http.StatusNotFound, boardNotFoundMsg(slug)).WriteResponse(w)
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
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	newID := base.GenerateUUID()
	newCode := mgr.allocateUniqueCodeLocked()
	newRoom := &boardRoom{
		ID:          newID,
		Code:        newCode,
		GameSlug:    slug,
		Name:        fmt.Sprintf("Tái Đấu %s #%s", boardGameTitleVi(slug), newCode),
		HostActorID: callerID,
		Status:      "waiting",
		Config:      oldRoom.Config,
		IsPrivate:   oldRoom.IsPrivate,
		Password:    oldRoom.Password,
		IsSoloAI:    oldRoom.IsSoloAI,
		BotFill:     oldRoom.BotFill,
		RequestedAI: oldRoom.RequestedAI,
		Players: []BoardRoomPlayerDTO{{
			ID:          callerID,
			ActorID:     callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   ident.AvatarURL,
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			PlayerType:  ident.PlayerType,
			IsHost:      true,
			IsBot:       false,
			IsReady:     true,
			Ready:       true,
			SeatIndex:   0,
			SeatSide:    boardSeatSide(slug, 0),
			TimeLeftMs:  int64(oldRoom.Config.TimeControlSec) * 1000,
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

	publishMinigameWakeup(st, oldRoomID, oldVer, "rematch", newID.String())
	publishMinigameWakeup(st, newRoom.ID, snap.Version, "room_snapshot", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, boardRematchResponse{
		RematchRoomID: newID.String(),
		Room:          snap,
	})
}

// POST /api/minigames/{game}/rooms/{id}/leave
func leaveBoardRoom(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:room:leave", slug), 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := boardManagerForState(st, slug)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, boardNotFoundMsg(slug)).WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, boardNotFoundMsg(slug)).WriteResponse(w)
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
		apperr.WriteExpressJSON(w, http.StatusOK, boardLeaveRoomResponse{OK: true, Room: &snap})
		return
	}
	if rm.Status == "waiting" {
		next := make([]BoardRoomPlayerDTO, 0, len(rm.Players))
		for _, p := range rm.Players {
			if p.ID == callerID {
				continue
			}
			p.SeatIndex = len(next)
			p.SeatSide = boardSeatSide(slug, p.SeatIndex)
			next = append(next, p)
		}
		rm.Players = next
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			roomID := rm.ID
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, roomID, "empty")
			apperr.WriteExpressJSON(w, http.StatusOK, boardLeaveRoomResponse{OK: true, Room: nil})
			return
		}
		if rm.HostActorID == callerID {
			rm.assignHostLocked(rm.pickReplacementHostLocked())
		}
		rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
		apperr.WriteExpressJSON(w, http.StatusOK, boardLeaveRoomResponse{OK: true, Room: &snap})
		return
	}
	if rm.Status == "finished" {
		changed := rm.Players[seatIdx].Connected
		rm.markLeftFinishedLocked(callerID, now)
		if changed {
			rm.bumpVersionAndTouchLocked(now)
		}
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		if changed {
			publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
		} else {
			notifyLobbyChanged(st)
		}
		apperr.WriteExpressJSON(w, http.StatusOK, boardLeaveRoomResponse{OK: true, Room: &snap})
		return
	}
	if rm.Players[seatIdx].IsBot && !rm.isDisconnectedBotTakeoverLocked(callerID) {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.WriteExpressJSON(w, http.StatusOK, boardLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	delete(rm.disconnectedBotOrigin, callerID)
	rm.Players[seatIdx].Connected = false
	rm.Players[seatIdx].IsHost = false
	rm.Players[seatIdx].IsBot = true
	rm.Players[seatIdx].PlayerType = "bot"
	rm.Players[seatIdx].BotDifficulty = boardgame.AIMedium
	rm.Players[seatIdx].IsBotTakeover = false
	rm.presence.remove(callerID)

	if len(rm.humanIDsLocked()) == 0 {
		rm.closeLocked("empty")
		roomID := rm.ID
		rm.mu.Unlock()
		mgr.deleteRoom(rm)
		publishMinigameRoomClosed(st, roomID, "empty")
		apperr.WriteExpressJSON(w, http.StatusOK, boardLeaveRoomResponse{OK: true, Room: nil})
		return
	}
	if rm.HostActorID == callerID {
		rm.assignHostLocked(rm.pickReplacementHostLocked())
	}
	rm.bumpVersionAndTouchLocked(now)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()
	publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
	apperr.WriteExpressJSON(w, http.StatusOK, boardLeaveRoomResponse{OK: true, Room: &snap})
}

// POST /api/minigames/{game}/rooms/quick-join
func quickJoinBoardRoom(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:room:quickjoin", slug), 60, time.Minute) {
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
	mgr := boardManagerForState(st, slug)
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()
	prefMode := strings.ToLower(strings.TrimSpace(body.Mode))

	var cands []quickJoinCandidate[*boardRoom]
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
				publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		if !rm.IsPrivate && !rm.IsSoloAI && rm.Password == "" && len(rm.Players) < rm.Config.MaxPlayers {
			cands = append(cands, quickJoinCandidate[*boardRoom]{
				room:       rm,
				modeMatch:  prefMode != "" && rm.Config.Mode == prefMode,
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
		if rm.closed || rm.Status != "waiting" || rm.IsPrivate || rm.IsSoloAI || rm.Password != "" || len(rm.Players) >= rm.Config.MaxPlayers {
			rm.mu.Unlock()
			continue
		}
		seatIdx := len(rm.Players)
		rm.Players = append(rm.Players, BoardRoomPlayerDTO{
			ID:          callerID,
			ActorID:     callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   ident.AvatarURL,
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			PlayerType:  ident.PlayerType,
			IsHost:      false,
			IsBot:       false,
			IsReady:     false,
			Ready:       false,
			SeatIndex:   seatIdx,
			SeatSide:    boardSeatSide(slug, seatIdx),
			TimeLeftMs:  int64(rm.Config.TimeControlSec) * 1000,
			Connected:   true,
		})
		rm.presence.initPlayer(callerID, now)
		rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
		writeQuickJoinSuccess(w, http.StatusOK, snap, false)
		return
	}

	if !body.CreateIfNone {
		writeLobbyErrorJSON(w, http.StatusNotFound, quickJoinNotFoundMsg)
		return
	}

	rawCfg := boardgame.DefaultConfig(slug)
	if prefMode != "" {
		rawCfg.Mode = prefMode
	}
	if body.BoardTheme != "" {
		rawCfg.BoardTheme = body.BoardTheme
	}
	if body.MaxPlayers > 0 {
		rawCfg.MaxPlayers = body.MaxPlayers
	}
	cfg := normalizeBoardConfig(slug, rawCfg)

	mgr.deleteSoleHostWaitingRooms(st, callerID)
	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	rm := &boardRoom{
		ID:          roomID,
		Code:        code,
		GameSlug:    slug,
		Name:        fmt.Sprintf("Phòng %s #%s", boardGameTitleVi(slug), code),
		HostActorID: callerID,
		Status:      "waiting",
		Config:      cfg,
		Players: []BoardRoomPlayerDTO{{
			ID:          callerID,
			ActorID:     callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   ident.AvatarURL,
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			PlayerType:  ident.PlayerType,
			IsHost:      true,
			IsBot:       false,
			IsReady:     true,
			Ready:       true,
			SeatIndex:   0,
			SeatSide:    boardSeatSide(slug, 0),
			TimeLeftMs:  int64(cfg.TimeControlSec) * 1000,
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
	publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
	writeQuickJoinSuccess(w, http.StatusCreated, snap, true)
}
