package monopoly

import (
	"errors"
	"testing"
)

func TestVisitUpgradeSequentialVisits1To7AndAliases(t *testing.T) {
	rules := GameRulesConfig{VisitUpgrade: true}
	if rules.RuleMode() != RuleHouse {
		t.Fatalf("expected RuleHouse when VisitUpgrade is true, got %s", rules.RuleMode())
	}
	g := newDeterministicGame(t, 2, rules)
	g.Players[0].Cash = 20000

	// Visit #1: roll to unowned tile 1 -> buy -> Houses=0, OwnerVisits=1, NO immediate build allowed.
	g.Players[0].Position = 38
	g.SetDiceRoller(queuedDice([2]int{1, 2})) // 38+3 -> tile 1 (passes GO +2000)
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionRollDice}); err != nil {
		t.Fatalf("visit 1 roll: %v", err)
	}
	if g.Phase != PhaseBuyOrAuction {
		t.Fatalf("expected PhaseBuyOrAuction on visit 1, got %s", g.Phase)
	}
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionBuyProperty}); err != nil {
		t.Fatalf("visit 1 buy: %v", err)
	}
	if g.Properties[1].OwnerID != "p1" || g.Properties[1].Houses != 0 || g.Properties[1].OwnerVisits != 1 || g.Phase != PhasePostRoll {
		t.Fatalf("after visit 1 buy: prop=%+v phase=%s", g.Properties[1], g.Phase)
	}
	// Remote/manual build must be rejected even if player owns full color monopoly!
	g.Properties[3].OwnerID = "p1"
	g.Properties[3].OwnerVisits = 1
	t1 := 1
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionBuildHouse, TileID: &t1}); !errors.Is(err, ErrVisitUpgradeOnly) {
		t.Fatalf("expected ErrVisitUpgradeOnly outside PhaseVisitUpgrade, got %v", err)
	}
	// Remove tile 3 ownership to verify NO monopoly is required on subsequent revisits!
	g.Properties[3].OwnerID = ""
	g.Properties[3].OwnerVisits = 0

	// Visits #2..#6: each landing on tile 1 upgrades strictly +1 (0->1->2->3->4->5 Hotel).
	for visit := 2; visit <= 6; visit++ {
		g.Phase = PhasePreRoll
		g.HasExtraRoll = false
		g.ConsecutiveDoubles = 0
		g.Players[0].Position = 38
		g.SetDiceRoller(queuedDice([2]int{1, 2})) // tile 1
		if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionRollDice}); err != nil {
			t.Fatalf("visit %d roll: %v", visit, err)
		}
		if g.Phase != PhaseVisitUpgrade || g.PendingUpgradeTileID == nil || *g.PendingUpgradeTileID != 1 {
			t.Fatalf("visit %d expected PhaseVisitUpgrade on tile 1, got phase=%s pending=%v", visit, g.Phase, g.PendingUpgradeTileID)
		}
		if g.Properties[1].OwnerVisits != visit {
			t.Fatalf("visit %d ownerVisits=%d want %d", visit, g.Properties[1].OwnerVisits, visit)
		}
		// Wrong tile must be rejected during PhaseVisitUpgrade.
		t3 := 3
		if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionBuildHouse, TileID: &t3}); !errors.Is(err, ErrVisitUpgradeOnly) {
			t.Fatalf("visit %d wrong tile build expected ErrVisitUpgradeOnly, got %v", visit, err)
		}
		// Trade must be blocked while upgrade prompt is active.
		if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionProposeTrade, ToPlayerID: "p2", OfferCash: 100}); !errors.Is(err, ErrInvalidPhase) {
			t.Fatalf("visit %d trade expected ErrInvalidPhase, got %v", visit, err)
		}

		cashBefore := g.Players[0].Cash
		// Exercise build_house alias on visit 3 and canonical upgrade_property on all other visits.
		if visit == 3 {
			if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionBuildHouse, TileID: &t1}); err != nil {
				t.Fatalf("visit %d build_house alias failed: %v", visit, err)
			}
		} else {
			if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionUpgradeProperty}); err != nil {
				t.Fatalf("visit %d upgrade_property failed: %v", visit, err)
			}
		}
		wantHouses := visit - 1
		if g.Properties[1].Houses != wantHouses || g.PendingUpgradeTileID != nil || g.Phase != PhasePostRoll {
			t.Fatalf("after visit %d upgrade: houses=%d want=%d pending=%v phase=%s", visit, g.Properties[1].Houses, wantHouses, g.PendingUpgradeTileID, g.Phase)
		}
		if g.Players[0].Cash != cashBefore-VietnamBoard[1].HouseCost {
			t.Fatalf("visit %d cash delta=%d want %d", visit, cashBefore-g.Players[0].Cash, VietnamBoard[1].HouseCost)
		}
		// Cannot build a second time on the same visit!
		if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionBuildHouse, TileID: &t1}); !errors.Is(err, ErrVisitUpgradeOnly) {
			t.Fatalf("visit %d second build must fail with ErrVisitUpgradeOnly, got %v", visit, err)
		}
		assertInvariants(t, g)
	}
	if g.BankHotels != MaxBankHotels-1 || g.BankHouses != MaxBankHouses {
		t.Fatalf("after hotel upgrade: bankHouses=%d bankHotels=%d", g.BankHouses, g.BankHotels)
	}

	// Visit #7 (already Hotel): increments OwnerVisits to 7, skips PhaseVisitUpgrade cleanly!
	g.Phase = PhasePreRoll
	g.Players[0].Position = 38
	g.SetDiceRoller(queuedDice([2]int{1, 2}))
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionRollDice}); err != nil {
		t.Fatalf("visit 7 roll: %v", err)
	}
	if g.Phase != PhasePostRoll || g.PendingUpgradeTileID != nil || g.Properties[1].OwnerVisits != 7 {
		t.Fatalf("visit 7 on Hotel should skip upgrade_decision: phase=%s pending=%v visits=%d", g.Phase, g.PendingUpgradeTileID, g.Properties[1].OwnerVisits)
	}
	assertInvariants(t, g)
}

func TestVisitUpgradeDoublesAndSkipAliasesAndIneligibleSkip(t *testing.T) {
	g := newDeterministicGame(t, 2, GameRulesConfig{VisitUpgrade: true})
	g.Properties[6].OwnerID = "p1"
	g.Properties[6].OwnerVisits = 1

	// 1. Doubles landing on own tile 6 -> PhaseVisitUpgrade -> Upgrade -> PhasePreRoll (extra roll preserved!).
	g.Players[0].Position = 0
	g.SetDiceRoller(queuedDice([2]int{3, 3})) // doubles -> tile 6
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionRollDice}); err != nil {
		t.Fatalf("doubles roll: %v", err)
	}
	if g.Phase != PhaseVisitUpgrade || !g.HasExtraRoll || g.PendingUpgradeTileID == nil || *g.PendingUpgradeTileID != 6 {
		t.Fatalf("doubles landing expected PhaseVisitUpgrade with HasExtraRoll: phase=%s extra=%v pending=%v", g.Phase, g.HasExtraRoll, g.PendingUpgradeTileID)
	}
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionUpgradeProperty}); err != nil {
		t.Fatalf("upgrade after doubles: %v", err)
	}
	if g.Phase != PhasePreRoll || !g.HasExtraRoll || g.Properties[6].Houses != 1 {
		t.Fatalf("after doubles upgrade expected PhasePreRoll with extra roll: phase=%s extra=%v houses=%d", g.Phase, g.HasExtraRoll, g.Properties[6].Houses)
	}

	// 2. Doubles landing + SkipUpgrade -> PhasePreRoll (extra roll preserved!).
	g.Players[0].Position = 2
	g.SetDiceRoller(queuedDice([2]int{2, 2})) // doubles -> tile 6 again
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionRollDice}); err != nil {
		t.Fatalf("2nd doubles roll: %v", err)
	}
	if g.Phase != PhaseVisitUpgrade {
		t.Fatalf("expected PhaseVisitUpgrade, got %s", g.Phase)
	}
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionSkipUpgrade}); err != nil {
		t.Fatalf("skip upgrade failed: %v", err)
	}
	if g.Phase != PhasePreRoll || !g.HasExtraRoll || g.Properties[6].Houses != 1 || g.PendingUpgradeTileID != nil {
		t.Fatalf("after doubles skip: phase=%s extra=%v houses=%d pending=%v", g.Phase, g.HasExtraRoll, g.Properties[6].Houses, g.PendingUpgradeTileID)
	}

	// 3. Test decline_property & end_turn aliases in PhaseVisitUpgrade.
	for _, alias := range []ActionType{ActionDeclineProperty, ActionEndTurn} {
		g.Phase = PhasePreRoll
		g.HasExtraRoll = false
		g.ConsecutiveDoubles = 0
		g.Players[0].Position = 3
		g.SetDiceRoller(queuedDice([2]int{1, 2})) // non-doubles -> tile 6
		if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionRollDice}); err != nil {
			t.Fatalf("roll for alias %s: %v", alias, err)
		}
		if _, err := g.ApplyAction("p1", ActionPayload{Type: alias}); err != nil {
			t.Fatalf("alias %s in PhaseVisitUpgrade failed: %v", alias, err)
		}
		if g.Phase != PhasePostRoll || g.PendingUpgradeTileID != nil {
			t.Fatalf("after alias %s: phase=%s pending=%v", alias, g.Phase, g.PendingUpgradeTileID)
		}
	}

	// 4. Ineligible landings: insufficient cash, mortgaged, bank supply exhausted -> skip cleanly without PhaseVisitUpgrade.
	g.Phase = PhasePreRoll
	g.Players[0].Cash = 100 // < 500 HouseCost
	g.Players[0].Position = 3
	g.SetDiceRoller(queuedDice([2]int{1, 2}))
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionRollDice}); err != nil {
		t.Fatalf("low cash roll: %v", err)
	}
	if g.Phase != PhasePostRoll || g.PendingUpgradeTileID != nil {
		t.Fatalf("low cash should skip PhaseVisitUpgrade, got phase=%s pending=%v", g.Phase, g.PendingUpgradeTileID)
	}

	g.Phase = PhasePreRoll
	g.Players[0].Cash = 5000
	g.Properties[8].OwnerID = "p1"
	g.Properties[8].Mortgaged = true
	g.Players[0].Position = 5
	g.SetDiceRoller(queuedDice([2]int{1, 2})) // tile 8
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionRollDice}); err != nil {
		t.Fatalf("mortgaged roll: %v", err)
	}
	if g.Phase != PhasePostRoll || g.PendingUpgradeTileID != nil {
		t.Fatalf("mortgaged tile should skip PhaseVisitUpgrade, got phase=%s", g.Phase)
	}
}

func TestVisitUpgradePerTileSellShortageMortgageTradeAndOwnershipVisits(t *testing.T) {
	g := newDeterministicGame(t, 2, GameRulesConfig{VisitUpgrade: true})
	// P1 owns tile 1 (Hotel = 5), P2 owns sibling tile 3 (0 houses -> later 2 houses).
	g.Properties[1].OwnerID = "p1"
	g.Properties[1].Houses = 5
	g.Properties[1].OwnerVisits = 6
	g.BankHotels--
	g.Properties[3].OwnerID = "p2"
	g.Properties[3].Houses = 0
	g.Properties[3].OwnerVisits = 1

	// 1. P2 can mortgage tile 3 even though P1 has a Hotel on sibling tile 1!
	g.CurrentPlayerIdx = 1
	g.Phase = PhasePreRoll
	t3 := 3
	if _, err := g.ApplyAction("p2", ActionPayload{Type: ActionMortgage, TileID: &t3}); err != nil {
		t.Fatalf("P2 mortgage tile 3 under VisitUpgrade failed: %v", err)
	}
	if !g.Properties[3].Mortgaged {
		t.Fatal("expected tile 3 mortgaged")
	}
	if _, err := g.ApplyAction("p2", ActionPayload{Type: ActionUnmortgage, TileID: &t3}); err != nil {
		t.Fatalf("P2 unmortgage tile 3 failed: %v", err)
	}

	// 2. P2 can trade tile 3 (0 houses) even though sibling tile 1 has a Hotel!
	//    And trading resets OwnerVisits=1 on transferred tile.
	g.Properties[3].OwnerVisits = 4
	if _, err := g.ApplyAction("p2", ActionPayload{
		Type: ActionProposeTrade, ToPlayerID: "p1", OfferTileIDs: []int{3}, RequestCash: 500,
	}); err != nil {
		t.Fatalf("P2 propose trade tile 3 under VisitUpgrade failed: %v", err)
	}
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionAcceptTrade}); err != nil {
		t.Fatalf("P1 accept trade failed: %v", err)
	}
	if g.Properties[3].OwnerID != "p1" || g.Properties[3].OwnerVisits != 1 {
		t.Fatalf("after trade expected p1 ownerVisits=1, got %+v", g.Properties[3])
	}
	// Trading tile 1 (still has Hotel) MUST still be blocked!
	if _, err := g.ApplyAction("p1", ActionPayload{
		Type: ActionProposeTrade, ToPlayerID: "p2", OfferTileIDs: []int{1}, RequestCash: 500,
	}); !errors.Is(err, ErrGroupHasBuildings) {
		t.Fatalf("expected ErrGroupHasBuildings trading tile with Hotel, got %v", err)
	}

	// 3. Per-tile selling & hotel bank-shortage downgrade NEVER mutate sibling tiles!
	g.Properties[3].OwnerID = "p2"
	g.Properties[3].Houses = 2
	g.BankHouses -= 2
	// P2 sells 1 house on tile 3 (2 -> 1) even though sibling tile 1 has 5!
	if _, err := g.ApplyAction("p2", ActionPayload{Type: ActionSellHouse, TileID: &t3}); err != nil {
		t.Fatalf("P2 per-tile sell house failed: %v", err)
	}
	if g.Properties[3].Houses != 1 || g.Properties[1].Houses != 5 {
		t.Fatalf("after P2 sell: tile3=%d tile1=%d", g.Properties[3].Houses, g.Properties[1].Houses)
	}

	// P1 downgrades Hotel on tile 1 under bank house shortage (only 2 BankHouses left!).
	// Put remaining bank houses on unrelated tile 6 so global conservation stays exact.
	extra := g.BankHouses - 2
	g.Properties[6].OwnerID = "p2"
	g.Properties[6].Houses = 4
	g.Properties[8].OwnerID = "p2"
	g.Properties[8].Houses = 4
	g.Properties[9].OwnerID = "p2"
	g.Properties[9].Houses = 4
	g.Properties[11].OwnerID = "p2"
	g.Properties[11].Houses = 4
	g.Properties[13].OwnerID = "p2"
	g.Properties[13].Houses = 4
	g.Properties[14].OwnerID = "p2"
	g.Properties[14].Houses = 4
	g.Properties[16].OwnerID = "p2"
	g.Properties[16].Houses = 4
	g.Properties[18].OwnerID = "p2"
	g.Properties[18].Houses = extra - 28
	g.BankHouses = 2
	assertInvariants(t, g)

	g.CurrentPlayerIdx = 0
	p1CashBefore := g.Players[0].Cash
	t1 := 1
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionSellHouse, TileID: &t1}); err != nil {
		t.Fatalf("P1 per-tile shortage hotel sell failed: %v", err)
	}
	// Tile 1 drops 5 -> 2 (takes 2 bank houses, returns 1 hotel, refunds 3 * 250 = 750K); sibling tile 3 UNTOUCHED (stays 1)!
	if g.Properties[1].Houses != 2 || g.Properties[3].Houses != 1 || g.BankHouses != 0 || g.BankHotels != MaxBankHotels {
		t.Fatalf("shortage downgrade mismatch: t1=%d t3=%d bankH=%d bankHt=%d", g.Properties[1].Houses, g.Properties[3].Houses, g.BankHouses, g.BankHotels)
	}
	if g.Players[0].Cash != p1CashBefore+750 {
		t.Fatalf("shortage downgrade refund=%d want 750", g.Players[0].Cash-p1CashBefore)
	}
	assertInvariants(t, g)

	// 4. Auction win sets OwnerVisits=1; player-creditor bankruptcy sets OwnerVisits=1; bank bankruptcy resets OwnerVisits=0.
	g3 := newDeterministicGame(t, 3, GameRulesConfig{VisitUpgrade: true})
	t6 := 6
	g3.Phase = PhaseBuyOrAuction
	g3.PendingBuyTileID = &t6
	if _, err := g3.ApplyAction("p1", ActionPayload{Type: ActionDeclineProperty}); err != nil {
		t.Fatalf("decline 6: %v", err)
	}
	if _, err := g3.ApplyAction("p1", ActionPayload{Type: ActionAuctionPass}); err != nil {
		t.Fatalf("p1 pass: %v", err)
	}
	if _, err := g3.ApplyAction("p2", ActionPayload{Type: ActionAuctionBid, Amount: 200}); err != nil {
		t.Fatalf("p2 bid: %v", err)
	}
	if _, err := g3.ApplyAction("p3", ActionPayload{Type: ActionAuctionPass}); err != nil {
		t.Fatalf("p3 pass: %v", err)
	}
	if g3.Properties[6].OwnerID != "p2" || g3.Properties[6].OwnerVisits != 1 {
		t.Fatalf("auction winner expected OwnerVisits=1, got %+v", g3.Properties[6])
	}

	g3.Properties[6].OwnerVisits = 4
	g3.Players[1].Cash = 50
	g3.enqueueDebt(PendingDebt{DebtorID: "p2", CreditorID: "p3", Amount: 5000, Reason: "Rent", NextPhase: PhasePostRoll})
	if _, err := g3.ApplyAction("p2", ActionPayload{Type: ActionDeclareBankruptcy}); err != nil {
		t.Fatalf("p2 bankruptcy to p3: %v", err)
	}
	if g3.Properties[6].OwnerID != "p3" || g3.Properties[6].OwnerVisits != 1 {
		t.Fatalf("bankruptcy creditor transfer expected OwnerVisits=1, got %+v", g3.Properties[6])
	}

	g3.Properties[6].OwnerVisits = 5
	g3.Players[2].Cash = 50
	g3.enqueueDebt(PendingDebt{DebtorID: "p3", CreditorID: "", Amount: 5000, Reason: "Tax", NextPhase: PhasePostRoll})
	if _, err := g3.ApplyAction("p3", ActionPayload{Type: ActionDeclareBankruptcy}); err != nil {
		t.Fatalf("p3 bankruptcy to bank: %v", err)
	}
	if g3.Properties[6].OwnerID != "" || g3.Properties[6].OwnerVisits != 0 {
		t.Fatalf("bank bankruptcy expected OwnerVisits=0, got %+v", g3.Properties[6])
	}
	assertInvariants(t, g3)
}

func TestVisitUpgradeBotAIAndAFKTakeoverAndPacingComparison(t *testing.T) {
	// 1. Bot upgrades when above reserve, skips when low cash, and AFK takeover always skips.
	g := newDeterministicGame(t, 2, GameRulesConfig{VisitUpgrade: true})
	g.Players[0].PlayerType = PlayerTypeBot
	g.Players[0].BotDifficulty = BotHard
	g.Properties[16].OwnerID = "p1"
	g.Properties[16].OwnerVisits = 2
	t16 := 16
	g.Phase = PhaseVisitUpgrade
	g.PendingUpgradeTileID = &t16

	g.Players[0].Cash = 5000
	_, act1, ok1 := g.DecideBotAction()
	if !ok1 || act1.Type != ActionUpgradeProperty {
		t.Fatalf("rich bot should upgrade, got ok=%v act=%+v", ok1, act1)
	}

	g.Players[0].Cash = 1200 // 1200 - 1000 < 800 reserve -> skip!
	_, act2, ok2 := g.DecideBotAction()
	if !ok2 || act2.Type != ActionSkipUpgrade {
		t.Fatalf("low-cash bot should skip upgrade, got ok=%v act=%+v", ok2, act2)
	}

	g.Players[0].Cash = 5000
	g.Players[0].IsBotTakeover = true // AFK human takeover -> skip!
	_, act3, ok3 := g.DecideBotAction()
	if !ok3 || act3.Type != ActionSkipUpgrade {
		t.Fatalf("AFK takeover bot should skip upgrade, got ok=%v act=%+v", ok3, act3)
	}

	// 2. Full 2P & 3P AI match pacing comparison: Rebalanced Classic vs Rebalanced + VisitUpgrade.
	runBatch := func(playerCount int, visitUpgrade bool) (avgTurns float64, finishedNaturally int) {
		const trials = 40
		totalTurns := 0
		diffs := []BotDifficulty{BotHard, BotMedium, BotHard}
		for i := 0; i < trials; i++ {
			cfgs := make([]PlayerConfig, playerCount)
			for s := 0; s < playerCount; s++ {
				cfgs[s] = PlayerConfig{
					ID:            "b" + string(rune('1'+s)),
					PlayerType:    PlayerTypeBot,
					DisplayName:   "Bot " + string(rune('1'+s)),
					TokenID:       DefaultTokenForSeat(s),
					BotDifficulty: diffs[s%len(diffs)],
				}
			}
			sim, err := NewGame("sim", ModeSoloAI, GameRulesConfig{VisitUpgrade: visitUpgrade}, BotHard, cfgs, uint64(50001+i*997), nil)
			if err != nil {
				t.Fatalf("NewGame sim %d failed: %v", i, err)
			}
			steps := 0
			for sim.Phase != PhaseGameOver && steps < 4000 {
				_, acted, stepErr := sim.StepAI()
				if stepErr != nil || !acted {
					t.Fatalf("sim p=%d visitUpgrade=%v trial %d step %d failed: acted=%v err=%v", playerCount, visitUpgrade, i, steps, acted, stepErr)
				}
				steps++
				if sim.TurnNumber >= 400 {
					sim.finishGame("cap")
					break
				}
			}
			if sim.EndReason != "cap" {
				finishedNaturally++
			}
			totalTurns += sim.TurnNumber
			assertInvariants(t, sim)
		}
		return float64(totalTurns) / float64(trials), finishedNaturally
	}

	off2Avg, off2Fin := runBatch(2, false)
	vu2Avg, vu2Fin := runBatch(2, true)
	off3Avg, off3Fin := runBatch(3, false)
	vu3Avg, vu3Fin := runBatch(3, true)
	t.Logf("Pacing 2P AI (40 games): Classic avg=%.1f turns (%d/40 natural) | VisitUpgrade avg=%.1f turns (%d/40 natural)", off2Avg, off2Fin, vu2Avg, vu2Fin)
	t.Logf("Pacing 3P AI (40 games): Classic avg=%.1f turns (%d/40 natural) | VisitUpgrade avg=%.1f turns (%d/40 natural)", off3Avg, off3Fin, vu3Avg, vu3Fin)
	if vu3Fin < 30 || vu3Avg > 300 || vu2Fin < 30 || vu2Avg > 250 {
		t.Fatalf("expected VisitUpgrade matches to conclude crisply: 2P avg=%.1f (%d/40), 3P avg=%.1f (%d/40)", vu2Avg, vu2Fin, vu3Avg, vu3Fin)
	}
}
