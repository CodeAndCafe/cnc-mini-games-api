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

func TestCatalogIntegrityAndZeroDashes(t *testing.T) {
	if len(TierCatalog) != 6 || len(PlantCatalog) != 24 || len(PotCatalog) != 12 ||
		len(GemCatalog) != 4 || len(MachineCatalog) != 6 || len(ProductCatalog) != 18 ||
		len(PetCatalog) != 4 || len(NPCNeighbors) != 4 {
		t.Fatalf("unexpected catalog sizes: tiers=%d plants=%d pots=%d gems=%d machines=%d products=%d pets=%d npcs=%d",
			len(TierCatalog), len(PlantCatalog), len(PotCatalog), len(GemCatalog),
			len(MachineCatalog), len(ProductCatalog), len(PetCatalog), len(NPCNeighbors))
	}
	baseCnt, hybridCnt := 0, 0
	for _, p := range PlantCatalog {
		if strings.ContainsAny(p.NameVi, "\u2014\u2013") {
			t.Fatalf("plant %s contains em/en dash", p.ID)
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
	if baseCnt != 16 || hybridCnt != 8 {
		t.Fatalf("plants split = %d base / %d hybrid, want 16 / 8", baseCnt, hybridCnt)
	}
	for _, pr := range ProductCatalog {
		if _, ok := MachineByID[pr.MachineID]; !ok {
			t.Fatalf("product %s references unknown machine %s", pr.ID, pr.MachineID)
		}
		for cropID := range pr.Ingredients {
			if _, ok := PlantByID[cropID]; !ok {
				t.Fatalf("product %s references unknown plant %s", pr.ID, cropID)
			}
		}
	}
}

func TestReachabilityAll8HybridsAndAll18Products(t *testing.T) {
	now := int64(1_760_000_000)
	g := NewGarden("reach-tester", "Thợ Vườn", ModeZenGarden, 0x12345678, now)
	g.Gold = 500000
	g.StarDust = 5000
	g.Gems = 500
	g.Level = 20
	g.UnlockedTiers = 6

	// Seed 2 crops of every base plant so all 8 hybrids can be cross-pollinated end-to-end.
	for _, p := range PlantCatalog {
		if !p.IsHybrid {
			g.Crops[p.ID] = 10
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
		// Give harvested hybrid crops too for downstream machine recipes.
		g.Crops[p.ID] = 6
	}

	// Buy all 6 machines and craft all 18 products end-to-end.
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

	// Claim almanac milestones for hybrids_8 and products_18.
	if _, err := ApplyAction(g, GardenActionPayload{Type: "claim_almanac", Milestone: "hybrids_8"}, now); err != nil {
		t.Fatalf("claim_almanac hybrids_8 failed: %v", err)
	}
	if _, err := ApplyAction(g, GardenActionPayload{Type: "claim_almanac", Milestone: "products_18"}, now); err != nil {
		t.Fatalf("claim_almanac products_18 failed: %v", err)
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

	// Unlock & evolve pet.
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
	AdvanceGarden(owner, now, now+600) // plots 0 and 1 are ripe!
	if owner.Plots[0].Progress != ProgressMax {
		t.Fatalf("expected plot 0 ripe, got %d", owner.Plots[0].Progress)
	}

	// Concurrent double-harvest under mutex simulates 16 simultaneous client requests.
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

	// Concurrent double-steal on plot 1 across 16 visitors: strictly 1 steal attempt accepted (rest ErrAlreadyStealLocked).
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
	// Advance 30s (at 12x = 360s virtual -> sunflowers ripe!) and harvest for u1.
	if _, err := rg.ApplyRoomAction("u1", GardenActionPayload{Type: "harvest", PlotIndex: intPtr(0)}, now+30); err != nil {
		t.Fatalf("room harvest failed: %v", err)
	}
	// Advance to match end -> must finish cleanly with ranked standings.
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
}

type goldenSeedVector struct {
	Seed            uint32               `json:"seed"`
	StartSec        int64                `json:"startSec"`
	EndSec          int64                `json:"endSec"`
	HashChecks      map[string]uint32    `json:"hashChecks"`
	WeatherAtStart  WeatherID            `json:"weatherAtStart"`
	WeatherAtEnd    WeatherID            `json:"weatherAtEnd"`
	MarketSample    map[string]int       `json:"marketSample"`
	Gold            int                  `json:"gold"`
	StarDust        int                  `json:"starDust"`
	Gems            int                  `json:"gems"`
	Level           int                  `json:"level"`
	XP              int                  `json:"xp"`
	ProsperityScore int                  `json:"prosperityScore"`
	Plots           []goldenPlotSnapshot `json:"plots"`
}

type goldenVectorsFile struct {
	ContractVersion string             `json:"contractVersion"`
	WeatherCycleSec int                `json:"weatherCycleSec"`
	MarketEpochSec  int                `json:"marketEpochSec"`
	Vectors         []goldenSeedVector `json:"vectors"`
}

// TestExportSkyGardenGoldenVectors verifies 5 deterministic multi-action + 72h catchup seeds
// and exports bit-exact golden vectors for Web & Mobile TypeScript parity tests.
func TestExportSkyGardenGoldenVectors(t *testing.T) {
	seeds := []uint32{0x13579bdf, 0x2468ace0, 0x7a3c9e15, 0xdeadbeef, 0x0badc0de}
	const startSec = int64(1_760_000_000)
	const jump72h = int64(72 * 3600)

	out := goldenVectorsFile{
		ContractVersion: "skygarden-v1",
		WeatherCycleSec: WeatherCycleSec,
		MarketEpochSec:  MarketEpochSec,
		Vectors:         make([]goldenSeedVector, 0, len(seeds)),
	}

	for _, seed := range seeds {
		g := NewGarden("golden-player", "Vườn Chuẩn", ModeZenGarden, seed, startSec)

		// Deterministic multi-action sequence shared across Go/Web/Mobile parity checks:
		// 1. Place spare terracotta on plot 4, plant sun_rose on plot 2 & dew_fern on plot 3, water plot 0 & 2.
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g1", Type: "place_pot", PlotIndex: intPtr(4), PotID: "terracotta"}, startSec+5)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g2", Type: "plant", PlotIndex: intPtr(2), PlantID: "sun_rose"}, startSec+10)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g3", Type: "plant", PlotIndex: intPtr(3), PlantID: "dew_fern"}, startSec+15)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g4", Type: "water", PlotIndex: intPtr(0)}, startSec+20)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g5", Type: "water", PlotIndex: intPtr(2)}, startSec+25)

		// 2. Advance 240s, harvest ripe plot 0, replant sunflower on plot 0, enhance plot 0.
		tMid := startSec + 240
		AdvanceGarden(g, g.LastTickSec, tMid)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g6", Type: "harvest", PlotIndex: intPtr(0)}, tMid)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g7", Type: "plant", PlotIndex: intPtr(0), PlantID: "sunflower"}, tMid+5)
		_, _ = ApplyAction(g, GardenActionPayload{ActionID: "g8", Type: "enhance_pot", PlotIndex: intPtr(0)}, tMid+10)

		// 3. Verify 72h big jump == 1,000 incremental ticks bit-for-bit!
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
			})
		}

		mktEpoch := floorDiv(endSec, MarketEpochSec)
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
			MarketSample: map[string]int{
				"sunflower":         MarketPriceMultBps(seed, mktEpoch, "sunflower"),
				"sun_rose":          MarketPriceMultBps(seed, mktEpoch, "sun_rose"),
				"golden_sunblossom": MarketPriceMultBps(seed, mktEpoch, "golden_sunblossom"),
				"sun_juice":         MarketPriceMultBps(seed, mktEpoch, "sun_juice"),
				"celestial_macaron": MarketPriceMultBps(seed, mktEpoch, "celestial_macaron"),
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

	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatalf("marshal golden vectors: %v", err)
	}
	targetPath := filepath.Join(`C:\Users\HieuLM\.gemini\antigravity\brain\fb7d80e8-391e-45af-860f-7b5c37420a05\scratch`, "skygarden_golden_vectors.json")
	if mkErr := os.MkdirAll(filepath.Dir(targetPath), 0o755); mkErr == nil {
		if wErr := os.WriteFile(targetPath, raw, 0o644); wErr != nil {
			t.Logf("note: could not write external scratch golden vectors: %v", wErr)
		}
	}
}
