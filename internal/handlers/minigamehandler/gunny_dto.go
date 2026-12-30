package minigamehandler

import (
	"math"
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
)

// GunnyRoomPlayerSummaryDTO matches web/mobile GunnyRoomPlayerSummary wire contracts.
type GunnyRoomPlayerSummaryDTO struct {
	ID            string              `json:"id"`
	PlayerType    gunny.PlayerType    `json:"playerType"`
	PlayerID      *string             `json:"playerId"`
	DisplayName   string              `json:"displayName"`
	Username      *string             `json:"username,omitempty"`
	AvatarURL     *string             `json:"avatarUrl,omitempty"`
	AvatarSeed    *string             `json:"avatarSeed,omitempty"`
	Team          int                 `json:"team"`
	WeaponID      gunny.WeaponID      `json:"weaponId"`
	AvatarID      gunny.AvatarID      `json:"avatarId"`
	IsHost        bool                `json:"isHost"`
	IsBot         bool                `json:"isBot"`
	BotDifficulty gunny.BotDifficulty `json:"botDifficulty,omitempty"`
	Ready         bool                `json:"ready"`
	Connected     bool                `json:"connected"`
	IsBotTakeover bool                `json:"isBotTakeover,omitempty"`
}

// GunnyActorStatusesDTO matches web/mobile GunnyActorStatuses wire schema.
type GunnyActorStatusesDTO struct {
	FrozenTurns     int `json:"frozenTurns"`
	HideTurns       int `json:"hideTurns"`
	NoHoleTurns     int `json:"noHoleTurns"`
	BurnTurns       int `json:"burnTurns"`
	BurnDamage      int `json:"burnDamage"`
	SealTurns       int `json:"sealTurns"`
	FatigueTurns    int `json:"fatigueTurns"`
	ArmorBuffTurns  int `json:"armorBuffTurns"`
	VulnerableTurns int `json:"vulnerableTurns,omitempty"`
}

// GunnyTurnBuffsDTO matches web/mobile GunnyTurnBuffs wire schema.
type GunnyTurnBuffsDTO struct {
	ShootCount    int            `json:"shootCount"`
	BallCount     int            `json:"ballCount"`
	DamagePlus    float64        `json:"damagePlus"`
	ShootMinus    float64        `json:"shootMinus"`
	ControlBall   bool           `json:"controlBall"`
	IgnoreArmor   bool           `json:"ignoreArmor"`
	BallMode      string         `json:"ballMode"` // "normal" | "fly" | "frost" | "pow"
	UsedItems     []gunny.ItemID `json:"usedItems"`
	UsedItemDelay int            `json:"usedItemDelay"`
}

// GunnyActorStateDTO matches web/mobile GunnyActorState wire schema 100%.
type GunnyActorStateDTO struct {
	ID                  string                `json:"id"`
	PlayerType          string                `json:"playerType"` // "user" | "guest" | "bot" | "boss" | "minion"
	PlayerID            *string               `json:"playerId"`
	DisplayName         string                `json:"displayName"`
	Team                int                   `json:"team"`
	IsBot               bool                  `json:"isBot"`
	BotDifficulty       gunny.BotDifficulty   `json:"botDifficulty,omitempty"`
	WeaponID            gunny.WeaponID        `json:"weaponId"`
	AvatarID            gunny.AvatarID        `json:"avatarId"`
	BossID              gunny.BossID          `json:"bossId,omitempty"`
	MinionKind          string                `json:"minionKind,omitempty"`
	X                   int                   `json:"x"`
	Y                   int                   `json:"y"`
	Facing              int                   `json:"facing"`
	Angle               int                   `json:"angle"`
	LastPower           *int                  `json:"lastPower"`
	HP                  int                   `json:"hp"`
	MaxHP               int                   `json:"maxHp"`
	Alive               bool                  `json:"alive"`
	KOReason            string                `json:"koReason,omitempty"`
	Grade               int                   `json:"grade"`
	BaseDamage          int                   `json:"baseDamage"`
	BaseGuard           int                   `json:"baseGuard"`
	Attack              int                   `json:"attack"`
	Defence             int                   `json:"defence"`
	Agility             int                   `json:"agility"`
	Lucky               int                   `json:"lucky"`
	Delay               int                   `json:"delay"`
	Energy              int                   `json:"energy"`
	MaxEnergy           int                   `json:"maxEnergy"`
	Dander              int                   `json:"dander"`
	PowActive           bool                  `json:"powActive"`
	FlyCooldown         int                   `json:"flyCooldown"`
	ItemCharges         map[gunny.ItemID]int  `json:"itemCharges"`
	Statuses            GunnyActorStatusesDTO `json:"statuses"`
	TurnBuffs           GunnyTurnBuffsDTO     `json:"turnBuffs"`
	DamageDealt         int                   `json:"damageDealt"`
	Kills               int                   `json:"kills"`
	PitKOs              int                   `json:"pitKos"`
	BestHit             int                   `json:"bestHit"`
	BossKilled          bool                  `json:"bossKilled"`
	BossCycleIndex      *int                  `json:"bossCycleIndex,omitempty"`
	BossPhase           *int                  `json:"bossPhase,omitempty"`
	BossMaxPhases       *int                  `json:"bossMaxPhases,omitempty"`
	BossPhaseThresholds []int                 `json:"bossPhaseThresholds,omitempty"`
	BossShieldHP        *int                  `json:"bossShieldHp,omitempty"`
	BossShieldMaxHP     *int                  `json:"bossShieldMaxHp,omitempty"`
	BossRageState       string                `json:"bossRageState,omitempty"`
	BossRageDamageTaken *int                  `json:"bossRageDamageTaken,omitempty"`
	BossRageThreshold   *int                  `json:"bossRageThreshold,omitempty"`
	BossEnraged         bool                  `json:"bossEnraged,omitempty"`
	BossSweepSide       *int                  `json:"bossSweepSide,omitempty"`
	BossWeakPointRect   *gunny.WeakPointRect  `json:"bossWeakPointRect"`
	Connected           bool                  `json:"connected"`
	Ready               bool                  `json:"ready"`
}

// GunnyBattleLogEntryDTO matches web/mobile GunnyBattleLogEntry wire schema.
type GunnyBattleLogEntryDTO struct {
	Seq     int64  `json:"seq"`
	Turn    int    `json:"turn"`
	ActorID string `json:"actorId,omitempty"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
}

// GunnyGameStateDTO matches web/mobile GunnyGameState wire schema 100%
// while strictly omitting server-internal RNG state and future wind shifts.
type GunnyGameStateDTO struct {
	MatchID          string                   `json:"matchId"`
	Mode             gunny.GameMode           `json:"mode"`
	PvPFormat        gunny.PvPFormat          `json:"pvpFormat,omitempty"`
	PvEMode          gunny.PvEMode            `json:"pveMode,omitempty"`
	BossRushCount    int                      `json:"bossRushCount,omitempty"`
	MapID            gunny.MapID              `json:"mapId"`
	BossID           gunny.BossID             `json:"bossId,omitempty"`
	TerrainSeed      int64                    `json:"terrainSeed"`
	Phase            string                   `json:"phase"` // "aiming" | "finished"
	TurnNumber       int                      `json:"turnNumber"`
	RoundNumber      int                      `json:"roundNumber"`
	ActiveActorID    string                   `json:"activeActorId"`
	WindTenths       int                      `json:"windTenths"`
	Wind             float64                  `json:"wind"`
	TurnStartedAt    int64                    `json:"turnStartedAt"`
	TurnTimeLimitSec int                      `json:"turnTimeLimitSec"`
	Actors           []GunnyActorStateDTO     `json:"actors"`
	Craters          []gunny.CraterRecord     `json:"craters"`
	CrystalWalls     []gunny.CrystalWall      `json:"crystalWalls"`
	HazardZones      []gunny.HazardZone       `json:"hazardZones"`
	ActiveMutators   []string                 `json:"activeMutators,omitempty"`
	BossWaveIndex    *int                     `json:"bossWaveIndex,omitempty"`
	BossWaveTotal    *int                     `json:"bossWaveTotal,omitempty"`
	RaidTurnLimit    *int                     `json:"raidTurnLimit,omitempty"`
	RaidTurnsUsed    *int                     `json:"raidTurnsUsed,omitempty"`
	LastShotReplay   *gunny.ShotReplay        `json:"lastShotReplay"`
	StatusTicks      []gunny.StatusTickEvent  `json:"statusTicks,omitempty"`
	BossBannerAlert  *string                  `json:"bossBannerAlert"`
	WinnerTeam       *int                     `json:"winnerTeam"`
	WinnerActorID    *string                  `json:"winnerActorId"`
	FinishedReason   *string                  `json:"finishedReason"`
	BattleLog        []GunnyBattleLogEntryDTO `json:"battleLog"`
	Standings        []gunny.PlayerStanding   `json:"standings,omitempty"`
	StartedAt        string                   `json:"startedAt"`
	FinishedAt       *string                  `json:"finishedAt"`
}

// GunnyRoomSnapshotDTO matches web/mobile GunnyRoomSnapshot wire schema 100%.
type GunnyRoomSnapshotDTO struct {
	ID             string                        `json:"id"`
	RoomCode       string                        `json:"roomCode"`
	Name           string                        `json:"name"`
	Status         string                        `json:"status"` // "waiting" | "playing" | "finished"
	Mode           gunny.GameMode                `json:"mode"`
	PvPFormat      gunny.PvPFormat               `json:"pvpFormat,omitempty"`
	PvEMode        gunny.PvEMode                 `json:"pveMode,omitempty"`
	BossRushCount  int                           `json:"bossRushCount,omitempty"`
	AllyBotCount   int                           `json:"allyBotCount,omitempty"`
	MapID          gunny.MapID                   `json:"mapId"`
	BossID         gunny.BossID                  `json:"bossId,omitempty"`
	MaxPlayers     int                           `json:"maxPlayers"`
	BotDifficulty  gunny.BotDifficulty           `json:"botDifficulty"`
	IsPrivate      bool                          `json:"isPrivate"`
	HasPassword    bool                          `json:"hasPassword"`
	HostActorID    string                        `json:"hostActorId"`
	IsHost         bool                          `json:"isHost"`
	MyActorID      *string                       `json:"myActorId,omitempty"`
	Players        []GunnyRoomPlayerSummaryDTO   `json:"players"`
	GameState      *GunnyGameStateDTO            `json:"gameState"`
	RematchRoomID  *string                       `json:"rematchRoomId,omitempty"`
	VerifiedResult *verifier.VerifiedMatchResult `json:"verifiedResult,omitempty"`
	Version        int64                         `json:"version"`
	CreatedAt      string                        `json:"createdAt"`
	UpdatedAt      string                        `json:"updatedAt"`
}

func buildGunnyGameStateDTO(rm *gunnyRoom, g *gunny.GameState, viewerActorID string) *GunnyGameStateDTO {
	if g == nil {
		return nil
	}

	viewerTeam := 0
	if viewerActorID != "" {
		for i := range g.Actors {
			if g.Actors[i].ID == viewerActorID {
				viewerTeam = g.Actors[i].Team
				break
			}
		}
	}

	connByID := make(map[string]bool, len(rm.Players))
	for _, rp := range rm.Players {
		connByID[rp.ID] = rp.Connected
	}

	actors := make([]GunnyActorStateDTO, len(g.Actors))
	for i := range g.Actors {
		a := &g.Actors[i]
		pType := string(a.PlayerType)
		if a.Kind == gunny.ActorKindBoss {
			pType = "boss"
		} else if a.Kind == gunny.ActorKindMinion {
			pType = "minion"
		}

		var pidPtr *string
		if !a.IsBot && a.Kind == gunny.ActorKindPlayer && a.ID != "" {
			cp := a.ID
			pidPtr = &cp
		}
		var lastPwrPtr *int
		if a.LastPower > 0 {
			lp := a.LastPower
			lastPwrPtr = &lp
		}

		isActive := g.ActiveActorID == a.ID && g.Phase == gunny.PhasePlaying
		buffs := GunnyTurnBuffsDTO{
			ShootCount: 1,
			BallCount:  1,
			DamagePlus: 1.0,
			ShootMinus: 1.0,
			BallMode:   "normal",
			UsedItems:  []gunny.ItemID{},
		}
		powActive := false
		if isActive {
			ballMode := "normal"
			if g.TurnMods.IsFly {
				ballMode = "fly"
			} else if g.TurnMods.IsFrost {
				ballMode = "frost"
			} else if g.TurnMods.IsPow {
				ballMode = "pow"
				powActive = true
			}
			used := make([]gunny.ItemID, len(g.TurnMods.UsedItems))
			copy(used, g.TurnMods.UsedItems)
			buffs = GunnyTurnBuffsDTO{
				ShootCount:    g.TurnMods.ShootCount,
				BallCount:     g.TurnMods.BallCount,
				DamagePlus:    g.TurnMods.DamagePlus,
				ShootMinus:    g.TurnMods.ShootMinus,
				ControlBall:   g.TurnMods.ControlBall,
				IgnoreArmor:   g.TurnMods.IgnoreArmor,
				BallMode:      ballMode,
				UsedItems:     used,
				UsedItemDelay: g.TurnMods.ItemDelayAdded,
			}
		}

		charges := make(map[gunny.ItemID]int, len(a.ItemCharges))
		for k, v := range a.ItemCharges {
			charges[k] = v
		}

		koReason := a.KOReason
		if koReason == "detonate" {
			koReason = "self_destruct"
		}

		var bossCycle *int
		var bossPhase *int
		var bossMaxPhases *int
		var bossPhaseThresholds []int
		var bossShieldHP *int
		var bossShieldMaxHP *int
		var bossRageDmg *int
		var bossRageThreshold *int
		var bossSweep *int
		rageState := ""
		if a.Kind == gunny.ActorKindBoss {
			bc := a.BossPhaseTurn
			bossCycle = &bc
			bp := a.BossPhase
			if bp <= 0 {
				bp = 1
			}
			bossPhase = &bp
			bmp := a.BossMaxPhases
			if bmp <= 0 {
				bmp = 1
			}
			bossMaxPhases = &bmp
			if len(a.BossPhaseThresholds) > 0 {
				bossPhaseThresholds = append([]int(nil), a.BossPhaseThresholds...)
			}
			sh := a.BossShieldHP
			bossShieldHP = &sh
			shMax := a.BossShieldMaxHP
			bossShieldMaxHP = &shMax
			rd := a.BossRageDamageTaken
			bossRageDmg = &rd
			if a.BossRageThreshold > 0 {
				rt := a.BossRageThreshold
				bossRageThreshold = &rt
			}
			if a.BossSweepSide == -1 || a.BossSweepSide == 1 {
				sw := a.BossSweepSide
				bossSweep = &sw
			}
			switch a.BossRageState {
			case "charging":
				rageState = "charging"
			case "interrupted":
				rageState = "stunned"
			default:
				rageState = "idle"
			}
		}

		// Per-viewer stealth projection: hide enemy/spectator coordinates & hideTurns while stealthed.
		posX, posY, facing, angle := a.X, a.Y, a.Facing, a.Angle
		hideTurns := a.Status.StealthTurns
		if g.Phase != gunny.PhaseGameOver && a.Alive && a.Status.StealthTurns > 0 {
			isSelfOrAlly := viewerActorID != "" && (viewerActorID == a.ID || (viewerTeam > 0 && viewerTeam == a.Team))
			if !isSelfOrAlly {
				posX = -1
				posY = -1
				facing = 0
				angle = 0
				lastPwrPtr = nil
				hideTurns = 0
			}
		}

		connected := true
		if !a.IsBot && a.Kind == gunny.ActorKindPlayer {
			if c, ok := connByID[a.ID]; ok {
				connected = c
			}
		}

		actors[i] = GunnyActorStateDTO{
			ID:            a.ID,
			PlayerType:    pType,
			PlayerID:      pidPtr,
			DisplayName:   a.DisplayName,
			Team:          a.Team,
			IsBot:         a.IsBot,
			BotDifficulty: a.BotDifficulty,
			WeaponID:      a.WeaponID,
			AvatarID:      a.AvatarID,
			BossID:        a.BossID,
			MinionKind:    a.MinionKind,
			X:             posX,
			Y:             posY,
			Facing:        facing,
			Angle:         angle,
			LastPower:     lastPwrPtr,
			HP:            a.HP,
			MaxHP:         a.MaxHP,
			Alive:         a.Alive,
			KOReason:      koReason,
			Grade:         a.Grade,
			BaseDamage:    a.BaseDamage,
			BaseGuard:     a.BaseGuard,
			Attack:        a.Attack,
			Defence:       a.Defence,
			Agility:       a.Agility,
			Lucky:         a.Lucky,
			Delay:         a.Delay,
			Energy:        a.Energy,
			MaxEnergy:     a.MaxEnergy,
			Dander:        a.Dander,
			PowActive:     powActive,
			FlyCooldown:   a.FlyCooldown,
			ItemCharges:   charges,
			Statuses: GunnyActorStatusesDTO{
				FrozenTurns:     a.Status.FrozenTurns,
				HideTurns:       hideTurns,
				NoHoleTurns:     a.Status.NoHoleTurns,
				BurnTurns:       a.Status.BurnTurns,
				BurnDamage:      a.Status.BurnDamage,
				SealTurns:       a.Status.SealedTurns,
				FatigueTurns:    a.Status.FatigueTurns,
				VulnerableTurns: a.Status.VulnerableTurns,
			},
			TurnBuffs:           buffs,
			DamageDealt:         a.DamageDealt,
			Kills:               a.Kills,
			PitKOs:              a.PitKOs,
			BestHit:             a.BestHit,
			BossKilled:          a.BossKilled,
			BossCycleIndex:      bossCycle,
			BossPhase:           bossPhase,
			BossMaxPhases:       bossMaxPhases,
			BossPhaseThresholds: bossPhaseThresholds,
			BossShieldHP:        bossShieldHP,
			BossShieldMaxHP:     bossShieldMaxHP,
			BossRageState:       rageState,
			BossRageDamageTaken: bossRageDmg,
			BossRageThreshold:   bossRageThreshold,
			BossEnraged:         a.BossEnraged,
			BossSweepSide:       bossSweep,
			BossWeakPointRect:   gunny.GetBossWeakPointRect(a),
			Connected:           connected,
			Ready:               true,
		}
	}

	craters := make([]gunny.CraterRecord, len(g.Craters))
	copy(craters, g.Craters)
	walls := make([]gunny.CrystalWall, len(g.CrystalWalls))
	copy(walls, g.CrystalWalls)
	hazards := make([]gunny.HazardZone, len(g.HazardZones))
	copy(hazards, g.HazardZones)
	mutators := append([]string(nil), g.ActiveMutators...)

	logEntries := make([]GunnyBattleLogEntryDTO, len(g.Events))
	for i, ev := range g.Events {
		turn := ev.Turn
		if turn <= 0 {
			turn = g.TurnNumber
		}
		logEntries[i] = GunnyBattleLogEntryDTO{
			Seq:     ev.Seq,
			Turn:    turn,
			ActorID: ev.ActorID,
			Kind:    ev.Type,
			Text:    ev.MessageVi,
		}
	}

	var statusTicks []gunny.StatusTickEvent
	if len(g.StatusTicks) > 0 {
		statusTicks = make([]gunny.StatusTickEvent, len(g.StatusTicks))
		copy(statusTicks, g.StatusTicks)
	}

	wirePhase := "aiming"
	if g.Phase == gunny.PhaseGameOver {
		wirePhase = "finished"
	}

	var winnerTeam *int
	if g.WinnerTeam >= 1 && g.WinnerTeam <= 4 {
		wt := g.WinnerTeam
		winnerTeam = &wt
	}
	var bossWaveIndex *int
	var bossWaveTotal *int
	if g.BossWaveTotal > 0 {
		wi := g.BossWaveIndex
		wt := g.BossWaveTotal
		bossWaveIndex = &wi
		bossWaveTotal = &wt
	}
	var raidTurnLimit *int
	var raidTurnsUsed *int
	if g.RaidTurnLimit > 0 {
		rl := g.RaidTurnLimit
		ru := g.RaidTurnsUsed
		raidTurnLimit = &rl
		raidTurnsUsed = &ru
	}
	var finishedAt *string
	if rm.FinishedAt != nil {
		s := formatTimeISO(*rm.FinishedAt)
		finishedAt = &s
	}

	roundNum := 1
	if len(g.Actors) > 0 && g.TurnNumber > 0 {
		roundNum = ((g.TurnNumber - 1) / len(g.Actors)) + 1
	}

	turnStart := rm.TurnStartedAt
	if turnStart.IsZero() {
		turnStart = rm.StartedAt
	}

	return &GunnyGameStateDTO{
		MatchID:          g.ID,
		Mode:             g.Mode,
		PvPFormat:        g.PvPFormat,
		PvEMode:          g.PvEMode,
		BossRushCount:    g.BossRushCount,
		MapID:            g.MapID,
		BossID:           g.BossID,
		TerrainSeed:      g.TerrainSeed,
		Phase:            wirePhase,
		TurnNumber:       g.TurnNumber,
		RoundNumber:      roundNum,
		ActiveActorID:    g.ActiveActorID,
		WindTenths:       g.WindTenths,
		Wind:             math.Round(float64(g.WindTenths)) / 10.0,
		TurnStartedAt:    turnStart.UnixMilli(),
		TurnTimeLimitSec: int(gunnyTurnTimeLimit / time.Second),
		Actors:           actors,
		Craters:          craters,
		CrystalWalls:     walls,
		HazardZones:      hazards,
		ActiveMutators:   mutators,
		BossWaveIndex:    bossWaveIndex,
		BossWaveTotal:    bossWaveTotal,
		RaidTurnLimit:    raidTurnLimit,
		RaidTurnsUsed:    raidTurnsUsed,
		LastShotReplay:   g.LastShotReplay,
		StatusTicks:      statusTicks,
		BossBannerAlert:  optStringPtr(g.BossBanner),
		WinnerTeam:       winnerTeam,
		WinnerActorID:    optStringPtr(g.WinnerID),
		FinishedReason:   optStringPtr(g.EndReason),
		BattleLog:        logEntries,
		Standings:        g.FinalStandings,
		StartedAt:        formatTimeISO(rm.StartedAt),
		FinishedAt:       finishedAt,
	}
}

type gunnyWireActionRequest struct {
	Type            string `json:"type"`
	Direction       int    `json:"direction,omitempty"`
	Steps           int    `json:"steps,omitempty"`
	ItemID          string `json:"itemId,omitempty"`
	Angle           int    `json:"angle,omitempty"`
	Power           int    `json:"power,omitempty"`
	Facing          int    `json:"facing,omitempty"`
	TurnSecondsUsed int    `json:"turnSecondsUsed,omitempty"`
}

func (w gunnyWireActionRequest) toEngineAction(serverTurnSeconds int) gunny.ActionPayload {
	// Strictly ignore client-supplied turnSecondsUsed; always enforce server-calculated turn time.
	return gunny.ActionPayload{
		Type:            gunny.ActionType(strings.ToLower(strings.TrimSpace(w.Type))),
		Direction:       w.Direction,
		Steps:           w.Steps,
		ItemID:          gunny.ItemID(strings.ToLower(strings.TrimSpace(w.ItemID))),
		Angle:           w.Angle,
		Power:           w.Power,
		Facing:          w.Facing,
		TurnSecondsUsed: serverTurnSeconds,
	}
}

func formatGunnyDurationSecs(start, end time.Time) int {
	if end.Before(start) {
		return 0
	}
	return int(end.Sub(start).Seconds())
}
