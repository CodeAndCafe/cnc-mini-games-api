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
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/redisclient"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

var gunnyBotNames = []string{
	"Xạ Thủ Gà Rừng",
	"Thần Công Bão Lửa",
	"Cung Thủ Tuyết Sơn",
	"Kỵ Sĩ Pháo Đài",
}

type gunnyRoom struct {
	mu                    sync.Mutex
	ID                    uuid.UUID
	Code                  string
	Name                  string
	HostActorID           string
	Status                string // "waiting" | "playing" | "finished"
	Mode                  gunny.GameMode
	PvPFormat             gunny.PvPFormat
	PvEMode               gunny.PvEMode
	BossRushCount         int
	AllyBotCount          int
	MapID                 gunny.MapID
	BossID                gunny.BossID
	MaxPlayers            int
	IsPrivate             bool
	IsSoloAI              bool
	Password              string
	BotDifficulty         gunny.BotDifficulty
	Players               []GunnyRoomPlayerSummaryDTO
	Game                  *gunny.GameState
	RematchRoomID         *uuid.UUID
	VerifiedResult        *verifier.VerifiedMatchResult
	Version               int64
	MatchPersisted        bool
	presence              roomPresence
	disconnectedBotOrigin map[string]gunny.PlayerType
	closed                bool
	closedReason          string
	CreatedAt             time.Time
	StartedAt             time.Time
	TurnStartedAt         time.Time
	TurnVisibleAt         time.Time
	UpdatedAt             time.Time
	FinishedAt            *time.Time
}

func (rm *gunnyRoom) snapshotLocked(callerID string) GunnyRoomSnapshotDTO {
	players := make([]GunnyRoomPlayerSummaryDTO, len(rm.Players))
	copy(players, rm.Players)
	var gs *GunnyGameStateDTO
	if rm.Game != nil {
		gs = buildGunnyGameStateDTO(rm, rm.Game, callerID)
	}
	var myID *string
	if callerID != "" {
		for _, p := range rm.Players {
			if p.ID == callerID && (!p.IsBot || rm.isDisconnectedBotTakeoverLocked(callerID)) {
				cp := callerID
				myID = &cp
				break
			}
		}
	}
	roomName := rm.Name
	if roomName == "" {
		roomName = fmt.Sprintf("Đấu Trường Gunny %s", rm.Code)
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
	return GunnyRoomSnapshotDTO{
		ID:             rm.ID.String(),
		RoomCode:       rm.Code,
		Name:           roomName,
		Status:         rm.Status,
		Mode:           rm.Mode,
		PvPFormat:      rm.PvPFormat,
		PvEMode:        rm.PvEMode,
		BossRushCount:  rm.BossRushCount,
		AllyBotCount:   rm.AllyBotCount,
		MapID:          rm.MapID,
		BossID:         rm.BossID,
		MaxPlayers:     rm.MaxPlayers,
		BotDifficulty:  rm.BotDifficulty,
		IsPrivate:      rm.IsPrivate,
		HasPassword:    rm.Password != "",
		HostActorID:    rm.HostActorID,
		IsHost:         callerID != "" && rm.HostActorID == callerID,
		MyActorID:      myID,
		Players:        players,
		GameState:      gs,
		RematchRoomID:  rematchID,
		VerifiedResult: verifiedCopy,
		Version:        rm.Version,
		CreatedAt:      formatTimeISO(rm.CreatedAt),
		UpdatedAt:      formatTimeISO(rm.UpdatedAt),
	}
}

type memGunnyLBRow struct {
	entry mgmodel.GunnyLeaderboardEntry
}

// GunnyRoomManager coordinates active Gunny II rooms and provides in-memory fallback
// persistence when st.DB is nil (unit tests).
type GunnyRoomManager struct {
	roomIndex[*gunnyRoom]

	memMu      sync.RWMutex
	memLB      map[string]*memGunnyLBRow // key: playerType + ":" + playerID
	memHistory map[string][]mgmodel.GunnyMatchHistoryItem
}

func newGunnyRoomManager() *GunnyRoomManager {
	return &GunnyRoomManager{
		roomIndex:  newRoomIndex[*gunnyRoom](),
		memLB:      make(map[string]*memGunnyLBRow),
		memHistory: make(map[string][]mgmodel.GunnyMatchHistoryItem),
	}
}

var gunnyManagersByState sync.Map // map[*state.AppState]*GunnyRoomManager

func gunnyManagerForState(st *state.AppState) *GunnyRoomManager {
	if val, ok := gunnyManagersByState.Load(st); ok {
		return val.(*GunnyRoomManager)
	}
	fresh := newGunnyRoomManager()
	actual, _ := gunnyManagersByState.LoadOrStore(st, fresh)
	return actual.(*GunnyRoomManager)
}

func (m *GunnyRoomManager) getRoom(idOrCode string) *gunnyRoom {
	rm, _ := m.roomIndex.get(idOrCode)
	return rm
}

func (m *GunnyRoomManager) deleteRoom(rm *gunnyRoom) {
	if rm == nil {
		return
	}
	m.roomIndex.delete(rm.ID, rm.Code)
}

func (m *GunnyRoomManager) listPublicRooms(caller *CallerIdentity) []GunnyRoomSnapshotDTO {
	m.mu.RLock()
	rooms := make([]*gunnyRoom, 0, len(m.byID))
	for _, rm := range m.byID {
		rooms = append(rooms, rm)
	}
	m.mu.RUnlock()

	callerID := ""
	if caller != nil {
		callerID = caller.PlayerID.String()
	}

	out := make([]GunnyRoomSnapshotDTO, 0, len(rooms))
	for _, rm := range rooms {
		rm.mu.Lock()
		if rm.closed {
			rm.mu.Unlock()
			continue
		}
		include := false
		if rm.Status == "waiting" && !rm.IsPrivate && !rm.IsSoloAI && rm.Mode != gunny.ModeSoloPvP {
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
		rm.mu.Unlock()
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

func (m *GunnyRoomManager) sweepExpired(now time.Time) {
	m.sweepExpiredWithState(nil, now)
}

func balancedGunnyTeam(players []GunnyRoomPlayerSummaryDTO, mode gunny.GameMode, pvpFormat gunny.PvPFormat) int {
	if mode == gunny.ModeBossRaid {
		return 1
	}
	if pvpFormat == gunny.PvPFormatFFA {
		used := make(map[int]bool, 4)
		for _, p := range players {
			if p.Team >= 1 && p.Team <= 4 {
				used[p.Team] = true
			}
		}
		for t := 1; t <= 4; t++ {
			if !used[t] {
				return t
			}
		}
		return (len(players) % 4) + 1
	}
	t1, t2 := 0, 0
	for _, p := range players {
		if p.Team == 2 {
			t2++
		} else {
			t1++
		}
	}
	if t2 < t1 {
		return 2
	}
	return 1
}

func appendGunnyBotsLocked(rm *gunnyRoom, targetTotal int) {
	botIdx := 0
	for _, p := range rm.Players {
		if p.IsBot {
			botIdx++
		}
	}
	for len(rm.Players) < targetTotal && len(rm.Players) < rm.MaxPlayers {
		team := balancedGunnyTeam(rm.Players, rm.Mode, rm.PvPFormat)
		wID := gunny.OrderedWeaponIDs[(botIdx+2)%len(gunny.OrderedWeaponIDs)]
		aID := gunny.OrderedAvatarIDs[(botIdx+1)%len(gunny.OrderedAvatarIDs)]
		name := gunnyBotNames[botIdx%len(gunnyBotNames)]
		botIdx++
		rm.Players = append(rm.Players, GunnyRoomPlayerSummaryDTO{
			ID:            fmt.Sprintf("gbot_%s_%d", rm.Code, botIdx),
			PlayerType:    gunny.PlayerTypeBot,
			PlayerID:      nil,
			DisplayName:   name,
			Team:          team,
			WeaponID:      wID,
			AvatarID:      aID,
			IsHost:        false,
			IsBot:         true,
			BotDifficulty: rm.BotDifficulty,
			Ready:         true,
			Connected:     true,
		})
	}
}

func startGunnyGameLocked(ctx context.Context, st *state.AppState, rm *gunnyRoom) *apperr.AppError {
	if rm.Mode != gunny.ModeBossRaid && len(rm.Players) < 2 {
		return apperr.StatusMessage(http.StatusBadRequest, "Cần ít nhất 2 xạ thủ để bắt đầu trận đấu")
	}
	if len(rm.Players) < 1 {
		return apperr.StatusMessage(http.StatusBadRequest, "Cần ít nhất 1 xạ thủ để bắt đầu")
	}

	var eloKeys []mgmodel.PlayerKey
	for _, pl := range rm.Players {
		if !pl.IsBot {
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
		eloMap = mgmodel.LookupGunnyPlayerELOs(ctx, st.DB, eloKeys)
	}

	cfgs := make([]gunny.PlayerConfig, len(rm.Players))
	for i, pl := range rm.Players {
		curELO := 0
		if !pl.IsBot {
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
		cfgs[i] = gunny.PlayerConfig{
			ID:            pl.ID,
			PlayerType:    pl.PlayerType,
			DisplayName:   pl.DisplayName,
			Username:      uname,
			AvatarURL:     avURL,
			AvatarSeed:    avSeed,
			Team:          pl.Team,
			IsBot:         pl.IsBot,
			BotDifficulty: pl.BotDifficulty,
			WeaponID:      pl.WeaponID,
			AvatarID:      pl.AvatarID,
			CurrentELO:    curELO,
		}
	}

	now := time.Now().UTC()
	game, err := gunny.NewGame(gunny.NewGameConfig{
		GameID:        base.GenerateUUID().String(),
		RoomCode:      rm.Code,
		Mode:          rm.Mode,
		PvPFormat:     rm.PvPFormat,
		PvEMode:       rm.PvEMode,
		BossRushCount: rm.BossRushCount,
		MapID:         rm.MapID,
		BossID:        rm.BossID,
		BotDifficulty: rm.BotDifficulty,
		Seed:          now.UnixNano(),
		Players:       cfgs,
	})
	if err != nil {
		return apperr.BadRequest(err.Error())
	}

	rm.Game = game
	rm.Status = "playing"
	rm.StartedAt = now
	rm.TurnVisibleAt = now.Add(gunnyArenaLoadTime)
	rm.beginTurnLocked(now)
	rm.UpdatedAt = now
	rm.touchAllHumansLocked(now)
	rm.Version++
	return nil
}

// publishGunnyRoomUpdate emits a lightweight zero-secret wake-up trigger so each SSE
// subscriber projects its own stealth-filtered snapshot under lock.
func publishGunnyRoomUpdate(st *state.AppState, snap GunnyRoomSnapshotDTO) {
	roomUUID, err := uuid.Parse(snap.ID)
	if err != nil {
		return
	}
	publishMinigameWakeup(st, roomUUID, snap.Version, "state_update", "")
}

func persistCompletedGunnyMatchIfNeeded(ctx context.Context, st *state.AppState, mgr *GunnyRoomManager, rm *gunnyRoom) {
	if rm.Game == nil || rm.Game.Phase != gunny.PhaseGameOver {
		return
	}
	now := time.Now().UTC()
	if rm.FinishedAt == nil {
		rm.FinishedAt = &now
		rm.touchAllHumansLocked(now)
	}
	rm.Status = "finished"
	rm.UpdatedAt = now

	durationSec := formatGunnyDurationSecs(rm.StartedAt, *rm.FinishedAt)
	if rm.VerifiedResult == nil {
		vr := verifier.VerifyGunny(rm.Game, durationSec, *rm.FinishedAt)
		rm.VerifiedResult = &vr
	}
	if rm.MatchPersisted {
		return
	}
	if !rm.VerifiedResult.IntegrityPassed {
		slog.Warn("Skipping Gunny leaderboard persistence due to verification violations",
			"matchId", rm.Game.ID, "violations", rm.VerifiedResult.Violations)
		rm.MatchPersisted = true
		return
	}

	matchID, err := uuid.Parse(rm.Game.ID)
	if err != nil {
		matchID = base.GenerateUUID()
	}
	verifiedBytes, _ := json.Marshal(rm.VerifiedResult)

	winnerType := ""
	var winnerID *uuid.UUID
	winnerName := ""
	if rm.Game.WinnerTeam != 0 && len(rm.Game.FinalStandings) > 0 {
		top := rm.Game.FinalStandings[0]
		if top.Team == rm.Game.WinnerTeam {
			winnerType = string(top.PlayerType)
			winnerName = top.DisplayName
			if !top.IsBot {
				if uid, uErr := uuid.Parse(top.PlayerID); uErr == nil {
					winnerID = &uid
				}
			}
		}
	}

	players := make([]mgmodel.GunnyMatchPlayerInput, len(rm.Game.FinalStandings))
	for i, s := range rm.Game.FinalStandings {
		var pid *uuid.UUID
		if !s.IsBot {
			if uid, uErr := uuid.Parse(s.PlayerID); uErr == nil {
				pid = &uid
			}
		}
		players[i] = mgmodel.GunnyMatchPlayerInput{
			PlayerType:  string(s.PlayerType),
			PlayerID:    pid,
			DisplayName: s.DisplayName,
			Username:    s.Username,
			AvatarURL:   s.AvatarURL,
			AvatarSeed:  s.AvatarSeed,
			Team:        s.Team,
			WeaponID:    string(s.WeaponID),
			AvatarID:    string(s.AvatarID),
			Placement:   s.Placement,
			DamageDealt: s.DamageDealt,
			Kills:       s.Kills,
			PitKOs:      s.PitKOs,
			BestHit:     s.BestHit,
			BossKilled:  s.BossKilled,
			Score:       s.Score,
			EloDelta:    s.EloDelta,
			IsBot:       s.IsBot,
		}
	}

	persistedBossID := rm.BossID
	if rm.Game != nil && rm.Game.BossID != "" {
		persistedBossID = rm.Game.BossID
	}
	rec := mgmodel.GunnyMatchRecordInput{
		MatchID:            matchID,
		RoomCode:           rm.Code,
		Mode:               string(rm.Mode),
		PvEMode:            string(rm.PvEMode),
		PvPFormat:          string(rm.PvPFormat),
		MapID:              string(rm.MapID),
		BossID:             string(persistedBossID),
		BotDifficulty:      string(rm.BotDifficulty),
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
		if persistErr := mgmodel.RecordCompletedGunnyMatch(ctx, st.DB, rec); persistErr != nil {
			slog.Error("Failed persisting completed Gunny match; will allow retry",
				"matchId", rec.MatchID, "error", persistErr.Message)
			return
		}
		rm.MatchPersisted = true
		bumpGameLeaderboardVersion(ctx, st, redisclient.KeyMinigameGunnyLeaderboardVersion)
		return
	}
	mgr.recordMemGunnyMatch(rec)
	rm.MatchPersisted = true
}

// --- In-memory fallback helpers (used when st.DB == nil in unit tests) ---

func (m *GunnyRoomManager) updateMemGunnyGuestName(id uuid.UUID, cleanName string) {
	m.memMu.Lock()
	defer m.memMu.Unlock()
	key := "guest:" + id.String()
	if row, exists := m.memLB[key]; exists {
		row.entry.DisplayName = cleanName
	}
}

func (m *GunnyRoomManager) claimMemGunnyGuestToUser(guestID uuid.UUID, reg CallerIdentity) int {
	m.memMu.Lock()
	defer m.memMu.Unlock()

	gKey := "guest:" + guestID.String()
	uKey := "user:" + reg.PlayerID.String()
	merged := 0

	if gRow, exists := m.memLB[gKey]; exists {
		merged = gRow.entry.GamesPlayed
		if uRow, hasU := m.memLB[uKey]; hasU {
			uRow.entry.EloRating = weightedMergeELO(uRow.entry.EloRating, uRow.entry.GamesPlayed, gRow.entry.EloRating, gRow.entry.GamesPlayed, gunny.MinELO)
			if gRow.entry.PeakElo > uRow.entry.PeakElo {
				uRow.entry.PeakElo = gRow.entry.PeakElo
			}
			if uRow.entry.EloRating > uRow.entry.PeakElo {
				uRow.entry.PeakElo = uRow.entry.EloRating
			}
			uRow.entry.GamesPlayed += gRow.entry.GamesPlayed
			uRow.entry.Wins += gRow.entry.Wins
			uRow.entry.Losses += gRow.entry.Losses
			uRow.entry.BossClears += gRow.entry.BossClears
			uRow.entry.TotalKills += gRow.entry.TotalKills
			uRow.entry.PvPWins += gRow.entry.PvPWins
			uRow.entry.BossRushClears += gRow.entry.BossRushClears
			uRow.entry.TotalDamage += gRow.entry.TotalDamage
			uRow.entry.PitKOs += gRow.entry.PitKOs
			if gRow.entry.BestHit > uRow.entry.BestHit {
				uRow.entry.BestHit = gRow.entry.BestHit
			}
			if gRow.entry.BestScore > uRow.entry.BestScore {
				uRow.entry.BestScore = gRow.entry.BestScore
			}
			if gRow.entry.BestStreak > uRow.entry.BestStreak {
				uRow.entry.BestStreak = gRow.entry.BestStreak
			}
			if uRow.entry.GamesPlayed > 0 {
				uRow.entry.WinRate = math.Round((float64(uRow.entry.Wins)/float64(uRow.entry.GamesPlayed))*1000) / 10
			}
		} else {
			moved := gRow.entry
			moved.PlayerType = "user"
			moved.PlayerID = reg.PlayerID.String()
			moved.DisplayName = reg.DisplayName
			moved.Username = optStringPtr(reg.Username)
			moved.AvatarURL = optStringPtr(reg.AvatarURL)
			m.memLB[uKey] = &memGunnyLBRow{entry: moved}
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
	return merged
}

func (m *GunnyRoomManager) recordMemGunnyMatch(rec mgmodel.GunnyMatchRecordInput) {
	m.memMu.Lock()
	defer m.memMu.Unlock()
	finishedISO := formatTimeISO(rec.FinishedAt)
	for _, pl := range rec.Players {
		if pl.IsBot || (pl.PlayerType != "user" && pl.PlayerType != "guest") || pl.PlayerID == nil {
			continue
		}
		key := pl.PlayerType + ":" + pl.PlayerID.String()
		row, ok := m.memLB[key]
		if !ok {
			row = &memGunnyLBRow{
				entry: mgmodel.GunnyLeaderboardEntry{
					PlayerType:  pl.PlayerType,
					PlayerID:    pl.PlayerID.String(),
					DisplayName: pl.DisplayName,
					Username:    optStringPtr(pl.Username),
					AvatarURL:   optStringPtr(pl.AvatarURL),
					AvatarSeed:  optStringPtr(pl.AvatarSeed),
					EloRating:   gunny.DefaultInitialELO,
					PeakElo:     gunny.DefaultInitialELO,
				},
			}
			m.memLB[key] = row
		}
		row.entry.DisplayName = pl.DisplayName
		row.entry.EloRating += pl.EloDelta
		if row.entry.EloRating < gunny.MinELO {
			row.entry.EloRating = gunny.MinELO
		}
		if row.entry.EloRating > row.entry.PeakElo {
			row.entry.PeakElo = row.entry.EloRating
		}
		row.entry.GamesPlayed++
		if pl.Placement == 1 {
			row.entry.Wins++
			row.entry.CurrentStreak++
			if row.entry.CurrentStreak > row.entry.BestStreak {
				row.entry.BestStreak = row.entry.CurrentStreak
			}
			if rec.Mode == "solo_pvp" || rec.Mode == "online_pvp" {
				row.entry.PvPWins++
			}
			if rec.PvEMode == "boss_rush" {
				row.entry.BossRushClears++
			}
		} else {
			row.entry.Losses++
			row.entry.CurrentStreak = 0
		}
		if pl.BossKilled {
			row.entry.BossClears++
		}
		row.entry.TotalKills += pl.Kills
		row.entry.TotalDamage += int64(pl.DamageDealt)
		row.entry.PitKOs += pl.PitKOs
		if pl.BestHit > row.entry.BestHit {
			row.entry.BestHit = pl.BestHit
		}
		if pl.Score > row.entry.BestScore {
			row.entry.BestScore = pl.Score
		}
		row.entry.WinRate = math.Round((float64(row.entry.Wins)/float64(row.entry.GamesPlayed))*1000) / 10
		row.entry.LastPlayedAt = &finishedISO

		var bossPtr *string
		if rec.BossID != "" {
			b := rec.BossID
			bossPtr = &b
		}
		var pvePtr *string
		if rec.PvEMode != "" {
			pm := rec.PvEMode
			pvePtr = &pm
		}
		var fmtPtr *string
		if rec.PvPFormat != "" {
			pf := rec.PvPFormat
			fmtPtr = &pf
		}
		bd := rec.BotDifficulty
		m.memHistory[key] = append([]mgmodel.GunnyMatchHistoryItem{{
			ID:               rec.MatchID.String(),
			MatchID:          rec.MatchID.String(),
			RoomCode:         rec.RoomCode,
			Mode:             rec.Mode,
			PvEMode:          pvePtr,
			PvPFormat:        fmtPtr,
			MapID:            rec.MapID,
			BossID:           bossPtr,
			BotDifficulty:    &bd,
			WinnerName:       rec.WinnerName,
			WinnerPlayerType: rec.WinnerPlayerType,
			Won:              pl.Placement == 1,
			TotalTurns:       rec.TotalTurns,
			DurationSeconds:  rec.DurationSeconds,
			Team:             pl.Team,
			WeaponID:         pl.WeaponID,
			AvatarID:         pl.AvatarID,
			Placement:        pl.Placement,
			DamageDealt:      pl.DamageDealt,
			Kills:            pl.Kills,
			PitKOs:           pl.PitKOs,
			BossKilled:       pl.BossKilled,
			Score:            pl.Score,
			EloDelta:         pl.EloDelta,
			FinishedAt:       finishedISO,
		}}, m.memHistory[key]...)
	}
}

func gunnyHistoryMatchesMode(h mgmodel.GunnyMatchHistoryItem, mode string) bool {
	switch mode {
	case "solo_pvp", "online_pvp", "boss_raid":
		return h.Mode == mode
	case "boss_rush", "nightmare", "chaos_mutator", "timed_raid":
		return h.PvEMode != nil && *h.PvEMode == mode
	case "pvp_2v2":
		if h.Mode != "solo_pvp" && h.Mode != "online_pvp" {
			return false
		}
		return h.PvPFormat != nil && (*h.PvPFormat == "teams" || *h.PvPFormat == "2v2" || *h.PvPFormat == "pvp_2v2")
	case "pvp_4p_ffa":
		if h.Mode != "solo_pvp" && h.Mode != "online_pvp" {
			return false
		}
		return h.PvPFormat != nil && (*h.PvPFormat == "ffa" || *h.PvPFormat == "4p_ffa" || *h.PvPFormat == "pvp_4p_ffa")
	default:
		return true
	}
}

func (m *GunnyRoomManager) queryMemGunnyLeaderboard(params mgmodel.GunnyLeaderboardQuery, caller *CallerIdentity) mgmodel.GunnyLeaderboardResponse {
	p := params.Normalize()
	searchLower := strings.ToLower(p.Search)
	m.memMu.RLock()
	allEligible := make([]mgmodel.GunnyLeaderboardEntry, 0, len(m.memLB))
	for key, r := range m.memLB {
		e := r.entry
		if e.PeakElo < e.EloRating {
			e.PeakElo = e.EloRating
		}
		e.RankTier = mgmodel.ComputeRankTier(e.EloRating)
		if p.Filter == "member" && e.PlayerType != "user" {
			continue
		}
		if p.Filter == "guest" && e.PlayerType != "guest" {
			continue
		}
		if p.Mode != "all" {
			hasMode := false
			for _, h := range m.memHistory[key] {
				if gunnyHistoryMatchesMode(h, p.Mode) {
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
		case "boss_clears":
			if a.BossClears != b.BossClears {
				return a.BossClears > b.BossClears
			}
		case "pit_kos":
			if a.PitKOs != b.PitKOs {
				return a.PitKOs > b.PitKOs
			}
		case "best_score":
			if a.BestScore != b.BestScore {
				return a.BestScore > b.BestScore
			}
		case "total_kills":
			if a.TotalKills != b.TotalKills {
				return a.TotalKills > b.TotalKills
			}
		case "best_streak":
			if a.BestStreak != b.BestStreak {
				return a.BestStreak > b.BestStreak
			}
		}
		if a.EloRating != b.EloRating {
			return a.EloRating > b.EloRating
		}
		if a.BestScore != b.BestScore {
			return a.BestScore > b.BestScore
		}
		return a.PlayerID < b.PlayerID
	})

	var myEntry *mgmodel.GunnyLeaderboardEntry
	rows := make([]mgmodel.GunnyLeaderboardEntry, 0, len(allEligible))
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
	return mgmodel.GunnyLeaderboardResponse{
		Entries: rows[start:end],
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
