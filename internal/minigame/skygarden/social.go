package skygarden

import (
	"fmt"
	"strings"
)

// NPCNeighborSpec describes one of the 4 built-in NPC cloud garden neighbors.
type NPCNeighborSpec struct {
	TargetID      string
	DisplayName   string
	AvatarSeed    string
	Seed          uint32
	Level         int
	UnlockedTiers int
	ActivePetID   string
	PetStage      int
	PotID         string
	PotLevel      int
	Plants        []string
}

// NPCNeighbors defines the 4 built-in NPC neighbors available to every player.
var NPCNeighbors = []NPCNeighborSpec{
	{
		TargetID:      "npc_cloud_grandma",
		DisplayName:   "Bà Tiên Mây",
		AvatarSeed:    "npc-cloud-grandma",
		Seed:          0x10104a3b,
		Level:         4,
		UnlockedTiers: 2,
		ActivePetID:   "cloud_puppy",
		PetStage:      1,
		PotID:         "sky_ceramic",
		PotLevel:      2,
		Plants:        []string{"sunflower", "sun_rose", "dew_fern", "water_lotus", "sunberry", "rainbell"},
	},
	{
		TargetID:      "npc_star_alchemist",
		DisplayName:   "Giả Kim Tinh Vân",
		AvatarSeed:    "npc-star-alchemist",
		Seed:          0x20208b5d,
		Level:         8,
		UnlockedTiers: 3,
		ActivePetID:   "jade_fox",
		PetStage:      2,
		PotID:         "frost_crystal",
		PotLevel:      4,
		Plants:        []string{"frost_tulip", "snow_orchid", "ice_mint", "golden_sunblossom", "crystal_lotus", "water_lotus"},
	},
	{
		TargetID:      "npc_wind_chef",
		DisplayName:   "Đầu Bếp Gió",
		AvatarSeed:    "npc-wind-chef",
		Seed:          0x3030c27f,
		Level:         12,
		UnlockedTiers: 5,
		ActivePetID:   "sky_owl",
		PetStage:      2,
		PotID:         "ember_phoenix",
		PotLevel:      5,
		Plants:        []string{"flame_poppy", "pepper_lantern", "cloud_dandelion", "wind_clover", "cloud_sakura", "phoenix_fern"},
	},
	{
		TargetID:      "npc_jade_keeper",
		DisplayName:   "Người Gác Ngọc",
		AvatarSeed:    "npc-jade-keeper",
		Seed:          0x4040e691,
		Level:         16,
		UnlockedTiers: 6,
		ActivePetID:   "cloud_dragon",
		PetStage:      3,
		PotID:         "dragon_jade",
		PotLevel:      7,
		Plants:        []string{"star_jasmine", "moonberry", "starfruit_vine", "thunder_clover", "jade_bamboo", "celestial_bonsai"},
	},
}

// IsNPCNeighbor reports whether targetID is one of the 4 built-in NPC gardens.
func IsNPCNeighbor(targetID string) bool {
	for _, n := range NPCNeighbors {
		if n.TargetID == targetID {
			return true
		}
	}
	return false
}

// BuildNPCGarden constructs a deterministic, lively NPC neighbor garden for nowSec.
func BuildNPCGarden(targetID string, nowSec int64) (*GardenState, bool) {
	var spec *NPCNeighborSpec
	for i := range NPCNeighbors {
		if NPCNeighbors[i].TargetID == targetID {
			spec = &NPCNeighbors[i]
			break
		}
	}
	if spec == nil {
		return nil, false
	}

	g := NewGarden(spec.TargetID, spec.DisplayName, ModeZenGarden, spec.Seed, nowSec)
	g.Level = spec.Level
	g.NextLevelXP = XPForNextLevel(spec.Level)
	g.UnlockedTiers = spec.UnlockedTiers
	g.Gold = 1200 * spec.Level
	if ps := g.Pets[spec.ActivePetID]; ps != nil {
		ps.Unlocked = true
		ps.Stage = spec.PetStage
		g.ActivePetID = spec.ActivePetID
	}

	epoch := floorDiv(nowSec, WeatherCycleSec)
	slots := spec.UnlockedTiers * PlotsPerTier
	for i := 0; i < slots && i < TotalPlots; i++ {
		h := SkyHash32(spec.Seed, uint32(i+1)*2027^uint32(epoch)*97)
		pl := &g.Plots[i]
		pl.PotID = spec.PotID
		pl.PotLevel = spec.PotLevel
		plantID := spec.Plants[int(h)%len(spec.Plants)]
		pl.PlantID = plantID
		pl.PlantSeq = i + 1
		g.DiscoveredPlants[plantID] = true
		stateRoll := int((h >> 8) % 100)
		switch {
		case stateRoll < 38:
			pl.Progress = ProgressMax
			pl.Watered = true
			if (h>>16)%100 < 22 {
				pl.Mutation = MutationGolden
			}
		case stateRoll < 65:
			pl.Progress = 4500 + int((h>>12)%3500)
			pl.Watered = false
			if (h>>20)%100 < 40 {
				pl.Pest = PestBug
			}
		default:
			pl.Progress = 6500 + int((h>>12)%2500)
			pl.Watered = true
			if (h>>20)%100 < 20 {
				pl.Pest = PestCrow
			}
		}
	}
	g.ProsperityScore = ComputeProsperityScore(g)
	return g, true
}

// SummarizeNeighbor builds a compact NeighborSummary from any GardenState.
func SummarizeNeighbor(g *GardenState, isNPC bool, avatarSeed string) NeighborSummary {
	if g == nil {
		return NeighborSummary{}
	}
	ripe, pest, unwatered := 0, 0, 0
	limit := g.UnlockedTiers * PlotsPerTier
	if limit > len(g.Plots) {
		limit = len(g.Plots)
	}
	for i := 0; i < limit; i++ {
		pl := g.Plots[i]
		if pl.PlantID == "" {
			continue
		}
		if pl.Progress >= ProgressMax && !pl.StealLocked {
			ripe++
		}
		if pl.Pest != PestNone {
			pest++
		}
		if !pl.Watered && pl.Progress < ProgressMax {
			unwatered++
		}
	}
	return NeighborSummary{
		TargetID:        g.OwnerID,
		DisplayName:     g.OwnerName,
		IsNPC:           isNPC,
		AvatarSeed:      avatarSeed,
		Level:           g.Level,
		UnlockedTiers:   g.UnlockedTiers,
		ProsperityScore: g.ProsperityScore,
		RipePlots:       ripe,
		PestPlots:       pest,
		UnwateredPlots:  unwatered,
		ActivePetID:     g.ActivePetID,
	}
}

// InteractNeighbor executes one idempotent Water, ClearPest, or Steal interaction
// from visitor onto target, enforcing anti-double-steal locking on the plot.
func InteractNeighbor(visitor, target *GardenState, payload NeighborInteractPayload, nowSec int64) (NeighborInteractResult, error) {
	if visitor == nil || target == nil || visitor.OwnerID == target.OwnerID {
		return NeighborInteractResult{}, ErrInvalidAction
	}
	AdvanceGarden(visitor, visitor.LastTickSec, nowSec)
	AdvanceGarden(target, target.LastTickSec, nowSec)

	actID := strings.TrimSpace(payload.ActionID)
	if visitor.hasActionID(actID) {
		return NeighborInteractResult{
			Deduplicated: true,
			Action:       payload.Action,
			PlotIndex:    payload.PlotIndex,
			Success:      true,
			MessageVi:    "Tương tác đã được ghi nhận trước đó",
		}, nil
	}

	idx := payload.PlotIndex
	if idx < 0 || idx >= len(target.Plots) || idx >= TotalPlots || idx >= target.UnlockedTiers*PlotsPerTier {
		return NeighborInteractResult{}, ErrInvalidPlot
	}
	pl := &target.Plots[idx]
	if pl.PlantID == "" {
		return NeighborInteractResult{}, ErrPlotEmpty
	}

	act := strings.ToLower(strings.TrimSpace(payload.Action))
	var res NeighborInteractResult
	res.Action = act
	res.PlotIndex = idx

	switch act {
	case "water":
		if pl.Watered || pl.Progress >= ProgressMax {
			return NeighborInteractResult{}, ErrAlreadyWatered
		}
		pl.Watered = true
		visitor.Gold += 25
		visitor.StarDust++
		visitor.addXP(10)
		visitor.Stats.NeighborsHelped++
		visitor.bumpQuest("water_plots", 1)
		visitor.bumpQuest("help_or_pest", 1)
		res.Success = true
		res.GoldEarned = 25
		res.DustEarned = 1
		res.XPEarned = 10
		res.MessageVi = fmt.Sprintf("Bạn đã tưới nước giúp %s (+25 Vàng, +1 Bụi Sao)", target.OwnerName)

	case "clear_pest":
		if pl.Pest == PestNone {
			return NeighborInteractResult{}, ErrNoPestOnPlot
		}
		pet := visitor.activePetBonuses()
		gold := 45
		if pet.pestRewardBps > 0 {
			gold = (gold * (10000 + pet.pestRewardBps)) / 10000
		}
		pl.Pest = PestNone
		visitor.Gold += gold
		visitor.StarDust += 2
		visitor.addXP(15)
		visitor.Stats.NeighborsHelped++
		visitor.Stats.PestsCleared++
		visitor.bumpQuest("help_or_pest", 1)
		res.Success = true
		res.GoldEarned = gold
		res.DustEarned = 2
		res.XPEarned = 15
		res.MessageVi = fmt.Sprintf("Bạn đã bắt sâu giúp %s (+%d Vàng, +2 Bụi Sao)", target.OwnerName, gold)

	case "steal":
		if pl.Progress < ProgressMax {
			return NeighborInteractResult{}, ErrNotRipe
		}
		if pl.StealLocked {
			return NeighborInteractResult{}, ErrAlreadyStealLocked
		}
		// Lock immediately so neither retries nor concurrent actors can double-steal this harvest cycle.
		pl.StealLocked = true

		pm := plotModifiers(*pl)
		tPet := target.activePetBonuses()
		dBonus := target.decorBonusesForTier(idx / PlotsPerTier)
		totalDef := pm.stealDefBps + tPet.stealDefBps + dBonus.stealDefBps
		if totalDef > 8500 {
			totalDef = 8500
		}
		salt := uint32(idx+1)*4099 ^ uint32(pl.PlantSeq)*131 ^ uint32(visitor.ActionSeq+1)*8191
		roll := int(SkyHash32(target.GardenSeed^visitor.GardenSeed, salt) % 10000)
		if roll < totalDef {
			res.Success = false
			res.Caught = true
			res.MessageVi = fmt.Sprintf("Linh thú nhà %s đã phát hiện và bảo vệ chậu cây!", target.OwnerName)
		} else {
			spec := PlantByID[pl.PlantID]
			pl.StolenCount++
			visitor.Crops[spec.ID]++
			visitor.DiscoveredPlants[spec.ID] = true
			goldBonus := spec.BaseSell / 3
			visitor.Gold += goldBonus
			visitor.addXP(12)
			visitor.Stats.StealsSucceeded++
			res.Success = true
			res.StolenItemID = spec.ID
			res.GoldEarned = goldBonus
			res.XPEarned = 12
			res.MessageVi = fmt.Sprintf("Hái trộm thành công 1x %s từ vườn %s (+%d Vàng)!", spec.NameVi, target.OwnerName, goldBonus)
		}

	default:
		return NeighborInteractResult{}, ErrInvalidAction
	}

	visitor.ActionSeq++
	visitor.recordActionID(actID)
	visitor.enforceInvariants()
	target.enforceInvariants()
	visitor.ProsperityScore = ComputeProsperityScore(visitor)
	target.ProsperityScore = ComputeProsperityScore(target)
	return res, nil
}
