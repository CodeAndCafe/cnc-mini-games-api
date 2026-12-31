package minigamehandler

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func registerBauCuaJSONRoutes(mux routeRegistrar, st *state.AppState) {
	mux.HandleFunc("GET /api/minigames/baucua/rooms", func(w http.ResponseWriter, r *http.Request) {
		listBauCuaRooms(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/baucua/rooms", func(w http.ResponseWriter, r *http.Request) {
		createBauCuaRoom(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/baucua/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		getBauCuaRoom(w, r, st)
	})
	mux.HandleFunc("DELETE /api/minigames/baucua/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		deleteBauCuaRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/baucua/rooms/{id}/join", func(w http.ResponseWriter, r *http.Request) {
		joinBauCuaRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/baucua/rooms/{id}/leave", func(w http.ResponseWriter, r *http.Request) {
		leaveBauCuaRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/baucua/rooms/{id}/ready", func(w http.ResponseWriter, r *http.Request) {
		readyBauCuaRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/baucua/rooms/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		configBauCuaRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/baucua/rooms/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		startBauCuaRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/baucua/rooms/{id}/action", func(w http.ResponseWriter, r *http.Request) {
		actionBauCuaRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/baucua/rooms/{id}/rematch", func(w http.ResponseWriter, r *http.Request) {
		rematchBauCuaRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/baucua/solo/record", func(w http.ResponseWriter, r *http.Request) {
		recordBauCuaSoloMatch(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/baucua/leaderboard", func(w http.ResponseWriter, r *http.Request) {
		getBauCuaLeaderboard(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/baucua/history", func(w http.ResponseWriter, r *http.Request) {
		getBauCuaHistory(w, r, st)
	})
}

func mapBauCuaEngineError(err error) *apperr.AppError {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, baucua.ErrNotSeated):
		return apperr.StatusMessage(http.StatusForbidden, err.Error())
	case errors.Is(err, baucua.ErrInvalidPhase), errors.Is(err, baucua.ErrGameAlreadyOver), errors.Is(err, baucua.ErrAlreadyLocked):
		return apperr.StatusMessage(http.StatusConflict, err.Error())
	default:
		return apperr.StatusMessage(http.StatusBadRequest, err.Error())
	}
}

func pickUnusedBauCuaBotName(used map[string]bool, botIdx int) string {
	for i := 0; i < len(baucua.BotNames); i++ {
		cand := baucua.BotNames[(botIdx+i)%len(baucua.BotNames)]
		if !used[cand] {
			used[cand] = true
			return cand
		}
	}
	return fmt.Sprintf("Bot Tết #%d", botIdx+1)
}

// GET /api/minigames/baucua/rooms
func listBauCuaRooms(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:rooms", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bauCuaManagerForState(st)
	rooms := mgr.listPublicRooms(ident)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bauCuaRoomsListResponse{Rooms: rooms})
}

type createBauCuaRoomRequest struct {
	Name         string `json:"name"`
	Mode         string `json:"mode"`
	MaxPlayers   int    `json:"maxPlayers"`
	IsPrivate    bool   `json:"isPrivate"`
	Password     string `json:"password,omitempty"`
	IsSoloAI     bool   `json:"isSoloAi"`
	BotFill      *bool  `json:"botFill,omitempty"`
	RequestedAI  *int   `json:"requestedAi,omitempty"`
	AIDifficulty string `json:"aiDifficulty"`
}

// POST /api/minigames/baucua/rooms
func createBauCuaRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:room:create", 25, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[createBauCuaRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	mode := baucua.ParseMode(body.Mode)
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
	diff := baucua.ParseAIDifficulty(body.AIDifficulty)

	botFill := body.IsSoloAI
	if body.BotFill != nil {
		botFill = *body.BotFill
	}
	requestedAI := 0
	if body.RequestedAI != nil && *body.RequestedAI > 0 {
		requestedAI = *body.RequestedAI
		if requestedAI > maxPlayers-1 {
			requestedAI = maxPlayers - 1
		}
	} else if body.IsSoloAI || botFill {
		requestedAI = maxPlayers - 1
	}

	mgr := bauCuaManagerForState(st)
	hostID := ident.PlayerID.String()
	mgr.deleteSoleHostWaitingRooms(st, hostID)

	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng Bầu Cua đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	roomName := mgmodel.SanitizeGuestDisplayName(body.Name)
	if roomName == "" {
		roomName = fmt.Sprintf("Sới Bầu Cua %s", code)
	}
	now := mgr.nowUTC()
	rm := &bauCuaRoom{
		ID:           roomID,
		Code:         code,
		Name:         roomName,
		HostActorID:  hostID,
		Status:       "waiting",
		Mode:         mode,
		MaxPlayers:   maxPlayers,
		IsPrivate:    body.IsPrivate || body.IsSoloAI,
		Password:     sanitizeRoomPassword(body.Password),
		IsSoloAI:     body.IsSoloAI,
		BotFill:      botFill,
		RequestedAI:  requestedAI,
		AIDifficulty: diff,
		Players: []BauCuaRoomPlayerSummaryDTO{{
			ID:          hostID,
			SeatIndex:   0,
			PlayerType:  baucua.PlayerType(ident.PlayerType),
			PlayerID:    &hostID,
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
	rm.presence.initPlayer(hostID, now)
	mgr.byID[roomID] = rm
	mgr.byCode[code] = rm
	mgr.mu.Unlock()

	rm.mu.RLock()
	snap := rm.snapshotLocked(hostID)
	rm.mu.RUnlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusCreated, bauCuaRoomEnvelopeResponse{Room: snap})
}

// GET /api/minigames/baucua/rooms/{id}
func getBauCuaRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:room:get", 240, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bauCuaManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	viewerID := ""
	if ident != nil {
		viewerID = ident.PlayerID.String()
	}

	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	reconnected := false
	if viewerID != "" {
		reconnected = rm.touchSeatedPlayerLocked(viewerID, mgr.nowUTC())
	}
	snap := rm.snapshotLocked(viewerID)
	rm.mu.Unlock()
	if reconnected {
		publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bauCuaRoomEnvelopeResponse{Room: snap})
}

type joinBauCuaRoomRequest struct {
	Password string `json:"password,omitempty"`
}

// POST /api/minigames/baucua/rooms/{id}/join
func joinBauCuaRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:room:join", 40, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := decodeOptionalJSON[joinBauCuaRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bauCuaManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()

	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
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
				publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
			}
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, bauCuaRoomEnvelopeResponse{Room: snap})
			return
		}
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Sới Bầu Cua đã bắt đầu, không thể tham gia thêm").WriteResponse(w)
		return
	}
	if !checkRoomPasswordLocked(rm.Password, body.Password) {
		rm.mu.Unlock()
		writeLobbyErrorJSON(w, http.StatusForbidden, wrongRoomPasswordMsg)
		return
	}
	if rm.IsSoloAI {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Đây là phòng đấu đơn với Bot").WriteResponse(w)
		return
	}
	if len(rm.Players) >= rm.MaxPlayers {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Sới Bầu Cua đã đủ người chơi").WriteResponse(w)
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
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bauCuaRoomEnvelopeResponse{Room: snap})
}

type readyBauCuaRequest struct {
	Ready *bool `json:"ready,omitempty"`
}

// POST /api/minigames/baucua/rooms/{id}/ready
func readyBauCuaRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:room:ready", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	var body readyBauCuaRequest
	if r.Body != nil && r.Body != http.NoBody && r.ContentLength != 0 {
		if decoded, err := apperr.DecodeAppJSON[readyBauCuaRequest](r); err == nil {
			body = decoded
		}
	}

	mgr := bauCuaManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()

	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Chỉ có thể đổi trạng thái sẵn sàng trong phòng chờ").WriteResponse(w)
		return
	}
	found := false
	for i := range rm.Players {
		if rm.Players[i].ID == callerID && !rm.Players[i].IsBot {
			found = true
			if body.Ready != nil {
				rm.Players[i].Ready = *body.Ready
			} else {
				rm.Players[i].Ready = !rm.Players[i].Ready
			}
			rm.touchSeatedPlayerLocked(callerID, now)
			break
		}
	}
	if !found {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Bạn không có mặt trong phòng chờ này").WriteResponse(w)
		return
	}
	rm.bumpVersionAndTouchLocked(now)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bauCuaRoomEnvelopeResponse{Room: snap})
}

type configBauCuaRoomRequest struct {
	Name          *string `json:"name,omitempty"`
	Mode          *string `json:"mode,omitempty"`
	MaxPlayers    *int    `json:"maxPlayers,omitempty"`
	IsPrivate     *bool   `json:"isPrivate,omitempty"`
	Password      *string `json:"password,omitempty"`
	ClearPassword bool    `json:"clearPassword,omitempty"`
	BotFill       *bool   `json:"botFill,omitempty"`
	RequestedAI   *int    `json:"requestedAi,omitempty"`
	AIDifficulty  *string `json:"aiDifficulty,omitempty"`
	BotDifficulty *string `json:"botDifficulty,omitempty"`
}

// POST /api/minigames/baucua/rooms/{id}/config
func configBauCuaRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:room:config", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[configBauCuaRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bauCuaManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()

	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	if rm.HostActorID != callerID {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng mới có thể đổi cài đặt Bầu Cua").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Không thể đổi cài đặt khi ván Bầu Cua đã bắt đầu").WriteResponse(w)
		return
	}

	applyHostLobbyFields(
		&rm.Name, &rm.IsPrivate, &rm.Password, &rm.MaxPlayers,
		len(rm.Players), baucua.MinPlayers, baucua.MaxPlayers,
		body.Name, body.IsPrivate, body.Password, body.ClearPassword, body.MaxPlayers,
	)
	if body.Mode != nil {
		rm.Mode = baucua.ParseMode(*body.Mode)
	}
	if body.BotFill != nil {
		rm.BotFill = *body.BotFill
	}
	if body.RequestedAI != nil {
		ai := *body.RequestedAI
		if ai < 0 {
			ai = 0
		}
		if ai > rm.MaxPlayers-1 {
			ai = rm.MaxPlayers - 1
		}
		rm.RequestedAI = ai
	}
	if body.AIDifficulty != nil {
		rm.AIDifficulty = baucua.ParseAIDifficulty(*body.AIDifficulty)
	} else if body.BotDifficulty != nil {
		rm.AIDifficulty = baucua.ParseAIDifficulty(*body.BotDifficulty)
	}
	rm.touchSeatedPlayerLocked(callerID, now)
	rm.bumpVersionAndTouchLocked(now)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bauCuaRoomEnvelopeResponse{Room: snap})
}

type startBauCuaRoomRequest struct {
	RequireAllReady bool `json:"requireAllReady,omitempty"`
}

// POST /api/minigames/baucua/rooms/{id}/start
func startBauCuaRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:room:start", 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := decodeOptionalJSON[startBauCuaRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bauCuaManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()

	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	if rm.HostActorID != callerID {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng mới có quyền bắt đầu sới Bầu Cua").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván Bầu Cua đã bắt đầu rồi").WriteResponse(w)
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

	// Fill requested AI bots (or auto-fill bots when BotFill/IsSoloAI enabled or single human needs opponent).
	targetBots := rm.RequestedAI
	if rm.IsSoloAI || rm.BotFill {
		if need := rm.MaxPlayers - len(rm.Players); need > targetBots {
			targetBots = need
		}
	}
	if len(rm.Players)+targetBots < baucua.MinPlayers {
		if !rm.BotFill && rm.RequestedAI == 0 && !rm.IsSoloAI {
			rm.mu.Unlock()
			apperr.StatusMessage(http.StatusConflict, "Cần ít nhất 2 người chơi (hoặc bật thêm Bot) để bắt đầu").WriteResponse(w)
			return
		}
		targetBots = baucua.MinPlayers - len(rm.Players)
	}
	if len(rm.Players)+targetBots > rm.MaxPlayers {
		targetBots = rm.MaxPlayers - len(rm.Players)
	}

	usedNames := make(map[string]bool, len(rm.Players)+targetBots)
	for _, p := range rm.Players {
		usedNames[p.DisplayName] = true
	}
	for i := 0; i < targetBots; i++ {
		botID := fmt.Sprintf("bot-baucua-%d", i+1)
		botName := pickUnusedBauCuaBotName(usedNames, i)
		rm.Players = append(rm.Players, BauCuaRoomPlayerSummaryDTO{
			ID:            botID,
			SeatIndex:     len(rm.Players),
			PlayerType:    baucua.PlayerTypeBot,
			DisplayName:   botName,
			IsHost:        false,
			IsBot:         true,
			BotDifficulty: rm.AIDifficulty,
			Ready:         true,
			Connected:     true,
		})
	}

	// Lookup current human ELOs.
	keys := make([]mgmodel.PlayerKey, 0, len(rm.Players))
	for _, p := range rm.Players {
		if !p.IsBot {
			if uid, err := uuid.Parse(p.ID); err == nil {
				keys = append(keys, mgmodel.PlayerKey{PlayerType: string(p.PlayerType), PlayerID: uid})
			}
		}
	}
	eloMap := make(map[mgmodel.PlayerKey]mgmodel.BauCuaPlayerStats, len(keys))
	if st != nil && st.DB != nil {
		eloMap = mgmodel.LookupBauCuaPlayerStats(r.Context(), st.DB, keys)
	} else {
		for _, k := range keys {
			eloMap[k] = mgr.lookupMemBauCuaStats(k.PlayerType, k.PlayerID)
		}
	}

	configs := make([]baucua.PlayerConfig, len(rm.Players))
	botStyleIdx := 0
	for i, p := range rm.Players {
		curELO := baucua.DefaultELO
		if !p.IsBot {
			if uid, err := uuid.Parse(p.ID); err == nil {
				if stats, ok := eloMap[mgmodel.PlayerKey{PlayerType: string(p.PlayerType), PlayerID: uid}]; ok && stats.EloRating > 0 {
					curELO = stats.EloRating
				}
			}
		}
		style := ""
		if p.IsBot {
			style = baucua.BotStyles[botStyleIdx%len(baucua.BotStyles)]
			botStyleIdx++
		}
		configs[i] = baucua.PlayerConfig{
			ID:            p.ID,
			SeatIndex:     i,
			PlayerType:    p.PlayerType,
			DisplayName:   p.DisplayName,
			Username:      derefOptString(p.Username),
			AvatarURL:     derefOptString(p.AvatarURL),
			AvatarSeed:    derefOptString(p.AvatarSeed),
			IsBot:         p.IsBot,
			BotDifficulty: p.BotDifficulty,
			BotStyle:      style,
			CurrentELO:    curELO,
		}
	}

	matchID := base.GenerateUUID()
	game, err := baucua.NewGame(matchID.String(), rm.Mode, randomSeedInt64(), configs)
	if err != nil {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusBadRequest, err.Error()).WriteResponse(w)
		return
	}

	rm.MatchID = matchID
	rm.Game = game
	rm.Status = "playing"
	rm.StartedAt = now
	rm.FinishedAt = nil
	rm.MatchPersisted = false
	rm.VerifiedResult = nil
	rm.touchAllHumansLocked(now)
	rm.bumpVersionAndTouchLocked(now)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bauCuaRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/baucua/rooms/{id}/action
func actionBauCuaRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:room:action", 300, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[bauCuaWireActionRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	action := body.toEngineAction()

	mgr := bauCuaManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()

	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Bầu Cua 3D").WriteResponse(w)
		return
	}
	if rm.Game == nil || rm.Status == "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván Bầu Cua chưa bắt đầu").WriteResponse(w)
		return
	}
	reconnected := rm.touchSeatedPlayerLocked(callerID, now)

	if action.Type == baucua.ActionShakeReveal {
		isHost := rm.HostActorID == callerID
		isDealer := rm.Game.DealerSeat >= 0 && rm.Game.DealerSeat < len(rm.Game.Players) && rm.Game.Players[rm.Game.DealerSeat].ID == callerID
		if !isHost && !isDealer && !rm.Game.AllHumansLocked() {
			ver := rm.Version
			rm.mu.Unlock()
			if reconnected {
				publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
			}
			apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng, nhà cái, hoặc khi mọi người đã chốt cược mới được lắc bát").WriteResponse(w)
			return
		}
	}

	if err := rm.Game.ApplyAction(callerID, action); err != nil {
		ver := rm.Version
		rm.mu.Unlock()
		if reconnected {
			publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		}
		mapBauCuaEngineError(err).WriteResponse(w)
		return
	}

	if rm.Game.Phase == baucua.PhaseMatchOver {
		persistCompletedBauCuaMatchIfNeeded(r.Context(), st, mgr, rm)
	}
	rm.bumpVersionAndTouchLocked(now)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bauCuaRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/baucua/rooms/{id}/leave
func leaveBauCuaRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:baucua:room:leave", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := bauCuaManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bauCuaLeaveRoomResponse{OK: true})
		return
	}
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()

	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bauCuaLeaveRoomResponse{OK: true})
		return
	}

	wasSeated := false
	for i := range rm.Players {
		if rm.Players[i].ID == callerID && (!rm.Players[i].IsBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
			wasSeated = true
			break
		}
	}
	if !wasSeated {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bauCuaLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	if rm.Status == "waiting" {
		rm.presence.remove(callerID)
		rm.removeWaitingHumansLocked(map[string]bool{callerID: true})
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			roomID, roomCode := rm.ID, rm.Code
			rm.mu.Unlock()
			mgr.roomIndex.delete(roomID, roomCode)
			publishMinigameRoomClosed(st, roomID, "empty")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, bauCuaLeaveRoomResponse{OK: true})
			return
		}
		if rm.HostActorID == callerID {
			if nextHost := rm.pickReplacementHostLocked(); nextHost != "" {
				rm.assignHostLocked(nextHost)
			}
		}
		rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bauCuaLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	if rm.Status == "playing" {
		rm.presence.remove(callerID)
		rm.convertPlayingHumansToBotsLocked(map[string]bool{callerID: true})
		delete(rm.disconnectedBotOrigin, callerID)
		for i := range rm.Players {
			if rm.Players[i].ID == callerID {
				rm.Players[i].IsBotTakeover = false
				break
			}
		}
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			roomID, roomCode := rm.ID, rm.Code
			rm.mu.Unlock()
			mgr.roomIndex.delete(roomID, roomCode)
			publishMinigameRoomClosed(st, roomID, "empty")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, bauCuaLeaveRoomResponse{OK: true})
			return
		}
		if rm.HostActorID == callerID {
			if nextHost := rm.pickReplacementHostLocked(); nextHost != "" {
				rm.assignHostLocked(nextHost)
			}
		}
		rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bauCuaLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	// Finished room: mark player disconnected idempotently (no duplicate version bump).
	changed := false
	for i := range rm.Players {
		if rm.Players[i].ID == callerID && rm.Players[i].Connected {
			rm.Players[i].Connected = false
			changed = true
			break
		}
	}
	rm.presence.markLeft(callerID, now)
	if changed {
		rm.bumpVersionAndTouchLocked(now)
	}
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	if changed {
		publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bauCuaLeaveRoomResponse{OK: true, Room: &snap})
}
