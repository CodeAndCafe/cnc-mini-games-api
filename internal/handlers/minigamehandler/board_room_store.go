package minigamehandler

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

type boardRoom struct {
	mu                    sync.RWMutex
	ID                    uuid.UUID
	Code                  string
	GameSlug              boardgame.GameSlug
	Name                  string
	HostActorID           string
	Status                string // "waiting" | "playing" | "finished"
	Config                boardgame.MatchConfig
	IsPrivate             bool
	Password              string
	IsSoloAI              bool
	BotFill               bool
	RequestedAI           int
	Players               []BoardRoomPlayerDTO
	Engine                boardgame.Engine
	RematchRoomID         *uuid.UUID
	MatchID               uuid.UUID
	MatchPersisted        bool
	Version               int64
	CreatedAt             time.Time
	StartedAt             time.Time
	LastClockTickAt       time.Time
	UpdatedAt             time.Time
	FinishedAt            *time.Time
	presence              roomPresence
	disconnectedBotOrigin map[string]string
	closed                bool
	closedReason          string
}

func (rm *boardRoom) snapshotLocked(viewerActorID string) BoardRoomSnapshotDTO {
	players := make([]BoardRoomPlayerDTO, len(rm.Players))
	copy(players, rm.Players)

	myActorID := ""
	mySeatIdx := -1
	for i := range players {
		if rm.Engine != nil {
			players[i].TimeLeftMs = rm.Engine.SeatTimeLeftMs(i)
		} else if rm.Config.TimeControlSec > 0 {
			players[i].TimeLeftMs = int64(rm.Config.TimeControlSec) * 1000
		}
		if viewerActorID != "" && players[i].ID == viewerActorID && (!players[i].IsBot || rm.isDisconnectedBotTakeoverLocked(viewerActorID)) {
			myActorID = viewerActorID
			mySeatIdx = i
		}
	}

	var engState any
	var outcomePtr *boardgame.MatchOutcome
	if rm.Engine != nil {
		engState = rm.Engine.SnapshotForViewer(mySeatIdx)
		out := rm.Engine.Outcome()
		if out.Finished {
			cp := out
			cp.Scores = append([]int(nil), out.Scores...)
			outcomePtr = &cp
			for i := range players {
				if i < len(out.Scores) {
					players[i].Score = out.Scores[i]
				}
			}
		}
	}

	var rematchPtr *string
	if rm.RematchRoomID != nil && *rm.RematchRoomID != uuid.Nil {
		s := rm.RematchRoomID.String()
		rematchPtr = &s
	}

	return BoardRoomSnapshotDTO{
		Game:           rm.GameSlug,
		ID:             rm.ID.String(),
		RoomCode:       rm.Code,
		RoomName:       rm.Name,
		Name:           rm.Name,
		Status:         rm.Status,
		HostActorID:    rm.HostActorID,
		MyActorID:      myActorID,
		MySeatIndex:    mySeatIdx,
		IsHost:         viewerActorID != "" && viewerActorID == rm.HostActorID,
		IsPrivate:      rm.IsPrivate,
		HasPassword:    rm.Password != "",
		IsSoloAI:       rm.IsSoloAI,
		Mode:           rm.Config.Mode,
		BoardTheme:     rm.Config.BoardTheme,
		AIDifficulty:   rm.Config.AIDifficulty,
		MaxPlayers:     rm.Config.MaxPlayers,
		TimeControlSec: rm.Config.TimeControlSec,
		IncrementSec:   rm.Config.IncrementSec,
		BoardSize:      rm.Config.BoardSize,
		Komi:           rm.Config.Komi,
		TargetScore:    rm.Config.TargetScore,
		DominoMode:     rm.Config.DominoMode,
		Version:        rm.Version,
		Players:        players,
		State:          engState,
		Outcome:        outcomePtr,
		RematchRoomID:  rematchPtr,
		CreatedAt:      formatTimeISO(rm.CreatedAt),
		UpdatedAt:      formatTimeISO(rm.UpdatedAt),
	}
}

type memBoardLBRow struct {
	entry      mgmodel.BoardLeaderboardEntry
	playedMode map[string]bool
}

// BoardRoomManager stores live rooms and in-memory leaderboard/history fallback for one board game slug.
type BoardRoomManager struct {
	slug boardgame.GameSlug
	roomIndex[*boardRoom]

	memMu      sync.RWMutex
	memLB      map[string]*memBoardLBRow
	memHistory map[string][]mgmodel.BoardMatchHistoryItem

	nowFn func() time.Time
}

func newBoardRoomManager(slug boardgame.GameSlug) *BoardRoomManager {
	return &BoardRoomManager{
		slug:       slug,
		roomIndex:  newRoomIndex[*boardRoom](),
		memLB:      make(map[string]*memBoardLBRow),
		memHistory: make(map[string][]mgmodel.BoardMatchHistoryItem),
		nowFn:      func() time.Time { return time.Now().UTC() },
	}
}

func (m *BoardRoomManager) nowUTC() time.Time {
	if m.nowFn != nil {
		return m.nowFn().UTC()
	}
	return time.Now().UTC()
}

type boardManagerKey struct {
	st   *state.AppState
	slug boardgame.GameSlug
}

var boardManagersByState sync.Map // map[boardManagerKey]*BoardRoomManager

func boardManagerForState(st *state.AppState, slug boardgame.GameSlug) *BoardRoomManager {
	key := boardManagerKey{st: st, slug: slug}
	if val, ok := boardManagersByState.Load(key); ok {
		return val.(*BoardRoomManager)
	}
	fresh := newBoardRoomManager(slug)
	actual, _ := boardManagersByState.LoadOrStore(key, fresh)
	return actual.(*BoardRoomManager)
}

func (m *BoardRoomManager) getRoom(idOrCode string) *boardRoom {
	rm, _ := m.roomIndex.get(idOrCode)
	return rm
}

func (m *BoardRoomManager) deleteRoom(rm *boardRoom) {
	if rm != nil {
		m.roomIndex.delete(rm.ID, rm.Code)
	}
}

func (m *BoardRoomManager) deleteSoleHostWaitingRooms(st *state.AppState, hostID string) {
	deleteSoleHostWaitingManagedRooms(st, &m.roomIndex, hostID)
}

func (m *BoardRoomManager) sweepExpiredWithState(st *state.AppState, now time.Time) {
	// 1. Tick active playing clocks before running presence/TTL reaper
	for _, rm := range m.roomIndex.snapshotList() {
		rm.mu.Lock()
		if !rm.closed && rm.Status == "playing" && rm.Engine != nil && !rm.Engine.IsFinished() && !rm.LastClockTickAt.IsZero() {
			elapsedMs := now.Sub(rm.LastClockTickAt).Milliseconds()
			if elapsedMs > 0 {
				rm.LastClockTickAt = now
				if timedOut := rm.Engine.TickClock(elapsedMs); timedOut >= 0 {
					persistCompletedBoardMatchIfNeeded(context.Background(), st, m, rm)
					rm.bumpVersionAndTouchLocked(now)
					ver := rm.Version
					roomID := rm.ID
					rm.mu.Unlock()
					publishMinigameWakeup(st, roomID, ver, "room_snapshot", "")
					continue
				}
			}
		}
		rm.mu.Unlock()
	}
	// 2. Unified presence & room TTL reaping
	sweepManagedRooms(st, &m.roomIndex, now)
}

func computeBoardEloDelta(myElo, oppAvgElo int, result float64, kFactor float64) int {
	expected := 1.0 / (1.0 + math.Pow(10.0, float64(oppAvgElo-myElo)/400.0))
	delta := int(math.Round(kFactor * (result - expected)))
	if result >= 0.99 && delta < 4 {
		delta = 4
	}
	if result <= 0.01 && delta > -4 {
		delta = -4
	}
	return delta
}

func persistCompletedBoardMatchIfNeeded(ctx context.Context, st *state.AppState, mgr *BoardRoomManager, rm *boardRoom) {
	if rm == nil || rm.Engine == nil || !rm.Engine.IsFinished() {
		return
	}
	now := mgr.nowUTC()
	rm.Status = "finished"
	if rm.FinishedAt == nil {
		t := now
		rm.FinishedAt = &t
	}
	if rm.MatchPersisted {
		return
	}
	rm.MatchPersisted = true
	if rm.MatchID == uuid.Nil {
		rm.MatchID = base.GenerateUUID()
	}

	out := rm.Engine.Outcome()
	gameStr := string(rm.GameSlug)

	// Lookup current human ELOs
	var keys []mgmodel.PlayerKey
	for _, p := range rm.Players {
		if !p.IsBot {
			if uid, err := uuid.Parse(p.ID); err == nil {
				keys = append(keys, mgmodel.PlayerKey{PlayerType: p.PlayerType, PlayerID: uid})
			}
		}
	}
	statsMap := make(map[mgmodel.PlayerKey]mgmodel.BoardPlayerStats, len(keys))
	if st != nil && st.DB != nil {
		statsMap = mgmodel.LookupBoardPlayerStats(ctx, st.DB, gameStr, keys)
	} else {
		for _, k := range keys {
			statsMap[k] = mgr.lookupMemBoardStats(k.PlayerType, k.PlayerID)
		}
	}

	// Compute average opponent ELO baseline
	botElo := 1150
	if rm.Config.AIDifficulty == boardgame.AIEasy {
		botElo = 1000
	} else if rm.Config.AIDifficulty == boardgame.AIHard {
		botElo = 1350
	}
	seatElos := make([]int, len(rm.Players))
	for i, p := range rm.Players {
		if p.IsBot {
			seatElos[i] = botElo
		} else if uid, err := uuid.Parse(p.ID); err == nil {
			if s, ok := statsMap[mgmodel.PlayerKey{PlayerType: p.PlayerType, PlayerID: uid}]; ok && s.EloRating > 0 {
				seatElos[i] = s.EloRating
			} else {
				seatElos[i] = mgmodel.BoardInitialELO
			}
		} else {
			seatElos[i] = mgmodel.BoardInitialELO
		}
	}

	isDraw := out.WinnerSeat < 0
	var winnerType string = "draw"
	var winnerID *uuid.UUID
	winnerName := "Hòa"
	if !isDraw && out.WinnerSeat < len(rm.Players) {
		wp := rm.Players[out.WinnerSeat]
		winnerType = wp.PlayerType
		winnerName = wp.DisplayName
		if !wp.IsBot {
			if uid, err := uuid.Parse(wp.ID); err == nil {
				winnerID = &uid
			}
		}
	}

	playersIn := make([]mgmodel.BoardMatchPlayerInput, 0, len(rm.Players))
	for i, p := range rm.Players {
		var pidPtr *uuid.UUID
		if !p.IsBot {
			if uid, err := uuid.Parse(p.ID); err == nil {
				pidPtr = &uid
			}
		}
		oppSum, oppCnt := 0, 0
		for j := range rm.Players {
			if j != i {
				oppSum += seatElos[j]
				oppCnt++
			}
		}
		oppAvg := mgmodel.BoardInitialELO
		if oppCnt > 0 {
			oppAvg = oppSum / oppCnt
		}

		won := !isDraw && i == out.WinnerSeat
		placement := 2
		resVal := 0.0
		if won {
			placement = 1
			resVal = 1.0
		} else if isDraw {
			placement = 1
			resVal = 0.5
		}
		kFactor := 24.0
		if rm.IsSoloAI {
			kFactor = 14.0
		}
		eloDelta := 0
		eloBefore := seatElos[i]
		eloAfter := eloBefore
		if !p.IsBot {
			eloDelta = computeBoardEloDelta(eloBefore, oppAvg, resVal, kFactor)
			eloAfter = eloBefore + eloDelta
			if eloAfter < mgmodel.BoardMinELO {
				eloAfter = mgmodel.BoardMinELO
			}
		}
		score := 0
		if i < len(out.Scores) {
			score = out.Scores[i]
		}
		playersIn = append(playersIn, mgmodel.BoardMatchPlayerInput{
			SeatIndex:   i,
			PlayerType:  p.PlayerType,
			PlayerID:    pidPtr,
			DisplayName: p.DisplayName,
			Username:    derefOptString(p.Username),
			AvatarURL:   p.AvatarURL,
			AvatarSeed:  derefOptString(p.AvatarSeed),
			SeatSide:    p.SeatSide,
			Placement:   placement,
			Score:       score,
			EloBefore:   eloBefore,
			EloAfter:    eloAfter,
			EloDelta:    eloDelta,
			Won:         won,
			Draw:        isDraw,
		})
	}

	dur := int(now.Sub(rm.StartedAt).Seconds())
	if dur < 1 {
		dur = 1
	}
	outcomeJSON, _ := json.Marshal(out)
	rec := mgmodel.BoardMatchRecordInput{
		MatchID:          rm.MatchID,
		Game:             gameStr,
		RoomCode:         rm.Code,
		Mode:             rm.Config.Mode,
		BoardTheme:       rm.Config.BoardTheme,
		AIDifficulty:     string(rm.Config.AIDifficulty),
		WinnerPlayerType: winnerType,
		WinnerPlayerID:   winnerID,
		WinnerName:       winnerName,
		Reason:           out.Reason,
		SummaryText:      out.SummaryText,
		DurationSeconds:  dur,
		OutcomeJSON:      outcomeJSON,
		CreatedAt:        rm.StartedAt,
		FinishedAt:       now,
		Players:          playersIn,
	}

	if st != nil && st.DB != nil {
		if appErr := mgmodel.RecordCompletedBoardMatch(ctx, st.DB, rec); appErr != nil {
			slog.Warn("Failed to persist board match to PG", "game", gameStr, "error", appErr.Message)
		}
	} else {
		mgr.recordMemBoardMatch(rec)
	}
	bumpGameLeaderboardVersion(ctx, st, redisclient.KeyMinigameBoardLeaderboardVersion(gameStr))
}

func (m *BoardRoomManager) lookupMemBoardStats(playerType string, playerID uuid.UUID) mgmodel.BoardPlayerStats {
	m.memMu.RLock()
	defer m.memMu.RUnlock()
	if row, ok := m.memLB[playerType+":"+playerID.String()]; ok {
		return mgmodel.BoardPlayerStats{
			EloRating:   row.entry.EloRating,
			GamesPlayed: row.entry.GamesPlayed,
		}
	}
	return mgmodel.BoardPlayerStats{EloRating: mgmodel.BoardInitialELO}
}

func (m *BoardRoomManager) recordMemBoardMatch(rec mgmodel.BoardMatchRecordInput) {
	m.memMu.Lock()
	defer m.memMu.Unlock()
	iso := formatTimeISO(rec.FinishedAt)
	for _, pl := range rec.Players {
		if (pl.PlayerType != "user" && pl.PlayerType != "guest") || pl.PlayerID == nil || *pl.PlayerID == uuid.Nil {
			continue
		}
		key := pl.PlayerType + ":" + pl.PlayerID.String()
		row, exists := m.memLB[key]
		if !exists {
			row = &memBoardLBRow{
				entry: mgmodel.BoardLeaderboardEntry{
					Game:        rec.Game,
					PlayerType:  pl.PlayerType,
					PlayerID:    pl.PlayerID.String(),
					DisplayName: pl.DisplayName,
					EloRating:   mgmodel.BoardInitialELO,
					PeakElo:     mgmodel.BoardInitialELO,
				},
				playedMode: make(map[string]bool),
			}
			m.memLB[key] = row
		}
		e := &row.entry
		e.DisplayName = pl.DisplayName
		if pl.Username != "" {
			u := pl.Username
			e.Username = &u
		}
		if pl.AvatarURL != "" {
			a := pl.AvatarURL
			e.AvatarURL = &a
		}
		if pl.AvatarSeed != "" {
			s := pl.AvatarSeed
			e.AvatarSeed = &s
		}
		e.EloRating = pl.EloAfter
		if e.EloRating < mgmodel.BoardMinELO {
			e.EloRating = mgmodel.BoardMinELO
		}
		if e.EloRating > e.PeakElo {
			e.PeakElo = e.EloRating
		}
		e.GamesPlayed++
		if pl.Won {
			e.Wins++
			e.CurrentStreak++
			if e.CurrentStreak > e.BestStreak {
				e.BestStreak = e.CurrentStreak
			}
		} else if pl.Draw {
			e.Draws++
		} else {
			e.Losses++
			e.CurrentStreak = 0
		}
		if pl.Score > e.BestScore {
			e.BestScore = pl.Score
		}
		e.WinRate = math.Round(float64(e.Wins)*1000.0/float64(e.GamesPlayed)) / 10.0
		e.RankTier = mgmodel.ComputeRankTier(e.EloRating)
		e.LastPlayedAt = &iso
		row.playedMode[strings.ToLower(rec.Mode)] = true

		item := mgmodel.BoardMatchHistoryItem{
			MatchID:         rec.MatchID.String(),
			Game:            rec.Game,
			RoomCode:        rec.RoomCode,
			Mode:            rec.Mode,
			BoardTheme:      rec.BoardTheme,
			AIDifficulty:    rec.AIDifficulty,
			WinnerName:      rec.WinnerName,
			Reason:          rec.Reason,
			SummaryText:     rec.SummaryText,
			DurationSeconds: rec.DurationSeconds,
			MyPlacement:     pl.Placement,
			MyScore:         pl.Score,
			MyEloDelta:      pl.EloDelta,
			Won:             pl.Won,
			Draw:            pl.Draw,
			FinishedAt:      iso,
		}
		m.memHistory[key] = append([]mgmodel.BoardMatchHistoryItem{item}, m.memHistory[key]...)
		if len(m.memHistory[key]) > 100 {
			m.memHistory[key] = m.memHistory[key][:100]
		}
	}
}

func (m *BoardRoomManager) queryMemBoardLeaderboard(raw mgmodel.BoardLeaderboardQuery, viewer *CallerIdentity) mgmodel.BoardLeaderboardResponse {
	q := raw.Normalize()
	m.memMu.RLock()
	unscoped := make([]mgmodel.BoardLeaderboardEntry, 0, len(m.memLB))
	for _, r := range m.memLB {
		if r.entry.GamesPlayed <= 0 {
			continue
		}
		if q.Filter == "member" && r.entry.PlayerType != "user" {
			continue
		}
		if q.Filter == "guest" && r.entry.PlayerType != "guest" {
			continue
		}
		if q.Mode != "all" && !r.playedMode[q.Mode] {
			continue
		}
		unscoped = append(unscoped, r.entry)
	}
	m.memMu.RUnlock()

	sort.Slice(unscoped, func(i, j int) bool {
		a, b := unscoped[i], unscoped[j]
		switch q.Sort {
		case "wins":
			if a.Wins != b.Wins {
				return a.Wins > b.Wins
			}
		case "games_played":
			if a.GamesPlayed != b.GamesPlayed {
				return a.GamesPlayed > b.GamesPlayed
			}
		case "best_score":
			if a.BestScore != b.BestScore {
				return a.BestScore > b.BestScore
			}
		case "best_streak":
			if a.BestStreak != b.BestStreak {
				return a.BestStreak > b.BestStreak
			}
		}
		if a.EloRating != b.EloRating {
			return a.EloRating > b.EloRating
		}
		if a.Wins != b.Wins {
			return a.Wins > b.Wins
		}
		return a.PlayerID < b.PlayerID
	})

	var myEntry *mgmodel.BoardLeaderboardEntry
	for i := range unscoped {
		unscoped[i].Rank = i + 1
		if viewer != nil && unscoped[i].PlayerType == viewer.PlayerType && unscoped[i].PlayerID == viewer.PlayerID.String() {
			cp := unscoped[i]
			myEntry = &cp
		}
	}

	filtered := unscoped
	if q.Search != "" {
		needle := strings.ToLower(q.Search)
		filtered = make([]mgmodel.BoardLeaderboardEntry, 0, len(unscoped))
		for _, e := range unscoped {
			if strings.Contains(strings.ToLower(e.DisplayName), needle) ||
				(e.Username != nil && strings.Contains(strings.ToLower(*e.Username), needle)) {
				filtered = append(filtered, e)
			}
		}
	}
	paged, total := paginateSlice(filtered, q.Limit, q.Offset)
	return mgmodel.BoardLeaderboardResponse{
		Game:    string(m.slug),
		Entries: paged,
		MyEntry: myEntry,
		Total:   total,
		Filter:  q.Filter,
		Mode:    q.Mode,
		Sort:    q.Sort,
		Search:  q.Search,
		Limit:   q.Limit,
		Offset:  q.Offset,
	}
}

func (m *BoardRoomManager) queryMemBoardHistory(playerType string, playerID uuid.UUID, limit, offset int) ([]mgmodel.BoardMatchHistoryItem, int) {
	m.memMu.RLock()
	list := m.memHistory[playerType+":"+playerID.String()]
	m.memMu.RUnlock()
	return paginateSlice(list, limit, offset)
}

func (m *BoardRoomManager) updateMemBoardGuestName(guestID uuid.UUID, cleanName string) {
	key := "guest:" + guestID.String()
	m.memMu.Lock()
	if row, ok := m.memLB[key]; ok {
		row.entry.DisplayName = cleanName
	}
	m.memMu.Unlock()
}

func (m *BoardRoomManager) claimMemBoardGuestToUser(guestID uuid.UUID, reg CallerIdentity) int {
	gKey := "guest:" + guestID.String()
	uKey := "user:" + reg.PlayerID.String()
	m.memMu.Lock()
	defer m.memMu.Unlock()
	gRow, ok := m.memLB[gKey]
	if !ok {
		return 0
	}
	merged := gRow.entry.GamesPlayed
	if uRow, exists := m.memLB[uKey]; exists {
		ue, ge := &uRow.entry, &gRow.entry
		ue.EloRating = weightedMergeELO(ue.EloRating, ue.GamesPlayed, ge.EloRating, ge.GamesPlayed, mgmodel.BoardMinELO)
		if ge.PeakElo > ue.PeakElo {
			ue.PeakElo = ge.PeakElo
		}
		ue.GamesPlayed += ge.GamesPlayed
		ue.Wins += ge.Wins
		ue.Losses += ge.Losses
		ue.Draws += ge.Draws
		if ge.BestStreak > ue.BestStreak {
			ue.BestStreak = ge.BestStreak
		}
		if ge.BestScore > ue.BestScore {
			ue.BestScore = ge.BestScore
		}
		ue.DisplayName = reg.DisplayName
		if reg.Username != "" {
			u := reg.Username
			ue.Username = &u
		}
		if reg.AvatarURL != "" {
			a := reg.AvatarURL
			ue.AvatarURL = &a
		}
		ue.WinRate = math.Round(float64(ue.Wins)*1000.0/float64(ue.GamesPlayed)) / 10.0
		ue.RankTier = mgmodel.ComputeRankTier(ue.EloRating)
		for mode := range gRow.playedMode {
			uRow.playedMode[mode] = true
		}
	} else {
		gRow.entry.PlayerType = "user"
		gRow.entry.PlayerID = reg.PlayerID.String()
		gRow.entry.DisplayName = reg.DisplayName
		if reg.Username != "" {
			u := reg.Username
			gRow.entry.Username = &u
		}
		if reg.AvatarURL != "" {
			a := reg.AvatarURL
			gRow.entry.AvatarURL = &a
		}
		m.memLB[uKey] = gRow
	}
	delete(m.memLB, gKey)
	if gh := m.memHistory[gKey]; len(gh) > 0 {
		m.memHistory[uKey] = append(gh, m.memHistory[uKey]...)
		delete(m.memHistory, gKey)
	}
	return merged
}

func updateAllBoardMemGuestNames(st *state.AppState, guestID uuid.UUID, cleanName string) {
	for _, slug := range boardgame.AllSlugs {
		boardManagerForState(st, slug).updateMemBoardGuestName(guestID, cleanName)
	}
}

func claimAllBoardMemGuestToUser(st *state.AppState, guestID uuid.UUID, reg CallerIdentity) int {
	total := 0
	for _, slug := range boardgame.AllSlugs {
		total += boardManagerForState(st, slug).claimMemBoardGuestToUser(guestID, reg)
	}
	return total
}

func collectMemBoardArcadeRows(st *state.AppState) []mgmodel.ArcadeGameRow {
	var rows []mgmodel.ArcadeGameRow
	for _, slug := range boardgame.AllSlugs {
		mgr := boardManagerForState(st, slug)
		mgr.memMu.RLock()
		for _, r := range mgr.memLB {
			e := r.entry
			if e.GamesPlayed <= 0 {
				continue
			}
			rows = append(rows, mgmodel.ArcadeGameRow{
				Game:          string(slug),
				PlayerType:    e.PlayerType,
				PlayerID:      e.PlayerID,
				DisplayName:   e.DisplayName,
				Username:      derefOptString(e.Username),
				AvatarURL:     derefOptString(e.AvatarURL),
				AvatarSeed:    derefOptString(e.AvatarSeed),
				Elo:           e.EloRating,
				PeakElo:       e.PeakElo,
				Matches:       e.GamesPlayed,
				Wins:          e.Wins,
				Losses:        e.Losses,
				BestStreak:    e.BestStreak,
				TieBreakScore: e.BestScore,
				LastPlayedAt:  parseOptTimeISO(e.LastPlayedAt),
			})
		}
		mgr.memMu.RUnlock()
	}
	return rows
}
