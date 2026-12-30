package gunny

import (
	"fmt"
	"math"
)

func pickTelegraphTargets(g *GameState, players []int, count int) []int {
	if len(players) == 0 || count <= 0 {
		return nil
	}
	if count >= len(players) {
		out := make([]int, len(players))
		copy(out, players)
		return out
	}
	pool := make([]int, len(players))
	copy(pool, players)
	out := make([]int, 0, count)
	for i := 0; i < count && len(pool) > 0; i++ {
		pick := g.RNG.Intn(len(pool))
		out = append(out, pool[pick])
		pool = append(pool[:pick], pool[pick+1:]...)
	}
	return out
}

func spawnPlayerHazardTelegraphs(
	g *GameState,
	boss *ActorState,
	players []int,
	kind string,
	label string,
	count int,
	radius int,
	baseDmg int,
	replay *ShotReplay,
) {
	if g.PvEMode == PvEModeNightmare {
		count++
	}
	if count > len(players) {
		count = len(players)
	}
	targets := pickTelegraphTargets(g, players, count)
	dmg := scaleBossSkillDamage(g, boss, baseDmg)
	for _, pi := range targets {
		p := &g.Actors[pi]
		SpawnHazardZone(g, HazardZone{
			Kind:      kind,
			X:         p.X,
			Y:         p.Y,
			Radius:    radius,
			TurnsLeft: 1,
			Damage:    dmg,
			OwnerID:   boss.ID,
			Label:     label,
		}, replay)
	}
}

func runAntQueenCycle(g *GameState, bossIdx int, spec BossSpec, players []int, replay *ShotReplay) {
	boss := &g.Actors[bossIdx]
	phase := boss.BossPhaseTurn % 3
	maxMinions := PartyMinionCap(g.SquadSize)

	switch phase {
	case 0:
		xs := []int{950, 1070}
		if g.SquadSize >= 3 || boss.BossPhase >= 2 {
			xs = []int{900, 1010, 1110}
		}
		ids := spawnMinions(g, spec, xs, maxMinions)
		boss = &g.Actors[bossIdx]
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:      "summon",
			Label:     fmt.Sprintf("Kiến Chúa triệu hồi %d Kiến Thợ!", len(ids)),
			X:         intPtr(1010),
			Y:         intPtr(boss.Y),
			Intensity: "normal",
			SfxCue:    "boss_roar",
			TargetIDs: ids,
		})
		if boss.BossPhase >= 2 {
			spawnPlayerHazardTelegraphs(g, boss, players, "acid_pool", "Hố Axit Kiến Chúa", 1, 74, 340, replay)
		}
		g.pushEvent("boss", boss.ID, "Kiến Chúa triệu hồi đàn Kiến Thợ!", "Ant Queen summoned Worker Ants!")
	case 1:
		shots := 2
		if boss.BossPhase >= 2 {
			shots = 3
		}
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, shots, BallStyleAcid, 30, 62, 0.85, true, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		g.pushEvent("boss", boss.ID, "Kiến Chúa phóng loạt Độc Axit góc cao!", "Ant Queen fired High-Arc Acid Volley!")
	case 2:
		healAmt := 280
		if boss.BossPhase >= 2 {
			healAmt = 360
		}
		boss.HP = minInt(boss.MaxHP, boss.HP+healAmt)
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:      "heal",
			Label:     fmt.Sprintf("Kiến Chúa hấp thụ Sương Mật (+%d HP)!", healAmt),
			X:         intPtr(boss.X),
			Y:         intPtr(boss.Y),
			Damage:    intPtr(healAmt),
			Intensity: "normal",
			SfxCue:    "shield_up",
		})
		g.pushEvent("boss", boss.ID, fmt.Sprintf("Kiến Chúa hồi +%d HP bằng Sương Mật!", healAmt), "Ant Queen healed with Healing Dew!")
	}
}

func runGuluKingCycle(g *GameState, bossIdx int, spec BossSpec, players []int, replay *ShotReplay) {
	boss := &g.Actors[bossIdx]
	phase := boss.BossPhaseTurn % 4
	maxMinions := PartyMinionCap(g.SquadSize)

	switch phase {
	case 0:
		g.CrystalWalls = []CrystalWall{}
		quakeDmg := scaleBossSkillDamage(g, boss, 180)
		hitMap := make(map[string]*HitResult, len(players))
		for _, pi := range players {
			hr := applyDirectBossDamageHit(g, boss, &g.Actors[pi], quakeDmg, "quake", "Địa Chấn Hoàng Gia")
			cp := hr
			hitMap[hr.TargetID] = &cp
		}
		targetHits := collectSortedHits(hitMap)
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:              "quake",
			Label:             fmt.Sprintf("Vua Gà Gulu giáng Địa Chấn Hoàng Gia (-%d HP)!", quakeDmg),
			X:                 intPtr(boss.X),
			Y:                 intPtr(boss.Y),
			Damage:            intPtr(quakeDmg),
			Intensity:         "heavy",
			SfxCue:            "boss_quake_heavy",
			TargetIDs:         collectTargetIDs(targetHits),
			Reason:            "quake",
			MechanicSummaryVi: fmt.Sprintf("Vua Gà Gulu giáng Địa Chấn toàn bản đồ (-%d HP cho toàn đội)!", quakeDmg),
			TargetHits:        targetHits,
		})
		if boss.BossPhase >= 2 {
			spawnPlayerHazardTelegraphs(g, boss, players, "frost_nova", "Vùng Đóng Băng Hoàng Gia", 1, 76, 360, replay)
		}
		g.pushEvent("boss", boss.ID, "Vua Gà Gulu giáng Địa Chấn Hoàng Gia!", "Gulu King triggered Royal Quake!")

	case 1:
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 1, BallStyleFrost, 0, 76, 0.0, false, true)
		replay.Projectiles = projs
		replay.IsFrost = true
		replay.Angle = ang
		replay.Power = pwr

		wallX := boss.X - 96
		wallY, ok := g.Terrain.FindSurfaceNear(wallX, boss.Y)
		if !ok {
			wallY = boss.Y
		}
		wallHP := int(math.Round(450 * PartyShieldMult(g.SquadSize)))
		g.CrystalWalls = []CrystalWall{{
			ID:     fmt.Sprintf("cwall_%d", g.TurnNumber),
			X:      wallX,
			Y:      wallY,
			Width:  36,
			Height: 220,
			HP:     wallHP,
			MaxHP:  wallHP,
		}}
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:      "crystal_wall",
			Label:     "Vua Gà Gulu dựng Tường Băng Pha Lê chắn đạn!",
			X:         intPtr(wallX),
			Y:         intPtr(wallY),
			Intensity: "normal",
			SfxCue:    "shield_up",
		})
		g.BossBanner = "Cảnh báo: Phá băng cho đồng đội ngay trước đòn Phá Băng lượt sau!"
		if softenFreezeWithoutRescuer(g, players) {
			g.BossBanner = "Không còn đồng đội phá băng: Đóng Băng chỉ kéo dài 1 lượt!"
		}
		g.pushEvent("boss", boss.ID, "Vua Gà Gulu bắn Đạn Băng và dựng Tường Pha Lê!", "Gulu King fired Frost Bomb and raised Crystal Wall!")

	case 2:
		hitMap := make(map[string]*HitResult)
		shatterDmg := scaleBossSkillDamage(g, boss, 960)
		for _, pi := range players {
			p := &g.Actors[pi]
			if p.Status.FrozenTurns > 0 {
				p.Status.FrozenTurns = 0
				hr := applyDirectBossDamageHit(g, boss, p, shatterDmg, "shatter", "Phá Băng Hoàng Gia")
				cp := hr
				hitMap[hr.TargetID] = &cp
			}
		}
		targetHits := collectSortedHits(hitMap)
		if len(targetHits) > 0 {
			replay.BossEvents = append(replay.BossEvents, BossEvent{
				Kind:              "shatter",
				Label:             fmt.Sprintf("Vua Gà Gulu PHÁ BĂNG 3x (-%d HP)!", shatterDmg),
				X:                 intPtr(boss.X),
				Y:                 intPtr(boss.Y),
				Damage:            intPtr(shatterDmg),
				Intensity:         "ultimate",
				SfxCue:            "calamity_boom",
				TargetIDs:         collectTargetIDs(targetHits),
				Reason:            "shatter",
				MechanicSummaryVi: fmt.Sprintf("Mục tiêu chưa được giải băng chịu đòn Phá Băng 3x (-%d HP)!", shatterDmg),
				TargetHits:        targetHits,
			})
			g.pushEvent("boss", boss.ID, "Vua Gà Gulu tung đòn PHÁ BĂNG cực mạnh!", "Gulu King unleashed 3x Ice Shatter!")
		} else {
			ids := spawnMinions(g, spec, []int{940, 1040}, maxMinions)
			boss = &g.Actors[bossIdx]
			replay.BossEvents = append(replay.BossEvents, BossEvent{
				Kind:      "summon",
				Label:     fmt.Sprintf("Phá Băng thất bại! Vua Gà triệu hồi %d Lính Gà Gulu!", len(ids)),
				X:         intPtr(boss.X),
				Y:         intPtr(boss.Y),
				Intensity: "normal",
				SfxCue:    "boss_roar",
				TargetIDs: ids,
			})
			g.pushEvent("boss", boss.ID, "Không có mục tiêu bị đóng băng! Vua Gà gọi Lính Gà!", "Shatter dodged! Gulu King summoned Gulu Guards!")
		}

	case 3:
		shots := 2
		if boss.BossPhase >= 2 {
			shots = 3
		}
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, shots, BallStyleBossCannon, 34, 62, 0.90, false, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		healAmt := 380
		boss.HP = minInt(boss.MaxHP, boss.HP+healAmt)
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:      "heal",
			Label:     fmt.Sprintf("Vua Gà Gulu khai hỏa Hoàng Gia Pháo và hồi +%d HP!", healAmt),
			X:         intPtr(boss.X),
			Y:         intPtr(boss.Y),
			Damage:    intPtr(healAmt),
			Intensity: "heavy",
			SfxCue:    "shield_up",
		})
		g.pushEvent("boss", boss.ID, "Vua Gà Gulu bắn Hoàng Gia Pháo và hồi +380 HP!", "Gulu King fired Royal Cannon and healed +380 HP!")
	}
}

func runMathiasRageCheck(g *GameState, boss *ActorState, players []int, wipeBaseDmg int, replay *ShotReplay) {
	thresh := boss.BossRageThreshold
	if thresh <= 0 {
		thresh = 650
	}
	if boss.BossRageState == "interrupted" || boss.BossRageDamageTaken >= thresh {
		stunRecoil := 450
		boss.BossRageState = "idle"
		boss.BossRageDamageTaken = 0
		boss.Status.StunnedTurns = 0
		boss.Status.VulnerableTurns = 1
		boss.HP -= stunRecoil
		if boss.HP <= 0 {
			boss.HP = 0
			boss.Alive = false
			boss.KOReason = "damage"
			g.ElimCounter++
			boss.EliminationOrder = g.ElimCounter
		}
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:              "rage_interrupt",
			Label:             fmt.Sprintf("NGẮT CHIÊU THÀNH CÔNG! %s bị choáng (-%d HP, +25%% sát thương nhận lượt sau)!", boss.DisplayName, stunRecoil),
			X:                 intPtr(boss.X),
			Y:                 intPtr(boss.Y),
			Damage:            intPtr(stunRecoil),
			Intensity:         "heavy",
			SfxCue:            "rage_break",
			Reason:            "rage_interrupt",
			MechanicSummaryVi: fmt.Sprintf("Đạt đủ ngưỡng phá nộ! %s bị phản sát thương -%d HP và Yếu Thế (+25%% ST nhận) 1 lượt.", boss.DisplayName, stunRecoil),
		})
		g.pushEvent("boss", boss.ID, fmt.Sprintf("Ngắt chiêu thành công! %s bị choáng nặng (-%d HP)!", boss.DisplayName, stunRecoil), "Boss rage interrupted!")
		return
	}

	wipeDmg := scaleBossSkillDamage(g, boss, wipeBaseDmg)
	rageTaken := boss.BossRageDamageTaken
	boss.BossRageState = "idle"
	boss.BossRageDamageTaken = 0
	hitMap := make(map[string]*HitResult, len(players))
	dugAny := false
	for _, pi := range players {
		p := &g.Actors[pi]
		hr := applyDirectBossDamageHit(g, boss, p, wipeDmg, "wipe", "Đại Hủy Diệt")
		cp := hr
		hitMap[hr.TargetID] = &cp
		if g.Terrain != nil && g.Terrain.DigCrater(p.X, p.Y, 44) {
			g.Craters = append(g.Craters, CraterRecord{X: p.X, Y: p.Y, Radius: 44})
			dugAny = true
		}
	}
	if dugAny {
		SettleActorsAfterBlast(g, boss, hitMap)
	}
	targetHits := collectSortedHits(hitMap)
	replay.BossEvents = append(replay.BossEvents, BossEvent{
		Kind:              "rage_wipe",
		Label:             fmt.Sprintf("ĐẠI HỦY DIỆT %s! Toàn bản đồ chịu -%d HP!", boss.DisplayName, wipeDmg),
		X:                 intPtr(boss.X),
		Y:                 intPtr(boss.Y),
		Radius:            intPtr(420),
		Damage:            intPtr(wipeDmg),
		Intensity:         "ultimate",
		SfxCue:            "calamity_boom",
		TargetIDs:         collectTargetIDs(targetHits),
		Reason:            "rage_wipe",
		MechanicSummaryVi: fmt.Sprintf("Không ngắt kịp tụ lực (%d/%d)! %s phóng Đại Hủy Diệt gây -%d HP toàn đội.", rageTaken, thresh, boss.DisplayName, wipeDmg),
		TargetHits:        targetHits,
	})
	g.pushEvent("boss", boss.ID, fmt.Sprintf("%s kích nổ Đại Hủy Diệt (-%d HP)!", boss.DisplayName, wipeDmg), "Boss unleashed Calamity Wipe!")
}

// runMathiasCycle executes the balanced 3-phase Stage 3 Vua Bom Mathias script.
func runMathiasCycle(g *GameState, bossIdx int, spec BossSpec, players []int, replay *ShotReplay) {
	boss := &g.Actors[bossIdx]
	maxMinions := PartyMinionCap(g.SquadSize)

	// If currently charging Calamity Crown, always resolve Wipe vs Interrupt immediately!
	if boss.BossRageState == "charging" || boss.BossRageState == "interrupted" {
		runMathiasRageCheck(g, boss, players, 1050, replay)
		return
	}

	// Phase 3 (<=30% HP Enrage): Double-Action turns + Cataclysm Charge every 3 turns!
	if boss.BossPhase >= 3 {
		step := boss.BossPhaseTurn % 3
		switch step {
		case 0:
			// Double Action: Meteor Rain (2-3 telegraphs) + Triple Napalm Volley!
			meteorCnt := 2
			if g.SquadSize >= 3 {
				meteorCnt = 3
			}
			spawnPlayerHazardTelegraphs(g, boss, players, "meteor", "Mưa Thiên Thạch Cuồng Nộ", meteorCnt, 80, 420, replay)
			targetIdx := players[g.RNG.Intn(len(players))]
			projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 3, BallStyleMeteor, 38, 66, 0.95, true, false)
			replay.Projectiles = projs
			replay.Angle = ang
			replay.Power = pwr
			g.pushEvent("boss", boss.ID, "Mathias Cuồng Nộ: Mưa Thiên Thạch + Tam Pháo Dung Nham!", "Enraged Mathias unleashed Meteor Rain + Triple Napalm!")
		case 1:
			// Double Action: Smart Flame Sweep + Bombling Wave!
			executeMathiasFlameSweep(g, boss, players, 300, replay)
			xs := []int{920, 1020, 1120}
			ids := spawnMinions(g, spec, xs, maxMinions)
			boss = &g.Actors[bossIdx]
			replay.BossEvents = append(replay.BossEvents, BossEvent{
				Kind:              "summon",
				Label:             fmt.Sprintf("Mathias Cuồng Nộ thả %d Bom Cảm Tử!", len(ids)),
				X:                 intPtr(1020),
				Y:                 intPtr(boss.Y),
				Intensity:         "heavy",
				SfxCue:            "boss_roar",
				TargetIDs:         ids,
				Reason:            "summon",
				MechanicSummaryVi: fmt.Sprintf("Mathias thả %d Bom Cảm Tử tiến lại gần tự nổ (-240 HP).", len(ids)),
			})
		case 2:
			startBossRageCharge(g, boss, "Vua Bom Mathias TỤ LỰC ĐẠI HỦY DIỆT!", replay)
		}
		return
	}

	// Phase 1 & Phase 2 (4-step cycle with Phase 2 Laser Beam & Triple Barrage escalation).
	phase := boss.BossPhaseTurn % 4
	switch phase {
	case 0:
		executeMathiasFlameSweep(g, boss, players, 300, replay)
		if boss.BossPhase >= 2 {
			// Phase 2 adds a telegraphed Magma Laser corridor!
			target := &g.Actors[players[g.RNG.Intn(len(players))]]
			SpawnHazardZone(g, HazardZone{
				Kind:      "laser_line",
				X:         target.X,
				Y:         target.Y - 18,
				Radius:    74,
				Width:     1150,
				TurnsLeft: 1,
				Damage:    scaleBossSkillDamage(g, boss, 370),
				OwnerID:   boss.ID,
				Label:     "Tia Laser Dung Nham Mathias",
			}, replay)
		}
	case 1:
		xs := []int{960, 1080}
		if g.SquadSize >= 3 {
			xs = []int{890, 1000, 1100}
		}
		ids := spawnMinions(g, spec, xs, maxMinions)
		boss = &g.Actors[bossIdx]
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:              "summon",
			Label:             fmt.Sprintf("Vua Bom Mathias thả %d Bom Cảm Tử!", len(ids)),
			X:                 intPtr(1020),
			Y:                 intPtr(boss.Y),
			Intensity:         "heavy",
			SfxCue:            "boss_roar",
			TargetIDs:         ids,
			Reason:            "summon",
			MechanicSummaryVi: fmt.Sprintf("Mathias triệu hồi %d Bom Cảm Tử và khóa vùng Thiên Thạch (-420 HP lượt sau).", len(ids)),
		})
		meteorCnt := 1
		if g.SquadSize >= 2 || boss.BossPhase >= 2 {
			meteorCnt = 2
		}
		spawnPlayerHazardTelegraphs(g, boss, players, "meteor", "Thiên Thạch Hỏa Ngục", meteorCnt, 78, 420, replay)
		g.pushEvent("boss", boss.ID, "Mathias thả Bom Cảm Tử và khóa mục tiêu Thiên Thạch!", "Mathias deployed Bomblings and locked Meteor Telegraphs!")
	case 2:
		sealedTarget := &g.Actors[players[g.RNG.Intn(len(players))]]
		sealedTarget.Status.SealedTurns = 1
		shots := 2
		if boss.BossPhase >= 2 {
			shots = 3
		}
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, shots, BallStyleMeteor, 36, 64, 0.92, true, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:              "seal_curse",
			Label:             fmt.Sprintf("Mathias Phong Ấn đạo cụ của %s và phóng Loạt Bom Dung Nham!", sealedTarget.DisplayName),
			X:                 intPtr(sealedTarget.X),
			Y:                 intPtr(sealedTarget.Y),
			Intensity:         "heavy",
			SfxCue:            "seal_hex",
			TargetIDs:         []string{sealedTarget.ID},
			Reason:            "seal_curse",
			MechanicSummaryVi: fmt.Sprintf("%s bị Phong Ấn không thể dùng đạo cụ trong 1 lượt và chịu loạt Bom Dung Nham!", sealedTarget.DisplayName),
			TargetHits: []HitResult{{
				TargetID:      sealedTarget.ID,
				Sealed:        true,
				NewHP:         sealedTarget.HP,
				NewX:          sealedTarget.X,
				NewY:          sealedTarget.Y,
				Reason:        "seal_curse",
				SourceLabelVi: "Phong Ấn Đạo Cụ",
			}},
		})
		g.pushEvent("boss", boss.ID, "Mathias tung Phong Ấn và phóng Loạt Bom Dung Nham!", "Mathias cast Seal Curse and Magma Barrage!")
	case 3:
		startBossRageCharge(g, boss, "Vua Bom Mathias TỤ LỰC HỦY DIỆT!", replay)
	}
}

func executeMathiasFlameSweep(g *GameState, boss *ActorState, players []int, baseDmg int, replay *ShotReplay) {
	// Smart player-seeking sweep: always targets the side where living players stand!
	leftCnt, rightCnt := 0, 0
	for _, pi := range players {
		if g.Actors[pi].X <= boss.X {
			leftCnt++
		} else {
			rightCnt++
		}
	}
	sweepSide := -1
	if rightCnt > leftCnt {
		sweepSide = 1
	}
	boss.BossSweepSide = sweepSide
	sweepDmg := scaleBossSkillDamage(g, boss, baseDmg)
	hitMap := make(map[string]*HitResult, len(players))
	for _, pi := range players {
		p := &g.Actors[pi]
		if (sweepSide < 0 && p.X <= boss.X) || (sweepSide > 0 && p.X >= boss.X) {
			hr := applyDirectBossDamageHit(g, boss, p, sweepDmg, "flame_sweep", "Quét Biển Lửa")
			if p.Alive && !hr.Thawed {
				p.Status.BurnTurns = 2
				p.Status.BurnDamage = 85
				hr.Burned = true
			}
			cp := hr
			hitMap[hr.TargetID] = &cp
		}
	}
	targetHits := collectSortedHits(hitMap)
	sideName := "trái"
	if sweepSide > 0 {
		sideName = "phải"
	}
	replay.BossEvents = append(replay.BossEvents, BossEvent{
		Kind:              "flame_sweep",
		Label:             fmt.Sprintf("Vua Bom Mathias Quét Biển Lửa cánh %s (-%d HP + Thiêu Đốt 85x2)!", sideName, sweepDmg),
		X:                 intPtr(boss.X),
		Y:                 intPtr(boss.Y),
		TargetX:           intPtr(boss.X + sweepSide*1180),
		TargetY:           intPtr(boss.Y),
		Width:             intPtr(1180),
		Damage:            intPtr(sweepDmg),
		Intensity:         "heavy",
		SfxCue:            "flame_wave",
		TargetIDs:         collectTargetIDs(targetHits),
		Reason:            "flame_sweep",
		MechanicSummaryVi: fmt.Sprintf("Mathias quét lửa toàn cánh %s gây -%d HP và Thiêu Đốt 85 HP/lượt (2 lượt).", sideName, sweepDmg),
		TargetHits:        targetHits,
	})
	g.pushEvent("boss", boss.ID, fmt.Sprintf("Mathias Quét Biển Lửa cánh %s (-%d HP + Thiêu Đốt)!", sideName, sweepDmg), "Mathias unleashed Flame Sweep!")
}

func startBossRageCharge(g *GameState, boss *ActorState, title string, replay *ShotReplay) {
	boss.BossRageState = "charging"
	boss.BossRageDamageTaken = 0
	thresh := boss.BossRageThreshold
	if thresh <= 0 {
		thresh = 650
	}
	banner := fmt.Sprintf("Gây đủ %d sát thương (Điểm yếu x2 phá lực, Băng +400) để ngắt chiêu!", thresh)
	g.BossBanner = banner
	replay.BossEvents = append(replay.BossEvents, BossEvent{
		Kind:              "rage_charge",
		Label:             title + " " + banner,
		X:                 intPtr(boss.X),
		Y:                 intPtr(boss.Y - boss.HitboxH - 20),
		Damage:            intPtr(thresh),
		Intensity:         "ultimate",
		SfxCue:            "rage_charge",
		Reason:            "rage_charge",
		MechanicSummaryVi: fmt.Sprintf("Boss đang tụ lực! Bắn Điểm Yếu (x1.6 ST, x2 phá nộ) hoặc Đạn Băng (+400 phá nộ) đạt %d để ngắt chiêu.", thresh),
	})
	g.pushEvent("boss", boss.ID, title+" "+banner, "Boss is charging Calamity Ultimate!")
}

// runFrostEmpressCycle executes Stage 4 Boss: Nu Hoang Bang Gia (3 phases [65, 30]).
func runFrostEmpressCycle(g *GameState, bossIdx int, spec BossSpec, players []int, replay *ShotReplay) {
	boss := &g.Actors[bossIdx]
	maxMinions := PartyMinionCap(g.SquadSize)

	if boss.BossRageState == "charging" || boss.BossRageState == "interrupted" {
		runMathiasRageCheck(g, boss, players, 1100, replay)
		return
	}

	cycleLen := 4
	if boss.BossPhase >= 3 {
		cycleLen = 3
	}
	step := boss.BossPhaseTurn % cycleLen
	switch step {
	case 0:
		// Blizzard Wind Lock (+-4.0) + Subzero Nova Telegraphs!
		if g.WindTenths >= 0 {
			g.WindTenths = -40
		} else {
			g.WindTenths = 40
		}
		g.NextWindTenths = g.WindTenths
		novaCnt := 1
		if g.SquadSize >= 2 || boss.BossPhase >= 2 {
			novaCnt = 2
		}
		spawnPlayerHazardTelegraphs(g, boss, players, "frost_nova", "Bão Tuyết Độ Không", novaCnt, 80, 400, replay)
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 2, BallStyleFrost, 0, 72, 0.85, true, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		g.pushEvent("boss", boss.ID, "Nữ Hoàng Băng Giá khóa Gió Bão ±4.0 và đặt Bão Tuyết Độ Không (-400 HP)!", "Frost Empress locked Blizzard Wind ±4.0 and armed Frost Nova!")
	case 1:
		// Summon Ice Golems + Glacial Lance Laser Telegraph!
		ids := spawnMinions(g, spec, []int{950, 1070}, maxMinions)
		boss = &g.Actors[bossIdx]
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:              "summon",
			Label:             fmt.Sprintf("Nữ Hoàng Băng Giá gọi %d Người Tuyết Băng!", len(ids)),
			X:                 intPtr(1010),
			Y:                 intPtr(boss.Y),
			Intensity:         "heavy",
			SfxCue:            "boss_roar",
			TargetIDs:         ids,
			Reason:            "summon",
			MechanicSummaryVi: fmt.Sprintf("Triệu hồi %d Người Tuyết Băng (HP 400, cận chiến 165) và khóa tia Thương Băng (-380 HP lượt sau).", len(ids)),
		})
		target := &g.Actors[players[g.RNG.Intn(len(players))]]
		SpawnHazardZone(g, HazardZone{
			Kind:      "laser_line",
			X:         target.X,
			Y:         target.Y - 18,
			Radius:    74,
			Width:     1200,
			TurnsLeft: 1,
			Damage:    scaleBossSkillDamage(g, boss, 380),
			OwnerID:   boss.ID,
			Label:     "Thương Băng Xuyên Thấu",
		}, replay)
		g.pushEvent("boss", boss.ID, "Nữ Hoàng Băng Giá gọi Người Tuyết Băng và khóa Thương Băng Xuyên Thấu (-380 HP)!", "Frost Empress summoned Ice Golems and locked Glacial Lance!")
	case 2:
		if boss.BossPhase >= 3 {
			startBossRageCharge(g, boss, "Nữ Hoàng Băng Giá TỤ LỰC ĐÓNG BĂNG TUYỆT ĐỐI!", replay)
			return
		}
		// Cryo Shield Refresh (+350 base) + Ice Barrage
		shieldAdd := int(math.Round(350 * PartyShieldMult(g.SquadSize)))
		boss.BossShieldHP = minInt(boss.BossShieldMaxHP, boss.BossShieldHP+shieldAdd)
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 3, BallStyleBossCannon, 30, 62, 0.90, true, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:              "cryo_shield",
			Label:             fmt.Sprintf("Nữ Hoàng Băng Giá củng cố Khiên Băng Giá (+%d HP)!", shieldAdd),
			X:                 intPtr(boss.X),
			Y:                 intPtr(boss.Y),
			Damage:            intPtr(boss.BossShieldHP),
			Radius:            intPtr(92),
			Intensity:         "heavy",
			SfxCue:            "shield_up",
			Reason:            "cryo_shield",
			MechanicSummaryVi: fmt.Sprintf("Củng cố Khiên Băng Giá (+%d, hiện có %d HP hấp thụ sát thương) và phóng 3 cầu băng.", shieldAdd, boss.BossShieldHP),
		})
		g.pushEvent("boss", boss.ID, fmt.Sprintf("Nữ Hoàng Băng Giá dựng Khiên Băng Giá (+%d HP) và phóng Loạt Cầu Băng!", shieldAdd), "Frost Empress refreshed Cryo Shield and fired Ice Barrage!")
	case 3:
		startBossRageCharge(g, boss, "Nữ Hoàng Băng Giá TỤ LỰC ĐÓNG BĂNG TUYỆT ĐỐI!", replay)
	}
}

// runSkyDragonCycle executes Stage 5 Endgame Boss: Hac Long Huy Diet (3 phases [65, 30]).
func runSkyDragonCycle(g *GameState, bossIdx int, spec BossSpec, players []int, replay *ShotReplay) {
	boss := &g.Actors[bossIdx]
	maxMinions := PartyMinionCap(g.SquadSize)

	if boss.BossRageState == "charging" || boss.BossRageState == "interrupted" {
		runMathiasRageCheck(g, boss, players, 1180, replay)
		return
	}

	cycleLen := 4
	if boss.BossPhase >= 3 {
		cycleLen = 3
	}
	step := boss.BossPhaseTurn % cycleLen
	switch step {
	case 0:
		// Bridge-Breaker Fireballs (36px crater) + Sky Meteor Barrage!
		meteorCnt := 2
		if g.SquadSize >= 3 || boss.BossPhase >= 2 {
			meteorCnt = 3
		}
		spawnPlayerHazardTelegraphs(g, boss, players, "meteor", "Thiên Thạch Hắc Long", meteorCnt, 82, 440, replay)
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 3, BallStyleDragon, 36, 70, 0.98, true, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		g.pushEvent("boss", boss.ID, "Hắc Long phun Hỏa Cầu Phá Cầu (hố 36px) và khóa Thiên Thạch (-440 HP)!", "Sky Dragon unleashed Bridge-Breaker Fireballs & Sky Meteors!")
	case 1:
		// Crimson Dragon Breath Laser Telegraph + Wyrmling Summons!
		target := &g.Actors[players[g.RNG.Intn(len(players))]]
		SpawnHazardZone(g, HazardZone{
			Kind:      "laser_line",
			X:         target.X,
			Y:         target.Y - 18,
			Radius:    78,
			Width:     1320,
			TurnsLeft: 1,
			Damage:    scaleBossSkillDamage(g, boss, 410),
			OwnerID:   boss.ID,
			Label:     "Long Tức Hủy Diệt",
		}, replay)
		ids := spawnMinions(g, spec, []int{1020, 1150}, maxMinions)
		boss = &g.Actors[bossIdx]
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:              "summon",
			Label:             fmt.Sprintf("Hắc Long triệu hồi %d Tiểu Hỏa Long!", len(ids)),
			X:                 intPtr(1080),
			Y:                 intPtr(boss.Y),
			Intensity:         "heavy",
			SfxCue:            "boss_roar",
			TargetIDs:         ids,
			Reason:            "summon",
			MechanicSummaryVi: fmt.Sprintf("Triệu hồi %d Tiểu Hỏa Long (HP 380, cận chiến 165) và khóa tia Long Tức (-410 HP + Thiêu Đốt 95x2).", len(ids)),
		})
		g.pushEvent("boss", boss.ID, "Hắc Long khóa tia Long Tức Hủy Diệt (-410 HP) và triệu hồi Tiểu Hỏa Long!", "Sky Dragon locked Dragon Breath Laser and summoned Fire Wyrms!")
	case 2:
		if boss.BossPhase >= 3 {
			startBossRageCharge(g, boss, "Hắc Long Hủy Diệt TỤ LỰC TẬN THẾ!", replay)
			return
		}
		// Dragon Scale Shield (+400 base) + Seal Curse + Twin Fireballs (36px crater)
		shieldAdd := int(math.Round(400 * PartyShieldMult(g.SquadSize)))
		boss.BossShieldHP = minInt(boss.BossShieldMaxHP, boss.BossShieldHP+shieldAdd)
		sealed := &g.Actors[players[g.RNG.Intn(len(players))]]
		sealed.Status.SealedTurns = 1
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 2, BallStyleDragon, 36, 66, 0.95, true, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		replay.BossEvents = append(replay.BossEvents,
			BossEvent{
				Kind:              "dragon_shield",
				Label:             fmt.Sprintf("Hắc Long dựng Giáp Vảy Rồng (+%d HP)!", shieldAdd),
				X:                 intPtr(boss.X),
				Y:                 intPtr(boss.Y),
				Damage:            intPtr(boss.BossShieldHP),
				Radius:            intPtr(96),
				Intensity:         "heavy",
				SfxCue:            "shield_up",
				Reason:            "dragon_shield",
				MechanicSummaryVi: fmt.Sprintf("Hắc Long gia cố Giáp Vảy Rồng (+%d, hiện có %d HP hấp thụ sát thương)!", shieldAdd, boss.BossShieldHP),
			},
			BossEvent{
				Kind:              "seal_curse",
				Label:             fmt.Sprintf("Hắc Long Phong Ấn đạo cụ của %s (1 lượt)!", sealed.DisplayName),
				X:                 intPtr(sealed.X),
				Y:                 intPtr(sealed.Y),
				Intensity:         "heavy",
				SfxCue:            "seal_hex",
				TargetIDs:         []string{sealed.ID},
				Reason:            "seal_curse",
				MechanicSummaryVi: fmt.Sprintf("%s bị Phong Ấn không thể dùng đạo cụ trong 1 lượt và hứng 2 Hỏa Cầu!", sealed.DisplayName),
				TargetHits: []HitResult{{
					TargetID:      sealed.ID,
					Sealed:        true,
					NewHP:         sealed.HP,
					NewX:          sealed.X,
					NewY:          sealed.Y,
					Reason:        "seal_curse",
					SourceLabelVi: "Phong Ấn Đạo Cụ",
				}},
			},
		)
		g.pushEvent("boss", boss.ID, fmt.Sprintf("Hắc Long dựng Giáp Vảy Rồng (+%d HP), Phong Ấn %s và phun Hỏa Cầu Đôi!", shieldAdd, sealed.DisplayName), "Sky Dragon raised Dragon Shield, cast Seal Curse, and fired Twin Fireballs!")
	case 3:
		startBossRageCharge(g, boss, "Hắc Long Hủy Diệt TỤ LỰC TẬN THẾ!", replay)
	}
}
