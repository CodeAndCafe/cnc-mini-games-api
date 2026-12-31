package skygarden

import "slices"

// SkyHash32 computes the canonical bit-exact 32-bit integer hash shared between Go and TypeScript.
// Equivalent to JS:
//
//	x = (seed ^ salt) >>> 0
//	x = Math.imul(x ^ (x >>> 16), 0x7feb352d) >>> 0
//	x = Math.imul(x ^ (x >>> 15), 0x846ca68b) >>> 0
//	return (x ^ (x >>> 16)) >>> 0
func SkyHash32(seed, salt uint32) uint32 {
	x := seed ^ salt
	x = (x ^ (x >> 16)) * 0x7feb352d
	x = (x ^ (x >> 15)) * 0x846ca68b
	return x ^ (x >> 16)
}

func floorDiv(a, b int64) int64 {
	q := a / b
	r := a % b
	if r < 0 {
		q--
	}
	return q
}

// WeatherAt returns the deterministic WeatherSpec for gardenSeed at unix timestamp tsSec.
// Rolls SkyHash32(seed, epoch * 0x9e3779b1) % 100 across 6 global weathers:
//
//	0..33 sunny, 34..58 rainy, 59..73 sakura_breeze,
//	74..85 crystal_mist, 86..93 meteor_shower, 94..99 aurora_storm
func WeatherAt(gardenSeed uint32, tsSec int64) WeatherSpec {
	epoch := floorDiv(tsSec, WeatherCycleSec)
	salt := uint32(epoch) * 0x9e3779b1
	roll := SkyHash32(gardenSeed, salt) % 100
	switch {
	case roll < 34:
		return WeatherCatalog[WeatherSunny]
	case roll < 59:
		return WeatherCatalog[WeatherRainy]
	case roll < 74:
		return WeatherCatalog[WeatherSakuraBreeze]
	case roll < 86:
		return WeatherCatalog[WeatherCrystalMist]
	case roll < 94:
		return WeatherCatalog[WeatherMeteorShower]
	default:
		return WeatherCatalog[WeatherAuroraStorm]
	}
}

// EffectiveWeatherAt returns the active WeatherSpec accounting for timed weather booster overrides.
func EffectiveWeatherAt(s *GardenState, tsSec int64) WeatherSpec {
	if s != nil && s.ActiveBuffs != nil && s.ActiveBuffs.WeatherOverrideID != "" && tsSec < s.ActiveBuffs.WeatherOverrideUntilSec {
		if spec, ok := WeatherCatalog[s.ActiveBuffs.WeatherOverrideID]; ok {
			return spec
		}
	}
	if s == nil {
		return WeatherCatalog[WeatherSunny]
	}
	return WeatherAt(s.GardenSeed, tsSec)
}

// MarketHotDealIndices returns the 2 deterministic Hot Deal indices in MarketItemOrder for marketEpoch.
func MarketHotDealIndices(gardenSeed uint32, marketEpoch int64) (int, int) {
	n := uint32(len(MarketItemOrder))
	if n == 0 {
		return -1, -1
	}
	idx1 := int(SkyHash32(gardenSeed^0x77c3, uint32(marketEpoch)) % n)
	idx2 := int(SkyHash32(gardenSeed^0x77c3, uint32(marketEpoch)*37+1) % n)
	if idx2 == idx1 && n > 1 {
		idx2 = (idx2 + 1) % int(n)
	}
	return idx1, idx2
}

// MarketHotDealsAt returns the 2 deterministic Hot Deal item IDs for tsSec.
func MarketHotDealsAt(gardenSeed uint32, tsSec int64) []string {
	epoch := floorDiv(tsSec, MarketEpochSec)
	idx1, idx2 := MarketHotDealIndices(gardenSeed, epoch)
	if idx1 < 0 || idx2 < 0 || idx1 >= len(MarketItemOrder) || idx2 >= len(MarketItemOrder) {
		return []string{}
	}
	return []string{MarketItemOrder[idx1], MarketItemOrder[idx2]}
}

// MarketPriceMultBps returns the deterministic market price multiplier in bps
// for itemID during marketEpoch = floor(tsSec / 300).
// Returns 18000 (180%) for the 2 epoch Hot Deals and [7000..15500] otherwise.
func MarketPriceMultBps(gardenSeed uint32, marketEpoch int64, itemID string) int {
	itemIdx, ok := MarketIndexByID[itemID]
	if !ok {
		return 10000
	}
	hot1, hot2 := MarketHotDealIndices(gardenSeed, marketEpoch)
	if itemIdx == hot1 || itemIdx == hot2 {
		return MarketHotDealMultBps
	}
	salt := uint32(marketEpoch)*131 + uint32(itemIdx)
	h := SkyHash32(gardenSeed^0x51a7, salt)
	return MarketMinMultBps + int(h%uint32(MarketMaxMultBps-MarketMinMultBps+1))
}

// MarketPricesAt computes the full deterministic market multiplier map for all 60 tradable items.
func MarketPricesAt(gardenSeed uint32, tsSec int64) map[string]int {
	epoch := floorDiv(tsSec, MarketEpochSec)
	out := make(map[string]int, len(MarketItemOrder))
	for _, id := range MarketItemOrder {
		out[id] = MarketPriceMultBps(gardenSeed, epoch, id)
	}
	return out
}

// SeedFromString deterministically derives a non-zero uint32 seed from an owner/room identifier.
func SeedFromString(s string) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	if h == 0 {
		h = 0x5c7a91d3
	}
	return h
}

// NewGarden initializes a fresh Sky Garden 2.0 matching the locked contract.
func NewGarden(ownerID, ownerName string, mode Mode, seed uint32, nowSec int64) *GardenState {
	if !IsValidMode(mode) {
		mode = ModeZenGarden
	}
	if seed == 0 {
		seed = SeedFromString(ownerID + ":" + string(mode))
	}
	timeScale := 1
	if mode == ModeHarvestFestival || mode == ModeCoopBeanstalk {
		timeScale = FestivalScale
	}

	plots := make([]PlotState, TotalPlots)
	for i := 0; i < TotalPlots; i++ {
		plots[i] = PlotState{
			PlotIndex: i,
			Mutation:  MutationNone,
			Pest:      PestNone,
		}
	}
	// Tier 0 slots 0..3 start with terracotta pot; slots 0..1 start planted with sunflower.
	for i := 0; i < 4; i++ {
		plots[i].PotID = "terracotta"
	}
	plots[0].PlantID = "sunflower"
	plots[0].PlantSeq = 1
	plots[1].PlantID = "sunflower"
	plots[1].PlantSeq = 2

	machines := make(map[string]*MachineState, len(MachineCatalog))
	for _, m := range MachineCatalog {
		machines[m.ID] = &MachineState{MachineID: m.ID}
	}

	pets := make(map[string]*PetState, len(PetCatalog))
	for _, pet := range PetCatalog {
		ps := &PetState{PetID: pet.ID}
		if pet.ID == "cloud_puppy" {
			ps.Unlocked = true
			ps.Stage = 1
		}
		pets[pet.ID] = ps
	}

	dayKey := floorDiv(nowSec, 86400)
	s := &GardenState{
		SchemaVersion: SchemaVersionV2,
		OwnerID:       ownerID,
		OwnerName:     ownerName,
		Mode:          mode,
		GardenSeed:    seed,
		TimeScale:     timeScale,
		LastTickSec:   nowSec,
		PlantCounter:  2,
		Weather:       WeatherAt(seed, nowSec),
		MarketEpoch:   floorDiv(nowSec, MarketEpochSec),
		Gold:          StartingGold,
		StarDust:      StartingStarDust,
		Gems:          StartingGems,
		Level:         1,
		XP:            0,
		NextLevelXP:   XPForNextLevel(1),
		UnlockedTiers: 1,
		Plots:         plots,
		Seeds: map[string]int{
			"sunflower": 6,
			"sun_rose":  3,
			"dew_fern":  2,
		},
		Crops:     map[string]int{},
		RareCrops: map[string]int{},
		SparePots: map[string]int{
			"terracotta": 2,
		},
		GemsBag:     map[string]int{},
		Products:    map[string]int{},
		Machines:    machines,
		Pets:        pets,
		ActivePetID: "cloud_puppy",
		DiscoveredPlants: map[string]bool{
			"sunflower": true,
		},
		DiscoveredMutations:      map[string]bool{},
		DiscoveredProducts:       map[string]bool{},
		ClaimedAlmanacMilestones: map[string]bool{},
		DailyDayKey:              dayKey,
		DailyQuests:              defaultDailyQuests(),
		AppliedActionIDs:         []string{},
		DecorsBag:                map[string]int{},
		FloorDecors:              map[int][]string{},
		BoostersBag:              map[string]int{},
		ActiveBuffs:              &ActiveBuffsState{},
		Campaign: &CampaignProgressState{
			StarsByStage:         map[string]int{},
			BestScoreByStage:     map[string]int{},
			ClaimedChapterChests: map[string]bool{},
		},
		Streak: &StreakState{},
		GardenPass: &GardenPassState{
			ClaimedTiers: map[int]bool{},
		},
		AchievementsClaimed: map[string]bool{},
		DailyChestsClaimed:  map[string]bool{},
		VisitorClaims:       map[string]bool{},
	}
	s.Airship = generateAirshipOrder(s.GardenSeed, 1, s.UnlockedTiers, s.Machines)
	s.ProsperityScore = ComputeProsperityScore(s)
	return s
}

func defaultDailyQuests() []DailyQuestState {
	return []DailyQuestState{
		{ID: "harvest_crops", LabelVi: "Thu hoạch 6 cây trên mây", Target: 6, RewardGold: 220, RewardDust: 6, RewardGems: 2},
		{ID: "water_plots", LabelVi: "Tưới nước 6 lượt", Target: 6, RewardGold: 160, RewardDust: 5, RewardGems: 1},
		{ID: "craft_products", LabelVi: "Chế biến 2 đặc sản mây", Target: 2, RewardGold: 320, RewardDust: 8, RewardGems: 3},
		{ID: "airship_crates", LabelVi: "Giao 3 kiện Khinh Khí Cầu", Target: 3, RewardGold: 450, RewardDust: 12, RewardGems: 4},
		{ID: "help_or_pest", LabelVi: "Dọn sâu hoặc thăm hàng xóm 3 lần", Target: 3, RewardGold: 280, RewardDust: 8, RewardGems: 2},
		{ID: "campaign_stage", LabelVi: "Hoàn thành 1 ải Hành Trình Mây", Target: 1, RewardGold: 400, RewardDust: 10, RewardGems: 3},
	}
}

type petBonuses struct {
	speedBps        int
	mutBps          int
	pestDefBps      int
	stealDefBps     int
	goldBonusBps    int
	xpBonusBps      int
	autoWaterPlots  int
	pestRewardBps   int
	airshipBonusBps int
}

func (s *GardenState) activePetBonuses() petBonuses {
	if s == nil || s.ActivePetID == "" {
		return petBonuses{}
	}
	ps := s.Pets[s.ActivePetID]
	spec, ok := PetByID[s.ActivePetID]
	if !ok || ps == nil || !ps.Unlocked || ps.Stage < 1 {
		return petBonuses{}
	}
	idx := ps.Stage - 1
	if idx > 2 {
		idx = 2
	}
	return petBonuses{
		speedBps:        spec.SpeedBps[idx],
		mutBps:          spec.MutBps[idx],
		pestDefBps:      spec.PestDefBps[idx],
		stealDefBps:     spec.StealDefBps[idx],
		goldBonusBps:    spec.GoldBonusBps[idx],
		xpBonusBps:      spec.XPBonusBps[idx],
		autoWaterPlots:  spec.AutoWaterPlots[idx],
		pestRewardBps:   spec.PestRewardBps,
		airshipBonusBps: spec.AirshipBonusBps,
	}
}

type decorBonuses struct {
	speedBps         int
	waterBonusBps    int
	goldBonusBps     int
	xpBonusBps       int
	mutBps           int
	pestDefBps       int
	stealDefBps      int
	bonusDustHarvest int
	airshipBonusBps  int
}

func (s *GardenState) decorBonusesForTier(tierIdx int) decorBonuses {
	var out decorBonuses
	if s == nil || len(s.FloorDecors) == 0 {
		return out
	}
	for floorIdx, slots := range s.FloorDecors {
		for _, id := range slots {
			if id == "" {
				continue
			}
			spec, ok := DecorByID[id]
			if !ok {
				continue
			}
			if spec.Scope == "global" || floorIdx == tierIdx {
				out.speedBps += spec.SpeedBps
				out.waterBonusBps += spec.WaterBonusBps
				out.goldBonusBps += spec.GoldBonusBps
				out.xpBonusBps += spec.XPBonusBps
				out.mutBps += spec.MutBps
				out.pestDefBps += spec.PestDefBps
				out.stealDefBps += spec.StealDefBps
				out.bonusDustHarvest += spec.BonusDustHarvest
				out.airshipBonusBps += spec.AirshipBonusBps
			}
		}
	}
	return out
}

func (s *GardenState) globalAirshipDecorBonus() int {
	total := 0
	if s == nil || len(s.FloorDecors) == 0 {
		return 0
	}
	for _, slots := range s.FloorDecors {
		for _, id := range slots {
			if id == "" {
				continue
			}
			if spec, ok := DecorByID[id]; ok && spec.Scope == "global" {
				total += spec.AirshipBonusBps
			}
		}
	}
	return total
}

type plotMods struct {
	speedBps     int
	mutBps       int
	pestDefBps   int
	stealDefBps  int
	goldBonusBps int
	xpBonusBps   int
}

func plotModifiers(plot PlotState) plotMods {
	var m plotMods
	if pot, ok := PotByID[plot.PotID]; ok {
		m.speedBps += pot.SpeedBps
		m.mutBps += pot.MutBps
		m.pestDefBps += pot.PestDefBps
		m.stealDefBps += pot.StealDefBps
		m.goldBonusBps += pot.GoldBonusBps
		m.xpBonusBps += pot.XPBonusBps
	}
	lvl := plot.PotLevel
	if lvl < 0 {
		lvl = 0
	}
	if lvl > MaxPotLevel {
		lvl = MaxPotLevel
	}
	m.speedBps += lvl * 500
	m.mutBps += lvl * 60
	m.goldBonusBps += lvl * 400
	m.stealDefBps += lvl * 500
	if gem, ok := GemByID[plot.GemID]; ok {
		m.speedBps += gem.SpeedBps
		m.mutBps += gem.MutBps
		m.pestDefBps += gem.PestDefBps
		m.stealDefBps += gem.StealDefBps
	}
	return m
}

// TotalCampaignStars returns total earned campaign stars across all 18 stages.
func (s *GardenState) TotalCampaignStars() int {
	if s == nil || s.Campaign == nil {
		return 0
	}
	total := 0
	for _, st := range CampaignStageCatalog {
		stars := s.Campaign.StarsByStage[st.ID]
		if stars > 3 {
			stars = 3
		}
		if stars > 0 {
			total += stars
		}
	}
	return total
}

func (s *GardenState) addMasteryPoints(delta int) {
	if s == nil || delta <= 0 {
		return
	}
	if s.GardenPass == nil {
		s.GardenPass = &GardenPassState{ClaimedTiers: map[int]bool{}}
	}
	s.GardenPass.Points += delta
}

// AdvanceGarden steps the garden deterministically from fromSec to toSec along exact
// WEATHER_CYCLE_SEC = 180 boundaries (and active weather override expiration) using pure
// integer math with remainder carry so 1 big 72h jump produces bit-exact identical state
// to 1,000 incremental ticks.
func AdvanceGarden(s *GardenState, fromSec, toSec int64) {
	if s == nil {
		return
	}
	if toSec < fromSec {
		toSec = fromSec
	}
	if s.TimeScale <= 0 {
		s.TimeScale = 1
	}

	pet := s.activePetBonuses()
	var tierDecor [NumTiers]decorBonuses
	for t := 0; t < NumTiers; t++ {
		tierDecor[t] = s.decorBonusesForTier(t)
	}

	cur := fromSec
	for cur < toSec {
		epoch := floorDiv(cur, WeatherCycleSec)
		nextBoundary := (epoch + 1) * WeatherCycleSec
		stepEnd := toSec
		crossedBoundary := false
		if nextBoundary <= stepEnd {
			stepEnd = nextBoundary
			crossedBoundary = true
		}
		// Split cleanly at active weather override expiry so big jumps and small ticks never drift.
		if s.ActiveBuffs != nil && s.ActiveBuffs.WeatherOverrideID != "" {
			ovEnd := s.ActiveBuffs.WeatherOverrideUntilSec
			if ovEnd > cur && ovEnd < stepEnd {
				stepEnd = ovEnd
				crossedBoundary = false
			}
		}

		dt := stepEnd - cur
		dtEff := dt * int64(s.TimeScale)
		weather := EffectiveWeatherAt(s, cur)

		unlockedSlots := s.UnlockedTiers * PlotsPerTier
		if unlockedSlots > len(s.Plots) {
			unlockedSlots = len(s.Plots)
		}
		for i := 0; i < unlockedSlots; i++ {
			pl := &s.Plots[i]
			if pl.PlantID == "" {
				continue
			}
			plant, ok := PlantByID[pl.PlantID]
			if !ok || plant.GrowthSec <= 0 {
				continue
			}
			tierIdx := i / PlotsPerTier
			if tierIdx >= NumTiers {
				tierIdx = NumTiers - 1
			}
			tSpec := TierCatalog[tierIdx]
			dBonus := tierDecor[tierIdx]

			isStormOrRain := weather.ID == WeatherRainy || weather.ID == WeatherAuroraStorm
			if pl.Progress < ProgressMax && (weather.AutoWater || (isStormOrRain && (tSpec.AutoWaterOnStorm || pl.PotID == "thunder_gold"))) {
				pl.Watered = true
			}
			if pl.Progress < ProgressMax {
				pm := plotModifiers(*pl)
				waterBonus := 0
				if pl.Watered {
					waterBonus = WateredSpeedBps + dBonus.waterBonusBps
				}
				pestPenalty := 0
				switch pl.Pest {
				case PestBug:
					pestPenalty = BugPenaltyBps
				case PestCrow:
					pestPenalty = CrowPenaltyBps
				}
				effSpeed := weather.SpeedBps + pm.speedBps + pet.speedBps + tSpec.SpeedBps + dBonus.speedBps + waterBonus - pestPenalty
				if effSpeed < MinEffSpeedBps {
					effSpeed = MinEffSpeedBps
				}
				num := pl.ProgressRem + dtEff*int64(effSpeed)
				delta := num / int64(plant.GrowthSec)
				pl.ProgressRem = num % int64(plant.GrowthSec)
				if delta > 0 {
					nextProg := int64(pl.Progress) + delta
					if nextProg >= ProgressMax {
						pl.Progress = ProgressMax
						pl.ProgressRem = 0
						bonusMut := pm.mutBps + pet.mutBps + tSpec.MutBps + dBonus.mutBps
						rollPlotMutation(s.GardenSeed, pl, plant, weather, bonusMut, epoch, s.ActivePetID)
					} else {
						pl.Progress = int(nextProg)
					}
				}
			}

			// Deterministic pest spawn strictly on crossed 180s epoch boundary.
			pestWarded := s.ActiveBuffs != nil && stepEnd <= s.ActiveBuffs.PestWardUntilSec
			if crossedBoundary && !pestWarded && pl.Pest == PestNone && pl.Progress >= 2000 && pl.Progress < 9500 {
				pm := plotModifiers(*pl)
				basePest := (1400 * weather.PestBps) / 10000
				totalPestDef := pm.pestDefBps + pet.pestDefBps + tSpec.PestDefBps + dBonus.pestDefBps
				chance := basePest - totalPestDef/2
				if chance < 0 {
					chance = 0
				}
				if chance > 5000 {
					chance = 5000
				}
				if chance > 0 {
					salt := uint32(pl.PlotIndex+1)*3571 ^ uint32(pl.PlantSeq)*131071 ^ uint32(epoch+1)*2654435761
					h := SkyHash32(s.GardenSeed^0x91e1, salt)
					if int(h%10000) < chance {
						if (h>>16)%100 < 65 {
							pl.Pest = PestBug
						} else {
							pl.Pest = PestCrow
						}
					}
				}
			}
		}

		// Sakura Bunny deterministic auto-water strictly on crossed 180s boundary.
		if crossedBoundary && pet.autoWaterPlots > 0 {
			rem := pet.autoWaterPlots
			for i := 0; i < unlockedSlots && rem > 0; i++ {
				pl := &s.Plots[i]
				if pl.PlantID != "" && !pl.Watered && pl.Progress < ProgressMax {
					pl.Watered = true
					rem--
				}
			}
		}

		// Advance machines
		for _, mSpec := range MachineCatalog {
			ms := s.Machines[mSpec.ID]
			if ms == nil || !ms.Owned || ms.ActiveRecipeID == "" {
				continue
			}
			ms.RemainingSec -= dtEff
			if ms.RemainingSec <= 0 {
				ms.RemainingSec = 0
				ms.ReadyOutputID = ms.ActiveRecipeID
				ms.ActiveRecipeID = ""
			}
		}

		// Advance hybrid bench
		if s.HybridBench.ActiveHybridID != "" {
			s.HybridBench.RemainingSec -= dtEff
			if s.HybridBench.RemainingSec <= 0 {
				s.HybridBench.RemainingSec = 0
				s.HybridBench.ReadyHybridID = s.HybridBench.ActiveHybridID
				s.HybridBench.ActiveHybridID = ""
			}
		}

		cur = stepEnd
	}

	// Clean up expired timed buffs deterministically at toSec.
	if s.ActiveBuffs != nil {
		if s.ActiveBuffs.WeatherOverrideID != "" && toSec >= s.ActiveBuffs.WeatherOverrideUntilSec {
			s.ActiveBuffs.WeatherOverrideID = ""
			s.ActiveBuffs.WeatherOverrideUntilSec = 0
		}
		if s.ActiveBuffs.PestWardUntilSec > 0 && toSec >= s.ActiveBuffs.PestWardUntilSec {
			s.ActiveBuffs.PestWardUntilSec = 0
		}
	}

	s.LastTickSec = toSec
	s.Weather = EffectiveWeatherAt(s, toSec)
	s.MarketEpoch = floorDiv(toSec, MarketEpochSec)

	// Reset daily quests & daily chests on UTC day rollover.
	dayKey := floorDiv(toSec, 86400)
	if dayKey > s.DailyDayKey {
		s.DailyDayKey = dayKey
		s.DailyQuests = defaultDailyQuests()
		s.DailyChestsClaimed = map[string]bool{}
	}

	s.enforceInvariants()
	s.ProsperityScore = ComputeProsperityScore(s)
}

func rollPlotMutation(seed uint32, pl *PlotState, plant PlantSpec, weather WeatherSpec, bonusMutBps int, epoch int64, activePetID string) {
	if pl.Mutation != MutationNone {
		return
	}
	totalMut := plant.BaseMutBps + weather.MutBonusBps + bonusMutBps
	if pl.BoostMut {
		totalMut += 3500
	}
	if totalMut < 0 {
		totalMut = 0
	}
	if totalMut > 9500 {
		totalMut = 9500
	}
	salt := uint32(pl.PlotIndex+1)*1009 ^ uint32(pl.PlantSeq)*65537 ^ uint32(epoch)
	h := SkyHash32(seed, salt)
	if int(h%10000) >= totalMut {
		pl.Mutation = MutationNone
		return
	}
	band := int((h >> 14) % 100)
	if weather.ID == WeatherCrystalMist && band < 85 {
		band += 15
		if band > 84 {
			band = 84
		}
	} else if weather.ID == WeatherMeteorShower || weather.ID == WeatherAuroraStorm {
		band += 20
		if band > 99 {
			band = 99
		}
	}
	tierIdx := pl.PlotIndex / PlotsPerTier
	prismEligible := tierIdx >= 7 || weather.ID == WeatherAuroraStorm || pl.BoostMut || activePetID == "star_phoenix"
	switch {
	case prismEligible && band >= 92:
		pl.Mutation = MutationPrism
	case band >= 85:
		pl.Mutation = MutationNebula
	case band >= 55:
		pl.Mutation = MutationCrystal
	default:
		pl.Mutation = MutationGolden
	}
}

func (s *GardenState) enforceInvariants() {
	if s.SchemaVersion < SchemaVersionV2 {
		s.SchemaVersion = SchemaVersionV2
	}
	if s.Gold < 0 {
		s.Gold = 0
	}
	if s.StarDust < 0 {
		s.StarDust = 0
	}
	if s.Gems < 0 {
		s.Gems = 0
	}
	if s.XP < 0 {
		s.XP = 0
	}
	if s.Level < 1 {
		s.Level = 1
	}
	if s.UnlockedTiers < 1 {
		s.UnlockedTiers = 1
	}
	if s.UnlockedTiers > NumTiers {
		s.UnlockedTiers = NumTiers
	}
	s.NextLevelXP = XPForNextLevel(s.Level)
	sanitizeCountMap(s.Seeds)
	sanitizeCountMap(s.Crops)
	sanitizeCountMap(s.RareCrops)
	sanitizeCountMap(s.SparePots)
	sanitizeCountMap(s.GemsBag)
	sanitizeCountMap(s.Products)
	sanitizeCountMap(s.DecorsBag)
	sanitizeCountMap(s.BoostersBag)
	for i := range s.Plots {
		if s.Plots[i].PotLevel < 0 {
			s.Plots[i].PotLevel = 0
		}
		if s.Plots[i].PotLevel > MaxPotLevel {
			s.Plots[i].PotLevel = MaxPotLevel
		}
		if s.Plots[i].Progress < 0 {
			s.Plots[i].Progress = 0
		}
		if s.Plots[i].Progress > ProgressMax {
			s.Plots[i].Progress = ProgressMax
		}
	}
	if s.ActiveBuffs != nil && s.ActiveBuffs.LuckyEnhanceCharges < 0 {
		s.ActiveBuffs.LuckyEnhanceCharges = 0
	}
}

func sanitizeCountMap(m map[string]int) {
	for k, v := range m {
		if v <= 0 {
			delete(m, k)
		}
	}
}

// ComputeProsperityScore calculates the deterministic integer prosperity rating for leaderboards & rooms.
func ComputeProsperityScore(s *GardenState) int {
	if s == nil {
		return 0
	}
	totalPotLvls := 0
	for i := range s.Plots {
		if s.Plots[i].PotID != "" {
			totalPotLvls += s.Plots[i].PotLevel
		}
	}
	machinesOwned := 0
	for _, ms := range s.Machines {
		if ms != nil && ms.Owned {
			machinesOwned++
		}
	}
	petStages := 0
	for _, ps := range s.Pets {
		if ps != nil && ps.Unlocked {
			petStages += ps.Stage
		}
	}
	hybridsFound := 0
	for id, ok := range s.DiscoveredPlants {
		if ok && PlantByID[id].IsHybrid {
			hybridsFound++
		}
	}
	almanacTotal := len(s.DiscoveredPlants) + len(s.DiscoveredMutations) + len(s.DiscoveredProducts)

	score := s.Gold/10 +
		s.Level*250 +
		s.UnlockedTiers*400 +
		totalPotLvls*120 +
		s.Stats.TotalHarvests*15 +
		s.Stats.RareHarvests*90 +
		hybridsFound*350 +
		machinesOwned*300 +
		s.Stats.ProductsCrafted*45 +
		s.Stats.AirshipsLaunched*500 +
		petStages*200 +
		almanacTotal*80
	if score < 0 {
		return 0
	}
	return score
}

// canGrowIngredients reports whether everything a product needs can be planted from
// shop seeds on the unlocked tiers. Hybrids need the breeding bench first, so an
// airship never asks for goods made of them.
func canGrowIngredients(pr ProductSpec, maxTier int) bool {
	for id := range pr.Ingredients {
		p, ok := PlantByID[id]
		if !ok || p.IsHybrid || p.Tier > maxTier {
			return false
		}
	}
	return true
}

func generateAirshipOrder(seed uint32, orderSeq int, unlockedTiers int, machines map[string]*MachineState) AirshipOrder {
	maxTier := unlockedTiers - 1
	if maxTier < 0 {
		maxTier = 0
	}
	type cand struct {
		id       string
		kind     string
		baseSell int
	}
	pool := make([]cand, 0, 36)
	for _, p := range PlantCatalog {
		if !p.IsHybrid && p.Tier <= maxTier {
			pool = append(pool, cand{id: p.ID, kind: "crop", baseSell: p.BaseSell})
		}
	}
	for _, pr := range ProductCatalog {
		if ms := machines[pr.MachineID]; ms != nil && ms.Owned && canGrowIngredients(pr, maxTier) {
			pool = append(pool, cand{id: pr.ID, kind: "product", baseSell: pr.BaseSell})
		}
	}
	if len(pool) == 0 {
		pool = append(pool, cand{id: "sunflower", kind: "crop", baseSell: 36})
	}

	crates := make([]AirshipCrate, 3)
	grandGold := 0
	for i := 0; i < 3; i++ {
		h := SkyHash32(seed^0x7a1f, uint32(orderSeq)*977+uint32(i+1)*31)
		pick := pool[int(h)%len(pool)]
		qty := 2 + int((h>>8)%3)
		if pick.kind == "product" {
			qty = 1 + int((h>>8)%2)
		}
		rewardGold := (pick.baseSell * qty * 135) / 100
		if rewardGold < 60 {
			rewardGold = 60
		}
		crates[i] = AirshipCrate{
			CrateIndex: i,
			ItemID:     pick.id,
			ItemKind:   pick.kind,
			Quantity:   qty,
			RewardGold: rewardGold,
			RewardXP:   20 + qty*8 + maxTier*6,
			RewardDust: 3 + maxTier,
		}
		grandGold += rewardGold / 2
	}
	return AirshipOrder{
		OrderSeq:        orderSeq,
		Crates:          crates,
		GrandRewardGold: grandGold + 180 + maxTier*120,
		GrandRewardDust: 10 + maxTier*3,
		GrandRewardGems: 3 + maxTier/2,
		GrandRewardXP:   80 + maxTier*30,
	}
}

// Clone returns a deep copy of GardenState safe for lock-free JSON serialization.
func (s *GardenState) Clone() *GardenState {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Plots = slices.Clone(s.Plots)
	cp.Seeds = cloneIntMap(s.Seeds)
	cp.Crops = cloneIntMap(s.Crops)
	cp.RareCrops = cloneIntMap(s.RareCrops)
	cp.SparePots = cloneIntMap(s.SparePots)
	cp.GemsBag = cloneIntMap(s.GemsBag)
	cp.Products = cloneIntMap(s.Products)
	cp.Machines = make(map[string]*MachineState, len(s.Machines))
	for k, v := range s.Machines {
		if v != nil {
			vc := *v
			cp.Machines[k] = &vc
		}
	}
	cp.Airship.Crates = slices.Clone(s.Airship.Crates)
	cp.Pets = make(map[string]*PetState, len(s.Pets))
	for k, v := range s.Pets {
		if v != nil {
			vc := *v
			cp.Pets[k] = &vc
		}
	}
	cp.DiscoveredPlants = cloneBoolMap(s.DiscoveredPlants)
	cp.DiscoveredMutations = cloneBoolMap(s.DiscoveredMutations)
	cp.DiscoveredProducts = cloneBoolMap(s.DiscoveredProducts)
	cp.ClaimedAlmanacMilestones = cloneBoolMap(s.ClaimedAlmanacMilestones)
	cp.DailyQuests = slices.Clone(s.DailyQuests)
	cp.AppliedActionIDs = slices.Clone(s.AppliedActionIDs)

	// Deep-copy v2 extension fields.
	cp.DecorsBag = cloneIntMap(s.DecorsBag)
	if s.FloorDecors != nil {
		cp.FloorDecors = make(map[int][]string, len(s.FloorDecors))
		for k, v := range s.FloorDecors {
			cp.FloorDecors[k] = slices.Clone(v)
		}
	}
	cp.BoostersBag = cloneIntMap(s.BoostersBag)
	if s.ActiveBuffs != nil {
		ab := *s.ActiveBuffs
		cp.ActiveBuffs = &ab
	}
	if s.Campaign != nil {
		cp.Campaign = &CampaignProgressState{
			StarsByStage:         cloneIntMap(s.Campaign.StarsByStage),
			BestScoreByStage:     cloneIntMap(s.Campaign.BestScoreByStage),
			ClaimedChapterChests: cloneBoolMap(s.Campaign.ClaimedChapterChests),
		}
	}
	if s.Streak != nil {
		st := *s.Streak
		cp.Streak = &st
	}
	if s.GardenPass != nil {
		claimed := make(map[int]bool, len(s.GardenPass.ClaimedTiers))
		for k, v := range s.GardenPass.ClaimedTiers {
			claimed[k] = v
		}
		cp.GardenPass = &GardenPassState{
			Points:       s.GardenPass.Points,
			ClaimedTiers: claimed,
		}
	}
	cp.AchievementsClaimed = cloneBoolMap(s.AchievementsClaimed)
	cp.DailyChestsClaimed = cloneBoolMap(s.DailyChestsClaimed)
	cp.VisitorClaims = cloneBoolMap(s.VisitorClaims)
	return &cp
}

func cloneIntMap(src map[string]int) map[string]int {
	if src == nil {
		return nil
	}
	out := make(map[string]int, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func cloneBoolMap(src map[string]bool) map[string]bool {
	if src == nil {
		return nil
	}
	out := make(map[string]bool, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}
