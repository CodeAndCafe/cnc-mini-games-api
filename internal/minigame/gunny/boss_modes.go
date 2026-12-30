package gunny

import (
	"fmt"
	"math"
	"strings"
)

// SpawnHazardZone registers a telegraphed world-space danger zone and emits a telegraph BossEvent.
func SpawnHazardZone(g *GameState, z HazardZone, replay *ShotReplay) {
	if g == nil {
		return
	}
	g.HazardSeq++
	if z.ID == "" {
		z.ID = fmt.Sprintf("hz_%d", g.HazardSeq)
	}
	if z.TurnsLeft <= 0 {
		z.TurnsLeft = 1
	}
	if z.Radius <= 0 {
		z.Radius = 72
	}
	g.HazardZones = append(g.HazardZones, z)
	if replay != nil {
		ev := BossEvent{
			Kind:      "telegraph",
			Label:     z.Label,
			X:         intPtr(z.X),
			Y:         intPtr(z.Y),
			Radius:    intPtr(z.Radius),
			Damage:    intPtr(z.Damage),
			Intensity: "heavy",
			SfxCue:    "telegraph_alarm",
		}
		if z.Width > 0 {
			ev.Width = intPtr(z.Width)
		}
		replay.BossEvents = append(replay.BossEvents, ev)
	}
}

// ResolveHazardZonesForOwner ticks and detonates active telegraphed hazard zones belonging to ownerID
// (or environmental mutator hazards when ownerID == "chaos_mutator").
func ResolveHazardZonesForOwner(g *GameState, ownerID string, bossIdx int, replay *ShotReplay) {
	if g == nil || len(g.HazardZones) == 0 {
		return
	}
	var owner *ActorState
	if bossIdx >= 0 && bossIdx < len(g.Actors) {
		owner = &g.Actors[bossIdx]
	}

	remaining := make([]HazardZone, 0, len(g.HazardZones))
	players := livingTeamPlayers(g, 1)

	for _, z := range g.HazardZones {
		if z.OwnerID != ownerID {
			remaining = append(remaining, z)
			continue
		}
		z.TurnsLeft--
		if z.TurnsLeft > 0 {
			remaining = append(remaining, z)
			continue
		}

		// Detonate this hazard zone!
		dmg := z.Damage
		if dmg <= 0 {
			dmg = 420
		}
		tids := make([]string, 0, len(players))
		craterR := 0
		evKind := "meteor_impact"
		sfx := "meteor_crash"
		intensity := "heavy"

		switch z.Kind {
		case "laser_line":
			evKind = "laser_beam"
			sfx = "laser_fire"
			intensity = "ultimate"
			craterR = 26
			for _, pi := range players {
				p := &g.Actors[pi]
				if !p.Alive {
					continue
				}
				if math.Abs(float64(p.Y-z.Y)) <= float64(z.Radius+26) {
					applyDirectBossDamage(g, owner, p, dmg, "laser")
					if owner != nil && owner.BossID == BossSkyDragon && p.Alive {
						p.Status.BurnTurns = 2
						p.Status.BurnDamage = 120
					}
					if owner != nil && owner.BossID == BossFrostEmpress && p.Alive {
						p.Status.FatigueTurns = 1
					}
					tids = append(tids, p.ID)
				}
			}
		case "frost_nova":
			evKind = "shatter"
			sfx = "boss_quake_heavy"
			for _, pi := range players {
				p := &g.Actors[pi]
				if !p.Alive {
					continue
				}
				if math.Hypot(float64(p.X-z.X), float64(p.Y-z.Y)) <= float64(z.Radius+26) {
					applyDirectBossDamage(g, owner, p, dmg, "frost_nova")
					if p.Alive {
						p.Status.FatigueTurns = 2
						p.Status.FrozenTurns = maxInt(p.Status.FrozenTurns, 1)
					}
					tids = append(tids, p.ID)
				}
			}
		case "acid_pool":
			evKind = "flame_sweep"
			sfx = "flame_wave"
			for _, pi := range players {
				p := &g.Actors[pi]
				if !p.Alive {
					continue
				}
				if math.Hypot(float64(p.X-z.X), float64(p.Y-z.Y)) <= float64(z.Radius+24) {
					applyDirectBossDamage(g, owner, p, dmg, "acid")
					if p.Alive {
						p.Status.BurnTurns = 2
						p.Status.BurnDamage = 95
					}
					tids = append(tids, p.ID)
				}
			}
		default: // "meteor" | "lava_pillar"
			craterR = 42
			if g.HasMutator(MutatorFragileEarth) {
				craterR = int(math.Round(float64(craterR) * 1.35))
			}
			for _, pi := range players {
				p := &g.Actors[pi]
				if !p.Alive {
					continue
				}
				if math.Hypot(float64(p.X-z.X), float64(p.Y-z.Y)) <= float64(z.Radius+24) {
					applyDirectBossDamage(g, owner, p, dmg, "meteor")
					if p.Alive && z.Kind == "lava_pillar" {
						p.Status.BurnTurns = 2
						p.Status.BurnDamage = 110
					}
					tids = append(tids, p.ID)
				}
			}
		}

		if craterR > 0 && g.Terrain != nil {
			if g.Terrain.DigCrater(z.X, z.Y, craterR) {
				g.Craters = append(g.Craters, CraterRecord{X: z.X, Y: z.Y, Radius: craterR})
				hitMap := make(map[string]*HitResult)
				SettleActorsAfterBlast(g, owner, hitMap)
			}
		}

		if replay != nil {
			ev := BossEvent{
				Kind:      evKind,
				Label:     fmt.Sprintf("%s kích nổ (-%d HP)!", z.Label, dmg),
				X:         intPtr(z.X),
				Y:         intPtr(z.Y),
				Radius:    intPtr(z.Radius),
				Damage:    intPtr(dmg),
				Intensity: intensity,
				SfxCue:    sfx,
				TargetIDs: tids,
			}
			if owner != nil && z.Kind == "laser_line" {
				ev.X = intPtr(owner.X)
				ev.Y = intPtr(owner.Y - owner.HitboxH/2)
				ev.TargetX = intPtr(z.X)
				ev.TargetY = intPtr(z.Y)
				ev.Width = intPtr(z.Width)
			}
			replay.BossEvents = append(replay.BossEvents, ev)
		}
	}
	g.HazardZones = remaining
}

// CheckBossPhaseTransition evaluates HP thresholds on a living Boss and triggers Phase 2 / Phase 3
// transitions (with shield activation, wind surge, enrage, and VFX/SFX BossEvents) idempotently.
func CheckBossPhaseTransition(g *GameState, bossIdx int, replay *ShotReplay) bool {
	if g == nil || bossIdx < 0 || bossIdx >= len(g.Actors) {
		return false
	}
	boss := &g.Actors[bossIdx]
	if !boss.Alive || boss.Kind != ActorKindBoss || boss.MaxHP <= 0 || len(boss.BossPhaseThresholds) == 0 {
		return false
	}
	hpPct := (boss.HP * 100) / boss.MaxHP
	crossed := 0
	for _, th := range boss.BossPhaseThresholds {
		if hpPct <= th {
			crossed++
		}
	}
	targetPhase := 1 + crossed
	if boss.BossMaxPhases > 0 && targetPhase > boss.BossMaxPhases {
		targetPhase = boss.BossMaxPhases
	}
	if boss.BossPhase < 1 {
		boss.BossPhase = 1
	}
	if targetPhase <= boss.BossPhase {
		return false
	}

	transitioned := false
	for boss.BossPhase < targetPhase {
		boss.BossPhase++
		transitioned = true
		ph := boss.BossPhase
		bx, by := boss.X, boss.Y

		switch ph {
		case 2:
			if boss.BossShieldMaxHP > 0 {
				boss.BossShieldHP = boss.BossShieldMaxHP
			}
			// Shift wind dramatically on Phase 2 awakening.
			ms := GetMapSpec(g.MapID)
			if g.WindTenths >= 0 {
				g.WindTenths = ms.WindMinTenths
			} else {
				g.WindTenths = ms.WindMaxTenths
			}
			g.BossBanner = fmt.Sprintf("GIAI ĐOẠN 2: %s BỘC PHÁ SỨC MẠNH!", strings.ToUpper(boss.DisplayName))
			if replay != nil {
				replay.BossEvents = append(replay.BossEvents, BossEvent{
					Kind:      "phase_transition",
					Label:     g.BossBanner,
					X:         intPtr(bx),
					Y:         intPtr(by),
					Phase:     intPtr(2),
					Intensity: "ultimate",
					SfxCue:    "boss_roar",
				})
				if boss.BossShieldHP > 0 {
					replay.BossEvents = append(replay.BossEvents, BossEvent{
						Kind:      "magma_shield",
						Label:     fmt.Sprintf("%s kích hoạt Khiên Năng Lượng (%d HP)!", boss.DisplayName, boss.BossShieldHP),
						X:         intPtr(bx),
						Y:         intPtr(by),
						Damage:    intPtr(boss.BossShieldHP),
						Radius:    intPtr(92),
						Intensity: "heavy",
						SfxCue:    "shield_up",
					})
				}
			}
			g.pushEvent("boss", boss.ID, g.BossBanner, fmt.Sprintf("%s entered Phase 2!", boss.DisplayName))

		case 3:
			boss.BossEnraged = true
			if boss.BossShieldMaxHP > 0 {
				enrageShield := boss.BossShieldMaxHP * 60 / 100
				if enrageShield > boss.BossShieldHP {
					boss.BossShieldHP = enrageShield
				}
			}
			g.BossBanner = fmt.Sprintf("GIAI ĐOẠN 3: %s CUỒNG NỘ HỦY DIỆT!", strings.ToUpper(boss.DisplayName))
			if replay != nil {
				replay.BossEvents = append(replay.BossEvents, BossEvent{
					Kind:      "phase_transition",
					Label:     g.BossBanner,
					X:         intPtr(bx),
					Y:         intPtr(by),
					Phase:     intPtr(3),
					Intensity: "ultimate",
					SfxCue:    "boss_roar",
				})
			}
			g.pushEvent("boss", boss.ID, g.BossBanner, fmt.Sprintf("%s entered Phase 3 ENRAGE!", boss.DisplayName))
		}
	}
	return transitioned
}

// HandleBossRushWaveAdvance spawns the next Boss wave in Boss Rush mode when a wave Boss is defeated.
// Returns true if a new wave spawned (match continues), or false if the final wave was cleared.
func HandleBossRushWaveAdvance(g *GameState) bool {
	if g == nil || g.Mode != ModeBossRaid || g.PvEMode != PvEModeBossRush {
		return false
	}
	seq := BossRushSequence(g.BossRushCount)
	if g.BossWaveTotal <= 0 {
		g.BossWaveTotal = len(seq)
	}
	if g.BossWaveIndex <= 0 {
		g.BossWaveIndex = 1
	}
	if g.BossWaveIndex >= len(seq) {
		return false
	}

	// Clear old minions, walls, and hazard zones before next wave.
	for i := range g.Actors {
		if g.Actors[i].Kind == ActorKindMinion {
			g.Actors[i].Alive = false
			g.Actors[i].HP = 0
		}
	}
	g.CrystalWalls = []CrystalWall{}
	g.HazardZones = []HazardZone{}

	// Inter-wave recovery: +40% MaxHP heal & +1 utility charge on Heal/Frost/NoHole!
	for i := range g.Actors {
		a := &g.Actors[i]
		if a.Alive && a.Team == 1 && a.Kind == ActorKindPlayer {
			heal := a.MaxHP * 40 / 100
			a.HP = minInt(a.MaxHP, a.HP+heal)
			a.Status.BurnTurns = 0
			a.Status.SealedTurns = 0
			a.Status.FatigueTurns = 0
			for _, itemID := range []ItemID{ItemHeal, ItemFrost, ItemNoHole} {
				a.ItemCharges[itemID] = a.ItemCharges[itemID] + 1
			}
		}
	}

	g.BossWaveIndex++
	nextBossID := seq[g.BossWaveIndex-1]
	g.BossID = nextBossID
	nextBoss := SpawnBossActor(g, nextBossID, len(g.Actors))
	g.Actors = append(g.Actors, nextBoss)

	banner := fmt.Sprintf("ĐỢT BOSS %d/%d: %s XUẤT HIỆN! (+40%% HP & +1 Đạo Cụ)", g.BossWaveIndex, g.BossWaveTotal, nextBoss.DisplayName)
	g.BossBanner = banner
	if g.LastShotReplay != nil {
		g.LastShotReplay.BossEvents = append(g.LastShotReplay.BossEvents, BossEvent{
			Kind:      "boss_wave_spawn",
			Label:     banner,
			X:         intPtr(nextBoss.X),
			Y:         intPtr(nextBoss.Y),
			Phase:     intPtr(g.BossWaveIndex),
			Intensity: "ultimate",
			SfxCue:    "wave_horn",
		})
	}
	g.pushEvent("boss", nextBoss.ID, banner,
		fmt.Sprintf("Boss Rush Wave %d/%d: %s appeared!", g.BossWaveIndex, g.BossWaveTotal, nextBoss.DisplayName))
	return true
}

// TriggerTimedRaidBerserkWipe ends a Timed Raid immediately when squad turns reach RaidTurnLimit.
func TriggerTimedRaidBerserkWipe(g *GameState) {
	if g == nil || g.Phase == PhaseGameOver {
		return
	}
	var boss *ActorState
	for i := range g.Actors {
		if g.Actors[i].Alive && g.Actors[i].Kind == ActorKindBoss {
			boss = &g.Actors[i]
			break
		}
	}
	tids := make([]string, 0, 4)
	for i := range g.Actors {
		a := &g.Actors[i]
		if a.Alive && a.Team == 1 && a.Kind == ActorKindPlayer {
			applyDirectBossDamage(g, boss, a, a.MaxHP*2, "wipe")
			tids = append(tids, a.ID)
		}
	}
	banner := "HẾT LƯỢT THẦN TỐC! Boss cuồng nộ quét sạch đội hình!"
	g.BossBanner = banner
	bx, by := 800, 450
	if boss != nil {
		bx, by = boss.X, boss.Y
	}
	g.ReplaySeq++
	wipeDmg := 9999
	g.LastShotReplay = &ShotReplay{
		Seq:         g.ReplaySeq,
		ShooterID:   "timed_raid",
		ShooterName: "Hết Giờ Thần Tốc",
		WeaponID:    WeaponPhao,
		UsedItems:   []ItemID{},
		WindBefore:  float64(g.WindTenths) / 10.0,
		Projectiles: []ProjectileReplay{},
		BossEvents: []BossEvent{{
			Kind:      "rage_wipe",
			Label:     banner,
			X:         intPtr(bx),
			Y:         intPtr(by),
			Damage:    intPtr(wipeDmg),
			Intensity: "ultimate",
			SfxCue:    "calamity_boom",
			TargetIDs: tids,
		}},
	}
	g.pushEvent("boss", "", banner, "Timed Raid expired! Boss Berserk Wipe!")
	g.finishMatch(2, "timed_raid_expired")
}

// AdvanceChaosMutators rotates 2 active mutators every 3 rounds and triggers periodic meteor hazards.
func AdvanceChaosMutators(g *GameState) {
	if g == nil || g.Mode != ModeBossRaid || g.PvEMode != PvEModeChaosMutator {
		return
	}
	living := 0
	for i := range g.Actors {
		if g.Actors[i].Alive {
			living++
		}
	}
	if living < 1 {
		living = 1
	}
	round := ((g.TurnNumber - 1) / living) + 1
	if round < 1 {
		round = 1
	}

	// Resolve environmental meteor_shower hazards when a new round starts.
	if round > g.LastMeteorRound {
		ResolveHazardZonesForOwner(g, "chaos_mutator", -1, g.LastShotReplay)
	}

	// Rotate 2 mutators every 3 rounds (round 1, 4, 7, ...).
	if g.LastMutatorRound == 0 || round-g.LastMutatorRound >= 3 {
		g.LastMutatorRound = round
		g.ActiveMutators = PickChaosMutators(g.RNG)
		labels := make([]string, len(g.ActiveMutators))
		for i, m := range g.ActiveMutators {
			labels[i] = MutatorLabelVi(m)
		}
		msg := fmt.Sprintf("HỖN LOẠN VÒNG %d: %s + %s!", round, labels[0], labels[1])
		g.BossBanner = msg
		if g.LastShotReplay != nil {
			g.LastShotReplay.BossEvents = append(g.LastShotReplay.BossEvents, BossEvent{
				Kind:      "mutator_trigger",
				Label:     msg,
				X:         intPtr(800),
				Y:         intPtr(220),
				Intensity: "heavy",
				SfxCue:    "telegraph_alarm",
			})
		}
		g.pushEvent("boss", "", msg, fmt.Sprintf("Chaos Mutators rotated: %s", strings.Join(g.ActiveMutators, ", ")))
	}

	// Periodic Meteor Shower hazard every 2 rounds while active.
	if g.HasMutator(MutatorMeteorShower) && round > g.LastMeteorRound && round%2 == 0 {
		g.LastMeteorRound = round
		players := livingTeamPlayers(g, 1)
		if len(players) > 0 {
			p := &g.Actors[players[g.RNG.Intn(len(players))]]
			SpawnHazardZone(g, HazardZone{
				Kind:      "meteor",
				X:         p.X,
				Y:         p.Y,
				Radius:    74,
				TurnsLeft: 1,
				Damage:    360,
				OwnerID:   "chaos_mutator",
				Label:     "Mưa Thiên Thạch Hỗn Loạn",
			}, g.LastShotReplay)
		}
	}
}
