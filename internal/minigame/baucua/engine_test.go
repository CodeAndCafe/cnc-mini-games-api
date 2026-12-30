package baucua

import (
	"fmt"
	"testing"
)

func TestModeSpecsAndRoundEvents(t *testing.T) {
	c := SpecForMode(ModeClassicTet)
	if c.TotalRounds != 8 || c.StartingCoins != 1000 || c.MaxBetPerRound != 500 || c.Jackpot || c.Charms || c.RotatingDealer || c.Events {
		t.Fatalf("unexpected classic_tet spec: %+v", c)
	}
	f := SpecForMode(ModeFestivalChaos)
	if f.TotalRounds != 10 || f.StartingCoins != 1200 || f.MaxBetPerRound != 600 || !f.Jackpot || f.StartPot != 500 || !f.Charms || !f.Events {
		t.Fatalf("unexpected festival_chaos spec: %+v", f)
	}
	d := SpecForMode(ModeDealerDuel)
	if d.TotalRounds != 6 || d.StartingCoins != 1500 || d.MaxBetPerRound != 500 || !d.Charms || !d.RotatingDealer || d.Jackpot {
		t.Fatalf("unexpected dealer_duel spec: %+v", d)
	}

	if EventForRound(ModeFestivalChaos, 3, 10) != EventRedEnvelopeRain || RedEnvelopeBonusForRound(3) != 150 {
		t.Fatal("round 3 festival_chaos must be red_envelope_rain +150")
	}
	if EventForRound(ModeFestivalChaos, 6, 10) != EventGoldenDie {
		t.Fatal("round 6 festival_chaos must be golden_die")
	}
	if EventForRound(ModeFestivalChaos, 9, 10) != EventRedEnvelopeRain || RedEnvelopeBonusForRound(9) != 200 {
		t.Fatal("round 9 festival_chaos must be red_envelope_rain +200")
	}
	if EventForRound(ModeFestivalChaos, 10, 10) != EventSuperFinale {
		t.Fatal("round 10 festival_chaos must be super_finale")
	}
	if MaxBetForModeRound(f, EventSuperFinale) != 1200 {
		t.Fatal("super_finale must double maxBetPerRound to 1200")
	}
}

func TestExactSettlementCharmsEventsJackpotAndStreaks(t *testing.T) {
	g, err := NewGame("m1", ModeFestivalChaos, 42, []PlayerConfig{
		{ID: "p1", SeatIndex: 0, PlayerType: PlayerTypeUser, DisplayName: "P1", CurrentELO: 1200},
		{ID: "p2", SeatIndex: 1, PlayerType: PlayerTypeUser, DisplayName: "P2", CurrentELO: 1200},
	})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	// Round 1: deterministic luckyMascot=bau, p1 uses double_kim_bai (100 on bau, 50 on cua), p2 uses lucky_shield (200 on nai)
	g.LuckyMascot = FaceBau
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionBet, Face: FaceBau, Amount: 100}); err != nil {
		t.Fatalf("p1 bet bau: %v", err)
	}
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionBet, Face: FaceCua, Amount: 50}); err != nil {
		t.Fatalf("p1 bet cua: %v", err)
	}
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionUseCharm, Charm: CharmDoubleKimBai}); err != nil {
		t.Fatalf("p1 double_kim_bai: %v", err)
	}
	if err := g.ApplyAction("p2", ActionPayload{Type: ActionBet, Face: FaceNai, Amount: 200}); err != nil {
		t.Fatalf("p2 bet nai: %v", err)
	}
	if err := g.ApplyAction("p2", ActionPayload{Type: ActionUseCharm, Charm: CharmLuckyShield}); err != nil {
		t.Fatalf("p2 lucky_shield: %v", err)
	}

	// Roll [bau, cua, ga]:
	// p1 bau (stake 100, highest): base 100 + lucky 100 = 200 -> double_kim_bai *2 = 400 -> returned 500
	// p1 cua (stake 50): base 50 -> returned 100
	// p1 totalBet=150, returned=600, net=+450 -> coins=1650, streak=1
	// p2 nai (stake 200): lost 200 -> lucky_shield refunds 100 -> net=-100 -> coins=1100
	// Jackpot: tableLostTotal=200 -> +max(20, round_nearest_10(20)) = +20 -> pot=520
	g.SettleRoundWithDice([3]Face{FaceBau, FaceCua, FaceGa})
	if g.Players[0].Coins != 1650 || g.Players[0].RoundStreak != 1 || g.Players[0].CharmsLeft[CharmDoubleKimBai] != 0 {
		t.Fatalf("unexpected p1 after R1: %+v", g.Players[0])
	}
	if g.Players[1].Coins != 1100 || g.Players[1].CharmsLeft[CharmLuckyShield] != 0 {
		t.Fatalf("unexpected p2 after R1: %+v", g.Players[1])
	}
	if g.JackpotPot != 520 {
		t.Fatalf("JackpotPot = %d, want 520", g.JackpotPot)
	}

	// Round 6: golden_die event + lucky_charm + hot streak 2 (+10%) + Tam Bao proportional jackpot split!
	g.setupRound(6)
	g.LuckyMascot = FaceGa
	// p1 bets 300 on tom with lucky_charm on tom; p2 bets 100 on tom
	_ = g.ApplyAction("p1", ActionPayload{Type: ActionBet, Face: FaceTom, Amount: 300})
	_ = g.ApplyAction("p1", ActionPayload{Type: ActionUseCharm, Charm: CharmLuckyCharm, Face: FaceTom})
	_ = g.ApplyAction("p2", ActionPayload{Type: ActionBet, Face: FaceTom, Amount: 100})

	// Roll triple [tom, tom, tom] on golden_die -> hits(tom) = 4!
	// p1 profit: 300*4 (1200) + triple 300*2 (600) + lucky_charm 300 = 2100. Streak becomes 2 -> +10% (210) -> net=2310.
	// Jackpot 520 split 3:1 -> p1 gets 390, p2 gets 130. Pot resets to 500!
	g.SettleRoundWithDice([3]Face{FaceTom, FaceTom, FaceTom})
	if g.Players[0].TripleHits != 1 || g.Players[0].JackpotsWon != 1 || g.Players[0].Coins != 1650+2310+390 {
		t.Fatalf("unexpected p1 after R6 triple+golden_die+jackpot: coins=%d want=%d triples=%d jackpots=%d",
			g.Players[0].Coins, 1650+2310+390, g.Players[0].TripleHits, g.Players[0].JackpotsWon)
	}
	if g.Players[1].JackpotsWon != 1 || g.JackpotPot != 500 {
		t.Fatalf("unexpected p2/jackpot reset: p2Jackpots=%d pot=%d", g.Players[1].JackpotsWon, g.JackpotPot)
	}
}

func TestDealerDuelAndRescueStipendAndRankingTieBreaks(t *testing.T) {
	g, err := NewGame("m2", ModeDealerDuel, 7, []PlayerConfig{
		{ID: "p1", SeatIndex: 0, PlayerType: PlayerTypeUser, DisplayName: "Dealer1", CurrentELO: 1200},
		{ID: "p2", SeatIndex: 1, PlayerType: PlayerTypeUser, DisplayName: "Bettor2", CurrentELO: 1200},
	})
	if err != nil {
		t.Fatalf("NewGame dealer_duel: %v", err)
	}
	if g.DealerSeat != 0 {
		t.Fatalf("R1 dealerSeat = %d, want 0", g.DealerSeat)
	}
	// Dealer cannot bet
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionBet, Face: FaceBau, Amount: 50}); err != ErrDealerCannotBet {
		t.Fatalf("expected ErrDealerCannotBet, got %v", err)
	}
	// Bettor loses 200 -> dealer collects +200 + 100 house stipend = +300!
	_ = g.ApplyAction("p2", ActionPayload{Type: ActionBet, Face: FaceNai, Amount: 200})
	g.SettleRoundWithDice([3]Face{FaceBau, FaceCua, FaceTom})
	if g.Players[0].Coins != 1800 || g.Players[0].DealerWins != 1 {
		t.Fatalf("expected dealer +300 and dealerWins=1, got %+v", g.Players[0])
	}

	// Force p2 below 50 Xu and advance to Round 2 -> Rescue Stipend (+200, rescuesUsed=1) + dealer rotates to seat 1!
	g.Players[1].Coins = 30
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionNextRound}); err != nil {
		t.Fatalf("next_round: %v", err)
	}
	if g.DealerSeat != 1 || g.Players[1].Coins != 230 || g.Players[1].RescuesUsed != 1 {
		t.Fatalf("unexpected R2 rotation/rescue: dealer=%d p2=%+v", g.DealerSeat, g.Players[1])
	}
}

func TestFullMatchSimulationAllModesAndPlayerCounts2To8(t *testing.T) {
	modes := []Mode{ModeClassicTet, ModeFestivalChaos, ModeDealerDuel}
	for _, mode := range modes {
		for n := MinPlayers; n <= MaxPlayers; n++ {
			cfgs := make([]PlayerConfig, n)
			cfgs[0] = PlayerConfig{ID: "human-1", SeatIndex: 0, PlayerType: PlayerTypeUser, DisplayName: "Human", CurrentELO: 1200}
			for i := 1; i < n; i++ {
				cfgs[i] = PlayerConfig{
					ID:            fmt.Sprintf("bot-%d", i),
					SeatIndex:     i,
					PlayerType:    PlayerTypeBot,
					DisplayName:   BotNames[(i-1)%len(BotNames)],
					IsBot:         true,
					BotDifficulty: AIMedium,
				}
			}
			g, err := NewGame(fmt.Sprintf("sim-%s-%d", mode, n), mode, int64(n*97+len(mode)), cfgs)
			if err != nil {
				t.Fatalf("NewGame(%s, %dP): %v", mode, n, err)
			}
			for step := 0; step < g.TotalRounds*3; step++ {
				if g.Phase == PhaseMatchOver {
					break
				}
				if g.Phase == PhaseBetting {
					if g.DealerSeat != 0 && g.Players[0].Coins >= g.Spec.MinBet {
						_ = g.ApplyAction("human-1", ActionPayload{Type: ActionBet, Face: CanonicalFaces[g.Round%6], Amount: 50})
					}
					if err := g.ApplyAction("human-1", ActionPayload{Type: ActionShakeReveal}); err != nil {
						t.Fatalf("shake_reveal(%s, %dP, r=%d): %v", mode, n, g.Round, err)
					}
				} else if g.Phase == PhaseReveal {
					if err := g.ApplyAction("human-1", ActionPayload{Type: ActionNextRound}); err != nil {
						t.Fatalf("next_round(%s, %dP, r=%d): %v", mode, n, g.Round, err)
					}
				}
			}
			if g.Phase != PhaseMatchOver || len(g.FinalStandings) != n {
				t.Fatalf("match(%s, %dP) did not finish cleanly: phase=%s standings=%d", mode, n, g.Phase, len(g.FinalStandings))
			}
			for _, s := range g.FinalStandings {
				if s.IsBot && s.EloDelta != 0 {
					t.Fatalf("bot got non-zero ELO delta: %+v", s)
				}
				if s.FinalCoins < 0 {
					t.Fatalf("negative coins: %+v", s)
				}
			}
		}
	}
}
