package gunny

import "testing"

func TestGunnyBoss345RebalancedCatalogAndSkills(t *testing.T) {
	mathias := GetBossSpec(BossMathias)
	if mathias.MaxHP != 8200 || mathias.BaseDamage != 250 || mathias.ShieldHP != 650 ||
		mathias.RageThreshold != 650 || mathias.MinionHP != 290 || mathias.MinionDamage != 240 ||
		mathias.ProximityDamage != 380 {
		t.Fatalf("unexpected rebalanced Mathias spec: %+v", mathias)
	}
	frost := GetBossSpec(BossFrostEmpress)
	if frost.MaxHP != 9200 || frost.BaseDamage != 260 || frost.ShieldHP != 720 ||
		frost.RageThreshold != 700 || frost.MinionHP != 400 || frost.MinionDamage != 165 ||
		frost.ProximityDamage != 390 {
		t.Fatalf("unexpected rebalanced Frost Empress spec: %+v", frost)
	}
	dragon := GetBossSpec(BossSkyDragon)
	if dragon.MaxHP != 10600 || dragon.BaseDamage != 275 || dragon.ShieldHP != 850 ||
		dragon.RageThreshold != 780 || dragon.MinionHP != 380 || dragon.MinionDamage != 165 ||
		dragon.ProximityDamage != 420 {
		t.Fatalf("unexpected rebalanced Sky Dragon spec: %+v", dragon)
	}

	// 1. Mathias Flame Sweep (-300 HP + Burn 85x2), Phase 2 Magma Laser (-370), Survivable Rage Wipe (-1050 from 1200 HP)
	gm, err := NewGame(NewGameConfig{
		GameID: "clarity-mathias", RoomCode: "CLM001", Mode: ModeBossRaid, MapID: MapVolcano, BossID: BossMathias, Seed: 11,
		Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponPhao, AvatarID: AvatarKnight}},
	})
	if err != nil {
		t.Fatal(err)
	}
	bIdx := gm.findActorIndex("boss_mathias")
	gm.Actors[bIdx].BossPhase = 2
	gm.Actors[0].HP = 1200
	ExecuteBossTurn(gm, bIdx)
	if gm.Actors[0].HP != 900 || gm.Actors[0].Status.BurnTurns != 2 || gm.Actors[0].Status.BurnDamage != 85 {
		t.Fatalf("expected Mathias Flame Sweep -300 HP + Burn 85x2, got hp=%d burn=%dx%d",
			gm.Actors[0].HP, gm.Actors[0].Status.BurnDamage, gm.Actors[0].Status.BurnTurns)
	}
	if len(gm.HazardZones) != 1 || gm.HazardZones[0].Kind != "laser_line" || gm.HazardZones[0].Damage != 370 {
		t.Fatalf("expected Mathias Phase 2 Magma Laser 370 telegraph, got %+v", gm.HazardZones)
	}
	var sweepEv *BossEvent
	for i := range gm.LastShotReplay.BossEvents {
		if gm.LastShotReplay.BossEvents[i].Kind == "flame_sweep" {
			sweepEv = &gm.LastShotReplay.BossEvents[i]
			break
		}
	}
	if sweepEv == nil || len(sweepEv.TargetHits) != 1 || sweepEv.TargetHits[0].Damage != 300 || !sweepEv.TargetHits[0].Burned || sweepEv.MechanicSummaryVi == "" {
		t.Fatalf("expected structured flame_sweep BossEvent with TargetHits, got %+v", sweepEv)
	}

	// Mathias non-enraged Rage Wipe deals 1050 (survivable from 1200 HP -> 150 HP)
	gm.HazardZones = nil
	gm.Actors[0].HP = 1200
	gm.Actors[bIdx].BossRageState = "charging"
	gm.Actors[bIdx].BossRageDamageTaken = 200
	ExecuteBossTurn(gm, bIdx)
	if !gm.Actors[0].Alive || gm.Actors[0].HP != 150 {
		t.Fatalf("expected Mathias Rage Wipe (-1050) survivable from 1200 HP -> 150 HP, got alive=%v hp=%d", gm.Actors[0].Alive, gm.Actors[0].HP)
	}

	// 2. Frost Empress: Frost Nova (400, kind="frost_nova", Freeze 1T + Fatigue 1T), Glacial Lance (380), Cryo Shield (+350, kind="cryo_shield")
	gf, err := NewGame(NewGameConfig{
		GameID: "clarity-frost", RoomCode: "CLF001", Mode: ModeBossRaid, MapID: MapIcePeak, BossID: BossFrostEmpress, Seed: 22,
		Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponPhao, AvatarID: AvatarKnight}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fIdx := gf.findActorIndex("boss_frost_empress")
	ExecuteBossTurn(gf, fIdx) // Step 0: Frost Nova telegraph 400
	if len(gf.HazardZones) != 1 || gf.HazardZones[0].Kind != "frost_nova" || gf.HazardZones[0].Damage != 400 {
		t.Fatalf("expected Frost Nova 400 telegraph, got %+v", gf.HazardZones)
	}
	gf.Actors[0].HP = 1200
	gf.Actors[0].Status.FrozenTurns = 0
	gf.Actors[0].X = gf.HazardZones[0].X
	gf.Actors[0].Y = gf.HazardZones[0].Y
	evBeforeStep1 := len(gf.Events)
	ExecuteBossTurn(gf, fIdx) // Detonates Frost Nova + runs Step 1 (Golems + Glacial Lance 380)
	if gf.Actors[0].HP != 800 || gf.Actors[0].Status.FrozenTurns != 1 || gf.Actors[0].Status.FatigueTurns != 1 {
		t.Fatalf("expected Frost Nova -400 HP + Freeze 1T + Fatigue 1T, got hp=%d freeze=%d fatigue=%d",
			gf.Actors[0].HP, gf.Actors[0].Status.FrozenTurns, gf.Actors[0].Status.FatigueTurns)
	}
	foundNova := false
	for _, ev := range gf.LastShotReplay.BossEvents {
		if ev.Kind == "frost_nova" {
			foundNova = true
			if ev.HazardKind != "frost_nova" || len(ev.TargetHits) != 1 || ev.TargetHits[0].Damage != 400 || !ev.TargetHits[0].Froze {
				t.Fatalf("unexpected frost_nova BossEvent telemetry: %+v", ev)
			}
		}
	}
	if !foundNova {
		t.Fatalf("expected distinct Kind=frost_nova BossEvent, got %+v", gf.LastShotReplay.BossEvents)
	}
	if len(gf.HazardZones) != 1 || gf.HazardZones[0].Kind != "laser_line" || gf.HazardZones[0].Damage != 380 {
		t.Fatalf("expected Glacial Lance 380 telegraph on Step 1, got %+v", gf.HazardZones)
	}
	if len(gf.Events) <= evBeforeStep1 {
		t.Fatalf("expected Frost Empress Step 1 to emit BattleLog event")
	}

	// Step 2: Cryo Shield refresh (+350, distinct kind="cryo_shield")
	gf.HazardZones = nil
	gf.Actors[0].HP = 1200
	evBeforeStep2 := len(gf.Events)
	ExecuteBossTurn(gf, fIdx)
	if gf.Actors[fIdx].BossShieldHP != 350 {
		t.Fatalf("expected Frost Empress Cryo Shield +350, got %d", gf.Actors[fIdx].BossShieldHP)
	}
	foundCryoShield := false
	for _, ev := range gf.LastShotReplay.BossEvents {
		if ev.Kind == "cryo_shield" {
			foundCryoShield = true
		}
	}
	if !foundCryoShield || len(gf.Events) <= evBeforeStep2 {
		t.Fatalf("expected cryo_shield BossEvent and BattleLog line, events=%+v", gf.LastShotReplay.BossEvents)
	}

	// 3. Sky Dragon: Sky Meteor (440) + 36px crater, Dragon Breath (410 + Burn 95x2), Dragon Shield (+400, distinct kind="dragon_shield" + "seal_curse")
	gd, err := NewGame(NewGameConfig{
		GameID: "clarity-dragon", RoomCode: "CLD001", Mode: ModeBossRaid, MapID: MapBridge, BossID: BossSkyDragon, Seed: 33,
		Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponPhao, AvatarID: AvatarKnight}},
	})
	if err != nil {
		t.Fatal(err)
	}
	dIdx := gd.findActorIndex("boss_sky_dragon")
	ExecuteBossTurn(gd, dIdx) // Step 0: Sky Meteor 440 + 36px Fireballs
	if len(gd.HazardZones) == 0 || gd.HazardZones[0].Damage != 440 {
		t.Fatalf("expected Sky Meteor 440 telegraph, got %+v", gd.HazardZones)
	}
	if len(gd.LastShotReplay.Projectiles) == 0 || gd.LastShotReplay.Projectiles[0].Impact.CraterRadius != 36 {
		t.Fatalf("expected Sky Dragon Bridge-Breaker Fireball crater 36px, got %+v", gd.LastShotReplay.Projectiles)
	}
	gd.HazardZones = nil
	gd.Actors[0].HP = 1200
	evBeforeDragon1 := len(gd.Events)
	ExecuteBossTurn(gd, dIdx) // Step 1: Dragon Breath 410 + Wyrms
	if len(gd.HazardZones) != 1 || gd.HazardZones[0].Kind != "laser_line" || gd.HazardZones[0].Damage != 410 || len(gd.Events) <= evBeforeDragon1 {
		t.Fatalf("expected Dragon Breath 410 laser + BattleLog event, got hazards=%+v", gd.HazardZones)
	}
	// Detonate Dragon Breath laser on Step 2 and check Burn 95x2 + dragon_shield (+400) + seal_curse
	gd.Actors[0].HP = 1200
	gd.Actors[0].Status.FrozenTurns = 0
	gd.Actors[0].Y = gd.HazardZones[0].Y
	evBeforeDragon2 := len(gd.Events)
	ExecuteBossTurn(gd, dIdx)
	if gd.Actors[0].Status.BurnTurns != 2 || gd.Actors[0].Status.BurnDamage != 95 {
		t.Fatalf("expected Sky Dragon Breath Burn 95x2, got %dx%d", gd.Actors[0].Status.BurnDamage, gd.Actors[0].Status.BurnTurns)
	}
	if gd.Actors[dIdx].BossShieldHP != 400 {
		t.Fatalf("expected Sky Dragon Shield +400, got %d", gd.Actors[dIdx].BossShieldHP)
	}
	foundDragonShield, foundSeal := false, false
	for _, ev := range gd.LastShotReplay.BossEvents {
		if ev.Kind == "dragon_shield" {
			foundDragonShield = true
		}
		if ev.Kind == "seal_curse" && len(ev.TargetHits) == 1 && ev.TargetHits[0].Sealed {
			foundSeal = true
		}
	}
	if !foundDragonShield || !foundSeal || len(gd.Events) <= evBeforeDragon2 {
		t.Fatalf("expected BOTH dragon_shield and seal_curse + BattleLog on Sky Dragon step 2, got %+v", gd.LastShotReplay.BossEvents)
	}
}

func TestGunnyBossCycleNoStep0SkipAfterRageCheck(t *testing.T) {
	cases := []struct {
		name      string
		bossID    BossID
		mapID     MapID
		phase     int
		cycleLen  int
		wantStep0 func(g *GameState) bool
	}{
		{
			name:     "mathias_p1",
			bossID:   BossMathias,
			mapID:    MapVolcano,
			phase:    1,
			cycleLen: 4,
			wantStep0: func(g *GameState) bool {
				for _, ev := range g.LastShotReplay.BossEvents {
					if ev.Kind == "flame_sweep" {
						return true
					}
				}
				return false
			},
		},
		{
			name:     "mathias_p3",
			bossID:   BossMathias,
			mapID:    MapVolcano,
			phase:    3,
			cycleLen: 3,
			wantStep0: func(g *GameState) bool {
				return len(g.LastShotReplay.Projectiles) == 3 && len(g.HazardZones) > 0
			},
		},
		{
			name:     "frost_empress_p1",
			bossID:   BossFrostEmpress,
			mapID:    MapIcePeak,
			phase:    1,
			cycleLen: 4,
			wantStep0: func(g *GameState) bool {
				for _, z := range g.HazardZones {
					if z.Kind == "frost_nova" {
						return true
					}
				}
				return false
			},
		},
		{
			name:     "sky_dragon_p1",
			bossID:   BossSkyDragon,
			mapID:    MapBridge,
			phase:    1,
			cycleLen: 4,
			wantStep0: func(g *GameState) bool {
				for _, z := range g.HazardZones {
					if z.Kind == "meteor" {
						return true
					}
				}
				return false
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, err := NewGame(NewGameConfig{
				GameID: "cycle-" + tc.name, RoomCode: "CYC001", Mode: ModeBossRaid, MapID: tc.mapID, BossID: tc.bossID, Seed: 77,
				Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponPhao, AvatarID: AvatarKnight}},
			})
			if err != nil {
				t.Fatal(err)
			}
			bIdx := g.findActorIndex("boss_" + string(tc.bossID))
			g.Actors[bIdx].BossPhase = tc.phase
			if tc.phase >= 3 {
				g.Actors[bIdx].BossEnraged = true
				g.Actors[bIdx].HP = g.Actors[bIdx].MaxHP / 4
			}
			// Run one complete cycle (0 .. cycleLen-1 where last step starts Rage Charge)
			for i := 0; i < tc.cycleLen; i++ {
				g.Actors[0].HP = g.Actors[0].MaxHP
				g.Actors[0].Alive = true
				g.HazardZones = nil
				ExecuteBossTurn(g, bIdx)
			}
			if g.Actors[bIdx].BossRageState != "charging" {
				t.Fatalf("expected charging after %d steps, got %q", tc.cycleLen, g.Actors[bIdx].BossRageState)
			}
			turnBeforeRageCheck := g.Actors[bIdx].BossPhaseTurn
			// Interrupt rage and execute Rage Check turn -> MUST NOT increment BossPhaseTurn!
			g.Actors[bIdx].BossRageState = "interrupted"
			g.Actors[0].HP = g.Actors[0].MaxHP
			g.HazardZones = nil
			ExecuteBossTurn(g, bIdx)
			if g.Actors[bIdx].BossPhaseTurn != turnBeforeRageCheck {
				t.Fatalf("Rage Check turn must NOT increment BossPhaseTurn: before=%d after=%d",
					turnBeforeRageCheck, g.Actors[bIdx].BossPhaseTurn)
			}
			// Next turn MUST execute Step 0 (never skipped!)
			g.Actors[0].HP = g.Actors[0].MaxHP
			g.HazardZones = nil
			ExecuteBossTurn(g, bIdx)
			if !tc.wantStep0(g) {
				t.Fatalf("Step 0 was skipped after Rage Check! phaseTurn=%d bossEvents=%+v hazards=%+v",
					g.Actors[bIdx].BossPhaseTurn, g.LastShotReplay.BossEvents, g.HazardZones)
			}
		})
	}
}

func TestGunnyStructuredTelemetryStatusTicksAndTargetHits(t *testing.T) {
	// 1. HitResult telemetry: ShieldAbsorbed, ShieldBroken, WeakPointHit, StaggerAdded, RageInterrupted
	g, err := NewGame(NewGameConfig{
		GameID: "telemetry-1", RoomCode: "TEL001", Mode: ModeBossRaid, MapID: MapVolcano, BossID: BossMathias, Seed: 99,
		Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponPhao, AvatarID: AvatarKnight}},
	})
	if err != nil {
		t.Fatal(err)
	}
	bIdx := g.findActorIndex("boss_mathias")
	g.Actors[bIdx].BossShieldHP = 300
	g.Actors[bIdx].BossRageState = "charging"
	g.Actors[bIdx].BossRageDamageTaken = 0

	hr := ApplyHitDamage(g, &g.Actors[0], &g.Actors[bIdx], 400, 400, false, false, false, false, true)
	// Weak point multiplies 400 * 1.6 = 640, shield absorbs 300 and breaks, stagger = 640 * 2 = 1280 >= 650!
	if !hr.WeakPointHit || hr.Damage != 640 || hr.ShieldAbsorbed != 300 || !hr.ShieldBroken || hr.StaggerAdded != 1280 || !hr.RageInterrupted {
		t.Fatalf("unexpected HitResult telemetry: %+v", hr)
	}
	if hr.Reason != "weak_point" || hr.SourceLabelVi == "" {
		t.Fatalf("expected weak_point reason and Vietnamese weapon label, got %+v", hr)
	}

	// 2. Direct boss attack on Frozen target emits Thawed=true, Damage=0 in TargetHits!
	g.Actors[0].HP = 1000
	g.Actors[0].Status.FrozenTurns = 1
	g.Actors[bIdx].BossRageState = "idle"
	g.Actors[bIdx].BossPhaseTurn = 0
	ExecuteBossTurn(g, bIdx) // Flame Sweep on frozen player -> thaws with 0 dmg!
	if g.Actors[0].HP != 1000 || g.Actors[0].Status.FrozenTurns != 0 {
		t.Fatalf("expected frozen player to thaw with 0 dmg, got hp=%d frozen=%d", g.Actors[0].HP, g.Actors[0].Status.FrozenTurns)
	}
	var thawHit *HitResult
	for _, ev := range g.LastShotReplay.BossEvents {
		if ev.Kind == "flame_sweep" && len(ev.TargetHits) == 1 {
			cp := ev.TargetHits[0]
			thawHit = &cp
		}
	}
	if thawHit == nil || !thawHit.Thawed || thawHit.Damage != 0 || thawHit.Reason != "thaw" {
		t.Fatalf("expected Thawed=true Damage=0 in TargetHits, got %+v", thawHit)
	}

	// 3. Minion melee emits Kind="minion_melee" with TargetHits
	spawnMinions(g, GetBossSpec(BossFrostEmpress), []int{g.Actors[0].X + 30}, 4)
	mIdx := len(g.Actors) - 1
	g.Actors[mIdx].X = g.Actors[0].X + 30
	g.Actors[mIdx].Y = g.Actors[0].Y
	g.Actors[0].HP = 1000
	ExecuteMinionTurn(g, mIdx)
	if len(g.LastShotReplay.BossEvents) == 0 || g.LastShotReplay.BossEvents[0].Kind != "minion_melee" ||
		len(g.LastShotReplay.BossEvents[0].TargetHits) != 1 || g.LastShotReplay.BossEvents[0].TargetHits[0].Damage != 165 {
		t.Fatalf("expected Kind=minion_melee with 165 dmg TargetHits, got %+v", g.LastShotReplay.BossEvents)
	}

	// 4. StatusTicks: Burn DoT + Frozen skip + preserved real Turn on GameEvent!
	g2, err := NewGame(NewGameConfig{
		GameID: "telemetry-ticks", RoomCode: "TEL002", Mode: ModeSoloPvP, MapID: MapBridge, Seed: 51,
		Players: []PlayerConfig{
			{ID: "p1", PlayerType: PlayerTypeUser, DisplayName: "P1", Team: 1, WeaponID: WeaponLuudan, AvatarID: AvatarKnight},
			{ID: "p2", PlayerType: PlayerTypeUser, DisplayName: "P2", Team: 2, WeaponID: WeaponSamset, AvatarID: AvatarMage},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	initialEvTurn := g2.Events[0].Turn
	g2.Actors[0].Delay = 2000
	g2.Actors[1].Delay = 0
	g2.Actors[1].HP = 1000
	g2.Actors[1].Status.BurnTurns = 1
	g2.Actors[1].Status.BurnDamage = 85
	g2.Actors[1].Status.FrozenTurns = 1
	g2.LastShotReplay = &ShotReplay{Seq: 10, ShooterID: "p1"}

	g2.advanceTurn()
	if len(g2.StatusTicks) != 2 {
		t.Fatalf("expected 2 StatusTicks (burn + frozen_skip), got %+v", g2.StatusTicks)
	}
	if g2.StatusTicks[0].Kind != "burn" || g2.StatusTicks[0].Damage != 85 || g2.StatusTicks[0].NewHP != 915 || g2.StatusTicks[0].LabelVi == "" {
		t.Fatalf("unexpected burn StatusTick: %+v", g2.StatusTicks[0])
	}
	if g2.StatusTicks[1].Kind != "frozen_skip" || g2.StatusTicks[1].Damage != 0 || g2.StatusTicks[1].LabelVi == "" {
		t.Fatalf("unexpected frozen_skip StatusTick: %+v", g2.StatusTicks[1])
	}
	if len(g2.LastShotReplay.StatusTicks) != 2 {
		t.Fatalf("expected StatusTicks mirrored onto LastShotReplay, got %+v", g2.LastShotReplay.StatusTicks)
	}
	// Historical event turn MUST remain unchanged (not overwritten with current TurnNumber)!
	if g2.Events[0].Turn != initialEvTurn || g2.TurnNumber <= initialEvTurn {
		t.Fatalf("expected historical event turn preserved (%d) while TurnNumber advanced (%d)", g2.Events[0].Turn, g2.TurnNumber)
	}

	// 5. Meteor crater Pit-KO captured in BossEvent.TargetHits!
	gPit, err := NewGame(NewGameConfig{
		GameID: "telemetry-pit", RoomCode: "TEL003", Mode: ModeBossRaid, MapID: MapBridge, BossID: BossSkyDragon, Seed: 61,
		Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponLuudan, AvatarID: AvatarKnight}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Clear terrain below player so digging a 42px meteor crater collapses them into Abyss!
	px, py := gPit.Actors[0].X, gPit.Actors[0].Y
	for y := py + 6; y < WorldHeight; y += 2 {
		for x := maxInt(0, px-60); x <= minInt(WorldWidth-1, px+60); x += 2 {
			setBit(gPit.Terrain.Fore, x/2, y/2, false)
			setBit(gPit.Terrain.Bedrock, x/2, y/2, false)
		}
	}
	dIdx2 := gPit.findActorIndex("boss_sky_dragon")
	gPit.Actors[0].HP = 1200
	gPit.HazardZones = []HazardZone{{
		ID: "hz_pit", Kind: "meteor", X: px, Y: py, Radius: 75, TurnsLeft: 1, Damage: 440, OwnerID: gPit.Actors[dIdx2].ID, Label: "Thiên Thạch Hắc Long",
	}}
	rep := &ShotReplay{Seq: 1}
	ResolveHazardZonesForOwner(gPit, gPit.Actors[dIdx2].ID, dIdx2, rep)
	if gPit.Actors[0].Alive || gPit.Actors[0].KOReason != "abyss" {
		t.Fatalf("expected meteor Pit-KO into abyss, got alive=%v koReason=%q", gPit.Actors[0].Alive, gPit.Actors[0].KOReason)
	}
	if len(rep.BossEvents) != 1 || len(rep.BossEvents[0].TargetHits) != 1 || !rep.BossEvents[0].TargetHits[0].AbyssKO {
		t.Fatalf("expected meteor BossEvent.TargetHits to capture AbyssKO victim, got %+v", rep.BossEvents)
	}

	// 6. Player shot breaking Boss shield emits Kind="shield_break" BossEvent!
	gBreak, err := NewGame(NewGameConfig{
		GameID: "telemetry-shield-break", RoomCode: "TEL004", Mode: ModeBossRaid, MapID: MapVolcano, BossID: BossMathias, Seed: 71,
		Players: []PlayerConfig{{ID: "h1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponPhao, AvatarID: AvatarKnight}},
	})
	if err != nil {
		t.Fatal(err)
	}
	mbIdx := gBreak.findActorIndex("boss_mathias")
	// Place player close enough for a guaranteed direct hit that breaks a 50-HP shield.
	gBreak.ActiveActorID = "h1"
	gBreak.Actors[0].X = gBreak.Actors[mbIdx].X - 160
	gBreak.Actors[0].Y = gBreak.Actors[mbIdx].Y
	gBreak.Actors[0].Facing = 1
	gBreak.Actors[mbIdx].BossShieldHP = 50
	gBreak.Actors[mbIdx].BossShieldMaxHP = 650
	gBreak.WindTenths = 0
	if err := gBreak.ApplyAction("h1", ActionPayload{Type: ActionFire, Angle: 25, Power: 35, Facing: 1}); err != nil {
		t.Fatalf("shield break fire failed: %v", err)
	}
	foundShieldBreak := false
	if gBreak.LastShotReplay != nil {
		for _, ev := range gBreak.LastShotReplay.BossEvents {
			if ev.Kind == "shield_break" {
				foundShieldBreak = true
				break
			}
		}
	}
	if !foundShieldBreak || gBreak.Actors[mbIdx].BossShieldHP != 0 {
		t.Fatalf("expected shield_break BossEvent and BossShieldHP=0, got shield=%d replay=%+v",
			gBreak.Actors[mbIdx].BossShieldHP, gBreak.LastShotReplay)
	}
}
