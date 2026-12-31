package minigamehandler

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"fmt"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func registerGunnyJSONRoutes(mux routeRegistrar, st *state.AppState) {
	mux.HandleFunc("GET /api/minigames/gunny/rooms", func(w http.ResponseWriter, r *http.Request) {
		listGunnyRooms(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms", func(w http.ResponseWriter, r *http.Request) {
		createGunnyRoom(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/gunny/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		getGunnyRoom(w, r, st)
	})
	mux.HandleFunc("DELETE /api/minigames/gunny/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		deleteGunnyRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms/{id}/join", func(w http.ResponseWriter, r *http.Request) {
		joinGunnyRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms/{id}/loadout", func(w http.ResponseWriter, r *http.Request) {
		updateGunnyLoadout(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		startGunnyRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms/{id}/rematch", func(w http.ResponseWriter, r *http.Request) {
		rematchGunnyRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms/{id}/action", func(w http.ResponseWriter, r *http.Request) {
		submitGunnyAction(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms/{id}/step-ai", func(w http.ResponseWriter, r *http.Request) {
		stepGunnyAI(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms/{id}/leave", func(w http.ResponseWriter, r *http.Request) {
		leaveGunnyRoom(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/gunny/leaderboard", func(w http.ResponseWriter, r *http.Request) {
		getGunnyLeaderboard(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/gunny/history", func(w http.ResponseWriter, r *http.Request) {
		getGunnyHistory(w, r, st)
	})
}

func mapGunnyEngineError(err error) *apperr.AppError {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, gunny.ErrNotYourTurn):
		return apperr.StatusMessage(http.StatusForbidden, err.Error())
	case errors.Is(err, gunny.ErrGameAlreadyOver):
		return apperr.StatusMessage(http.StatusConflict, err.Error())
	default:
		return apperr.StatusMessage(http.StatusBadRequest, err.Error())
	}
}

type gunnyRoomsListResponse struct {
	Rooms []GunnyRoomSnapshotDTO `json:"rooms"`
}

type gunnyRoomEnvelopeResponse struct {
	Room GunnyRoomSnapshotDTO `json:"room"`
}

type gunnyStepAIResponse struct {
	Room  GunnyRoomSnapshotDTO `json:"room"`
	Acted bool                 `json:"acted"`
}

type gunnyLeaveRoomResponse struct {
	OK   bool                  `json:"ok"`
	Room *GunnyRoomSnapshotDTO `json:"room,omitempty"`
}

// GET /api/minigames/gunny/rooms
func listGunnyRooms(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := gunnyManagerForState(st)
	rooms := mgr.listPublicRooms(ident)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, gunnyRoomsListResponse{Rooms: rooms})
}

type createGunnyRoomRequest struct {
	Name           string `json:"name,omitempty"`
	Mode           string `json:"mode"`
	PvPFormat      string `json:"pvpFormat,omitempty"`
	PvEMode        string `json:"pveMode,omitempty"`
	BossRushCount  int    `json:"bossRushCount,omitempty"`
	MapID          string `json:"mapId"`
	BossID         string `json:"bossId,omitempty"`
	MaxPlayers     int    `json:"maxPlayers"`
	BotDifficulty  string `json:"botDifficulty,omitempty"`
	WeaponID       string `json:"weaponId"`
	AvatarID       string `json:"avatarId"`
	IsPrivate      bool   `json:"isPrivate,omitempty"`
	Password       string `json:"password,omitempty"`
	IncludeAllyBot bool   `json:"includeAllyBot,omitempty"`
	AllyBotCount   int    `json:"allyBotCount,omitempty"`
	AutoStart      *bool  `json:"autoStart,omitempty"`
}

// POST /api/minigames/gunny/rooms
func createGunnyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "mg:gunny:room:create", redisclient.ClientIP(r), 20, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[createGunnyRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	rawMode := strings.ToLower(strings.TrimSpace(body.Mode))
	mode := gunny.ModeSoloPvP
	switch rawMode {
	case "online_pvp", "online", "pvp":
		mode = gunny.ModeOnlinePvP
	case "boss_raid", "boss", "pve":
		mode = gunny.ModeBossRaid
	default:
		mode = gunny.ModeSoloPvP
	}

	pveMode := gunny.PvEMode("")
	bossRushCount := 0
	bossID := gunny.BossID(strings.ToLower(strings.TrimSpace(body.BossID)))
	mapID := gunny.MapID(strings.ToLower(strings.TrimSpace(body.MapID)))
	if mode == gunny.ModeBossRaid {
		pveMode = gunny.NormalizePvEMode(gunny.PvEMode(body.PvEMode))
		if pveMode == gunny.PvEModeBossRush {
			bossRushCount = gunny.NormalizeBossRushCount(body.BossRushCount)
			seq := gunny.BossRushSequence(bossRushCount)
			bossID = seq[0]
			if !gunny.IsValidMapID(mapID) {
				mapID = gunny.GetBossSpec(bossID).MapID
			}
		} else {
			if !gunny.IsValidBossID(bossID) {
				bossID = gunny.BossAntQueen
			}
			if !gunny.IsValidMapID(mapID) {
				mapID = gunny.GetBossSpec(bossID).MapID
			}
		}
	} else {
		bossID = ""
		if !gunny.IsValidMapID(mapID) {
			mapID = gunny.MapBridge
		}
	}

	diff := gunny.BotDifficulty(strings.ToLower(strings.TrimSpace(body.BotDifficulty)))
	if diff != gunny.BotEasy && diff != gunny.BotMedium && diff != gunny.BotHard {
		diff = gunny.BotMedium
	}

	wID := gunny.WeaponID(strings.ToLower(strings.TrimSpace(body.WeaponID)))
	if !gunny.IsValidWeaponID(wID) {
		wID = gunny.WeaponLuudan
	}
	aID := gunny.AvatarID(strings.ToLower(strings.TrimSpace(body.AvatarID)))
	if !gunny.IsValidAvatarID(aID) {
		aID = gunny.AvatarKnight
	}

	allyBots := body.AllyBotCount
	if allyBots < 0 {
		allyBots = 0
	}
	if allyBots == 0 && body.IncludeAllyBot {
		allyBots = 1
	}
	if allyBots > 3 {
		allyBots = 3
	}

	maxPlayers := body.MaxPlayers
	if mode == gunny.ModeBossRaid {
		if maxPlayers <= 0 {
			maxPlayers = 1 + allyBots
		}
		if maxPlayers < 1+allyBots {
			maxPlayers = 1 + allyBots
		}
		if maxPlayers > 4 {
			maxPlayers = 4
		}
	} else {
		allyBots = 0
		if maxPlayers < 2 {
			maxPlayers = 2
		}
		if maxPlayers > 4 {
			maxPlayers = 4
		}
	}
	pvpFormat := gunny.NormalizePvPFormat(gunny.PvPFormat(body.PvPFormat), mode, maxPlayers)

	mgr := gunnyManagerForState(st)
	hostID := ident.PlayerID.String()
	mgr.deleteSoleHostWaitingRooms(st, hostID)

	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi Gunny đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	roomName := mgmodel.SanitizeGuestDisplayName(body.Name)
	if roomName == "" {
		roomName = fmt.Sprintf("Đấu Trường Gunny %s", code)
	}
	now := time.Now().UTC()

	rm := &gunnyRoom{
		ID:            roomID,
		Code:          code,
		Name:          roomName,
		HostActorID:   hostID,
		Status:        "waiting",
		Mode:          mode,
		PvPFormat:     pvpFormat,
		PvEMode:       pveMode,
		BossRushCount: bossRushCount,
		AllyBotCount:  allyBots,
		MapID:         mapID,
		BossID:        bossID,
		MaxPlayers:    maxPlayers,
		IsPrivate:     body.IsPrivate,
		IsSoloAI:      mode == gunny.ModeSoloPvP,
		Password:      sanitizeRoomPassword(body.Password),
		BotDifficulty: diff,
		Players: []GunnyRoomPlayerSummaryDTO{{
			ID:          hostID,
			PlayerType:  gunny.PlayerType(ident.PlayerType),
			PlayerID:    &hostID,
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
	rm.presence.initPlayer(hostID, now)

	mgr.byID[roomID] = rm
	mgr.byCode[code] = rm
	mgr.mu.Unlock()

	shouldAutoStart := mode == gunny.ModeSoloPvP ||
		(mode == gunny.ModeBossRaid && (maxPlayers == 1 || allyBots > 0 || (body.AutoStart != nil && *body.AutoStart)))
	if body.AutoStart != nil && !*body.AutoStart {
		shouldAutoStart = false
	}

	rm.mu.Lock()
	if shouldAutoStart {
		if mode == gunny.ModeSoloPvP {
			appendGunnyBotsLocked(rm, rm.MaxPlayers)
		} else if mode == gunny.ModeBossRaid && allyBots > 0 {
			target := 1 + allyBots
			if target > rm.MaxPlayers {
				target = rm.MaxPlayers
			}
			appendGunnyBotsLocked(rm, target)
		}
		if startErr := startGunnyGameLocked(r.Context(), st, rm); startErr != nil {
			rm.closed = true
			rm.presence.clear()
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			startErr.WriteResponse(w)
			return
		}
	}
	snap := rm.snapshotLocked(hostID)
	rm.mu.Unlock()

	publishGunnyRoomUpdate(st, snap)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusCreated, gunnyRoomEnvelopeResponse{Room: snap})
}

// GET /api/minigames/gunny/rooms/{id}
func getGunnyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := gunnyManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}
	callerID := ""
	if ident != nil {
		callerID = ident.PlayerID.String()
	}
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}
	reconnected := false
	if callerID != "" {
		reconnected = rm.touchSeatedPlayerLocked(callerID, time.Now().UTC())
	}
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	if reconnected {
		publishGunnyRoomUpdate(st, snap)
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, gunnyRoomEnvelopeResponse{Room: snap})
}

type joinGunnyRoomRequest struct {
	WeaponID string `json:"weaponId,omitempty"`
	AvatarID string `json:"avatarId,omitempty"`
	Team     int    `json:"team,omitempty"`
	Password string `json:"password,omitempty"`
}

// POST /api/minigames/gunny/rooms/{id}/join
func joinGunnyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:gunny:room:join", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[joinGunnyRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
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
	for i := range rm.Players {
		if rm.Players[i].ID == callerID {
			reconnected := rm.touchSeatedPlayerLocked(callerID, now)
			if !rm.Players[i].IsBot {
				rm.Players[i].Connected = true
			}
			snap := rm.snapshotLocked(callerID)
			rm.mu.Unlock()
			if reconnected {
				publishGunnyRoomUpdate(st, snap)
			}
			apperr.WriteExpressJSON(w, http.StatusOK, gunnyRoomEnvelopeResponse{Room: snap})
			return
		}
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Phòng đấu đã bắt đầu hoặc đã kết thúc").WriteResponse(w)
		return
	}
	if !checkRoomPasswordLocked(rm.Password, body.Password) {
		rm.mu.Unlock()
		writeLobbyErrorJSON(w, http.StatusForbidden, wrongRoomPasswordMsg)
		return
	}
	if len(rm.Players) >= rm.MaxPlayers {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Phòng đấu đã đủ số lượng xạ thủ").WriteResponse(w)
		return
	}

	wID := gunny.WeaponID(strings.ToLower(strings.TrimSpace(body.WeaponID)))
	if !gunny.IsValidWeaponID(wID) {
		wID = gunny.WeaponLuudan
	}
	aID := gunny.AvatarID(strings.ToLower(strings.TrimSpace(body.AvatarID)))
	if !gunny.IsValidAvatarID(aID) {
		aID = gunny.AvatarRanger
	}
	team := body.Team
	if rm.Mode == gunny.ModeBossRaid {
		team = 1
	} else if rm.PvPFormat == gunny.PvPFormatFFA {
		team = balancedGunnyTeam(rm.Players, rm.Mode, rm.PvPFormat)
	} else if team != 1 && team != 2 {
		team = balancedGunnyTeam(rm.Players, rm.Mode, rm.PvPFormat)
	}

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
	rm.Version++
	rm.UpdatedAt = now
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishGunnyRoomUpdate(st, snap)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, gunnyRoomEnvelopeResponse{Room: snap})
}

type updateGunnyLoadoutRequest struct {
	Name          *string `json:"name,omitempty"`
	WeaponID      string  `json:"weaponId,omitempty"`
	AvatarID      string  `json:"avatarId,omitempty"`
	MapID         string  `json:"mapId,omitempty"`
	BossID        string  `json:"bossId,omitempty"`
	PvEMode       string  `json:"pveMode,omitempty"`
	BossRushCount int     `json:"bossRushCount,omitempty"`
	PvPFormat     string  `json:"pvpFormat,omitempty"`
	MaxPlayers    int     `json:"maxPlayers,omitempty"`
	Team          int     `json:"team,omitempty"`
	IsPrivate     *bool   `json:"isPrivate,omitempty"`
	Password      *string `json:"password,omitempty"`
	ClearPassword bool    `json:"clearPassword,omitempty"`
	BotDifficulty string  `json:"botDifficulty,omitempty"`
	AIDifficulty  string  `json:"aiDifficulty,omitempty"`
	Ready         *bool   `json:"ready,omitempty"`
}

// POST /api/minigames/gunny/rooms/{id}/loadout
func updateGunnyLoadout(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:gunny:room:loadout", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[updateGunnyLoadoutRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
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
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Không thể đổi trang bị khi trận đấu đã bắt đầu").WriteResponse(w)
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
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Bạn không ở trong phòng đấu này").WriteResponse(w)
		return
	}
	rm.touchSeatedPlayerLocked(callerID, now)

	if wRaw := strings.ToLower(strings.TrimSpace(body.WeaponID)); wRaw != "" {
		if gunny.IsValidWeaponID(gunny.WeaponID(wRaw)) {
			rm.Players[seatIdx].WeaponID = gunny.WeaponID(wRaw)
		}
	}
	if aRaw := strings.ToLower(strings.TrimSpace(body.AvatarID)); aRaw != "" {
		if gunny.IsValidAvatarID(gunny.AvatarID(aRaw)) {
			rm.Players[seatIdx].AvatarID = gunny.AvatarID(aRaw)
		}
	}
	if (body.Team == 1 || body.Team == 2) && rm.Mode != gunny.ModeBossRaid && rm.PvPFormat != gunny.PvPFormatFFA {
		rm.Players[seatIdx].Team = body.Team
	}
	if body.Ready != nil {
		rm.Players[seatIdx].Ready = *body.Ready
	}
	if rm.HostActorID == callerID {
		applyHostLobbyFields(&rm.Name, &rm.IsPrivate, &rm.Password, nil, len(rm.Players), 1, 4, body.Name, body.IsPrivate, body.Password, body.ClearPassword, nil)
		rawDiff := strings.ToLower(strings.TrimSpace(body.BotDifficulty))
		if rawDiff == "" {
			rawDiff = strings.ToLower(strings.TrimSpace(body.AIDifficulty))
		}
		if d := gunny.BotDifficulty(rawDiff); d == gunny.BotEasy || d == gunny.BotMedium || d == gunny.BotHard {
			rm.BotDifficulty = d
		}
		explicitMap := strings.ToLower(strings.TrimSpace(body.MapID))
		if explicitMap != "" && gunny.IsValidMapID(gunny.MapID(explicitMap)) {
			rm.MapID = gunny.MapID(explicitMap)
		}
		if rm.Mode == gunny.ModeBossRaid {
			prevBoss := rm.BossID
			if pmRaw := strings.TrimSpace(body.PvEMode); pmRaw != "" {
				rm.PvEMode = gunny.NormalizePvEMode(gunny.PvEMode(pmRaw))
				if rm.PvEMode == gunny.PvEModeBossRush {
					rm.BossRushCount = gunny.NormalizeBossRushCount(maxIntVal(body.BossRushCount, rm.BossRushCount))
					rm.BossID = gunny.BossRushSequence(rm.BossRushCount)[0]
				}
			}
			if body.BossRushCount > 0 && rm.PvEMode == gunny.PvEModeBossRush {
				rm.BossRushCount = gunny.NormalizeBossRushCount(body.BossRushCount)
			}
			if bRaw := strings.ToLower(strings.TrimSpace(body.BossID)); bRaw != "" && rm.PvEMode != gunny.PvEModeBossRush {
				if gunny.IsValidBossID(gunny.BossID(bRaw)) {
					rm.BossID = gunny.BossID(bRaw)
				}
			}
			if explicitMap == "" && rm.BossID != prevBoss {
				rm.MapID = gunny.GetBossSpec(rm.BossID).MapID
			}
			if body.MaxPlayers >= 1 && body.MaxPlayers <= 4 && body.MaxPlayers >= len(rm.Players) {
				rm.MaxPlayers = body.MaxPlayers
			}
		} else {
			if body.MaxPlayers >= 2 && body.MaxPlayers <= 4 && body.MaxPlayers >= len(rm.Players) {
				rm.MaxPlayers = body.MaxPlayers
			}
			pfRaw := strings.TrimSpace(body.PvPFormat)
			if body.MaxPlayers > 0 || pfRaw != "" {
				candidate := rm.PvPFormat
				if pfRaw != "" {
					candidate = gunny.PvPFormat(pfRaw)
				}
				nextFmt := gunny.NormalizePvPFormat(candidate, rm.Mode, rm.MaxPlayers)
				if nextFmt != rm.PvPFormat {
					rm.PvPFormat = nextFmt
					for i := range rm.Players {
						if rm.PvPFormat == gunny.PvPFormatFFA {
							rm.Players[i].Team = (i % 4) + 1
						} else {
							rm.Players[i].Team = (i % 2) + 1
						}
					}
				}
			}
		}
	}

	rm.Version++
	rm.UpdatedAt = time.Now().UTC()
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishGunnyRoomUpdate(st, snap)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, gunnyRoomEnvelopeResponse{Room: snap})
}

type startGunnyRoomRequest struct {
	FillBots        bool `json:"fillBots,omitempty"`
	RequireAllReady bool `json:"requireAllReady,omitempty"`
}

// POST /api/minigames/gunny/rooms/{id}/start
func startGunnyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:gunny:room:start", 30, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[startGunnyRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := gunnyManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}
	if rm.HostActorID != callerID {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng mới có quyền bắt đầu trận đấu").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Trận đấu đã bắt đầu").WriteResponse(w)
		return
	}
	if body.RequireAllReady {
		for _, p := range rm.Players {
			if !p.IsBot && !p.IsHost && !p.Ready {
				rm.mu.Unlock()
				apperr.StatusMessage(http.StatusConflict, "Chưa phải tất cả người chơi đều sẵn sàng").WriteResponse(w)
				return
			}
		}
	}

	if body.FillBots || (rm.Mode != gunny.ModeBossRaid && len(rm.Players) < 2) {
		appendGunnyBotsLocked(rm, rm.MaxPlayers)
	}

	if startErr := startGunnyGameLocked(r.Context(), st, rm); startErr != nil {
		rm.mu.Unlock()
		startErr.WriteResponse(w)
		return
	}
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishGunnyRoomUpdate(st, snap)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, gunnyRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/gunny/rooms/{id}/action
func submitGunnyAction(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "mg:gunny:action", redisclient.ClientIP(r), 180, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[gunnyWireActionRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	mgr := gunnyManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}
	if rm.Game == nil {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Trận đấu chưa bắt đầu").WriteResponse(w)
		return
	}
	isMember := false
	for _, p := range rm.Players {
		if p.ID == callerID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
			isMember = true
			break
		}
	}
	if !isMember {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Bạn không phải xạ thủ trong phòng này").WriteResponse(w)
		return
	}

	now := time.Now().UTC()
	reconnected := rm.touchSeatedPlayerLocked(callerID, now)
	turnStart := rm.TurnStartedAt
	if turnStart.IsZero() {
		turnStart = rm.StartedAt
	}
	serverTurnSecs := int(now.Sub(turnStart).Seconds())
	if serverTurnSecs < 0 {
		serverTurnSecs = 0
	}
	if serverTurnSecs > 20 {
		serverTurnSecs = 20
	}

	prevTurn := rm.Game.TurnNumber
	prevActive := rm.Game.ActiveActorID
	if err := rm.Game.ApplyAction(callerID, body.toEngineAction(serverTurnSecs)); err != nil {
		var reclaimSnap GunnyRoomSnapshotDTO
		if reconnected {
			reclaimSnap = rm.snapshotLocked(callerID)
		}
		rm.mu.Unlock()
		if reconnected {
			publishGunnyRoomUpdate(st, reclaimSnap)
		}
		mapGunnyEngineError(err).WriteResponse(w)
		return
	}
	if rm.Game.TurnNumber != prevTurn || rm.Game.ActiveActorID != prevActive {
		rm.beginTurnLocked(now)
	}
	rm.Version++
	rm.UpdatedAt = now
	persistCompletedGunnyMatchIfNeeded(r.Context(), st, mgr, rm)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishGunnyRoomUpdate(st, snap)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, gunnyRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/gunny/rooms/{id}/step-ai
func stepGunnyAI(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if st != nil && !redisclient.EnforceRateLimit(w, r, st.Redis, "mg:gunny:step-ai", redisclient.ClientIP(r), 240, time.Minute) {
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
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Gunny").WriteResponse(w)
		return
	}
	if rm.Game == nil {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Trận đấu chưa bắt đầu").WriteResponse(w)
		return
	}
	isMember := false
	for _, p := range rm.Players {
		if p.ID == callerID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
			isMember = true
			break
		}
	}
	if !isMember {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Bạn không có quyền điều khiển phòng này").WriteResponse(w)
		return
	}

	now := time.Now().UTC()
	reconnected := rm.touchSeatedPlayerLocked(callerID, now)
	prevTurn := rm.Game.TurnNumber
	prevActive := rm.Game.ActiveActorID
	acted, err := rm.Game.StepAI()
	if err != nil {
		var reclaimSnap GunnyRoomSnapshotDTO
		if reconnected {
			reclaimSnap = rm.snapshotLocked(callerID)
		}
		rm.mu.Unlock()
		if reconnected {
			publishGunnyRoomUpdate(st, reclaimSnap)
		}
		mapGunnyEngineError(err).WriteResponse(w)
		return
	}
	if acted {
		if rm.Game.TurnNumber != prevTurn || rm.Game.ActiveActorID != prevActive {
			rm.beginTurnLocked(now)
		}
		rm.Version++
		rm.UpdatedAt = now
		persistCompletedGunnyMatchIfNeeded(r.Context(), st, mgr, rm)
	}
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	if acted || reconnected {
		publishGunnyRoomUpdate(st, snap)
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, gunnyStepAIResponse{Room: snap, Acted: acted})
}

func maxIntVal(a, b int) int {
	if a > b {
		return a
	}
	return b
}
