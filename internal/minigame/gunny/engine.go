package gunny

import (
	"fmt"
	"math"
	"sort"
)

// NewGame initializes a complete deterministic Gunny II match from cfg.
func NewGame(cfg NewGameConfig) (*GameState, error) {
	if len(cfg.Players) == 0 {
		return nil, fmt.Errorf("%w: cần ít nhất 1 người chơi", ErrInvalidConfig)
	}
	mode := cfg.Mode
	if mode != ModeSoloPvP && mode != ModeOnlinePvP && mode != ModeBossRaid {
		mode = ModeSoloPvP
	}
	pvpFormat := NormalizePvPFormat(cfg.PvPFormat, mode, len(cfg.Players))
	pveMode := PvEMode("")
	bossRushCount := 0
	bossWaveIndex := 0
	bossWaveTotal := 0
	raidTurnLimit := 0

	bossID := cfg.BossID
	mapID := cfg.MapID
	if mode == ModeBossRaid {
		pveMode = NormalizePvEMode(cfg.PvEMode)
		if pveMode == PvEModeBossRush {
			bossRushCount = NormalizeBossRushCount(cfg.BossRushCount)
			seq := BossRushSequence(bossRushCount)
			bossWaveIndex = 1
			bossWaveTotal = len(seq)
			bossID = seq[0]
			if !IsValidMapID(mapID) {
				mapID = GetBossSpec(bossID).MapID
			}
		} else {
			if !IsValidBossID(bossID) {
				bossID = BossAntQueen
			}
			if !IsValidMapID(mapID) {
				mapID = GetBossSpec(bossID).MapID
			}
		}
		if pveMode == PvEModeTimedRaid {
			raidTurnLimit = DefaultTimedRaidTurnLimit
		}
	} else {
		bossID = ""
		if !IsValidMapID(mapID) {
			mapID = MapBridge
		}
	}

	diff := cfg.BotDifficulty
	if diff != BotEasy && diff != BotMedium && diff != BotHard {
		diff = BotMedium
	}

	seed := cfg.Seed
	if seed == 0 {
		seed = 20261230
	}
	rng := NewDeterministicRNG(seed)
	terrain := GenerateMapTerrain(mapID)
	ms := GetMapSpec(mapID)

	g := &GameState{
		ID:             cfg.GameID,
		RoomCode:       cfg.RoomCode,
		Mode:           mode,
		PvPFormat:      pvpFormat,
		PvEMode:        pveMode,
		BossRushCount:  bossRushCount,
		MapID:          mapID,
		BossID:         bossID,
		BotDifficulty:  diff,
		TerrainSeed:    seed,
		Phase:          PhasePlaying,
		TurnNumber:     0,
		TurnMods:       DefaultTurnModifiers(),
		Actors:         make([]ActorState, 0, len(cfg.Players)+4),
		Craters:        []CraterRecord{},
		CrystalWalls:   []CrystalWall{},
		HazardZones:    []HazardZone{},
		ActiveMutators: []string{},
		BossWaveIndex:  bossWaveIndex,
		BossWaveTotal:  bossWaveTotal,
		RaidTurnLimit:  raidTurnLimit,
		Events:         make([]GameEvent, 0, 16),
		Terrain:        terrain,
		RNG:            rng,
		SquadSize:      clampSquadSize(len(cfg.Players)),
	}

	// Place 1-4 human and bot player actors on validated team or FFA spawns.
	t1Idx := 0
	t2Idx := 0
	for seat, pc := range cfg.Players {
		team := pc.Team
		if mode == ModeBossRaid {
			team = 1
		} else if pvpFormat == PvPFormatFFA {
			if team < 1 || team > 4 {
				team = (seat % 4) + 1
			}
		} else if team != 1 && team != 2 {
			if seat%2 == 0 {
				team = 1
			} else {
				team = 2
			}
		}

		var spawnX, spawnHintY, facing int
		if pvpFormat == PvPFormatFFA && mode != ModeBossRaid && len(ms.FfaSpawnsX) > 0 {
			idx := seat % len(ms.FfaSpawnsX)
			spawnX = ms.FfaSpawnsX[idx]
			spawnHintY = ms.FfaSpawnsY[idx]
			if spawnX > WorldWidth/2 {
				facing = -1
			} else {
				facing = 1
			}
		} else if team == 1 {
			spawnX = ms.Team1SpawnsX[t1Idx%len(ms.Team1SpawnsX)]
			spawnHintY = ms.Team1SpawnsY[t1Idx%len(ms.Team1SpawnsY)]
			facing = 1
			t1Idx++
		} else {
			spawnX = ms.Team2SpawnsX[t2Idx%len(ms.Team2SpawnsX)]
			spawnHintY = ms.Team2SpawnsY[t2Idx%len(ms.Team2SpawnsY)]
			facing = -1
			t2Idx++
		}

		spawnY, ok := terrain.FindSurfaceNear(spawnX, spawnHintY)
		if !ok {
			spawnY = 500
		}

		wID := pc.WeaponID
		if !IsValidWeaponID(wID) {
			wID = WeaponLuudan
		}
		aID := pc.AvatarID
		if !IsValidAvatarID(aID) {
			aID = AvatarKnight
		}
		w := GetWeapon(wID)

		atk := BaseAtkStat + w.BonusAttack
		def := BaseDefStat + w.BonusDefence
		agi := BaseAgiStat + w.BonusAgility
		luk := BaseLukStat + w.BonusLucky
		baseDelay := CalcBaseDelay(agi, atk)
		maxEnergy := CalcMaxEnergy(agi, false)
		initAngle := clampInt(45, w.MinAngle, w.MaxAngle)

		pType := pc.PlayerType
		if pType == "" {
			if pc.IsBot {
				pType = PlayerTypeBot
			} else {
				pType = PlayerTypeGuest
			}
		}
		bDiff := pc.BotDifficulty
		if pc.IsBot && bDiff == "" {
			bDiff = diff
		}

		g.Actors = append(g.Actors, ActorState{
			ID:            pc.ID,
			Kind:          ActorKindPlayer,
			PlayerType:    pType,
			DisplayName:   pc.DisplayName,
			Username:      pc.Username,
			AvatarURL:     pc.AvatarURL,
			AvatarSeed:    pc.AvatarSeed,
			Team:          team,
			SeatIndex:     seat,
			IsBot:         pc.IsBot || pType == PlayerTypeBot,
			BotDifficulty: bDiff,
			WeaponID:      wID,
			AvatarID:      aID,
			X:             spawnX,
			Y:             spawnY,
			Facing:        facing,
			Angle:         initAngle,
			HP:            DefaultBaseHP,
			MaxHP:         DefaultBaseHP,
			Alive:         true,
			Grade:         DefaultBaseGrade,
			Attack:        atk,
			Defence:       def,
			Agility:       agi,
			Lucky:         luk,
			BaseDamage:    w.BaseDamage,
			BaseGuard:     BaseGuardStat,
			Delay:         baseDelay + seat*15,
			Energy:        maxEnergy,
			MaxEnergy:     maxEnergy,
			Dander:        0,
			ItemCharges:   InitialItemCharges(),
			CurrentELO:    pc.CurrentELO,
			HitboxHalfW:   18,
			HitboxH:       38,
		})
	}

	if mode == ModeBossRaid {
		boss := SpawnBossActor(g, bossID, len(g.Actors))
		g.Actors = append(g.Actors, boss)
	} else {
		// Validate at least 2 distinct teams exist in PvP (supports 1v1, 2v2, 3P/4P FFA).
		teamsSeen := make(map[int]bool, 4)
		for i := range g.Actors {
			teamsSeen[g.Actors[i].Team] = true
		}
		if len(teamsSeen) < 2 {
			return nil, fmt.Errorf("%w: cần ít nhất 2 phe để bắt đầu trận PvP", ErrInvalidConfig)
		}
	}

	// Initialize wind random walk within arena bounds.
	span := ms.WindMaxTenths - ms.WindMinTenths + 1
	g.WindTenths = ms.WindMinTenths/2 + rng.Intn(maxInt(1, span/2))
	g.NextWindTenths = ms.WindMinTenths + rng.Intn(maxInt(1, span))

	g.pushEvent("system", "",
		fmt.Sprintf("Trận chiến Gunny II bắt đầu tại %s!", ms.NameVi),
		fmt.Sprintf("Gunny II battle started at %s!", ms.NameEn))

	g.advanceTurn()
	return g, nil
}

func (g *GameState) pushEvent(kind, actorID, msgVi, msgEn string) {
	g.EventSeq++
	turn := g.TurnNumber
	if turn < 1 {
		turn = 1
	}
	g.Events = append(g.Events, GameEvent{
		Seq:       g.EventSeq,
		Turn:      turn,
		Type:      kind,
		ActorID:   actorID,
		MessageVi: msgVi,
		MessageEn: msgEn,
	})
	if len(g.Events) > MaxEventHistory {
		g.Events = g.Events[len(g.Events)-MaxEventHistory:]
	}
}

// ActiveActor returns a pointer to the currently acting ActorState, or nil.
func (g *GameState) ActiveActor() *ActorState {
	idx := g.findActorIndex(g.ActiveActorID)
	if idx < 0 {
		return nil
	}
	return &g.Actors[idx]
}

func (g *GameState) findActorIndex(id string) int {
	for i := range g.Actors {
		if g.Actors[i].ID == id {
			return i
		}
	}
	return -1
}

// ApplyAction validates and applies a player or bot turn command.
func (g *GameState) ApplyAction(actorID string, act ActionPayload) error {
	if g.Phase == PhaseGameOver {
		return ErrGameAlreadyOver
	}
	idx := g.findActorIndex(actorID)
	if idx < 0 || g.ActiveActorID != actorID {
		return ErrNotYourTurn
	}
	actor := &g.Actors[idx]
	if !actor.Alive {
		return ErrNotYourTurn
	}

	switch act.Type {
	case ActionMove:
		return g.applyMove(idx, act)
	case ActionUseItem:
		return ApplyUseItem(g, actor, act.ItemID)
	case ActionTogglePow:
		return ApplyTogglePow(g, actor)
	case ActionFire:
		return g.executeFire(idx, act)
	case ActionSkip:
		return g.applySkip(idx)
	default:
		return ErrInvalidAction
	}
}

func (g *GameState) applyMove(actorIdx int, act ActionPayload) error {
	actor := &g.Actors[actorIdx]
	dir := act.Direction
	if dir != -1 && dir != 1 {
		return ErrInvalidAction
	}
	steps := act.Steps
	if steps <= 0 {
		steps = 1
	}
	if steps > MaxWalkStepsPerAction {
		steps = MaxWalkStepsPerAction
	}

	actor.Facing = dir
	g.LastShotReplay = nil
	g.StatusTicks = nil
	// 1 step = STEP_X (2px) = 2 Energy (exact 1 Energy/px, fixing BaseGunnyII Bug #1!).
	for s := 0; s < steps; s++ {
		if actor.Energy < StepX {
			break
		}
		nx, ny, moved, fell := g.Terrain.FindNextWalkPoint(actor.X, actor.Y, dir)
		if !moved {
			break
		}
		actor.X = nx
		actor.Y = ny
		actor.Energy -= StepX
		if fell {
			// Walked off edge into Abyss Pit-KO!
			actor.HP = 0
			actor.Alive = false
			actor.KOReason = "abyss"
			g.ElimCounter++
			actor.EliminationOrder = g.ElimCounter
			g.pushEvent("abyss", actor.ID,
				fmt.Sprintf("%s trượt chân rơi xuống vực thẳm!", actor.DisplayName),
				fmt.Sprintf("%s fell into the abyss!", actor.DisplayName))
			g.advanceTurn()
			return nil
		}
	}
	return nil
}

func (g *GameState) applySkip(actorIdx int) error {
	actor := &g.Actors[actorIdx]
	g.LastShotReplay = nil
	// A skipped turn costs a full turn, otherwise the skipper would simply act again.
	actor.Delay += CalcBaseDelay(actor.Agility, actor.Attack) + g.TurnMods.ItemDelayAdded
	dGain := 20
	if g.HasMutator(MutatorOverchargeDander) {
		dGain = 40
	}
	actor.Dander = minInt(MaxDander, actor.Dander+dGain)
	if g.Mode == ModeBossRaid && g.PvEMode == PvEModeTimedRaid && actor.Team == 1 && actor.Kind == ActorKindPlayer {
		g.RaidTurnsUsed++
	}
	g.pushEvent("info", actor.ID,
		fmt.Sprintf("%s bỏ lượt (+%d Nộ)", actor.DisplayName, dGain),
		fmt.Sprintf("%s skipped turn (+%d Dander)", actor.DisplayName, dGain))
	g.advanceTurn()
	return nil
}

func (g *GameState) executeFire(actorIdx int, act ActionPayload) error {
	actor := &g.Actors[actorIdx]
	w := GetWeapon(actor.WeaponID)

	minAng := w.MinAngle
	maxAng := w.MaxAngle
	if g.TurnMods.IsFly {
		minAng = 10
		maxAng = 80
	}
	if act.Angle < minAng || act.Angle > maxAng {
		return fmt.Errorf("%w (%d..%d)", ErrInvalidAngle, minAng, maxAng)
	}
	if act.Power < 5 || act.Power > 100 {
		return ErrInvalidPower
	}
	if act.Facing == -1 || act.Facing == 1 {
		actor.Facing = act.Facing
	}

	actor.Angle = act.Angle
	actor.LastPower = act.Power
	windBefore := float64(g.WindTenths) / 10.0

	isPow := g.TurnMods.IsPow && actor.Dander >= MaxDander
	isFly := g.TurnMods.IsFly
	isFrost := g.TurnMods.IsFrost

	if isPow {
		actor.Dander = 0
	}

	shootCount := g.TurnMods.ShootCount
	ballCount := g.TurnMods.BallCount
	damagePlus := g.TurnMods.DamagePlus
	shootMinus := g.TurnMods.ShootMinus
	craterR := w.CraterRadius
	blastR := w.BlastRadius
	bonusCrit := 0.0
	ballStyle := BallStyleNormal
	powFrost := false
	powBurn := false

	if isFly {
		shootCount = 1
		ballCount = 1
		craterR = 0
		blastR = 0
		ballStyle = BallStyleFly
	} else if isFrost {
		shootCount = 1
		ballCount = 1
		craterR = 0
		blastR = 64
		ballStyle = BallStyleFrost
	} else if isPow {
		ballStyle = BallStylePow
		shootMinus *= w.PowMultiplier
		craterR = w.PowCraterRadius
		blastR = w.PowBlastRadius
		ballCount = w.PowBallCount
		bonusCrit = w.PowBonusCritPct
		powFrost = w.PowAppliesFrost
		powBurn = w.PowAppliesBurn
		// Distribute multi-ball POW damage fairly across balls while preserving strong POW burst.
		if ballCount > 1 {
			damagePlus *= 1.0 / (0.65 + 0.35*float64(ballCount))
		}
	}
	if !isFly && !isFrost && craterR > 0 && g.HasMutator(MutatorFragileEarth) {
		craterR = int(math.Round(float64(craterR) * 1.35))
	}

	ballParams := BallPhysicsParams{
		Weight: w.Weight,
		Wind:   w.WindFactor,
		Drag:   w.DragFactor,
		Mass:   w.Mass,
	}
	if isFly {
		ballParams = BallPhysicsParams{Weight: 0.9, Wind: 1.0, Drag: 0.95, Mass: 1.0}
	}

	spreads := SpreadParams(ballCount)
	usedCopy := make([]ItemID, len(g.TurnMods.UsedItems))
	copy(usedCopy, g.TurnMods.UsedItems)

	g.ReplaySeq++
	replay := &ShotReplay{
		Seq:         g.ReplaySeq,
		ShooterID:   actor.ID,
		ShooterName: actor.DisplayName,
		WeaponID:    actor.WeaponID,
		UsedItems:   usedCopy,
		IsPow:       isPow,
		IsFly:       isFly,
		IsFrost:     isFrost,
		Angle:       act.Angle,
		Power:       act.Power,
		Facing:      actor.Facing,
		WindBefore:  windBefore,
		Projectiles: make([]ProjectileReplay, 0, shootCount*len(spreads)),
	}

	projIdx := 0
	for salvo := 0; salvo < shootCount; salvo++ {
		for _, sp := range spreads {
			sim := SimulateProjectile(ProjectileSimInput{
				StartX:          float64(actor.X + actor.Facing*18),
				StartY:          float64(actor.Y - 24),
				AngleDeg:        float64(act.Angle),
				Facing:          actor.Facing,
				Power:           float64(act.Power),
				SpeedMultiplier: sp.SpeedMult,
				AngleOffsetDeg:  sp.AngleOffsetDeg,
				MapID:           g.MapID,
				Wind:            windBefore,
				Ball:            ballParams,
				ControlBall:     g.TurnMods.ControlBall && !isFly,
				ShooterID:       actor.ID,
				ShooterTeam:     actor.Team,
				IgnoreEntities:  isFly,
				Terrain:         g.Terrain,
				Actors:          g.Actors,
				CrystalWalls:    g.CrystalWalls,
			})

			dug := false
			hitMap := make(map[string]*HitResult)

			if isFly {
				// Paper Airplane teleport: safe no-op if out of bounds, else land above impact point.
				if sim.HitType != "out_of_bounds" {
					landX := clampInt(int(math.Round(sim.ImpactX)), 32, WorldWidth-32)
					landY, ok := g.Terrain.FindSurfaceNear(landX, int(math.Round(sim.ImpactY))-6)
					if ok && landY < AbyssY {
						actor.X = landX
						actor.Y = landY
						hitMap[actor.ID] = &HitResult{
							TargetID: actor.ID,
							NewHP:    actor.HP,
							NewX:     actor.X,
							NewY:     actor.Y,
						}
					}
				}
			} else if sim.HitType != "out_of_bounds" {
				if sim.HitType == "wall" && sim.HitWallID != "" {
					wallDmg := int(math.Round(float64(actor.BaseDamage) * damagePlus * shootMinus))
					if wallDmg < 120 {
						wallDmg = 120
					}
					damageCrystalWall(g, sim.HitWallID, wallDmg)
				}

				ix := int(math.Round(sim.ImpactX))
				iy := int(math.Round(sim.ImpactY))

				// Check if any affected living actor has NoHole shield active.
				noHoleBlocked := false
				if !isFrost && craterR > 0 && sim.HitType != "wall" {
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

				// Apply blast radius damage / frost / POW procs to all living actors.
				for k := range g.Actors {
					a := &g.Actors[k]
					if !a.Alive {
						continue
					}
					d := DistanceToHitbox(sim.ImpactX, sim.ImpactY, GetActorHitbox(a))
					if d >= float64(blastR) {
						continue
					}
					weakHit := sim.HitWeakPoint && sim.HitEntityID == a.ID
					tot, baseDmg, crit := CalcDamage(
						actor, a, d, float64(blastR),
						damagePlus, shootMinus,
						g.TurnMods.IgnoreArmor, bonusCrit, g.RNG,
					)
					hr := ApplyHitDamage(g, actor, a, tot, baseDmg, crit, isFrost, powFrost, powBurn, weakHit)
					cp := hr
					hitMap[a.ID] = &cp
					if hr.ShieldBroken && a.Kind == ActorKindBoss {
						replay.BossEvents = append(replay.BossEvents, BossEvent{
							Kind:              "shield_break",
							Label:             fmt.Sprintf("VỠ KHIÊN! %s mất lớp giáp bảo vệ!", a.DisplayName),
							X:                 intPtr(a.X),
							Y:                 intPtr(a.Y),
							Damage:            intPtr(hr.ShieldAbsorbed),
							Intensity:         "heavy",
							SfxCue:            "rage_break",
							Reason:            "shield_break",
							MechanicSummaryVi: fmt.Sprintf("%s đã phá vỡ hoàn toàn khiên của %s!", actor.DisplayName, a.DisplayName),
							TargetIDs:         []string{a.ID},
						})
						g.pushEvent("boss", a.ID,
							fmt.Sprintf("VỠ KHIÊN! %s đã phá vỡ giáp bảo vệ của %s!", actor.DisplayName, a.DisplayName),
							fmt.Sprintf("SHIELD BROKEN! %s shattered %s's shield!", actor.DisplayName, a.DisplayName))
					}
				}

				// Post-blast gravity settling & instant Abyss Pit-KO check!
				if dug {
					SettleActorsAfterBlast(g, actor, hitMap)
				}
			}

			hits := make([]HitResult, 0, len(hitMap))
			for _, h := range hitMap {
				hits = append(hits, *h)
			}
			sort.Slice(hits, func(i, j int) bool {
				return hits[i].TargetID < hits[j].TargetID
			})
			replay.Projectiles = append(replay.Projectiles, ProjectileReplay{
				Index:      projIdx,
				DelayMs:    salvo*420 + (projIdx%len(spreads))*95,
				BallStyle:  ballStyle,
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
			projIdx++
		}
	}

	g.LastShotReplay = replay

	// Evaluate Boss phase transitions immediately if player burst crossed a threshold!
	if g.Mode == ModeBossRaid {
		for bi := range g.Actors {
			if g.Actors[bi].Alive && g.Actors[bi].Kind == ActorKindBoss {
				CheckBossPhaseTransition(g, bi, replay)
			}
		}
	}

	// Firing grants +25 Dander (or +50 under Overcharge Dander mutator).
	if !isPow && actor.Alive {
		dGain := 25
		if g.HasMutator(MutatorOverchargeDander) {
			dGain = 50
		}
		actor.Dander = minInt(MaxDander, actor.Dander+dGain)
	}

	// Track Timed Raid squad turn usage (check expiry before advancing turn if boss still lives).
	if g.Mode == ModeBossRaid && g.PvEMode == PvEModeTimedRaid && actor.Team == 1 && actor.Kind == ActorKindPlayer {
		g.RaidTurnsUsed++
	}

	// Exact CTB Fire Delay: baseDelay + weapon.delay + sum(usedItems.delay) + min(turnSecondsUsed, 20) * 15.
	secs := clampInt(act.TurnSecondsUsed, 0, 20)
	baseDelay := CalcBaseDelay(actor.Agility, actor.Attack)
	actor.Delay += baseDelay + w.Delay + g.TurnMods.ItemDelayAdded + secs*15

	g.pushEvent("shot", actor.ID,
		fmt.Sprintf("%s khai hỏa (góc %d°, lực %d)", actor.DisplayName, act.Angle, act.Power),
		fmt.Sprintf("%s fired (angle %d, power %d)", actor.DisplayName, act.Angle, act.Power))

	g.advanceTurn()
	return nil
}
