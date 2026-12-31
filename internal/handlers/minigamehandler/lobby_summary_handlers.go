package minigamehandler

import (
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

const (
	lobbySSEKeepAlive = 20 * time.Second
	lobbySSEDebounce  = 25 * time.Millisecond
)

var arcadeLobbyGameOrder = []string{
	"monopoly",
	"gunny",
	"uno",
	"kittens",
	"bomber",
	"ludo",
	"baucua",
	"skygarden",
	"chess",
	"xiangqi",
	"domino",
	"go",
}

// ArcadeLobbyGameStatsDTO aggregates live lobby metrics for one mini-game.
type ArcadeLobbyGameStatsDTO struct {
	OpenRooms     int `json:"openRooms"`
	ActiveRooms   int `json:"activeRooms"`
	PlayersOnline int `json:"playersOnline"`
}

// ArcadeMyRoomDTO summarizes one active (waiting or playing) room where the caller is seated.
type ArcadeMyRoomDTO struct {
	Game        string `json:"game"`
	RoomID      string `json:"roomId"`
	RoomCode    string `json:"roomCode"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	PlayerCount int    `json:"playerCount"`
	MaxPlayers  int    `json:"maxPlayers"`
	IsHost      bool   `json:"isHost"`
	HasPassword bool   `json:"hasPassword"`
}

// ArcadeLobbySummaryDTO is the live arcade-wide summary returned by GET /api/minigames/lobby
// and emitted as event: lobby_update over GET /api/minigames/lobby/stream.
type ArcadeLobbySummaryDTO struct {
	UpdatedAt          string                             `json:"updatedAt"`
	TotalOpenRooms     int                                `json:"totalOpenRooms"`
	TotalOnlinePlayers int                                `json:"totalOnlinePlayers"`
	Games              map[string]ArcadeLobbyGameStatsDTO `json:"games"`
	MyRooms            []ArcadeMyRoomDTO                  `json:"myRooms"`
}

type myRoomSortable struct {
	dto       ArcadeMyRoomDTO
	createdAt time.Time
	updatedAt time.Time
}

// lobbyBroker fans out lightweight non-blocking wake-ups to active GET /api/minigames/lobby/stream clients.
type lobbyBroker struct {
	mu     sync.RWMutex
	nextID uint64
	subs   map[uint64]chan struct{}
}

func newLobbyBroker() *lobbyBroker {
	return &lobbyBroker{
		subs: make(map[uint64]chan struct{}),
	}
}

func (b *lobbyBroker) subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.subs[id] = ch
	b.mu.Unlock()
	unsub := func() {
		b.mu.Lock()
		delete(b.subs, id)
		b.mu.Unlock()
	}
	return ch, unsub
}

func (b *lobbyBroker) notify() {
	b.mu.RLock()
	for _, ch := range b.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	b.mu.RUnlock()
}

var lobbyBrokersByState sync.Map // map[*state.AppState]*lobbyBroker

func lobbyBrokerForState(st *state.AppState) *lobbyBroker {
	if val, ok := lobbyBrokersByState.Load(st); ok {
		return val.(*lobbyBroker)
	}
	fresh := newLobbyBroker()
	actual, _ := lobbyBrokersByState.LoadOrStore(st, fresh)
	return actual.(*lobbyBroker)
}

// notifyLobbyChanged wakes all connected arcade lobby SSE streams for st.
func notifyLobbyChanged(st *state.AppState) {
	if st == nil {
		return
	}
	if val, ok := lobbyBrokersByState.Load(st); ok {
		val.(*lobbyBroker).notify()
	}
}

func registerLobbySSERoute(mux *http.ServeMux, st *state.AppState) {
	mux.HandleFunc("GET /api/minigames/lobby/stream", func(w http.ResponseWriter, r *http.Request) {
		streamArcadeLobby(w, r, st)
	})
}

func buildArcadeLobbySummary(st *state.AppState, callerID string, includeRestricted bool) ArcadeLobbySummaryDTO {
	visibleOrder := arcadeLobbyGameOrder
	if !includeRestricted {
		visibleOrder = []string{"ludo", "chess", "xiangqi", "domino", "go"}
	}
	games := make(map[string]ArcadeLobbyGameStatsDTO, len(visibleOrder))
	for _, key := range visibleOrder {
		games[key] = ArcadeLobbyGameStatsDTO{}
	}
	var mySortable []myRoomSortable

	// 1. Monopoly
	if includeRestricted {
		var stats ArcadeLobbyGameStatsDTO
		for _, rm := range managerForState(st).roomIndex.snapshotList() {
			rm.mu.Lock()
			if rm.closed {
				rm.mu.Unlock()
				continue
			}
			isSolo := rm.Mode == monopoly.ModeSoloAI || rm.WireMode == "solo_ai"
			if rm.Status == "waiting" && !rm.IsPrivate && !isSolo {
				stats.OpenRooms++
			}
			if rm.Status == "waiting" || rm.Status == "playing" {
				stats.ActiveRooms++
			}
			callerSeated := false
			for i := range rm.Players {
				p := rm.Players[i]
				if p.PlayerType != monopoly.PlayerTypeBot && p.Connected {
					stats.PlayersOnline++
				}
				if callerID != "" && p.ID == callerID && (p.PlayerType != monopoly.PlayerTypeBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
					callerSeated = true
				}
			}
			if callerSeated && (rm.Status == "waiting" || rm.Status == "playing") {
				mySortable = append(mySortable, myRoomSortable{
					dto: ArcadeMyRoomDTO{
						Game:        "monopoly",
						RoomID:      rm.ID.String(),
						RoomCode:    rm.Code,
						Name:        rm.Name,
						Status:      rm.Status,
						PlayerCount: len(rm.Players),
						MaxPlayers:  rm.MaxPlayers,
						IsHost:      rm.HostPlayerID == callerID,
						HasPassword: rm.Password != "",
					},
					createdAt: rm.CreatedAt,
					updatedAt: rm.UpdatedAt,
				})
			}
			rm.mu.Unlock()
		}
		games["monopoly"] = stats
	}

	// 2. Gunny
	if includeRestricted {
		var stats ArcadeLobbyGameStatsDTO
		for _, rm := range gunnyManagerForState(st).roomIndex.snapshotList() {
			rm.mu.Lock()
			if rm.closed {
				rm.mu.Unlock()
				continue
			}
			isSolo := rm.IsSoloAI || rm.Mode == gunny.ModeSoloPvP
			if rm.Status == "waiting" && !rm.IsPrivate && !isSolo {
				stats.OpenRooms++
			}
			if rm.Status == "waiting" || rm.Status == "playing" {
				stats.ActiveRooms++
			}
			callerSeated := false
			for i := range rm.Players {
				p := rm.Players[i]
				if !p.IsBot && p.Connected {
					stats.PlayersOnline++
				}
				if callerID != "" && p.ID == callerID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
					callerSeated = true
				}
			}
			if callerSeated && (rm.Status == "waiting" || rm.Status == "playing") {
				name := rm.Name
				if name == "" {
					name = fmt.Sprintf("Đấu Trường Gunny %s", rm.Code)
				}
				mySortable = append(mySortable, myRoomSortable{
					dto: ArcadeMyRoomDTO{
						Game:        "gunny",
						RoomID:      rm.ID.String(),
						RoomCode:    rm.Code,
						Name:        name,
						Status:      rm.Status,
						PlayerCount: len(rm.Players),
						MaxPlayers:  rm.MaxPlayers,
						IsHost:      rm.HostActorID == callerID,
						HasPassword: rm.Password != "",
					},
					createdAt: rm.CreatedAt,
					updatedAt: rm.UpdatedAt,
				})
			}
			rm.mu.Unlock()
		}
		games["gunny"] = stats
	}

	// 3. UNO
	if includeRestricted {
		var stats ArcadeLobbyGameStatsDTO
		for _, rm := range unoManagerForState(st).roomIndex.snapshotList() {
			rm.mu.RLock()
			if rm.closed {
				rm.mu.RUnlock()
				continue
			}
			if rm.Status == "waiting" && !rm.IsPrivate && !rm.IsSoloAI {
				stats.OpenRooms++
			}
			if rm.Status == "waiting" || rm.Status == "playing" {
				stats.ActiveRooms++
			}
			callerSeated := false
			for i := range rm.Players {
				p := rm.Players[i]
				if !p.IsAI && p.Connected {
					stats.PlayersOnline++
				}
				if callerID != "" && p.ID == callerID && (!p.IsAI || rm.isDisconnectedBotTakeoverLocked(callerID)) {
					callerSeated = true
				}
			}
			if callerSeated && (rm.Status == "waiting" || rm.Status == "playing") {
				mySortable = append(mySortable, myRoomSortable{
					dto: ArcadeMyRoomDTO{
						Game:        "uno",
						RoomID:      rm.ID.String(),
						RoomCode:    rm.Code,
						Name:        rm.Name,
						Status:      rm.Status,
						PlayerCount: len(rm.Players),
						MaxPlayers:  rm.MaxPlayers,
						IsHost:      rm.HostActorID == callerID,
						HasPassword: rm.Password != "",
					},
					createdAt: rm.CreatedAt,
					updatedAt: rm.UpdatedAt,
				})
			}
			rm.mu.RUnlock()
		}
		games["uno"] = stats
	}

	// 4. Exploding Kittens
	if includeRestricted {
		var stats ArcadeLobbyGameStatsDTO
		for _, rm := range kittensManagerForState(st).roomIndex.snapshotList() {
			rm.mu.RLock()
			if rm.closed {
				rm.mu.RUnlock()
				continue
			}
			if rm.Status == "waiting" && !rm.IsPrivate && !rm.IsSoloAI {
				stats.OpenRooms++
			}
			if rm.Status == "waiting" || rm.Status == "playing" {
				stats.ActiveRooms++
			}
			callerSeated := false
			for i := range rm.Players {
				p := rm.Players[i]
				if !p.IsAI && p.Connected {
					stats.PlayersOnline++
				}
				if callerID != "" && p.ID == callerID && (!p.IsAI || rm.isDisconnectedBotTakeoverLocked(callerID)) {
					callerSeated = true
				}
			}
			if callerSeated && (rm.Status == "waiting" || rm.Status == "playing") {
				mySortable = append(mySortable, myRoomSortable{
					dto: ArcadeMyRoomDTO{
						Game:        "kittens",
						RoomID:      rm.ID.String(),
						RoomCode:    rm.Code,
						Name:        rm.Name,
						Status:      rm.Status,
						PlayerCount: len(rm.Players),
						MaxPlayers:  rm.MaxPlayers,
						IsHost:      rm.HostActorID == callerID,
						HasPassword: rm.Password != "",
					},
					createdAt: rm.CreatedAt,
					updatedAt: rm.UpdatedAt,
				})
			}
			rm.mu.RUnlock()
		}
		games["kittens"] = stats
	}

	// 5. Bomber
	if includeRestricted {
		var stats ArcadeLobbyGameStatsDTO
		for _, rm := range bomberManagerForState(st).roomIndex.snapshotList() {
			rm.mu.RLock()
			if rm.closed {
				rm.mu.RUnlock()
				continue
			}
			isSolo := rm.IsSoloAI || rm.Mode == bomber.ModeAIBattle
			if rm.Status == "waiting" && !rm.IsPrivate && !isSolo {
				stats.OpenRooms++
			}
			if rm.Status == "waiting" || rm.Status == "playing" {
				stats.ActiveRooms++
			}
			callerSeated := false
			for i := range rm.Players {
				p := rm.Players[i]
				if !p.IsBot && p.Connected {
					stats.PlayersOnline++
				}
				if callerID != "" && p.ID == callerID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
					callerSeated = true
				}
			}
			if callerSeated && (rm.Status == "waiting" || rm.Status == "playing") {
				mySortable = append(mySortable, myRoomSortable{
					dto: ArcadeMyRoomDTO{
						Game:        "bomber",
						RoomID:      rm.ID.String(),
						RoomCode:    rm.Code,
						Name:        rm.Name,
						Status:      rm.Status,
						PlayerCount: len(rm.Players),
						MaxPlayers:  rm.MaxPlayers,
						IsHost:      rm.HostActorID == callerID,
						HasPassword: rm.Password != "",
					},
					createdAt: rm.CreatedAt,
					updatedAt: rm.UpdatedAt,
				})
			}
			rm.mu.RUnlock()
		}
		games["bomber"] = stats
	}

	// 6. Ludo
	{
		var stats ArcadeLobbyGameStatsDTO
		for _, rm := range ludoManagerForState(st).roomIndex.snapshotList() {
			rm.mu.RLock()
			if rm.closed {
				rm.mu.RUnlock()
				continue
			}
			if rm.Status == "waiting" && !rm.IsPrivate && !rm.IsSoloAI {
				stats.OpenRooms++
			}
			if rm.Status == "waiting" || rm.Status == "playing" {
				stats.ActiveRooms++
			}
			callerSeated := false
			for i := range rm.Players {
				p := rm.Players[i]
				if !p.IsBot && p.Connected {
					stats.PlayersOnline++
				}
				if callerID != "" && p.ID == callerID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
					callerSeated = true
				}
			}
			if callerSeated && (rm.Status == "waiting" || rm.Status == "playing") {
				mySortable = append(mySortable, myRoomSortable{
					dto: ArcadeMyRoomDTO{
						Game:        "ludo",
						RoomID:      rm.ID.String(),
						RoomCode:    rm.Code,
						Name:        rm.Name,
						Status:      rm.Status,
						PlayerCount: len(rm.Players),
						MaxPlayers:  rm.MaxPlayers,
						IsHost:      rm.HostActorID == callerID,
						HasPassword: rm.Password != "",
					},
					createdAt: rm.CreatedAt,
					updatedAt: rm.UpdatedAt,
				})
			}
			rm.mu.RUnlock()
		}
		games["ludo"] = stats
	}

	// 7. Bau Cua
	if includeRestricted {
		var stats ArcadeLobbyGameStatsDTO
		for _, rm := range bauCuaManagerForState(st).roomIndex.snapshotList() {
			rm.mu.RLock()
			if rm.closed {
				rm.mu.RUnlock()
				continue
			}
			if rm.Status == "waiting" && !rm.IsPrivate && !rm.IsSoloAI {
				stats.OpenRooms++
			}
			if rm.Status == "waiting" || rm.Status == "playing" {
				stats.ActiveRooms++
			}
			callerSeated := false
			for i := range rm.Players {
				p := rm.Players[i]
				if !p.IsBot && p.Connected {
					stats.PlayersOnline++
				}
				if callerID != "" && p.ID == callerID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
					callerSeated = true
				}
			}
			if callerSeated && (rm.Status == "waiting" || rm.Status == "playing") {
				mySortable = append(mySortable, myRoomSortable{
					dto: ArcadeMyRoomDTO{
						Game:        "baucua",
						RoomID:      rm.ID.String(),
						RoomCode:    rm.Code,
						Name:        rm.Name,
						Status:      rm.Status,
						PlayerCount: len(rm.Players),
						MaxPlayers:  rm.MaxPlayers,
						IsHost:      rm.HostActorID == callerID,
						HasPassword: rm.Password != "",
					},
					createdAt: rm.CreatedAt,
					updatedAt: rm.UpdatedAt,
				})
			}
			rm.mu.RUnlock()
		}
		games["baucua"] = stats
	}

	// 8. Sky Garden (Vuon May)
	if includeRestricted {
		var stats ArcadeLobbyGameStatsDTO
		for _, rm := range skyGardenManagerForState(st).roomIndex.snapshotList() {
			rm.mu.RLock()
			if rm.closed {
				rm.mu.RUnlock()
				continue
			}
			if rm.Status == "waiting" && !rm.IsPrivate && !rm.IsSoloAI {
				stats.OpenRooms++
			}
			if rm.Status == "waiting" || rm.Status == "playing" {
				stats.ActiveRooms++
			}
			callerSeated := false
			for i := range rm.Players {
				p := rm.Players[i]
				if !p.IsBot && p.Connected {
					stats.PlayersOnline++
				}
				if callerID != "" && p.ID == callerID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
					callerSeated = true
				}
			}
			if callerSeated && (rm.Status == "waiting" || rm.Status == "playing") {
				mySortable = append(mySortable, myRoomSortable{
					dto: ArcadeMyRoomDTO{
						Game:        "skygarden",
						RoomID:      rm.ID.String(),
						RoomCode:    rm.Code,
						Name:        rm.Name,
						Status:      rm.Status,
						PlayerCount: len(rm.Players),
						MaxPlayers:  rm.MaxPlayers,
						IsHost:      rm.HostActorID == callerID,
						HasPassword: rm.Password != "",
					},
					createdAt: rm.CreatedAt,
					updatedAt: rm.UpdatedAt,
				})
			}
			rm.mu.RUnlock()
		}
		games["skygarden"] = stats
	}

	// 9-12. Luxury 2027 Board Suite (chess, xiangqi, domino, go)
	for _, slug := range boardgame.AllSlugs {
		var stats ArcadeLobbyGameStatsDTO
		for _, rm := range boardManagerForState(st, slug).roomIndex.snapshotList() {
			rm.mu.RLock()
			if rm.closed {
				rm.mu.RUnlock()
				continue
			}
			if rm.Status == "waiting" && !rm.IsPrivate && !rm.IsSoloAI {
				stats.OpenRooms++
			}
			if rm.Status == "waiting" || rm.Status == "playing" {
				stats.ActiveRooms++
			}
			callerSeated := false
			for i := range rm.Players {
				p := rm.Players[i]
				if !p.IsBot && p.Connected {
					stats.PlayersOnline++
				}
				if callerID != "" && p.ID == callerID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
					callerSeated = true
				}
			}
			if callerSeated && (rm.Status == "waiting" || rm.Status == "playing") {
				mySortable = append(mySortable, myRoomSortable{
					dto: ArcadeMyRoomDTO{
						Game:        string(slug),
						RoomID:      rm.ID.String(),
						RoomCode:    rm.Code,
						Name:        rm.Name,
						Status:      rm.Status,
						PlayerCount: len(rm.Players),
						MaxPlayers:  rm.Config.MaxPlayers,
						IsHost:      rm.HostActorID == callerID,
						HasPassword: rm.Password != "",
					},
					createdAt: rm.CreatedAt,
					updatedAt: rm.UpdatedAt,
				})
			}
			rm.mu.RUnlock()
		}
		games[string(slug)] = stats
	}

	totalOpen := 0
	totalOnline := 0
	for _, key := range visibleOrder {
		g := games[key]
		totalOpen += g.OpenRooms
		totalOnline += g.PlayersOnline
	}

	sort.Slice(mySortable, func(i, j int) bool {
		if !mySortable[i].createdAt.Equal(mySortable[j].createdAt) {
			return mySortable[i].createdAt.After(mySortable[j].createdAt)
		}
		return mySortable[i].updatedAt.After(mySortable[j].updatedAt)
	})
	myRooms := make([]ArcadeMyRoomDTO, len(mySortable))
	for i := range mySortable {
		myRooms[i] = mySortable[i].dto
	}

	return ArcadeLobbySummaryDTO{
		UpdatedAt:          formatTimeISO(time.Now().UTC()),
		TotalOpenRooms:     totalOpen,
		TotalOnlinePlayers: totalOnline,
		Games:              games,
		MyRooms:            myRooms,
	}
}

func lobbySummariesEqual(a, b ArcadeLobbySummaryDTO) bool {
	if a.TotalOpenRooms != b.TotalOpenRooms || a.TotalOnlinePlayers != b.TotalOnlinePlayers {
		return false
	}
	if len(a.Games) != len(b.Games) {
		return false
	}
	for key, av := range a.Games {
		bv, ok := b.Games[key]
		if !ok || av != bv {
			return false
		}
	}
	if len(a.MyRooms) != len(b.MyRooms) {
		return false
	}
	for i := range a.MyRooms {
		if a.MyRooms[i] != b.MyRooms[i] {
			return false
		}
	}
	return true
}

// GET /api/minigames/lobby
func getArcadeLobbySummary(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:lobby:summary", 180, time.Minute) {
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
	summary := buildArcadeLobbySummary(st, callerID, isRegisteredMember(ident))
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, summary)
}

// GET /api/minigames/lobby/stream
func streamArcadeLobby(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:lobby:stream", 60, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, true)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	callerID := ""
	if ident != nil {
		callerID = ident.PlayerID.String()
	}
	includeRestricted := isRegisteredMember(ident)

	var shutdownCh <-chan struct{}
	if st != nil && st.Realtime != nil {
		shutdownCh = st.Realtime.ShutdownChan()
	}

	notifyCh, unsub := lobbyBrokerForState(st).subscribe()
	defer unsub()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", cacheControlSSE)
	h.Set("X-Accel-Buffering", "no")
	h.Del("ETag")
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)
	flush := func() { _ = rc.Flush() }
	flush()
	if r.Method == http.MethodHead {
		return
	}

	ctx := r.Context()
	if isClosed(shutdownCh) || ctx.Err() != nil {
		return
	}

	last := buildArcadeLobbySummary(st, callerID, includeRestricted)
	if encoded, err := apperr.MarshalJSONNoEscape(last); err == nil {
		if writeErr := writeMinigameSSEEvent(w, flush, "lobby_update", string(encoded)); writeErr != nil {
			return
		}
	}

	keepAlive := time.NewTicker(lobbySSEKeepAlive)
	defer keepAlive.Stop()

	var debounceTimer *time.Timer
	var debounceCh <-chan time.Time
	stopDebounce := func() {
		if debounceTimer != nil {
			if !debounceTimer.Stop() {
				select {
				case <-debounceTimer.C:
				default:
				}
			}
			debounceTimer = nil
			debounceCh = nil
		}
	}
	defer stopDebounce()

	for {
		select {
		case <-shutdownCh:
			return
		case <-ctx.Done():
			return
		case <-notifyCh:
			if debounceTimer == nil {
				debounceTimer = time.NewTimer(lobbySSEDebounce)
				debounceCh = debounceTimer.C
			}
		case <-debounceCh:
			debounceTimer = nil
			debounceCh = nil
			next := buildArcadeLobbySummary(st, callerID, includeRestricted)
			if lobbySummariesEqual(last, next) {
				continue
			}
			last = next
			if encoded, err := apperr.MarshalJSONNoEscape(next); err == nil {
				if writeErr := writeMinigameSSEEvent(w, flush, "lobby_update", string(encoded)); writeErr != nil {
					return
				}
			}
		case <-keepAlive.C:
			if err := writeMinigameSSEPing(w, flush); err != nil {
				return
			}
		}
	}
}
