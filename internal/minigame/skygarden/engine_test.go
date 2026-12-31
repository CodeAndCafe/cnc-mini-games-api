package skygarden

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func intPtr(v int) *int { return &v }

func assertNoDashes(t *testing.T, label, text string) {
	t.Helper()
	if strings.ContainsAny(text, "\u2014\u2013") {
		t.Fatalf("%s contains forbidden em/en dash: %q", label, text)
	}
}

func TestCatalogIntegrityAndZeroDashes(t *testing.T) {
	if len(TierCatalog) != 10 || len(PlantCatalog) != 36 || len(PotCatalog) != 16 ||
		len(GemCatalog) != 4 || len(MachineCatalog) != 8 || len(ProductCatalog) != 24 ||
		len(PetCatalog) != 8 || len(DecorCatalog) != 8 || len(BoosterCatalog) != 8 ||
		len(WeatherCatalog) != 6 || len(CampaignStageCatalog) != 18 || len(ChapterStarChests) != 6 ||
		len(DailyChestCatalog) != 3 || len(StreakRewardCatalog) != 7 || len(GardenPassCatalog) != 30 ||
		len(AchievementCatalog) != 24 || len(VisitorCatalog) != 4 || len(NPCNeighbors) != 4 ||
		len(MarketItemOrder) != 60 {
		t.Fatalf("unexpected v2 catalog sizes: tiers=%d plants=%d pots=%d gems=%d machines=%d products=%d pets=%d decors=%d boosters=%d weathers=%d stages=%d chests=%d dailyChests=%d streak=%d pass=%d ach=%d visitors=%d npcs=%d market=%d",
			len(TierCatalog), len(PlantCatalog), len(PotCatalog), len(GemCatalog),
			len(MachineCatalog), len(ProductCatalog), len(PetCatalog), len(DecorCatalog),
			len(BoosterCatalog), len(WeatherCatalog), len(CampaignStageCatalog), len(ChapterStarChests),
			len(DailyChestCatalog), len(StreakRewardCatalog), len(GardenPassCatalog),
			len(AchievementCatalog), len(VisitorCatalog), len(NPCNeighbors), len(MarketItemOrder))
	}

	// Verify exact star unlock thresholds on Tiers 0..9
	wantStars := [NumTiers]int{0, 3, 8, 14, 20, 27, 33, 40, 46, 52}
	for i, ts := range TierCatalog {
		assertNoDashes(t, "tier.NameVi", ts.NameVi)
		assertNoDashes(t, "tier.PassiveDescVi", ts.PassiveDescVi)
		if ts.Index != i || ts.UnlockStars != wantStars[i] {
			t.Fatalf("tier %d mismatch: idx=%d stars=%d want %d", i, ts.Index, ts.UnlockStars, wantStars[i])
		}
	}

	baseCnt, hybridCnt := 0, 0
	validRarities := map[PlantRarity]bool{
		RarityCommon: true, RarityUncommon: true, RarityRare: true,
		RarityEpic: true, RarityLegendary: true, RarityMythic: true,
	}
	for _, p := range PlantCatalog {
		assertNoDashes(t, "plant "+p.ID, p.NameVi)
		if !validRarities[p.Rarity] {
			t.Fatalf("plant %s invalid rarity %q", p.ID, p.Rarity)
		}
		if p.IsHybrid {
			hybridCnt++
			if _, ok := HybridRecipeByAB[p.ParentA+"+"+p.ParentB]; !ok {
				t.Fatalf("hybrid %s missing recipe lookup", p.ID)
			}
		} else {
			baseCnt++
		}
	}
	if baseCnt != 24 || hybridCnt != 12 {
		t.Fatalf("plants split = %d base / %d hybrid, want 24 / 12", baseCnt, hybridCnt)
	}

	for _, pr := range ProductCatalog {
		assertNoDashes(t, "product "+pr.ID, pr.NameVi)
		if _, ok := MachineByID[pr.MachineID]; !ok {
			t.Fatalf("product %s references unknown machine %s", pr.ID, pr.MachineID)
		}
		for cropID := range pr.Ingredients {
			if _, ok := PlantByID[cropID]; !ok {
				t.Fatalf("product %s references unknown plant %s", pr.ID, cropID)
			}
		}
	}
	for _, d := range DecorCatalog {
		assertNoDashes(t, "decor "+d.ID, d.NameVi)
	}
	for _, b := range BoosterCatalog {
		assertNoDashes(t, "booster "+b.ID, b.NameVi)
	}
	for _, st := range CampaignStageCatalog {
		assertNoDashes(t, "stage "+st.ID, st.TitleVi)
	}
	for _, a := range AchievementCatalog {
		assertNoDashes(t, "achievement "+a.ID, a.LabelVi)
	}
	for _, v := range VisitorCatalog {
		assertNoDashes(t, "visitor "+v.ID, v.NameVi)
		for _, o := range v.Offers {
			assertNoDashes(t, "offer "+v.ID, o.LabelVi)
		}
	}

	// Verify MarketItemOrder preserves legacy 42 entries at indices 0..41,
	// 12 new plants at 42..53, and 6 new products at 54..59.
	if MarketIndexByID["sunflower"] != 0 ||
		MarketIndexByID["celestial_bonsai"] != 23 ||
		MarketIndexByID["sun_juice"] != 24 ||
		MarketIndexByID["celestial_macaron"] != 41 ||
		MarketIndexByID["volt_lily"] != 42 ||
		MarketIndexByID["eternal_world_tree"] != 53 ||
		MarketIndexByID["volt_tonic"] != 54 ||
		MarketIndexByID["galaxy_crown_mantle"] != 59 {
		t.Fatalf("MarketItemOrder index mismatch: sunflower=%d bonsai=%d juice=%d macaron=%d volt=%d worldtree=%d tonic=%d mantle=%d",
			MarketIndexByID["sunflower"], MarketIndexByID["celestial_bonsai"],
			MarketIndexByID["sun_juice"], MarketIndexByID["celestial_macaron"],
			MarketIndexByID["volt_lily"], MarketIndexByID["eternal_world_tree"],
			MarketIndexByID["volt_tonic"], MarketIndexByID["galaxy_crown_mantle"])
	}
}

func TestReachabilityAll12HybridsAndAll24Products(t *testing.T) {
	now := int64(1_760_000_000)
	g := NewGarden("reach-tester", "Thợ Vườn", ModeZenGarden, 0x12345678, now)
	g.Gold = 5_000_000
	g.StarDust = 10_000
	g.Gems = 1_000
	g.Level = 40
	g.UnlockedTiers = NumTiers

	// Seed crops of every base plant so all 12 hybrids can be cross-pollinated end-to-end.
	for _, p := range PlantCatalog {
		if !p.IsHybrid {
			g.Crops[p.ID] = 10
			g.DiscoveredPlants[p.ID] = true
		}
	}
	for _, p := range PlantCatalog {
		if !p.IsHybrid {
			continue
		}
		if _, err := ApplyAction(g, GardenActionPayload{
			Type:    "start_hybrid",
			ParentA: p.ParentA,
			ParentB: p.ParentB,
		}, now); err != nil {
			t.Fatalf("start_hybrid %s (%s+%s) failed: %v", p.ID, p.ParentA, p.ParentB, err)
		}
		now += HybridCraftSec + 5
		if _, err := ApplyAction(g, GardenActionPayload{Type: "collect_hybrid"}, now); err != nil {
			t.Fatalf("collect_hybrid %s failed: %v", p.ID, err)
		}
		if g.Seeds[p.ID] < 2 || !g.DiscoveredPlants[p.ID] {
			t.Fatalf("hybrid %s not granted/discovered: seeds=%d", p.ID, g.Seeds[p.ID])
		}
		g.Crops[p.ID] = 6
	}

	// Buy all 8 machines and craft all 24 products end-to-end.
	for _, m := range MachineCatalog {
		if _, err := ApplyAction(g, GardenActionPayload{Type: "buy_machine", MachineID: m.ID}, now); err != nil {
			t.Fatalf("buy_machine %s failed: %v", m.ID, err)
		}
	}
	for _, pr := range ProductCatalog {
		if _, err := ApplyAction(g, GardenActionPayload{Type: "start_craft", RecipeID: pr.ID}, now); err != nil {
			t.Fatalf("start_craft %s failed: %v", pr.ID, err)
		}
		now += int64(pr.CraftSec) + 5
		if _, err := ApplyAction(g, GardenActionPayload{Type: "collect_craft", MachineID: pr.MachineID}, now); err != nil {
			t.Fatalf("collect_craft %s failed: %v", pr.ID, err)
		}
		if g.Products[pr.ID] < 1 || !g.DiscoveredProducts[pr.ID] {
			t.Fatalf("product %s not produced/discovered", pr.ID)
		}
	}

	// Claim legacy almanac milestones & new v2 achievements, verifying mutual deduplication.
	if _, err := ApplyAction(g, GardenActionPayload{Type: "claim_almanac", Milestone: "hybrids_8"}, now); err != nil {
		t.Fatalf("claim_almanac hybrids_8 failed: %v", err)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "claim_achievement", AchievementID: "hybrids_8"}, now); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatalf("expected ErrAlreadyClaimed when double-claiming hybrids_8 via achievement, got %v", err)
	}
	for _, aid := range []string{"products_18", "hybrids_12", "products_24", "plants_36"} {
		if _, err := ApplyAction(g, GardenActionPayload{Type: "claim_achievement", AchievementID: aid}, now); err != nil {
			t.Fatalf("claim_achievement %s failed: %v", aid, err)
		}
	}
}

func TestV2ActionsDecorsBoostersBatchCampaignStreakPassVisitorAndHydration(t *testing.T) {
	now := int64(1_760_000_000)
	g := NewGarden("v2-player", "Mây 2.0", ModeZenGarden, 0x2468ace0, now)
	g.Gold = 100_000
	g.StarDust = 500
	g.Gems = 200

	// 1. Decors: buy, place, swap, remove
	if _, err := ApplyAction(g, GardenActionPayload{Type: "buy_decor", DecorID: "cloud_windmill", Quantity: 1}, now); err != nil {
		t.Fatalf("buy_decor: %v", err)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "place_decor", TierIndex: intPtr(0), DecorSlot: intPtr(0), DecorID: "cloud_windmill"}, now); err != nil {
		t.Fatalf("place_decor: %v", err)
	}
	if g.FloorDecors[0][0] != "cloud_windmill" {
		t.Fatalf("expected cloud_windmill in floor 0 slot 0, got %+v", g.FloorDecors[0])
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "remove_decor", TierIndex: intPtr(0), DecorSlot: intPtr(0)}, now); err != nil {
		t.Fatalf("remove_decor: %v", err)
	}
	if g.DecorsBag["cloud_windmill"] != 1 || g.FloorDecors[0][0] != "" {
		t.Fatalf("remove_decor did not return to bag: bag=%d slot=%q", g.DecorsBag["cloud_windmill"], g.FloorDecors[0][0])
	}

	// 2. Boosters: plot-targeted + global + weather override + lucky clover + auto harvester
	if _, err := ApplyAction(g, GardenActionPayload{Type: "buy_booster", BoosterID: "quick_dew", Quantity: 2}, now); err != nil {
		t.Fatalf("buy_booster: %v", err)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "use_booster", BoosterID: "golden_fertilizer", PlotIndex: intPtr(0)}, now); err != nil {
		t.Fatalf("use golden_fertilizer: %v", err)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "use_booster", BoosterID: "mutation_serum", PlotIndex: intPtr(0)}, now); err != nil {
		t.Fatalf("use mutation_serum: %v", err)
	}
	if !g.Plots[0].BoostFert || !g.Plots[0].BoostMut {
		t.Fatalf("plot 0 boost flags not set: %+v", g.Plots[0])
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "use_booster", BoosterID: "quick_dew", PlotIndex: intPtr(0)}, now); err != nil {
		t.Fatalf("use quick_dew: %v", err)
	}
	if g.Plots[0].Progress < 4000 || !g.Plots[0].Watered {
		t.Fatalf("quick_dew failed: prog=%d watered=%v", g.Plots[0].Progress, g.Plots[0].Watered)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "use_booster", BoosterID: "pest_ward_bell"}, now); err != nil {
		t.Fatalf("use pest_ward_bell: %v", err)
	}
	if g.ActiveBuffs.PestWardUntilSec != now+900 {
		t.Fatalf("pest ward until = %d want %d", g.ActiveBuffs.PestWardUntilSec, now+900)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "use_booster", BoosterID: "meteor_charm"}, now); err != nil {
		t.Fatalf("use meteor_charm: %v", err)
	}
	if g.Weather.ID != WeatherMeteorShower {
		t.Fatalf("expected meteor_shower override, got %s", g.Weather.ID)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "use_booster", BoosterID: "rain_caller_scroll"}, now); err != nil {
		t.Fatalf("use rain_caller_scroll: %v", err)
	}
	if g.Weather.ID != WeatherRainy {
		t.Fatalf("expected rainy override, got %s", g.Weather.ID)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "use_booster", BoosterID: "lucky_clover_talisman"}, now); err != nil {
		t.Fatalf("use lucky_clover_talisman: %v", err)
	}
	if g.ActiveBuffs.LuckyEnhanceCharges != 1 {
		t.Fatalf("expected 1 lucky enhance charge, got %d", g.ActiveBuffs.LuckyEnhanceCharges)
	}

	// 3. Batch actions: plant plots 2 & 3, advance to ripe, harvest with auto_harvester_drone & batch_harvest
	if _, err := ApplyAction(g, GardenActionPayload{Type: "batch_plant", PlotIndices: []int{2, 3, 2}, PlantID: "sunflower"}, now); err != nil {
		t.Fatalf("batch_plant: %v", err)
	}
	if g.Plots[2].PlantID != "sunflower" || g.Plots[3].PlantID != "sunflower" {
		t.Fatalf("batch_plant failed on plots 2,3")
	}
	now += 400
	AdvanceGarden(g, g.LastTickSec, now)
	// Plots 0..3 are ripe; plot 0 had BoostFert so yields 4 crops!
	cropsBefore := g.Crops["sunflower"]
	if _, err := ApplyAction(g, GardenActionPayload{Type: "batch_harvest", PlotIndices: []int{0, 1, 0}}, now); err != nil {
		t.Fatalf("batch_harvest: %v", err)
	}
	if g.Crops["sunflower"]-cropsBefore != 6 { // 4 (plot 0 BoostFert) + 2 (plot 1)
		t.Fatalf("expected +6 sunflowers from batch_harvest (4+2), got +%d", g.Crops["sunflower"]-cropsBefore)
	}
	// Auto-harvester drone harvests remaining ripe plots 2 & 3
	if _, err := ApplyAction(g, GardenActionPayload{Type: "use_booster", BoosterID: "auto_harvester_drone"}, now); err != nil {
		t.Fatalf("auto_harvester_drone: %v", err)
	}
	if g.Plots[2].PlantID != "" || g.Plots[3].PlantID != "" {
		t.Fatalf("auto_harvester_drone did not clear ripe plots 2 & 3")
	}

	// 4. Campaign stages 1-1 & 1-2 (6 stars total -> unlocks T2 for 0 gold & unlocks ch1 chest!)
	if _, err := ApplyAction(g, GardenActionPayload{Type: "complete_campaign_stage", StageID: "1-2", Stars: 3, Score: 1000}, now); !errors.Is(err, ErrRequirementNotMet) {
		t.Fatalf("expected ErrRequirementNotMet skipping 1-1, got %v", err)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "complete_campaign_stage", StageID: "1-1", Stars: 3, Score: 1500}, now); err != nil {
		t.Fatalf("complete 1-1: %v", err)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "complete_campaign_stage", StageID: "1-2", Stars: 3, Score: 2400}, now); err != nil {
		t.Fatalf("complete 1-2: %v", err)
	}
	if g.TotalCampaignStars() != 6 {
		t.Fatalf("expected 6 campaign stars, got %d", g.TotalCampaignStars())
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "claim_chapter_chest", ChapterID: "ch1"}, now); err != nil {
		t.Fatalf("claim_chapter_chest ch1: %v", err)
	}
	// Star-unlock T2 for free (Level 1, 6 stars >= 3 required!)
	goldBeforeTier := g.Gold
	g.Level = 1
	if _, err := ApplyAction(g, GardenActionPayload{Type: "unlock_tier", TierIndex: intPtr(1)}, now); err != nil {
		t.Fatalf("star-unlock tier 1: %v", err)
	}
	if g.UnlockedTiers != 2 || g.Gold < goldBeforeTier {
		t.Fatalf("expected free star-unlock for T2: unlocked=%d goldBefore=%d after=%d", g.UnlockedTiers, goldBeforeTier, g.Gold)
	}

	// 5. 7-Day Login Streak across 7 consecutive days + duplicate check
	streakSec := now
	for day := 1; day <= 7; day++ {
		if _, err := ApplyAction(g, GardenActionPayload{Type: "claim_streak"}, streakSec); err != nil {
			t.Fatalf("claim_streak day %d: %v", day, err)
		}
		if g.Streak.Day != day {
			t.Fatalf("streak day=%d want %d", g.Streak.Day, day)
		}
		if _, err := ApplyAction(g, GardenActionPayload{Type: "claim_streak"}, streakSec+60); !errors.Is(err, ErrAlreadyClaimed) {
			t.Fatalf("expected ErrAlreadyClaimed same day, got %v", err)
		}
		streakSec += 86400
	}
	// Day 8 wraps cleanly back to Day 1
	if _, err := ApplyAction(g, GardenActionPayload{Type: "claim_streak"}, streakSec); err != nil {
		t.Fatalf("claim_streak wrap day 1: %v", err)
	}
	if g.Streak.Day != 1 {
		t.Fatalf("expected streak wrap to day 1, got %d", g.Streak.Day)
	}

	// 6. Garden Pass tier 1 claim
	if g.GardenPass.Points < GardenPassPointsForTier(1) {
		t.Fatalf("expected enough mastery points for pass tier 1, got %d", g.GardenPass.Points)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "claim_garden_pass", PassTier: intPtr(1)}, streakSec); err != nil {
		t.Fatalf("claim_garden_pass tier 1: %v", err)
	}

	// 7. Daily chest at 2 completed quests
	g.DailyQuests[0].Progress = g.DailyQuests[0].Target
	g.DailyQuests[1].Progress = g.DailyQuests[1].Target
	if _, err := ApplyAction(g, GardenActionPayload{Type: "claim_daily_chest", ChestID: "daily_2"}, streakSec); err != nil {
		t.Fatalf("claim_daily_chest daily_2: %v", err)
	}

	// 8. Visiting Sky Merchant trade + duplicate protection + next epoch refresh
	if _, err := ApplyAction(g, GardenActionPayload{Type: "trade_visitor", OfferIndex: intPtr(0)}, streakSec); err != nil {
		t.Fatalf("trade_visitor offer 0: %v", err)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "trade_visitor", OfferIndex: intPtr(0)}, streakSec+10); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatalf("expected ErrAlreadyClaimed on duplicate visitor offer, got %v", err)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "trade_visitor", OfferIndex: intPtr(0)}, streakSec+VisitorEpochSec); err != nil {
		t.Fatalf("expected visitor offer refresh on next 30-min epoch, got %v", err)
	}

	// 9. Hot Deals return 2 distinct items at 18000 bps
	hotDeals := MarketHotDealsAt(g.GardenSeed, streakSec)
	if len(hotDeals) != 2 || hotDeals[0] == hotDeals[1] {
		t.Fatalf("invalid hot deals: %+v", hotDeals)
	}
	prices := MarketPricesAt(g.GardenSeed, streakSec)
	if prices[hotDeals[0]] != MarketHotDealMultBps || prices[hotDeals[1]] != MarketHotDealMultBps {
		t.Fatalf("hot deals did not return 18000 bps: %d, %d", prices[hotDeals[0]], prices[hotDeals[1]])
	}

	// 10. Prism mutation eligibility check
	prismFound := false
	for seedTry := uint32(1); seedTry < 5000 && !prismFound; seedTry++ {
		pl := PlotState{PlotIndex: 56, PlantID: "prism_orchid", PlantSeq: 1, BoostMut: true, Mutation: MutationNone}
		rollPlotMutation(seedTry, &pl, PlantByID["prism_orchid"], WeatherCatalog[WeatherAuroraStorm], 3000, 10, "star_phoenix")
		if pl.Mutation == MutationPrism {
			prismFound = true
		}
	}
	if !prismFound {
		t.Fatalf("expected prism mutation to roll when eligible")
	}
	if MutationValueMultiplierBps(MutationPrism) != 60000 {
		t.Fatalf("prism value multiplier = %d want 60000", MutationValueMultiplierBps(MutationPrism))
	}
}

func TestHydrateLegacyV1Garden48PlotsTo80Plots(t *testing.T) {
	// Construct a realistic legacy v1 48-plot JSON payload with nil v2 fields and only 4 quests / 6 machines / 4 pets.
	legacyPlots := make([]PlotState, LegacyTotalPlots)
	for i := 0; i < LegacyTotalPlots; i++ {
		legacyPlots[i] = PlotState{PlotIndex: i, Mutation: MutationNone, Pest: PestNone}
	}
	legacyPlots[0] = PlotState{PlotIndex: 0, PotID: "dragon_jade", PotLevel: 5, GemID: "gem_sun", PlantID: "star_jasmine", PlantSeq: 12, Progress: 6400, Watered: true, Mutation: MutationNone, Pest: PestNone}
	legacy := map[string]any{
		"ownerId":       "legacy-user-1",
		"ownerName":     "Cựu Binh Vườn Mây",
		"mode":          "zen_garden",
		"gardenSeed":    uint32(0x13579bdf),
		"timeScale":     1,
		"lastTickSec":   int64(1_760_000_000),
		"gold":          4200,
		"starDust":      88,
		"gems":          35,
		"level":         12,
		"xp":            150,
		"nextLevelXp":   XPForNextLevel(12),
		"unlockedTiers": 6,
		"plots":         legacyPlots,
		"seeds":         map[string]int{"star_jasmine": 4},
		"crops":         map[string]int{"sunflower": 9},
		"machines": map[string]any{
			"juice_press": map[string]any{"machineId": "juice_press", "owned": true},
		},
		"pets": map[string]any{
			"cloud_dragon": map[string]any{"petId": "cloud_dragon", "unlocked": true, "stage": 2},
		},
		"activePetId":              "cloud_dragon",
		"discoveredPlants":         map[string]bool{"sunflower": true, "star_jasmine": true},
		"claimedAlmanacMilestones": map[string]bool{"plants_4": true},
		"dailyDayKey":              int64(20370),
		"dailyQuests": []DailyQuestState{
			{ID: "harvest_crops", LabelVi: "Thu hoạch 6 cây trên mây", Progress: 3, Target: 6, RewardGold: 220, RewardDust: 6, RewardGems: 2},
		},
		// Also verify JSON nulls inside floorDecors array decode cleanly to empty strings
		"floorDecors": map[string][]any{
			"0": {"cloud_windmill", nil, nil},
		},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy: %v", err)
	}

	var hydrated GardenState
	if err := json.Unmarshal(raw, &hydrated); err != nil {
		t.Fatalf("unmarshal legacy: %v", err)
	}
	if !HydrateGardenState(&hydrated) {
		t.Fatalf("HydrateGardenState returned false on valid 48-plot v1 garden")
	}
	if len(hydrated.Plots) != TotalPlots || hydrated.SchemaVersion != SchemaVersionV2 {
		t.Fatalf("hydration failed: plots=%d schema=%d", len(hydrated.Plots), hydrated.SchemaVersion)
	}
	if hydrated.Plots[0].PlantID != "star_jasmine" || hydrated.Plots[0].PotLevel != 5 || hydrated.Plots[0].Progress != 6400 {
		t.Fatalf("plot 0 data lost during hydration: %+v", hydrated.Plots[0])
	}
	if hydrated.Plots[79].PlotIndex != 79 || hydrated.Plots[79].Mutation != MutationNone || hydrated.Plots[79].Pest != PestNone {
		t.Fatalf("new plot 79 improperly initialized: %+v", hydrated.Plots[79])
	}
	if len(hydrated.Machines) != len(MachineCatalog) || !hydrated.Machines["juice_press"].Owned {
		t.Fatalf("machines not hydrated properly: count=%d", len(hydrated.Machines))
	}
	if len(hydrated.Pets) != len(PetCatalog) || !hydrated.Pets["cloud_dragon"].Unlocked || hydrated.Pets["cloud_dragon"].Stage != 2 {
		t.Fatalf("pets not hydrated properly: count=%d", len(hydrated.Pets))
	}
	if len(hydrated.DailyQuests) != 6 || hydrated.DailyQuests[0].Progress != 3 {
		t.Fatalf("daily quests not hydrated properly: len=%d prog0=%d", len(hydrated.DailyQuests), hydrated.DailyQuests[0].Progress)
	}
	if !hydrated.AchievementsClaimed["plants_4"] {
		t.Fatalf("legacy ClaimedAlmanacMilestones not synced to AchievementsClaimed")
	}
	if len(hydrated.FloorDecors[0]) != DecorsPerTier || hydrated.FloorDecors[0][0] != "cloud_windmill" || hydrated.FloorDecors[0][1] != "" {
		t.Fatalf("floorDecors null slots not normalized: %+v", hydrated.FloorDecors[0])
	}

	// Corrupt garden (< 48 plots) must be rejected cleanly
	corrupt := GardenState{Plots: make([]PlotState, 10)}
	if HydrateGardenState(&corrupt) {
		t.Fatalf("expected HydrateGardenState to reject 10-plot corrupt garden")
	}
}

func TestPotEnhancePityGemAirshipPetsAndIdempotency(t *testing.T) {
	now := int64(1_760_000_000)
	g := NewGarden("p1", "Mây Trắng", ModeZenGarden, 0xabcdef01, now)
	g.Gold = 50000
	g.StarDust = 2000

	// Enhance plot 0 all the way to +10; level must NEVER drop even on failure.
	prevLvl := 0
	for attempts := 0; attempts < 60 && g.Plots[0].PotLevel < MaxPotLevel; attempts++ {
		_, err := ApplyAction(g, GardenActionPayload{Type: "enhance_pot", PlotIndex: intPtr(0)}, now)
		if err != nil {
			t.Fatalf("enhance_pot attempt %d failed: %v", attempts, err)
		}
		if g.Plots[0].PotLevel < prevLvl {
			t.Fatalf("pot level dropped from %d to %d", prevLvl, g.Plots[0].PotLevel)
		}
		prevLvl = g.Plots[0].PotLevel
	}
	if g.Plots[0].PotLevel != MaxPotLevel {
		t.Fatalf("pot failed to reach +10 with pity, got +%d", g.Plots[0].PotLevel)
	}

	// Inlay gem & idempotency check.
	res1, err := ApplyAction(g, GardenActionPayload{
		ActionID:  "act-inlay-1",
		Type:      "inlay_gem",
		PlotIndex: intPtr(0),
		GemID:     "gem_sun",
	}, now)
	if err != nil || !res1.Success || g.Plots[0].GemID != "gem_sun" {
		t.Fatalf("inlay_gem failed: res=%+v err=%v", res1, err)
	}
	goldAfter := g.Gold
	resDup, err := ApplyAction(g, GardenActionPayload{
		ActionID:  "act-inlay-1",
		Type:      "inlay_gem",
		PlotIndex: intPtr(0),
		GemID:     "gem_sun",
	}, now)
	if err != nil || !resDup.Deduplicated || g.Gold != goldAfter {
		t.Fatalf("duplicate actionId was not deduplicated: res=%+v gold=%d want=%d", resDup, g.Gold, goldAfter)
	}

	// Unlock & evolve pet (both legacy & new v2 pet).
	if _, err := ApplyAction(g, GardenActionPayload{Type: "unlock_pet", PetID: "cloud_dragon"}, now); err != nil {
		t.Fatalf("unlock_pet failed: %v", err)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "evolve_pet", PetID: "cloud_dragon"}, now); err != nil {
		t.Fatalf("evolve_pet 2 failed: %v", err)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "evolve_pet", PetID: "cloud_dragon"}, now); err != nil {
		t.Fatalf("evolve_pet 3 failed: %v", err)
	}
	if g.Pets["cloud_dragon"].Stage != 3 {
		t.Fatalf("cloud_dragon stage=%d want 3", g.Pets["cloud_dragon"].Stage)
	}

	// Fulfill all 3 airship crates -> grand chest launch & sequence increment.
	origSeq := g.Airship.OrderSeq
	for i := 0; i < 3; i++ {
		c := g.Airship.Crates[i]
		if c.ItemKind == "product" {
			g.Products[c.ItemID] += c.Quantity
		} else {
			g.Crops[c.ItemID] += c.Quantity
		}
		if _, err := ApplyAction(g, GardenActionPayload{Type: "fulfill_airship", CrateIndex: intPtr(i)}, now); err != nil {
			t.Fatalf("fulfill_airship crate %d failed: %v", i, err)
		}
	}
	if g.Stats.AirshipsLaunched != 1 || g.Airship.OrderSeq != origSeq+1 {
		t.Fatalf("airship did not launch: launched=%d seq=%d", g.Stats.AirshipsLaunched, g.Airship.OrderSeq)
	}
}

func TestConcurrentAntiDoubleHarvestAndAntiDoubleSteal(t *testing.T) {
	now := int64(1_760_000_000)
	owner := NewGarden("owner-1", "Chủ Vườn", ModeZenGarden, 0x55aa55aa, now)
	AdvanceGarden(owner, now, now+600)
	if owner.Plots[0].Progress != ProgressMax {
		t.Fatalf("expected plot 0 ripe, got %d", owner.Plots[0].Progress)
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	successes := 0
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mu.Lock()
			defer mu.Unlock()
			if _, err := ApplyAction(owner, GardenActionPayload{Type: "harvest", PlotIndex: intPtr(0)}, now+600); err == nil {
				successes++
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("concurrent double-harvest allowed %d successes, want strictly 1", successes)
	}

	owner.Plots[1].Progress = ProgressMax
	owner.Plots[1].StealLocked = false
	stealAccepted := 0
	stealLockedErrs := 0
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			visitor := NewGarden("vis-"+string(rune('a'+idx)), "Khách", ModeZenGarden, uint32(1000+idx), now+600)
			mu.Lock()
			defer mu.Unlock()
			_, err := InteractNeighbor(visitor, owner, NeighborInteractPayload{Action: "steal", PlotIndex: 1}, now+600)
			if err == nil {
				stealAccepted++
			} else if errors.Is(err, ErrAlreadyStealLocked) {
				stealLockedErrs++
			}
		}(i)
	}
	wg.Wait()
	if stealAccepted != 1 || stealLockedErrs != 15 {
		t.Fatalf("concurrent steal gate failed: accepted=%d lockedErrs=%d want 1/15", stealAccepted, stealLockedErrs)
	}
}

func TestRoomModesHarvestFestivalAndCoopBeanstalk(t *testing.T) {
	now := int64(1_760_000_000)
	players := []RoomPlayerConfig{
		{ID: "u1", SeatIndex: 0, PlayerType: PlayerTypeUser, DisplayName: "An", CurrentELO: 1200},
		{ID: "bot1", SeatIndex: 1, PlayerType: PlayerTypeBot, DisplayName: "Bot Mây", IsBot: true, BotDifficulty: AIMedium, CurrentELO: 1200},
	}
	rg, err := NewRoomGame("match-1", ModeHarvestFestival, players, 180, now)
	if err != nil {
		t.Fatalf("NewRoomGame failed: %v", err)
	}
	if _, err := rg.ApplyRoomAction("u1", GardenActionPayload{Type: "harvest", PlotIndex: intPtr(0)}, now+30); err != nil {
		t.Fatalf("room harvest failed: %v", err)
	}
	finished := rg.Tick(now + 185)
	if !finished || rg.Phase != RoomPhaseFinished || len(rg.FinalStandings) != 2 || rg.WinnerID == "" {
		t.Fatalf("expected finished festival match: finished=%v phase=%s standings=%d", finished, rg.Phase, len(rg.FinalStandings))
	}
	if rg.FinalStandings[0].Placement != 1 || rg.FinalStandings[1].Placement != 2 {
		t.Fatalf("invalid standings placements: %+v", rg.FinalStandings)
	}
}

type goldenPlotSnapshot struct {
	PlotIndex   int          `json:"plotIndex"`
	PotID       string       `json:"potId,omitempty"`
	PotLevel    int          `json:"potLevel"`
	PlantID     string       `json:"plantId,omitempty"`
	PlantSeq    int          `json:"plantSeq"`
	Progress    int          `json:"progress"`
	ProgressRem int64        `json:"progressRem"`
	Watered     bool         `json:"watered"`
	Mutation    MutationTier `json:"mutation"`
	Pest        PestType     `json:"pest"`
	BoostFert   bool         `json:"boostFert,omitempty"`
	BoostMut    bool         `json:"boostMut,omitempty"`
}

type goldenSeedVector struct {
	Seed            uint32               `json:"seed"`
	StartSec        int64                `json:"startSec"`
	EndSec          int64                `json:"endSec"`
	HashChecks      map[string]uint32    `json:"hashChecks"`
	WeatherAtStart  WeatherID            `json:"weatherAtStart"`
	WeatherAtEnd    WeatherID            `json:"weatherAtEnd"`
	HotDealsAtEnd   []string             `json:"hotDealsAtEnd"`
	VisitorAtEnd    string               `json:"visitorAtEnd"`
	MarketSample    map[string]int       `json:"marketSample"`
	Gold            int                  `json:"gold"`
	StarDust        int                  `json:"starDust"`
	Gems            int                  `json:"gems"`
	Level           int                  `json:"level"`
	XP              int                  `json:"xp"`
	ProsperityScore int                  `json:"prosperityScore"`
	Plots           []goldenPlotSnapshot `json:"plots"`
}

type goldenHydrationVector struct {
	LegacyJSON              json.RawMessage `json:"legacyJson"`
	ExpectedPlotCount       int             `json:"expectedPlotCount"`
	ExpectedSchemaVersion   int             `json:"expectedSchemaVersion"`
	ExpectedGold            int             `json:"expectedGold"`
	ExpectedLevel           int             `json:"expectedLevel"`
	ExpectedUnlockedTiers   int             `json:"expectedUnlockedTiers"`
	ExpectedPlot0PlantID    string          `json:"expectedPlot0PlantId"`
	ExpectedPlot0Progress   int             `json:"expectedPlot0Progress"`
	ExpectedMachineCount    int             `json:"expectedMachineCount"`
	ExpectedPetCount        int             `json:"expectedPetCount"`
	ExpectedDailyQuestCount int             `json:"expectedDailyQuestCount"`
	ExpectedProsperityScore int             `json:"expectedProsperityScore"`
}

type goldenVectorsFile struct {
	ContractVersion string                `json:"contractVersion"`
	NumTiers        int                   `json:"numTiers"`
	PlotsPerTier    int                   `json:"plotsPerTier"`
	TotalPlots      int                   `json:"totalPlots"`
	WeatherCycleSec int                   `json:"weatherCycleSec"`
	MarketEpochSec  int                   `json:"marketEpochSec"`
	VisitorEpochSec int                   `json:"visitorEpochSec"`
	Vectors         []goldenSeedVector    `json:"vectors"`
	HydrationCheck  goldenHydrationVector `json:"hydrationCheck"`
}

// TestExportSkyGardenGoldenVectors verifies 5 deterministic multi-action + 72h catchup seeds
// plus v1->v2 hydration and exports bit-exact golden vectors to testdata/skygarden_golden_vectors.json.
func TestExportSkyGardenGoldenVectors(t *testing.T) {
	seeds := []uint32{0x13579bdf, 0x2468ace0, 0x7a3c9e15, 0xdeadbeef, 0x0badc0de}
	const startSec = int64(1_760_000_000)
	const jump72h = int64(72 * 3600)

	out := goldenVectorsFile{
		ContractVersion: ContractVersion,
		NumTiers:        NumTiers,
		PlotsPerTier:    PlotsPerTier,
		TotalPlots:      TotalPlots,
		WeatherCycleSec: WeatherCycleSec,
		MarketEpochSec:  MarketEpochSec,
		VisitorEpochSec: VisitorEpochSec,
		Vectors:         make([]goldenSeedVector, 0, len(seeds)),
	}

	for _, seed := range seeds {
		g := NewGarden("golden-player", "Vườn Chuẩn", ModeZenGarden, seed, startSec)

		// Deterministic multi-action sequence shared across Go/Web/Mobile parity checks:
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g1", Type: "place_pot", PlotIndex: intPtr(4), PotID: "terracotta"}, startSec+5)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g2", Type: "plant", PlotIndex: intPtr(2), PlantID: "sun_rose"}, startSec+10)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g3", Type: "plant", PlotIndex: intPtr(3), PlantID: "dew_fern"}, startSec+15)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g4", Type: "water", PlotIndex: intPtr(0)}, startSec+20)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g5", Type: "water", PlotIndex: intPtr(2)}, startSec+25)

		// Advance 240s, harvest ripe plot 0, replant sunflower on plot 0, enhance plot 0.
		tMid := startSec + 240
		AdvanceGarden(g, g.LastTickSec, tMid)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g6", Type: "harvest", PlotIndex: intPtr(0)}, tMid)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g7", Type: "plant", PlotIndex: intPtr(0), PlantID: "sunflower"}, tMid+5)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g8", Type: "enhance_pot", PlotIndex: intPtr(0)}, tMid+10)

		// Verify 72h big jump == 1,000 incremental ticks bit-for-bit!
		endSec := tMid + 10 + jump72h
		gStep := g.Clone()
		AdvanceGarden(g, g.LastTickSec, endSec)

		stepSize := jump72h / 1000
		cur := gStep.LastTickSec
		for i := 0; i < 1000; i++ {
			next := cur + stepSize
			if i == 999 {
				next = endSec
			}
			AdvanceGarden(gStep, cur, next)
			cur = next
		}
		if g.ProsperityScore != gStep.ProsperityScore || g.Gold != gStep.Gold || g.Weather.ID != gStep.Weather.ID {
			t.Fatalf("seed 0x%x 72h jump drift: jump=(%d,%d,%s) step=(%d,%d,%s)",
				seed, g.ProsperityScore, g.Gold, g.Weather.ID, gStep.ProsperityScore, gStep.Gold, gStep.Weather.ID)
		}
		for i := 0; i < 8; i++ {
			if g.Plots[i] != gStep.Plots[i] {
				t.Fatalf("seed 0x%x plot %d drift:\njump=%+v\nstep=%+v", seed, i, g.Plots[i], gStep.Plots[i])
			}
		}

		plots := make([]goldenPlotSnapshot, 0, 8)
		for i := 0; i < 8; i++ {
			pl := g.Plots[i]
			plots = append(plots, goldenPlotSnapshot{
				PlotIndex:   pl.PlotIndex,
				PotID:       pl.PotID,
				PotLevel:    pl.PotLevel,
				PlantID:     pl.PlantID,
				PlantSeq:    pl.PlantSeq,
				Progress:    pl.Progress,
				ProgressRem: pl.ProgressRem,
				Watered:     pl.Watered,
				Mutation:    pl.Mutation,
				Pest:        pl.Pest,
				BoostFert:   pl.BoostFert,
				BoostMut:    pl.BoostMut,
			})
		}

		mktEpoch := floorDiv(endSec, MarketEpochSec)
		vis, _ := ActiveVisitorAt(seed, endSec)
		out.Vectors = append(out.Vectors, goldenSeedVector{
			Seed:     seed,
			StartSec: startSec,
			EndSec:   endSec,
			HashChecks: map[string]uint32{
				"salt_0":          SkyHash32(seed, 0),
				"salt_1":          SkyHash32(seed, 1),
				"salt_0x9e3779b1": SkyHash32(seed, 0x9e3779b1),
			},
			WeatherAtStart: WeatherAt(seed, startSec).ID,
			WeatherAtEnd:   WeatherAt(seed, endSec).ID,
			HotDealsAtEnd:  MarketHotDealsAt(seed, endSec),
			VisitorAtEnd:   vis.ID,
			MarketSample: map[string]int{
				"sunflower":           MarketPriceMultBps(seed, mktEpoch, "sunflower"),
				"sun_rose":            MarketPriceMultBps(seed, mktEpoch, "sun_rose"),
				"golden_sunblossom":   MarketPriceMultBps(seed, mktEpoch, "golden_sunblossom"),
				"sun_juice":           MarketPriceMultBps(seed, mktEpoch, "sun_juice"),
				"celestial_macaron":   MarketPriceMultBps(seed, mktEpoch, "celestial_macaron"),
				"volt_lily":           MarketPriceMultBps(seed, mktEpoch, "volt_lily"),
				"eternal_world_tree":  MarketPriceMultBps(seed, mktEpoch, "eternal_world_tree"),
				"galaxy_crown_mantle": MarketPriceMultBps(seed, mktEpoch, "galaxy_crown_mantle"),
			},
			Gold:            g.Gold,
			StarDust:        g.StarDust,
			Gems:            g.Gems,
			Level:           g.Level,
			XP:              g.XP,
			ProsperityScore: g.ProsperityScore,
			Plots:           plots,
		})
	}

	// Build canonical v1 (48-plot) -> v2 (80-plot) hydration check vector.
	v1Plots := make([]PlotState, LegacyTotalPlots)
	for i := 0; i < LegacyTotalPlots; i++ {
		v1Plots[i] = PlotState{PlotIndex: i, Mutation: MutationNone, Pest: PestNone}
	}
	v1Plots[0] = PlotState{PlotIndex: 0, PotID: "sky_ceramic", PotLevel: 3, PlantID: "water_lotus", PlantSeq: 5, Progress: 5200, Watered: true, Mutation: MutationNone, Pest: PestNone}
	legacyObj := map[string]any{
		"ownerId":       "v1-migration-golden",
		"ownerName":     "Vườn Cũ",
		"mode":          "zen_garden",
		"gardenSeed":    uint32(0x13579bdf),
		"timeScale":     1,
		"lastTickSec":   startSec,
		"weather":       WeatherCatalog[WeatherSunny],
		"marketEpoch":   floorDiv(startSec, MarketEpochSec),
		"gold":          2850,
		"starDust":      42,
		"gems":          19,
		"level":         6,
		"xp":            95,
		"nextLevelXp":   XPForNextLevel(6),
		"unlockedTiers": 3,
		"plots":         v1Plots,
		"seeds":         map[string]int{"water_lotus": 5},
		"crops":         map[string]int{"sunflower": 8},
		"rareCrops":     map[string]int{},
		"sparePots":     map[string]int{"terracotta": 2},
		"gemsBag":       map[string]int{},
		"products":      map[string]int{},
		"machines": map[string]any{
			"juice_press": map[string]any{"machineId": "juice_press", "owned": true},
		},
		"pets": map[string]any{
			"cloud_puppy": map[string]any{"petId": "cloud_puppy", "unlocked": true, "stage": 2},
		},
		"activePetId":              "cloud_puppy",
		"discoveredPlants":         map[string]bool{"sunflower": true, "water_lotus": true},
		"discoveredMutations":      map[string]bool{},
		"discoveredProducts":       map[string]bool{},
		"claimedAlmanacMilestones": map[string]bool{},
		"dailyDayKey":              floorDiv(startSec, 86400),
		"dailyQuests":              defaultDailyQuests()[:4],
		"stats":                    GardenStats{TotalHarvests: 14, PeakPotLevel: 3},
	}
	legacyRaw, err := json.Marshal(legacyObj)
	if err != nil {
		t.Fatalf("marshal legacy golden: %v", err)
	}
	var hyd GardenState
	if err := json.Unmarshal(legacyRaw, &hyd); err != nil || !HydrateGardenState(&hyd) {
		t.Fatalf("hydrate golden failed: %v", err)
	}
	out.HydrationCheck = goldenHydrationVector{
		LegacyJSON:              legacyRaw,
		ExpectedPlotCount:       len(hyd.Plots),
		ExpectedSchemaVersion:   hyd.SchemaVersion,
		ExpectedGold:            hyd.Gold,
		ExpectedLevel:           hyd.Level,
		ExpectedUnlockedTiers:   hyd.UnlockedTiers,
		ExpectedPlot0PlantID:    hyd.Plots[0].PlantID,
		ExpectedPlot0Progress:   hyd.Plots[0].Progress,
		ExpectedMachineCount:    len(hyd.Machines),
		ExpectedPetCount:        len(hyd.Pets),
		ExpectedDailyQuestCount: len(hyd.DailyQuests),
		ExpectedProsperityScore: hyd.ProsperityScore,
	}

	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatalf("marshal golden vectors: %v", err)
	}
	targetPath := filepath.Join("testdata", "skygarden_golden_vectors.json")
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		t.Fatalf("mkdir testdata: %v", err)
	}
	if err := os.WriteFile(targetPath, raw, 0o644); err != nil {
		t.Fatalf("write golden vectors to %s: %v", targetPath, err)
	}
}
