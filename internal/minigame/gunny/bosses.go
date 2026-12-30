package gunny

import (
	"fmt"
	"math"
	"sort"
)

// SpawnBossActor constructs the dynamically scaled Boss ActorState settled onto the arena's boss throne.
func SpawnBossActor(g *GameState, bossID BossID, seatIndex int) ActorState {
	spec := GetBossSpec(bossID)
	ms := GetMapSpec(g.MapID)
	spawnX := ms.BossSpawnX
	spawnY, ok := g.Terrain.FindSurfaceNear(spawnX, ms.BossSpawnY)
	if !ok {
		spawnY = 500
	}

	squad := clampSquadSize(g.SquadSize)
	hpMult := PartyHPMult(squad)
	shieldMult := PartyShieldMult(squad)
	rageMult := PartyRageMult(squad)
	dmgMult := 1.0
	if g.PvEMode == PvEModeNightmare {
		hpMult *= 1.45
		dmgMult *= 1.25
	}

	scaledHP := int(math.Round(float64(spec.MaxHP) * hpMult))
	scaledBaseDmg := int(math.Round(float64(spec.BaseDamage) * dmgMult))
	scaledShield := int(math.Round(float64(spec.ShieldHP) * shieldMult))
	scaledRage := 0
	if spec.RageThreshold > 0 {
		scaledRage = int(math.Round(float64(spec.RageThreshold) * rageMult))
	}
	initDelay := effectiveBossDelay(g, spec, nil) / 2

	return ActorState{
		ID:                  fmt.Sprintf("boss_%s", spec.ID),
		Kind:                ActorKindBoss,
		PlayerType:          PlayerTypeBot,
		DisplayName:         spec.NameVi,
		Team:                2,
		SeatIndex:           seatIndex,
		IsBot:               true,
		BotDifficulty:       g.BotDifficulty,
		WeaponID:            WeaponPhao,
		AvatarID:            AvatarKnight,
		BossID:              spec.ID,
		X:                   spawnX,
		Y:                   spawnY,
		Facing:              -1,
		Angle:               45,
		HP:                  scaledHP,
		MaxHP:               scaledHP,
		Alive:               true,
		Grade:               DefaultBaseGrade,
		Attack:              spec.Attack,
		Defence:             spec.Defence,
		Agility:             spec.Agility,
		Lucky:               spec.Lucky,
		BaseDamage:          scaledBaseDmg,
		BaseGuard:           spec.BaseGuard,
		Delay:               initDelay,
		Energy:              300,
		MaxEnergy:           300,
		ItemCharges:         map[ItemID]int{},
		BossPhase:           1,
		BossMaxPhases:       spec.MaxPhases,
		BossPhaseThresholds: scaledBossThresholds(spec, g.PvEMode),
		BossShieldHP:        0,
		BossShieldMaxHP:     scaledShield,
		BossRageState:       "idle",
		BossRageThreshold:   scaledRage,
		BossSweepSide:       -1,
		HitboxHalfW:         spec.HitboxHalfW,
		HitboxH:             spec.HitboxH,
	}
}

func countLivingMinions(g *GameState) int {
	n := 0
	for i := range g.Actors {
		if g.Actors[i].Alive && g.Actors[i].Kind == ActorKindMinion {
			n++
		}
	}
	return n
}

func spawnMinions(g *GameState, spec BossSpec, xs []int, maxAlive int) []string {
	spawnedIDs := make([]string, 0, len(xs))
	hpScale := 1.0
	if g.PvEMode == PvEModeNightmare {
		hpScale = 1.25
	}
	mHP := int(math.Round(float64(spec.MinionHP) * hpScale))
	mDmg := int(math.Round(float64(spec.MinionDamage) * hpScale))

	for _, mx := range xs {
		if countLivingMinions(g) >= maxAlive {
			break
		}
		my, ok := g.Terrain.FindSurfaceNear(mx, 430)
		if !ok {
			continue
		}
		g.MinionSeq++
		id := fmt.Sprintf("minion_%s_%d", spec.MinionKind, g.MinionSeq)
		g.Actors = append(g.Actors, ActorState{
			ID:          id,
			Kind:        ActorKindMinion,
			PlayerType:  PlayerTypeBot,
			DisplayName: spec.MinionNameVi,
			Team:        2,
			SeatIndex:   len(g.Actors),
			IsBot:       true,
			WeaponID:    WeaponLuudan,
			AvatarID:    AvatarKnight,
			MinionKind:  spec.MinionKind,
			X:           mx,
			Y:           my,
			Facing:      -1,
			Angle:       45,
			HP:          mHP,
			MaxHP:       mHP,
			Alive:       true,
			Grade:       10,
			Attack:      85,
			Defence:     45,
			Agility:     80,
			Lucky:       35,
			BaseDamage:  mDmg,
			BaseGuard:   50,
			Delay:       880,
			Energy:      200,
			MaxEnergy:   200,
			ItemCharges: map[ItemID]int{},
			HitboxHalfW: 18,
			HitboxH:     34,
		})
		spawnedIDs = append(spawnedIDs, id)
	}
	return spawnedIDs
}

func livingTeamPlayers(g *GameState, team int) []int {
	out := make([]int, 0, 4)
	for i := range g.Actors {
		if g.Actors[i].Alive && g.Actors[i].Team == team && g.Actors[i].Kind == ActorKindPlayer {
			out = append(out, i)
		}
	}
	return out
}

func collectSortedHits(hitMap map[string]*HitResult) []HitResult {
	if len(hitMap) == 0 {
		return nil
	}
	hits := make([]HitResult, 0, len(hitMap))
	for _, h := range hitMap {
		hits = append(hits, *h)
	}
	sort.Slice(hits, func(i, j int) bool {
		return hits[i].TargetID < hits[j].TargetID
	})
	return hits
}

func collectTargetIDs(hits []HitResult) []string {
	if len(hits) == 0 {
		return nil
	}
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.TargetID
	}
	return ids
}

func applyDirectBossDamageHit(
	g *GameState,
	boss *ActorState,
	target *ActorState,
	rawDmg int,
	reason string,
	sourceLabelVi string,
) HitResult {
	res := HitResult{
		TargetID:      target.ID,
		NewHP:         target.HP,
		NewX:          target.X,
		NewY:          target.Y,
		Reason:        reason,
		SourceLabelVi: sourceLabelVi,
	}
	if !target.Alive {
		return res
	}
	if reason != "shatter" && reason != "wipe" && target.Status.FrozenTurns > 0 {
		target.Status.FrozenTurns = 0
		res.Thawed = true
		res.Damage = 0
		res.Reason = "thaw"
		if sourceLabelVi != "" {
			res.SourceLabelVi = sourceLabelVi + " (Phá Băng 0 ST)"
		} else {
			res.SourceLabelVi = "Phá Băng (0 ST)"
		}
		res.NewHP = target.HP
		return res
	}
	if g != nil && g.HasMutator(MutatorGlassCannon) && reason != "wipe" {
		rawDmg = int(math.Round(float64(rawDmg) * 1.35))
	}
	if rawDmg < 1 {
		rawDmg = 1
	}
	target.HP -= rawDmg
	target.Status.StealthTurns = 0
	res.Damage = rawDmg
	if target.HP <= 0 {
		target.HP = 0
		target.Alive = false
		if reason == "wipe" {
			target.KOReason = "wipe"
		} else {
			target.KOReason = "damage"
		}
		g.ElimCounter++
		target.EliminationOrder = g.ElimCounter
		if boss != nil {
			boss.Kills++
		}
		res.Killed = true
	} else {
		gain := (rawDmg*2/5 + 5) / 2
		if g != nil && g.HasMutator(MutatorOverchargeDander) {
			gain *= 2
		}
		target.Dander = minInt(MaxDander, target.Dander+gain)
	}
	res.NewHP = target.HP
	return res
}

func applyDirectBossDamage(g *GameState, boss *ActorState, target *ActorState, rawDmg int, reason string) int {
	return applyDirectBossDamageHit(g, boss, target, rawDmg, reason, "").Damage
}

// fireBossProjectiles runs N wind-compensated aimed boss ballistic shots and returns ProjectileReplays.
// Crystal Walls belong to the Boss, so shots from its own side pass through them.
func fireBossProjectiles(
	g *GameState,
	bossIdx int,
	targetIdx int,
	count int,
	style BallStyle,
	craterR int,
	blastR int,
	dmgScale float64,
	preferHighArc bool,
	isFrost bool,
) ([]ProjectileReplay, int, int) {
	boss := &g.Actors[bossIdx]
	target := &g.Actors[targetIdx]
	targetBox := GetActorHitbox(target)
	if boss.BossEnraged {
		dmgScale *= 1.20
	}
	if g.HasMutator(MutatorFragileEarth) && craterR > 0 {
		craterR = int(math.Round(float64(craterR) * 1.35))
	}

	windComp := 0.94
	if boss.BossID == BossMathias || boss.BossID == BossFrostEmpress || boss.BossID == BossSkyDragon {
		windComp = 1.0
	}
	ball := BallPhysicsParams{Weight: 1.0, Wind: 1.0, Drag: 0.95, Mass: 1.0}
	sol := SolveBallisticShot(BallisticSolveParams{
		Shooter:          boss,
		TargetX:          targetBox.CenterX,
		TargetY:          targetBox.CenterY,
		MinAngle:         20,
		MaxAngle:         75,
		MapID:            g.MapID,
		Wind:             float64(g.WindTenths) / 10.0,
		WindCompensation: windComp,
		Ball:             ball,
		Terrain:          g.Terrain,
		Actors:           g.Actors,
		PreferHighArc:    preferHighArc,
	})
	boss.Facing = sol.Facing
	boss.Angle = sol.Angle
	boss.LastPower = sol.Power

	projs := make([]ProjectileReplay, 0, count)
	for i := 0; i < count; i++ {
		scatterP := float64(g.RNG.Intn(5)-2) * 0.7
		scatterA := float64(i) * 2.5
		if i > 0 {
			scatterP += float64(i) * 1.8
		}
		pwr := math.Max(12, math.Min(100, float64(sol.Power)+scatterP))
		ang := math.Max(15, math.Min(78, float64(sol.Angle)+scatterA))
		sim := SimulateProjectile(ProjectileSimInput{
			StartX:      float64(boss.X + boss.Facing*36),
			StartY:      float64(boss.Y - boss.HitboxH/2),
			AngleDeg:    ang,
			Facing:      boss.Facing,
			Power:       pwr,
			MapID:       g.MapID,
			Wind:        float64(g.WindTenths) / 10.0,
			Ball:        ball,
			ShooterID:   boss.ID,
			ShooterTeam: boss.Team,
			Terrain:     g.Terrain,
			Actors:      g.Actors,
		})

		dug := false
		hitMap := make(map[string]*HitResult)
		if sim.HitType != "out_of_bounds" {
			ix := int(math.Round(sim.ImpactX))
			iy := int(math.Round(sim.ImpactY))
			if !isFrost && craterR > 0 {
				noHoleBlocked := false
				for k := range g.Actors {
					a := &g.Actors[k]
					if !a.Alive || a.Status.NoHoleTurns <= 0 {
						continue
					}
					if DistanceToHitbox(sim.ImpactX, sim.ImpactY, GetActorHitbox(a)) < float64(blastR) {
						noHoleBlocked = true
						break
					}
				}
				if !noHoleBlocked {
					dug = g.Terrain.DigCrater(ix, iy, craterR)
					if dug {
						g.Craters = append(g.Craters, CraterRecord{X: ix, Y: iy, Radius: craterR})
					}
				}
			}

			applyBurn := style == BallStyleMeteor || style == BallStyleDragon
			for k := range g.Actors {
				a := &g.Actors[k]
				if !a.Alive || a.Team == boss.Team {
					continue
				}
				d := DistanceToHitbox(sim.ImpactX, sim.ImpactY, GetActorHitbox(a))
				if d < float64(blastR) {
					tot, baseDmg, crit := CalcDamage(boss, a, d, float64(blastR), dmgScale, 1.0, false, 0, g.RNG)
					hr := ApplyHitDamage(g, boss, a, tot, baseDmg, crit, isFrost, false, applyBurn, false)
					cp := hr
					hitMap[a.ID] = &cp
				}
			}
			if dug {
				SettleActorsAfterBlast(g, boss, hitMap)
			}
		}

		hits := make([]HitResult, 0, len(hitMap))
		for _, h := range hitMap {
			hits = append(hits, *h)
		}
		sort.Slice(hits, func(i, j int) bool {
			return hits[i].TargetID < hits[j].TargetID
		})
		projs = append(projs, ProjectileReplay{
			Index:      i,
			DelayMs:    i * 300,
			BallStyle:  style,
			GuidedLock: sim.GuidedLock,
			Points:     sim.Points,
			Impact: ProjectileImpact{
				X:            round1(sim.ImpactX),
				Y:            round1(sim.ImpactY),
				HitType:      sim.HitType,
				CraterRadius: craterR,
				Dug:          dug,
				Hits:         hits,
			},
		})
	}
	return projs, sol.Angle, sol.Power
}

// ExecuteBossTurn runs one full PvE Boss turn (hazard detonation, phase check, proximity punish, boss cycle).
func ExecuteBossTurn(g *GameState, bossIdx int) {
	boss := &g.Actors[bossIdx]
	spec := GetBossSpec(boss.BossID)
	windBefore := float64(g.WindTenths) / 10.0

	g.ReplaySeq++
	replay := &ShotReplay{
		Seq:         g.ReplaySeq,
		ShooterID:   boss.ID,
		ShooterName: boss.DisplayName,
		WeaponID:    boss.WeaponID,
		UsedItems:   []ItemID{},
		Angle:       45,
		Power:       50,
		Facing:      boss.Facing,
		WindBefore:  windBefore,
		Projectiles: []ProjectileReplay{},
		BossEvents:  []BossEvent{},
	}
	g.BossBanner = ""

	// 1. Detonate any telegraphed hazards armed on the Boss's previous turn!
	ResolveHazardZonesForOwner(g, boss.ID, bossIdx, replay)

	// 2. Evaluate HP-threshold phase transitions idempotently.
	CheckBossPhaseTransition(g, bossIdx, replay)

	players := livingTeamPlayers(g, 1)
	if len(players) == 0 {
		g.LastShotReplay = replay
		scheduleBossNextTurn(g, spec, boss)
		return
	}

	// 3. Proximity Punish Zone (anti-cheese melee slam when players camp beside Boss).
	nearTargets := make([]int, 0, len(players))
	for _, pi := range players {
		p := &g.Actors[pi]
		tooClose := false
		if boss.BossID == BossAntQueen && p.X > 1140 {
			tooClose = true
		} else if math.Abs(float64(p.X-boss.X)) < float64(spec.ProximityRange) {
			tooClose = true
		}
		if tooClose {
			nearTargets = append(nearTargets, pi)
		}
	}
	if len(nearTargets) > 0 && boss.BossRageState != "charging" {
		proxBase := spec.ProximityDamage
		if proxBase <= 0 {
			proxBase = 460
		}
		slamDmg := scaleBossSkillDamage(g, boss, proxBase)
		hitMap := make(map[string]*HitResult, len(nearTargets))
		for _, pi := range nearTargets {
			hr := applyDirectBossDamageHit(g, boss, &g.Actors[pi], slamDmg, "proximity_slam", "Trừng Phạt Cận Chiến")
			cp := hr
			hitMap[hr.TargetID] = &cp
		}
		targetHits := collectSortedHits(hitMap)
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:              "proximity_slam",
			Label:             fmt.Sprintf("%s trừng phạt cận chiến (-%d HP)!", boss.DisplayName, slamDmg),
			X:                 intPtr(boss.X),
			Y:                 intPtr(boss.Y),
			Radius:            intPtr(spec.ProximityRange),
			Damage:            intPtr(slamDmg),
			Intensity:         "heavy",
			SfxCue:            "boss_quake_heavy",
			TargetIDs:         collectTargetIDs(targetHits),
			Reason:            "proximity_slam",
			MechanicSummaryVi: fmt.Sprintf("Đứng quá gần %s (<%dpx) nên bị quét cận chiến (-%d HP)!", boss.DisplayName, spec.ProximityRange, slamDmg),
			TargetHits:        targetHits,
		})
		g.pushEvent("boss", boss.ID,
			fmt.Sprintf("%s vung đòn cận chiến trừng phạt (-%d HP)!", boss.DisplayName, slamDmg),
			fmt.Sprintf("%s unleashed a proximity punish slam (-%d HP)!", boss.DisplayName, slamDmg))
		g.LastShotReplay = replay
		scheduleBossNextTurn(g, spec, boss)
		return
	}

	// 4. Execute Boss-specific phase cycle.
	// Preserve cycle alignment: Rage Check turns resolve charging/interrupted state and must NOT
	// increment BossPhaseTurn (otherwise Step 0 skills are skipped on the following cycle).
	wasRageCheck := boss.BossRageState == "charging" || boss.BossRageState == "interrupted"
	switch boss.BossID {
	case BossAntQueen:
		runAntQueenCycle(g, bossIdx, spec, players, replay)
	case BossGuluKing:
		runGuluKingCycle(g, bossIdx, spec, players, replay)
	case BossMathias:
		runMathiasCycle(g, bossIdx, spec, players, replay)
	case BossFrostEmpress:
		runFrostEmpressCycle(g, bossIdx, spec, players, replay)
	case BossSkyDragon:
		runSkyDragonCycle(g, bossIdx, spec, players, replay)
	}

	// Re-fetch pointer after cycle in case spawnMinions reallocated g.Actors.
	boss = &g.Actors[bossIdx]
	if !wasRageCheck {
		boss.BossPhaseTurn++
	}
	scheduleBossNextTurn(g, spec, boss)
	g.LastShotReplay = replay
}

const (
	minionTurnDelay      = 900
	bomblingTriggerRange = 120
)

func nearestPlayerIdx(g *GameState, m *ActorState, players []int) int {
	nearest, bestD := players[0], math.MaxFloat64
	for _, pi := range players {
		if d := math.Hypot(float64(g.Actors[pi].X-m.X), float64(g.Actors[pi].Y-m.Y)); d < bestD {
			bestD, nearest = d, pi
		}
	}
	return nearest
}

// bomblingIsStranded reports whether a Bombling can neither explode nor take a step towards
// its target, for example at the edge of a chasm. Such turns would only make players wait.
func bomblingIsStranded(g *GameState, m *ActorState) bool {
	if m.Kind != ActorKindMinion || m.MinionKind != "bombling" {
		return false
	}
	players := livingTeamPlayers(g, 1)
	if len(players) == 0 {
		return false
	}
	target := &g.Actors[nearestPlayerIdx(g, m, players)]
	if math.Hypot(float64(target.X-m.X), float64(target.Y-m.Y)) <= bomblingTriggerRange {
		return false
	}
	dir := -1
	if target.X > m.X {
		dir = 1
	}
	_, _, moved, fell := g.Terrain.FindNextWalkPoint(m.X, m.Y, dir)
	return !moved || fell
}

// ExecuteMinionTurn moves a living minion toward nearest Team 1 player and attacks/detonates.
func ExecuteMinionTurn(g *GameState, minionIdx int) {
	m := &g.Actors[minionIdx]
	players := livingTeamPlayers(g, 1)
	if len(players) == 0 {
		m.Delay += 800
		return
	}

	targetIdx := nearestPlayerIdx(g, m, players)
	target := &g.Actors[targetIdx]
	dir := -1
	if target.X > m.X {
		dir = 1
	}
	m.Facing = dir

	walkSteps := 35
	if m.MinionKind == "bombling" {
		walkSteps = 45
	}
	for step := 0; step < walkSteps; step++ {
		if math.Hypot(float64(target.X-m.X), float64(target.Y-m.Y)) <= 85 {
			break
		}
		nx, ny, moved, fell := g.Terrain.FindNextWalkPoint(m.X, m.Y, dir)
		if !moved || fell {
			break
		}
		m.X = nx
		m.Y = ny
	}

	dist := math.Hypot(float64(target.X-m.X), float64(target.Y-m.Y))
	g.ReplaySeq++
	replay := &ShotReplay{
		Seq:         g.ReplaySeq,
		ShooterID:   m.ID,
		ShooterName: m.DisplayName,
		WeaponID:    m.WeaponID,
		UsedItems:   []ItemID{},
		Angle:       45,
		Power:       45,
		Facing:      m.Facing,
		WindBefore:  float64(g.WindTenths) / 10.0,
		Projectiles: []ProjectileReplay{},
		BossEvents:  []BossEvent{},
	}

	if m.MinionKind == "bombling" && dist <= bomblingTriggerRange {
		detDmg := m.BaseDamage
		if detDmg < 240 {
			detDmg = 240
		}
		hitMap := make(map[string]*HitResult)
		dug := g.Terrain.DigCrater(m.X, m.Y, 38)
		if dug {
			g.Craters = append(g.Craters, CraterRecord{X: m.X, Y: m.Y, Radius: 38})
		}
		for _, pi := range players {
			p := &g.Actors[pi]
			if math.Hypot(float64(p.X-m.X), float64(p.Y-m.Y)) <= 135 {
				hr := applyDirectBossDamageHit(g, m, p, detDmg, "bombling_explode", "Bom Cảm Tử Phát Nổ")
				cp := hr
				hitMap[hr.TargetID] = &cp
			}
		}
		m.HP = 0
		m.Alive = false
		m.KOReason = "detonate"
		if dug {
			SettleActorsAfterBlast(g, m, hitMap)
		}
		detHits := collectSortedHits(hitMap)
		mx, my := m.X, m.Y
		if dug || len(detHits) > 0 {
			replay.Projectiles = append(replay.Projectiles, ProjectileReplay{
				Index:     0,
				DelayMs:   0,
				BallStyle: BallStyleBossCannon,
				Points:    []TrajectoryPoint{{X: float64(mx), Y: float64(my), T: 0}},
				Impact: ProjectileImpact{
					X:            float64(mx),
					Y:            float64(my),
					HitType:      "bombling",
					CraterRadius: 38,
					Dug:          dug,
					Hits:         detHits,
				},
			})
		}
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:              "bombling_explode",
			Label:             fmt.Sprintf("Bom Cảm Tử phát nổ (-%d HP)!", detDmg),
			X:                 intPtr(mx),
			Y:                 intPtr(my),
			Radius:            intPtr(135),
			Damage:            intPtr(detDmg),
			Intensity:         "heavy",
			SfxCue:            "meteor_crash",
			TargetIDs:         collectTargetIDs(detHits),
			Reason:            "bombling_explode",
			MechanicSummaryVi: fmt.Sprintf("Bom Cảm Tử tiếp cận và tự phát nổ gây -%d HP (phá hố 38px)!", detDmg),
			TargetHits:        detHits,
		})
		g.pushEvent("boss", m.ID,
			fmt.Sprintf("Bom Cảm Tử phát nổ (-%d HP)!", detDmg),
			fmt.Sprintf("Bombling detonated (-%d HP)!", detDmg))
		g.LastShotReplay = replay
		m.Delay += minionTurnDelay
		return
	}

	if dist <= 95 {
		dmg := m.BaseDamage
		hr := applyDirectBossDamageHit(g, m, target, dmg, "minion_melee", fmt.Sprintf("Cận Chiến %s", m.DisplayName))
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:              "minion_melee",
			Label:             fmt.Sprintf("%s cận chiến %s (-%d HP)!", m.DisplayName, target.DisplayName, hr.Damage),
			X:                 intPtr(target.X),
			Y:                 intPtr(target.Y),
			Damage:            intPtr(hr.Damage),
			Intensity:         "normal",
			SfxCue:            "boss_quake_heavy",
			TargetIDs:         []string{target.ID},
			Reason:            "minion_melee",
			MechanicSummaryVi: fmt.Sprintf("%s áp sát tấn công %s gây -%d HP!", m.DisplayName, target.DisplayName, hr.Damage),
			TargetHits:        []HitResult{hr},
		})
		g.pushEvent("boss", m.ID,
			fmt.Sprintf("%s tấn công cận chiến %s (-%d HP)!", m.DisplayName, target.DisplayName, hr.Damage),
			fmt.Sprintf("%s melee attacked %s (-%d HP)!", m.DisplayName, target.DisplayName, hr.Damage))
		g.LastShotReplay = replay
		m.Delay += minionTurnDelay
		return
	}

	if m.MinionKind != "bombling" {
		projs, ang, pwr := fireBossProjectiles(g, minionIdx, targetIdx, 1, BallStyleNormal, 18, 44, 0.78, false, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		g.LastShotReplay = replay
	} else {
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:  "bombling_march",
			Label: fmt.Sprintf("%s áp sát xạ thủ!", m.DisplayName),
			X:     intPtr(m.X),
			Y:     intPtr(m.Y),
		})
		g.LastShotReplay = replay
	}
	m.Delay += minionTurnDelay
}

func damageCrystalWall(g *GameState, wallID string, dmg int) {
	kept := make([]CrystalWall, 0, len(g.CrystalWalls))
	for _, w := range g.CrystalWalls {
		if w.ID == wallID {
			w.HP -= dmg
			if w.HP > 0 {
				kept = append(kept, w)
			}
			continue
		}
		kept = append(kept, w)
	}
	g.CrystalWalls = kept
}
