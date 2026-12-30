package ludo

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

func (g *GameState) recomputePlayerScores() {
	for i := range g.Players {
		p := &g.Players[i]
		progress := 0
		for _, h := range p.Horses {
			if h.Steps > 0 {
				progress += h.Steps * 6
			}
		}
		winBonus := 0
		if g.WinnerID != "" && p.ID == g.WinnerID {
			winBonus = 1200
		}
		p.Score = p.HorsesFinished*600 + p.Captures*350 + p.DoubleRolls*80 + p.BonusScore + progress + winBonus
		if p.Score < 0 {
			p.Score = 0
		}
	}
}

// ComputeFinalStandings ranks players (winner first, then horses finished, captures, score)
// and computes pairwise multi-player ELO deltas for human players (bots always get 0).
func ComputeFinalStandings(g *GameState) []FinalStanding {
	if g == nil || len(g.Players) == 0 {
		return nil
	}
	g.recomputePlayerScores()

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
			PlayerID:       p.ID,
			SeatIndex:      p.SeatIndex,
			PlayerType:     p.PlayerType,
			DisplayName:    p.DisplayName,
			SeatColor:      p.SeatColor,
			IsBot:          p.IsBot,
			HorsesFinished: p.HorsesFinished,
			Captures:       p.Captures,
			TimesCaptured:  p.TimesCaptured,
			DoubleRolls:    p.DoubleRolls,
			Score:          p.Score,
			EloBefore:      eloBefore,
			EloAfter:       eloBefore,
		}
	}

	sort.SliceStable(standings, func(i, j int) bool {
		if standings[i].PlayerID == g.WinnerID {
			return true
		}
		if standings[j].PlayerID == g.WinnerID {
			return false
		}
		pi := g.Players[g.playerIndex(standings[i].PlayerID)]
		pj := g.Players[g.playerIndex(standings[j].PlayerID)]
		if pi.Forfeited != pj.Forfeited {
			return !pi.Forfeited
		}
		if standings[i].HorsesFinished != standings[j].HorsesFinished {
			return standings[i].HorsesFinished > standings[j].HorsesFinished
		}
		if standings[i].Captures != standings[j].Captures {
			return standings[i].Captures > standings[j].Captures
		}
		if standings[i].Score != standings[j].Score {
			return standings[i].Score > standings[j].Score
		}
		return standings[i].SeatIndex < standings[j].SeatIndex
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
			actual := 0.0
			if standings[i].Placement < standings[j].Placement {
				actual = 1.0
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
