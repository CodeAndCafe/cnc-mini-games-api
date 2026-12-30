package gunny

import (
	"fmt"
	"math"
)

// StepAI executes one AI turn if the active actor is a bot, boss, or minion.
func (g *GameState) StepAI() (bool, error) {
	if g.Phase == PhaseGameOver {
		return false, nil
	}
	idx := g.findActorIndex(g.ActiveActorID)
	if idx < 0 {
		return false, nil
	}
	active := &g.Actors[idx]
	if !active.Alive {
		g.advanceTurn()
		return true, nil
	}

	switch active.Kind {
	case ActorKindBoss:
		ExecuteBossTurn(g, idx)
		g.advanceTurn()
		return true, nil
	case ActorKindMinion:
		ExecuteMinionTurn(g, idx)
		g.advanceTurn()
		return true, nil
	case ActorKindPlayer:
		if !active.IsBot {
			return false, nil
		}
		if err := DecideAndExecuteBotTurn(g, idx); err != nil {
			return false, err
		}
		return true, nil
	default:
		return false, nil
	}
}

func (g *GameState) attachStatusTicks(ticks []StatusTickEvent) {
	if len(ticks) == 0 {
		return
	}
	g.StatusTicks = ticks
	if g.LastShotReplay != nil {
		g.LastShotReplay.StatusTicks = append(g.LastShotReplay.StatusTicks, ticks...)
	}
}

func (g *GameState) advanceTurn() {
	g.StatusTicks = nil
	if g.checkVictory() {
		return
	}
	if ended := g.findActorIndex(g.ActiveActorID); ended >= 0 {
		consumeTurnEndDebuffs(&g.Actors[ended])
		delete(g.MeteorAwaiting, g.ActiveActorID)
	}
	var ticks []StatusTickEvent
	defer func() { g.attachStatusTicks(ticks) }()
	ms := GetMapSpec(g.MapID)

	for guard := 0; guard < 64; guard++ {
		if g.TurnNumber >= MaxMatchTurns {
			g.resolveTurnCap()
			return
		}
		// Pick living actor with minimum CTB Delay (tie-break by seat order).
		nextIdx := -1
		minDelay := math.MaxInt32
		for i := range g.Actors {
			if !g.Actors[i].Alive {
				continue
			}
			if g.Actors[i].Delay < minDelay {
				minDelay = g.Actors[i].Delay
				nextIdx = i
			}
		}
		if nextIdx < 0 {
			g.resolveTurnCap()
			return
		}

		// Subtract minDelay from all living actors.
		for i := range g.Actors {
			if g.Actors[i].Alive {
				g.Actors[i].Delay -= minDelay
				if g.Actors[i].Delay < 0 {
					g.Actors[i].Delay = 0
				}
			}
		}

		// A Bombling with nowhere to go sits out instead of taking an empty turn.
		if bomblingIsStranded(g, &g.Actors[nextIdx]) {
			g.Actors[nextIdx].Delay += minionTurnDelay
			continue
		}

		g.TurnNumber++
		active := &g.Actors[nextIdx]
		g.ActiveActorID = active.ID
		g.TurnMods = DefaultTurnModifiers()

		// Step wind random walk on player & boss turns (amplified under Gale Force mutator).
		if active.Kind != ActorKindMinion {
			stepMax := ms.WindStepMax
			minW, maxW := ms.WindMinTenths, ms.WindMaxTenths
			if g.HasMutator(MutatorGaleForce) {
				stepMax = int(math.Round(float64(stepMax) * 1.8))
				minW, maxW = -MaxWindTenth, MaxWindTenth
			}
			g.WindTenths, g.NextWindTenths = StepWindRandomWalk(
				g.WindTenths, g.NextWindTenths, g.RNG,
				minW, maxW, stepMax,
			)
		}

		// Rotate Chaos Mutators / spawn periodic meteor hazards on round boundaries.
		if g.PvEMode == PvEModeChaosMutator && active.Kind != ActorKindMinion {
			AdvanceChaosMutators(g)
			if g.checkVictory() {
				return
			}
			if !g.Actors[nextIdx].Alive {
				continue
			}
			active = &g.Actors[nextIdx]
		}

		// Start-of-turn Burn DoT (non-lethal floor at 1 HP).
		if active.Status.BurnTurns > 0 {
			burn := active.Status.BurnDamage
			if burn <= 0 {
				burn = 95
			}
			actualDmg := 0
			if active.HP > 1 {
				before := active.HP
				active.HP = maxInt(1, active.HP-burn)
				actualDmg = before - active.HP
			}
			active.Status.BurnTurns--
			g.StatusTickSeq++
			ticks = append(ticks, StatusTickEvent{
				Seq:         g.StatusTickSeq,
				Turn:        g.TurnNumber,
				ActorID:     active.ID,
				DisplayName: active.DisplayName,
				Kind:        "burn",
				Damage:      actualDmg,
				NewHP:       active.HP,
				LabelVi:     fmt.Sprintf("Thiêu Đốt (-%d HP)", actualDmg),
			})
			g.pushEvent("info", active.ID,
				fmt.Sprintf("%s chịu -%d HP sát thương Thiêu Đốt!", active.DisplayName, actualDmg),
				fmt.Sprintf("%s took -%d Burn damage!", active.DisplayName, actualDmg))
		}

		// Decrement cooldowns and timed buffs.
		if active.FlyCooldown > 0 {
			active.FlyCooldown--
		}
		if active.Status.StealthTurns > 0 {
			active.Status.StealthTurns--
		}
		if active.Status.NoHoleTurns > 0 {
			active.Status.NoHoleTurns--
		}
		if active.Status.VulnerableTurns > 0 {
			active.Status.VulnerableTurns--
		}

		// Frozen turn auto-skip: adds full turn-equivalent delay and decrements FrozenTurns.
		if active.Status.FrozenTurns > 0 {
			active.Status.FrozenTurns--
			consumeTurnEndDebuffs(active)
			active.Delay += frozenSkipDelay(active)
			g.StatusTickSeq++
			ticks = append(ticks, StatusTickEvent{
				Seq:         g.StatusTickSeq,
				Turn:        g.TurnNumber,
				ActorID:     active.ID,
				DisplayName: active.DisplayName,
				Kind:        "frozen_skip",
				Damage:      0,
				NewHP:       active.HP,
				LabelVi:     "Đóng Băng - Mất Lượt!",
			})
			g.pushEvent("info", active.ID,
				fmt.Sprintf("%s đang bị Đóng Băng và mất lượt!", active.DisplayName),
				fmt.Sprintf("%s is Frozen and skips turn!", active.DisplayName))
			if g.checkVictory() {
				return
			}
			continue
		}

		// Reset turn Energy (minus 50 if fatigued).
		fatigued := active.Status.FatigueTurns > 0
		if active.Status.FatigueTurns > 0 {
			active.Status.FatigueTurns--
		}
		active.MaxEnergy = CalcMaxEnergy(active.Agility, fatigued)
		active.Energy = active.MaxEnergy
		return
	}
}

func (g *GameState) checkVictory() bool {
	if g.Phase == PhaseGameOver {
		return true
	}

	if g.Mode == ModeBossRaid {
		bossAlive := false
		team1Alive := false
		for i := range g.Actors {
			a := &g.Actors[i]
			if a.Kind == ActorKindBoss && a.Alive {
				bossAlive = true
			}
			if a.Team == 1 && a.Kind == ActorKindPlayer && a.Alive {
				team1Alive = true
			}
		}
		if !bossAlive {
			// Boss Rush: advance to next Boss wave if waves remain!
			if HandleBossRushWaveAdvance(g) {
				return false
			}
			// Final Boss defeated -> Team 1 wins! Clear remaining minions & hazards.
			for i := range g.Actors {
				if g.Actors[i].Kind == ActorKindMinion {
					g.Actors[i].Alive = false
					g.Actors[i].HP = 0
				}
			}
			g.HazardZones = []HazardZone{}
			g.finishMatch(1, "boss_defeated")
			return true
		}
		if !team1Alive {
			g.finishMatch(2, "raid_wiped")
			return true
		}
		if g.PvEMode == PvEModeTimedRaid && g.RaidTurnLimit > 0 && g.RaidTurnsUsed >= g.RaidTurnLimit {
			TriggerTimedRaidBerserkWipe(g)
			return true
		}
		return false
	}

	aliveTeams := make(map[int]bool, 4)
	soleTeam := 0
	for i := range g.Actors {
		a := &g.Actors[i]
		if !a.Alive {
			continue
		}
		aliveTeams[a.Team] = true
		soleTeam = a.Team
	}
	if len(aliveTeams) == 1 {
		g.finishMatch(soleTeam, "team_eliminated")
		return true
	}
	if len(aliveTeams) == 0 {
		g.finishMatch(0, "double_ko")
		return true
	}
	return false
}

func (g *GameState) resolveTurnCap() {
	teamHP := make(map[int]int, 4)
	for i := range g.Actors {
		a := &g.Actors[i]
		if !a.Alive {
			continue
		}
		teamHP[a.Team] += a.HP
	}
	winner := 0
	bestHP := -1
	tie := false
	for tm, hp := range teamHP {
		if hp > bestHP {
			bestHP = hp
			winner = tm
			tie = false
		} else if hp == bestHP {
			tie = true
		}
	}
	reason := "turn_limit"
	if tie || winner == 0 {
		winner = 0
		reason = "turn_limit_draw"
	}
	g.finishMatch(winner, reason)
}

func (g *GameState) finishMatch(winnerTeam int, reason string) {
	g.Phase = PhaseGameOver
	g.WinnerTeam = winnerTeam
	g.EndReason = reason
	g.FinalStandings = ComputeFinalStandings(g)
	if winnerTeam == 0 || (g.Mode == ModeBossRaid && winnerTeam == 2) {
		g.WinnerID = ""
	} else if len(g.FinalStandings) > 0 {
		g.WinnerID = g.FinalStandings[0].PlayerID
	}
	g.pushEvent("system", g.WinnerID,
		fmt.Sprintf("Trận đấu kết thúc! Đội %d giành chiến thắng!", winnerTeam),
		fmt.Sprintf("Match finished! Team %d wins!", winnerTeam))
}
