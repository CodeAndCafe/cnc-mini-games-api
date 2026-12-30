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
		tids := make([]string, 0, len(players))
		for _, pi := range players {
			applyDirectBossDamage(g, boss, &g.Actors[pi], quakeDmg, "quake")
			tids = append(tids, g.Actors[pi].ID)
		}
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:      "quake",
			Label:     fmt.Sprintf("Vua Gà Gulu giáng Địa Chấn Hoàng Gia (-%d HP)!", quakeDmg),
			X:         intPtr(boss.X),
			Y:         intPtr(boss.Y),
			Damage:    intPtr(quakeDmg),
			Intensity: "heavy",
			SfxCue:    "boss_quake_heavy",
			TargetIDs: tids,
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
		g.pushEvent("boss", boss.ID, "Vua Gà Gulu bắn Đạn Băng và dựng Tường Pha Lê!", "Gulu King fired Frost Bomb and raised Crystal Wall!")

	case 2:
		frozenIDs := make([]string, 0)
		shatterDmg := scaleBossSkillDamage(g, boss, 960)
		for _, pi := range players {
			p := &g.Actors[pi]
			if p.Status.FrozenTurns > 0 {
				p.Status.FrozenTurns = 0
				applyDirectBossDamage(g, boss, p, shatterDmg, "shatter")
				frozenIDs = append(frozenIDs, p.ID)
			}
		}
		if len(frozenIDs) > 0 {
			replay.BossEvents = append(replay.BossEvents, BossEvent{
				Kind:      "shatter",
				Label:     fmt.Sprintf("Vua Gà Gulu PHÁ BĂNG 3x (-%d HP)!", shatterDmg),
				X:         intPtr(boss.X),
				Y:         intPtr(boss.Y),
				Damage:    intPtr(shatterDmg),
				Intensity: "ultimate",
				SfxCue:    "calamity_boom",
				TargetIDs: frozenIDs,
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
		thresh = 750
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
			Kind:      "rage_interrupt",
			Label:     fmt.Sprintf("NGẮT CHIÊU THÀNH CÔNG! %s bị choáng (-%d HP, +25%% sát thương nhận lượt sau)!", boss.DisplayName, stunRecoil),
			X:         intPtr(boss.X),
			Y:         intPtr(boss.Y),
			Damage:    intPtr(stunRecoil),
			Intensity: "heavy",
			SfxCue:    "rage_break",
		})
		g.pushEvent("boss", boss.ID, fmt.Sprintf("Ngắt chiêu thành công! %s bị choáng nặng!", boss.DisplayName), "Boss rage interrupted!")
		return
	}

	wipeDmg := scaleBossSkillDamage(g, boss, wipeBaseDmg)
	boss.BossRageState = "idle"
	boss.BossRageDamageTaken = 0
	tids := make([]string, 0, len(players))
	for _, pi := range players {
		p := &g.Actors[pi]
		applyDirectBossDamage(g, boss, p, wipeDmg, "wipe")
		if g.Terrain != nil && g.Terrain.DigCrater(p.X, p.Y, 44) {
			g.Craters = append(g.Craters, CraterRecord{X: p.X, Y: p.Y, Radius: 44})
		}
		tids = append(tids, p.ID)
	}
	SettleActorsAfterBlast(g, boss, make(map[string]*HitResult))
	replay.BossEvents = append(replay.BossEvents, BossEvent{
		Kind:      "rage_wipe",
		Label:     fmt.Sprintf("ĐẠI HỦY DIỆT %s! Toàn bản đồ chịu -%d HP!", boss.DisplayName, wipeDmg),
		X:         intPtr(boss.X),
		Y:         intPtr(boss.Y),
		Radius:    intPtr(420),
		Damage:    intPtr(wipeDmg),
		Intensity: "ultimate",
		SfxCue:    "calamity_boom",
		TargetIDs: tids,
	})
	g.pushEvent("boss", boss.ID, fmt.Sprintf("%s kích nổ Đại Hủy Diệt (-%d HP)!", boss.DisplayName, wipeDmg), "Boss unleashed Calamity Wipe!")
}

// runMathiasCycle executes the heavily buffed 3-phase Stage 3 Vua Bom Mathias script.
func runMathiasCycle(g *GameState, bossIdx int, spec BossSpec, players []int, replay *ShotReplay) {
	boss := &g.Actors[bossIdx]
	maxMinions := PartyMinionCap(g.SquadSize)

	// If currently charging Calamity Crown, always resolve Wipe vs Interrupt immediately!
	if boss.BossRageState == "charging" || boss.BossRageState == "interrupted" {
		runMathiasRageCheck(g, boss, players, 1350, replay)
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
			spawnPlayerHazardTelegraphs(g, boss, players, "meteor", "Mưa Thiên Thạch Cuồng Nộ", meteorCnt, 80, 540, replay)
			targetIdx := players[g.RNG.Intn(len(players))]
			projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 3, BallStyleMeteor, 38, 66, 0.95, true, false)
			replay.Projectiles = projs
			replay.Angle = ang
			replay.Power = pwr
			g.pushEvent("boss", boss.ID, "Mathias Cuồng Nộ: Mưa Thiên Thạch + Tam Pháo Dung Nham!", "Enraged Mathias unleashed Meteor Rain + Triple Napalm!")
		case 1:
			// Double Action: Smart Flame Sweep + Bombling Wave!
			executeMathiasFlameSweep(g, boss, players, 410, replay)
			xs := []int{920, 1020, 1120}
			ids := spawnMinions(g, spec, xs, maxMinions)
			boss = &g.Actors[bossIdx]
			replay.BossEvents = append(replay.BossEvents, BossEvent{
				Kind:      "summon",
				Label:     fmt.Sprintf("Mathias Cuồng Nộ thả %d Bom Cảm Tử!", len(ids)),
				X:         intPtr(1020),
				Y:         intPtr(boss.Y),
				Intensity: "heavy",
				SfxCue:    "boss_roar",
				TargetIDs: ids,
			})
		case 2:
			startBossRageCharge(g, boss, "Vua Bom Mathias TỤ LỰC ĐẠI HỦY DIỆT!", replay)
		}
		return
	}

	// Phase 1 & Phase 2 (5-step cycle with Phase 2 Laser Beam & Triple Barrage escalation).
	phase := boss.BossPhaseTurn % 5
	switch phase {
	case 0:
		executeMathiasFlameSweep(g, boss, players, 380, replay)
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
				Damage:    scaleBossSkillDamage(g, boss, 460),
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
			Kind:      "summon",
			Label:     fmt.Sprintf("Vua Bom Mathias thả %d Bom Cảm Tử!", len(ids)),
			X:         intPtr(1020),
			Y:         intPtr(boss.Y),
			Intensity: "heavy",
			SfxCue:    "boss_roar",
			TargetIDs: ids,
		})
		meteorCnt := 1
		if g.SquadSize >= 2 || boss.BossPhase >= 2 {
			meteorCnt = 2
		}
		spawnPlayerHazardTelegraphs(g, boss, players, "meteor", "Thiên Thạch Hỏa Ngục", meteorCnt, 78, 520, replay)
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
			Kind:      "seal_curse",
			Label:     fmt.Sprintf("Mathias Phong Ấn đạo cụ của %s và phóng Loạt Bom Dung Nham!", sealedTarget.DisplayName),
			X:         intPtr(sealedTarget.X),
			Y:         intPtr(sealedTarget.Y),
			Intensity: "heavy",
			SfxCue:    "seal_hex",
			TargetIDs: []string{sealedTarget.ID},
		})
		g.pushEvent("boss", boss.ID, "Mathias tung Phong Ấn và phóng Loạt Bom Dung Nham!", "Mathias cast Seal Curse and Magma Barrage!")
	case 3:
		startBossRageCharge(g, boss, "Vua Bom Mathias TỤ LỰC HỦY DIỆT!", replay)
	case 4:
		// Fallback if reached without charging (e.g. phase turn jumped): unleash Triple Barrage.
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 3, BallStyleMeteor, 38, 66, 0.95, true, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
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
	tids := make([]string, 0, len(players))
	for _, pi := range players {
		p := &g.Actors[pi]
		if (sweepSide < 0 && p.X <= boss.X) || (sweepSide > 0 && p.X >= boss.X) {
			applyDirectBossDamage(g, boss, p, sweepDmg, "sweep")
			if p.Alive {
				p.Status.BurnTurns = 2
				p.Status.BurnDamage = 110
			}
			tids = append(tids, p.ID)
		}
	}
	sideName := "trái"
	if sweepSide > 0 {
		sideName = "phải"
	}
	replay.BossEvents = append(replay.BossEvents, BossEvent{
		Kind:      "flame_sweep",
		Label:     fmt.Sprintf("Vua Bom Mathias Quét Lửa cánh %s (-%d HP + Thiêu Đốt)!", sideName, sweepDmg),
		X:         intPtr(boss.X),
		Y:         intPtr(boss.Y),
		TargetX:   intPtr(boss.X + sweepSide*1180),
		TargetY:   intPtr(boss.Y),
		Width:     intPtr(1180),
		Damage:    intPtr(sweepDmg),
		Intensity: "heavy",
		SfxCue:    "flame_wave",
		TargetIDs: tids,
	})
	g.pushEvent("boss", boss.ID, fmt.Sprintf("Mathias quét lửa thiêu đốt cánh %s!", sideName), "Mathias unleashed Flame Sweep!")
}

func startBossRageCharge(g *GameState, boss *ActorState, title string, replay *ShotReplay) {
	boss.BossRageState = "charging"
	boss.BossRageDamageTaken = 0
	thresh := boss.BossRageThreshold
	if thresh <= 0 {
		thresh = 750
	}
	banner := fmt.Sprintf("Gây đủ %d sát thương (Điểm yếu x2 phá lực, Băng +400) để ngắt chiêu!", thresh)
	g.BossBanner = banner
	replay.BossEvents = append(replay.BossEvents, BossEvent{
		Kind:      "rage_charge",
		Label:     title + " " + banner,
		X:         intPtr(boss.X),
		Y:         intPtr(boss.Y - boss.HitboxH - 20),
		Damage:    intPtr(thresh),
		Intensity: "ultimate",
		SfxCue:    "rage_charge",
	})
	g.pushEvent("boss", boss.ID, title+" "+banner, "Boss is charging Calamity Ultimate!")
}

// runFrostEmpressCycle executes Stage 4 Boss: Nu Hoang Bang Gia (3 phases [65, 30]).
func runFrostEmpressCycle(g *GameState, bossIdx int, spec BossSpec, players []int, replay *ShotReplay) {
	boss := &g.Actors[bossIdx]
	maxMinions := PartyMinionCap(g.SquadSize)

	if boss.BossRageState == "charging" || boss.BossRageState == "interrupted" {
		runMathiasRageCheck(g, boss, players, 1300, replay)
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
		spawnPlayerHazardTelegraphs(g, boss, players, "frost_nova", "Bão Tuyết Độ Không", novaCnt, 80, 500, replay)
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 2, BallStyleFrost, 0, 72, 0.85, true, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		g.pushEvent("boss", boss.ID, "Nữ Hoàng Băng Giá triệu hồi Bão Tuyết ±4.0!", "Frost Empress locked Blizzard Wind ±4.0!")
	case 1:
		// Summon Ice Golems + Glacial Lance Laser Telegraph!
		ids := spawnMinions(g, spec, []int{950, 1070}, maxMinions)
		boss = &g.Actors[bossIdx]
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:      "summon",
			Label:     fmt.Sprintf("Nữ Hoàng Băng Giá gọi %d Người Tuyết Băng!", len(ids)),
			X:         intPtr(1010),
			Y:         intPtr(boss.Y),
			Intensity: "heavy",
			SfxCue:    "boss_roar",
			TargetIDs: ids,
		})
		target := &g.Actors[players[g.RNG.Intn(len(players))]]
		SpawnHazardZone(g, HazardZone{
			Kind:      "laser_line",
			X:         target.X,
			Y:         target.Y - 18,
			Radius:    74,
			Width:     1200,
			TurnsLeft: 1,
			Damage:    scaleBossSkillDamage(g, boss, 480),
			OwnerID:   boss.ID,
			Label:     "Thương Băng Xuyên Thấu",
		}, replay)
	case 2:
		if boss.BossPhase >= 3 {
			startBossRageCharge(g, boss, "Nữ Hoàng Băng Giá TỤ LỰC ĐÓNG BĂNG TUYỆT ĐỐI!", replay)
			return
		}
		// Cryo Shield Refresh + Ice Barrage
		shieldAdd := int(math.Round(420 * PartyShieldMult(g.SquadSize)))
		boss.BossShieldHP = minInt(boss.BossShieldMaxHP, boss.BossShieldHP+shieldAdd)
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 3, BallStyleBossCannon, 30, 62, 0.90, true, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:      "magma_shield",
			Label:     fmt.Sprintf("Nữ Hoàng Băng Giá củng cố Khiên Băng (+%d HP)!", shieldAdd),
			X:         intPtr(boss.X),
			Y:         intPtr(boss.Y),
			Damage:    intPtr(boss.BossShieldHP),
			Radius:    intPtr(92),
			Intensity: "heavy",
			SfxCue:    "shield_up",
		})
	case 3:
		startBossRageCharge(g, boss, "Nữ Hoàng Băng Giá TỤ LỰC ĐÓNG BĂNG TUYỆT ĐỐI!", replay)
	}
}

// runSkyDragonCycle executes Stage 5 Endgame Boss: Hac Long Huy Diet (3 phases [65, 30]).
func runSkyDragonCycle(g *GameState, bossIdx int, spec BossSpec, players []int, replay *ShotReplay) {
	boss := &g.Actors[bossIdx]
	maxMinions := PartyMinionCap(g.SquadSize)

	if boss.BossRageState == "charging" || boss.BossRageState == "interrupted" {
		runMathiasRageCheck(g, boss, players, 1450, replay)
		return
	}

	cycleLen := 4
	if boss.BossPhase >= 3 {
		cycleLen = 3
	}
	step := boss.BossPhaseTurn % cycleLen
	switch step {
	case 0:
		// Bridge-Breaker Fireballs (46px heavy crater) + Sky Meteor Barrage!
		meteorCnt := 2
		if g.SquadSize >= 3 || boss.BossPhase >= 2 {
			meteorCnt = 3
		}
		spawnPlayerHazardTelegraphs(g, boss, players, "meteor", "Thiên Thạch Hắc Long", meteorCnt, 82, 560, replay)
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 3, BallStyleDragon, 46, 70, 0.98, true, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		g.pushEvent("boss", boss.ID, "Hắc Long phun Hỏa Cầu Phá Cầu & gọi Thiên Thạch!", "Sky Dragon unleashed Bridge-Breaker Fireballs & Sky Meteors!")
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
			Damage:    scaleBossSkillDamage(g, boss, 520),
			OwnerID:   boss.ID,
			Label:     "Long Tức Hủy Diệt",
		}, replay)
		ids := spawnMinions(g, spec, []int{1020, 1150}, maxMinions)
		boss = &g.Actors[bossIdx]
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:      "summon",
			Label:     fmt.Sprintf("Hắc Long triệu hồi %d Tiểu Hỏa Long!", len(ids)),
			X:         intPtr(1080),
			Y:         intPtr(boss.Y),
			Intensity: "heavy",
			SfxCue:    "boss_roar",
			TargetIDs: ids,
		})
	case 2:
		if boss.BossPhase >= 3 {
			startBossRageCharge(g, boss, "Hắc Long Hủy Diệt TỤ LỰC TẬN THẾ!", replay)
			return
		}
		// Dragon Scale Shield + Seal Curse + Twin Fireballs
		shieldAdd := int(math.Round(500 * PartyShieldMult(g.SquadSize)))
		boss.BossShieldHP = minInt(boss.BossShieldMaxHP, boss.BossShieldHP+shieldAdd)
		sealed := &g.Actors[players[g.RNG.Intn(len(players))]]
		sealed.Status.SealedTurns = 1
		targetIdx := players[g.RNG.Intn(len(players))]
		projs, ang, pwr := fireBossProjectiles(g, bossIdx, targetIdx, 2, BallStyleDragon, 42, 66, 0.95, true, false)
		replay.Projectiles = projs
		replay.Angle = ang
		replay.Power = pwr
		replay.BossEvents = append(replay.BossEvents, BossEvent{
			Kind:      "seal_curse",
			Label:     fmt.Sprintf("Hắc Long dựng Giáp Vảy Rồng (+%d) & Phong Ấn %s!", shieldAdd, sealed.DisplayName),
			X:         intPtr(boss.X),
			Y:         intPtr(boss.Y),
			Damage:    intPtr(boss.BossShieldHP),
			Intensity: "heavy",
			SfxCue:    "shield_up",
			TargetIDs: []string{sealed.ID},
		})
	case 3:
		startBossRageCharge(g, boss, "Hắc Long Hủy Diệt TỤ LỰC TẬN THẾ!", replay)
	}
}
