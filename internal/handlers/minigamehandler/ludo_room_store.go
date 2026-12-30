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

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

var ludoBotNames = []string{
	"Kỵ Sĩ Đỏ AI",
	"Chiến Mã Vàng AI",
	"Ngựa Thần Lục AI",
	"Tuấn Mã Xanh AI",
}

type ludoRoom struct {
	mu                    sync.RWMutex
	ID                    uuid.UUID
	Code                  string
	Name                  string
	HostActorID           string
	Status                string // "waiting" | "playing" | "finished"
	Mode                  ludo.Mode
	BoardTheme            ludo.BoardTheme
	MaxPlayers            int
	IsPrivate             bool
	Password              string
	IsSoloAI              bool
	RequestedAI           int
	AIDifficulty          ludo.AIDifficulty
	Players               []LudoRoomPlayerSummaryDTO
	Game                  *ludo.GameState
	LastEmote             *ludo.EmoteEvent
	EmoteSeq              int64
	RematchRoomID         *uuid.UUID
	VerifiedResult        *verifier.VerifiedMatchResult
	Version               int64
	MatchPersisted        bool
	presence              roomPresence
	disconnectedBotOrigin map[string]ludo.PlayerType
	closed                bool
	closedReason          string
	CreatedAt             time.Time
	StartedAt             time.Time
	UpdatedAt             time.Time
	FinishedAt            *time.Time
}

func (rm *ludoRoom) SnapshotForViewer(viewerActorID string) LudoRoomSnapshotDTO {
	rm.mu.RLock()
	defer rm.mu.RUnlock()
	return rm.snapshotLocked(viewerActorID)
}

func (rm *ludoRoom) snapshotLocked(viewerActorID string) LudoRoomSnapshotDTO {
	players := make([]LudoRoomPlayerSummaryDTO, len(rm.Players))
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

	var gs *ludo.ProjectedGameState
	if rm.Game != nil {
		gs = rm.Game.ProjectForViewer(viewerActorID)
	}

	var lastEmote *ludo.EmoteEvent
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

	return LudoRoomSnapshotDTO{
		ID:             rm.ID.String(),
		RoomCode:       rm.Code,
		Name:           rm.Name,
		Status:         rm.Status,
		Mode:           rm.Mode,
		BoardTheme:     rm.BoardTheme,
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

type memLudoLBRow struct {
	entry mgmodel.LudoLeaderboardEntry
}

// LudoRoomManager coordinates active Co Ca Ngua rooms and provides in-memory
// fallback persistence when st.DB is nil (unit tests).
type LudoRoomManager struct {
	roomIndex[*ludoRoom]

	memMu      sync.RWMutex
	memLB      map[string]*memLudoLBRow
	memHistory map[string][]mgmodel.LudoMatchHistoryItem
}

func newLudoRoomManager() *LudoRoomManager {
	return &LudoRoomManager{
		roomIndex:  newRoomIndex[*ludoRoom](),
		memLB:      make(map[string]*memLudoLBRow),
		memHistory: make(map[string][]mgmodel.LudoMatchHistoryItem),
	}
}

var ludoManagersByState sync.Map // map[*state.AppState]*LudoRoomManager

func ludoManagerForState(st *state.AppState) *LudoRoomManager {
	if val, ok := ludoManagersByState.Load(st); ok {
		return val.(*LudoRoomManager)
	}
	fresh := newLudoRoomManager()
	actual, _ := ludoManagersByState.LoadOrStore(st, fresh)
	return actual.(*LudoRoomManager)
}

func (m *LudoRoomManager) getRoom(idOrCode string) *ludoRoom {
	rm, _ := m.roomIndex.get(idOrCode)
	return rm
}

func (m *LudoRoomManager) deleteRoom(rm *ludoRoom) {
	if rm == nil {
		return
	}
	m.roomIndex.delete(rm.ID, rm.Code)
}

func (m *LudoRoomManager) listPublicRooms(viewer *CallerIdentity) []LudoRoomSnapshotDTO {
	viewerID := ""
	if viewer != nil {
		viewerID = viewer.PlayerID.String()
	}
	rooms := m.roomIndex.snapshotList()
	out := make([]LudoRoomSnapshotDTO, 0, len(rooms))
	for _, rm := range rooms {
		rm.mu.RLock()
		if rm.closed {
			rm.mu.RUnlock()
			continue
		}
		include := false
		if rm.Status == "waiting" && !rm.IsPrivate && !rm.IsSoloAI {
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

// persistCompletedLudoMatchIfNeeded transitions a finished Ludo room once and writes
// verified results + leaderboard updates atomically to PostgreSQL or in-memory fallback.
// Caller must hold rm.mu.Lock().
func persistCompletedLudoMatchIfNeeded(ctx context.Context, st *state.AppState, mgr *LudoRoomManager, rm *ludoRoom) {
	if rm == nil || rm.Game == nil || rm.Game.Phase != ludo.PhaseMatchOver {
		return
	}
	now := time.Now().UTC()
	rm.Status = "finished"
	if rm.FinishedAt == nil {
		t := now
		rm.FinishedAt = &t
	}
	if rm.MatchPersisted {
		return
	}
	rm.MatchPersisted = true

	if len(rm.Game.FinalStandings) == 0 {
		rm.Game.FinalStandings = ludo.ComputeFinalStandings(rm.Game)
	}
	dur := formatLudoDurationSecs(rm.StartedAt, now)
	verified := verifier.VerifyLudoMatch(rm.Game, dur, now)
	rm.VerifiedResult = &verified
	verifiedJSON, _ := json.Marshal(verified)

	matchUUID, err := uuid.Parse(rm.Game.MatchID)
	if err != nil || matchUUID == uuid.Nil {
		matchUUID = base.GenerateUUID()
	}

	summaryByID := make(map[string]LudoRoomPlayerSummaryDTO, len(rm.Players))
	for _, p := range rm.Players {
		summaryByID[p.ID] = p
	}

	playersIn := make([]mgmodel.LudoMatchPlayerInput, 0, len(rm.Game.FinalStandings))
	winnerType := ""
	var winnerID *uuid.UUID
	winnerName := ""

	for _, s := range rm.Game.FinalStandings {
		var pidPtr *uuid.UUID
		if !s.IsBot && (s.PlayerType == ludo.PlayerTypeUser || s.PlayerType == ludo.PlayerTypeGuest) {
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
		if s.PlayerID == rm.Game.WinnerID {
			winnerType = string(s.PlayerType)
			winnerID = pidPtr
			winnerName = s.DisplayName
		}
		playersIn = append(playersIn, mgmodel.LudoMatchPlayerInput{
			SeatIndex:      s.SeatIndex,
			PlayerType:     string(s.PlayerType),
			PlayerID:       pidPtr,
			DisplayName:    s.DisplayName,
			Username:       username,
			AvatarURL:      avatarURL,
			AvatarSeed:     avatarSeed,
			SeatColor:      string(s.SeatColor),
			Placement:      s.Placement,
			HorsesFinished: s.HorsesFinished,
			Captures:       s.Captures,
			TimesCaptured:  s.TimesCaptured,
			DoubleRolls:    s.DoubleRolls,
			Score:          s.Score,
			EloBefore:      s.EloBefore,
			EloAfter:       s.EloAfter,
			EloDelta:       s.EloDelta,
			IsBot:          s.IsBot,
		})
	}

	rec := mgmodel.LudoMatchRecordInput{
		MatchID:            matchUUID,
		RoomCode:           rm.Code,
		Mode:               string(rm.Mode),
		BoardTheme:         string(rm.BoardTheme),
		VerifiedResultJSON: verifiedJSON,
		WinnerPlayerType:   winnerType,
		WinnerPlayerID:     winnerID,
		WinnerName:         winnerName,
		TotalTurns:         rm.Game.TurnNumber,
		TotalCaptures:      rm.Game.TotalCaptures,
		DurationSec:        dur,
		StartedAt:          rm.StartedAt,
		FinishedAt:         now,
		Players:            playersIn,
	}

	if st != nil && st.DB != nil {
		if recErr := mgmodel.RecordCompletedLudoMatch(ctx, st.DB, rec); recErr != nil {
			slog.Warn("Failed to persist completed Ludo match", "matchId", rec.MatchID, "error", recErr.Message)
		} else {
			bumpGameLeaderboardVersion(ctx, st, redisclient.KeyMinigameLudoLeaderboardVersion)
		}
	} else {
		mgr.recordMemLudoMatch(rec)
	}
}

func (m *LudoRoomManager) lookupMemLudoStats(playerType string, playerID uuid.UUID) mgmodel.LudoPlayerStats {
	key := playerType + ":" + playerID.String()
	m.memMu.RLock()
	row := m.memLB[key]
	m.memMu.RUnlock()
	if row == nil {
		return mgmodel.LudoPlayerStats{EloRating: ludo.DefaultELO}
	}
	return mgmodel.LudoPlayerStats{
		EloRating:     row.entry.EloRating,
		MatchesPlayed: row.entry.MatchesPlayed,
	}
}

func (m *LudoRoomManager) recordMemLudoMatch(rec mgmodel.LudoMatchRecordInput) {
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
			row = &memLudoLBRow{
				entry: mgmodel.LudoLeaderboardEntry{
					PlayerType:  pl.PlayerType,
					PlayerID:    pl.PlayerID.String(),
					DisplayName: pl.DisplayName,
					EloRating:   ludo.DefaultELO,
					PeakElo:     ludo.DefaultELO,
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
		if e.EloRating < ludo.MinELO {
			e.EloRating = ludo.MinELO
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
			if rec.Mode == "turbo_arcade" {
				e.TurboArcadeWins++
			} else {
				e.ClassicVNWins++
			}
		} else {
			e.Losses++
			e.CurrentStreak = 0
		}
		e.TotalCaptures += pl.Captures
		e.TotalHorsesFinished += pl.HorsesFinished
		if pl.Score > e.BestScore {
			e.BestScore = pl.Score
		}
		fin := finISO
		e.LastPlayedAt = &fin
		if e.MatchesPlayed > 0 {
			e.WinRate = float64(e.Wins*1000/e.MatchesPlayed) / 10.0
		}

		item := mgmodel.LudoMatchHistoryItem{
			ID:               rec.MatchID.String(),
			MatchID:          rec.MatchID.String(),
			RoomCode:         rec.RoomCode,
			Mode:             rec.Mode,
			BoardTheme:       rec.BoardTheme,
			WinnerName:       rec.WinnerName,
			WinnerPlayerType: rec.WinnerPlayerType,
			Won:              pl.Placement == 1,
			TotalTurns:       rec.TotalTurns,
			TotalCaptures:    rec.TotalCaptures,
			DurationSec:      rec.DurationSec,
			SeatIndex:        pl.SeatIndex,
			SeatColor:        pl.SeatColor,
			Placement:        pl.Placement,
			HorsesFinished:   pl.HorsesFinished,
			Captures:         pl.Captures,
			TimesCaptured:    pl.TimesCaptured,
			DoubleRolls:      pl.DoubleRolls,
			Score:            pl.Score,
			EloBefore:        pl.EloBefore,
			EloAfter:         pl.EloAfter,
			EloDelta:         pl.EloDelta,
			FinishedAt:       finISO,
		}
		m.memHistory[key] = append([]mgmodel.LudoMatchHistoryItem{item}, m.memHistory[key]...)
	}
}

func (m *LudoRoomManager) queryMemLudoLeaderboard(params mgmodel.LudoLeaderboardQuery, viewer *CallerIdentity) mgmodel.LudoLeaderboardResponse {
	m.memMu.RLock()
	allRows := make([]mgmodel.LudoLeaderboardEntry, 0, len(m.memLB))
	for key, r := range m.memLB {
		e := r.entry
		e.RankTier = mgmodel.ComputeRankTier(e.EloRating)
		if e.MatchesPlayed <= 0 {
			continue
		}
		if params.Filter == "member" && e.PlayerType != "user" {
			continue
		}
		if params.Filter == "guest" && e.PlayerType != "guest" {
			continue
		}
		if params.Mode == "classic_vn" || params.Mode == "turbo_arcade" {
			hasMode := false
			for _, h := range m.memHistory[key] {
				if h.Mode == params.Mode {
					hasMode = true
					break
				}
			}
			if !hasMode {
				continue
			}
		}
		allRows = append(allRows, e)
	}
	m.memMu.RUnlock()

	sort.Slice(allRows, func(i, j int) bool {
		a, b := allRows[i], allRows[j]
		switch params.Sort {
		case "wins":
			if a.Wins != b.Wins {
				return a.Wins > b.Wins
			}
		case "total_captures":
			if a.TotalCaptures != b.TotalCaptures {
				return a.TotalCaptures > b.TotalCaptures
			}
		case "total_horses_finished":
			if a.TotalHorsesFinished != b.TotalHorsesFinished {
				return a.TotalHorsesFinished > b.TotalHorsesFinished
			}
		case "best_score":
			if a.BestScore != b.BestScore {
				return a.BestScore > b.BestScore
			}
		case "best_streak":
			if a.BestStreak != b.BestStreak {
				return a.BestStreak > b.BestStreak
			}
		default:
			if a.EloRating != b.EloRating {
				return a.EloRating > b.EloRating
			}
			if a.Wins != b.Wins {
				return a.Wins > b.Wins
			}
			return a.PlayerID < b.PlayerID
		}
		if a.EloRating != b.EloRating {
			return a.EloRating > b.EloRating
		}
		return a.PlayerID < b.PlayerID
	})

	var myEntry *mgmodel.LudoLeaderboardEntry
	for i := range allRows {
		if viewer != nil && allRows[i].PlayerType == viewer.PlayerType && allRows[i].PlayerID == viewer.PlayerID.String() {
			cp := allRows[i]
			cp.Rank = i + 1
			myEntry = &cp
			break
		}
	}

	var rows []mgmodel.LudoLeaderboardEntry
	searchLower := strings.ToLower(params.Search)
	if searchLower == "" {
		rows = allRows
	} else {
		rows = make([]mgmodel.LudoLeaderboardEntry, 0, len(allRows))
		for _, e := range allRows {
			matchName := strings.Contains(strings.ToLower(e.DisplayName), searchLower)
			matchUser := e.Username != nil && strings.Contains(strings.ToLower(*e.Username), searchLower)
			if matchName || matchUser {
				rows = append(rows, e)
			}
		}
	}
	for i := range rows {
		rows[i].Rank = i + 1
	}

	pageSlice, total := paginateSlice(rows, params.Limit, params.Offset)
	return mgmodel.LudoLeaderboardResponse{
		Entries: pageSlice,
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

func (m *LudoRoomManager) updateMemLudoGuestName(guestID uuid.UUID, cleanName string) {
	key := "guest:" + guestID.String()
	m.memMu.Lock()
	if row, ok := m.memLB[key]; ok {
		row.entry.DisplayName = cleanName
	}
	m.memMu.Unlock()
}

func (m *LudoRoomManager) claimMemLudoGuestToUser(guestID uuid.UUID, reg CallerIdentity) int {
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
		m.memLB[userKey] = &memLudoLBRow{entry: cp}
		return merged
	}
	u := &uRow.entry
	g := gRow.entry
	u.EloRating = weightedMergeELO(u.EloRating, u.MatchesPlayed, g.EloRating, g.MatchesPlayed, ludo.MinELO)
	if g.PeakElo > u.PeakElo {
		u.PeakElo = g.PeakElo
	}
	if u.EloRating > u.PeakElo {
		u.PeakElo = u.EloRating
	}
	u.MatchesPlayed += g.MatchesPlayed
	u.Wins += g.Wins
	u.Losses += g.Losses
	u.TotalCaptures += g.TotalCaptures
	u.TotalHorsesFinished += g.TotalHorsesFinished
	u.ClassicVNWins += g.ClassicVNWins
	u.TurboArcadeWins += g.TurboArcadeWins
	if g.BestScore > u.BestScore {
		u.BestScore = g.BestScore
	}
	if g.BestStreak > u.BestStreak {
		u.BestStreak = g.BestStreak
	}
	if u.MatchesPlayed > 0 {
		u.WinRate = float64(u.Wins*1000/u.MatchesPlayed) / 10.0
	}
	return merged
}
