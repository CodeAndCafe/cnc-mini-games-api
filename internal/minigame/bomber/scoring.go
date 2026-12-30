package bomber

import (
	"math"
	"sort"
)

func kFactor(gamesPlayed int) float64 {
	if gamesPlayed < 10 {
		return 36.0
	}
	if gamesPlayed < 30 {
		return 28.0
	}
	return 20.0
}

func expectedScore(eloA, eloB int) float64 {
	return 1.0 / (1.0 + math.Pow(10.0, float64(eloB-eloA)/400.0))
}

func botVirtualELO(diff AIDifficulty) int {
	switch diff {
	case AIEasy:
		return 1020
	case AIHard:
		return 1360
	default:
		return 1180
	}
}

// ComputeFinalStandings ranks players (survivor first, then reverse elimination order, then score)
// and computes pairwise multi-player ELO deltas for every human player (bots always get 0).
func ComputeFinalStandings(g *GameState) []FinalStanding {
	if g == nil || len(g.Players) == 0 {
		return nil
	}
	standings := make([]FinalStanding, len(g.Players))
	for i, p := range g.Players {
		eloBefore := p.CurrentELO
		if eloBefore <= 0 {
			eloBefore = DefaultELO
		}
		if p.IsBot {
			eloBefore = botVirtualELO(p.BotDifficulty)
		}
		standings[i] = FinalStanding{
			PlayerID:          p.ID,
			SeatIndex:         p.SeatIndex,
			PlayerType:        p.PlayerType,
			DisplayName:       p.DisplayName,
			CharacterID:       p.CharacterID,
			IsBot:             p.IsBot,
			Survived:          p.Alive,
			Score:             p.Score,
			Kills:             p.Kills,
			CratesBroken:      p.CratesBroken,
			PowerupsCollected: p.PowerupsCollected,
			EloBefore:         eloBefore,
			EloAfter:          eloBefore,
		}
	}

	sort.SliceStable(standings, func(i, j int) bool {
		pi := g.Players[g.playerIndex(standings[i].PlayerID)]
		pj := g.Players[g.playerIndex(standings[j].PlayerID)]
		if !g.IsDraw {
			if standings[i].PlayerID == g.WinnerID {
				return true
			}
			if standings[j].PlayerID == g.WinnerID {
				return false
			}
		}
		if pi.Alive != pj.Alive {
			return pi.Alive
		}
		if pi.EliminatedOrder != pj.EliminatedOrder {
			return pi.EliminatedOrder > pj.EliminatedOrder
		}
		if pi.Score != pj.Score {
			return pi.Score > pj.Score
		}
		return pi.SeatIndex < pj.SeatIndex
	})

	for i := range standings {
		standings[i].Placement = i + 1
	}

	n := len(standings)
	if n < 2 {
		return standings
	}

	for i := range standings {
		if standings[i].IsBot {
			standings[i].EloDelta = 0
			standings[i].EloAfter = standings[i].EloBefore
			continue
		}
		pIdx := g.playerIndex(standings[i].PlayerID)
		k := kFactor(g.Players[pIdx].GamesPlayed)
		deltaSum := 0.0
		for j := range standings {
			if i == j {
				continue
			}
			actual := 0.5
			if !g.IsDraw {
				if standings[i].Placement < standings[j].Placement {
					actual = 1.0
				} else if standings[i].Placement > standings[j].Placement {
					actual = 0.0
				}
			}
			exp := expectedScore(standings[i].EloBefore, standings[j].EloBefore)
			deltaSum += k * (actual - exp) / float64(n-1)
		}
		delta := int(math.Round(deltaSum))
		if delta > MaxEloDelta {
			delta = MaxEloDelta
		}
		if delta < -MaxEloDelta {
			delta = -MaxEloDelta
		}
		after := standings[i].EloBefore + delta
		if after < MinELO {
			after = MinELO
		}
		standings[i].EloDelta = after - standings[i].EloBefore
		standings[i].EloAfter = after
	}

	return standings
}

// RunScoreInput carries server-validated metrics for a solo Campaign or Survival run.
type RunScoreInput struct {
	Mode              GameMode
	Stage             int
	Victory           bool
	StageCleared      int
	MonstersKilled    int
	CratesBroken      int
	PowerupsCollected int
	BossKilled        bool
	EasterEggsFound   int
	ComboMax          int
	DurationSec       int
	CurrentELO        int
	MatchesPlayed     int
}

// ComputeRunScoreAndELO computes deterministic authoritative score and logistic-capped PvE ELO.
func ComputeRunScoreAndELO(in RunScoreInput) (score int, eloBefore int, eloAfter int, eloDelta int) {
	if in.CurrentELO <= 0 {
		eloBefore = DefaultELO
	} else {
		eloBefore = in.CurrentELO
	}

	score = in.MonstersKilled*250 +
		in.CratesBroken*40 +
		in.PowerupsCollected*80 +
		in.EasterEggsFound*500
	if in.ComboMax > 1 {
		score += (in.ComboMax - 1) * 180
	}
	if in.BossKilled {
		score += 2000
	}
	if in.Victory && in.Mode == ModeCampaign {
		stage := in.Stage
		if stage < 1 {
			stage = 1
		}
		score += 1000 + stage*350
		if in.DurationSec > 0 && in.DurationSec < 180 {
			score += (180 - in.DurationSec) * 6
		}
	}
	if in.Mode == ModeSurvival && in.DurationSec > 0 {
		timeBonus := in.DurationSec * 15
		if timeBonus > 18000 {
			timeBonus = 18000
		}
		score += timeBonus
	}
	if score < 0 {
		score = 0
	}

	// Logistic-capped PvE ELO: compares player ELO against stage/survival difficulty rating.
	targetELO := 1120 + in.Stage*45
	if in.Mode == ModeSurvival {
		targetELO = 1160 + (score/1500)*35
		if targetELO > 1750 {
			targetELO = 1750
		}
	}
	if in.BossKilled {
		targetELO += 60
	}
	exp := expectedScore(eloBefore, targetELO)
	actual := 0.25
	if in.Victory {
		actual = 1.0
	} else if in.Mode == ModeSurvival && score >= 4000 {
		actual = 0.75
	} else if in.MonstersKilled >= 4 {
		actual = 0.45
	}
	rawDelta := int(math.Round(kFactor(in.MatchesPlayed) * 0.75 * (actual - exp)))
	if rawDelta > MaxRunEloGain {
		rawDelta = MaxRunEloGain
	}
	if rawDelta < -MaxRunEloLoss {
		rawDelta = -MaxRunEloLoss
	}
	if in.Victory && rawDelta < 1 {
		rawDelta = 1
	}
	eloAfter = eloBefore + rawDelta
	if eloAfter < MinELO {
		eloAfter = MinELO
	}
	eloDelta = eloAfter - eloBefore
	return score, eloBefore, eloAfter, eloDelta
}
