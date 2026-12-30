package minigamehandler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func registerBomberJSONRoutes(mux *http.ServeMux, st *state.AppState) {
	mux.HandleFunc("GET /api/minigames/bomber/rooms", func(w http.ResponseWriter, r *http.Request) {
		listBomberRooms(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/rooms", func(w http.ResponseWriter, r *http.Request) {
		createBomberRoom(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/bomber/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		getBomberRoom(w, r, st)
	})
	mux.HandleFunc("DELETE /api/minigames/bomber/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		deleteBomberRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/rooms/{id}/join", func(w http.ResponseWriter, r *http.Request) {
		joinBomberRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/rooms/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		updateBomberRoomConfig(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/rooms/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		startBomberRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/rooms/{id}/action", func(w http.ResponseWriter, r *http.Request) {
		submitBomberAction(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/rooms/{id}/step-ai", func(w http.ResponseWriter, r *http.Request) {
		stepBomberAI(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/rooms/{id}/leave", func(w http.ResponseWriter, r *http.Request) {
		leaveBomberRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/rooms/{id}/rematch", func(w http.ResponseWriter, r *http.Request) {
		rematchBomberRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/runs", func(w http.ResponseWriter, r *http.Request) {
		createBomberRun(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/runs/{id}/complete", func(w http.ResponseWriter, r *http.Request) {
		completeBomberRun(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/bomber/leaderboard", func(w http.ResponseWriter, r *http.Request) {
		getBomberLeaderboard(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/bomber/history", func(w http.ResponseWriter, r *http.Request) {
		getBomberHistory(w, r, st)
	})
}

func mapBomberEngineError(err error) *apperr.AppError {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, bomber.ErrGameAlreadyOver), errors.Is(err, bomber.ErrPlayerDead):
		return apperr.StatusMessage(http.StatusConflict, err.Error())
	case errors.Is(err, bomber.ErrPlayerNotFound):
		return apperr.StatusMessage(http.StatusForbidden, err.Error())
	default:
		return apperr.StatusMessage(http.StatusBadRequest, err.Error())
	}
}

func pickUnusedBomberCharacter(players []BomberRoomPlayerSummaryDTO, preferred bomber.CharacterID) bomber.CharacterID {
	used := make(map[bomber.CharacterID]bool, len(players))
	for _, p := range players {
		used[p.CharacterID] = true
	}
	if bomber.IsValidCharacterID(preferred) && !used[preferred] {
		return preferred
	}
	for _, c := range bomber.AllCharacters {
		if !used[c] {
			return c
		}
	}
	if bomber.IsValidCharacterID(preferred) {
		return preferred
	}
	return bomber.CharClassic
}

// GET /api/minigames/bomber/rooms
func listBomberRooms(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bomberManagerForState(st)
	rooms := mgr.listPublicRooms(ident)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bomberRoomsListResponse{Rooms: rooms})
}

type createBomberRoomRequest struct {
	Name         string `json:"name,omitempty"`
	Mode         string `json:"mode,omitempty"`
	MapID        string `json:"mapId,omitempty"`
	MaxPlayers   int    `json:"maxPlayers,omitempty"`
	CharacterID  string `json:"characterId,omitempty"`
	IsPrivate    bool   `json:"isPrivate,omitempty"`
	IsSoloAI     bool   `json:"isSoloAi,omitempty"`
	AICount      *int   `json:"aiCount,omitempty"`
	AIDifficulty string `json:"aiDifficulty,omitempty"`
	AutoStart    *bool  `json:"autoStart,omitempty"`
}

// POST /api/minigames/bomber/rooms
func createBomberRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:room:create", 20, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[createBomberRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	rawMode := strings.ToLower(strings.TrimSpace(body.Mode))
	mode := bomber.ModeOnlinePvP
	isSolo := body.IsSoloAI
	switch rawMode {
	case "ai_battle", "solo_ai", "solo":
		mode = bomber.ModeAIBattle
		isSolo = true
	case "online_mixed":
		mode = bomber.ModeOnlineMixed
	default:
		if isSolo {
			mode = bomber.ModeAIBattle
		}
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

	diff := bomber.AIDifficulty(strings.ToLower(strings.TrimSpace(body.AIDifficulty)))
	if !bomber.IsValidDifficulty(diff) {
		diff = bomber.AIMedium
	}

	charID := bomber.CharacterID(strings.ToLower(strings.TrimSpace(body.CharacterID)))
	if !bomber.IsValidCharacterID(charID) {
		charID = bomber.CharClassic
	}

	requestedAI := 0
	if body.AICount != nil && *body.AICount > 0 {
		requestedAI = *body.AICount
		if requestedAI > maxPlayers-1 {
			requestedAI = maxPlayers - 1
		}
	} else if isSolo {
		requestedAI = maxPlayers - 1
	}

	mgr := bomberManagerForState(st)
	hostID := ident.PlayerID.String()
	mgr.deleteSoleHostWaitingRooms(st, hostID)

	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi Đặt Boom đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = fmt.Sprintf("Đấu Trường Boom %s", code)
	}
	if len([]rune(name)) > 48 {
		name = string([]rune(name)[:48])
	}

	now := time.Now().UTC()
	rm := &bomberRoom{
		ID:           roomID,
		Code:         code,
		Name:         name,
		HostActorID:  hostID,
		Status:       "waiting",
		Mode:         mode,
		MapID:        mapID,
		MaxPlayers:   maxPlayers,
		IsPrivate:    body.IsPrivate,
		IsSoloAI:     isSolo,
		RequestedAI:  requestedAI,
		AIDifficulty: diff,
		Players: []BomberRoomPlayerSummaryDTO{{
			ID:          hostID,
			SeatIndex:   0,
			PlayerType:  bomber.PlayerType(ident.PlayerType),
			PlayerID:    &hostID,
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
	rm.presence.initPlayer(hostID, now)
	mgr.byID[roomID] = rm
	mgr.byCode[code] = rm
	mgr.mu.Unlock()

	autoStart := isSolo
	if body.AutoStart != nil {
		autoStart = *body.AutoStart
	}
	if autoStart {
		rm.mu.Lock()
		targetTotal := 1 + rm.RequestedAI
		if targetTotal < bomber.MinPlayers {
			targetTotal = rm.MaxPlayers
		}
		if targetTotal > rm.MaxPlayers {
			targetTotal = rm.MaxPlayers
		}
		appendBomberBotsLocked(rm, targetTotal)
		if startErr := startBomberGameLocked(r.Context(), st, mgr, rm); startErr != nil {
			rm.closeLocked("deleted")
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			startErr.WriteResponse(w)
			return
		}
		snap := rm.snapshotLocked(hostID)
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusCreated, bomberRoomEnvelopeResponse{Room: snap})
		return
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusCreated, bomberRoomEnvelopeResponse{Room: rm.SnapshotForViewer(hostID)})
}

func appendBomberBotsLocked(rm *bomberRoom, targetTotal int) {
	botIdx := 0
	for len(rm.Players) < targetTotal && len(rm.Players) < rm.MaxPlayers {
		botID := fmt.Sprintf("bot-bm-%d-%s", len(rm.Players)+1, base.UUIDRandomSuffix(base.GenerateUUID(), 4))
		rm.Players = append(rm.Players, BomberRoomPlayerSummaryDTO{
			ID:            botID,
			SeatIndex:     len(rm.Players),
			PlayerType:    bomber.PlayerTypeBot,
			DisplayName:   bomberBotNames[botIdx%len(bomberBotNames)],
			CharacterID:   pickUnusedBomberCharacter(rm.Players, ""),
			IsHost:        false,
			IsBot:         true,
			BotDifficulty: rm.AIDifficulty,
			Ready:         true,
			Connected:     true,
		})
		botIdx++
	}
}

func startBomberGameLocked(ctx context.Context, st *state.AppState, mgr *BomberRoomManager, rm *bomberRoom) *apperr.AppError {
	keys := make([]mgmodel.PlayerKey, 0, len(rm.Players))
	for _, p := range rm.Players {
		if !p.IsBot && p.PlayerID != nil {
			if uid, err := uuid.Parse(*p.PlayerID); err == nil {
				keys = append(keys, mgmodel.PlayerKey{PlayerType: string(p.PlayerType), PlayerID: uid})
			}
		}
	}
	var dbStats map[mgmodel.PlayerKey]mgmodel.BomberPlayerStats
	if st != nil && st.DB != nil && len(keys) > 0 {
		dbStats = mgmodel.LookupBomberPlayerStats(ctx, st.DB, keys)
	}

	configs := make([]bomber.PlayerConfig, 0, len(rm.Players))
	for i, p := range rm.Players {
		elo := bomber.DefaultELO
		gamesPlayed := 0
		if !p.IsBot && p.PlayerID != nil {
			if uid, err := uuid.Parse(*p.PlayerID); err == nil {
				if dbStats != nil {
					if s, ok := dbStats[mgmodel.PlayerKey{PlayerType: string(p.PlayerType), PlayerID: uid}]; ok {
						elo = s.EloRating
						gamesPlayed = s.MatchesPlayed
					}
				} else if mgr != nil {
					s := mgr.lookupMemBomberStats(string(p.PlayerType), uid)
					elo = s.EloRating
					gamesPlayed = s.MatchesPlayed
				}
			}
		}
		configs = append(configs, bomber.PlayerConfig{
			ID:            p.ID,
			SeatIndex:     i,
			PlayerType:    p.PlayerType,
			DisplayName:   p.DisplayName,
			CharacterID:   p.CharacterID,
			IsBot:         p.IsBot,
			BotDifficulty: p.BotDifficulty,
			CurrentELO:    elo,
			GamesPlayed:   gamesPlayed,
		})
	}

	matchID := base.GenerateUUID()
	seed := time.Now().UnixNano() ^ int64(matchID[15])<<24 ^ int64(matchID[14])<<16
	game, err := bomber.NewGame(bomber.NewGameConfig{
		MatchID:       matchID.String(),
		Mode:          rm.Mode,
		MapID:         rm.MapID,
		BotDifficulty: rm.AIDifficulty,
		Seed:          seed,
		Players:       configs,
	})
	if err != nil {
		return apperr.StatusMessage(http.StatusBadRequest, err.Error())
	}

	now := time.Now().UTC()
	rm.Game = game
	rm.Status = "playing"
	rm.StartedAt = now
	rm.UpdatedAt = now
	rm.Version++
	rm.touchAllHumansLocked(now)
	startBomberTickLoop(st, mgr, rm)
	return nil
}

// GET /api/minigames/bomber/rooms/{id}
func getBomberRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bomberManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}
	viewerID := ""
	if ident != nil {
		viewerID = ident.PlayerID.String()
	}
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}
	reconnected := rm.touchSeatedPlayerLocked(viewerID, time.Now().UTC())
	snap := rm.snapshotLocked(viewerID)
	ver := rm.Version
	rm.mu.Unlock()

	if reconnected {
		publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bomberRoomEnvelopeResponse{Room: snap})
}

type joinBomberRoomRequest struct {
	CharacterID string `json:"characterId,omitempty"`
}

// POST /api/minigames/bomber/rooms/{id}/join
func joinBomberRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:room:join", 40, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[joinBomberRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bomberManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}
	for i := range rm.Players {
		if rm.Players[i].ID == callerID {
			rm.Players[i].Connected = true
			rm.touchSeatedPlayerLocked(callerID, now)
			rm.Version++
			rm.UpdatedAt = now
			snap := rm.snapshotLocked(callerID)
			ver := rm.Version
			rm.mu.Unlock()
			publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, bomberRoomEnvelopeResponse{Room: snap})
			return
		}
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Phòng Đặt Boom đã bắt đầu hoặc đã kết thúc").WriteResponse(w)
		return
	}
	if len(rm.Players) >= rm.MaxPlayers {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Phòng chơi Đặt Boom đã đầy").WriteResponse(w)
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
	rm.Version++
	rm.UpdatedAt = now
	snap := rm.snapshotLocked(callerID)
	ver := rm.Version
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bomberRoomEnvelopeResponse{Room: snap})
}

type configBomberRoomRequest struct {
	MapID        string `json:"mapId,omitempty"`
	CharacterID  string `json:"characterId,omitempty"`
	AIDifficulty string `json:"aiDifficulty,omitempty"`
	Ready        *bool  `json:"ready,omitempty"`
}

// POST /api/minigames/bomber/rooms/{id}/config
func updateBomberRoomConfig(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:room:config", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[configBomberRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bomberManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Không thể đổi cấu hình khi trận đấu đã bắt đầu").WriteResponse(w)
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
		apperr.StatusMessage(http.StatusForbidden, "Bạn không phải người chơi trong phòng này").WriteResponse(w)
		return
	}
	rm.touchSeatedPlayerLocked(callerID, now)

	if body.CharacterID != "" {
		c := bomber.CharacterID(strings.ToLower(strings.TrimSpace(body.CharacterID)))
		if bomber.IsValidCharacterID(c) {
			rm.Players[seatIdx].CharacterID = c
		}
	}
	if body.Ready != nil {
		rm.Players[seatIdx].Ready = *body.Ready
	}
	if rm.HostActorID == callerID {
		if body.MapID != "" {
			m := bomber.MapID(strings.ToLower(strings.TrimSpace(body.MapID)))
			if bomber.IsValidMapID(m) {
				rm.MapID = m
			}
		}
		if body.AIDifficulty != "" {
			d := bomber.AIDifficulty(strings.ToLower(strings.TrimSpace(body.AIDifficulty)))
			if bomber.IsValidDifficulty(d) {
				rm.AIDifficulty = d
			}
		}
	}

	rm.Version++
	rm.UpdatedAt = now
	snap := rm.snapshotLocked(callerID)
	ver := rm.Version
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bomberRoomEnvelopeResponse{Room: snap})
}

type startBomberRoomRequest struct {
	FillWithBots bool `json:"fillWithBots,omitempty"`
}

// POST /api/minigames/bomber/rooms/{id}/start
func startBomberRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:room:start", 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[startBomberRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bomberManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}
	if rm.HostActorID != callerID {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng mới có thể bắt đầu trận Đặt Boom").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Trận đấu Đặt Boom đã bắt đầu hoặc kết thúc").WriteResponse(w)
		return
	}
	if body.FillWithBots || rm.RequestedAI > 0 {
		target := len(rm.Players) + rm.RequestedAI
		if body.FillWithBots || target < bomber.MinPlayers {
			target = rm.MaxPlayers
		}
		if target > rm.MaxPlayers {
			target = rm.MaxPlayers
		}
		appendBomberBotsLocked(rm, target)
	}
	if len(rm.Players) < bomber.MinPlayers {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusBadRequest, "Cần ít nhất 2 người chơi để bắt đầu Đặt Boom").WriteResponse(w)
		return
	}
	if startErr := startBomberGameLocked(r.Context(), st, mgr, rm); startErr != nil {
		rm.mu.Unlock()
		startErr.WriteResponse(w)
		return
	}
	snap := rm.snapshotLocked(callerID)
	ver := rm.Version
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bomberRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/bomber/rooms/{id}/action
// Sliding window >= 600 req/min (720/min) for real-time arcade movement and bomb inputs.
func submitBomberAction(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:room:action", 720, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[bomberWireActionRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := bomberManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}
	if rm.Status != "playing" || rm.Game == nil {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Trận đấu Đặt Boom chưa bắt đầu hoặc đã kết thúc").WriteResponse(w)
		return
	}
	rm.touchSeatedPlayerLocked(callerID, now)

	engAct := body.toEngineAction()
	if err := rm.Game.ApplyAction(callerID, engAct); err != nil {
		rm.mu.Unlock()
		mapBomberEngineError(err).WriteResponse(w)
		return
	}
	if engAct.Action == bomber.ActionEmote && rm.Game.LastEmote != nil {
		cp := *rm.Game.LastEmote
		rm.LastEmote = &cp
	}
	if rm.Game.Phase == bomber.PhaseMatchOver {
		persistCompletedBomberMatchIfNeeded(r.Context(), st, mgr, rm)
	}
	rm.Version++
	rm.UpdatedAt = now
	snap := rm.snapshotLocked(callerID)
	ver := rm.Version
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bomberRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/bomber/rooms/{id}/step-ai
func stepBomberAI(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:room:step-ai", 240, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := bomberManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}
	if rm.Status != "playing" || rm.Game == nil {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bomberStepAIResponse{Room: snap, Acted: false})
		return
	}
	rm.touchSeatedPlayerLocked(callerID, now)

	acted := bomber.StepAllBots(rm.Game)
	if rm.Game.StepTick() {
		acted = true
	}
	if rm.Game.Phase == bomber.PhaseMatchOver {
		persistCompletedBomberMatchIfNeeded(r.Context(), st, mgr, rm)
	}
	var ver int64
	if acted {
		rm.Version++
		rm.UpdatedAt = now
		ver = rm.Version
	}
	snap := rm.snapshotLocked(callerID)
	rm.mu.Unlock()

	if acted {
		publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
	}
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, bomberStepAIResponse{Room: snap, Acted: acted})
}

// POST /api/minigames/bomber/rooms/{id}/leave
func leaveBomberRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:bomber:room:leave", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := bomberManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Đặt Boom").WriteResponse(w)
		return
	}
	if !rm.isSeatedHumanLocked(callerID) {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	switch rm.Status {
	case "waiting":
		nextPlayers := make([]BomberRoomPlayerSummaryDTO, 0, len(rm.Players))
		for _, p := range rm.Players {
			if p.ID != callerID {
				p.SeatIndex = len(nextPlayers)
				nextPlayers = append(nextPlayers, p)
			}
		}
		rm.Players = nextPlayers
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, rm.ID, "empty")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true})
			return
		}
		if rm.HostActorID == callerID {
			rm.assignHostLocked(rm.pickReplacementHostLocked())
		}
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked(callerID)
		ver := rm.Version
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true, Room: &snap})

	case "playing":
		rm.convertPlayingHumansToBotsLocked(map[string]bool{callerID: true})
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, rm.ID, "empty")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true})
			return
		}
		if rm.HostActorID == callerID {
			rm.assignHostLocked(rm.pickReplacementHostLocked())
		}
		rm.Version++
		rm.UpdatedAt = now
		snap := rm.snapshotLocked(callerID)
		ver := rm.Version
		rm.mu.Unlock()
		publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true, Room: &snap})

	default:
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
			rm.Version++
			rm.UpdatedAt = now
		}
		snap := rm.snapshotLocked(callerID)
		ver := rm.Version
		rm.mu.Unlock()
		if changed {
			publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
		}
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, bomberLeaveRoomResponse{OK: true, Room: &snap})
	}
}
