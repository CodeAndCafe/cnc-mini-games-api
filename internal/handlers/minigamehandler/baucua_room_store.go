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

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

type bauCuaRoom struct {
	mu                    sync.RWMutex
	ID                    uuid.UUID
	Code                  string
	Name                  string
	HostActorID           string
	Status                string // "waiting" | "playing" | "finished"
	Mode                  baucua.Mode
	MaxPlayers            int
	IsPrivate             bool
	Password              string
	IsSoloAI              bool
	BotFill               bool
	RequestedAI           int
	AIDifficulty          baucua.AIDifficulty
	Players               []BauCuaRoomPlayerSummaryDTO
	Game                  *baucua.GameState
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
	disconnectedBotOrigin map[string]baucua.PlayerType
	closed                bool
	closedReason          string
}

func (rm *bauCuaRoom) snapshotLocked(viewerActorID string) BauCuaRoomSnapshotDTO {
	players := make([]BauCuaRoomPlayerSummaryDTO, len(rm.Players))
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

	var gameCopy *baucua.GameState
	var lastEmote *baucua.EmoteEvent
	if rm.Game != nil {
		gc := *rm.Game
		gc.Players = make([]baucua.PlayerState, len(rm.Game.Players))
		for i := range rm.Game.Players {
			pc := rm.Game.Players[i]
			if pc.Bets != nil {
				bets := make(map[baucua.Face]int, len(pc.Bets))
				for k, v := range pc.Bets {
					bets[k] = v
				}
				pc.Bets = bets
			}
			if pc.LastRoundBets != nil {
				lb := make(map[baucua.Face]int, len(pc.LastRoundBets))
				for k, v := range pc.LastRoundBets {
					lb[k] = v
				}
				pc.LastRoundBets = lb
			}
			if pc.CharmsLeft != nil {
				cl := make(map[baucua.CharmType]int, len(pc.CharmsLeft))
				for k, v := range pc.CharmsLeft {
					cl[k] = v
				}
				pc.CharmsLeft = cl
			}
			gc.Players[i] = pc
		}
		if len(rm.Game.RollHistory) > 0 {
			gc.RollHistory = make([]baucua.RoundRecord, len(rm.Game.RollHistory))
			copy(gc.RollHistory, rm.Game.RollHistory)
		}
		if len(rm.Game.FinalStandings) > 0 {
			gc.FinalStandings = make([]baucua.FinalStanding, len(rm.Game.FinalStandings))
			copy(gc.FinalStandings, rm.Game.FinalStandings)
		}
		if rm.Game.LastEmote != nil {
			em := *rm.Game.LastEmote
			lastEmote = &em
			gc.LastEmote = &em
		}
		gameCopy = &gc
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

	return BauCuaRoomSnapshotDTO{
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
		LastEmote:      lastEmote,
		RematchRoomID:  rematchPtr,
		VerifiedResult: verifiedCopy,
		Version:        rm.Version,
		CreatedAt:      formatTimeISO(rm.CreatedAt),
		UpdatedAt:      formatTimeISO(rm.UpdatedAt),
	}
}

type memBauCuaLBRow struct {
	entry mgmodel.BauCuaLeaderboardEntry
}

// BauCuaRoomManager owns active in-memory Bau Cua rooms plus DB-less fallback storage.
type BauCuaRoomManager struct {
	roomIndex[*bauCuaRoom]

	memMu      sync.RWMutex
	memLB      map[string]*memBauCuaLBRow
	memHistory map[string][]mgmodel.BauCuaMatchHistoryItem
	nowFn      func() time.Time
}

func newBauCuaRoomManager() *BauCuaRoomManager {
	return &BauCuaRoomManager{
		roomIndex:  newRoomIndex[*bauCuaRoom](),
		memLB:      make(map[string]*memBauCuaLBRow),
		memHistory: make(map[string][]mgmodel.BauCuaMatchHistoryItem),
		nowFn:      func() time.Time { return time.Now().UTC() },
	}
}

var (
	bauCuaStateManagers sync.Map // map[*state.AppState]*BauCuaRoomManager
	defaultBauCuaMgr    = newBauCuaRoomManager()
)

func bauCuaManagerForState(st *state.AppState) *BauCuaRoomManager {
	if st == nil {
		return defaultBauCuaMgr
	}
	if existing, ok := bauCuaStateManagers.Load(st); ok {
		return existing.(*BauCuaRoomManager)
	}
	fresh := newBauCuaRoomManager()
	actual, _ := bauCuaStateManagers.LoadOrStore(st, fresh)
	return actual.(*BauCuaRoomManager)
}

func (m *BauCuaRoomManager) nowUTC() time.Time {
	if m.nowFn != nil {
		return m.nowFn().UTC()
	}
	return time.Now().UTC()
}

func (m *BauCuaRoomManager) getRoom(idOrCode string) *bauCuaRoom {
	rm, _ := m.roomIndex.get(idOrCode)
	return rm
}

func (m *BauCuaRoomManager) listPublicRooms(viewer *CallerIdentity) []BauCuaRoomSnapshotDTO {
	viewerID := ""
	if viewer != nil {
		viewerID = viewer.PlayerID.String()
	}
	all := m.roomIndex.snapshotList()
	out := make([]BauCuaRoomSnapshotDTO, 0, len(all))
	for _, rm := range all {
		rm.mu.RLock()
		if rm.closed {
			rm.mu.RUnlock()
			continue
		}
		isSeated := false
		if viewerID != "" {
			for _, p := range rm.Players {
				if p.ID == viewerID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(viewerID)) && (rm.Status != "finished" || p.Connected) {
					isSeated = true
					break
				}
			}
		}
		visible := (!rm.IsPrivate && !rm.IsSoloAI && rm.Status == "waiting") || isSeated
		if visible {
			out = append(out, rm.snapshotLocked(viewerID))
		}
		rm.mu.RUnlock()
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out
}

func persistCompletedBauCuaMatchIfNeeded(
	ctx context.Context,
	st *state.AppState,
	mgr *BauCuaRoomManager,
	rm *bauCuaRoom,
) {
	if rm.MatchPersisted || rm.Game == nil || rm.Game.Phase != baucua.PhaseMatchOver {
		return
	}
	if len(rm.Game.FinalStandings) == 0 {
		rm.Game.FinalStandings = baucua.ComputeFinalStandings(rm.Game)
		if len(rm.Game.FinalStandings) > 0 {
			rm.Game.WinnerID = rm.Game.FinalStandings[0].PlayerID
		}
	}
	now := mgr.nowUTC()
	if rm.FinishedAt == nil {
		fin := now
		rm.FinishedAt = &fin
	}
	dur := formatBauCuaDurationSecs(rm.StartedAt, *rm.FinishedAt)
	verified := verifier.VerifyBauCuaMatch(rm.Game, dur, *rm.FinishedAt)
	rm.VerifiedResult = &verified
	rm.Status = "finished"
	rm.UpdatedAt = now
	rm.MatchPersisted = true

	if !verified.IntegrityPassed {
		slog.Warn("Bau Cua match failed integrity verification; skipping persistence", "matchId", rm.MatchID, "violations", verified.Violations)
		return
	}

	verifiedJSON, _ := json.Marshal(verified)
	metaByID := make(map[string]BauCuaRoomPlayerSummaryDTO, len(rm.Players))
	for _, p := range rm.Players {
		metaByID[p.ID] = p
	}

	winnerType := ""
	var winnerID *uuid.UUID
	winnerName := ""
	winningCoins := 0
	playersIn := make([]mgmodel.BauCuaMatchPlayerInput, 0, len(rm.Game.FinalStandings))

	for _, s := range rm.Game.FinalStandings {
		meta := metaByID[s.PlayerID]
		var pidPtr *uuid.UUID
		if !s.IsBot {
			if parsed, err := uuid.Parse(s.PlayerID); err == nil && parsed != uuid.Nil {
				pidPtr = &parsed
			}
		}
		if s.Placement == 1 {
			winnerType = string(s.PlayerType)
			winnerID = pidPtr
			winnerName = s.DisplayName
			winningCoins = s.FinalCoins
		}
		username := ""
		if meta.Username != nil {
			username = *meta.Username
		}
		avatarURL := ""
		if meta.AvatarURL != nil {
			avatarURL = *meta.AvatarURL
		}
		avatarSeed := ""
		if meta.AvatarSeed != nil {
			avatarSeed = *meta.AvatarSeed
		}
		eloDelta := s.EloDelta
		eloAfter := s.EloAfter
		if !verified.RankedEligible {
			eloDelta = 0
			eloAfter = s.EloBefore
		}
		playersIn = append(playersIn, mgmodel.BauCuaMatchPlayerInput{
			SeatIndex:     s.SeatIndex,
			PlayerType:    string(s.PlayerType),
			PlayerID:      pidPtr,
			DisplayName:   s.DisplayName,
			Username:      username,
			AvatarURL:     avatarURL,
			AvatarSeed:    avatarSeed,
			Placement:     s.Placement,
			FinalCoins:    s.FinalCoins,
			StartingCoins: s.StartingCoins,
			RescuesUsed:   s.RescuesUsed,
			NetProfit:     s.NetProfit,
			RoundsWon:     s.RoundsWon,
			TripleHits:    s.TripleHits,
			JackpotsWon:   s.JackpotsWon,
			DealerWins:    s.DealerWins,
			BestRoundGain: s.BestRoundGain,
			EloBefore:     s.EloBefore,
			EloAfter:      eloAfter,
			EloDelta:      eloDelta,
			IsBot:         s.IsBot,
		})
	}

	if rm.MatchID == uuid.Nil {
		rm.MatchID = base.GenerateUUID()
	}
	rec := mgmodel.BauCuaMatchRecordInput{
		MatchID:            rm.MatchID,
		RoomCode:           rm.Code,
		Mode:               string(rm.Mode),
		IsSolo:             rm.IsSoloAI,
		RoundsPlayed:       rm.Game.Round,
		VerifiedResultJSON: verifiedJSON,
		WinnerPlayerType:   winnerType,
		WinnerPlayerID:     winnerID,
		WinnerName:         winnerName,
		WinningCoins:       winningCoins,
		DurationSec:        dur,
		StartedAt:          rm.StartedAt,
		FinishedAt:         *rm.FinishedAt,
		Players:            playersIn,
	}

	if st != nil && st.DB != nil {
		if recErr := mgmodel.RecordCompletedBauCuaMatch(ctx, st.DB, rec); recErr != nil {
			slog.Warn("Failed to persist completed Bau Cua match", "matchId", rec.MatchID, "error", recErr.Message)
		} else {
			bumpGameLeaderboardVersion(ctx, st, redisclient.KeyMinigameBauCuaLeaderboardVersion)
		}
	} else {
		mgr.recordMemBauCuaMatch(rec)
	}
}

func (m *BauCuaRoomManager) lookupMemBauCuaStats(playerType string, playerID uuid.UUID) mgmodel.BauCuaPlayerStats {
	key := playerType + ":" + playerID.String()
	m.memMu.RLock()
	row := m.memLB[key]
	m.memMu.RUnlock()
	if row == nil {
		return mgmodel.BauCuaPlayerStats{EloRating: baucua.DefaultELO}
	}
	return mgmodel.BauCuaPlayerStats{
		EloRating:   row.entry.EloRating,
		GamesPlayed: row.entry.GamesPlayed,
	}
}

func (m *BauCuaRoomManager) recordMemBauCuaMatch(rec mgmodel.BauCuaMatchRecordInput) {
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
			row = &memBauCuaLBRow{
				entry: mgmodel.BauCuaLeaderboardEntry{
					PlayerType:  pl.PlayerType,
					PlayerID:    pl.PlayerID.String(),
					DisplayName: pl.DisplayName,
					EloRating:   baucua.DefaultELO,
					PeakElo:     baucua.DefaultELO,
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
		if e.EloRating < baucua.MinELO {
			e.EloRating = baucua.MinELO
		}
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
			switch rec.Mode {
			case "festival_chaos":
				e.FestivalWins++
			case "dealer_duel":
				e.DealerDuelWins++
			default:
				e.ClassicWins++
			}
		} else {
			e.Losses++
			e.CurrentStreak = 0
		}
		if pl.FinalCoins > e.BestCoins {
			e.BestCoins = pl.FinalCoins
		}
		e.TotalProfit += int64(pl.NetProfit)
		e.TripleHits += pl.TripleHits
		e.JackpotsWon += pl.JackpotsWon
		e.DealerWins += pl.DealerWins
		fin := finISO
		e.LastPlayedAt = &fin
		e.WinRate = math.Round((float64(e.Wins)/float64(e.GamesPlayed))*1000) / 10

		item := mgmodel.BauCuaMatchHistoryItem{
			ID:               rec.MatchID.String(),
			MatchID:          rec.MatchID.String(),
			RoomCode:         rec.RoomCode,
			Mode:             rec.Mode,
			IsSolo:           rec.IsSolo,
			RoundsPlayed:     rec.RoundsPlayed,
			WinnerName:       rec.WinnerName,
			WinnerPlayerType: rec.WinnerPlayerType,
			WinningCoins:     rec.WinningCoins,
			Won:              pl.Placement == 1,
			DurationSec:      rec.DurationSec,
			SeatIndex:        pl.SeatIndex,
			Placement:        pl.Placement,
			FinalCoins:       pl.FinalCoins,
			StartingCoins:    pl.StartingCoins,
			RescuesUsed:      pl.RescuesUsed,
			NetProfit:        pl.NetProfit,
			RoundsWon:        pl.RoundsWon,
			TripleHits:       pl.TripleHits,
			JackpotsWon:      pl.JackpotsWon,
			DealerWins:       pl.DealerWins,
			BestRoundGain:    pl.BestRoundGain,
			EloBefore:        pl.EloBefore,
			EloAfter:         pl.EloAfter,
			EloDelta:         pl.EloDelta,
			FinishedAt:       finISO,
		}
		m.memHistory[key] = append([]mgmodel.BauCuaMatchHistoryItem{item}, m.memHistory[key]...)
	}
}

func (m *BauCuaRoomManager) queryMemBauCuaLeaderboard(params mgmodel.BauCuaLeaderboardQuery, viewer *CallerIdentity) mgmodel.BauCuaLeaderboardResponse {
	p := params.Normalize()
	m.memMu.RLock()
	allEligible := make([]mgmodel.BauCuaLeaderboardEntry, 0, len(m.memLB))
	for key, r := range m.memLB {
		e := r.entry
		e.RankTier = mgmodel.ComputeRankTier(e.EloRating)
		if e.GamesPlayed <= 0 {
			continue
		}
		if p.Filter == "member" && e.PlayerType != "user" {
			continue
		}
		if p.Filter == "guest" && e.PlayerType != "guest" {
			continue
		}
		if p.Mode != "all" {
			hasMode := (p.Mode == "classic_tet" && e.ClassicWins > 0) ||
				(p.Mode == "festival_chaos" && e.FestivalWins > 0) ||
				(p.Mode == "dealer_duel" && e.DealerDuelWins > 0)
			if !hasMode {
				for _, h := range m.memHistory[key] {
					if h.Mode == p.Mode {
						hasMode = true
						break
					}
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
		case "best_coins":
			if a.BestCoins != b.BestCoins {
				return a.BestCoins > b.BestCoins
			}
		case "total_profit":
			if a.TotalProfit != b.TotalProfit {
				return a.TotalProfit > b.TotalProfit
			}
		case "triple_hits":
			if a.TripleHits != b.TripleHits {
				return a.TripleHits > b.TripleHits
			}
		case "jackpots_won":
			if a.JackpotsWon != b.JackpotsWon {
				return a.JackpotsWon > b.JackpotsWon
			}
		case "best_streak":
			if a.BestStreak != b.BestStreak {
				return a.BestStreak > b.BestStreak
			}
		}
		if a.EloRating != b.EloRating {
			return a.EloRating > b.EloRating
		}
		if a.BestCoins != b.BestCoins {
			return a.BestCoins > b.BestCoins
		}
		return a.PlayerID < b.PlayerID
	})

	var myEntry *mgmodel.BauCuaLeaderboardEntry
	searchLower := strings.ToLower(p.Search)
	rows := make([]mgmodel.BauCuaLeaderboardEntry, 0, len(allEligible))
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
	return mgmodel.BauCuaLeaderboardResponse{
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

func (m *BauCuaRoomManager) updateMemBauCuaGuestName(guestID uuid.UUID, cleanName string) {
	key := "guest:" + guestID.String()
	m.memMu.Lock()
	if row, ok := m.memLB[key]; ok {
		row.entry.DisplayName = cleanName
	}
	m.memMu.Unlock()
}

func (m *BauCuaRoomManager) claimMemBauCuaGuestToUser(guestID uuid.UUID, reg CallerIdentity) int {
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
	if merged < gRow.entry.GamesPlayed {
		merged = gRow.entry.GamesPlayed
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
		m.memLB[userKey] = &memBauCuaLBRow{entry: cp}
		return merged
	}
	u := &uRow.entry
	g := gRow.entry
	u.EloRating = weightedMergeELO(u.EloRating, u.GamesPlayed, g.EloRating, g.GamesPlayed, baucua.MinELO)
	if g.PeakElo > u.PeakElo {
		u.PeakElo = g.PeakElo
	}
	if u.EloRating > u.PeakElo {
		u.PeakElo = u.EloRating
	}
	u.GamesPlayed += g.GamesPlayed
	u.Wins += g.Wins
	u.Losses += g.Losses
	if g.BestCoins > u.BestCoins {
		u.BestCoins = g.BestCoins
	}
	u.TotalProfit += g.TotalProfit
	u.TripleHits += g.TripleHits
	u.JackpotsWon += g.JackpotsWon
	u.DealerWins += g.DealerWins
	u.ClassicWins += g.ClassicWins
	u.FestivalWins += g.FestivalWins
	u.DealerDuelWins += g.DealerDuelWins
	if g.BestStreak > u.BestStreak {
		u.BestStreak = g.BestStreak
	}
	if u.GamesPlayed > 0 {
		u.WinRate = math.Round((float64(u.Wins)/float64(u.GamesPlayed))*1000) / 10
	}
	return merged
}
