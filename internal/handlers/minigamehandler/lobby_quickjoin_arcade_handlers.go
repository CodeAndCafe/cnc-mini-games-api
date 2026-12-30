package minigamehandler

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

// POST /api/minigames/bomber/rooms/quick-join
func quickJoinBomberRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:room:quick-join", 60, time.Minute) {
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
	mgr := bomberManagerForState(st)
	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	prefMode := bomber.GameMode("")
	switch strings.ToLower(strings.TrimSpace(body.Mode)) {
	case "online_pvp":
		prefMode = bomber.ModeOnlinePvP
	case "online_mixed":
		prefMode = bomber.ModeOnlineMixed
	}

	var cands []quickJoinCandidate[*bomberRoom]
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
			ver := rm.Version
			rm.mu.Unlock()
			if reconnected {
				publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		isSolo := rm.IsSoloAI || rm.Mode == bomber.ModeAIBattle
		if !rm.IsPrivate && !isSolo && rm.Password == "" && len(rm.Players) < rm.MaxPlayers {
			cands = append(cands, quickJoinCandidate[*bomberRoom]{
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
		isSolo := rm.IsSoloAI || rm.Mode == bomber.ModeAIBattle
		if rm.closed || rm.Status != "waiting" || rm.IsPrivate || isSolo || rm.Password != "" || len(rm.Players) >= rm.MaxPlayers {
			rm.mu.Unlock()
			continue
		}
		if rm.isSeatedHumanLocked(callerID) {
			reconnected := rm.touchSeatedPlayerLocked(callerID, now)
			snap := rm.snapshotLocked(callerID)
			ver := rm.Version
			rm.mu.Unlock()
			if reconnected {
				publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		charID := pickUnusedBomberCharacter(rm.Players, bomber.CharacterID(strings.ToLower(strings.TrimSpace(body.CharacterID))))
		rm.Players = append(rm.Players, BomberRoomPlayerSummaryDTO{
			ID:          callerID,
			SeatIndex:   len(rm.Players),
			PlayerType:  bomber.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			CharacterID: charID,
			IsHost:      false,
			IsBot:       false,
			Ready:       true,
			Connected:   true,
		})
		rm.presence.initPlayer(callerID, now)
		ver := rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()

		publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		writeQuickJoinSuccess(w, http.StatusOK, snap, false)
		return
	}

	if !body.CreateIfNone {
		writeLobbyErrorJSON(w, http.StatusNotFound, quickJoinNotFoundMsg)
		return
	}

	mode := prefMode
	if mode == "" {
		mode = bomber.ModeOnlinePvP
	}
	mapID := bomber.MapID(strings.ToLower(strings.TrimSpace(body.MapID)))
	if !bomber.IsValidMapID(mapID) {
		mapID = bomber.MapCafePlaza
	}
	maxPlayers := body.MaxPlayers
	if maxPlayers == 0 {
		maxPlayers = 4
	}
	if maxPlayers < bomber.MinPlayers {
		maxPlayers = bomber.MinPlayers
	}
	if maxPlayers > bomber.MaxPlayers {
		maxPlayers = bomber.MaxPlayers
	}
	charID := bomber.CharacterID(strings.ToLower(strings.TrimSpace(body.CharacterID)))
	if !bomber.IsValidCharacterID(charID) {
		charID = bomber.CharClassic
	}

	mgr.deleteSoleHostWaitingRooms(st, callerID)
	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi Đặt Boom đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	rm := &bomberRoom{
		ID:           roomID,
		Code:         code,
		Name:         fmt.Sprintf("Đấu Trường Boom %s", code),
		HostActorID:  callerID,
		Status:       "waiting",
		Mode:         mode,
		MapID:        mapID,
		MaxPlayers:   maxPlayers,
		IsPrivate:    false,
		IsSoloAI:     false,
		AIDifficulty: bomber.AIMedium,
		Players: []BomberRoomPlayerSummaryDTO{{
			ID:          callerID,
			SeatIndex:   0,
			PlayerType:  bomber.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			CharacterID: charID,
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

	snap := rm.SnapshotForViewer(callerID)
	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	writeQuickJoinSuccess(w, http.StatusCreated, snap, true)
}

// POST /api/minigames/ludo/rooms/quick-join
func quickJoinLudoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:ludo:room:quick-join", 60, time.Minute) {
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
	mgr := ludoManagerForState(st)
	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	prefMode := ludo.Mode(strings.ToLower(strings.TrimSpace(body.Mode)))
	if !ludo.IsValidMode(prefMode) {
		prefMode = ""
	}

	var cands []quickJoinCandidate[*ludoRoom]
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
			ver := rm.Version
			rm.mu.Unlock()
			if reconnected {
				publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		if !rm.IsPrivate && !rm.IsSoloAI && rm.Password == "" && len(rm.Players) < rm.MaxPlayers {
			cands = append(cands, quickJoinCandidate[*ludoRoom]{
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
		if rm.isSeatedHumanLocked(callerID) {
			reconnected := rm.touchSeatedPlayerLocked(callerID, now)
			snap := rm.snapshotLocked(callerID)
			ver := rm.Version
			rm.mu.Unlock()
			if reconnected {
				publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		rm.Players = append(rm.Players, LudoRoomPlayerSummaryDTO{
			ID:          callerID,
			SeatIndex:   len(rm.Players),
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
		reassignLudoSeatColorsLocked(rm)
		rm.presence.initPlayer(callerID, now)
		ver := rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()

		publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		writeQuickJoinSuccess(w, http.StatusOK, snap, false)
		return
	}

	if !body.CreateIfNone {
		writeLobbyErrorJSON(w, http.StatusNotFound, quickJoinNotFoundMsg)
		return
	}

	mode := prefMode
	if mode == "" {
		mode = ludo.ModeClassicVN
	}
	theme := ludo.BoardTheme(strings.ToLower(strings.TrimSpace(body.BoardTheme)))
	if !ludo.IsValidBoardTheme(theme) {
		theme = ludo.ThemeRoyalWood
	}
	maxPlayers := body.MaxPlayers
	if maxPlayers == 0 {
		maxPlayers = 4
	}
	if maxPlayers < ludo.MinPlayers {
		maxPlayers = ludo.MinPlayers
	}
	if maxPlayers > ludo.MaxPlayers {
		maxPlayers = ludo.MaxPlayers
	}

	mgr.deleteSoleHostWaitingRooms(st, callerID)
	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi Cờ Cá Ngựa đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	rm := &ludoRoom{
		ID:           roomID,
		Code:         code,
		Name:         fmt.Sprintf("Bàn Cá Ngựa %s", code),
		HostActorID:  callerID,
		Status:       "waiting",
		Mode:         mode,
		BoardTheme:   theme,
		MaxPlayers:   maxPlayers,
		IsPrivate:    false,
		IsSoloAI:     false,
		AIDifficulty: ludo.AIMedium,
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
	rm.presence.initPlayer(callerID, now)
	mgr.byID[roomID] = rm
	mgr.byCode[code] = rm
	mgr.mu.Unlock()

	snap := rm.SnapshotForViewer(callerID)
	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	writeQuickJoinSuccess(w, http.StatusCreated, snap, true)
}

// POST /api/minigames/baucua/rooms/quick-join
func quickJoinBauCuaRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:room:quick-join", 60, time.Minute) {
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
	mgr := bauCuaManagerForState(st)
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()
	prefMode := baucua.Mode("")
	if strings.TrimSpace(body.Mode) != "" {
		prefMode = baucua.ParseMode(body.Mode)
	}

	var cands []quickJoinCandidate[*bauCuaRoom]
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
			cands = append(cands, quickJoinCandidate[*bauCuaRoom]{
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
		if rm.isSeatedHumanLocked(callerID) {
			reconnected := rm.touchSeatedPlayerLocked(callerID, now)
			snap := rm.snapshotLocked(callerID)
			rm.mu.Unlock()
			if reconnected {
				publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		rm.Players = append(rm.Players, BauCuaRoomPlayerSummaryDTO{
			ID:          callerID,
			SeatIndex:   len(rm.Players),
			PlayerType:  baucua.PlayerType(ident.PlayerType),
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
		mode = baucua.ParseMode("")
	}
	maxPlayers := body.MaxPlayers
	if maxPlayers <= 0 {
		maxPlayers = baucua.DefaultMaxPlayers
	}
	if maxPlayers < baucua.MinPlayers {
		maxPlayers = baucua.MinPlayers
	}
	if maxPlayers > baucua.MaxPlayers {
		maxPlayers = baucua.MaxPlayers
	}

	mgr.deleteSoleHostWaitingRooms(st, callerID)
	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng Bầu Cua đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	rm := &bauCuaRoom{
		ID:           roomID,
		Code:         code,
		Name:         fmt.Sprintf("Sới Bầu Cua %s", code),
		HostActorID:  callerID,
		Status:       "waiting",
		Mode:         mode,
		MaxPlayers:   maxPlayers,
		IsPrivate:    false,
		IsSoloAI:     false,
		BotFill:      false,
		AIDifficulty: baucua.AIMedium,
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
