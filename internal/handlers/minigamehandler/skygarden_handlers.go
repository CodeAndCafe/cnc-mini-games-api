package minigamehandler

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/skygarden"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

var skyGardenBotNames = []string{
	"Tiên Mây Minh Anh",
	"Chủ Vườn Gia Bảo",
	"Nghệ Nhân Thảo Nguyên",
	"Nhà Giả Kim Quốc Huy",
}

func registerSkyGardenJSONRoutes(mux *http.ServeMux, st *state.AppState) {
	// Persistent Zen Garden & Social Neighbor endpoints
	mux.HandleFunc("GET /api/minigames/skygarden/garden", func(w http.ResponseWriter, r *http.Request) {
		getSkyGarden(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/garden/action", func(w http.ResponseWriter, r *http.Request) {
		postSkyGardenAction(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/skygarden/neighbors", func(w http.ResponseWriter, r *http.Request) {
		listSkyGardenNeighbors(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/skygarden/neighbors/{targetId}", func(w http.ResponseWriter, r *http.Request) {
		getSkyGardenNeighbor(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/neighbors/{targetId}/interact", func(w http.ResponseWriter, r *http.Request) {
		interactSkyGardenNeighbor(w, r, st)
	})

	// Unified Arcade Rooms, Solo Submit, Leaderboard & History endpoints
	mux.HandleFunc("GET /api/minigames/skygarden/rooms", func(w http.ResponseWriter, r *http.Request) {
		listSkyGardenRooms(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/rooms", func(w http.ResponseWriter, r *http.Request) {
		createSkyGardenRoom(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/skygarden/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		getSkyGardenRoom(w, r, st)
	})
	mux.HandleFunc("DELETE /api/minigames/skygarden/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		deleteSkyGardenRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/rooms/{id}/join", func(w http.ResponseWriter, r *http.Request) {
		joinSkyGardenRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/rooms/{id}/leave", func(w http.ResponseWriter, r *http.Request) {
		leaveSkyGardenRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/rooms/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		configSkyGardenRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/rooms/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		startSkyGardenRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/rooms/{id}/action", func(w http.ResponseWriter, r *http.Request) {
		submitSkyGardenAction(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/rooms/{id}/rematch", func(w http.ResponseWriter, r *http.Request) {
		rematchSkyGardenRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/solo", func(w http.ResponseWriter, r *http.Request) {
		recordSkyGardenSolo(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/skygarden/leaderboard", func(w http.ResponseWriter, r *http.Request) {
		getSkyGardenLeaderboard(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/skygarden/history", func(w http.ResponseWriter, r *http.Request) {
		getSkyGardenHistory(w, r, st)
	})
}

func appendSkyGardenBotsLocked(rm *skyGardenRoom, count int) {
	botIdx := 0
	for _, p := range rm.Players {
		if p.IsBot {
			botIdx++
		}
	}
	for i := 0; i < count && len(rm.Players) < rm.MaxPlayers; i++ {
		name := skyGardenBotNames[botIdx%len(skyGardenBotNames)]
		botIdx++
		rm.Players = append(rm.Players, SkyGardenRoomPlayerSummaryDTO{
			ID:            fmt.Sprintf("sg_bot_%s_%d", rm.Code, botIdx),
			SeatIndex:     len(rm.Players),
			PlayerType:    skygarden.PlayerTypeBot,
			PlayerID:      nil,
			DisplayName:   name,
			IsHost:        false,
			IsBot:         true,
			BotDifficulty: rm.AIDifficulty,
			Ready:         true,
			Connected:     true,
		})
	}
}

func startSkyGardenGameLocked(ctx context.Context, st *state.AppState, mgr *SkyGardenRoomManager, rm *skyGardenRoom) *apperr.AppError {
	if len(rm.Players) < skygarden.MinRoomPlayers {
		return apperr.StatusMessage(http.StatusBadRequest, "Cần ít nhất 2 người chơi để bắt đầu phòng Vườn Mây")
	}

	var eloKeys []mgmodel.PlayerKey
	for _, pl := range rm.Players {
		if !pl.IsBot {
			if uid, err := uuid.Parse(pl.ID); err == nil {
				eloKeys = append(eloKeys, mgmodel.PlayerKey{PlayerType: string(pl.PlayerType), PlayerID: uid})
			}
		}
	}
	eloMap := map[mgmodel.PlayerKey]mgmodel.SkyGardenPlayerStats{}
	if st != nil && st.DB != nil && len(eloKeys) > 0 {
		eloMap = mgmodel.LookupSkyGardenPlayerStats(ctx, st.DB, eloKeys)
	}

	cfgs := make([]skygarden.RoomPlayerConfig, len(rm.Players))
	for i, pl := range rm.Players {
		curELO := skygarden.DefaultELO
		if !pl.IsBot {
			if uid, err := uuid.Parse(pl.ID); err == nil {
				k := mgmodel.PlayerKey{PlayerType: string(pl.PlayerType), PlayerID: uid}
				if st != nil && st.DB != nil {
					if s, ok := eloMap[k]; ok && s.EloRating > 0 {
						curELO = s.EloRating
					}
				} else {
					if s := mgr.lookupMemSkyGardenStats(string(pl.PlayerType), uid); s.EloRating > 0 {
						curELO = s.EloRating
					}
				}
			}
		}
		cfgs[i] = skygarden.RoomPlayerConfig{
			ID:            pl.ID,
			SeatIndex:     i,
			PlayerType:    pl.PlayerType,
			DisplayName:   pl.DisplayName,
			Username:      derefOptString(pl.Username),
			AvatarURL:     derefOptString(pl.AvatarURL),
			AvatarSeed:    derefOptString(pl.AvatarSeed),
			IsBot:         pl.IsBot,
			BotDifficulty: pl.BotDifficulty,
			CurrentELO:    curELO,
		}
	}

	now := mgr.nowUTC()
	matchID := base.GenerateUUID()
	dur := rm.MatchDurationSec
	if dur <= 0 {
		dur = skygarden.DefaultMatchSec
	}
	rg, err := skygarden.NewRoomGame(matchID.String(), rm.Mode, cfgs, dur, now.Unix())
	if err != nil {
		return apperr.BadRequest(err.Error())
	}
	rm.MatchID = matchID
	rm.Game = rg
	rm.Status = "playing"
	rm.StartedAt = now
	rm.UpdatedAt = now
	rm.touchAllHumansLocked(now)
	rm.Version++
	return nil
}

// GET /api/minigames/skygarden/rooms
func listSkyGardenRooms(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	rooms := skyGardenManagerForState(st).listPublicRooms(ident)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenRoomsListResponse{Rooms: rooms})
}

// POST /api/minigames/skygarden/rooms
func createSkyGardenRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:room:create", 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[createSkyGardenRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	mode := skygarden.ParseMode(strings.ToLower(strings.TrimSpace(body.Mode)), skygarden.ModeHarvestFestival)
	maxPlayers := body.MaxPlayers
	if maxPlayers < skygarden.MinRoomPlayers {
		maxPlayers = skygarden.MaxRoomPlayers
	}
	if maxPlayers > skygarden.MaxRoomPlayers {
		maxPlayers = skygarden.MaxRoomPlayers
	}
	diff := skygarden.ParseAIDifficulty(strings.ToLower(strings.TrimSpace(body.AIDifficulty)))
	dur := body.MatchDurationSec
	if dur < 60 || dur > 600 {
		dur = skygarden.DefaultMatchSec
	}

	mgr := skyGardenManagerForState(st)
	hostID := ident.PlayerID.String()
	mgr.deleteSoleHostWaitingRooms(st, hostID)

	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng Vườn Mây đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	roomName := mgmodel.SanitizeGuestDisplayName(body.Name)
	if roomName == "" {
		roomName = fmt.Sprintf("Vườn Mây %s", code)
	}
	now := mgr.nowUTC()
	reqAI := body.AICount
	if reqAI < 0 {
		reqAI = 0
	}
	if reqAI > maxPlayers-1 {
		reqAI = maxPlayers - 1
	}

	rm := &skyGardenRoom{
		ID:               roomID,
		Code:             code,
		Name:             roomName,
		HostActorID:      hostID,
		Status:           "waiting",
		Mode:             mode,
		MaxPlayers:       maxPlayers,
		IsPrivate:        body.IsPrivate,
		Password:         sanitizeRoomPassword(body.Password),
		IsSoloAI:         body.IsSoloAI,
		BotFill:          body.BotFill || body.IsSoloAI,
		RequestedAI:      reqAI,
		AIDifficulty:     diff,
		MatchDurationSec: dur,
		Players: []SkyGardenRoomPlayerSummaryDTO{{
			ID:          hostID,
			SeatIndex:   0,
			PlayerType:  skygarden.PlayerType(ident.PlayerType),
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
		StartedAt: now,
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
	apperr.WriteExpressJSON(w, http.StatusCreated, skyGardenRoomEnvelopeResponse{Room: snap})
}

// GET /api/minigames/skygarden/rooms/{id}
func getSkyGardenRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := skyGardenManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}
	callerID := ""
	if ident != nil {
		callerID = ident.PlayerID.String()
	}
	now := mgr.nowUTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}
	reconnected := false
	if callerID != "" {
		reconnected = rm.touchSeatedPlayerLocked(callerID, now)
	}
	if rm.Status == "playing" && rm.Game != nil {
		if rm.Game.Tick(now.Unix()) {
			rm.bumpVersionAndTouchLocked(now)
			persistCompletedSkyGardenMatchIfNeeded(r.Context(), st, mgr, rm)
			reconnected = true
		}
	}
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	if reconnected {
		publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/skygarden/rooms/{id}/join
func joinSkyGardenRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:room:join", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := decodeOptionalJSON[joinSkyGardenRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := skyGardenManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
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
			apperr.WriteExpressJSON(w, http.StatusOK, skyGardenRoomEnvelopeResponse{Room: snap})
			return
		}
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Phòng Vườn Mây đã bắt đầu hoặc kết thúc").WriteResponse(w)
		return
	}
	if !checkRoomPasswordLocked(rm.Password, body.Password) {
		rm.mu.Unlock()
		writeLobbyErrorJSON(w, http.StatusForbidden, wrongRoomPasswordMsg)
		return
	}
	if len(rm.Players) >= rm.MaxPlayers {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Phòng Vườn Mây đã đủ số người chơi").WriteResponse(w)
		return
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
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/skygarden/rooms/{id}/config
func configSkyGardenRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:room:config", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[configSkyGardenRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := skyGardenManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Không thể đổi cấu hình khi ván Vườn Mây đã bắt đầu").WriteResponse(w)
		return
	}
	if rm.HostActorID != callerID {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng mới có thể đổi cấu hình").WriteResponse(w)
		return
	}
	rm.touchSeatedPlayerLocked(callerID, now)
	applyHostLobbyFields(
		&rm.Name, &rm.IsPrivate, &rm.Password, &rm.MaxPlayers,
		len(rm.Players), skygarden.MinRoomPlayers, skygarden.MaxRoomPlayers,
		body.Name, body.IsPrivate, body.Password, body.ClearPassword, body.MaxPlayers,
	)
	if rawMode := strings.ToLower(strings.TrimSpace(body.Mode)); rawMode != "" {
		rm.Mode = skygarden.ParseMode(rawMode, rm.Mode)
	}
	if body.BotFill != nil {
		rm.BotFill = *body.BotFill
	}
	if rawDiff := strings.ToLower(strings.TrimSpace(body.AIDifficulty)); rawDiff != "" {
		rm.AIDifficulty = skygarden.ParseAIDifficulty(rawDiff)
	}
	rm.bumpVersionAndTouchLocked(now)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/skygarden/rooms/{id}/start
func startSkyGardenRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:room:start", 30, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := decodeOptionalJSON[startSkyGardenRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := skyGardenManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}
	callerID := ident.PlayerID.String()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}
	if rm.HostActorID != callerID {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng mới có quyền bắt đầu ván Vườn Mây").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván Vườn Mây đã bắt đầu").WriteResponse(w)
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
	if body.FillBots || rm.BotFill || rm.IsSoloAI || len(rm.Players) < skygarden.MinRoomPlayers {
		need := rm.MaxPlayers - len(rm.Players)
		if !body.FillBots && !rm.BotFill && rm.RequestedAI > 0 && rm.RequestedAI < need {
			need = rm.RequestedAI
		}
		if need > 0 {
			appendSkyGardenBotsLocked(rm, need)
		}
	}
	if startErr := startSkyGardenGameLocked(r.Context(), st, mgr, rm); startErr != nil {
		rm.mu.Unlock()
		startErr.WriteResponse(w)
		return
	}
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/skygarden/rooms/{id}/action
func submitSkyGardenAction(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:room:action", 240, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[skygarden.GardenActionPayload](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := skyGardenManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}
	if rm.Game == nil {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván Vườn Mây chưa bắt đầu").WriteResponse(w)
		return
	}
	if !rm.isSeatedHumanLocked(callerID) && !rm.isDisconnectedBotTakeoverLocked(callerID) {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Bạn không phải người chơi trong phòng Vườn Mây này").WriteResponse(w)
		return
	}
	rm.touchSeatedPlayerLocked(callerID, now)

	res, err := rm.Game.ApplyRoomAction(callerID, body, now.Unix())
	if err != nil {
		rm.mu.Unlock()
		mapSkyGardenEngineError(err).WriteResponse(w)
		return
	}
	rm.bumpVersionAndTouchLocked(now)
	persistCompletedSkyGardenMatchIfNeeded(r.Context(), st, mgr, rm)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenRoomActionResponse{Room: snap, Result: res})
}

// POST /api/minigames/skygarden/rooms/{id}/leave
func leaveSkyGardenRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:room:leave", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := skyGardenManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
		return
	}
	callerID := ident.PlayerID.String()
	now := mgr.nowUTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Vườn Mây").WriteResponse(w)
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
		apperr.WriteExpressJSON(w, http.StatusOK, skyGardenLeaveRoomResponse{OK: true, Room: &snap})
		return
	}
	if rm.Status == "waiting" {
		next := make([]SkyGardenRoomPlayerSummaryDTO, 0, len(rm.Players))
		for _, p := range rm.Players {
			if p.ID == callerID {
				continue
			}
			p.SeatIndex = len(next)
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
			apperr.WriteExpressJSON(w, http.StatusOK, skyGardenLeaveRoomResponse{OK: true, Room: nil})
			return
		}
		if rm.HostActorID == callerID {
			rm.assignHostLocked(rm.pickReplacementHostLocked())
		}
		rm.bumpVersionAndTouchLocked(now)
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
		apperr.WriteExpressJSON(w, http.StatusOK, skyGardenLeaveRoomResponse{OK: true, Room: &snap})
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
			publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
		} else {
			notifyLobbyChanged(st)
		}
		apperr.WriteExpressJSON(w, http.StatusOK, skyGardenLeaveRoomResponse{OK: true, Room: &snap})
		return
	}
	if rm.Players[seatIdx].IsBot && !rm.isDisconnectedBotTakeoverLocked(callerID) {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.WriteExpressJSON(w, http.StatusOK, skyGardenLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	delete(rm.disconnectedBotOrigin, callerID)
	rm.Players[seatIdx].Connected = false
	rm.Players[seatIdx].IsHost = false
	rm.Players[seatIdx].IsBot = true
	rm.Players[seatIdx].PlayerType = skygarden.PlayerTypeBot
	rm.Players[seatIdx].BotDifficulty = skygarden.AIMedium
	rm.Players[seatIdx].IsBotTakeover = false
	rm.presence.remove(callerID)
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if rm.Game.Players[j].ID == callerID {
				rm.Game.Players[j].IsBot = true
				rm.Game.Players[j].PlayerType = skygarden.PlayerTypeBot
				rm.Game.Players[j].BotDifficulty = skygarden.AIMedium
			}
		}
	}
	if len(rm.humanIDsLocked()) == 0 {
		rm.closeLocked("empty")
		roomID := rm.ID
		rm.mu.Unlock()
		mgr.deleteRoom(rm)
		publishMinigameRoomClosed(st, roomID, "empty")
		apperr.WriteExpressJSON(w, http.StatusOK, skyGardenLeaveRoomResponse{OK: true, Room: nil})
		return
	}
	if rm.HostActorID == callerID {
		rm.assignHostLocked(rm.pickReplacementHostLocked())
	}
	rm.bumpVersionAndTouchLocked(now)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "state_update", "")
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenLeaveRoomResponse{OK: true, Room: &snap})
}
