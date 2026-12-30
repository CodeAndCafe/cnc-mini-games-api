package minigamehandler

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

const (
	bomberTickInterval  = 83 * time.Millisecond // ~12 Hz simulation tick
	bomberRunTTL        = 2 * time.Hour
	maxActiveBomberRuns = 4096
)

var bomberBotNames = []string{
	"Bomber Ninja Bot",
	"Pháo Thủ Cyber",
	"Chuyên Gia Mìn AI",
	"Quỷ Đá Bom Pro",
}

type bomberRoom struct {
	mu                    sync.RWMutex
	ID                    uuid.UUID
	Code                  string
	Name                  string
	HostActorID           string
	Status                string // "waiting" | "playing" | "finished"
	Mode                  bomber.GameMode
	MapID                 bomber.MapID
	MaxPlayers            int
	IsPrivate             bool
	Password              string
	IsSoloAI              bool
	RequestedAI           int
	AIDifficulty          bomber.AIDifficulty
	Players               []BomberRoomPlayerSummaryDTO
	Game                  *bomber.GameState
	LastEmote             *bomber.EmoteEvent
	EmoteSeq              int64
	RematchRoomID         *uuid.UUID
	VerifiedResult        *verifier.VerifiedMatchResult
	Version               int64
	MatchPersisted        bool
	presence              roomPresence
	disconnectedBotOrigin map[string]bomber.PlayerType
	closed                bool
	closedReason          string
	tickCancel            context.CancelFunc
	CreatedAt             time.Time
	StartedAt             time.Time
	UpdatedAt             time.Time
	FinishedAt            *time.Time
}

func (rm *bomberRoom) SnapshotForViewer(viewerActorID string) BomberRoomSnapshotDTO {
	rm.mu.RLock()
	defer rm.mu.RUnlock()
	return rm.snapshotLocked(viewerActorID)
}

func (rm *bomberRoom) snapshotLocked(viewerActorID string) BomberRoomSnapshotDTO {
	players := make([]BomberRoomPlayerSummaryDTO, len(rm.Players))
	copy(players, rm.Players)

	var myID *string
	if viewerActorID != "" {
		for _, p := range rm.Players {
			if p.ID == viewerActorID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(viewerActorID)) {
				cp := viewerActorID
				myID = &cp
				break
			}
		}
	}

	var gs *bomber.ProjectedGameState
	if rm.Game != nil {
		gs = rm.Game.ProjectForViewer(viewerActorID)
	}

	var lastEmote *bomber.EmoteEvent
	if rm.LastEmote != nil {
		cp := *rm.LastEmote
		lastEmote = &cp
	} else if gs != nil && gs.LastEmote != nil {
		cp := *gs.LastEmote
		lastEmote = &cp
	}

	var rematchID *string
	if rm.RematchRoomID != nil && *rm.RematchRoomID != uuid.Nil {
		s := rm.RematchRoomID.String()
		rematchID = &s
	}
	var verifiedCopy *verifier.VerifiedMatchResult
	if rm.VerifiedResult != nil {
		cp := *rm.VerifiedResult
		verifiedCopy = &cp
	}

	return BomberRoomSnapshotDTO{
		ID:             rm.ID.String(),
		RoomCode:       rm.Code,
		Name:           rm.Name,
		Status:         rm.Status,
		Mode:           rm.Mode,
		MapID:          rm.MapID,
		MaxPlayers:     rm.MaxPlayers,
		IsPrivate:      rm.IsPrivate,
		HasPassword:    rm.Password != "",
		IsSoloAI:       rm.IsSoloAI,
		RequestedAI:    rm.RequestedAI,
		AIDifficulty:   rm.AIDifficulty,
		HostActorID:    rm.HostActorID,
		IsHost:         viewerActorID != "" && rm.HostActorID == viewerActorID,
		MyActorID:      myID,
		Players:        players,
		GameState:      gs,
		LastEmote:      lastEmote,
		RematchRoomID:  rematchID,
		VerifiedResult: verifiedCopy,
		Version:        rm.Version,
		CreatedAt:      formatTimeISO(rm.CreatedAt),
		UpdatedAt:      formatTimeISO(rm.UpdatedAt),
	}
}

type bomberRunSession struct {
	RunID       uuid.UUID
	MatchID     uuid.UUID
	Seed        int64
	Mode        bomber.GameMode
	Stage       int
	CharacterID bomber.CharacterID
	Difficulty  bomber.AIDifficulty
	PlayerType  string
	PlayerID    uuid.UUID
	DisplayName string
	Username    string
	AvatarURL   string
	AvatarSeed  string
	StartedAt   time.Time
	ExpiresAt   time.Time
	Consumed    bool
}

type memBomberLBRow struct {
	entry mgmodel.BomberLeaderboardEntry
}

// BomberRoomManager coordinates active Bomber rooms, single-use solo run tokens,
// and in-memory fallback persistence when st.DB is nil (unit tests).
type BomberRoomManager struct {
	roomIndex[*bomberRoom]

	runsMu sync.Mutex
	runs   map[uuid.UUID]*bomberRunSession

	memMu      sync.RWMutex
	memLB      map[string]*memBomberLBRow
	memHistory map[string][]mgmodel.BomberMatchHistoryItem

	nowFn func() time.Time
}

func newBomberRoomManager() *BomberRoomManager {
	return &BomberRoomManager{
		roomIndex:  newRoomIndex[*bomberRoom](),
		runs:       make(map[uuid.UUID]*bomberRunSession),
		memLB:      make(map[string]*memBomberLBRow),
		memHistory: make(map[string][]mgmodel.BomberMatchHistoryItem),
		nowFn:      time.Now,
	}
}

var bomberManagersByState sync.Map // map[*state.AppState]*BomberRoomManager

func bomberManagerForState(st *state.AppState) *BomberRoomManager {
	if val, ok := bomberManagersByState.Load(st); ok {
		return val.(*BomberRoomManager)
	}
	fresh := newBomberRoomManager()
	actual, _ := bomberManagersByState.LoadOrStore(st, fresh)
	return actual.(*BomberRoomManager)
}

func (m *BomberRoomManager) nowUTC() time.Time {
	if m != nil && m.nowFn != nil {
		return m.nowFn().UTC()
	}
	return time.Now().UTC()
}

func (m *BomberRoomManager) getRoom(idOrCode string) *bomberRoom {
	rm, _ := m.roomIndex.get(idOrCode)
	return rm
}

func (m *BomberRoomManager) deleteRoom(rm *bomberRoom) {
	if rm == nil {
		return
	}
	m.roomIndex.delete(rm.ID, rm.Code)
}

func (m *BomberRoomManager) listPublicRooms(viewer *CallerIdentity) []BomberRoomSnapshotDTO {
	viewerID := ""
	if viewer != nil {
		viewerID = viewer.PlayerID.String()
	}
	rooms := m.roomIndex.snapshotList()
	out := make([]BomberRoomSnapshotDTO, 0, len(rooms))
	for _, rm := range rooms {
		rm.mu.RLock()
		if rm.closed {
			rm.mu.RUnlock()
			continue
		}
		include := false
		if rm.Status == "waiting" && !rm.IsPrivate && !rm.IsSoloAI && rm.Mode != bomber.ModeAIBattle {
			include = true
		} else if viewerID != "" {
			for _, p := range rm.Players {
				if p.ID == viewerID {
					if (p.IsBot && !rm.isDisconnectedBotTakeoverLocked(viewerID)) || (rm.Status == "finished" && !p.Connected) {
						break
					}
					include = true
					break
				}
			}
		}
		if include {
			out = append(out, rm.snapshotLocked(viewerID))
		}
		rm.mu.RUnlock()
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

// startBomberTickLoop runs a 12 Hz simulation goroutine for a playing Bomber room.
// It publishes SSE wakeups ONLY when visible state changes, and terminates cleanly on
// closeLocked(), match end, or st.Realtime.ShutdownChan().
func startBomberTickLoop(st *state.AppState, mgr *BomberRoomManager, rm *bomberRoom) {
	if rm.tickCancel != nil {
		rm.tickCancel()
		rm.tickCancel = nil
	}
	tickCtx, cancel := context.WithCancel(context.Background())
	rm.tickCancel = cancel

	var shutdownCh <-chan struct{}
	if st != nil && st.Realtime != nil {
		shutdownCh = st.Realtime.ShutdownChan()
	}

	go func() {
		ticker := time.NewTicker(bomberTickInterval)
		defer ticker.Stop()
		defer cancel()

		for {
			select {
			case <-tickCtx.Done():
				return
			case <-shutdownCh:
				return
			case <-ticker.C:
				rm.mu.Lock()
				if rm.closed || rm.Status != "playing" || rm.Game == nil {
					rm.mu.Unlock()
					return
				}
				changed := false
				if rm.Game.Tick%3 == 0 {
					if bomber.StepAllBots(rm.Game) {
						changed = true
					}
				}
				if rm.Game.StepTick() {
					changed = true
				}
				finished := rm.Game.Phase == bomber.PhaseMatchOver
				if finished {
					persistCompletedBomberMatchIfNeeded(context.Background(), st, mgr, rm)
				}
				var ver int64
				if changed || finished {
					rm.Version++
					rm.UpdatedAt = time.Now().UTC()
					ver = rm.Version
				}
				roomID := rm.ID
				rm.mu.Unlock()

				if finished {
					publishMinigameWakeup(st, roomID, ver, "state_update", "")
					return
				}
				if changed {
					publishMinigameWakeupQuiet(st, roomID, ver, "state_update", "")
				}
			}
		}
	}()
}

// persistCompletedBomberMatchIfNeeded transitions a finished Bomber room once and writes
// verified results + leaderboard updates atomically to PostgreSQL or in-memory fallback.
// Caller must hold rm.mu.Lock().
func persistCompletedBomberMatchIfNeeded(ctx context.Context, st *state.AppState, mgr *BomberRoomManager, rm *bomberRoom) {
	if rm == nil || rm.Game == nil || rm.Game.Phase != bomber.PhaseMatchOver {
		return
	}
	now := time.Now().UTC()
	rm.Status = "finished"
	if rm.FinishedAt == nil {
		t := now
		rm.FinishedAt = &t
	}
	if rm.tickCancel != nil {
		rm.tickCancel()
		rm.tickCancel = nil
	}
	if rm.MatchPersisted {
		return
	}
	rm.MatchPersisted = true

	if len(rm.Game.FinalStandings) == 0 {
		rm.Game.FinalStandings = bomber.ComputeFinalStandings(rm.Game)
	}
	dur := formatBomberDurationSecs(rm.StartedAt, now)
	verified := verifier.VerifyBomberMatch(rm.Game, dur, now)
	rm.VerifiedResult = &verified
	verifiedJSON, _ := json.Marshal(verified)

	matchUUID, err := uuid.Parse(rm.Game.MatchID)
	if err != nil || matchUUID == uuid.Nil {
		matchUUID = base.GenerateUUID()
	}

	summaryByID := make(map[string]BomberRoomPlayerSummaryDTO, len(rm.Players))
	for _, p := range rm.Players {
		summaryByID[p.ID] = p
	}

	playersIn := make([]mgmodel.BomberMatchPlayerInput, 0, len(rm.Game.FinalStandings))
	winnerType := ""
	var winnerID *uuid.UUID
	winnerName := ""

	for _, s := range rm.Game.FinalStandings {
		var pidPtr *uuid.UUID
		if !s.IsBot && (s.PlayerType == bomber.PlayerTypeUser || s.PlayerType == bomber.PlayerTypeGuest) {
			if parsed, pErr := uuid.Parse(s.PlayerID); pErr == nil && parsed != uuid.Nil {
				cp := parsed
				pidPtr = &cp
			}
		}
		summary := summaryByID[s.PlayerID]
		username := ""
		if summary.Username != nil {
			username = *summary.Username
		}
		avatarURL := ""
		if summary.AvatarURL != nil {
			avatarURL = *summary.AvatarURL
		}
		avatarSeed := ""
		if summary.AvatarSeed != nil {
			avatarSeed = *summary.AvatarSeed
		}
		if !rm.Game.IsDraw && s.PlayerID == rm.Game.WinnerID {
			winnerType = string(s.PlayerType)
			winnerID = pidPtr
			winnerName = s.DisplayName
		}
		playersIn = append(playersIn, mgmodel.BomberMatchPlayerInput{
			SeatIndex:         s.SeatIndex,
			PlayerType:        string(s.PlayerType),
			PlayerID:          pidPtr,
			DisplayName:       s.DisplayName,
			Username:          username,
			AvatarURL:         avatarURL,
			AvatarSeed:        avatarSeed,
			CharacterID:       string(s.CharacterID),
			Placement:         s.Placement,
			Score:             s.Score,
			Kills:             s.Kills,
			CratesBroken:      s.CratesBroken,
			PowerupsCollected: s.PowerupsCollected,
			EloBefore:         s.EloBefore,
			EloAfter:          s.EloAfter,
			EloDelta:          s.EloDelta,
			IsBot:             s.IsBot,
		})
	}

	rec := mgmodel.BomberMatchRecordInput{
		MatchID:            matchUUID,
		RoomCode:           rm.Code,
		Mode:               string(rm.Mode),
		MapID:              string(rm.MapID),
		StageReached:       1,
		VerifiedResultJSON: verifiedJSON,
		WinnerPlayerType:   winnerType,
		WinnerPlayerID:     winnerID,
		WinnerName:         winnerName,
		DurationSec:        dur,
		StartedAt:          rm.StartedAt,
		FinishedAt:         now,
		Players:            playersIn,
	}

	if st != nil && st.DB != nil {
		if recErr := mgmodel.RecordCompletedBomberMatch(ctx, st.DB, rec); recErr != nil {
			slog.Warn("Failed to persist completed Bomber match", "matchId", rec.MatchID, "error", recErr.Message)
		} else {
			bumpGameLeaderboardVersion(ctx, st, redisclient.KeyMinigameBomberLeaderboardVersion)
		}
	} else {
		mgr.recordMemBomberMatch(rec)
	}
}

func (m *BomberRoomManager) lookupMemBomberStats(playerType string, playerID uuid.UUID) mgmodel.BomberPlayerStats {
	key := playerType + ":" + playerID.String()
	m.memMu.RLock()
	row := m.memLB[key]
	m.memMu.RUnlock()
	if row == nil {
		return mgmodel.BomberPlayerStats{EloRating: bomber.DefaultELO}
	}
	return mgmodel.BomberPlayerStats{
		EloRating:     row.entry.EloRating,
		MatchesPlayed: row.entry.MatchesPlayed,
	}
}

func (m *BomberRoomManager) recordMemBomberMatch(rec mgmodel.BomberMatchRecordInput) {
	m.memMu.Lock()
	defer m.memMu.Unlock()

	finISO := formatTimeISO(rec.FinishedAt)
	for _, pl := range rec.Players {
		if pl.IsBot || (pl.PlayerType != "user" && pl.PlayerType != "guest") || pl.PlayerID == nil || *pl.PlayerID == uuid.Nil {
			continue
		}
		key := pl.PlayerType + ":" + pl.PlayerID.String()
		row, exists := m.memLB[key]
		if !exists {
			row = &memBomberLBRow{
				entry: mgmodel.BomberLeaderboardEntry{
					PlayerType:  pl.PlayerType,
					PlayerID:    pl.PlayerID.String(),
					DisplayName: pl.DisplayName,
					EloRating:   bomber.DefaultELO,
					PeakElo:     bomber.DefaultELO,
				},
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
		e.EloRating += pl.EloDelta
		if e.EloRating < bomber.MinELO {
			e.EloRating = bomber.MinELO
		}
		if e.EloRating > e.PeakElo {
			e.PeakElo = e.EloRating
		}
		e.MatchesPlayed++
		if pl.Placement == 1 {
			e.Wins++
			e.CurrentStreak++
			if e.CurrentStreak > e.BestStreak {
				e.BestStreak = e.CurrentStreak
			}
			if rec.Mode == "campaign" && pl.StageCleared > 0 {
				e.CampaignClears++
			}
		} else {
			e.Losses++
			e.CurrentStreak = 0
		}
		if rec.Mode == "campaign" && pl.StageCleared > e.CampaignBestStage {
			e.CampaignBestStage = pl.StageCleared
		}
		if rec.Mode == "survival" && pl.Score > e.SurvivalBestScore {
			e.SurvivalBestScore = pl.Score
		}
		if pl.Score > e.BestScore {
			e.BestScore = pl.Score
		}
		e.TotalKills += pl.Kills + pl.MonstersKilled
		if pl.BossKilled {
			e.BossKills++
		}
		if pl.EasterEggsFound > e.EasterEggsTotal {
			e.EasterEggsTotal = pl.EasterEggsFound
			if e.EasterEggsTotal > 12 {
				e.EasterEggsTotal = 12
			}
		}
		fin := finISO
		e.LastPlayedAt = &fin
		if e.MatchesPlayed > 0 {
			e.WinRate = float64(e.Wins*1000/e.MatchesPlayed) / 10.0
		}

		item := mgmodel.BomberMatchHistoryItem{
			ID:                rec.MatchID.String(),
			MatchID:           rec.MatchID.String(),
			RoomCode:          rec.RoomCode,
			Mode:              rec.Mode,
			MapID:             rec.MapID,
			StageReached:      rec.StageReached,
			WinnerName:        rec.WinnerName,
			WinnerPlayerType:  rec.WinnerPlayerType,
			Won:               pl.Placement == 1,
			DurationSec:       rec.DurationSec,
			SeatIndex:         pl.SeatIndex,
			CharacterID:       pl.CharacterID,
			Placement:         pl.Placement,
			Score:             pl.Score,
			Kills:             pl.Kills,
			MonstersKilled:    pl.MonstersKilled,
			CratesBroken:      pl.CratesBroken,
			PowerupsCollected: pl.PowerupsCollected,
			StageCleared:      pl.StageCleared,
			BossKilled:        pl.BossKilled,
			EasterEggsFound:   pl.EasterEggsFound,
			EloBefore:         pl.EloBefore,
			EloAfter:          pl.EloAfter,
			EloDelta:          pl.EloDelta,
			FinishedAt:        finISO,
		}
		m.memHistory[key] = append([]mgmodel.BomberMatchHistoryItem{item}, m.memHistory[key]...)
	}
}

func (m *BomberRoomManager) queryMemBomberLeaderboard(params mgmodel.BomberLeaderboardQuery, viewer *CallerIdentity) mgmodel.BomberLeaderboardResponse {
	p := params.Normalize()
	m.memMu.RLock()
	allEligible := make([]mgmodel.BomberLeaderboardEntry, 0, len(m.memLB))
	for key, r := range m.memLB {
		e := r.entry
		e.RankTier = mgmodel.ComputeRankTier(e.EloRating)
		if e.MatchesPlayed <= 0 {
			continue
		}
		if p.Filter == "member" && e.PlayerType != "user" {
			continue
		}
		if p.Filter == "guest" && e.PlayerType != "guest" {
			continue
		}
		switch p.Mode {
		case "campaign":
			if e.CampaignBestStage <= 0 && e.CampaignClears <= 0 {
				continue
			}
		case "survival":
			if e.SurvivalBestScore <= 0 {
				continue
			}
		case "ai_battle", "online_pvp":
			hasMode := false
			for _, h := range m.memHistory[key] {
				if h.Mode == p.Mode || (p.Mode == "online_pvp" && h.Mode == "online_mixed") {
					hasMode = true
					break
				}
			}
			if !hasMode {
				continue
			}
		}
		allEligible = append(allEligible, e)
	}
	m.memMu.RUnlock()

	sort.Slice(allEligible, func(i, j int) bool {
		a, b := allEligible[i], allEligible[j]
		switch p.Sort {
		case "wins":
			if a.Wins != b.Wins {
				return a.Wins > b.Wins
			}
		case "best_score":
			if a.BestScore != b.BestScore {
				return a.BestScore > b.BestScore
			}
		case "campaign_best_stage":
			if a.CampaignBestStage != b.CampaignBestStage {
				return a.CampaignBestStage > b.CampaignBestStage
			}
			if a.BestScore != b.BestScore {
				return a.BestScore > b.BestScore
			}
			if a.EloRating != b.EloRating {
				return a.EloRating > b.EloRating
			}
			return a.PlayerID < b.PlayerID
		case "survival_best_score":
			if a.SurvivalBestScore != b.SurvivalBestScore {
				return a.SurvivalBestScore > b.SurvivalBestScore
			}
		case "total_kills":
			if a.TotalKills != b.TotalKills {
				return a.TotalKills > b.TotalKills
			}
		case "boss_kills":
			if a.BossKills != b.BossKills {
				return a.BossKills > b.BossKills
			}
		case "easter_eggs_total":
			if a.EasterEggsTotal != b.EasterEggsTotal {
				return a.EasterEggsTotal > b.EasterEggsTotal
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

	var myEntry *mgmodel.BomberLeaderboardEntry
	searchLower := strings.ToLower(p.Search)
	rows := make([]mgmodel.BomberLeaderboardEntry, 0, len(allEligible))
	for i := range allEligible {
		allEligible[i].Rank = i + 1
		if viewer != nil && allEligible[i].PlayerType == viewer.PlayerType && allEligible[i].PlayerID == viewer.PlayerID.String() {
			cp := allEligible[i]
			myEntry = &cp
		}
		if searchLower != "" {
			matchName := strings.Contains(strings.ToLower(allEligible[i].DisplayName), searchLower)
			matchUser := allEligible[i].Username != nil && strings.Contains(strings.ToLower(*allEligible[i].Username), searchLower)
			if !matchName && !matchUser {
				continue
			}
		}
		rows = append(rows, allEligible[i])
	}

	pageSlice, total := paginateSlice(rows, p.Limit, p.Offset)
	return mgmodel.BomberLeaderboardResponse{
		Entries: pageSlice,
		MyEntry: myEntry,
		Total:   total,
		Limit:   p.Limit,
		Offset:  p.Offset,
		Filter:  p.Filter,
		Mode:    p.Mode,
		Sort:    p.Sort,
		Search:  p.Search,
	}
}

func (m *BomberRoomManager) updateMemBomberGuestName(guestID uuid.UUID, cleanName string) {
	key := "guest:" + guestID.String()
	m.memMu.Lock()
	if row, ok := m.memLB[key]; ok {
		row.entry.DisplayName = cleanName
	}
	m.memMu.Unlock()
}

func (m *BomberRoomManager) claimMemBomberGuestToUser(guestID uuid.UUID, reg CallerIdentity) int {
	guestKey := "guest:" + guestID.String()
	userKey := "user:" + reg.PlayerID.String()
	m.memMu.Lock()
	defer m.memMu.Unlock()

	gHist := m.memHistory[guestKey]
	merged := len(gHist)
	if len(gHist) > 0 {
		m.memHistory[userKey] = append(gHist, m.memHistory[userKey]...)
		delete(m.memHistory, guestKey)
	}

	gRow, ok := m.memLB[guestKey]
	if !ok {
		return merged
	}
	if merged < gRow.entry.MatchesPlayed {
		merged = gRow.entry.MatchesPlayed
	}
	delete(m.memLB, guestKey)

	uRow, exists := m.memLB[userKey]
	if !exists {
		cp := gRow.entry
		cp.PlayerType = "user"
		cp.PlayerID = reg.PlayerID.String()
		cp.DisplayName = reg.DisplayName
		if reg.Username != "" {
			u := reg.Username
			cp.Username = &u
		}
		if reg.AvatarURL != "" {
			a := reg.AvatarURL
			cp.AvatarURL = &a
		}
		m.memLB[userKey] = &memBomberLBRow{entry: cp}
		return merged
	}
	u := &uRow.entry
	g := gRow.entry
	u.EloRating = weightedMergeELO(u.EloRating, u.MatchesPlayed, g.EloRating, g.MatchesPlayed, bomber.MinELO)
	if g.PeakElo > u.PeakElo {
		u.PeakElo = g.PeakElo
	}
	if u.EloRating > u.PeakElo {
		u.PeakElo = u.EloRating
	}
	u.MatchesPlayed += g.MatchesPlayed
	u.Wins += g.Wins
	u.Losses += g.Losses
	if g.CampaignBestStage > u.CampaignBestStage {
		u.CampaignBestStage = g.CampaignBestStage
	}
	u.CampaignClears += g.CampaignClears
	if g.SurvivalBestScore > u.SurvivalBestScore {
		u.SurvivalBestScore = g.SurvivalBestScore
	}
	if g.BestScore > u.BestScore {
		u.BestScore = g.BestScore
	}
	u.TotalKills += g.TotalKills
	u.BossKills += g.BossKills
	if g.EasterEggsTotal > u.EasterEggsTotal {
		u.EasterEggsTotal = g.EasterEggsTotal
	}
	if g.BestStreak > u.BestStreak {
		u.BestStreak = g.BestStreak
	}
	if u.MatchesPlayed > 0 {
		u.WinRate = float64(u.Wins*1000/u.MatchesPlayed) / 10.0
	}
	return merged
}
