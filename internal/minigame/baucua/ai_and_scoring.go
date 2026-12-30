package baucua

import (
	"math"
	"sort"
)

// BotNames lists the 7 unique Vietnamese Tet bot personas locked across API, Web, and Mobile.
var BotNames = []string{
	"Chú Tư Lắc Bát",
	"Cô Ba Lì Xì",
	"Bé Tí Thần Tài",
	"Ông Năm Múa Lân",
	"Chị Hai Hoa Mai",
	"Anh Bảy Pháo Hoa",
	"Bà Sáu Bánh Chưng",
}

// BotStyles maps each bot persona to a distinct deterministic betting style.
var BotStyles = []string{
	"balanced",
	"lucky_hunter",
	"high_roller",
	"hot_chaser",
	"contrarian",
	"triple_dreamer",
	"conservative",
}

func botVirtualELO(diff AIDifficulty) int {
	switch diff {
	case AIEasy:
		return 1050
	case AIHard:
		return 1400
	default:
		return 1200
	}
}

func expectedScore(eloA, eloB int) float64 {
	return 1.0 / (1.0 + math.Pow(10.0, float64(eloB-eloA)/400.0))
}

// ApplyBotDecisions populates bets, charms, and lock status for every unlocked bot seat.
func (g *GameState) ApplyBotDecisions() {
	if g.Phase != PhaseBetting {
		return
	}
	hotFace, coldFace := g.hotAndColdFaces()
	for i := range g.Players {
		p := &g.Players[i]
		if !p.IsBot || p.Locked {
			continue
		}
		if i == g.DealerSeat {
			p.Locked = true
			continue
		}
		g.placeBotBetsForPlayer(p, hotFace, coldFace)
		p.Locked = true
	}
}

func (g *GameState) hotAndColdFaces() (Face, Face) {
	counts := make(map[Face]int, 6)
	for _, r := range g.RollHistory {
		for _, d := range r.Dice {
			counts[d]++
		}
	}
	hot := CanonicalFaces[0]
	cold := CanonicalFaces[0]
	for _, f := range CanonicalFaces {
		if counts[f] > counts[hot] {
			hot = f
		}
		if counts[f] < counts[cold] {
			cold = f
		}
	}
	return hot, cold
}

func (g *GameState) placeBotBetsForPlayer(p *PlayerState, hotFace, coldFace Face) {
	capCoins := g.MaxBetForRound
	if p.Coins < capCoins {
		capCoins = p.Coins
	}
	if capCoins < g.Spec.MinBet {
		return
	}

	budgetPct := 35
	switch p.BotStyle {
	case "high_roller":
		budgetPct = 65
	case "triple_dreamer":
		budgetPct = 55
	case "lucky_hunter":
		budgetPct = 45
	case "conservative":
		budgetPct = 20
	}
	if g.Event == EventSuperFinale {
		budgetPct += 25
	}
	if p.BotDifficulty == AIHard && g.LuckyMascot != "" {
		budgetPct += 10
	}
	if budgetPct > 90 {
		budgetPct = 90
	}

	budget := ((capCoins * budgetPct) / 100 / g.Spec.MinBet) * g.Spec.MinBet
	if budget < g.Spec.MinBet {
		budget = g.Spec.MinBet
	}
	if budget > capCoins {
		budget = (capCoins / g.Spec.MinBet) * g.Spec.MinBet
	}

	primary := CanonicalFaces[g.nextIntn(len(CanonicalFaces))]
	secondary := CanonicalFaces[(g.nextIntn(len(CanonicalFaces)-1)+1)%len(CanonicalFaces)]
	switch p.BotStyle {
	case "lucky_hunter":
		if g.LuckyMascot != "" {
			primary = g.LuckyMascot
		}
	case "hot_chaser":
		primary = hotFace
	case "contrarian":
		primary = coldFace
	}
	if secondary == primary {
		secondary = CanonicalFaces[(g.nextIntn(5)+1)%6]
		if secondary == primary {
			secondary = FaceCua
			if primary == FaceCua {
				secondary = FaceTom
			}
		}
	}

	p.Bets = map[Face]int{}
	if p.BotStyle == "triple_dreamer" || budget <= g.Spec.MinBet*2 {
		p.Bets[primary] = budget
	} else {
		first := ((budget * 65) / 100 / g.Spec.MinBet) * g.Spec.MinBet
		if first < g.Spec.MinBet {
			first = g.Spec.MinBet
		}
		second := budget - first
		p.Bets[primary] = first
		if second >= g.Spec.MinBet {
			p.Bets[secondary] = second
		}
	}

	// Tactical Tet charm selection on high-value rounds.
	if g.Spec.Charms {
		if g.Event == EventSuperFinale && p.CharmsLeft[CharmDoubleKimBai] > 0 {
			p.ActiveCharm = CharmDoubleKimBai
		} else if g.Round >= g.TotalRounds-2 && p.CharmsLeft[CharmLuckyCharm] > 0 {
			p.ActiveCharm = CharmLuckyCharm
			p.CharmFace = primary
		} else if p.Coins < g.Spec.StartingCoins/2 && p.CharmsLeft[CharmLuckyShield] > 0 {
			p.ActiveCharm = CharmLuckyShield
		}
	}
}

// ComputeFinalStandings ranks players using the locked Bau Cua tie-break order:
// (1) finalCoins, (2) netProfit, (3) tripleHits, (4) roundsWon, (5) seatIndex
// and computes pairwise multi-player ELO deltas for every human player (bots always get 0).
func ComputeFinalStandings(g *GameState) []FinalStanding {
	n := len(g.Players)
	if n == 0 {
		return nil
	}
	standings := make([]FinalStanding, n)
	for i := range g.Players {
		p := &g.Players[i]
		eloBefore := p.CurrentELO
		if eloBefore <= 0 {
			if p.IsBot {
				eloBefore = botVirtualELO(p.BotDifficulty)
			} else {
				eloBefore = DefaultELO
			}
		}
		netProfit := p.Coins - p.StartingCoins - p.RescuesUsed*RescueAmount
		standings[i] = FinalStanding{
			PlayerID:      p.ID,
			SeatIndex:     p.SeatIndex,
			PlayerType:    p.PlayerType,
			DisplayName:   p.DisplayName,
			IsBot:         p.IsBot,
			FinalCoins:    p.Coins,
			StartingCoins: p.StartingCoins,
			RescuesUsed:   p.RescuesUsed,
			NetProfit:     netProfit,
			RoundsWon:     p.RoundsWon,
			TripleHits:    p.TripleHits,
			JackpotsWon:   p.JackpotsWon,
			DealerWins:    p.DealerWins,
			BestRoundGain: p.BestRoundGain,
			EloBefore:     eloBefore,
			EloAfter:      eloBefore,
		}
	}

	sort.Slice(standings, func(i, j int) bool {
		a, b := standings[i], standings[j]
		if a.FinalCoins != b.FinalCoins {
			return a.FinalCoins > b.FinalCoins
		}
		if a.NetProfit != b.NetProfit {
			return a.NetProfit > b.NetProfit
		}
		if a.TripleHits != b.TripleHits {
			return a.TripleHits > b.TripleHits
		}
		if a.RoundsWon != b.RoundsWon {
			return a.RoundsWon > b.RoundsWon
		}
		return a.SeatIndex < b.SeatIndex
	})

	for i := range standings {
		standings[i].Placement = i + 1
	}

	if n < 2 {
		return standings
	}

	kFactor := 32.0 * g.Spec.EloMult
	for i := range standings {
		if standings[i].IsBot {
			standings[i].EloDelta = 0
			standings[i].EloAfter = standings[i].EloBefore
			continue
		}
		sumActual := 0.0
		sumExpected := 0.0
		for j := range standings {
			if i == j {
				continue
			}
			actual := 0.0
			if standings[i].Placement < standings[j].Placement {
				actual = 1.0
			} else if standings[i].FinalCoins == standings[j].FinalCoins && standings[i].NetProfit == standings[j].NetProfit {
				actual = 0.5
			}
			sumActual += actual
			sumExpected += expectedScore(standings[i].EloBefore, standings[j].EloBefore)
		}
		rawDelta := (kFactor / float64(n-1)) * (sumActual - sumExpected)
		delta := int(math.Round(rawDelta))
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
		standings[i].EloAfter = after
		standings[i].EloDelta = after - standings[i].EloBefore
	}
	return standings
}

// ComputeSoloELODelta computes deterministic server-authoritative ELO delta for a solo-vs-AI match.
func ComputeSoloELODelta(mode Mode, diff AIDifficulty, playerCount, placement, eloBefore int) (eloAfter, eloDelta int) {
	if eloBefore <= 0 {
		eloBefore = DefaultELO
	}
	if playerCount < MinPlayers {
		playerCount = DefaultMaxPlayers
	}
	if playerCount > MaxPlayers {
		playerCount = MaxPlayers
	}
	if placement < 1 {
		placement = 1
	}
	if placement > playerCount {
		placement = playerCount
	}
	spec := SpecForMode(mode)
	botELO := botVirtualELO(diff)
	// Average pairwise score vs (playerCount - 1) bots: 1.0 for each bot ranked below, 0.0 for each ranked above.
	botsBelow := float64(playerCount - placement)
	opponents := float64(playerCount - 1)
	actualAvg := botsBelow / opponents
	expectedAvg := expectedScore(eloBefore, botELO)
	kFactor := 28.0 * spec.EloMult
	delta := int(math.Round(kFactor * (actualAvg - expectedAvg)))
	if delta > 36 {
		delta = 36
	}
	if delta < -28 {
		delta = -28
	}
	after := eloBefore + delta
	if after < MinELO {
		after = MinELO
	}
	return after, after - eloBefore
}
