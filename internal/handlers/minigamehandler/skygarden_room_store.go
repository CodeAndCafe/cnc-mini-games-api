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

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/skygarden"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

type skyGardenRoom struct {
	mu                    sync.RWMutex
	ID                    uuid.UUID
	Code                  string
	Name                  string
	HostActorID           string
	Status                string // "waiting" | "playing" | "finished"
	Mode                  skygarden.Mode
	MaxPlayers            int
	IsPrivate             bool
	Password              string
	IsSoloAI              bool
	BotFill               bool
	RequestedAI           int
	AIDifficulty          skygarden.AIDifficulty
	MatchDurationSec      int
	Players               []SkyGardenRoomPlayerSummaryDTO
	Game                  *skygarden.RoomGameState
	RematchRoomID         *uuid.UUID
	VerifiedResult        *verifier.VerifiedMatchResult
	MatchID               uuid.UUID
	MatchPersisted        bool
	Version               int64
	CreatedAt             time.Time
	StartedAt             time.Time
	UpdatedAt             time.Time
	FinishedAt            *time.Time
	presence              roomPresence
	disconnectedBotOrigin map[string]skygarden.PlayerType
	closed                bool
	closedReason          string
}

func (rm *skyGardenRoom) snapshotLocked(viewerActorID string) SkyGardenRoomSnapshotDTO {
	players := make([]SkyGardenRoomPlayerSummaryDTO, len(rm.Players))
	copy(players, rm.Players)

	var myActorPtr *string
	if viewerActorID != "" {
		for _, p := range players {
			if p.ID == viewerActorID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(viewerActorID)) {
				v := viewerActorID
				myActorPtr = &v
				break
			}
		}
	}

	var gameCopy *skygarden.RoomGameState
	if rm.Game != nil {
		gameCopy = rm.Game.Clone()
	}

	var rematchPtr *string
	if rm.RematchRoomID != nil && *rm.RematchRoomID != uuid.Nil {
		s := rm.RematchRoomID.String()
		rematchPtr = &s
	}
	var verifiedCopy *verifier.VerifiedMatchResult
	if rm.VerifiedResult != nil {
		vc := *rm.VerifiedResult
		verifiedCopy = &vc
	}

	return SkyGardenRoomSnapshotDTO{
		ID:             rm.ID.String(),
		RoomCode:       rm.Code,
		Name:           rm.Name,
		Status:         rm.Status,
		Mode:           rm.Mode,
		MaxPlayers:     rm.MaxPlayers,
		IsPrivate:      rm.IsPrivate,
		HasPassword:    rm.Password != "",
		IsSoloAI:       rm.IsSoloAI,
		BotFill:        rm.BotFill,
		RequestedAI:    rm.RequestedAI,
		AIDifficulty:   rm.AIDifficulty,
		HostActorID:    rm.HostActorID,
		IsHost:         viewerActorID != "" && viewerActorID == rm.HostActorID,
		MyActorID:      myActorPtr,
		Players:        players,
		GameState:      gameCopy,
		RematchRoomID:  rematchPtr,
		VerifiedResult: verifiedCopy,
		Version:        rm.Version,
		CreatedAt:      formatTimeISO(rm.CreatedAt),
		UpdatedAt:      formatTimeISO(rm.UpdatedAt),
	}
}

type memSkyGardenLBRow struct {
	entry      mgmodel.SkyGardenLeaderboardEntry
	playedMode map[string]bool
}

type memSkyGardenRecord struct {
	PlayerType string
	PlayerID   uuid.UUID
	AvatarSeed string
	Garden     *skygarden.GardenState
	UpdatedAt  time.Time
}

// SkyGardenRoomManager owns active Sky Garden rooms, garden mutation locks, and DB-less fallback storage.
type SkyGardenRoomManager struct {
	roomIndex[*skyGardenRoom]

	gardenMu      sync.Mutex
	memGardens    map[string]*memSkyGardenRecord    // key: playerType + ":" + playerID
	memNPCGardens map[string]*skygarden.GardenState // key: npc targetId

	memMu      sync.RWMutex
	memLB      map[string]*memSkyGardenLBRow
	memHistory map[string][]mgmodel.SkyGardenMatchHistoryItem
	nowFn      func() time.Time
}

func newSkyGardenRoomManager() *SkyGardenRoomManager {
	return &SkyGardenRoomManager{
		roomIndex:     newRoomIndex[*skyGardenRoom](),
		memGardens:    make(map[string]*memSkyGardenRecord),
		memNPCGardens: make(map[string]*skygarden.GardenState),
		memLB:         make(map[string]*memSkyGardenLBRow),
		memHistory:    make(map[string][]mgmodel.SkyGardenMatchHistoryItem),
		nowFn:         func() time.Time { return time.Now().UTC() },
	}
}

var (
	skyGardenStateManagers sync.Map // map[*state.AppState]*SkyGardenRoomManager
	defaultSkyGardenMgr    = newSkyGardenRoomManager()
)

func skyGardenManagerForState(st *state.AppState) *SkyGardenRoomManager {
	if st == nil {
		return defaultSkyGardenMgr
	}
	if existing, ok := skyGardenStateManagers.Load(st); ok {
		return existing.(*SkyGardenRoomManager)
	}
	fresh := newSkyGardenRoomManager()
	actual, _ := skyGardenStateManagers.LoadOrStore(st, fresh)
	return actual.(*SkyGardenRoomManager)
}

func (m *SkyGardenRoomManager) nowUTC() time.Time {
	if m.nowFn != nil {
		return m.nowFn().UTC()
	}
	return time.Now().UTC()
}

func (m *SkyGardenRoomManager) getRoom(idOrCode string) *skyGardenRoom {
	rm, _ := m.roomIndex.get(idOrCode)
	return rm
}

func (m *SkyGardenRoomManager) deleteRoom(rm *skyGardenRoom) {
	if rm == nil {
		return
	}
	m.roomIndex.delete(rm.ID, rm.Code)
}

func (m *SkyGardenRoomManager) listPublicRooms(caller *CallerIdentity) []SkyGardenRoomSnapshotDTO {
	rooms := m.roomIndex.snapshotList()
	callerID := ""
	if caller != nil {
		callerID = caller.PlayerID.String()
	}
	out := make([]SkyGardenRoomSnapshotDTO, 0, len(rooms))
	for _, rm := range rooms {
		rm.mu.RLock()
		if rm.closed {
			rm.mu.RUnlock()
			continue
		}
		include := false
		if rm.Status == "waiting" && !rm.IsPrivate && !rm.IsSoloAI {
			include = true
		} else if callerID != "" {
			for _, p := range rm.Players {
				if p.ID == callerID {
					if (p.IsBot && !rm.isDisconnectedBotTakeoverLocked(callerID)) || (rm.Status == "finished" && !p.Connected) {
						break
					}
					include = true
					break
				}
			}
		}
		if include {
			out = append(out, rm.snapshotLocked(callerID))
		}
		rm.mu.RUnlock()
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

func persistCompletedSkyGardenMatchIfNeeded(ctx context.Context, st *state.AppState, mgr *SkyGardenRoomManager, rm *skyGardenRoom) {
	if rm == nil || rm.Game == nil || rm.Game.Phase != skygarden.RoomPhaseFinished {
		return
	}
	now := mgr.nowUTC()
	if rm.FinishedAt == nil {
		rm.FinishedAt = &now
		rm.touchAllHumansLocked(now)
	}
	rm.Status = "finished"
	rm.UpdatedAt = now

	durationSec := formatDurationSecs(rm.StartedAt, *rm.FinishedAt)
	if rm.VerifiedResult == nil {
		vr := verifier.VerifySkyGardenMatch(rm.Game, durationSec, *rm.FinishedAt)
		rm.VerifiedResult = &vr
	}
	if rm.MatchPersisted {
		return
	}
	if !rm.VerifiedResult.IntegrityPassed {
		slog.Warn("SkyGarden match failed verification; skipping persistence",
			"matchId", rm.Game.MatchID, "violations", rm.VerifiedResult.Violations)
		rm.MatchPersisted = true
		return
	}

	matchID := rm.MatchID
	if matchID == uuid.Nil {
		matchID = base.GenerateUUID()
		rm.MatchID = matchID
	}
	verifiedBytes, _ := json.Marshal(rm.VerifiedResult)

	winnerType := ""
	var winnerID *uuid.UUID
	winnerName := ""
	winningScore := 0
	if len(rm.Game.FinalStandings) > 0 {
		top := rm.Game.FinalStandings[0]
		winnerType = string(top.PlayerType)
		winnerName = top.DisplayName
		winningScore = top.ProsperityScore
		if !top.IsBot {
			if uid, err := uuid.Parse(top.PlayerID); err == nil {
				winnerID = &uid
			}
		}
	}

	seatByID := make(map[string]skygarden.RoomPlayerState, len(rm.Game.Players))
	for _, p := range rm.Game.Players {
		seatByID[p.ID] = p
	}

	players := make([]mgmodel.SkyGardenMatchPlayerInput, len(rm.Game.FinalStandings))
	for i, s := range rm.Game.FinalStandings {
		var pid *uuid.UUID
		if !s.IsBot {
			if uid, err := uuid.Parse(s.PlayerID); err == nil {
				pid = &uid
			}
		}
		seat := seatByID[s.PlayerID]
		peakPot := 0
		if seat.Garden != nil {
			peakPot = seat.Garden.Stats.PeakPotLevel
		}
		players[i] = mgmodel.SkyGardenMatchPlayerInput{
			SeatIndex:        s.SeatIndex,
			PlayerType:       string(s.PlayerType),
			PlayerID:         pid,
			DisplayName:      s.DisplayName,
			Username:         seat.Username,
			AvatarURL:        seat.AvatarURL,
			AvatarSeed:       seat.AvatarSeed,
			Placement:        s.Placement,
			ProsperityScore:  s.ProsperityScore,
			FinalGold:        s.Gold,
			GardenLevel:      s.Level,
			TotalHarvests:    s.TotalHarvests,
			RareHarvests:     s.RareHarvests,
			HybridsBred:      s.HybridsBred,
			ProductsCrafted:  s.ProductsCrafted,
			AirshipsLaunched: s.AirshipsLaunched,
			PeakPotLevel:     peakPot,
			EloBefore:        s.EloBefore,
			EloAfter:         s.EloAfter,
			EloDelta:         s.EloDelta,
			IsBot:            s.IsBot,
		}
	}

	rec := mgmodel.SkyGardenMatchRecordInput{
		MatchID:            matchID,
		RoomCode:           rm.Code,
		Mode:               string(rm.Mode),
		IsSolo:             rm.IsSoloAI,
		VerifiedResultJSON: verifiedBytes,
		WinnerPlayerType:   winnerType,
		WinnerPlayerID:     winnerID,
		WinnerName:         winnerName,
		WinningScore:       winningScore,
		DurationSec:        durationSec,
		StartedAt:          rm.StartedAt,
		FinishedAt:         *rm.FinishedAt,
		Players:            players,
	}

	if st != nil && st.DB != nil {
		if persistErr := mgmodel.RecordCompletedSkyGardenMatch(ctx, st.DB, rec); persistErr != nil {
			slog.Warn("Failed to persist SkyGarden match", "matchId", rec.MatchID, "error", persistErr.Message)
			return
		}
		rm.MatchPersisted = true
		bumpGameLeaderboardVersion(ctx, st, redisclient.KeyMinigameSkyGardenLeaderboardVersion)
		return
	}
	mgr.recordMemSkyGardenMatch(rec)
	rm.MatchPersisted = true
}

func (m *SkyGardenRoomManager) lookupMemSkyGardenStats(playerType string, playerID uuid.UUID) mgmodel.SkyGardenPlayerStats {
	m.memMu.RLock()
	defer m.memMu.RUnlock()
	if row, ok := m.memLB[playerType+":"+playerID.String()]; ok {
		return mgmodel.SkyGardenPlayerStats{EloRating: row.entry.EloRating, GamesPlayed: row.entry.GamesPlayed}
	}
	return mgmodel.SkyGardenPlayerStats{EloRating: skygarden.DefaultELO}
}

func (m *SkyGardenRoomManager) recordMemSkyGardenMatch(rec mgmodel.SkyGardenMatchRecordInput) {
	m.memMu.Lock()
	defer m.memMu.Unlock()

	finISO := formatTimeISO(rec.FinishedAt)
	for _, pl := range rec.Players {
		if pl.IsBot || (pl.PlayerType != "user" && pl.PlayerType != "guest") || pl.PlayerID == nil || *pl.PlayerID == uuid.Nil {
			continue
		}
		key := pl.PlayerType + ":" + pl.PlayerID.String()
		row, ok := m.memLB[key]
		if !ok {
			row = &memSkyGardenLBRow{
				entry: mgmodel.SkyGardenLeaderboardEntry{
					PlayerType:  pl.PlayerType,
					PlayerID:    pl.PlayerID.String(),
					DisplayName: pl.DisplayName,
					EloRating:   skygarden.DefaultELO,
					PeakElo:     skygarden.DefaultELO,
				},
				playedMode: map[string]bool{},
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
		nextElo := e.EloRating + pl.EloDelta
		if nextElo < skygarden.MinELO {
			nextElo = skygarden.MinELO
		}
		e.EloRating = nextElo
		if e.EloRating > e.PeakElo {
			e.PeakElo = e.EloRating
		}
		e.GamesPlayed++
		if pl.Placement == 1 {
			e.Wins++
			e.CurrentStreak++
			if e.CurrentStreak > e.BestStreak {
				e.BestStreak = e.CurrentStreak
			}
			if rec.Mode == "harvest_festival" {
				e.FestivalWins++
			} else if rec.Mode == "coop_beanstalk" {
				e.CoopClears++
			}
		} else {
			e.Losses++
			e.CurrentStreak = 0
		}
		if rec.Mode == "zen_garden" {
			e.ZenSessions++
		}
		if pl.ProsperityScore > e.BestProsperity {
			e.BestProsperity = pl.ProsperityScore
		}
		e.TotalHarvests += int64(pl.TotalHarvests)
		e.RareHarvests += pl.RareHarvests
		if pl.HybridsBred > e.HybridsBred {
			e.HybridsBred = pl.HybridsBred
		}
		e.ProductsCrafted += pl.ProductsCrafted
		e.AirshipsLaunched += pl.AirshipsLaunched
		if pl.PeakPotLevel > e.PeakPotLevel {
			e.PeakPotLevel = pl.PeakPotLevel
		}
		e.WinRate = math.Round(float64(e.Wins)*1000.0/float64(e.GamesPlayed)) / 10.0
		e.RankTier = mgmodel.ComputeRankTier(e.EloRating)
		ts := finISO
		e.LastPlayedAt = &ts
		row.playedMode[rec.Mode] = true

		histItem := mgmodel.SkyGardenMatchHistoryItem{
			ID:               rec.MatchID.String(),
			MatchID:          rec.MatchID.String(),
			RoomCode:         rec.RoomCode,
			Mode:             rec.Mode,
			IsSolo:           rec.IsSolo,
			WinnerName:       rec.WinnerName,
			WinnerPlayerType: rec.WinnerPlayerType,
			WinningScore:     rec.WinningScore,
			Won:              pl.Placement == 1,
			DurationSec:      rec.DurationSec,
			SeatIndex:        pl.SeatIndex,
			Placement:        pl.Placement,
			ProsperityScore:  pl.ProsperityScore,
			FinalGold:        pl.FinalGold,
			GardenLevel:      pl.GardenLevel,
			TotalHarvests:    pl.TotalHarvests,
			RareHarvests:     pl.RareHarvests,
			HybridsBred:      pl.HybridsBred,
			ProductsCrafted:  pl.ProductsCrafted,
			AirshipsLaunched: pl.AirshipsLaunched,
			PeakPotLevel:     pl.PeakPotLevel,
			EloBefore:        pl.EloBefore,
			EloAfter:         pl.EloAfter,
			EloDelta:         pl.EloDelta,
			FinishedAt:       finISO,
		}
		m.memHistory[key] = append([]mgmodel.SkyGardenMatchHistoryItem{histItem}, m.memHistory[key]...)
	}
}

func (m *SkyGardenRoomManager) queryMemSkyGardenLeaderboard(raw mgmodel.SkyGardenLeaderboardQuery, ident *CallerIdentity) mgmodel.SkyGardenLeaderboardResponse {
	params := raw.Normalize()
	m.memMu.RLock()
	defer m.memMu.RUnlock()

	all := make([]mgmodel.SkyGardenLeaderboardEntry, 0, len(m.memLB))
	for _, row := range m.memLB {
		e := row.entry
		if e.GamesPlayed <= 0 {
			continue
		}
		if params.Filter == "member" && e.PlayerType != "user" {
			continue
		}
		if params.Filter == "guest" && e.PlayerType != "guest" {
			continue
		}
		if params.Mode != "all" && !row.playedMode[params.Mode] {
			continue
		}
		all = append(all, e)
	}

	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		switch params.Sort {
		case "wins":
			if a.Wins != b.Wins {
				return a.Wins > b.Wins
			}
		case "best_prosperity":
			if a.BestProsperity != b.BestProsperity {
				return a.BestProsperity > b.BestProsperity
			}
		case "total_harvests":
			if a.TotalHarvests != b.TotalHarvests {
				return a.TotalHarvests > b.TotalHarvests
			}
		case "airships_launched":
			if a.AirshipsLaunched != b.AirshipsLaunched {
				return a.AirshipsLaunched > b.AirshipsLaunched
			}
		case "hybrids_bred":
			if a.HybridsBred != b.HybridsBred {
				return a.HybridsBred > b.HybridsBred
			}
		case "best_streak":
			if a.BestStreak != b.BestStreak {
				return a.BestStreak > b.BestStreak
			}
		}
		if a.EloRating != b.EloRating {
			return a.EloRating > b.EloRating
		}
		if a.BestProsperity != b.BestProsperity {
			return a.BestProsperity > b.BestProsperity
		}
		return a.PlayerID < b.PlayerID
	})

	var myEntry *mgmodel.SkyGardenLeaderboardEntry
	for i := range all {
		all[i].Rank = i + 1
		if ident != nil && all[i].PlayerType == ident.PlayerType && all[i].PlayerID == ident.PlayerID.String() {
			cp := all[i]
			myEntry = &cp
		}
	}

	filtered := all
	if params.Search != "" {
		needle := strings.ToLower(params.Search)
		filtered = make([]mgmodel.SkyGardenLeaderboardEntry, 0, len(all))
		for _, e := range all {
			if strings.Contains(strings.ToLower(e.DisplayName), needle) ||
				(e.Username != nil && strings.Contains(strings.ToLower(*e.Username), needle)) {
				filtered = append(filtered, e)
			}
		}
	}

	total := len(filtered)
	start := params.Offset
	if start > total {
		start = total
	}
	end := start + params.Limit
	if end > total {
		end = total
	}
	return mgmodel.SkyGardenLeaderboardResponse{
		Entries: filtered[start:end],
		MyEntry: myEntry,
		Total:   total,
		Limit:   params.Limit,
		Offset:  params.Offset,
		Filter:  params.Filter,
		Mode:    params.Mode,
		Sort:    params.Sort,
		Search:  params.Search,
	}
}

func (m *SkyGardenRoomManager) updateMemSkyGardenGuestName(guestID uuid.UUID, cleanName string) {
	key := "guest:" + guestID.String()
	m.memMu.Lock()
	if row, ok := m.memLB[key]; ok {
		row.entry.DisplayName = cleanName
	}
	m.memMu.Unlock()

	m.gardenMu.Lock()
	if rec, ok := m.memGardens[key]; ok && rec.Garden != nil {
		rec.Garden.OwnerName = cleanName
	}
	m.gardenMu.Unlock()
}

func (m *SkyGardenRoomManager) claimMemSkyGardenGuestToUser(guestID uuid.UUID, reg CallerIdentity) int {
	gKey := "guest:" + guestID.String()
	uKey := "user:" + reg.PlayerID.String()

	// Transfer persistent garden in memory.
	m.gardenMu.Lock()
	if gRec, ok := m.memGardens[gKey]; ok && gRec != nil && gRec.Garden != nil {
		uRec := m.memGardens[uKey]
		if uRec == nil || uRec.Garden == nil || gRec.Garden.ProsperityScore > uRec.Garden.ProsperityScore {
			gRec.PlayerType = "user"
			gRec.PlayerID = reg.PlayerID
			gRec.Garden.OwnerID = reg.PlayerID.String()
			gRec.Garden.OwnerName = reg.DisplayName
			m.memGardens[uKey] = gRec
		}
		delete(m.memGardens, gKey)
	}
	m.gardenMu.Unlock()

	m.memMu.Lock()
	defer m.memMu.Unlock()
	gRow, ok := m.memLB[gKey]
	if !ok {
		return 0
	}
	merged := gRow.entry.GamesPlayed
	if uRow, exists := m.memLB[uKey]; exists {
		ue, ge := &uRow.entry, &gRow.entry
		ue.EloRating = weightedMergeELO(ue.EloRating, ue.GamesPlayed, ge.EloRating, ge.GamesPlayed, skygarden.MinELO)
		if ge.PeakElo > ue.PeakElo {
			ue.PeakElo = ge.PeakElo
		}
		ue.GamesPlayed += ge.GamesPlayed
		ue.Wins += ge.Wins
		ue.Losses += ge.Losses
		if ge.BestStreak > ue.BestStreak {
			ue.BestStreak = ge.BestStreak
		}
		if ge.BestProsperity > ue.BestProsperity {
			ue.BestProsperity = ge.BestProsperity
		}
		ue.TotalHarvests += ge.TotalHarvests
		ue.RareHarvests += ge.RareHarvests
		if ge.HybridsBred > ue.HybridsBred {
			ue.HybridsBred = ge.HybridsBred
		}
		ue.ProductsCrafted += ge.ProductsCrafted
		ue.AirshipsLaunched += ge.AirshipsLaunched
		if ge.PeakPotLevel > ue.PeakPotLevel {
			ue.PeakPotLevel = ge.PeakPotLevel
		}
		ue.ZenSessions += ge.ZenSessions
		ue.FestivalWins += ge.FestivalWins
		ue.CoopClears += ge.CoopClears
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
