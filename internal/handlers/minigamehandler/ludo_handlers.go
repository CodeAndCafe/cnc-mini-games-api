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
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func registerLudoJSONRoutes(mux *http.ServeMux, st *state.AppState) {
	mux.HandleFunc("GET /api/minigames/ludo/rooms", func(w http.ResponseWriter, r *http.Request) {
		listLudoRooms(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/ludo/rooms", func(w http.ResponseWriter, r *http.Request) {
		createLudoRoom(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/ludo/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		getLudoRoom(w, r, st)
	})
	mux.HandleFunc("DELETE /api/minigames/ludo/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		deleteLudoRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/ludo/rooms/{id}/join", func(w http.ResponseWriter, r *http.Request) {
		joinLudoRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/ludo/rooms/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		updateLudoRoomConfig(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/ludo/rooms/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		startLudoRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/ludo/rooms/{id}/action", func(w http.ResponseWriter, r *http.Request) {
		submitLudoAction(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/ludo/rooms/{id}/step-ai", func(w http.ResponseWriter, r *http.Request) {
		stepLudoAI(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/ludo/rooms/{id}/leave", func(w http.ResponseWriter, r *http.Request) {
		leaveLudoRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/ludo/rooms/{id}/rematch", func(w http.ResponseWriter, r *http.Request) {
		rematchLudoRoom(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/ludo/leaderboard", func(w http.ResponseWriter, r *http.Request) {
		getLudoLeaderboard(w, r, st)
	})
	mux.HandleFunc("GET /api/minigames/ludo/history", func(w http.ResponseWriter, r *http.Request) {
		getLudoHistory(w, r, st)
	})
}

func mapLudoEngineError(err error) *apperr.AppError {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, ludo.ErrNotYourTurn):
		return apperr.StatusMessage(http.StatusForbidden, err.Error())
	case errors.Is(err, ludo.ErrInvalidPhase), errors.Is(err, ludo.ErrGameAlreadyOver):
		return apperr.StatusMessage(http.StatusConflict, err.Error())
	default:
		return apperr.StatusMessage(http.StatusBadRequest, err.Error())
	}
}

func ludoBotNameForColor(c ludo.SeatColor) string {
	switch c {
	case ludo.ColorBlue:
		return "Tuấn Mã Xanh AI"
	case ludo.ColorYellow:
		return "Chiến Mã Vàng AI"
	case ludo.ColorGreen:
		return "Ngựa Thần Lục AI"
	default:
		return "Kỵ Sĩ Đỏ AI"
	}
}

func reassignLudoSeatColorsLocked(rm *ludoRoom) {
	if rm == nil || len(rm.Players) == 0 {
		return
	}
	colors := ludo.SeatColorsForCount(len(rm.Players))
	if len(rm.Players) == 1 {
		colors = []ludo.SeatColor{ludo.ColorRed}
	}
	for i := range rm.Players {
		rm.Players[i].SeatIndex = i
		col := colors[i%len(colors)]
		rm.Players[i].SeatColor = col
		if rm.Players[i].IsBot {
			rm.Players[i].DisplayName = ludoBotNameForColor(col)
		}
	}
}

// GET /api/minigames/ludo/rooms
func listLudoRooms(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := ludoManagerForState(st)
	rooms := mgr.listPublicRooms(ident)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, ludoRoomsListResponse{Rooms: rooms})
}

type createLudoRoomRequest struct {
	Name         string `json:"name,omitempty"`
	Mode         string `json:"mode,omitempty"`
	BoardTheme   string `json:"boardTheme,omitempty"`
	MaxPlayers   int    `json:"maxPlayers,omitempty"`
	IsPrivate    bool   `json:"isPrivate,omitempty"`
	IsSoloAI     bool   `json:"isSoloAi,omitempty"`
	AICount      *int   `json:"aiCount,omitempty"`
	AIDifficulty string `json:"aiDifficulty,omitempty"`
	AutoStart    *bool  `json:"autoStart,omitempty"`
}

// POST /api/minigames/ludo/rooms
func createLudoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:ludo:room:create", 20, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[createLudoRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	mode := ludo.Mode(strings.ToLower(strings.TrimSpace(body.Mode)))
	if !ludo.IsValidMode(mode) {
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

	diff := ludo.AIDifficulty(strings.ToLower(strings.TrimSpace(body.AIDifficulty)))
	if !ludo.IsValidDifficulty(diff) {
		diff = ludo.AIMedium
	}

	requestedAI := 0
	if body.AICount != nil && *body.AICount > 0 {
		requestedAI = *body.AICount
		if requestedAI > maxPlayers-1 {
			requestedAI = maxPlayers - 1
		}
	} else if body.IsSoloAI {
		requestedAI = maxPlayers - 1
	}

	mgr := ludoManagerForState(st)
	hostID := ident.PlayerID.String()
	mgr.deleteSoleHostWaitingRooms(st, hostID)

	mgr.mu.Lock()
	if len(mgr.byID) >= maxActiveRooms {
		mgr.mu.Unlock()
		apperr.StatusMessage(http.StatusServiceUnavailable, "Hệ thống phòng chơi Cờ Cá Ngựa đang quá tải, vui lòng thử lại sau").WriteResponse(w)
		return
	}
	roomID := base.GenerateUUID()
	code := mgr.allocateUniqueCodeLocked()
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = fmt.Sprintf("Bàn Cá Ngựa %s", code)
	}
	if len([]rune(name)) > 48 {
		name = string([]rune(name)[:48])
	}

	now := time.Now().UTC()
	rm := &ludoRoom{
		ID:           roomID,
		Code:         code,
		Name:         name,
		HostActorID:  hostID,
		Status:       "waiting",
		Mode:         mode,
		BoardTheme:   theme,
		MaxPlayers:   maxPlayers,
		IsPrivate:    body.IsPrivate,
		IsSoloAI:     body.IsSoloAI,
		RequestedAI:  requestedAI,
		AIDifficulty: diff,
		Players: []LudoRoomPlayerSummaryDTO{{
			ID:          hostID,
			SeatIndex:   0,
			PlayerType:  ludo.PlayerType(ident.PlayerType),
			PlayerID:    &hostID,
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
	rm.presence.initPlayer(hostID, now)
	mgr.byID[roomID] = rm
	mgr.byCode[code] = rm
	mgr.mu.Unlock()

	autoStart := body.IsSoloAI
	if body.AutoStart != nil {
		autoStart = *body.AutoStart
	}
	if autoStart {
		rm.mu.Lock()
		targetTotal := 1 + rm.RequestedAI
		if targetTotal < ludo.MinPlayers {
			targetTotal = rm.MaxPlayers
		}
		if targetTotal > rm.MaxPlayers {
			targetTotal = rm.MaxPlayers
		}
		appendLudoBotsLocked(rm, targetTotal)
		if startErr := startLudoGameLocked(r.Context(), st, mgr, rm); startErr != nil {
			rm.closeLocked("deleted")
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			startErr.WriteResponse(w)
			return
		}
		snap := rm.snapshotLocked(hostID)
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusCreated, ludoRoomEnvelopeResponse{Room: snap})
		return
	}

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusCreated, ludoRoomEnvelopeResponse{Room: rm.SnapshotForViewer(hostID)})
}

func appendLudoBotsLocked(rm *ludoRoom, targetTotal int) {
	botIdx := 0
	for len(rm.Players) < targetTotal && len(rm.Players) < rm.MaxPlayers {
		botID := fmt.Sprintf("bot-ld-%d-%s", len(rm.Players)+1, base.UUIDRandomSuffix(base.GenerateUUID(), 4))
		rm.Players = append(rm.Players, LudoRoomPlayerSummaryDTO{
			ID:            botID,
			SeatIndex:     len(rm.Players),
			PlayerType:    ludo.PlayerTypeBot,
			DisplayName:   ludoBotNames[botIdx%len(ludoBotNames)],
			SeatColor:     ludo.ColorRed,
			IsHost:        false,
			IsBot:         true,
			BotDifficulty: rm.AIDifficulty,
			Ready:         true,
			Connected:     true,
		})
		botIdx++
	}
	reassignLudoSeatColorsLocked(rm)
}

func startLudoGameLocked(ctx context.Context, st *state.AppState, mgr *LudoRoomManager, rm *ludoRoom) *apperr.AppError {
	reassignLudoSeatColorsLocked(rm)
	keys := make([]mgmodel.PlayerKey, 0, len(rm.Players))
	for _, p := range rm.Players {
		if !p.IsBot && p.PlayerID != nil {
			if uid, err := uuid.Parse(*p.PlayerID); err == nil {
				keys = append(keys, mgmodel.PlayerKey{PlayerType: string(p.PlayerType), PlayerID: uid})
			}
		}
	}
	var dbStats map[mgmodel.PlayerKey]mgmodel.LudoPlayerStats
	if st != nil && st.DB != nil && len(keys) > 0 {
		dbStats = mgmodel.LookupLudoPlayerStats(ctx, st.DB, keys)
	}

	configs := make([]ludo.PlayerConfig, 0, len(rm.Players))
	for i, p := range rm.Players {
		elo := ludo.DefaultELO
		gamesPlayed := 0
		if !p.IsBot && p.PlayerID != nil {
			if uid, err := uuid.Parse(*p.PlayerID); err == nil {
				if dbStats != nil {
					if s, ok := dbStats[mgmodel.PlayerKey{PlayerType: string(p.PlayerType), PlayerID: uid}]; ok {
						elo = s.EloRating
						gamesPlayed = s.MatchesPlayed
					}
				} else if mgr != nil {
					s := mgr.lookupMemLudoStats(string(p.PlayerType), uid)
					elo = s.EloRating
					gamesPlayed = s.MatchesPlayed
				}
			}
		}
		configs = append(configs, ludo.PlayerConfig{
			ID:            p.ID,
			SeatIndex:     i,
			PlayerType:    p.PlayerType,
			DisplayName:   p.DisplayName,
			SeatColor:     p.SeatColor,
			IsBot:         p.IsBot,
			BotDifficulty: p.BotDifficulty,
			CurrentELO:    elo,
			GamesPlayed:   gamesPlayed,
		})
	}

	matchID := base.GenerateUUID()
	seed := time.Now().UnixNano() ^ int64(matchID[15])<<24 ^ int64(matchID[14])<<16
	game, err := ludo.NewGame(ludo.NewGameConfig{
		MatchID:       matchID.String(),
		Mode:          rm.Mode,
		BoardTheme:    rm.BoardTheme,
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
	return nil
}

// GET /api/minigames/ludo/rooms/{id}
func getLudoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := ludoManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}
	viewerID := ""
	if ident != nil {
		viewerID = ident.PlayerID.String()
	}
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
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
	apperr.WriteExpressJSON(w, http.StatusOK, ludoRoomEnvelopeResponse{Room: snap})
}

type joinLudoRoomRequest struct {
	Ready *bool `json:"ready,omitempty"`
}

// POST /api/minigames/ludo/rooms/{id}/join
func joinLudoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:ludo:room:join", 40, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	_, appErr := apperr.DecodeAppJSON[joinLudoRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := ludoManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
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
			apperr.WriteExpressJSON(w, http.StatusOK, ludoRoomEnvelopeResponse{Room: snap})
			return
		}
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Phòng Cờ Cá Ngựa đã bắt đầu hoặc đã kết thúc").WriteResponse(w)
		return
	}
	if len(rm.Players) >= rm.MaxPlayers {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Phòng chơi Cờ Cá Ngựa đã đầy").WriteResponse(w)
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
	rm.Version++
	rm.UpdatedAt = now
	snap := rm.snapshotLocked(callerID)
	ver := rm.Version
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, ludoRoomEnvelopeResponse{Room: snap})
}

type configLudoRoomRequest struct {
	Mode         string `json:"mode,omitempty"`
	BoardTheme   string `json:"boardTheme,omitempty"`
	AIDifficulty string `json:"aiDifficulty,omitempty"`
	Ready        *bool  `json:"ready,omitempty"`
}

// POST /api/minigames/ludo/rooms/{id}/config
func updateLudoRoomConfig(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:ludo:room:config", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[configLudoRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := ludoManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Không thể đổi cấu hình khi ván đấu đã bắt đầu").WriteResponse(w)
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

	if body.Ready != nil {
		rm.Players[seatIdx].Ready = *body.Ready
	}
	if rm.HostActorID == callerID {
		if body.Mode != "" {
			m := ludo.Mode(strings.ToLower(strings.TrimSpace(body.Mode)))
			if ludo.IsValidMode(m) {
				rm.Mode = m
			}
		}
		if body.BoardTheme != "" {
			t := ludo.BoardTheme(strings.ToLower(strings.TrimSpace(body.BoardTheme)))
			if ludo.IsValidBoardTheme(t) {
				rm.BoardTheme = t
			}
		}
		if body.AIDifficulty != "" {
			d := ludo.AIDifficulty(strings.ToLower(strings.TrimSpace(body.AIDifficulty)))
			if ludo.IsValidDifficulty(d) {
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
	apperr.WriteExpressJSON(w, http.StatusOK, ludoRoomEnvelopeResponse{Room: snap})
}

type startLudoRoomRequest struct {
	FillWithBots bool `json:"fillWithBots,omitempty"`
}

// POST /api/minigames/ludo/rooms/{id}/start
func startLudoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:ludo:room:start", 30, 5*time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[startLudoRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := ludoManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}
	if rm.HostActorID != callerID {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng mới có thể bắt đầu ván Cờ Cá Ngựa").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván đấu Cờ Cá Ngựa đã bắt đầu hoặc kết thúc").WriteResponse(w)
		return
	}
	if body.FillWithBots || rm.RequestedAI > 0 {
		target := len(rm.Players) + rm.RequestedAI
		if body.FillWithBots || target < ludo.MinPlayers {
			target = rm.MaxPlayers
		}
		if target > rm.MaxPlayers {
			target = rm.MaxPlayers
		}
		appendLudoBotsLocked(rm, target)
	}
	if len(rm.Players) < ludo.MinPlayers {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusBadRequest, "Cần ít nhất 2 người chơi để bắt đầu Cờ Cá Ngựa").WriteResponse(w)
		return
	}
	if startErr := startLudoGameLocked(r.Context(), st, mgr, rm); startErr != nil {
		rm.mu.Unlock()
		startErr.WriteResponse(w)
		return
	}
	snap := rm.snapshotLocked(callerID)
	ver := rm.Version
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, ludoRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/ludo/rooms/{id}/action
func submitLudoAction(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:ludo:room:action", 180, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[ludoWireActionRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	mgr := ludoManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}
	if !rm.isSeatedHumanLocked(callerID) {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Bạn không phải người chơi trong phòng Cờ Cá Ngựa này").WriteResponse(w)
		return
	}
	if rm.Status != "playing" || rm.Game == nil {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Ván đấu Cờ Cá Ngựa chưa bắt đầu hoặc đã kết thúc").WriteResponse(w)
		return
	}
	rm.touchSeatedPlayerLocked(callerID, now)

	engAct := body.toEngineAction()
	if err := rm.Game.ApplyAction(callerID, engAct); err != nil {
		rm.mu.Unlock()
		mapLudoEngineError(err).WriteResponse(w)
		return
	}
	if engAct.Action == ludo.ActionSendEmote && rm.Game.LastEmote != nil {
		cp := *rm.Game.LastEmote
		rm.LastEmote = &cp
	}
	if rm.Game.Phase == ludo.PhaseMatchOver {
		persistCompletedLudoMatchIfNeeded(r.Context(), st, mgr, rm)
	}
	rm.Version++
	rm.UpdatedAt = now
	snap := rm.snapshotLocked(callerID)
	ver := rm.Version
	rm.mu.Unlock()

	publishMinigameWakeup(st, rm.ID, ver, "state_update", "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, ludoRoomEnvelopeResponse{Room: snap})
}

// POST /api/minigames/ludo/rooms/{id}/step-ai
func stepLudoAI(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:ludo:room:step-ai", 240, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := ludoManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}
	if !rm.isSeatedHumanLocked(callerID) {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Bạn không có quyền điều khiển phòng Cờ Cá Ngựa này").WriteResponse(w)
		return
	}
	if rm.Status != "playing" || rm.Game == nil {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, ludoStepAIResponse{Room: snap, Acted: false})
		return
	}
	rm.touchSeatedPlayerLocked(callerID, now)

	acted := false
	if act, ok := ludo.DecideBotAction(rm.Game); ok {
		if cur := rm.Game.CurrentTurnPlayer(); cur != nil && rm.Game.ApplyAction(cur.ID, act) == nil {
			acted = true
		}
	}
	if rm.Game.Phase == ludo.PhaseMatchOver {
		persistCompletedLudoMatchIfNeeded(r.Context(), st, mgr, rm)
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
	apperr.WriteExpressJSON(w, http.StatusOK, ludoStepAIResponse{Room: snap, Acted: acted})
}

// POST /api/minigames/ludo/rooms/{id}/leave
func leaveLudoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:ludo:room:leave", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := ludoManagerForState(st)
	rm := mgr.getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi Cờ Cá Ngựa").WriteResponse(w)
		return
	}
	if !rm.isSeatedHumanLocked(callerID) {
		snap := rm.snapshotLocked(callerID)
		rm.mu.Unlock()
		apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
		apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true, Room: &snap})
		return
	}

	switch rm.Status {
	case "waiting":
		nextPlayers := make([]LudoRoomPlayerSummaryDTO, 0, len(rm.Players))
		for _, p := range rm.Players {
			if p.ID != callerID {
				p.SeatIndex = len(nextPlayers)
				nextPlayers = append(nextPlayers, p)
			}
		}
		rm.Players = nextPlayers
		reassignLudoSeatColorsLocked(rm)
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, rm.ID, "empty")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true})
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
		apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true, Room: &snap})

	case "playing":
		rm.convertPlayingHumansToBotsLocked(map[string]bool{callerID: true})
		rm.presence.remove(callerID)
		if len(rm.humanIDsLocked()) == 0 {
			rm.closeLocked("empty")
			rm.mu.Unlock()
			mgr.deleteRoom(rm)
			publishMinigameRoomClosed(st, rm.ID, "empty")
			apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
			apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true})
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
		apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true, Room: &snap})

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
		apperr.WriteExpressJSON(w, http.StatusOK, ludoLeaveRoomResponse{OK: true, Room: &snap})
	}
}
