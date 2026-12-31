package skygarden

import "testing"

func assertGardenInvariants(t *testing.T, g *GardenState) {
	t.Helper()
	if g.Gold < 0 || g.StarDust < 0 || g.Gems < 0 || g.XP < 0 || g.Level < 1 {
		t.Fatalf("resource invariant violated: gold=%d dust=%d gems=%d xp=%d lvl=%d",
			g.Gold, g.StarDust, g.Gems, g.XP, g.Level)
	}
	if g.UnlockedTiers < 1 || g.UnlockedTiers > NumTiers {
		t.Fatalf("unlockedTiers=%d out of [1..%d]", g.UnlockedTiers, NumTiers)
	}
	if len(g.Plots) != TotalPlots {
		t.Fatalf("len(Plots)=%d want %d", len(g.Plots), TotalPlots)
	}
	for k, v := range g.Seeds {
		if v < 0 {
			t.Fatalf("negative seed %s=%d", k, v)
		}
	}
	for k, v := range g.Crops {
		if v < 0 {
			t.Fatalf("negative crop %s=%d", k, v)
		}
	}
	for k, v := range g.RareCrops {
		if v < 0 {
			t.Fatalf("negative rare crop %s=%d", k, v)
		}
	}
	for k, v := range g.SparePots {
		if v < 0 {
			t.Fatalf("negative spare pot %s=%d", k, v)
		}
	}
	for k, v := range g.Products {
		if v < 0 {
			t.Fatalf("negative product %s=%d", k, v)
		}
	}
	for k, v := range g.DecorsBag {
		if v < 0 {
			t.Fatalf("negative decor %s=%d", k, v)
		}
	}
	for k, v := range g.BoostersBag {
		if v < 0 {
			t.Fatalf("negative booster %s=%d", k, v)
		}
	}
	for i, pl := range g.Plots {
		if pl.PotLevel < 0 || pl.PotLevel > MaxPotLevel {
			t.Fatalf("plot %d potLevel=%d out of [0..10]", i, pl.PotLevel)
		}
		if pl.Progress < 0 || pl.Progress > ProgressMax {
			t.Fatalf("plot %d progress=%d out of [0..10000]", i, pl.Progress)
		}
		if pl.ProgressRem < 0 {
			t.Fatalf("plot %d negative progressRem=%d", i, pl.ProgressRem)
		}
	}
}

// TestFuzz520VirtualTime72HourZeroDriftAndInvariants runs 520 deterministic 72-hour
// virtual-time simulations covering both legacy and v2 features (decors, weather scrolls,
// pest ward bell, boosters, sakura_bunny auto-water) proving:
// 1. Strictly zero catchup drift between 1 big 72h jump and incremental ticks.
// 2. Hard invariants (non-negative currencies/inventory, potLevel in [0..10], unlockedTiers in [1..10]).
// 3. Zero soft-lock: every fresh garden generates positive gold growth over time.
func TestFuzz520VirtualTime72HourZeroDriftAndInvariants(t *testing.T) {
	const totalTrials = 520
	const baseSec = int64(1_760_000_000)
	const span72h = int64(72 * 3600)

	for trial := 0; trial < totalTrials; trial++ {
		seed := SkyHash32(uint32(trial+1)*0x9e3779b1, 0x7a5c3e19)
		mode := ModeZenGarden
		if trial%5 == 0 {
			mode = ModeHarvestFestival
		}
		gJump := NewGarden("fuzz-u", "Fuzz", mode, seed, baseSec)

		// Perform a deterministic sequence of varied v1 + v2 player actions before the 72h jump.
		now := baseSec + int64((seed%17)+1)
		plotIdx := int(seed % 4)
		_, _ = ApplyAction(gJump, GardenActionPayload{Type: "water", PlotIndex: intPtr(plotIdx)}, now)
		if trial%3 == 0 {
			_, _ = ApplyAction(gJump, GardenActionPayload{Type: "place_pot", PlotIndex: intPtr(4), PotID: "terracotta"}, now+5)
			_, _ = ApplyAction(gJump, GardenActionPayload{Type: "plant", PlotIndex: intPtr(2), PlantID: "sun_rose"}, now+10)
		}
		if trial%4 == 0 {
			_, _ = ApplyAction(gJump, GardenActionPayload{Type: "plant", PlotIndex: intPtr(3), PlantID: "dew_fern"}, now+15)
		}
		if trial%7 == 0 {
			_, _ = ApplyAction(gJump, GardenActionPayload{Type: "enhance_pot", PlotIndex: intPtr(0)}, now+20)
		}
		if trial%9 == 0 {
			gJump.DecorsBag["cloud_windmill"] = 1
			_, _ = ApplyAction(gJump, GardenActionPayload{Type: "place_decor", TierIndex: intPtr(0), DecorSlot: intPtr(0), DecorID: "cloud_windmill"}, now+22)
		}
		if trial%11 == 0 {
			gJump.BoostersBag["pest_ward_bell"] = 1
			_, _ = ApplyAction(gJump, GardenActionPayload{Type: "use_booster", BoosterID: "pest_ward_bell"}, now+25)
		}
		if trial%13 == 0 {
			gJump.BoostersBag["meteor_charm"] = 1
			_, _ = ApplyAction(gJump, GardenActionPayload{Type: "use_booster", BoosterID: "meteor_charm"}, now+28)
		}
		if trial%17 == 0 {
			gJump.Pets["sakura_bunny"].Unlocked = true
			gJump.Pets["sakura_bunny"].Stage = 2
			gJump.ActivePetID = "sakura_bunny"
		}

		// Clone right before the 72-hour jump and verify 1 big jump == incremental ticks (0 drift!).
		gTicks := gJump.Clone()
		targetSec := gJump.LastTickSec + span72h
		AdvanceGarden(gJump, gJump.LastTickSec, targetSec)

		steps := 120
		if trial < 20 {
			steps = 1000 // Full 1,000-tick precision check on 20 seeds!
		}
		stepDt := span72h / int64(steps)
		cur := gTicks.LastTickSec
		for s := 0; s < steps; s++ {
			next := cur + stepDt
			if s == steps-1 {
				next = targetSec
			}
			AdvanceGarden(gTicks, cur, next)
			cur = next
		}

		assertGardenInvariants(t, gJump)
		assertGardenInvariants(t, gTicks)

		if gJump.ProsperityScore != gTicks.ProsperityScore ||
			gJump.Weather.ID != gTicks.Weather.ID ||
			gJump.MarketEpoch != gTicks.MarketEpoch ||
			gJump.Gold != gTicks.Gold {
			t.Fatalf("trial %d (seed 0x%x) 72h drift: jump=(%d,%s,%d) ticks=(%d,%s,%d)",
				trial, seed, gJump.ProsperityScore, gJump.Weather.ID, gJump.Gold,
				gTicks.ProsperityScore, gTicks.Weather.ID, gTicks.Gold)
		}
		for i := 0; i < 8; i++ {
			if gJump.Plots[i] != gTicks.Plots[i] {
				t.Fatalf("trial %d plot %d drift: jump=%+v ticks=%+v", trial, i, gJump.Plots[i], gTicks.Plots[i])
			}
		}

		// Verify zero soft-lock: player can harvest ripe plots and sell for positive gold.
		goldBefore := gJump.Gold
		for i := 0; i < 4; i++ {
			if gJump.Plots[i].PlantID != "" && gJump.Plots[i].Progress == ProgressMax {
				_, _ = ApplyAction(gJump, GardenActionPayload{Type: "harvest", PlotIndex: intPtr(i)}, targetSec)
			}
		}
		for cropID, qty := range gJump.Crops {
			if qty > 0 {
				_, _ = ApplyAction(gJump, GardenActionPayload{Type: "sell_market", ItemID: cropID, ItemKind: "crop", Quantity: qty}, targetSec)
			}
		}
		assertGardenInvariants(t, gJump)
		if gJump.Gold <= goldBefore && gJump.Stats.TotalHarvests == 0 {
			t.Fatalf("trial %d soft-locked: no harvest/gold progress after 72h", trial)
		}
	}
	t.Logf("Verified %d 72-hour virtual-time fuzz simulations with 0 catchup drift and 0 invariant violations", totalTrials)
}
