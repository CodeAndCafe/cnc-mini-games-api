package skygarden

// HydrateGardenState seamlessly upgrades any legacy v1 (48-plot) or partial v2 GardenState
// in place to the full 80-plot v2 schema with zero data loss.
// Returns false only if g is nil or structurally corrupt (fewer than LegacyTotalPlots plots).
func HydrateGardenState(g *GardenState) bool {
	if g == nil || len(g.Plots) < LegacyTotalPlots || len(g.Plots) > TotalPlots {
		return false
	}

	// 1. Expand 48-plot legacy gardens cleanly to 80 plots while preserving plots 0..47 untouched.
	if len(g.Plots) < TotalPlots {
		expanded := make([]PlotState, TotalPlots)
		copy(expanded, g.Plots)
		for i := len(g.Plots); i < TotalPlots; i++ {
			expanded[i] = PlotState{
				PlotIndex: i,
				Mutation:  MutationNone,
				Pest:      PestNone,
			}
		}
		g.Plots = expanded
	}
	for i := range g.Plots {
		g.Plots[i].PlotIndex = i
		if g.Plots[i].Mutation == "" {
			g.Plots[i].Mutation = MutationNone
		}
		if g.Plots[i].Pest == "" {
			g.Plots[i].Pest = PestNone
		}
	}

	g.SchemaVersion = SchemaVersionV2
	if !IsValidMode(g.Mode) {
		g.Mode = ModeZenGarden
	}
	if g.TimeScale <= 0 {
		g.TimeScale = 1
	}

	// 2. Initialize all required v1 and v2 maps safely without clearing existing keys.
	if g.Seeds == nil {
		g.Seeds = map[string]int{}
	}
	if g.Crops == nil {
		g.Crops = map[string]int{}
	}
	if g.RareCrops == nil {
		g.RareCrops = map[string]int{}
	}
	if g.SparePots == nil {
		g.SparePots = map[string]int{}
	}
	if g.GemsBag == nil {
		g.GemsBag = map[string]int{}
	}
	if g.Products == nil {
		g.Products = map[string]int{}
	}
	if g.DiscoveredPlants == nil {
		g.DiscoveredPlants = map[string]bool{}
	}
	if g.DiscoveredMutations == nil {
		g.DiscoveredMutations = map[string]bool{}
	}
	if g.DiscoveredProducts == nil {
		g.DiscoveredProducts = map[string]bool{}
	}
	if g.ClaimedAlmanacMilestones == nil {
		g.ClaimedAlmanacMilestones = map[string]bool{}
	}
	if g.DecorsBag == nil {
		g.DecorsBag = map[string]int{}
	}
	if g.FloorDecors == nil {
		g.FloorDecors = map[int][]string{}
	}
	for tierIdx, slots := range g.FloorDecors {
		if tierIdx < 0 || tierIdx >= NumTiers {
			delete(g.FloorDecors, tierIdx)
			continue
		}
		norm := make([]string, DecorsPerTier)
		for i := 0; i < DecorsPerTier && i < len(slots); i++ {
			if slots[i] != "" {
				if _, ok := DecorByID[slots[i]]; ok {
					norm[i] = slots[i]
				}
			}
		}
		g.FloorDecors[tierIdx] = norm
	}
	if g.BoostersBag == nil {
		g.BoostersBag = map[string]int{}
	}
	if g.ActiveBuffs == nil {
		g.ActiveBuffs = &ActiveBuffsState{}
	}
	if g.Campaign == nil {
		g.Campaign = &CampaignProgressState{}
	}
	if g.Campaign.StarsByStage == nil {
		g.Campaign.StarsByStage = map[string]int{}
	}
	if g.Campaign.BestScoreByStage == nil {
		g.Campaign.BestScoreByStage = map[string]int{}
	}
	if g.Campaign.ClaimedChapterChests == nil {
		g.Campaign.ClaimedChapterChests = map[string]bool{}
	}
	if g.Streak == nil {
		g.Streak = &StreakState{}
	}
	if g.GardenPass == nil {
		g.GardenPass = &GardenPassState{}
	}
	if g.GardenPass.ClaimedTiers == nil {
		g.GardenPass.ClaimedTiers = map[int]bool{}
	}
	if g.AchievementsClaimed == nil {
		g.AchievementsClaimed = map[string]bool{}
	}
	if g.DailyChestsClaimed == nil {
		g.DailyChestsClaimed = map[string]bool{}
	}
	if g.VisitorClaims == nil {
		g.VisitorClaims = map[string]bool{}
	}
	if g.AppliedActionIDs == nil {
		g.AppliedActionIDs = []string{}
	}

	// Sync legacy almanac milestone claims with unified achievements map.
	for id, claimed := range g.ClaimedAlmanacMilestones {
		if claimed {
			g.AchievementsClaimed[id] = true
		}
	}
	for _, ms := range AlmanacMilestones {
		if g.AchievementsClaimed[ms.ID] {
			g.ClaimedAlmanacMilestones[ms.ID] = true
		}
	}

	// 3. Ensure all 8 MachineCatalog entries exist (preserving existing owned/craft states).
	if g.Machines == nil {
		g.Machines = make(map[string]*MachineState, len(MachineCatalog))
	}
	for _, m := range MachineCatalog {
		if g.Machines[m.ID] == nil {
			g.Machines[m.ID] = &MachineState{MachineID: m.ID}
		}
	}

	// 4. Ensure all 8 PetCatalog entries exist (preserving existing unlocked/stage states).
	if g.Pets == nil {
		g.Pets = make(map[string]*PetState, len(PetCatalog))
	}
	for _, pet := range PetCatalog {
		if g.Pets[pet.ID] == nil {
			ps := &PetState{PetID: pet.ID}
			if pet.ID == "cloud_puppy" && g.ActivePetID == "cloud_puppy" {
				ps.Unlocked = true
				ps.Stage = 1
			}
			g.Pets[pet.ID] = ps
		}
	}

	// 5. Ensure all 6 v2 Daily Quests exist without losing existing v1 quest progress.
	ensureDailyQuests(g)

	// 6. Ensure Weather and Airship are valid.
	if _, ok := WeatherCatalog[g.Weather.ID]; !ok {
		g.Weather = EffectiveWeatherAt(g, g.LastTickSec)
	}
	if len(g.Airship.Crates) == 0 {
		seq := g.Airship.OrderSeq
		if seq <= 0 {
			seq = 1
		}
		g.Airship = generateAirshipOrder(g.GardenSeed, seq, g.UnlockedTiers, g.Machines)
	}

	g.enforceInvariants()
	g.ProsperityScore = ComputeProsperityScore(g)
	return true
}

func ensureDailyQuests(g *GardenState) {
	defaults := defaultDailyQuests()
	if len(g.DailyQuests) == 0 {
		g.DailyQuests = defaults
		return
	}
	have := make(map[string]bool, len(g.DailyQuests))
	for _, q := range g.DailyQuests {
		have[q.ID] = true
	}
	for _, dq := range defaults {
		if !have[dq.ID] {
			g.DailyQuests = append(g.DailyQuests, dq)
		}
	}
}
