package gunny

import (
	"bytes"
	"fmt"
	"math"
	"testing"
)

func makeTest1v1Game(t *testing.T, mapID MapID, w1, w2 WeaponID, seed int64) *GameState {
	t.Helper()
	g, err := NewGame(NewGameConfig{
		GameID:        "test-match",
		RoomCode:      "TST001",
		Mode:          ModeSoloPvP,
		MapID:         mapID,
		BotDifficulty: BotMedium,
		Seed:          seed,
		Players: []PlayerConfig{
			{ID: "p1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: w1, AvatarID: AvatarKnight},
			{ID: "p2", PlayerType: PlayerTypeBot, DisplayName: "Bot", Team: 2, IsBot: true, BotDifficulty: BotMedium, WeaponID: w2, AvatarID: AvatarRanger},
		},
	})
	if err != nil {
		t.Fatalf("NewGame failed: %v", err)
	}
	return g
}

func TestTerrainDualLayerDiggingAndBitExactReplay(t *testing.T) {
	for _, mapID := range OrderedMapIDs {
		mask := GenerateMapTerrain(mapID)
		if len(mask.Fore) != 45000 || len(mask.Bedrock) != 45000 {
			t.Fatalf("map %s bitmap size = (%d, %d), want (45000, 45000)", mapID, len(mask.Fore), len(mask.Bedrock))
		}
		ms := GetMapSpec(mapID)
		for _, sx := range ms.Team1SpawnsX {
			if y, ok := mask.FindSurfaceNear(sx, 450); !ok || y >= AbyssY {
				t.Fatalf("map %s team1 spawn x=%d failed to land on ground: y=%d ok=%v", mapID, sx, y, ok)
			}
		}
		for _, sx := range ms.Team2SpawnsX {
			if y, ok := mask.FindSurfaceNear(sx, 450); !ok || y >= AbyssY {
				t.Fatalf("map %s team2 spawn x=%d failed to land on ground: y=%d ok=%v", mapID, sx, y, ok)
			}
		}
	}

	// Verify Bedrock is strictly indestructible while Fore is dug and replayed bit-identically.
	t1 := GenerateMapTerrain(MapBridge)
	if !t1.IsBedrock(120, 660) {
		t.Fatal("expected bedrock at bridge left cliff anchor (120, 660)")
	}
	craters := []CraterRecord{
		{X: 120, Y: 660, Radius: 50},
		{X: 600, Y: 560, Radius: 44},
		{X: 600, Y: 580, Radius: 44},
	}
	for _, c := range craters {
		t1.DigCrater(c.X, c.Y, c.Radius)
	}
	if !t1.IsBedrock(120, 660) || !t1.IsSolid(120, 660) {
		t.Fatal("bedrock cell must remain solid after crater digging")
	}

	t2 := GenerateMapTerrain(MapBridge)
	t2.ApplyCraters(craters)
	if !bytes.Equal(t1.Fore, t2.Fore) || !bytes.Equal(t1.Bedrock, t2.Bedrock) {
		t.Fatal("replayed craters did not yield bit-identical terrain masks")
	}

	// Verify walk energy consumption (1 Energy/px = 2 Energy per STEP_X=2) and steep crater trapping.
	g := makeTest1v1Game(t, MapGulu, WeaponLuudan, WeaponLuudan, 42)
	g.ActiveActorID = "p1"
	p1 := g.ActiveActor()
	startX := p1.X
	startEnergy := p1.Energy
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionMove, Direction: 1, Steps: 5}); err != nil {
		t.Fatalf("move failed: %v", err)
	}
	movedPx := p1.X - startX
	if movedPx <= 0 || startEnergy-p1.Energy != movedPx {
		t.Fatalf("expected 1 Energy/px walk deduction: moved=%dpx energyDelta=%d", movedPx, startEnergy-p1.Energy)
	}

	// Dig a deep steep well around p1 -> MAX_CLIMB_Y=7 blocks climbing straight out!
	g.Terrain.DigCrater(p1.X, p1.Y+18, 22)
	if ny, ok := g.Terrain.FindGroundY(p1.X, p1.Y); ok {
		p1.Y = ny
	}
	// Carve vertical walls directly beside p1 at +-2px taller than MaxClimbY
	for wy := p1.Y - 24; wy <= p1.Y; wy += 2 {
		g.Terrain.SetFore(p1.X+StepX, wy, true)
		g.Terrain.SetFore(p1.X-StepX, wy, true)
	}
	_, _, canR, _ := g.Terrain.FindNextWalkPoint(p1.X, p1.Y, 1)
	_, _, canL, _ := g.Terrain.FindNextWalkPoint(p1.X, p1.Y, -1)
	if canR || canL {
		t.Fatalf("expected steep vertical crater wall > 7px to trap actor (canL=%v canR=%v)", canL, canR)
	}
}

func TestPhysicsDeterminismWindWalkSpreadAndGuideHoming(t *testing.T) {
	// 1. Cross-map flight scaling check (45 deg pwr=72 & classic 65 deg pwr=82).
	flatMask := NewTerrainMask()
	flatMask.FillRectFore(0, 600, 1599, 660)

	sim45 := SimulateProjectile(ProjectileSimInput{
		StartX: 250, StartY: 576, AngleDeg: 45, Facing: 1, Power: 72,
		MapID: MapBridge, Wind: 0, Ball: BallPhysicsParams{Weight: 1, Wind: 1, Drag: 1, Mass: 1},
		Terrain: flatMask,
	})
	if sim45.HitType != "terrain" || sim45.ImpactX < 1200 || sim45.ImpactX > 1550 || sim45.FlightSteps >= 120 {
		t.Fatalf("45 deg pwr=72 range anomaly: hit=%s x=%.1f steps=%d", sim45.HitType, sim45.ImpactX, sim45.FlightSteps)
	}

	sim65 := SimulateProjectile(ProjectileSimInput{
		StartX: 250, StartY: 576, AngleDeg: 65, Facing: 1, Power: 82,
		MapID: MapBridge, Wind: 0, Ball: BallPhysicsParams{Weight: 1, Wind: 1, Drag: 1, Mass: 1},
		Terrain: flatMask,
	})
	if sim65.HitType != "terrain" || sim65.ImpactX < 1150 || sim65.ImpactX > 1500 || sim65.FlightSteps >= 120 {
		t.Fatalf("65 deg pwr=82 high-arc anomaly: hit=%s x=%.1f steps=%d", sim65.HitType, sim65.ImpactX, sim65.FlightSteps)
	}

	// 2. Wind random walk re-rolls target cleanly upon crossing (fixing BaseGunnyII Bug #3).
	rng := NewDeterministicRNG(99)
	w, target := 0, 5
	rerolled := false
	for i := 0; i < 20; i++ {
		prevTarget := target
		w, target = StepWindRandomWalk(w, target, rng, -40, 40, 10)
		if w < -40 || w > 40 {
			t.Fatalf("wind out of bounds: %d", w)
		}
		if target != prevTarget {
			rerolled = true
		}
	}
	if !rerolled {
		t.Fatal("wind random walk never re-rolled nextWindTenths after crossing target")
	}

	// 3. Exact determinism across two identical games.
	g1 := makeTest1v1Game(t, MapBridge, WeaponLuudan, WeaponSamset, 123456)
	g2 := makeTest1v1Game(t, MapBridge, WeaponLuudan, WeaponSamset, 123456)
	g1.ActiveActorID = "p1"
	g2.ActiveActorID = "p1"
	_ = g1.ApplyAction("p1", ActionPayload{Type: ActionUseItem, ItemID: ItemTriple})
	_ = g2.ApplyAction("p1", ActionPayload{Type: ActionUseItem, ItemID: ItemTriple})
	if err := g1.ApplyAction("p1", ActionPayload{Type: ActionFire, Angle: 45, Power: 68}); err != nil {
		t.Fatalf("g1 fire failed: %v", err)
	}
	if err := g2.ApplyAction("p1", ActionPayload{Type: ActionFire, Angle: 45, Power: 68}); err != nil {
		t.Fatalf("g2 fire failed: %v", err)
	}
	if len(g1.LastShotReplay.Projectiles) != 3 {
		t.Fatalf("expected 3 projectiles for x3 spread, got %d", len(g1.LastShotReplay.Projectiles))
	}
	for i := 0; i < 3; i++ {
		pA := g1.LastShotReplay.Projectiles[i].Impact
		pB := g2.LastShotReplay.Projectiles[i].Impact
		if pA.X != pB.X || pA.Y != pB.Y {
			t.Fatalf("non-deterministic projectile %d: (%.1f,%.1f) vs (%.1f,%.1f)", i, pA.X, pA.Y, pB.X, pB.Y)
		}
	}

	// 4. Homing Guide locks on descent within 160px and strikes enemy cleanly!
	guideActors := []ActorState{
		{ID: "shooter", Team: 1, X: 250, Y: 600, Alive: true, HitboxHalfW: 18, HitboxH: 38},
		{ID: "enemy", Team: 2, X: 820, Y: 600, Alive: true, HitboxHalfW: 18, HitboxH: 38},
	}
	// Fire slightly short so ball descends near enemy (~90px away) -> homing locks!
	simGuide := SimulateProjectile(ProjectileSimInput{
		StartX: 268, StartY: 576, AngleDeg: 45, Facing: 1, Power: 46,
		MapID: MapBridge, Wind: 0, Ball: BallPhysicsParams{Weight: 1, Wind: 1, Drag: 1, Mass: 1},
		ControlBall: true, ShooterID: "shooter", ShooterTeam: 1,
		Terrain: flatMask, Actors: guideActors,
	})
	if !simGuide.GuidedLock || simGuide.HitEntityID != "enemy" {
		t.Fatalf("expected guide homing lock onto enemy, got lock=%v hit=%s entity=%s impact=(%.1f,%.1f)",
			simGuide.GuidedLock, simGuide.HitType, simGuide.HitEntityID, simGuide.ImpactX, simGuide.ImpactY)
	}
}

func TestAllEightWeaponsAndPowMechanics(t *testing.T) {
	for _, wID := range OrderedWeaponIDs {
		w := GetWeapon(wID)
		g := makeTest1v1Game(t, MapGulu, wID, WeaponLuudan, 777)
		g.ActiveActorID = "p1"
		p1 := g.ActiveActor()

		// Reject out-of-range angle
		if err := g.ApplyAction("p1", ActionPayload{Type: ActionFire, Angle: w.MinAngle - 5, Power: 50}); err == nil {
			t.Errorf("weapon %s accepted below-min angle %d", wID, w.MinAngle-5)
		}
		if err := g.ApplyAction("p1", ActionPayload{Type: ActionFire, Angle: w.MaxAngle + 5, Power: 50}); err == nil {
			t.Errorf("weapon %s accepted above-max angle %d", wID, w.MaxAngle+5)
		}

		// Trigger POW at Dander = 200
		p1.Dander = MaxDander
		if err := g.ApplyAction("p1", ActionPayload{Type: ActionTogglePow}); err != nil {
			t.Fatalf("weapon %s toggle_pow failed: %v", wID, err)
		}
		midAngle := (w.MinAngle + w.MaxAngle) / 2
		if err := g.ApplyAction("p1", ActionPayload{Type: ActionFire, Angle: midAngle, Power: 60}); err != nil {
			t.Fatalf("weapon %s POW fire failed: %v", wID, err)
		}
		if g.LastShotReplay == nil || !g.LastShotReplay.IsPow {
			t.Fatalf("weapon %s missing IsPow in LastShotReplay", wID)
		}
		if len(g.LastShotReplay.Projectiles) != w.PowBallCount {
			t.Fatalf("weapon %s POW projectile count = %d, want %d", wID, len(g.LastShotReplay.Projectiles), w.PowBallCount)
		}
		if p1.Dander != 0 {
			t.Fatalf("weapon %s did not consume Dander on POW fire (remaining=%d)", wID, p1.Dander)
		}
	}

	// Verify Rong Lua POW Burn and Tu Lanh POW Frost directly hit target and apply status.
	for _, tc := range []struct {
		wID   WeaponID
		check func(g *GameState) bool
		label string
	}{
		{
			WeaponTulanh,
			func(g *GameState) bool {
				// 1-turn Frost hits target (Froze=true in replay) and immediately skips target's next turn back to p1!
				frozeHit := false
				for _, p := range g.LastShotReplay.Projectiles {
					for _, h := range p.Impact.Hits {
						if h.TargetID == "p2" && h.Froze {
							frozeHit = true
						}
					}
				}
				return frozeHit && g.ActiveActorID == "p1"
			},
			"Tu Lanh POW Frost",
		},
		{
			WeaponRonglua,
			func(g *GameState) bool {
				burnedHit := false
				for _, p := range g.LastShotReplay.Projectiles {
					for _, h := range p.Impact.Hits {
						if h.TargetID == "p2" && h.Burned {
							burnedHit = true
						}
					}
				}
				return burnedHit && g.Actors[1].Status.BurnDamage == 95
			},
			"Rong Lua POW Burn",
		},
	} {
		g := makeTest1v1Game(t, MapGulu, tc.wID, WeaponLuudan, 55)
		g.ActiveActorID = "p1"
		p1 := &g.Actors[0]
		p2 := &g.Actors[1]
		p2.X = p1.X + 260
		if ny, ok := g.Terrain.FindSurfaceNear(p2.X, 450); ok {
			p2.Y = ny
		}
		p1.Dander = MaxDander
		_ = g.ApplyAction("p1", ActionPayload{Type: ActionTogglePow})
		sol := SolveBallisticShot(BallisticSolveParams{
			Shooter: p1, TargetX: float64(p2.X), TargetY: float64(p2.Y - 18),
			MinAngle: GetWeapon(tc.wID).MinAngle, MaxAngle: GetWeapon(tc.wID).MaxAngle,
			MapID: g.MapID, Wind: float64(g.WindTenths) / 10.0, WindCompensation: 1.0,
			Ball:    BallPhysicsParams{Weight: GetWeapon(tc.wID).Weight, Wind: GetWeapon(tc.wID).WindFactor, Drag: GetWeapon(tc.wID).DragFactor, Mass: GetWeapon(tc.wID).Mass},
			Terrain: g.Terrain, Actors: g.Actors,
		})
		if err := g.ApplyAction("p1", ActionPayload{Type: ActionFire, Angle: sol.Angle, Power: sol.Power}); err != nil {
			t.Fatalf("%s fire failed: %v", tc.label, err)
		}
		if !tc.check(g) {
			t.Fatalf("%s did not apply expected status: active=%s status=%+v replay=%+v", tc.label, g.ActiveActorID, g.Actors[1].Status, g.LastShotReplay)
		}
	}
}

func TestAllSixteenItemsStatusEffectsPierceAndSkip(t *testing.T) {
	// 1. Pierce (IgnoreArmor) properly zeroes DR1 and DR2 -> strictly higher damage vs armored target!
	attacker := &ActorState{Grade: 15, BaseDamage: 240, Attack: 200, Lucky: 100}
	heavyTarget := &ActorState{BaseGuard: 300, Defence: 400}
	normalDmg, _, _ := CalcDamage(attacker, heavyTarget, 0, 60, 1.0, 1.0, false, 0, nil)
	pierceDmg, _, _ := CalcDamage(attacker, heavyTarget, 0, 60, 1.0, 1.0, true, 0, nil)
	if pierceDmg <= normalDmg+80 {
		t.Fatalf("IgnoreArmor did not penetrate DR1/DR2: normal=%d pierce=%d", normalDmg, pierceDmg)
	}

	// 2. Vane, Hide, NoHole, Heal, Combat props, Skip (full turn delay, +20 Dander)
	g := makeTest1v1Game(t, MapGulu, WeaponLuudan, WeaponLuudan, 2026)
	g.ActiveActorID = "p1"
	p1 := &g.Actors[0]
	p1.Energy = 600
	p1.HP = 900
	g.WindTenths = 23

	for _, id := range []ItemID{ItemVane, ItemHide, ItemNoHole, ItemHeal, ItemPierce, ItemAddOne, ItemDmg50, ItemDmg10} {
		if err := g.ApplyAction("p1", ActionPayload{Type: ActionUseItem, ItemID: id}); err != nil {
			t.Fatalf("use item %s failed: %v", id, err)
		}
	}
	if g.WindTenths != -23 {
		t.Fatalf("vane did not flip wind: got %d, want -23", g.WindTenths)
	}
	if p1.Status.StealthTurns != 2 || p1.Status.NoHoleTurns != 2 {
		t.Fatalf("hide/no_hole statuses not set: %+v", p1.Status)
	}
	if p1.HP != 1280 {
		t.Fatalf("heal HP = %d, want 1280", p1.HP)
	}
	if !g.TurnMods.IgnoreArmor || g.TurnMods.ShootCount != 2 || math.Abs(g.TurnMods.DamagePlus-1.60) > 0.01 {
		t.Fatalf("unexpected TurnMods after combo: %+v", g.TurnMods)
	}

	// Verify Skip grants +20 Dander (turn cost is covered in turn_rules_test.go).
	delayBefore := p1.Delay
	danderBefore := p1.Dander
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionSkip}); err != nil {
		t.Fatalf("skip failed: %v", err)
	}
	if p1.Dander != danderBefore+20 {
		t.Fatalf("skip dander = %d, want %d", p1.Dander, danderBefore+20)
	}
	if p1.Delay < delayBefore { // delay may be reduced by minDelay subtraction
		t.Logf("delay after CTB normalization: %d", p1.Delay)
	}

	// 3. Frost freeze -> blocks damage and thaws on hit!
	gF := makeTest1v1Game(t, MapGulu, WeaponLuudan, WeaponLuudan, 303)
	gF.ActiveActorID = "p1"
	p1F := &gF.Actors[0]
	p2F := &gF.Actors[1]
	p2F.X = p1F.X + 220
	if ny, ok := gF.Terrain.FindSurfaceNear(p2F.X, 450); ok {
		p2F.Y = ny
	}
	if err := gF.ApplyAction("p1", ActionPayload{Type: ActionUseItem, ItemID: ItemFrost}); err != nil {
		t.Fatalf("use frost failed: %v", err)
	}
	sol := SolveBallisticShot(BallisticSolveParams{
		Shooter: p1F, TargetX: float64(p2F.X), TargetY: float64(p2F.Y - 18),
		MinAngle: 20, MaxAngle: 65, MapID: gF.MapID, Wind: float64(gF.WindTenths) / 10.0, WindCompensation: 1.0,
		Ball: BallPhysicsParams{Weight: 1, Wind: 1, Drag: 1, Mass: 1}, Terrain: gF.Terrain, Actors: gF.Actors,
	})
	if err := gF.ApplyAction("p1", ActionPayload{Type: ActionFire, Angle: sol.Angle, Power: sol.Power}); err != nil {
		t.Fatalf("frost fire failed: %v", err)
	}
	if p2F.Status.FrozenTurns == 0 {
		t.Fatal("expected target to be frozen by Frost bomb")
	}
	hpBeforeThaw := p2F.HP
	hr := ApplyHitDamage(gF, p1F, p2F, 350, 350, false, false, false, false, false)
	if !hr.Thawed || hr.Damage != 0 || p2F.HP != hpBeforeThaw || p2F.Status.FrozenTurns != 0 {
		t.Fatalf("expected hit on frozen target to deal 0 and thaw: hr=%+v hp=%d frozen=%d", hr, p2F.HP, p2F.Status.FrozenTurns)
	}

	// 4. Paper Airplane Fly teleport!
	gFly := makeTest1v1Game(t, MapGulu, WeaponLuudan, WeaponLuudan, 404)
	gFly.ActiveActorID = "p1"
	p1Fly := &gFly.Actors[0]
	origX := p1Fly.X
	if err := gFly.ApplyAction("p1", ActionPayload{Type: ActionUseItem, ItemID: ItemFly}); err != nil {
		t.Fatalf("use fly failed: %v", err)
	}
	if err := gFly.ApplyAction("p1", ActionPayload{Type: ActionFire, Angle: 55, Power: 45}); err != nil {
		t.Fatalf("fly fire failed: %v", err)
	}
	if !gFly.LastShotReplay.IsFly || p1Fly.X <= origX+80 {
		t.Fatalf("expected Fly to teleport player forward: origX=%d newX=%d", origX, p1Fly.X)
	}
}

func TestAbyssPitKOInstantKill(t *testing.T) {
	g := makeTest1v1Game(t, MapBridge, WeaponLugach, WeaponLuudan, 808)
	g.ActiveActorID = "p1"
	p1 := &g.Actors[0]
	p2 := &g.Actors[1]

	// Place p2 squarely on the thin 72px suspended catenary bridge (x = 620, pure Fore with open abyss below!).
	p2.X = 620
	groundY, ok := g.Terrain.FindGroundY(p2.X, 450)
	if !ok {
		t.Fatal("bridge ground missing at x=620")
	}
	p2.Y = groundY
	depth := g.Terrain.MeasureTerrainDepth(p2.X, p2.Y)
	if depth <= 0 || depth > 80 {
		t.Fatalf("expected thin diggable bridge deck (<=80px) at x=620, got %d", depth)
	}

	// Dig craters directly under p2 to break through the 72px bridge into the Abyss!
	g.Terrain.DigCrater(p2.X, p2.Y+20, 44)
	g.Terrain.DigCrater(p2.X, p2.Y+55, 44)
	hits := make(map[string]*HitResult)
	SettleActorsAfterBlast(g, p1, hits)

	if p2.Alive || p2.HP != 0 || p2.KOReason != "abyss" || p2.Y != AbyssY {
		t.Fatalf("expected instant Abyss Pit-KO: alive=%v hp=%d reason=%q y=%d", p2.Alive, p2.HP, p2.KOReason, p2.Y)
	}
	if p1.PitKOs != 1 || p1.Kills != 1 {
		t.Fatalf("expected p1 credited with 1 PitKO & 1 Kill, got pitKOs=%d kills=%d", p1.PitKOs, p1.Kills)
	}
	if hits[p2.ID] == nil || !hits[p2.ID].AbyssKO {
		t.Fatalf("expected HitResult.AbyssKO=true, got %+v", hits[p2.ID])
	}
}

func TestBossRaidAntQueenGuluKingAndMathiasMechanics(t *testing.T) {
	// 1. Ant Queen: summon -> acid volley -> heal + proximity punish + clear!
	gAnt, err := NewGame(NewGameConfig{
		GameID: "raid-ant", RoomCode: "ANT001", Mode: ModeBossRaid, MapID: MapAntCave, BossID: BossAntQueen, Seed: 11,
		Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Raider", Team: 1, WeaponID: WeaponRonglua, AvatarID: AvatarMage}},
	})
	if err != nil {
		t.Fatalf("Ant Queen NewGame failed: %v", err)
	}
	bossIdx := gAnt.findActorIndex("boss_ant_queen")
	if bossIdx < 0 {
		t.Fatal("boss_ant_queen not spawned")
	}
	// Run full 3-turn cycle
	ExecuteBossTurn(gAnt, bossIdx) // Turn 0: summon worker ants
	if countLivingMinions(gAnt) < 1 {
		t.Fatal("expected Ant Queen turn 0 to summon worker ants")
	}
	ExecuteBossTurn(gAnt, bossIdx) // Turn 1: twin acid volley
	if len(gAnt.LastShotReplay.Projectiles) != 2 {
		t.Fatalf("expected Ant Queen turn 1 twin acid volley (2 projectiles), got %d", len(gAnt.LastShotReplay.Projectiles))
	}
	gAnt.Actors[bossIdx].HP = 3000
	ExecuteBossTurn(gAnt, bossIdx) // Turn 2: heal +280 HP
	if gAnt.Actors[bossIdx].HP != 3280 {
		t.Fatalf("expected Ant Queen turn 2 heal to 3280, got %d", gAnt.Actors[bossIdx].HP)
	}
	// Proximity punish if player steps into x > 1140
	gAnt.Actors[0].X = 1180
	hpBeforeProx := gAnt.Actors[0].HP
	ExecuteBossTurn(gAnt, bossIdx)
	if gAnt.Actors[0].HP >= hpBeforeProx {
		t.Fatal("expected Ant Queen proximity punish to damage player at x > 1140")
	}

	// 2. Gulu King: Quake -> Ice Bomb + Crystal Wall -> 3x Shatter Check (hit vs dodged)!
	gGulu, err := NewGame(NewGameConfig{
		GameID: "raid-gulu", RoomCode: "GUL001", Mode: ModeBossRaid, MapID: MapGulu, BossID: BossGuluKing, Seed: 22,
		Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponSamset, AvatarID: AvatarKnight}},
	})
	if err != nil {
		t.Fatalf("Gulu King NewGame failed: %v", err)
	}
	gIdx := gGulu.findActorIndex("boss_gulu_king")
	ExecuteBossTurn(gGulu, gIdx) // Turn 0: Royal Quake
	ExecuteBossTurn(gGulu, gIdx) // Turn 1: Ice Bomb + Crystal Wall
	if len(gGulu.CrystalWalls) != 1 {
		t.Fatalf("expected Gulu King turn 1 to summon Crystal Wall, got %d", len(gGulu.CrystalWalls))
	}
	// Subcase A: Player stays frozen -> Turn 2 SHATTER deals -960 HP!
	gGulu.Actors[0].Status.FrozenTurns = 2
	hpBeforeShatter := gGulu.Actors[0].HP
	ExecuteBossTurn(gGulu, gIdx) // Turn 2: Shatter!
	if gGulu.Actors[0].HP != hpBeforeShatter-960 {
		t.Fatalf("expected Gulu King 3x shatter (-960 HP): before=%d after=%d", hpBeforeShatter, gGulu.Actors[0].HP)
	}
	// Subcase B: Re-run Turn 2 with player unfrozen -> 0 shatter damage, summons Gulu Guards instead!
	gGulu.Actors[gIdx].BossPhaseTurn = 2
	gGulu.Actors[0].Status.FrozenTurns = 0
	hpNoShatter := gGulu.Actors[0].HP
	ExecuteBossTurn(gGulu, gIdx)
	if gGulu.Actors[0].HP != hpNoShatter || countLivingMinions(gGulu) == 0 {
		t.Fatalf("expected unfrozen shatter check to deal 0 dmg and summon guards: hp=%d minions=%d", gGulu.Actors[0].HP, countLivingMinions(gGulu))
	}

	// 3. Mathias: Half-Sweep -> Bomblings -> Seal -> Rage Charge -> WIPE vs INTERRUPT!
	newMathias := func() (*GameState, int) {
		gm, mErr := NewGame(NewGameConfig{
			GameID: "raid-mathias", RoomCode: "MTH001", Mode: ModeBossRaid, MapID: MapVolcano, BossID: BossMathias, Seed: 33,
			Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Slayer", Team: 1, WeaponID: WeaponPhao, AvatarID: AvatarCyber}},
		})
		if mErr != nil {
			t.Fatalf("Mathias NewGame failed: %v", mErr)
		}
		return gm, gm.findActorIndex("boss_mathias")
	}

	// Path A: Uninterrupted Rage Wipe!
	gWipe, mIdx := newMathias()
	ExecuteBossTurn(gWipe, mIdx) // Turn 0: Left-side Flame Sweep
	ExecuteBossTurn(gWipe, mIdx) // Turn 1: Summon Bomblings
	if countLivingMinions(gWipe) == 0 {
		t.Fatal("expected Mathias turn 1 to summon Bomblings")
	}
	ExecuteBossTurn(gWipe, mIdx) // Turn 2: Seal Curse + Twin Bomb
	if gWipe.Actors[0].Status.SealedTurns == 0 {
		t.Fatal("expected Mathias turn 2 to apply Seal Curse")
	}
	ExecuteBossTurn(gWipe, mIdx) // Turn 3: Rage Charge!
	if gWipe.Actors[mIdx].BossRageState != "charging" || GetMathiasWeakPointRect(&gWipe.Actors[mIdx]) == nil {
		t.Fatal("expected Mathias turn 3 to enter charging state with exposed weak-point")
	}
	gWipe.Actors[0].HP = 950     // Rebalanced Calamity Blast (-1050 HP) wipes weakened player!
	ExecuteBossTurn(gWipe, mIdx) // Turn 4: Wipe!
	if gWipe.Actors[0].Alive || gWipe.Actors[0].KOReason != "wipe" {
		t.Fatalf("expected uninterrupted Mathias Calamity Blast wipe: alive=%v hp=%d reason=%q",
			gWipe.Actors[0].Alive, gWipe.Actors[0].HP, gWipe.Actors[0].KOReason)
	}
	if !gWipe.checkVictory() || gWipe.WinnerTeam != 2 {
		t.Fatalf("expected Boss Team 2 victory after raid wipe, winnerTeam=%d", gWipe.WinnerTeam)
	}

	// Path B: Player interrupts Mathias Rage Charge by crossing scaled >=750 stagger threshold!
	gInt, mIdx2 := newMathias()
	gInt.Actors[mIdx2].BossPhaseTurn = 3
	ExecuteBossTurn(gInt, mIdx2) // Turn 3: Charging
	ApplyHitDamage(gInt, &gInt.Actors[0], &gInt.Actors[mIdx2], 500, 500, true, false, false, false, true)
	if gInt.Actors[mIdx2].BossRageState != "interrupted" {
		t.Fatalf("expected Mathias rage state = interrupted after strong weak-point hit, got %q", gInt.Actors[mIdx2].BossRageState)
	}
	hpBeforeStun := gInt.Actors[mIdx2].HP
	pHpBefore := gInt.Actors[0].HP
	ExecuteBossTurn(gInt, mIdx2) // Turn 4: Stunned (-450 recoil, +1 Vulnerable turn, 0 player dmg)!
	if gInt.Actors[0].HP != pHpBefore || gInt.Actors[mIdx2].HP != hpBeforeStun-450 || gInt.Actors[mIdx2].Status.VulnerableTurns != 1 {
		t.Fatalf("expected Mathias rage interrupt recoil (-450 boss, vuln=1, 0 player): bossHP=%d/%d vuln=%d playerHP=%d/%d",
			gInt.Actors[mIdx2].HP, hpBeforeStun-450, gInt.Actors[mIdx2].Status.VulnerableTurns, gInt.Actors[0].HP, pHpBefore)
	}
	// Finishing off Mathias triggers Team 1 Boss Raid Clear!
	ApplyHitDamage(gInt, &gInt.Actors[0], &gInt.Actors[mIdx2], 99999, 99999, true, false, false, false, false)
	if !gInt.checkVictory() || gInt.WinnerTeam != 1 || !gInt.FinalStandings[0].BossKilled {
		t.Fatalf("expected Team 1 Boss Clear victory: phase=%s winner=%d standings=%+v", gInt.Phase, gInt.WinnerTeam, gInt.FinalStandings)
	}
}

func TestBotAIStress100MatchesZeroPanicsZeroDeadlocks(t *testing.T) {
	diffs := []BotDifficulty{BotEasy, BotMedium, BotHard}
	bosses := []BossID{BossAntQueen, BossGuluKing, BossMathias}

	for m := 0; m < 100; m++ {
		mapID := OrderedMapIDs[m%len(OrderedMapIDs)]
		diff := diffs[m%len(diffs)]
		w1 := OrderedWeaponIDs[m%len(OrderedWeaponIDs)]
		w2 := OrderedWeaponIDs[(m+3)%len(OrderedWeaponIDs)]

		var cfg NewGameConfig
		if m%5 == 0 {
			// 20 Boss Raid matches across all 3 bosses (2 AI raiders vs Boss!)
			bID := bosses[(m/5)%len(bosses)]
			cfg = NewGameConfig{
				GameID: fmt.Sprintf("stress_%d", m), RoomCode: fmt.Sprintf("ST%04d", m),
				Mode: ModeBossRaid, MapID: GetBossSpec(bID).MapID, BossID: bID, BotDifficulty: diff, Seed: int64(1000 + m),
				Players: []PlayerConfig{
					{ID: "raider1", PlayerType: PlayerTypeBot, DisplayName: "Raider 1", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: w1, AvatarID: AvatarKnight},
					{ID: "raider2", PlayerType: PlayerTypeBot, DisplayName: "Raider 2", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: w2, AvatarID: AvatarMage},
				},
			}
		} else if m%3 == 0 {
			// 2v2 PvP AI matches
			cfg = NewGameConfig{
				GameID: fmt.Sprintf("stress_%d", m), RoomCode: fmt.Sprintf("ST%04d", m),
				Mode: ModeSoloPvP, MapID: mapID, BotDifficulty: diff, Seed: int64(2000 + m),
				Players: []PlayerConfig{
					{ID: "a1", PlayerType: PlayerTypeBot, DisplayName: "A1", Team: 1, IsBot: true, BotDifficulty: diff, WeaponID: w1, AvatarID: AvatarKnight},
					{ID: "a2", PlayerType: PlayerTypeBot, DisplayName: "A2", Team: 1, IsBot: true, BotDifficulty: diff, WeaponID: w2, AvatarID: AvatarRanger},
					{ID: "b1", PlayerType: PlayerTypeBot, DisplayName: "B1", Team: 2, IsBot: true, BotDifficulty: diff, WeaponID: w2, AvatarID: AvatarMage},
					{ID: "b2", PlayerType: PlayerTypeBot, DisplayName: "B2", Team: 2, IsBot: true, BotDifficulty: diff, WeaponID: w1, AvatarID: AvatarCyber},
				},
			}
		} else {
			// 1v1 PvP AI matches
			cfg = NewGameConfig{
				GameID: fmt.Sprintf("stress_%d", m), RoomCode: fmt.Sprintf("ST%04d", m),
				Mode: ModeSoloPvP, MapID: mapID, BotDifficulty: diff, Seed: int64(3000 + m),
				Players: []PlayerConfig{
					{ID: "a1", PlayerType: PlayerTypeBot, DisplayName: "A1", Team: 1, IsBot: true, BotDifficulty: diff, WeaponID: w1, AvatarID: AvatarKnight},
					{ID: "b1", PlayerType: PlayerTypeBot, DisplayName: "B1", Team: 2, IsBot: true, BotDifficulty: diff, WeaponID: w2, AvatarID: AvatarCyber},
				},
			}
		}

		g, err := NewGame(cfg)
		if err != nil {
			t.Fatalf("stress match %d NewGame failed: %v", m, err)
		}
		steps := 0
		for g.Phase != PhaseGameOver && steps < MaxMatchTurns+40 {
			acted, stepErr := g.StepAI()
			if stepErr != nil {
				t.Fatalf("stress match %d step %d failed: %v", m, steps, stepErr)
			}
			if !acted {
				t.Fatalf("stress match %d stalled with acted=false at turn %d active=%s", m, g.TurnNumber, g.ActiveActorID)
			}
			steps++
		}
		if g.Phase != PhaseGameOver {
			t.Fatalf("stress match %d did not finish after %d steps (turn=%d)", m, steps, g.TurnNumber)
		}
		validWinner := g.WinnerTeam == 1 || g.WinnerTeam == 2 || (g.WinnerTeam == 0 && (g.EndReason == "double_ko" || g.EndReason == "turn_limit_draw"))
		if len(g.FinalStandings) == 0 || !validWinner {
			t.Fatalf("stress match %d invalid final state: winner=%d reason=%s standings=%d", m, g.WinnerTeam, g.EndReason, len(g.FinalStandings))
		}
	}
}

func TestGunnyV2AllMapSpawnsSolid4PAndBossSpawns(t *testing.T) {
	for _, mID := range OrderedMapIDs {
		ms := GetMapSpec(mID)
		terr := GenerateMapTerrain(mID)
		if len(ms.Team1SpawnsX) != 4 || len(ms.Team2SpawnsX) != 4 || len(ms.FfaSpawnsX) != 4 {
			t.Fatalf("map %s must define 4 Team1/Team2/FFA spawns, got %d/%d/%d",
				mID, len(ms.Team1SpawnsX), len(ms.Team2SpawnsX), len(ms.FfaSpawnsX))
		}
		checkPt := func(label string, x, hintY int) {
			y, ok := terr.FindSurfaceNear(x, hintY)
			if !ok || y >= AbyssY-80 {
				t.Errorf("map %s %s (%d,%d) failed solid surface check: ok=%v y=%d", mID, label, x, hintY, ok, y)
			}
		}
		for i := 0; i < 4; i++ {
			checkPt(fmt.Sprintf("team1[%d]", i), ms.Team1SpawnsX[i], ms.Team1SpawnsY[i])
			checkPt(fmt.Sprintf("team2[%d]", i), ms.Team2SpawnsX[i], ms.Team2SpawnsY[i])
			checkPt(fmt.Sprintf("ffa[%d]", i), ms.FfaSpawnsX[i], ms.FfaSpawnsY[i])
		}
		checkPt("boss", ms.BossSpawnX, ms.BossSpawnY)
	}
}

func TestGunnyV2FourPlayerFFAScoringAndSquadHeal(t *testing.T) {
	g, err := NewGame(NewGameConfig{
		GameID: "ffa-4p", RoomCode: "FFA004", Mode: ModeOnlinePvP, PvPFormat: PvPFormatFFA,
		MapID: MapIcePeak, Seed: 777,
		Players: []PlayerConfig{
			{ID: "p1", PlayerType: PlayerTypeUser, DisplayName: "P1", Team: 1, WeaponID: WeaponLuudan, AvatarID: AvatarKnight, CurrentELO: 1200},
			{ID: "p2", PlayerType: PlayerTypeUser, DisplayName: "P2", Team: 2, WeaponID: WeaponSamset, AvatarID: AvatarMage, CurrentELO: 1220},
			{ID: "p3", PlayerType: PlayerTypeUser, DisplayName: "P3", Team: 3, WeaponID: WeaponPhao, AvatarID: AvatarRanger, CurrentELO: 1180},
			{ID: "p4", PlayerType: PlayerTypeUser, DisplayName: "P4", Team: 4, WeaponID: WeaponRonglua, AvatarID: AvatarCyber, CurrentELO: 1240},
		},
	})
	if err != nil {
		t.Fatalf("4P FFA NewGame failed: %v", err)
	}
	if g.PvPFormat != PvPFormatFFA || len(g.Actors) != 4 {
		t.Fatalf("unexpected 4P FFA state: format=%s actors=%d", g.PvPFormat, len(g.Actors))
	}
	// Eliminate teams 1, 2, 4 -> Team 3 (p3) wins with positive ELO delta!
	for _, idx := range []int{0, 1, 3} {
		g.Actors[idx].HP = 0
		g.Actors[idx].Alive = false
		g.Actors[idx].KOReason = "damage"
	}
	if !g.checkVictory() || g.WinnerTeam != 3 || g.WinnerID != "p3" {
		t.Fatalf("expected 4P FFA team 3 victory, got phase=%s winnerTeam=%d winnerId=%s", g.Phase, g.WinnerTeam, g.WinnerID)
	}
	if len(g.FinalStandings) != 4 || g.FinalStandings[0].PlayerID != "p3" || g.FinalStandings[0].EloDelta <= 0 {
		t.Fatalf("unexpected 4P FFA standings: %+v", g.FinalStandings)
	}

	// Squad Angel Heal heals self + ALL living teammates within 260px!
	gCoop, err := NewGame(NewGameConfig{
		GameID: "coop-heal", RoomCode: "COOP04", Mode: ModeBossRaid, MapID: MapVolcano, BossID: BossMathias, Seed: 15,
		Players: []PlayerConfig{
			{ID: "c1", PlayerType: PlayerTypeUser, DisplayName: "C1", Team: 1, WeaponID: WeaponLuudan, AvatarID: AvatarKnight},
			{ID: "c2", PlayerType: PlayerTypeUser, DisplayName: "C2", Team: 1, WeaponID: WeaponSamset, AvatarID: AvatarMage},
			{ID: "c3", PlayerType: PlayerTypeUser, DisplayName: "C3", Team: 1, WeaponID: WeaponPhao, AvatarID: AvatarRanger},
			{ID: "c4", PlayerType: PlayerTypeUser, DisplayName: "C4", Team: 1, WeaponID: WeaponRonglua, AvatarID: AvatarCyber},
		},
	})
	if err != nil {
		t.Fatalf("4P Co-op NewGame failed: %v", err)
	}
	gCoop.ActiveActorID = "c1"
	for i := 0; i < 3; i++ {
		gCoop.Actors[i].X = 200 + i*100 // within 260px of c1
		gCoop.Actors[i].Y = 500
		gCoop.Actors[i].HP = 900
	}
	gCoop.Actors[3].X = 700 // far away (>260px)
	gCoop.Actors[3].HP = 900
	if err := gCoop.ApplyAction("c1", ActionPayload{Type: ActionUseItem, ItemID: ItemHeal}); err != nil {
		t.Fatalf("squad heal failed: %v", err)
	}
	if gCoop.Actors[0].HP != 1180 || gCoop.Actors[1].HP != 1180 || gCoop.Actors[2].HP != 1180 || gCoop.Actors[3].HP != 900 {
		t.Fatalf("expected 260px multi-ally heal (+280 to c1/c2/c3, 0 to far c4), got %d/%d/%d/%d",
			gCoop.Actors[0].HP, gCoop.Actors[1].HP, gCoop.Actors[2].HP, gCoop.Actors[3].HP)
	}
}

func TestGunnyV2DynamicScalingMathiasPhasesFrostEmpressAndSkyDragon(t *testing.T) {
	// 1. Dynamic 1-4P scaling on Mathias (rebalanced base 8200 HP)
	expectedHPs := []int{8200, 11890, 15580, 19270}
	for n := 1; n <= 4; n++ {
		pls := make([]PlayerConfig, n)
		for i := 0; i < n; i++ {
			pls[i] = PlayerConfig{ID: fmt.Sprintf("u%d", i), PlayerType: PlayerTypeUser, DisplayName: "U", Team: 1, WeaponID: WeaponLuudan, AvatarID: AvatarKnight}
		}
		gm, err := NewGame(NewGameConfig{
			GameID: fmt.Sprintf("scale-%d", n), RoomCode: "SC0001", Mode: ModeBossRaid, MapID: MapVolcano, BossID: BossMathias, Seed: 42, Players: pls,
		})
		if err != nil {
			t.Fatalf("NewGame %dP: %v", n, err)
		}
		b := gm.Actors[gm.findActorIndex("boss_mathias")]
		if b.MaxHP != expectedHPs[n-1] {
			t.Fatalf("%dP Mathias MaxHP = %d, want %d", n, b.MaxHP, expectedHPs[n-1])
		}
	}

	// 2. Mathias Phase 2 shield, scaled rage (Frost +400 does NOT 1-hit cheese!), meteor telegraph, Phase 3 Enrage
	gm, err := NewGame(NewGameConfig{
		GameID: "mathias-v2", RoomCode: "MTH002", Mode: ModeBossRaid, MapID: MapVolcano, BossID: BossMathias, Seed: 55,
		Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponPhao, AvatarID: AvatarCyber}},
	})
	if err != nil {
		t.Fatal(err)
	}
	bIdx := gm.findActorIndex("boss_mathias")
	// Drop below 65% HP -> Phase 2 awakens with 650 Magma Shield!
	gm.Actors[bIdx].HP = 5000
	ExecuteBossTurn(gm, bIdx)
	if gm.Actors[bIdx].BossPhase != 2 || gm.Actors[bIdx].BossShieldHP != 650 {
		t.Fatalf("expected Mathias Phase 2 + 650 Magma Shield, got phase=%d shield=%d",
			gm.Actors[bIdx].BossPhase, gm.Actors[bIdx].BossShieldHP)
	}
	// Shield absorbs damage before HP!
	hpBeforeShieldHit := gm.Actors[bIdx].HP
	ApplyHitDamage(gm, &gm.Actors[0], &gm.Actors[bIdx], 500, 500, false, false, false, false, false)
	if gm.Actors[bIdx].BossShieldHP != 150 || gm.Actors[bIdx].HP != hpBeforeShieldHit {
		t.Fatalf("expected shield to absorb 500 dmg (150 left, HP unchanged): shield=%d hp=%d/%d",
			gm.Actors[bIdx].BossShieldHP, gm.Actors[bIdx].HP, hpBeforeShieldHit)
	}
	// Scaled rage charge: single Frost adds +400 stagger (<650 threshold), MUST stay charging!
	gm.Actors[bIdx].BossRageState = "charging"
	gm.Actors[bIdx].BossRageDamageTaken = 0
	ApplyHitDamage(gm, &gm.Actors[0], &gm.Actors[bIdx], 0, 0, false, true, false, false, false)
	if gm.Actors[bIdx].BossRageState != "charging" || gm.Actors[bIdx].BossRageDamageTaken != 400 {
		t.Fatalf("single Frost must NOT instant-cheese Mathias rage: state=%s taken=%d",
			gm.Actors[bIdx].BossRageState, gm.Actors[bIdx].BossRageDamageTaken)
	}
	// Second Frost crosses 650 -> interrupted WITHOUT setting FrozenTurns so teammates keep dealing damage
	// and Mathias immediately executes rage_interrupt recoil on his turn!
	ApplyHitDamage(gm, &gm.Actors[0], &gm.Actors[bIdx], 0, 0, false, true, false, false, false)
	if gm.Actors[bIdx].BossRageState != "interrupted" || gm.Actors[bIdx].Status.FrozenTurns != 0 {
		t.Fatalf("two Frosts (800 >= 650) should interrupt Mathias rage with FrozenTurns=0, got state=%q frozen=%d",
			gm.Actors[bIdx].BossRageState, gm.Actors[bIdx].Status.FrozenTurns)
	}
	// Follow-up shot deals full damage (NOT 0 thaw!) and flame_sweep emits TargetX!
	followHR := ApplyHitDamage(gm, &gm.Actors[0], &gm.Actors[bIdx], 200, 200, false, false, false, false, false)
	if followHR.Damage != 200 || followHR.Thawed {
		t.Fatalf("teammate hit after Frost interrupt must deal full damage (not 0 thaw): %+v", followHR)
	}
	// Verify NormalizePvPFormat forces 3P PvP to FFA even if "teams" is explicitly requested.
	if got := NormalizePvPFormat(PvPFormatTeams, ModeOnlinePvP, 3); got != PvPFormatFFA {
		t.Fatalf("3P PvP with explicit teams must normalize to ffa, got %s", got)
	}
	// Phase 3 Enrage (<30% HP) -> Double Action + Meteor Telegraphs!
	gm.Actors[bIdx].BossRageState = "idle"
	gm.Actors[bIdx].HP = 2400
	gm.Actors[bIdx].BossPhaseTurn = 0
	ExecuteBossTurn(gm, bIdx)
	if gm.Actors[bIdx].BossPhase != 3 || !gm.Actors[bIdx].BossEnraged || len(gm.HazardZones) == 0 || len(gm.LastShotReplay.Projectiles) != 3 {
		t.Fatalf("expected Mathias Phase 3 enrage double-action (hazards + 3 projs): phase=%d enraged=%v hazards=%d projs=%d",
			gm.Actors[bIdx].BossPhase, gm.Actors[bIdx].BossEnraged, len(gm.HazardZones), len(gm.LastShotReplay.Projectiles))
	}

	// 3. Stage 4 Frost Empress & Stage 5 Sky Dragon spawn, cycle, and expose weak points cleanly
	for _, tc := range []struct {
		bossID BossID
		mapID  MapID
		wantHP int
	}{
		{BossFrostEmpress, MapIcePeak, 9200},
		{BossSkyDragon, MapBridge, 10600},
	} {
		gb, gErr := NewGame(NewGameConfig{
			GameID: "stage-" + string(tc.bossID), RoomCode: "STG001", Mode: ModeBossRaid, MapID: tc.mapID, BossID: tc.bossID, Seed: 88,
			Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponRonglua, AvatarID: AvatarMage}},
		})
		if gErr != nil {
			t.Fatalf("NewGame %s: %v", tc.bossID, gErr)
		}
		idx := gb.findActorIndex("boss_" + string(tc.bossID))
		if idx < 0 || gb.Actors[idx].MaxHP != tc.wantHP || gb.Actors[idx].BossMaxPhases != 3 {
			t.Fatalf("%s unexpected init: idx=%d hp=%d phases=%d", tc.bossID, idx, gb.Actors[idx].MaxHP, gb.Actors[idx].BossMaxPhases)
		}
		for turn := 0; turn < 4; turn++ {
			gb.Actors[0].HP = gb.Actors[0].MaxHP
			gb.Actors[0].Alive = true
			ExecuteBossTurn(gb, idx)
		}
		if gb.Actors[idx].BossRageState != "charging" || GetBossWeakPointRect(&gb.Actors[idx]) == nil {
			t.Fatalf("%s expected charging weak-point by turn 4, got state=%q", tc.bossID, gb.Actors[idx].BossRageState)
		}
	}
}

func TestGunnyV2AllFivePvEModes(t *testing.T) {
	solo := []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponLuudan, AvatarID: AvatarKnight}}

	// 1. Boss Rush (3 waves): killing Ant Queen advances to Wave 2 Gulu King + heals +40% + refills utility charges!
	gRush, err := NewGame(NewGameConfig{
		GameID: "rush-3", RoomCode: "RSH003", Mode: ModeBossRaid, PvEMode: PvEModeBossRush, BossRushCount: 3, Seed: 12, Players: solo,
	})
	if err != nil {
		t.Fatal(err)
	}
	if gRush.BossWaveIndex != 1 || gRush.BossWaveTotal != 3 || gRush.BossID != BossAntQueen {
		t.Fatalf("unexpected boss_rush init: wave=%d/%d boss=%s", gRush.BossWaveIndex, gRush.BossWaveTotal, gRush.BossID)
	}
	gRush.Actors[0].HP = 600
	gRush.Actors[0].ItemCharges[ItemHeal] = 0
	b1 := gRush.findActorIndex("boss_ant_queen")
	gRush.Actors[b1].HP = 0
	gRush.Actors[b1].Alive = false
	if gRush.checkVictory() {
		t.Fatal("boss_rush must NOT end after wave 1 of 3")
	}
	if gRush.BossWaveIndex != 2 || gRush.BossID != BossGuluKing || gRush.findActorIndex("boss_gulu_king") < 0 {
		t.Fatalf("expected wave 2 gulu_king spawn, got wave=%d boss=%s", gRush.BossWaveIndex, gRush.BossID)
	}
	if gRush.Actors[0].HP <= 600 || gRush.Actors[0].ItemCharges[ItemHeal] != 1 {
		t.Fatalf("expected inter-wave +40%% heal and +1 utility charge, got hp=%d healCharges=%d",
			gRush.Actors[0].HP, gRush.Actors[0].ItemCharges[ItemHeal])
	}

	// 2. Nightmare Mode: 1.45x HP + earlier [75, 40] phase thresholds!
	gNight, err := NewGame(NewGameConfig{
		GameID: "night-1", RoomCode: "NGT001", Mode: ModeBossRaid, PvEMode: PvEModeNightmare, BossID: BossMathias, Seed: 21, Players: solo,
	})
	if err != nil {
		t.Fatal(err)
	}
	bn := gNight.Actors[gNight.findActorIndex("boss_mathias")]
	if bn.MaxHP != 11890 || len(bn.BossPhaseThresholds) != 2 || bn.BossPhaseThresholds[0] != 75 || bn.BossPhaseThresholds[1] != 40 {
		t.Fatalf("unexpected nightmare Mathias scaling: maxHP=%d thresholds=%v", bn.MaxHP, bn.BossPhaseThresholds)
	}

	// 3. Timed Raid: 20-turn squad cap triggers Berserk Wipe!
	gTimed, err := NewGame(NewGameConfig{
		GameID: "timed-1", RoomCode: "TMD001", Mode: ModeBossRaid, PvEMode: PvEModeTimedRaid, BossID: BossAntQueen, Seed: 31, Players: solo,
	})
	if err != nil {
		t.Fatal(err)
	}
	if gTimed.RaidTurnLimit != DefaultTimedRaidTurnLimit {
		t.Fatalf("expected raidTurnLimit=%d, got %d", DefaultTimedRaidTurnLimit, gTimed.RaidTurnLimit)
	}
	gTimed.RaidTurnsUsed = DefaultTimedRaidTurnLimit
	if !gTimed.checkVictory() || gTimed.WinnerTeam != 2 || gTimed.EndReason != "timed_raid_expired" || gTimed.Actors[0].Alive {
		t.Fatalf("expected timed_raid_expired wipe, got phase=%s winner=%d reason=%s alive=%v",
			gTimed.Phase, gTimed.WinnerTeam, gTimed.EndReason, gTimed.Actors[0].Alive)
	}

	// 4. Chaos Mutator: 2 deterministic mutators initialized on turn 1!
	gChaos, err := NewGame(NewGameConfig{
		GameID: "chaos-1", RoomCode: "CHS001", Mode: ModeBossRaid, PvEMode: PvEModeChaosMutator, BossID: BossMathias, Seed: 41, Players: solo,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(gChaos.ActiveMutators) != 2 || gChaos.ActiveMutators[0] == gChaos.ActiveMutators[1] {
		t.Fatalf("expected 2 distinct active chaos mutators on turn 1, got %v", gChaos.ActiveMutators)
	}

	// 5. Full AI simulation stress across 3P/4P FFA, 4P PvE Co-op, Frost Empress, Sky Dragon, Boss Rush, Nightmare, Timed Raid, Chaos Mutator!
	v2Cases := []NewGameConfig{
		{
			GameID: "sim-ffa3", RoomCode: "FF0003", Mode: ModeSoloPvP, PvPFormat: PvPFormatFFA, MapID: MapBridge, BotDifficulty: BotHard, Seed: 101,
			Players: []PlayerConfig{
				{ID: "b1", PlayerType: PlayerTypeBot, DisplayName: "B1", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponLuudan, AvatarID: AvatarKnight},
				{ID: "b2", PlayerType: PlayerTypeBot, DisplayName: "B2", Team: 2, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponSamset, AvatarID: AvatarMage},
				{ID: "b3", PlayerType: PlayerTypeBot, DisplayName: "B3", Team: 3, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponPhao, AvatarID: AvatarRanger},
			},
		},
		{
			GameID: "sim-ffa4", RoomCode: "FF0004", Mode: ModeSoloPvP, PvPFormat: PvPFormatFFA, MapID: MapVolcano, BotDifficulty: BotMedium, Seed: 102,
			Players: []PlayerConfig{
				{ID: "b1", PlayerType: PlayerTypeBot, DisplayName: "B1", Team: 1, IsBot: true, BotDifficulty: BotMedium, WeaponID: WeaponLuudan, AvatarID: AvatarKnight},
				{ID: "b2", PlayerType: PlayerTypeBot, DisplayName: "B2", Team: 2, IsBot: true, BotDifficulty: BotMedium, WeaponID: WeaponSamset, AvatarID: AvatarMage},
				{ID: "b3", PlayerType: PlayerTypeBot, DisplayName: "B3", Team: 3, IsBot: true, BotDifficulty: BotMedium, WeaponID: WeaponPhao, AvatarID: AvatarRanger},
				{ID: "b4", PlayerType: PlayerTypeBot, DisplayName: "B4", Team: 4, IsBot: true, BotDifficulty: BotMedium, WeaponID: WeaponRonglua, AvatarID: AvatarCyber},
			},
		},
		{
			GameID: "sim-pve4-frost", RoomCode: "FE0004", Mode: ModeBossRaid, PvEMode: PvEModeNightmare, BossID: BossFrostEmpress, MapID: MapIcePeak, BotDifficulty: BotHard, Seed: 103,
			Players: []PlayerConfig{
				{ID: "r1", PlayerType: PlayerTypeBot, DisplayName: "R1", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponPhao, AvatarID: AvatarKnight},
				{ID: "r2", PlayerType: PlayerTypeBot, DisplayName: "R2", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponRonglua, AvatarID: AvatarMage},
				{ID: "r3", PlayerType: PlayerTypeBot, DisplayName: "R3", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponSamset, AvatarID: AvatarRanger},
				{ID: "r4", PlayerType: PlayerTypeBot, DisplayName: "R4", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponLugach, AvatarID: AvatarCyber},
			},
		},
		{
			GameID: "sim-pve4-dragon-chaos", RoomCode: "SD0004", Mode: ModeBossRaid, PvEMode: PvEModeChaosMutator, BossID: BossSkyDragon, MapID: MapBridge, BotDifficulty: BotHard, Seed: 104,
			Players: []PlayerConfig{
				{ID: "r1", PlayerType: PlayerTypeBot, DisplayName: "R1", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponPhao, AvatarID: AvatarKnight},
				{ID: "r2", PlayerType: PlayerTypeBot, DisplayName: "R2", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponRonglua, AvatarID: AvatarMage},
				{ID: "r3", PlayerType: PlayerTypeBot, DisplayName: "R3", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponSamset, AvatarID: AvatarRanger},
				{ID: "r4", PlayerType: PlayerTypeBot, DisplayName: "R4", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponBoomerang, AvatarID: AvatarCyber},
			},
		},
		{
			GameID: "sim-boss-rush-3", RoomCode: "BR0003", Mode: ModeBossRaid, PvEMode: PvEModeBossRush, BossRushCount: 3, BotDifficulty: BotHard, Seed: 105,
			Players: []PlayerConfig{
				{ID: "r1", PlayerType: PlayerTypeBot, DisplayName: "R1", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponPhao, AvatarID: AvatarKnight},
				{ID: "r2", PlayerType: PlayerTypeBot, DisplayName: "R2", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponRonglua, AvatarID: AvatarMage},
				{ID: "r3", PlayerType: PlayerTypeBot, DisplayName: "R3", Team: 1, IsBot: true, BotDifficulty: BotHard, WeaponID: WeaponSamset, AvatarID: AvatarRanger},
			},
		},
	}
	for _, cfg := range v2Cases {
		sim, sErr := NewGame(cfg)
		if sErr != nil {
			t.Fatalf("v2 sim %s NewGame: %v", cfg.GameID, sErr)
		}
		for steps := 0; sim.Phase != PhaseGameOver && steps < MaxMatchTurns+60; steps++ {
			acted, stepErr := sim.StepAI()
			if stepErr != nil || !acted {
				t.Fatalf("v2 sim %s stalled at step %d: acted=%v err=%v", cfg.GameID, steps, acted, stepErr)
			}
		}
		if sim.Phase != PhaseGameOver || len(sim.FinalStandings) != len(cfg.Players) {
			t.Fatalf("v2 sim %s did not finish cleanly: phase=%s standings=%d", cfg.GameID, sim.Phase, len(sim.FinalStandings))
		}
	}
}
