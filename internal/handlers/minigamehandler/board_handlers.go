package minigamehandler

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/domino"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/weiqi"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

var boardBotNames = []string{
	"Đại Sư Bạch Ngọc",
	"Kỳ Thủ Minh Triết",
	"Huyền Thoại Cẩm Thạch",
	"Cao Thủ Hoàng Kim",
}

func registerBoardJSONRoutes(mux *http.ServeMux, st *state.AppState) {
	for _, slug := range boardgame.AllSlugs {
		s := slug
		prefix := fmt.Sprintf("/api/minigames/%s", s)
		mux.HandleFunc("GET "+prefix+"/rooms", func(w http.ResponseWriter, r *http.Request) {
			listBoardRooms(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/rooms", func(w http.ResponseWriter, r *http.Request) {
			createBoardRoom(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/rooms/quick-join", func(w http.ResponseWriter, r *http.Request) {
			quickJoinBoardRoom(w, r, st, s)
		})
		mux.HandleFunc("GET "+prefix+"/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
			getBoardRoom(w, r, st, s)
		})
		mux.HandleFunc("DELETE "+prefix+"/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
			deleteBoardRoom(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/rooms/{id}/join", func(w http.ResponseWriter, r *http.Request) {
			joinBoardRoom(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/rooms/{id}/leave", func(w http.ResponseWriter, r *http.Request) {
			leaveBoardRoom(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/rooms/{id}/config", func(w http.ResponseWriter, r *http.Request) {
			configBoardRoom(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/rooms/{id}/ready", func(w http.ResponseWriter, r *http.Request) {
			readyBoardRoom(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/rooms/{id}/kick", func(w http.ResponseWriter, r *http.Request) {
			kickBoardRoomPlayer(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/rooms/{id}/start", func(w http.ResponseWriter, r *http.Request) {
			startBoardRoom(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/rooms/{id}/action", func(w http.ResponseWriter, r *http.Request) {
			submitBoardAction(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/rooms/{id}/step-ai", func(w http.ResponseWriter, r *http.Request) {
			stepBoardAI(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/rooms/{id}/rematch", func(w http.ResponseWriter, r *http.Request) {
			rematchBoardRoom(w, r, st, s)
		})
		mux.HandleFunc("POST "+prefix+"/solo/record", func(w http.ResponseWriter, r *http.Request) {
			recordBoardSolo(w, r, st, s)
		})
		mux.HandleFunc("GET "+prefix+"/leaderboard", func(w http.ResponseWriter, r *http.Request) {
			getBoardLeaderboard(w, r, st, s)
		})
		mux.HandleFunc("GET "+prefix+"/history", func(w http.ResponseWriter, r *http.Request) {
			getBoardHistory(w, r, st, s)
		})
	}
}

func appendBoardBotsLocked(rm *boardRoom, count int) {
	botIdx := 0
	for _, p := range rm.Players {
		if p.IsBot {
			botIdx++
		}
	}
	for i := 0; i < count && len(rm.Players) < rm.Config.MaxPlayers; i++ {
		name := boardBotNames[botIdx%len(boardBotNames)]
		botIdx++
		seatIdx := len(rm.Players)
		botID := fmt.Sprintf("bot_%s_%s_%d", rm.GameSlug, rm.Code, botIdx)
		rm.Players = append(rm.Players, BoardRoomPlayerDTO{
			ID:            botID,
			ActorID:       botID,
			DisplayName:   name,
			PlayerType:    "bot",
			IsHost:        false,
			IsBot:         true,
			BotDifficulty: rm.Config.AIDifficulty,
			IsReady:       true,
			Ready:         true,
			SeatIndex:     seatIdx,
			SeatSide:      boardSeatSide(rm.GameSlug, seatIdx),
			TimeLeftMs:    int64(rm.Config.TimeControlSec) * 1000,
			Connected:     true,
		})
	}
}

func startBoardEngineLocked(rm *boardRoom, now time.Time) *apperr.AppError {
	if len(rm.Players) < 2 {
		return apperr.StatusMessage(http.StatusConflict, "Cần ít nhất 2 người chơi (hoặc bật thêm AI) để bắt đầu")
	}
	seats := make([]boardgame.SeatConfig, len(rm.Players))
	for i := range rm.Players {
		rm.Players[i].SeatIndex = i
		rm.Players[i].SeatSide = boardSeatSide(rm.GameSlug, i)
		seats[i] = boardgame.SeatConfig{
			SeatIndex:   i,
			ActorID:     rm.Players[i].ID,
			DisplayName: rm.Players[i].DisplayName,
			IsBot:       rm.Players[i].IsBot,
			SeatSide:    rm.Players[i].SeatSide,
		}
	}
	seed := now.UnixNano() ^ int64(rm.ID[0])<<24 ^ int64(rm.ID[15])
	eng, err := newBoardEngine(rm.GameSlug, seats, rm.Config, seed)
	if err != nil {
		return apperr.StatusMessage(http.StatusInternalServerError, err.Error())
	}
	rm.Engine = eng
	rm.Status = "playing"
	rm.StartedAt = now
	rm.LastClockTickAt = now
	rm.FinishedAt = nil
	rm.MatchPersisted = false
	rm.MatchID = base.GenerateUUID()
	rm.bumpVersionAndTouchLocked(now)
	return nil
}

// GET /api/minigames/{game}/rooms
func listBoardRooms(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:rooms:list", slug), 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	callerID := ""
	if ident != nil {
		callerID = ident.PlayerID.String()
	}

	mgr := boardManagerForState(st, slug)
	rooms := mgr.roomIndex.snapshotList()
	out := make([]BoardRoomSnapshotDTO, 0, len(rooms))
	for _, rm := range rooms {
		rm.mu.RLock()
		if rm.closed {
			rm.mu.RUnlock()
			continue
		}
		isSeated := callerID != "" && (rm.isSeatedHumanLocked(callerID) || rm.isDisconnectedBotTakeoverLocked(callerID))
		if rm.Status == "playing" && !isSeated {
			rm.mu.RUnlock()
			continue
		}
		if rm.Status == "finished" && (!isSeated || !rm.isConnectedLocked(callerID)) {
			rm.mu.RUnlock()
			continue
		}
		if (rm.IsPrivate || rm.IsSoloAI) && !isSeated {
			rm.mu.RUnlock()
			continue
		}
		out = append(out, rm.snapshotLocked(callerID))
		rm.mu.RUnlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, boardRoomsListResponse{Rooms: out})
}

// POST /api/minigames/{game}/rooms
func createBoardRoom(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:rooms:create", slug), 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := decodeOptionalJSON[createBoardRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	rawCfg := boardgame.DefaultConfig(slug)
	if body.Mode != "" {
		rawCfg.Mode = body.Mode
	}
	if body.BoardTheme != "" {
		rawCfg.BoardTheme = body.BoardTheme
	}
	if body.AIDifficulty != "" {
		rawCfg.AIDifficulty = boardgame.AIDifficulty(body.AIDifficulty)
	}
	if body.MaxPlayers > 0 {
		rawCfg.MaxPlayers = body.MaxPlayers
	}
	if body.TimeControlSec != nil {
		rawCfg.TimeControlSec = *body.TimeControlSec
	}
	if body.IncrementSec != nil {
		rawCfg.IncrementSec = *body.IncrementSec
	}
	if body.BoardSize > 0 {
		rawCfg.BoardSize = body.BoardSize
	}
	if body.Komi != nil {
		rawCfg.Komi = *body.Komi
	}
	if body.TargetScore > 0 {
		rawCfg.TargetScore = body.TargetScore
	}
	if body.DominoMode != "" {
		rawCfg.DominoMode = body.DominoMode
	}
	cfg := normalizeBoardConfig(slug, rawCfg)

	callerID := ident.PlayerID.String()
	mgr := boardManagerForState(st, slug)
	mgr.deleteSoleHostWaitingRooms(st, callerID)

	now := mgr.nowUTC()
	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	rawName := body.Name
	if strings.TrimSpace(rawName) == "" {
		rawName = body.RoomName
	}
	roomName := mgmodel.SanitizeGuestDisplayName(rawName)
	if roomName == "" {
		roomName = fmt.Sprintf("Phòng %s #%s", boardGameTitleVi(slug), code)
	}
	rm := &boardRoom{
		ID:          roomID,
		Code:        code,
		GameSlug:    slug,
		Name:        roomName,
		HostActorID: callerID,
		Status:      "waiting",
		Config:      cfg,
		IsPrivate:   body.IsPrivate,
		Password:    sanitizeRoomPassword(body.Password),
		IsSoloAI:    body.IsSoloAI,
		BotFill:     body.BotFill,
		RequestedAI: body.AICount,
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

	autoStart := body.IsSoloAI
	if body.AutoStart != nil {
		autoStart = *body.AutoStart
	}
	if autoStart {
		needBots := rm.Config.MaxPlayers - len(rm.Players)
		if rm.RequestedAI > 0 && rm.RequestedAI < needBots {
			needBots = rm.RequestedAI
		}
		if needBots < 1 {
			needBots = 1
		}
		appendBoardBotsLocked(rm, needBots)
		if startErr := startBoardEngineLocked(rm, now); startErr != nil {
			mgr.mu.Unlock()
			startErr.WriteResponse(w)
			return
		}
	}

	mgr.byID[roomID] = rm
	mgr.byCode[code] = rm
	mgr.mu.Unlock()

	rm.mu.RLock()
	snap := rm.snapshotLocked(callerID)
	rm.mu.RUnlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusCreated, boardRoomEnvelopeResponse{Room: snap})
}

// GET /api/minigames/{game}/rooms/{id}
func getBoardRoom(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:rooms:get", slug), 180, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := boardManagerForState(st, slug)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, boardNotFoundMsg(slug)).WriteResponse(w)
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
		apperr.StatusMessage(http.StatusNotFound, boardNotFoundMsg(slug)).WriteResponse(w)
		return
	}
	reconnected := false
	if callerID != "" {
		reconnected = rm.touchSeatedPlayerLocked(callerID, now)
	}
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()
	if reconnected {
		publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
}

// DELETE /api/minigames/{game}/rooms/{id}
func deleteBoardRoom(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	handleDeleteManagedRoom(w, r, st, fmt.Sprintf("mg:%s:room:delete", slug), boardNotFoundMsg(slug), &boardManagerForState(st, slug).roomIndex)
}

// POST /api/minigames/{game}/rooms/{id}/join
func joinBoardRoom(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:room:join", slug), 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := decodeOptionalJSON[joinBoardRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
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
	for i := range rm.Players {
		if rm.Players[i].ID == callerID {
			if rm.reclaimDisconnectedHumanLocked(callerID, now) {
				snap := rm.snapshotLocked(callerID)
				rm.mu.Unlock()
				publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
				apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
				apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
				return
			}
			reconnected := rm.touchSeatedPlayerLocked(callerID, now)
			if !rm.Players[i].IsBot {
				rm.Players[i].Connected = true
			}
			snap := rm.snapshotLocked(callerID)
			rm.mu.Unlock()
			if reconnected {
				publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
			}
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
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
	if len(rm.Players) >= rm.Config.MaxPlayers {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Phòng chơi đã đầy").WriteResponse(w)
		return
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
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/{game}/rooms/{id}/config
func configBoardRoom(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:room:config", slug), 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := decodeOptionalJSON[configBoardRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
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
	if rm.HostActorID != callerID {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng mới có quyền thay đổi cấu hình phòng").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Không thể thay đổi cấu hình sau khi trận đấu đã bắt đầu").WriteResponse(w)
		return
	}

	minP, maxP := boardMaxPlayersBounds(slug)
	namePtr := body.Name
	if namePtr == nil {
		namePtr = body.RoomName
	}
	applyHostLobbyFields(
		&rm.Name, &rm.IsPrivate, &rm.Password, &rm.Config.MaxPlayers,
		len(rm.Players), minP, maxP,
		namePtr, body.IsPrivate, body.Password, body.ClearPassword, body.MaxPlayers,
	)
	if body.Mode != "" {
		rm.Config.Mode = body.Mode
		rm.Config.TimeControlSec = 0
	}
	if body.BoardTheme != "" {
		rm.Config.BoardTheme = body.BoardTheme
	}
	if body.AIDifficulty != "" {
		rm.Config.AIDifficulty = boardgame.AIDifficulty(body.AIDifficulty)
	}
	if body.TimeControlSec != nil {
		rm.Config.TimeControlSec = *body.TimeControlSec
	}
	if body.IncrementSec != nil {
		rm.Config.IncrementSec = *body.IncrementSec
	}
	if body.BoardSize != nil {
		rm.Config.BoardSize = *body.BoardSize
	}
	if body.Komi != nil {
		rm.Config.Komi = *body.Komi
	}
	if body.TargetScore != nil {
		rm.Config.TargetScore = *body.TargetScore
	}
	if body.DominoMode != "" {
		rm.Config.DominoMode = body.DominoMode
	}
	if body.BotFill != nil {
		rm.BotFill = *body.BotFill
	}
	rm.Config = normalizeBoardConfig(slug, rm.Config)
	rm.touchSeatedPlayerLocked(callerID, now)
	rm.bumpVersionAndTouchLocked(now)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/{game}/rooms/{id}/ready
func readyBoardRoom(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	handleReadyManagedRoom(w, r, st, fmt.Sprintf("mg:%s:room:ready", slug), boardNotFoundMsg(slug), "room_snapshot",
		&boardManagerForState(st, slug).roomIndex,
		func(rm *boardRoom, callerID string, ready *bool) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == callerID && !rm.Players[i].IsBot {
					if ready != nil {
						rm.Players[i].Ready = *ready
					} else {
						rm.Players[i].Ready = !rm.Players[i].Ready
					}
					rm.Players[i].IsReady = rm.Players[i].Ready
					return true
				}
			}
			return false
		},
		func(rm *boardRoom, callerID string) BoardRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

// POST /api/minigames/{game}/rooms/{id}/kick
func kickBoardRoomPlayer(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	handleKickManagedRoom(w, r, st, fmt.Sprintf("mg:%s:room:kick", slug), boardNotFoundMsg(slug),
		&boardManagerForState(st, slug).roomIndex,
		func(rm *boardRoom, targetID string) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == targetID {
					rm.Players = append(rm.Players[:i], rm.Players[i+1:]...)
					for j := range rm.Players {
						rm.Players[j].SeatIndex = j
						rm.Players[j].SeatSide = boardSeatSide(slug, j)
					}
					return true
				}
			}
			return false
		},
		func(rm *boardRoom, callerID string) BoardRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

// POST /api/minigames/{game}/rooms/{id}/start
func startBoardRoom(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:room:start", slug), 30, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := decodeOptionalJSON[startBoardRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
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
	if rm.HostActorID != callerID {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng mới có quyền bắt đầu trận đấu").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Trận đấu đã bắt đầu rồi").WriteResponse(w)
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

	if body.FillBots || rm.BotFill || rm.IsSoloAI || rm.RequestedAI > 0 {
		need := rm.Config.MaxPlayers - len(rm.Players)
		if rm.RequestedAI > 0 && !body.FillBots && !rm.BotFill && !rm.IsSoloAI && rm.RequestedAI < need {
			need = rm.RequestedAI
		}
		if need > 0 {
			appendBoardBotsLocked(rm, need)
		}
	}
	if startErr := startBoardEngineLocked(rm, now); startErr != nil {
		rm.mu.Unlock()
		startErr.WriteResponse(w)
		return
	}
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/{game}/rooms/{id}/action
func submitBoardAction(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:room:action", slug), 180, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[boardActionRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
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
	if rm.Status != "playing" || rm.Engine == nil {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Trận đấu chưa bắt đầu hoặc đã kết thúc").WriteResponse(w)
		return
	}

	seatIdx := -1
	for i := range rm.Players {
		if rm.Players[i].ID == callerID && !rm.Players[i].IsBot {
			seatIdx = i
			break
		}
	}
	if seatIdx < 0 {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Bạn không phải người chơi đang ngồi trong phòng này").WriteResponse(w)
		return
	}

	if !rm.LastClockTickAt.IsZero() {
		if elapsedMs := now.Sub(rm.LastClockTickAt).Milliseconds(); elapsedMs > 0 {
			rm.LastClockTickAt = now
			rm.Engine.TickClock(elapsedMs)
		}
	}

	actType := strings.TrimSpace(body.Type)
	if actType == "" {
		actType = strings.TrimSpace(body.Action)
	}
	if !rm.Engine.IsFinished() {
		if err := rm.Engine.ApplyAction(boardgame.ActionInput{
			SeatIndex: seatIdx,
			ActorID:   callerID,
			Type:      actType,
			Payload:   body.Payload,
		}); err != nil {
			rm.mu.Unlock()
			apperr.StatusMessage(http.StatusBadRequest, err.Error()).WriteResponse(w)
			return
		}
	}
	rm.touchSeatedPlayerLocked(callerID, now)
	if rm.Engine.IsFinished() {
		persistCompletedBoardMatchIfNeeded(r.Context(), st, mgr, rm)
	}
	rm.bumpVersionAndTouchLocked(now)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/{game}/rooms/{id}/step-ai
func stepBoardAI(w http.ResponseWriter, r *http.Request, st *state.AppState, slug boardgame.GameSlug) {
	if !allowLimit(w, r, st, fmt.Sprintf("mg:%s:room:stepai", slug), 180, time.Minute) {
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
	if !rm.isSeatedHumanLocked(callerID) {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ người chơi trong phòng mới được kích hoạt lượt AI").WriteResponse(w)
		return
	}
	if rm.Status != "playing" || rm.Engine == nil || rm.Engine.IsFinished() {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
		return
	}

	// Domino: do not auto-skip round_end while a human is seated so they can review the round scorecard.
	if slug == boardgame.GameDomino {
		if ds, ok := rm.Engine.SnapshotForViewer(-1).(domino.Snapshot); ok && ds.Phase == domino.PhaseRoundEnd && len(rm.humanIDsLocked()) > 0 {
			snap := rm.snapshotLocked(callerID)
			rm.mu.Unlock()
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
			return
		}
	}

	// Weiqi (Go): during scoring phase, let any unconfirmed bot seat confirm score cleanly via /step-ai.
	if slug == boardgame.GameGo {
		if ws, ok := rm.Engine.SnapshotForViewer(-1).(weiqi.Snapshot); ok && ws.Phase == weiqi.PhaseScoring {
			botSeat := -1
			if len(rm.Players) > 0 && rm.Players[0].IsBot && !ws.ScoreConfirmedBy.Black {
				botSeat = 0
			} else if len(rm.Players) > 1 && rm.Players[1].IsBot && !ws.ScoreConfirmedBy.White {
				botSeat = 1
			}
			if botSeat < 0 {
				snap := rm.snapshotLocked(callerID)
				rm.mu.Unlock()
				apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
				apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
				return
			}
			if err := rm.Engine.ApplyAction(boardgame.ActionInput{
				SeatIndex: botSeat,
				ActorID:   rm.Players[botSeat].ID,
				Type:      "confirm_score",
				Payload:   map[string]any{},
			}); err != nil {
				rm.mu.Unlock()
				apperr.StatusMessage(http.StatusConflict, err.Error()).WriteResponse(w)
				return
			}
			rm.LastClockTickAt = now
			if rm.Engine.IsFinished() {
				persistCompletedBoardMatchIfNeeded(r.Context(), st, mgr, rm)
			}
			rm.bumpVersionAndTouchLocked(now)
			snap := rm.snapshotLocked(callerID)
			rm.mu.Unlock()
			publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
			return
		}
	}

	turnSeat := rm.Engine.CurrentTurnSeat()
	if turnSeat < 0 || turnSeat >= len(rm.Players) || !rm.Players[turnSeat].IsBot {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
		return
	}

	diff := rm.Players[turnSeat].BotDifficulty
	if diff == "" {
		diff = rm.Config.AIDifficulty
	}
	if _, err := rm.Engine.StepAI(diff); err != nil {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, err.Error()).WriteResponse(w)
		return
	}
	rm.LastClockTickAt = now
	if rm.Engine.IsFinished() {
		persistCompletedBoardMatchIfNeeded(r.Context(), st, mgr, rm)
	}
	rm.bumpVersionAndTouchLocked(now)
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, snap.Version, "room_snapshot", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, boardRoomEnvelopeResponse{Room: snap})
}
