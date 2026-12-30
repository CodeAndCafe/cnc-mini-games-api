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
func WeatherAt(gardenSeed uint32, tsSec int64) WeatherSpec {
	epoch := floorDiv(tsSec, WeatherCycleSec)
	salt := uint32(epoch) * 0x9e3779b1
	roll := SkyHash32(gardenSeed, salt) % 100
	switch {
	case roll < 45:
		return WeatherCatalog[WeatherSunny]
	case roll < 75:
		return WeatherCatalog[WeatherRainy]
	case roll < 92:
		return WeatherCatalog[WeatherCrystalMist]
	default:
		return WeatherCatalog[WeatherMeteorShower]
	}
}

// MarketPriceMultBps returns the deterministic market price multiplier in [7000..15500] bps
// for itemID during marketEpoch = floor(tsSec / 300).
func MarketPriceMultBps(gardenSeed uint32, marketEpoch int64, itemID string) int {
	itemIdx, ok := MarketIndexByID[itemID]
	if !ok {
		return 10000
	}
	salt := uint32(marketEpoch)*131 + uint32(itemIdx)
	h := SkyHash32(gardenSeed^0x51a7, salt)
	return MarketMinMultBps + int(h%uint32(MarketMaxMultBps-MarketMinMultBps+1))
}

// MarketPricesAt computes the full deterministic market multiplier map for all 42 tradable items.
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

// NewGarden initializes a fresh Sky Garden matching Section 1 of the contract verbatim.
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
	}
}

func (s *GardenState) activePetBonuses() (speedBps, mutBps, pestDefBps, stealDefBps, pestRewardBps, airshipBonusBps int) {
	if s.ActivePetID == "" {
		return
	}
	ps := s.Pets[s.ActivePetID]
	spec, ok := PetByID[s.ActivePetID]
	if !ok || ps == nil || !ps.Unlocked || ps.Stage < 1 {
		return
	}
	idx := ps.Stage - 1
	if idx > 2 {
		idx = 2
	}
	return spec.SpeedBps[idx], spec.MutBps[idx], spec.PestDefBps[idx], spec.StealDefBps[idx], spec.PestRewardBps, spec.AirshipBonusBps
}

func plotModifiers(plot PlotState) (speedBps, mutBps, pestDefBps, stealDefBps, goldBonusBps int) {
	if pot, ok := PotByID[plot.PotID]; ok {
		speedBps += pot.SpeedBps
		mutBps += pot.MutBps
		pestDefBps += pot.PestDefBps
		stealDefBps += pot.StealDefBps
	}
	lvl := plot.PotLevel
	if lvl < 0 {
		lvl = 0
	}
	if lvl > MaxPotLevel {
		lvl = MaxPotLevel
	}
	speedBps += lvl * 500
	mutBps += lvl * 60
	goldBonusBps += lvl * 400
	stealDefBps += lvl * 500
	if gem, ok := GemByID[plot.GemID]; ok {
		speedBps += gem.SpeedBps
		mutBps += gem.MutBps
		pestDefBps += gem.PestDefBps
		stealDefBps += gem.StealDefBps
	}
	return
}

// AdvanceGarden steps the garden deterministically from fromSec to toSec along exact
// WEATHER_CYCLE_SEC = 180 boundaries using pure integer math with remainder carry so
// 1 big 72h jump produces bit-exact identical state to 1,000 incremental ticks.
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

	petSpeed, petMut, petPestDef, _, _, _ := s.activePetBonuses()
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
		dt := stepEnd - cur
		dtEff := dt * int64(s.TimeScale)
		weather := WeatherAt(s.GardenSeed, cur)

		// Advance plots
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
			if weather.AutoWater && pl.Progress < ProgressMax {
				pl.Watered = true
			}
			if pl.Progress < ProgressMax {
				potSpeed, potMut, _, _, _ := plotModifiers(*pl)
				waterBonus := 0
				if pl.Watered {
					waterBonus = WateredSpeedBps
				}
				pestPenalty := 0
				switch pl.Pest {
				case PestBug:
					pestPenalty = BugPenaltyBps
				case PestCrow:
					pestPenalty = CrowPenaltyBps
				}
				effSpeed := weather.SpeedBps + potSpeed + petSpeed + waterBonus - pestPenalty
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
						rollPlotMutation(s.GardenSeed, pl, plant, weather, potMut+petMut, epoch)
					} else {
						pl.Progress = int(nextProg)
					}
				}
			}

			// Deterministic pest spawn strictly on crossed epoch boundary.
			if crossedBoundary && pl.Pest == PestNone && pl.Progress >= 2000 && pl.Progress < 9500 {
				_, _, potPestDef, _, _ := plotModifiers(*pl)
				basePest := (1400 * weather.PestBps) / 10000
				chance := basePest - (potPestDef+petPestDef)/2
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

	s.LastTickSec = toSec
	s.Weather = WeatherAt(s.GardenSeed, toSec)
	s.MarketEpoch = floorDiv(toSec, MarketEpochSec)

	// Reset daily quests on UTC day rollover.
	dayKey := floorDiv(toSec, 86400)
	if dayKey > s.DailyDayKey {
		s.DailyDayKey = dayKey
		s.DailyQuests = defaultDailyQuests()
	}

	s.enforceInvariants()
	s.ProsperityScore = ComputeProsperityScore(s)
}

func rollPlotMutation(seed uint32, pl *PlotState, plant PlantSpec, weather WeatherSpec, bonusMutBps int, epoch int64) {
	if pl.Mutation != MutationNone {
		return
	}
	totalMut := plant.BaseMutBps + weather.MutBonusBps + bonusMutBps
	if totalMut < 0 {
		totalMut = 0
	}
	if totalMut > 8500 {
		totalMut = 8500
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
	} else if weather.ID == WeatherMeteorShower {
		band += 20
		if band > 99 {
			band = 99
		}
	}
	switch {
	case band >= 85:
		pl.Mutation = MutationNebula
	case band >= 55:
		pl.Mutation = MutationCrystal
	default:
		pl.Mutation = MutationGolden
	}
}

func (s *GardenState) enforceInvariants() {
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
	pool := make([]cand, 0, 24)
	for _, p := range PlantCatalog {
		if !p.IsHybrid && p.Tier <= maxTier {
			pool = append(pool, cand{id: p.ID, kind: "crop", baseSell: p.BaseSell})
		}
	}
	for _, pr := range ProductCatalog {
		if ms := machines[pr.MachineID]; ms != nil && ms.Owned {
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
	return &cp
}

func cloneIntMap(src map[string]int) map[string]int {
	out := make(map[string]int, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func cloneBoolMap(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}
