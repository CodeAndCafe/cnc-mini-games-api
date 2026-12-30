package minigamehandler

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

const (
	maxActiveRooms   = 500
	roomCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

var vietnameseBotNames = []string{
	"Tỷ Phú Minh Khôi",
	"Đại Gia Thảo Vy",
	"Chủ Tịch Hoàng Nam",
	"Nữ Hoàng Lan Anh",
}

type monopolyRoom struct {
	mu                    sync.Mutex
	ID                    uuid.UUID
	Code                  string
	Name                  string
	HostPlayerID          string
	Status                string // "waiting" | "playing" | "finished"
	Mode                  monopoly.GameMode
	WireMode              string // "solo_ai" | "online_pvp" | "online_mixed"
	Rules                 monopoly.GameRulesConfig
	MaxPlayers            int
	IsPrivate             bool
	Password              string
	RequestedBots         int
	BotDifficulty         monopoly.BotDifficulty
	Players               []RoomPlayerSummaryDTO
	Game                  *monopoly.GameState
	RematchRoomID         *uuid.UUID
	VerifiedResult        *verifier.VerifiedMatchResult
	Version               int64
	MatchPersisted        bool
	presence              roomPresence
	disconnectedBotOrigin map[string]monopoly.PlayerType
	cachedGameDTOVersion  int64
	cachedGameDTO         *MonopolyGameStateDTO
	closed                bool
	closedReason          string
	CreatedAt             time.Time
	StartedAt             time.Time
	TurnStartedAt         time.Time
	UpdatedAt             time.Time
	FinishedAt            *time.Time
}

func (rm *monopolyRoom) snapshotLocked() RoomSnapshotDTO {
	return rm.snapshotLockedFor("")
}

func (rm *monopolyRoom) snapshotLockedFor(callerID string) RoomSnapshotDTO {
	players := make([]RoomPlayerSummaryDTO, len(rm.Players))
	copy(players, rm.Players)
	var gs *MonopolyGameStateDTO
	if rm.Game != nil {
		if rm.cachedGameDTO != nil && rm.cachedGameDTOVersion == rm.Version {
			gs = rm.cachedGameDTO
		} else {
			gs = buildGameStateDTO(rm, rm.Game)
			rm.cachedGameDTO = gs
			rm.cachedGameDTOVersion = rm.Version
		}
	}
	var myActorID *string
	if callerID != "" {
		for _, p := range rm.Players {
			if p.ID == callerID && (p.PlayerType != monopoly.PlayerTypeBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
				cp := callerID
				myActorID = &cp
				break
			}
		}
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
	return RoomSnapshotDTO{
		ID:             rm.ID.String(),
		Code:           rm.Code,
		Name:           rm.Name,
		HostPlayerID:   rm.HostPlayerID,
		IsHost:         callerID != "" && rm.HostPlayerID == callerID,
		MyActorID:      myActorID,
		Status:         rm.Status,
		Mode:           rm.WireMode,
		RuleMode:       rm.Rules.RuleMode(),
		Rules:          rm.Rules,
		MaxPlayers:     rm.MaxPlayers,
		IsPrivate:      rm.IsPrivate,
		HasPassword:    rm.Password != "",
		BotDifficulty:  rm.BotDifficulty,
		Players:        players,
		GameState:      gs,
		RematchRoomID:  rematchID,
		VerifiedResult: verifiedCopy,
		Version:        rm.Version,
		CreatedAt:      formatTimeISO(rm.CreatedAt),
		UpdatedAt:      formatTimeISO(rm.UpdatedAt),
	}
}

type memLeaderboardRow struct {
	entry                mgmodel.LeaderboardEntry
	officialELO          int
	officialBestScore    int
	officialWins         int
	officialPeakNetWorth int
}

// RoomManager coordinates active Monopoly rooms and provides in-memory fallback
// persistence when st.DB is nil (unit tests).
type RoomManager struct {
	roomIndex[*monopolyRoom]

	memMu      sync.RWMutex
	memGuests  map[uuid.UUID]*mgmodel.GuestProfileDoc
	memLB      map[string]*memLeaderboardRow // key: playerType + ":" + playerID
	memHistory map[string][]mgmodel.MatchHistoryItem
}

func newRoomManager() *RoomManager {
	return &RoomManager{
		roomIndex:  newRoomIndex[*monopolyRoom](),
		memGuests:  make(map[uuid.UUID]*mgmodel.GuestProfileDoc),
		memLB:      make(map[string]*memLeaderboardRow),
		memHistory: make(map[string][]mgmodel.MatchHistoryItem),
	}
}

var managersByState sync.Map // map[*state.AppState]*RoomManager

func managerForState(st *state.AppState) *RoomManager {
	if val, ok := managersByState.Load(st); ok {
		return val.(*RoomManager)
	}
	fresh := newRoomManager()
	actual, _ := managersByState.LoadOrStore(st, fresh)
	return actual.(*RoomManager)
}

func (m *RoomManager) getRoom(idOrCode string) *monopolyRoom {
	rm, _ := m.roomIndex.get(idOrCode)
	return rm
}

func (m *RoomManager) deleteRoom(rm *monopolyRoom) {
	if rm == nil {
		return
	}
	m.roomIndex.delete(rm.ID, rm.Code)
}

func (m *RoomManager) listPublicRooms(caller *CallerIdentity) []RoomSnapshotDTO {
	m.mu.RLock()
	rooms := make([]*monopolyRoom, 0, len(m.byID))
	for _, rm := range m.byID {
		rooms = append(rooms, rm)
	}
	m.mu.RUnlock()

	callerID := ""
	if caller != nil {
		callerID = caller.PlayerID.String()
	}

	out := make([]RoomSnapshotDTO, 0, len(rooms))
	for _, rm := range rooms {
		rm.mu.Lock()
		if rm.closed {
			rm.mu.Unlock()
			continue
		}
		include := false
		if rm.Status == "waiting" && rm.Mode == monopoly.ModeOnline && !rm.IsPrivate {
			include = true
		} else if callerID != "" {
			for _, p := range rm.Players {
				if p.ID == callerID {
					if (p.PlayerType == monopoly.PlayerTypeBot && !rm.isDisconnectedBotTakeoverLocked(callerID)) || (rm.Status == "finished" && !p.Connected) {
						break
					}
					include = true
					break
				}
			}
		}
		if include {
			out = append(out, rm.snapshotLockedFor(callerID))
		}
		rm.mu.Unlock()
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

func (m *RoomManager) sweepExpired(now time.Time) {
	m.sweepExpiredWithState(nil, now)
}

// SpawnRoomSweeper starts a shutdown-aware goroutine that prunes expired in-memory
// Monopoly, Gunny, UNO, and Exploding Kittens rooms.
func SpawnRoomSweeper(ctx context.Context, st *state.AppState) {
	if st == nil {
		return
	}
	var shutdownCh <-chan struct{}
	if st.Realtime != nil {
		shutdownCh = st.Realtime.ShutdownChan()
	}
	go func() {
		ticker := time.NewTicker(roomSweepPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-shutdownCh:
				return
			case now := <-ticker.C:
				sweepAllRooms(st, now.UTC())
			}
		}
	}()
}

func pickUnusedToken(existing []RoomPlayerSummaryDTO, preferred monopoly.TokenID) monopoly.TokenID {
	used := make(map[monopoly.TokenID]bool, len(existing))
	for _, p := range existing {
		used[p.TokenID] = true
	}
	if monopoly.IsValidTokenID(preferred) && !used[preferred] {
		return preferred
	}
	for _, spec := range monopoly.CollectibleTokens {
		if !used[spec.ID] {
			return spec.ID
		}
	}
	return monopoly.DefaultTokenForSeat(len(existing))
}

func appendBotsLocked(rm *monopolyRoom, count int) {
	botIdx := 0
	for _, p := range rm.Players {
		if p.PlayerType == monopoly.PlayerTypeBot {
			botIdx++
		}
	}
	for i := 0; i < count && len(rm.Players) < rm.MaxPlayers; i++ {
		tok := pickUnusedToken(rm.Players, "")
		name := vietnameseBotNames[botIdx%len(vietnameseBotNames)]
		botIdx++
		rm.Players = append(rm.Players, RoomPlayerSummaryDTO{
			ID:            fmt.Sprintf("bot_%s_%d", rm.Code, botIdx),
			PlayerType:    monopoly.PlayerTypeBot,
			PlayerID:      nil,
			DisplayName:   name,
			TokenID:       tok,
			BotDifficulty: rm.BotDifficulty,
			IsHost:        false,
			Ready:         true,
			Connected:     true,
		})
	}
}

func startGameLocked(ctx context.Context, st *state.AppState, rm *monopolyRoom) *apperr.AppError {
	if len(rm.Players) < monopoly.MinPlayers {
		return apperr.StatusMessage(http.StatusBadRequest, "Cần ít nhất 2 người chơi để bắt đầu ván đấu")
	}

	// Batch-load real ELO ratings for human participants before match creation.
	var eloKeys []mgmodel.PlayerKey
	for _, pl := range rm.Players {
		if pl.PlayerType != monopoly.PlayerTypeBot {
			if uid, err := uuid.Parse(pl.ID); err == nil {
				eloKeys = append(eloKeys, mgmodel.PlayerKey{
					PlayerType: string(pl.PlayerType),
					PlayerID:   uid,
				})
			}
		}
	}
	eloMap := map[mgmodel.PlayerKey]int{}
	if st != nil && st.DB != nil && len(eloKeys) > 0 {
		eloMap = mgmodel.LookupPlayerELOs(ctx, st.DB, eloKeys)
	}

	cfgs := make([]monopoly.PlayerConfig, len(rm.Players))
	for i, pl := range rm.Players {
		curELO := 0
		if pl.PlayerType != monopoly.PlayerTypeBot {
			if uid, err := uuid.Parse(pl.ID); err == nil {
				curELO = eloMap[mgmodel.PlayerKey{PlayerType: string(pl.PlayerType), PlayerID: uid}]
			}
		}
		uname, avURL, avSeed := "", "", ""
		if pl.Username != nil {
			uname = *pl.Username
		}
		if pl.AvatarURL != nil {
			avURL = *pl.AvatarURL
		}
		if pl.AvatarSeed != nil {
			avSeed = *pl.AvatarSeed
		}
		cfgs[i] = monopoly.PlayerConfig{
			ID:            pl.ID,
			PlayerType:    pl.PlayerType,
			DisplayName:   pl.DisplayName,
			Username:      uname,
			AvatarURL:     avURL,
			AvatarSeed:    avSeed,
			TokenID:       pl.TokenID,
			BotDifficulty: pl.BotDifficulty,
			CurrentELO:    curELO,
		}
	}

	game, err := monopoly.NewGame(
		base.GenerateUUID().String(),
		rm.Mode,
		rm.Rules,
		rm.BotDifficulty,
		cfgs,
		0,
		nil,
	)
	if err != nil {
		return apperr.BadRequest(err.Error())
	}

	now := time.Now().UTC()
	rm.Game = game
	rm.Status = "playing"
	rm.StartedAt = now
	rm.TurnStartedAt = now
	rm.UpdatedAt = now
	rm.touchAllHumansLocked(now)
	rm.Version++
	rm.cachedGameDTO = nil
	return nil
}

func publishRoomUpdate(st *state.AppState, snap RoomSnapshotDTO) {
	roomUUID, err := uuid.Parse(snap.ID)
	if err != nil {
		return
	}
	publishMinigameWakeup(st, roomUUID, snap.Version, "state_update", "")
}

func persistCompletedMatchIfNeeded(ctx context.Context, st *state.AppState, mgr *RoomManager, rm *monopolyRoom) {
	if rm.Game == nil || rm.Game.Phase != monopoly.PhaseGameOver {
		return
	}
	now := time.Now().UTC()
	if rm.FinishedAt == nil {
		rm.FinishedAt = &now
		rm.touchAllHumansLocked(now)
		rm.cachedGameDTO = nil
	}
	rm.Status = "finished"
	rm.UpdatedAt = now

	durationSec := formatDurationSecs(rm.StartedAt, *rm.FinishedAt)
	if rm.VerifiedResult == nil {
		vr := verifier.VerifyMonopoly(rm.Game, rm.WireMode, durationSec, *rm.FinishedAt)
		rm.VerifiedResult = &vr
	}
	if rm.MatchPersisted {
		return
	}
	if !rm.VerifiedResult.IntegrityPassed {
		slog.Warn("Skipping Monopoly leaderboard persistence due to verification violations",
			"matchId", rm.Game.ID, "violations", rm.VerifiedResult.Violations)
		rm.MatchPersisted = true
		return
	}

	matchID, err := uuid.Parse(rm.Game.ID)
	if err != nil {
		matchID = base.GenerateUUID()
	}
	rulesBytes, _ := json.Marshal(rm.Rules)
	verifiedBytes, _ := json.Marshal(rm.VerifiedResult)

	winnerType := ""
	var winnerID *uuid.UUID
	winnerName := ""
	if len(rm.Game.FinalStandings) > 0 {
		top := rm.Game.FinalStandings[0]
		winnerType = string(top.PlayerType)
		winnerName = top.DisplayName
		if top.PlayerType != monopoly.PlayerTypeBot {
			if uid, uErr := uuid.Parse(top.PlayerID); uErr == nil {
				winnerID = &uid
			}
		}
	}

	players := make([]mgmodel.MatchPlayerInput, len(rm.Game.FinalStandings))
	for i, s := range rm.Game.FinalStandings {
		var pid *uuid.UUID
		if s.PlayerType != monopoly.PlayerTypeBot {
			if uid, uErr := uuid.Parse(s.PlayerID); uErr == nil {
				pid = &uid
			}
		}
		players[i] = mgmodel.MatchPlayerInput{
			PlayerType:            string(s.PlayerType),
			PlayerID:              pid,
			DisplayName:           s.DisplayName,
			Username:              s.Username,
			AvatarURL:             s.AvatarURL,
			AvatarSeed:            s.AvatarSeed,
			TokenID:               string(s.TokenID),
			Placement:             s.Placement,
			NetWorth:              s.NetWorth,
			FinalCash:             s.FinalCash,
			PropertiesOwned:       s.PropertiesOwned,
			MonopoliesCount:       s.MonopoliesCount,
			BankruptciesInflicted: s.BankruptciesInflicted,
			Score:                 s.Score,
			EloDelta:              s.EloDelta,
		}
	}

	rec := mgmodel.MatchRecordInput{
		MatchID:            matchID,
		RoomCode:           rm.Code,
		Mode:               rm.WireMode,
		RuleMode:           string(rm.Game.RuleMode),
		BotDifficulty:      string(rm.BotDifficulty),
		RulesJSON:          rulesBytes,
		VerifiedResultJSON: verifiedBytes,
		WinnerPlayerType:   winnerType,
		WinnerPlayerID:     winnerID,
		WinnerName:         winnerName,
		TotalTurns:         rm.Game.TurnNumber,
		DurationSeconds:    durationSec,
		CreatedAt:          rm.StartedAt,
		FinishedAt:         *rm.FinishedAt,
		Players:            players,
	}

	if st != nil && st.DB != nil {
		if persistErr := mgmodel.RecordCompletedMatch(ctx, st.DB, rec); persistErr != nil {
			slog.Error("Failed persisting completed Monopoly match; will allow retry",
				"matchId", rec.MatchID, "error", persistErr.Message)
			return
		}
		rm.MatchPersisted = true
		bumpGameLeaderboardVersion(ctx, st, redisclient.KeyMinigameLeaderboardVersion)
		return
	}
	mgr.recordMemMatch(rec)
	rm.MatchPersisted = true
}

// --- In-memory fallback helpers (used only when st.DB == nil in unit tests) ---

func (m *RoomManager) createMemGuest(displayName string) *mgmodel.GuestProfileDoc {
	doc, _ := mgmodel.CreateGuestProfile(context.Background(), nil, displayName)
	m.memMu.Lock()
	m.memGuests[doc.ID] = doc
	m.memMu.Unlock()
	return doc
}

func (m *RoomManager) getMemGuest(id uuid.UUID) *mgmodel.GuestProfileDoc {
	m.memMu.RLock()
	doc := m.memGuests[id]
	m.memMu.RUnlock()
	if doc == nil {
		return nil
	}
	cp := *doc
	return &cp
}

func (m *RoomManager) updateMemGuestName(id uuid.UUID, cleanName string) *mgmodel.GuestProfileDoc {
	m.memMu.Lock()
	defer m.memMu.Unlock()
	doc, ok := m.memGuests[id]
	if !ok {
		return nil
	}
	doc.DisplayName = cleanName
	doc.UpdatedAt = time.Now().UTC()
	key := "guest:" + id.String()
	if row, exists := m.memLB[key]; exists {
		row.entry.DisplayName = cleanName
	}
	cp := *doc
	return &cp
}

func (m *RoomManager) claimMemGuestToUser(guestID uuid.UUID, reg CallerIdentity) (int, *apperr.AppError) {
	m.memMu.Lock()
	defer m.memMu.Unlock()
	doc, ok := m.memGuests[guestID]
	if !ok {
		return 0, apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phiên khách để liên kết")
	}
	if doc.ClaimedByUserID != nil && *doc.ClaimedByUserID != reg.PlayerID {
		return 0, apperr.StatusMessage(http.StatusConflict, "Phiên khách này đã được liên kết với tài khoản khác")
	}
	uid := reg.PlayerID
	doc.ClaimedByUserID = &uid
	doc.UpdatedAt = time.Now().UTC()

	gKey := "guest:" + guestID.String()
	uKey := "user:" + reg.PlayerID.String()
	merged := 0
	if gRow, exists := m.memLB[gKey]; exists {
		merged = gRow.entry.GamesPlayed
		if uRow, hasU := m.memLB[uKey]; hasU {
			uRow.entry.ELO = weightedMergeELO(uRow.entry.ELO, uRow.entry.GamesPlayed, gRow.entry.ELO, gRow.entry.GamesPlayed, monopoly.MinELO)
			uRow.officialELO = weightedMergeELO(uRow.officialELO, uRow.entry.OfficialGamesPlayed, gRow.officialELO, gRow.entry.OfficialGamesPlayed, monopoly.MinELO)
			if gRow.entry.PeakElo > uRow.entry.PeakElo {
				uRow.entry.PeakElo = gRow.entry.PeakElo
			}
			if uRow.entry.ELO > uRow.entry.PeakElo {
				uRow.entry.PeakElo = uRow.entry.ELO
			}
			uRow.entry.GamesPlayed += gRow.entry.GamesPlayed
			uRow.entry.OfficialGamesPlayed += gRow.entry.OfficialGamesPlayed
			uRow.entry.Wins += gRow.entry.Wins
			uRow.entry.Losses += gRow.entry.Losses
			uRow.officialWins += gRow.officialWins
			uRow.entry.TotalScore += gRow.entry.TotalScore
			if gRow.entry.BestScore > uRow.entry.BestScore {
				uRow.entry.BestScore = gRow.entry.BestScore
			}
			if gRow.officialBestScore > uRow.officialBestScore {
				uRow.officialBestScore = gRow.officialBestScore
			}
			if gRow.entry.PeakNetWorth > uRow.entry.PeakNetWorth {
				uRow.entry.PeakNetWorth = gRow.entry.PeakNetWorth
			}
			if gRow.officialPeakNetWorth > uRow.officialPeakNetWorth {
				uRow.officialPeakNetWorth = gRow.officialPeakNetWorth
			}
			if gRow.entry.BestStreak > uRow.entry.BestStreak {
				uRow.entry.BestStreak = gRow.entry.BestStreak
			}
			uRow.entry.WinRate = math.Round((float64(uRow.entry.Wins)/float64(uRow.entry.GamesPlayed))*1000) / 10
		} else {
			moved := *gRow
			moved.entry.PlayerType = "user"
			moved.entry.PlayerID = reg.PlayerID.String()
			moved.entry.DisplayName = reg.DisplayName
			moved.entry.Username = optStringPtr(reg.Username)
			moved.entry.AvatarURL = optStringPtr(reg.AvatarURL)
			m.memLB[uKey] = &moved
		}
		delete(m.memLB, gKey)
	}
	if hist := m.memHistory[gKey]; len(hist) > 0 {
		m.memHistory[uKey] = append(hist, m.memHistory[uKey]...)
		delete(m.memHistory, gKey)
		if merged < len(hist) {
			merged = len(hist)
		}
	}
	return merged, nil
}

func (m *RoomManager) recordMemMatch(rec mgmodel.MatchRecordInput) {
	m.memMu.Lock()
	defer m.memMu.Unlock()
	finishedISO := formatTimeISO(rec.FinishedAt)
	for _, pl := range rec.Players {
		if (pl.PlayerType != "user" && pl.PlayerType != "guest") || pl.PlayerID == nil {
			continue
		}
		key := pl.PlayerType + ":" + pl.PlayerID.String()
		row, ok := m.memLB[key]
		if !ok {
			row = &memLeaderboardRow{
				entry: mgmodel.LeaderboardEntry{
					PlayerType:  pl.PlayerType,
					PlayerID:    pl.PlayerID.String(),
					DisplayName: pl.DisplayName,
					Username:    optStringPtr(pl.Username),
					AvatarURL:   optStringPtr(pl.AvatarURL),
					AvatarSeed:  optStringPtr(pl.AvatarSeed),
					ELO:         1200,
					PeakElo:     1200,
				},
				officialELO: 1200,
			}
			m.memLB[key] = row
		}
		row.entry.DisplayName = pl.DisplayName
		row.entry.ELO += pl.EloDelta
		if row.entry.ELO < monopoly.MinELO {
			row.entry.ELO = monopoly.MinELO
		}
		if row.entry.ELO > row.entry.PeakElo {
			row.entry.PeakElo = row.entry.ELO
		}
		row.entry.GamesPlayed++
		if rec.RuleMode == "official" {
			row.entry.OfficialGamesPlayed++
			row.officialELO += pl.EloDelta
			if row.officialELO < monopoly.MinELO {
				row.officialELO = monopoly.MinELO
			}
			if row.officialELO > row.entry.PeakElo {
				row.entry.PeakElo = row.officialELO
			}
			if pl.Placement == 1 {
				row.officialWins++
			}
			if pl.Score > row.officialBestScore {
				row.officialBestScore = pl.Score
			}
			if pl.NetWorth > row.officialPeakNetWorth {
				row.officialPeakNetWorth = pl.NetWorth
			}
		}
		if pl.Placement == 1 {
			row.entry.Wins++
			row.entry.CurrentStreak++
			if row.entry.CurrentStreak > row.entry.BestStreak {
				row.entry.BestStreak = row.entry.CurrentStreak
			}
			if rec.TotalTurns > 0 && (row.entry.BestTurnWin == nil || rec.TotalTurns < *row.entry.BestTurnWin) {
				t := rec.TotalTurns
				row.entry.BestTurnWin = &t
			}
		} else {
			row.entry.Losses++
			row.entry.CurrentStreak = 0
		}
		if pl.Score > row.entry.BestScore {
			row.entry.BestScore = pl.Score
		}
		row.entry.TotalScore += int64(pl.Score)
		if pl.NetWorth > row.entry.PeakNetWorth {
			row.entry.PeakNetWorth = pl.NetWorth
		}
		row.entry.BankruptciesInflicted += pl.BankruptciesInflicted
		row.entry.WinRate = math.Round((float64(row.entry.Wins)/float64(row.entry.GamesPlayed))*1000) / 10
		row.entry.LastPlayedAt = &finishedISO

		bd := rec.BotDifficulty
		m.memHistory[key] = append([]mgmodel.MatchHistoryItem{{
			MatchID:          rec.MatchID.String(),
			RoomCode:         rec.RoomCode,
			Mode:             rec.Mode,
			RuleMode:         rec.RuleMode,
			BotDifficulty:    &bd,
			WinnerName:       rec.WinnerName,
			WinnerPlayerType: rec.WinnerPlayerType,
			TotalTurns:       rec.TotalTurns,
			DurationSeconds:  rec.DurationSeconds,
			MyPlacement:      pl.Placement,
			MyScore:          pl.Score,
			MyNetWorth:       pl.NetWorth,
			MyEloDelta:       pl.EloDelta,
			MyTokenID:        pl.TokenID,
			FinishedAt:       finishedISO,
		}}, m.memHistory[key]...)
	}
}

func (m *RoomManager) queryMemLeaderboard(params mgmodel.LeaderboardQuery, caller *CallerIdentity) mgmodel.LeaderboardResponse {
	p := params.Normalize()
	searchLower := strings.ToLower(p.Search)
	m.memMu.RLock()
	allEligible := make([]mgmodel.LeaderboardEntry, 0, len(m.memLB))
	for key, r := range m.memLB {
		e := r.entry
		if p.RuleMode == "official" {
			if e.OfficialGamesPlayed <= 0 {
				continue
			}
			e.ELO = r.officialELO
			e.BestScore = r.officialBestScore
			e.Wins = r.officialWins
			e.PeakNetWorth = r.officialPeakNetWorth
			e.GamesPlayed = e.OfficialGamesPlayed
			e.Losses = e.GamesPlayed - e.Wins
			if e.Losses < 0 {
				e.Losses = 0
			}
			e.WinRate = math.Round((float64(e.Wins)/float64(e.GamesPlayed))*1000) / 10
		}
		if e.PeakElo < e.ELO {
			e.PeakElo = e.ELO
		}
		e.RankTier = mgmodel.ComputeRankTier(e.ELO)
		if p.Filter == "registered" && e.PlayerType != "user" {
			continue
		}
		if p.Filter == "guest" && e.PlayerType != "guest" {
			continue
		}
		if p.Mode != "all" {
			hasMode := false
			for _, h := range m.memHistory[key] {
				if h.Mode == p.Mode || (p.Mode == "online_pvp" && h.Mode == "online") {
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
		case "best_score":
			if a.BestScore != b.BestScore {
				return a.BestScore > b.BestScore
			}
		case "wins":
			if a.Wins != b.Wins {
				return a.Wins > b.Wins
			}
		case "peak_net_worth":
			if a.PeakNetWorth != b.PeakNetWorth {
				return a.PeakNetWorth > b.PeakNetWorth
			}
		case "best_streak":
			if a.BestStreak != b.BestStreak {
				return a.BestStreak > b.BestStreak
			}
		}
		if a.ELO != b.ELO {
			return a.ELO > b.ELO
		}
		if a.BestScore != b.BestScore {
			return a.BestScore > b.BestScore
		}
		return a.PlayerID < b.PlayerID
	})

	var myEntry *mgmodel.LeaderboardEntry
	rows := make([]mgmodel.LeaderboardEntry, 0, len(allEligible))
	for idx := range allEligible {
		allEligible[idx].Rank = idx + 1
		if caller != nil && allEligible[idx].PlayerType == caller.PlayerType && allEligible[idx].PlayerID == caller.PlayerID.String() {
			cp := allEligible[idx]
			myEntry = &cp
		}
		if searchLower != "" {
			nameMatch := strings.Contains(strings.ToLower(allEligible[idx].DisplayName), searchLower)
			userMatch := allEligible[idx].Username != nil && strings.Contains(strings.ToLower(*allEligible[idx].Username), searchLower)
			if !nameMatch && !userMatch {
				continue
			}
		}
		rows = append(rows, allEligible[idx])
	}

	total := len(rows)
	start := p.Offset
	if start > total {
		start = total
	}
	end := start + p.Limit
	if end > total {
		end = total
	}
	return mgmodel.LeaderboardResponse{
		Entries:  rows[start:end],
		Total:    total,
		Limit:    p.Limit,
		Offset:   p.Offset,
		Filter:   p.Filter,
		RuleMode: p.RuleMode,
		Mode:     p.Mode,
		Sort:     p.Sort,
		Search:   p.Search,
		MyEntry:  myEntry,
	}
}
