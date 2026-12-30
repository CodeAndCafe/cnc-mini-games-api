package gunny

import (
	"math"
	"strings"
)

// BossSpec defines one of the 5 iconic PvE Boss Raid encounters (1 per arena).
type BossSpec struct {
	ID              BossID
	StageNumber     int
	NameVi          string
	NameEn          string
	MapID           MapID
	MaxHP           int
	BaseDamage      int
	Attack          int
	Defence         int
	BaseGuard       int
	Agility         int
	Lucky           int
	Delay           int
	HitboxHalfW     int
	HitboxH         int
	ProximityRange  int
	ProximityDamage int
	MaxPhases       int
	PhaseThresholds []int
	ShieldHP        int
	RageThreshold   int
	MinionKind      string
	MinionNameVi    string
	MinionHP        int
	MinionDamage    int
}

var bossCatalog = map[BossID]BossSpec{
	BossAntQueen: {
		ID: BossAntQueen, StageNumber: 1, NameVi: "Kiến Chúa", NameEn: "Ant Queen",
		MapID: MapAntCave, MaxHP: 4200, BaseDamage: 185,
		Attack: 135, Defence: 110, BaseGuard: 110, Agility: 85, Lucky: 60, Delay: 1450,
		HitboxHalfW: 54, HitboxH: 112, ProximityRange: 170, ProximityDamage: 460,
		MaxPhases: 2, PhaseThresholds: []int{50}, ShieldHP: 350, RageThreshold: 0,
		MinionKind: "worker_ant", MinionNameVi: "Kiến Thợ", MinionHP: 340, MinionDamage: 115,
	},
	BossGuluKing: {
		ID: BossGuluKing, StageNumber: 2, NameVi: "Vua Gà Gulu", NameEn: "Gulu King",
		MapID: MapGulu, MaxHP: 5800, BaseDamage: 215,
		Attack: 165, Defence: 135, BaseGuard: 130, Agility: 95, Lucky: 85, Delay: 1400,
		HitboxHalfW: 56, HitboxH: 122, ProximityRange: 160, ProximityDamage: 460,
		MaxPhases: 2, PhaseThresholds: []int{50}, ShieldHP: 500, RageThreshold: 0,
		MinionKind: "gulu_guard", MinionNameVi: "Lính Gà Gulu", MinionHP: 420, MinionDamage: 135,
	},
	BossMathias: {
		ID: BossMathias, StageNumber: 3, NameVi: "Vua Bom Mathias", NameEn: "Bomb King Mathias",
		MapID: MapVolcano, MaxHP: 8200, BaseDamage: 250,
		Attack: 235, Defence: 185, BaseGuard: 175, Agility: 120, Lucky: 115, Delay: 1180,
		HitboxHalfW: 60, HitboxH: 130, ProximityRange: 165, ProximityDamage: 380,
		MaxPhases: 3, PhaseThresholds: []int{65, 30}, ShieldHP: 650, RageThreshold: 650,
		MinionKind: "bombling", MinionNameVi: "Bom Cảm Tử", MinionHP: 290, MinionDamage: 240,
	},
	BossFrostEmpress: {
		ID: BossFrostEmpress, StageNumber: 4, NameVi: "Nữ Hoàng Băng Giá", NameEn: "Frost Empress",
		MapID: MapIcePeak, MaxHP: 9200, BaseDamage: 260,
		Attack: 245, Defence: 195, BaseGuard: 185, Agility: 125, Lucky: 120, Delay: 1150,
		HitboxHalfW: 58, HitboxH: 128, ProximityRange: 165, ProximityDamage: 390,
		MaxPhases: 3, PhaseThresholds: []int{65, 30}, ShieldHP: 720, RageThreshold: 700,
		MinionKind: "ice_golem", MinionNameVi: "Người Tuyết Băng", MinionHP: 400, MinionDamage: 165,
	},
	BossSkyDragon: {
		ID: BossSkyDragon, StageNumber: 5, NameVi: "Hắc Long Hủy Diệt", NameEn: "Sky Dragon",
		MapID: MapBridge, MaxHP: 10600, BaseDamage: 275,
		Attack: 265, Defence: 210, BaseGuard: 200, Agility: 130, Lucky: 130, Delay: 1120,
		HitboxHalfW: 64, HitboxH: 136, ProximityRange: 175, ProximityDamage: 420,
		MaxPhases: 3, PhaseThresholds: []int{65, 30}, ShieldHP: 850, RageThreshold: 780,
		MinionKind: "fire_wyrm", MinionNameVi: "Tiểu Hỏa Long", MinionHP: 380, MinionDamage: 165,
	},
}

// OrderedBossIDs lists all 5 PvE Boss stages in campaign progression order.
var OrderedBossIDs = []BossID{
	BossAntQueen,
	BossGuluKing,
	BossMathias,
	BossFrostEmpress,
	BossSkyDragon,
}

// OrderedChaosMutators lists all 5 deterministic Chaos Raid mutator IDs.
var OrderedChaosMutators = []string{
	MutatorGaleForce,
	MutatorFragileEarth,
	MutatorGlassCannon,
	MutatorOverchargeDander,
	MutatorMeteorShower,
}

// Dynamic 1-4 player Boss scaling curves (Locked Shared Gunny v2 Contract).
var (
	partyHPMults     = [4]float64{1.00, 1.45, 1.90, 2.35}
	partyShieldMults = [4]float64{1.00, 1.40, 1.80, 2.20}
	partyRageMults   = [4]float64{1.00, 1.45, 1.85, 2.25}
	partyDelayMults  = [4]float64{1.00, 0.94, 0.88, 0.82}
	partyMinionCaps  = [4]int{4, 4, 5, 6}
)

func IsValidBossID(id BossID) bool {
	_, ok := bossCatalog[id]
	return ok
}

func GetBossSpec(id BossID) BossSpec {
	if b, ok := bossCatalog[id]; ok {
		return b
	}
	return bossCatalog[BossAntQueen]
}

// BossRushSequence returns the 3-boss or 5-boss gauntlet order.
func BossRushSequence(count int) []BossID {
	if count >= 5 {
		return []BossID{BossAntQueen, BossGuluKing, BossMathias, BossFrostEmpress, BossSkyDragon}
	}
	return []BossID{BossAntQueen, BossGuluKing, BossMathias}
}

// NormalizePvPFormat validates and normalizes PvP match format ("teams" | "ffa").
func NormalizePvPFormat(raw PvPFormat, mode GameMode, playerCount int) PvPFormat {
	if mode == ModeBossRaid {
		return PvPFormatTeams
	}
	if playerCount == 3 {
		return PvPFormatFFA
	}
	switch strings.ToLower(strings.TrimSpace(string(raw))) {
	case "ffa", "free_for_all", "free-for-all":
		return PvPFormatFFA
	case "teams", "team":
		return PvPFormatTeams
	}
	return PvPFormatTeams
}

// NormalizePvEMode validates and normalizes PvE Boss Raid mode IDs.
func NormalizePvEMode(raw PvEMode) PvEMode {
	switch strings.ToLower(strings.TrimSpace(string(raw))) {
	case string(PvEModeBossRush), "rush":
		return PvEModeBossRush
	case string(PvEModeNightmare), "heroic":
		return PvEModeNightmare
	case string(PvEModeTimedRaid), "timed", "blitz":
		return PvEModeTimedRaid
	case string(PvEModeChaosMutator), "chaos", "mutator":
		return PvEModeChaosMutator
	default:
		return PvEModeCampaign
	}
}

// NormalizeBossRushCount clamps Boss Rush length to 3 or 5 waves.
func NormalizeBossRushCount(count int) int {
	if count >= 5 {
		return 5
	}
	return 3
}

func clampSquadSize(n int) int {
	if n < 1 {
		return 1
	}
	if n > 4 {
		return 4
	}
	return n
}

func PartyHPMult(squadSize int) float64     { return partyHPMults[clampSquadSize(squadSize)-1] }
func PartyShieldMult(squadSize int) float64 { return partyShieldMults[clampSquadSize(squadSize)-1] }
func PartyRageMult(squadSize int) float64   { return partyRageMults[clampSquadSize(squadSize)-1] }
func PartyDelayMult(squadSize int) float64  { return partyDelayMults[clampSquadSize(squadSize)-1] }
func PartyMinionCap(squadSize int) int      { return partyMinionCaps[clampSquadSize(squadSize)-1] }

func scaledBossThresholds(spec BossSpec, pveMode PvEMode) []int {
	if pveMode == PvEModeNightmare {
		if spec.MaxPhases >= 3 {
			return []int{75, 40}
		}
		if spec.MaxPhases == 2 {
			return []int{60}
		}
	}
	out := make([]int, len(spec.PhaseThresholds))
	copy(out, spec.PhaseThresholds)
	return out
}

func bossSkillDamageMult(g *GameState, boss *ActorState) float64 {
	mult := 1.0
	if g != nil && g.PvEMode == PvEModeNightmare {
		mult *= 1.25
	}
	if boss != nil && boss.BossEnraged {
		mult *= 1.20
	}
	return mult
}

func scaleBossSkillDamage(g *GameState, boss *ActorState, base int) int {
	v := int(math.Round(float64(base) * bossSkillDamageMult(g, boss)))
	if v < 1 {
		return 1
	}
	return v
}

func effectiveBossDelay(g *GameState, spec BossSpec, boss *ActorState) int {
	mult := PartyDelayMult(g.SquadSize)
	if g.PvEMode == PvEModeNightmare {
		mult *= 0.85
	}
	if boss != nil && boss.BossEnraged {
		mult *= 0.85
	}
	d := int(math.Round(float64(spec.Delay) * mult))
	if d < 700 {
		d = 700
	}
	return d
}

// MutatorLabelVi returns the Vietnamese display name for a Chaos Mutator ID.
func MutatorLabelVi(id string) string {
	switch id {
	case MutatorGaleForce:
		return "Gió Bão Cực Đại"
	case MutatorFragileEarth:
		return "Địa Hình Mỏng Manh"
	case MutatorGlassCannon:
		return "Pháo Thủy Tinh"
	case MutatorOverchargeDander:
		return "Nộ Bộc Phát"
	case MutatorMeteorShower:
		return "Mưa Thiên Thạch"
	default:
		return id
	}
}

// PickChaosMutators deterministically selects 2 distinct Chaos Mutators.
func PickChaosMutators(rng *DeterministicRNG) []string {
	n := len(OrderedChaosMutators)
	if rng == nil || n < 2 {
		return []string{MutatorGaleForce, MutatorOverchargeDander}
	}
	i1 := rng.Intn(n)
	i2 := (i1 + 1 + rng.Intn(n-1)) % n
	return []string{OrderedChaosMutators[i1], OrderedChaosMutators[i2]}
}

func intPtr(v int) *int {
	cp := v
	return &cp
}
