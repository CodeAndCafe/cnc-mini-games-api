package minigamehandler

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/kittens"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/uno"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

type quickJoinRequest struct {
	Mode         string `json:"mode,omitempty"`
	MaxPlayers   int    `json:"maxPlayers,omitempty"`
	TokenID      string `json:"tokenId,omitempty"`
	WeaponID     string `json:"weaponId,omitempty"`
	AvatarID     string `json:"avatarId,omitempty"`
	CharacterID  string `json:"characterId,omitempty"`
	MapID        string `json:"mapId,omitempty"`
	BoardTheme   string `json:"boardTheme,omitempty"`
	TableTheme   string `json:"tableTheme,omitempty"`
	CreateIfNone bool   `json:"createIfNone,omitempty"`
}

type quickJoinEnvelopeResponse[S any] struct {
	Room    S    `json:"room"`
	Joined  bool `json:"joined"`
	Created bool `json:"created"`
}

type quickJoinCandidate[R any] struct {
	room       R
	modeMatch  bool
	humanCount int
	createdAt  time.Time
}

func sortQuickJoinCandidates[R any](cands []quickJoinCandidate[R]) {
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].modeMatch != cands[j].modeMatch {
			return cands[i].modeMatch
		}
		if cands[i].humanCount != cands[j].humanCount {
			return cands[i].humanCount > cands[j].humanCount
		}
		return cands[i].createdAt.After(cands[j].createdAt)
	})
}

func writeQuickJoinSuccess[S any](w http.ResponseWriter, status int, snap S, created bool) {
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, status, quickJoinEnvelopeResponse[S]{
		Room:    snap,
		Joined:  true,
		Created: created,
	})
}

// POST /api/minigames/monopoly/rooms/quick-join
func quickJoinMonopolyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:room:quick-join", 60, time.Minute) {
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
	mgr := managerForState(st)
	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	prefMode := strings.ToLower(strings.TrimSpace(body.Mode))
	if prefMode == "online" || prefMode == "multiplayer" {
		prefMode = "online_pvp"
	}

	var cands []quickJoinCandidate[*monopolyRoom]
	for _, rm := range mgr.roomIndex.snapshotList() {
		rm.mu.Lock()
		if rm.closed || rm.Status != "waiting" {
			rm.mu.Unlock()
			continue
		}
		if rm.isSeatedHumanLocked(callerID) {
			reconnected := rm.touchSeatedPlayerLocked(callerID, now)
			rm.setConnectedLocked(callerID, true)
			snap := rm.snapshotLockedFor(callerID)
			rm.mu.Unlock()
			if reconnected {
				publishRoomUpdate(st, snap)
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		isSolo := rm.Mode == monopoly.ModeSoloAI || rm.WireMode == "solo_ai"
		if !rm.IsPrivate && !isSolo && rm.Password == "" && len(rm.Players) < rm.MaxPlayers {
			cands = append(cands, quickJoinCandidate[*monopolyRoom]{
				room:       rm,
				modeMatch:  prefMode != "" && rm.WireMode == prefMode,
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
		isSolo := rm.Mode == monopoly.ModeSoloAI || rm.WireMode == "solo_ai"
		if rm.closed || rm.Status != "waiting" || rm.IsPrivate || isSolo || rm.Password != "" || len(rm.Players) >= rm.MaxPlayers {
			rm.mu.Unlock()
			continue
		}
		if rm.isSeatedHumanLocked(callerID) {
			reconnected := rm.touchSeatedPlayerLocked(callerID, now)
			snap := rm.snapshotLockedFor(callerID)
			rm.mu.Unlock()
			if reconnected {
				publishRoomUpdate(st, snap)
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		tok := pickUnusedToken(rm.Players, monopoly.TokenID(strings.ToLower(strings.TrimSpace(body.TokenID))))
		rm.Players = append(rm.Players, RoomPlayerSummaryDTO{
			ID:          callerID,
			PlayerType:  monopoly.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			TokenID:     tok,
			IsHost:      false,
			Ready:       true,
			Connected:   true,
		})
		rm.presence.initPlayer(callerID, now)
		rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLockedFor(callerID)
		rm.mu.Unlock()

		publishRoomUpdate(st, snap)
		writeQuickJoinSuccess(w, http.StatusOK, snap, false)
		return
	}

	if !body.CreateIfNone {
		writeLobbyErrorJSON(w, http.StatusNotFound, quickJoinNotFoundMsg)
		return
	}

	maxPlayers := body.MaxPlayers
	if maxPlayers < monopoly.MinPlayers {
		maxPlayers = monopoly.MaxPlayers
	}
	if maxPlayers > monopoly.MaxPlayers {
		maxPlayers = monopoly.MaxPlayers
	}
	wireMode := "online_pvp"
	if prefMode == "online_mixed" {
		wireMode = "online_mixed"
	}

	mgr.deleteSoleHostWaitingRooms(st, callerID)
	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	tok := pickUnusedToken(nil, monopoly.TokenID(strings.ToLower(strings.TrimSpace(body.TokenID))))
	rm := &monopolyRoom{
		ID:            roomID,
		Code:          code,
		Name:          fmt.Sprintf("Bàn Tỷ Phú %s", code),
		HostPlayerID:  callerID,
		Status:        "waiting",
		Mode:          monopoly.ModeOnline,
		WireMode:      wireMode,
		Rules:         (monopoly.GameRulesConfig{}).Normalize(),
		MaxPlayers:    maxPlayers,
		IsPrivate:     false,
		BotDifficulty: monopoly.BotMedium,
		Players: []RoomPlayerSummaryDTO{{
			ID:          callerID,
			PlayerType:  monopoly.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			TokenID:     tok,
			IsHost:      true,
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

	rm.mu.Lock()
	snap := rm.snapshotLockedFor(callerID)
	rm.mu.Unlock()
	publishRoomUpdate(st, snap)
	writeQuickJoinSuccess(w, http.StatusCreated, snap, true)
}

// POST /api/minigames/gunny/rooms/quick-join
func quickJoinGunnyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:gunny:room:quick-join", 60, time.Minute) {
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
	mgr := gunnyManagerForState(st)
	callerID := ident.PlayerID.String()
	now := time.Now().UTC()

	prefMode := gunny.GameMode("")
	switch strings.ToLower(strings.TrimSpace(body.Mode)) {
	case "online_pvp", "online", "pvp":
		prefMode = gunny.ModeOnlinePvP
	case "boss_raid", "boss", "pve":
		prefMode = gunny.ModeBossRaid
	}

	var cands []quickJoinCandidate[*gunnyRoom]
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
				publishGunnyRoomUpdate(st, snap)
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		isSolo := rm.IsSoloAI || rm.Mode == gunny.ModeSoloPvP
		if !rm.IsPrivate && !isSolo && rm.Password == "" && len(rm.Players) < rm.MaxPlayers {
			cands = append(cands, quickJoinCandidate[*gunnyRoom]{
				room:       rm,
				modeMatch:  prefMode != "" && rm.Mode == prefMode,
				humanCount: len(rm.humanIDsLocked()),
				createdAt:  rm.CreatedAt,
			})
		}
		rm.mu.Unlock()
	}

	sortQuickJoinCandidates(cands)
	wID := gunny.WeaponID(strings.ToLower(strings.TrimSpace(body.WeaponID)))
	if !gunny.IsValidWeaponID(wID) {
		wID = gunny.WeaponLuudan
	}
	aID := gunny.AvatarID(strings.ToLower(strings.TrimSpace(body.AvatarID)))
	if !gunny.IsValidAvatarID(aID) {
		aID = gunny.AvatarRanger
	}

	for _, c := range cands {
		rm := c.room
		rm.mu.Lock()
		isSolo := rm.IsSoloAI || rm.Mode == gunny.ModeSoloPvP
		if rm.closed || rm.Status != "waiting" || rm.IsPrivate || isSolo || rm.Password != "" || len(rm.Players) >= rm.MaxPlayers {
			rm.mu.Unlock()
			continue
		}
		if rm.isSeatedHumanLocked(callerID) {
			reconnected := rm.touchSeatedPlayerLocked(callerID, now)
			snap := rm.snapshotLocked(callerID)
			rm.mu.Unlock()
			if reconnected {
				publishGunnyRoomUpdate(st, snap)
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		team := balancedGunnyTeam(rm.Players, rm.Mode, rm.PvPFormat)
		rm.Players = append(rm.Players, GunnyRoomPlayerSummaryDTO{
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
		rm.presence.initPlayer(callerID, now)
		rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()

		publishGunnyRoomUpdate(st, snap)
		writeQuickJoinSuccess(w, http.StatusOK, snap, false)
		return
	}

	if !body.CreateIfNone {
		writeLobbyErrorJSON(w, http.StatusNotFound, quickJoinNotFoundMsg)
		return
	}

	mode := prefMode
	if mode == "" {
		mode = gunny.ModeOnlinePvP
	}
	mapID := gunny.MapID(strings.ToLower(strings.TrimSpace(body.MapID)))
	bossID := gunny.BossID("")
	pveMode := gunny.PvEMode("")
	if mode == gunny.ModeBossRaid {
		pveMode = gunny.NormalizePvEMode("")
		bossID = gunny.BossAntQueen
		if !gunny.IsValidMapID(mapID) {
			mapID = gunny.GetBossSpec(bossID).MapID
		}
	} else if !gunny.IsValidMapID(mapID) {
		mapID = gunny.MapBridge
	}
	maxPlayers := body.MaxPlayers
	if maxPlayers < 2 {
		maxPlayers = 4
	}
	if maxPlayers > 4 {
		maxPlayers = 4
	}
	pvpFormat := gunny.NormalizePvPFormat("", mode, maxPlayers)

	mgr.deleteSoleHostWaitingRooms(st, callerID)
	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi Gunny đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	rm := &gunnyRoom{
		ID:            roomID,
		Code:          code,
		Name:          fmt.Sprintf("Đấu Trường Gunny %s", code),
		HostActorID:   callerID,
		Status:        "waiting",
		Mode:          mode,
		PvPFormat:     pvpFormat,
		PvEMode:       pveMode,
		MapID:         mapID,
		BossID:        bossID,
		MaxPlayers:    maxPlayers,
		IsPrivate:     false,
		IsSoloAI:      false,
		BotDifficulty: gunny.BotMedium,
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
		Version:   1,
		CreatedAt: now,
		StartedAt: now,
		UpdatedAt: now,
	}
	rm.presence.initPlayer(callerID, now)
	mgr.byID[roomID] = rm
	mgr.byCode[code] = rm
	mgr.mu.Unlock()

	rm.mu.Lock()
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()
	publishGunnyRoomUpdate(st, snap)
	writeQuickJoinSuccess(w, http.StatusCreated, snap, true)
}

// POST /api/minigames/uno/rooms/quick-join
func quickJoinUnoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:uno:room:quick-join", 60, time.Minute) {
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
	mgr := unoManagerForState(st)
	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	prefMode := uno.Mode(strings.ToLower(strings.TrimSpace(body.Mode)))
	if !uno.IsValidMode(prefMode) {
		prefMode = ""
	}

	var cands []quickJoinCandidate[*unoRoom]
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
				publishUnoRoomUpdate(st, rm.ID, ver, "state_update")
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		if !rm.IsPrivate && !rm.IsSoloAI && rm.Password == "" && len(rm.Players) < rm.MaxPlayers {
			cands = append(cands, quickJoinCandidate[*unoRoom]{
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
				publishUnoRoomUpdate(st, rm.ID, ver, "state_update")
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		av := pickUnusedUnoAvatar(rm.Players, uno.AvatarID(strings.ToLower(strings.TrimSpace(body.AvatarID))))
		rm.Players = append(rm.Players, UnoRoomPlayerSummaryDTO{
			ID:          callerID,
			SeatIndex:   len(rm.Players),
			PlayerType:  uno.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			AvatarID:    av,
			IsHost:      false,
			IsAI:        false,
			Ready:       true,
			Connected:   true,
		})
		rm.presence.initPlayer(callerID, now)
		ver := rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()

		publishUnoRoomUpdate(st, rm.ID, ver, "state_changed")
		writeQuickJoinSuccess(w, http.StatusOK, snap, false)
		return
	}

	if !body.CreateIfNone {
		writeLobbyErrorJSON(w, http.StatusNotFound, quickJoinNotFoundMsg)
		return
	}

	mode := prefMode
	if mode == "" {
		mode = uno.ModeClassic
	}
	rules := uno.NormalizeRules(uno.DefaultRulesForMode(mode))
	theme := uno.TableTheme(strings.ToLower(strings.TrimSpace(body.TableTheme)))
	if !uno.IsValidTableTheme(theme) {
		theme = uno.DefaultTableThemeForMode(mode)
	}
	maxPlayers := body.MaxPlayers
	if maxPlayers < uno.MinPlayers {
		maxPlayers = uno.MaxPlayers
	}
	if maxPlayers > uno.MaxPlayers {
		maxPlayers = uno.MaxPlayers
	}
	av := uno.AvatarID(strings.ToLower(strings.TrimSpace(body.AvatarID)))
	if !uno.IsValidAvatarID(av) {
		av = uno.AvatarFox
	}

	mgr.deleteSoleHostWaitingRooms(st, callerID)
	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi UNO đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	rm := &unoRoom{
		ID:           roomID,
		Code:         code,
		Name:         fmt.Sprintf("Bàn UNO %s", code),
		HostActorID:  callerID,
		Status:       "waiting",
		Mode:         mode,
		Rules:        rules,
		TableTheme:   theme,
		MaxPlayers:   maxPlayers,
		IsPrivate:    false,
		IsSoloAI:     false,
		AIDifficulty: uno.AIMedium,
		Players: []UnoRoomPlayerSummaryDTO{{
			ID:          callerID,
			SeatIndex:   0,
			PlayerType:  uno.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			AvatarID:    av,
			IsHost:      true,
			IsAI:        false,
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
	publishUnoRoomUpdate(st, rm.ID, snap.Version, "state_changed")
	writeQuickJoinSuccess(w, http.StatusCreated, snap, true)
}

// POST /api/minigames/kittens/rooms/quick-join
func quickJoinKittensRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:kittens:room:quick-join", 60, time.Minute) {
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
	mgr := kittensManagerForState(st)
	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	prefMode := kittens.Mode(strings.ToLower(strings.TrimSpace(body.Mode)))
	if !kittens.IsValidMode(prefMode) {
		prefMode = ""
	}

	var cands []quickJoinCandidate[*kittensRoom]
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
				publishKittensRoomUpdate(st, rm.ID, ver, "state_update")
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		if !rm.IsPrivate && !rm.IsSoloAI && rm.Password == "" && len(rm.Players) < rm.MaxPlayers {
			cands = append(cands, quickJoinCandidate[*kittensRoom]{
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
				publishKittensRoomUpdate(st, rm.ID, ver, "state_update")
			}
			writeQuickJoinSuccess(w, http.StatusOK, snap, false)
			return
		}
		av := pickUnusedKittensAvatar(rm.Players, kittens.AvatarID(strings.ToLower(strings.TrimSpace(body.AvatarID))))
		rm.Players = append(rm.Players, KittensRoomPlayerSummaryDTO{
			ID:          callerID,
			SeatIndex:   len(rm.Players),
			PlayerType:  kittens.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			AvatarID:    av,
			IsHost:      false,
			IsAI:        false,
			Ready:       true,
			Connected:   true,
		})
		rm.presence.initPlayer(callerID, now)
		ver := rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()

		publishKittensRoomUpdate(st, rm.ID, ver, "state_changed")
		writeQuickJoinSuccess(w, http.StatusOK, snap, false)
		return
	}

	if !body.CreateIfNone {
		writeLobbyErrorJSON(w, http.StatusNotFound, quickJoinNotFoundMsg)
		return
	}

	mode := prefMode
	if mode == "" {
		mode = kittens.ModeClassic
	}
	theme := kittens.TableTheme(strings.ToLower(strings.TrimSpace(body.TableTheme)))
	if !kittens.IsValidTableTheme(theme) {
		theme = kittens.DefaultTableThemeForMode(mode)
	}
	maxPlayers := body.MaxPlayers
	if maxPlayers == 0 {
		maxPlayers = 4
	}
	if maxPlayers < kittens.MinPlayers {
		maxPlayers = kittens.MinPlayers
	}
	if maxPlayers > kittens.MaxPlayers {
		maxPlayers = kittens.MaxPlayers
	}
	av := kittens.AvatarID(strings.ToLower(strings.TrimSpace(body.AvatarID)))
	if !kittens.IsValidAvatarID(av) {
		av = kittens.AvatarBomber
	}

	mgr.deleteSoleHostWaitingRooms(st, callerID)
	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi Mèo Nổ đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	rm := &kittensRoom{
		ID:             roomID,
		Code:           code,
		Name:           fmt.Sprintf("Bàn Mèo Nổ %s", code),
		HostActorID:    callerID,
		Status:         "waiting",
		Mode:           mode,
		TableTheme:     theme,
		MaxPlayers:     maxPlayers,
		TurnTimeoutSec: kittens.DefaultTurnTimeout,
		NopeWindowMs:   kittens.DefaultNopeWindowMs,
		IsPrivate:      false,
		IsSoloAI:       false,
		AIDifficulty:   kittens.AIMedium,
		Players: []KittensRoomPlayerSummaryDTO{{
			ID:          callerID,
			SeatIndex:   0,
			PlayerType:  kittens.PlayerType(ident.PlayerType),
			PlayerID:    &callerID,
			DisplayName: ident.DisplayName,
			Username:    optStringPtr(ident.Username),
			AvatarURL:   optStringPtr(ident.AvatarURL),
			AvatarSeed:  optStringPtr(ident.AvatarSeed),
			AvatarID:    av,
			IsHost:      true,
			IsAI:        false,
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
	publishKittensRoomUpdate(st, rm.ID, snap.Version, "state_changed")
	writeQuickJoinSuccess(w, http.StatusCreated, snap, true)
}
