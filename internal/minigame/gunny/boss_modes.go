package gunny

import (
	"fmt"
	"math"
	"strings"
)

func bossShieldEventInfo(boss *ActorState) (kind string, nameVi string) {
	if boss != nil {
		switch boss.BossID {
		case BossFrostEmpress:
			return "cryo_shield", "Khiên Băng Giá"
		case BossSkyDragon:
			return "dragon_shield", "Giáp Vảy Rồng"
		case BossMathias:
			return "magma_shield", "Khiên Dung Nham"
		}
	}
	return "magma_shield", "Khiên Năng Lượng"
}

func hazardTelegraphSummaryVi(z HazardZone) string {
	switch z.Kind {
	case "laser_line":
		return fmt.Sprintf("Cảnh báo %s (-%d HP): Di chuyển ra khỏi hành lang tia trước lượt Boss sau!", z.Label, z.Damage)
	case "frost_nova":
		return fmt.Sprintf("Cảnh báo %s (-%d HP + Đóng Băng 1T + Giảm Thể Lực 1T): Rời khỏi vòng nguy hiểm ngay!", z.Label, z.Damage)
	case "acid_pool":
		return fmt.Sprintf("Cảnh báo %s (-%d HP + Thiêu Đốt): Di chuyển khỏi vùng axit trước lượt sau!", z.Label, z.Damage)
	default:
		return fmt.Sprintf("Cảnh báo %s (-%d HP + phá hố): Né khỏi vòng đỏ trước lượt Boss sau!", z.Label, z.Damage)
	}
}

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
			Kind:              "telegraph",
			Label:             z.Label,
			X:                 intPtr(z.X),
			Y:                 intPtr(z.Y),
			Radius:            intPtr(z.Radius),
			Damage:            intPtr(z.Damage),
			Intensity:         "heavy",
			SfxCue:            "telegraph_alarm",
			HazardKind:        z.Kind,
			Reason:            "telegraph_" + z.Kind,
			MechanicSummaryVi: hazardTelegraphSummaryVi(z),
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
		hitMap := make(map[string]*HitResult, len(players))
		craterR := 0
		evKind := "meteor_impact"
		sfx := "meteor_crash"
		intensity := "heavy"
		summaryVi := fmt.Sprintf("%s rơi trúng vùng nguy hiểm gây -%d HP!", z.Label, dmg)

		switch z.Kind {
		case "laser_line":
			evKind = "laser_beam"
			sfx = "laser_fire"
			intensity = "ultimate"
			craterR = 26
			summaryVi = fmt.Sprintf("%s quét ngang hành lang gây -%d HP!", z.Label, dmg)
			if owner != nil && owner.BossID == BossSkyDragon {
				summaryVi = fmt.Sprintf("%s quét ngang gây -%d HP + Thiêu Đốt 95 HP/lượt (2T)!", z.Label, dmg)
			} else if owner != nil && owner.BossID == BossFrostEmpress {
				summaryVi = fmt.Sprintf("%s xuyên thấu gây -%d HP + Giảm Thể Lực (1T)!", z.Label, dmg)
			}
			for _, pi := range players {
				p := &g.Actors[pi]
				if !p.Alive {
					continue
				}
				if math.Abs(float64(p.Y-z.Y)) <= float64(z.Radius+26) {
					hr := applyDirectBossDamageHit(g, owner, p, dmg, "laser_line", z.Label)
					if owner != nil && owner.BossID == BossSkyDragon && p.Alive && !hr.Thawed {
						p.Status.BurnTurns = 2
						p.Status.BurnDamage = 95
						hr.Burned = true
					}
					if owner != nil && owner.BossID == BossFrostEmpress && p.Alive {
						p.Status.FatigueTurns = 1
					}
					cp := hr
					hitMap[hr.TargetID] = &cp
				}
			}
		case "frost_nova":
			evKind = "frost_nova"
			sfx = "boss_quake_heavy"
			summaryVi = fmt.Sprintf("%s phát nổ gây -%d HP + Đóng Băng 1T + Giảm Thể Lực 1T!", z.Label, dmg)
			for _, pi := range players {
				p := &g.Actors[pi]
				if !p.Alive {
					continue
				}
				if math.Hypot(float64(p.X-z.X), float64(p.Y-z.Y)) <= float64(z.Radius+26) {
					hr := applyDirectBossDamageHit(g, owner, p, dmg, "frost_nova", z.Label)
					if p.Alive {
						p.Status.FatigueTurns = 1
						if !hr.Thawed {
							p.Status.FrozenTurns = maxInt(p.Status.FrozenTurns, 1)
							hr.Froze = true
						}
					}
					cp := hr
					hitMap[hr.TargetID] = &cp
				}
			}
		case "acid_pool":
			evKind = "flame_sweep"
			sfx = "flame_wave"
			summaryVi = fmt.Sprintf("%s ăn mòn gây -%d HP + Thiêu Đốt 95 HP/lượt (2T)!", z.Label, dmg)
			for _, pi := range players {
				p := &g.Actors[pi]
				if !p.Alive {
					continue
				}
				if math.Hypot(float64(p.X-z.X), float64(p.Y-z.Y)) <= float64(z.Radius+24) {
					hr := applyDirectBossDamageHit(g, owner, p, dmg, "acid_pool", z.Label)
					if p.Alive && !hr.Thawed {
						p.Status.BurnTurns = 2
						p.Status.BurnDamage = 95
						hr.Burned = true
					}
					cp := hr
					hitMap[hr.TargetID] = &cp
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
					hr := applyDirectBossDamageHit(g, owner, p, dmg, z.Kind, z.Label)
					if p.Alive && z.Kind == "lava_pillar" && !hr.Thawed {
						p.Status.BurnTurns = 2
						p.Status.BurnDamage = 95
						hr.Burned = true
					}
					cp := hr
					hitMap[hr.TargetID] = &cp
				}
			}
		}

		if craterR > 0 && g.Terrain != nil {
			if g.Terrain.DigCrater(z.X, z.Y, craterR) {
				g.Craters = append(g.Craters, CraterRecord{X: z.X, Y: z.Y, Radius: craterR})
				SettleActorsAfterBlast(g, owner, hitMap)
			}
		}

		targetHits := collectSortedHits(hitMap)
		if len(targetHits) > 0 {
			g.pushEvent("boss", ownerID,
				fmt.Sprintf("%s kích nổ trúng %d mục tiêu (-%d HP)!", z.Label, len(targetHits), dmg),
				fmt.Sprintf("%s detonated hitting %d target(s) (-%d HP)!", z.Label, len(targetHits), dmg))
		}

		if replay != nil {
			ev := BossEvent{
				Kind:              evKind,
				Label:             fmt.Sprintf("%s kích nổ (-%d HP)!", z.Label, dmg),
				X:                 intPtr(z.X),
				Y:                 intPtr(z.Y),
				Radius:            intPtr(z.Radius),
				Damage:            intPtr(dmg),
				Intensity:         intensity,
				SfxCue:            sfx,
				TargetIDs:         collectTargetIDs(targetHits),
				HazardKind:        z.Kind,
				Reason:            z.Kind,
				MechanicSummaryVi: summaryVi,
				TargetHits:        targetHits,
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
			shieldKind, shieldName := bossShieldEventInfo(boss)
			if replay != nil {
				replay.BossEvents = append(replay.BossEvents, BossEvent{
					Kind:              "phase_transition",
					Label:             g.BossBanner,
					X:                 intPtr(bx),
					Y:                 intPtr(by),
					Phase:             intPtr(2),
					Intensity:         "ultimate",
					SfxCue:            "boss_roar",
					Reason:            "phase_transition",
					MechanicSummaryVi: fmt.Sprintf("%s bước sang Giai Đoạn 2: Đảo gió mạnh và mở khóa chiêu nâng cao!", boss.DisplayName),
				})
				if boss.BossShieldHP > 0 {
					replay.BossEvents = append(replay.BossEvents, BossEvent{
						Kind:              shieldKind,
						Label:             fmt.Sprintf("%s kích hoạt %s (%d HP)!", boss.DisplayName, shieldName, boss.BossShieldHP),
						X:                 intPtr(bx),
						Y:                 intPtr(by),
						Damage:            intPtr(boss.BossShieldHP),
						Radius:            intPtr(92),
						Intensity:         "heavy",
						SfxCue:            "shield_up",
						Reason:            shieldKind,
						MechanicSummaryVi: fmt.Sprintf("%s hấp thụ %d sát thương trước khi %s mất HP!", shieldName, boss.BossShieldHP, boss.DisplayName),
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
			shieldKind, shieldName := bossShieldEventInfo(boss)
			if replay != nil {
				replay.BossEvents = append(replay.BossEvents, BossEvent{
					Kind:              "phase_transition",
					Label:             g.BossBanner,
					X:                 intPtr(bx),
					Y:                 intPtr(by),
					Phase:             intPtr(3),
					Intensity:         "ultimate",
					SfxCue:            "boss_roar",
					Reason:            "phase_transition",
					MechanicSummaryVi: fmt.Sprintf("%s Cuồng Nộ (+20%% sát thương, ra đòn nhanh hơn và tụ lực dày hơn)!", boss.DisplayName),
				})
				if boss.BossShieldHP > 0 {
					replay.BossEvents = append(replay.BossEvents, BossEvent{
						Kind:              shieldKind,
						Label:             fmt.Sprintf("%s tái tạo %s (%d HP)!", boss.DisplayName, shieldName, boss.BossShieldHP),
						X:                 intPtr(bx),
						Y:                 intPtr(by),
						Damage:            intPtr(boss.BossShieldHP),
						Radius:            intPtr(96),
						Intensity:         "heavy",
						SfxCue:            "shield_up",
						Reason:            shieldKind,
						MechanicSummaryVi: fmt.Sprintf("%s tái tạo (%d HP hấp thụ sát thương) khi bước vào Cuồng Nộ!", shieldName, boss.BossShieldHP),
					})
				}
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
	hitMap := make(map[string]*HitResult, 4)
	for i := range g.Actors {
		a := &g.Actors[i]
		if a.Alive && a.Team == 1 && a.Kind == ActorKindPlayer {
			hr := applyDirectBossDamageHit(g, boss, a, a.MaxHP*2, "wipe", "Hết Giờ Thần Tốc")
			cp := hr
			hitMap[hr.TargetID] = &cp
		}
	}
	targetHits := collectSortedHits(hitMap)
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
			Kind:              "rage_wipe",
			Label:             banner,
			X:                 intPtr(bx),
			Y:                 intPtr(by),
			Damage:            intPtr(wipeDmg),
			Intensity:         "ultimate",
			SfxCue:            "calamity_boom",
			TargetIDs:         collectTargetIDs(targetHits),
			Reason:            "timed_raid_expired",
			MechanicSummaryVi: "Hết giới hạn lượt Thần Tốc nên Boss kích hoạt đòn quét sạch toàn đội!",
			TargetHits:        targetHits,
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
	meteorAwaits := chaosMeteorAwaitsPlayers(g)
	if round > g.LastMeteorRound && !meteorAwaits {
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
	if g.HasMutator(MutatorMeteorShower) && !meteorAwaits && round > g.LastMeteorRound && round%2 == 0 {
		g.LastMeteorRound = round
		players := livingTeamPlayers(g, 1)
		if len(players) > 0 {
			g.MeteorAwaiting = make(map[string]bool, len(players))
			for _, pi := range players {
				g.MeteorAwaiting[g.Actors[pi].ID] = true
			}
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
