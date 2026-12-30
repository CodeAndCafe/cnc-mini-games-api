package gunny

import (
	"math"
	"sort"
)

const (
	DefaultInitialELO = 1200
	MinELO            = 100
)

func defaultELOForGunnyPlayer(pt PlayerType, diff BotDifficulty) int {
	if pt != PlayerTypeBot {
		return DefaultInitialELO
	}
	switch diff {
	case BotEasy:
		return 1000
	case BotHard:
		return 1450
	default:
		return 1200
	}
}

func gunnyModeScoreMultiplier(g *GameState) float64 {
	switch g.Mode {
	case ModeOnlinePvP:
		if g.PvPFormat == PvPFormatFFA {
			return 1.30
		}
		return 1.25
	case ModeBossRaid:
		baseMult := 1.10
		switch g.BossID {
		case BossSkyDragon:
			baseMult = 1.55
		case BossFrostEmpress:
			baseMult = 1.45
		case BossMathias:
			baseMult = 1.35
		case BossGuluKing:
			baseMult = 1.20
		}
		switch g.PvEMode {
		case PvEModeBossRush:
			if g.BossRushCount >= 5 {
				return 1.85
			}
			return 1.55
		case PvEModeNightmare:
			return math.Max(baseMult, 1.65)
		case PvEModeChaosMutator:
			return math.Max(baseMult, 1.50)
		case PvEModeTimedRaid:
			return math.Max(baseMult, 1.45)
		default:
			return baseMult
		}
	default:
		switch g.BotDifficulty {
		case BotHard:
			return 1.15
		case BotEasy:
			return 0.85
		default:
			return 1.0
		}
	}
}

// ComputeFinalStandings ranks all human/bot player actors and computes Score and ELO deltas.
func ComputeFinalStandings(g *GameState) []PlayerStanding {
	players := make([]*ActorState, 0, len(g.Actors))
	for i := range g.Actors {
		if g.Actors[i].Kind == ActorKindPlayer {
			players = append(players, &g.Actors[i])
		}
	}
	if len(players) == 0 {
		return nil
	}

	sort.SliceStable(players, func(i, j int) bool {
		a, b := players[i], players[j]
		aWon := a.Team == g.WinnerTeam
		bWon := b.Team == g.WinnerTeam
		if aWon != bWon {
			return aWon
		}
		if a.Alive != b.Alive {
			return a.Alive
		}
		if a.DamageDealt != b.DamageDealt {
			return a.DamageDealt > b.DamageDealt
		}
		if a.Kills != b.Kills {
			return a.Kills > b.Kills
		}
		if a.PitKOs != b.PitKOs {
			return a.PitKOs > b.PitKOs
		}
		return a.SeatIndex < b.SeatIndex
	})

	modeMult := gunnyModeScoreMultiplier(g)
	standings := make([]PlayerStanding, len(players))

	isDraw := g.WinnerTeam == 0
	for idx, p := range players {
		won := !isDraw && p.Team == g.WinnerTeam
		placement := idx + 1
		if isDraw || won {
			// Winning teammates (or tied mutual-KO draw) share placement 1.
			placement = 1
		}

		winBonus := 0
		if won {
			if g.Mode == ModeBossRaid {
				winBonus = 4500
			} else {
				winBonus = 3000
			}
		}
		bossBonus := 0
		if g.Mode == ModeBossRaid && won {
			p.BossKilled = true
			switch g.BossID {
			case BossSkyDragon:
				bossBonus = 3800
			case BossFrostEmpress:
				bossBonus = 3200
			case BossMathias:
				bossBonus = 2600
			case BossGuluKing:
				bossBonus = 1800
			default:
				bossBonus = 1200
			}
			if g.PvEMode == PvEModeBossRush {
				bossBonus += maxInt(1, g.BossWaveTotal) * 900
			} else if g.PvEMode == PvEModeTimedRaid && g.RaidTurnLimit > g.RaidTurnsUsed {
				bossBonus += (g.RaidTurnLimit - g.RaidTurnsUsed) * 140
			}
		}

		baseScore := winBonus + bossBonus + p.DamageDealt + p.Kills*1200 + p.PitKOs*1800 + p.BestHit*2
		if baseScore < 0 {
			baseScore = 0
		}
		finalScore := int(math.Round(float64(baseScore) * modeMult))

		eloBefore := p.CurrentELO
		if eloBefore <= 0 {
			eloBefore = defaultELOForGunnyPlayer(p.PlayerType, p.BotDifficulty)
		}

		standings[idx] = PlayerStanding{
			PlayerID:    p.ID,
			PlayerType:  p.PlayerType,
			DisplayName: p.DisplayName,
			Username:    p.Username,
			AvatarURL:   p.AvatarURL,
			AvatarSeed:  p.AvatarSeed,
			Team:        p.Team,
			WeaponID:    p.WeaponID,
			AvatarID:    p.AvatarID,
			IsBot:       p.IsBot,
			Placement:   placement,
			DamageDealt: p.DamageDealt,
			Kills:       p.Kills,
			PitKOs:      p.PitKOs,
			BestHit:     p.BestHit,
			BossKilled:  p.BossKilled,
			Score:       finalScore,
			NewELO:      eloBefore,
		}
	}

	// Compute ELO deltas: Boss Raid uses logistic decay against a Boss rating anchor
	// so high-ELO players cannot infinitely farm flat ELO from PvE raids; PvP uses pairwise ELO.
	if g.Mode == ModeBossRaid {
		bossAnchor := 1200.0
		maxClearDelta := 16
		switch g.BossID {
		case BossGuluKing:
			bossAnchor = 1350.0
			maxClearDelta = 22
		case BossMathias:
			bossAnchor = 1520.0
			maxClearDelta = 28
		case BossFrostEmpress:
			bossAnchor = 1620.0
			maxClearDelta = 32
		case BossSkyDragon:
			bossAnchor = 1720.0
			maxClearDelta = 36
		}
		switch g.PvEMode {
		case PvEModeNightmare:
			bossAnchor += 200.0
			maxClearDelta += 8
		case PvEModeBossRush:
			bossAnchor += 150.0
			maxClearDelta += 6
		case PvEModeTimedRaid, PvEModeChaosMutator:
			bossAnchor += 100.0
			maxClearDelta += 4
		}
		for i := range standings {
			if standings[i].IsBot {
				continue
			}
			expected := 1.0 / (1.0 + math.Pow(10.0, (bossAnchor-float64(standings[i].NewELO))/400.0))
			actual := 0.0
			if isDraw {
				actual = 0.5
			} else if standings[i].Team == g.WinnerTeam {
				actual = 1.0
			}
			delta := int(math.Round(32.0 * (actual - expected)))
			if actual == 1.0 {
				if delta < 0 {
					delta = 0
				}
				if delta > maxClearDelta {
					delta = maxClearDelta
				}
			} else if actual == 0.0 {
				if delta > -4 {
					delta = -4
				}
				if delta < -20 {
					delta = -20
				}
			}
			newElo := standings[i].NewELO + delta
			if newElo < MinELO {
				delta = MinELO - standings[i].NewELO
				newElo = MinELO
			}
			standings[i].EloDelta = delta
			standings[i].NewELO = newElo
		}
		return standings
	}

	// PvP ELO: use pairwise multi-player ELO for FFA (>2 teams), or opposing team avg for 1v1/2v2.
	kFactor := 24.0
	if g.Mode == ModeOnlinePvP {
		kFactor = 32.0
	}
	teamAvg := map[int]float64{}
	teamCnt := map[int]int{}
	for _, s := range standings {
		teamAvg[s.Team] += float64(s.NewELO)
		teamCnt[s.Team]++
	}
	for t, c := range teamCnt {
		if c > 0 {
			teamAvg[t] /= float64(c)
		}
	}

	if g.PvPFormat == PvPFormatFFA || len(teamCnt) > 2 {
		n := len(standings)
		if n < 2 {
			return standings
		}
		for i := range standings {
			if standings[i].IsBot {
				continue
			}
			deltaSum := 0.0
			for j := range standings {
				if i == j {
					continue
				}
				actual := 0.5
				if standings[i].Placement < standings[j].Placement {
					actual = 1.0
				} else if standings[i].Placement > standings[j].Placement {
					actual = 0.0
				}
				exp := 1.0 / (1.0 + math.Pow(10.0, (float64(standings[j].NewELO)-float64(standings[i].NewELO))/400.0))
				deltaSum += kFactor * (actual - exp) / float64(n-1)
			}
			delta := int(math.Round(deltaSum))
			if g.Mode == ModeOnlinePvP && !isDraw && standings[i].Team == g.WinnerTeam && delta <= 0 {
				delta = 1
			}
			newElo := standings[i].NewELO + delta
			if newElo < MinELO {
				delta = MinELO - standings[i].NewELO
				newElo = MinELO
			}
			standings[i].EloDelta = delta
			standings[i].NewELO = newElo
		}
		return standings
	}

	for i := range standings {
		if standings[i].IsBot {
			continue
		}
		oppTeam := 2
		if standings[i].Team == 2 {
			oppTeam = 1
		}
		oppElo := teamAvg[oppTeam]
		if oppElo <= 0 {
			oppElo = DefaultInitialELO
		}
		expected := 1.0 / (1.0 + math.Pow(10.0, (oppElo-float64(standings[i].NewELO))/400.0))
		actual := 0.0
		if standings[i].Team == g.WinnerTeam {
			actual = 1.0
		} else if g.WinnerTeam == 0 {
			actual = 0.5
		}
		delta := int(math.Round(kFactor * (actual - expected)))
		if g.Mode == ModeOnlinePvP && actual == 1.0 && delta <= 0 {
			delta = 1
		}
		newElo := standings[i].NewELO + delta
		if newElo < MinELO {
			delta = MinELO - standings[i].NewELO
			newElo = MinELO
		}
		standings[i].EloDelta = delta
		standings[i].NewELO = newElo
	}

	return standings
}
