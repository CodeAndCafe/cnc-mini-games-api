package monopoly

import "testing"

func TestBotNeverInitiatesUnsolicitedTradeToHumansAndRespectsCooldown(t *testing.T) {
	g, err := NewGame("no-auto-trade", ModeSoloAI, GameRulesConfig{}, BotHard, []PlayerConfig{
		{ID: "human1", PlayerType: PlayerTypeUser, DisplayName: "Human", TokenID: TokenDragon},
		{ID: "bot1", PlayerType: PlayerTypeBot, DisplayName: "Bot Hard", TokenID: TokenCoffee, BotDifficulty: BotHard},
		{ID: "bot2", PlayerType: PlayerTypeBot, DisplayName: "Bot Med", TokenID: TokenLotus, BotDifficulty: BotMedium},
	}, 42, func() (int, int) { return 2, 3 })
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	// Give bot1 1 of 2 Brown tiles (1) and human1 the missing Brown tile (3).
	// Give bot1 plenty of cash. Historically this triggered ActionProposeTrade on EVERY bot1 turn!
	g.Properties[1].OwnerID = "bot1"
	g.Properties[3].OwnerID = "human1"
	g.Properties[37].OwnerID = "bot2"
	g.Properties[39].OwnerID = "human1"

	// Force bot1's pre-roll turn across 5 simulated turns: MUST NEVER propose an unsolicited trade!
	for turn := 1; turn <= 5; turn++ {
		_, b1Idx := g.findPlayer("bot1")
		g.CurrentPlayerIdx = b1Idx
		g.Phase = PhasePreRoll
		g.TurnNumber = turn
		g.PendingTrade = nil
		actorID, act, ok := g.DecideBotAction()
		if !ok || actorID != "bot1" {
			t.Fatalf("turn %d: expected bot1 action, got ok=%v actor=%s", turn, ok, actorID)
		}
		if act.Type == ActionProposeTrade {
			t.Fatalf("turn %d: bot MUST NOT initiate unsolicited trade in DecideBotAction: %+v", turn, act)
		}
	}

	// Direct helper botProposeStrategicTrade:
	// 1. NEVER targets a human player.
	bot1, _ := g.findPlayer("bot1")
	g.TurnNumber = 20
	if act, ok := g.botProposeStrategicTrade(bot1); ok {
		t.Fatalf("botProposeStrategicTrade must never target human owner, got %+v", act)
	}

	// 2. When another bot owns the missing tile: respects takeover guard, >=8 turn cooldown, and rejection memory!
	g.Properties[3].OwnerID = "bot2"
	bot1.IsBotTakeover = true
	if act, ok := g.botProposeStrategicTrade(bot1); ok {
		t.Fatalf("temporary disconnect-takeover bot must never propose trade, got %+v", act)
	}
	bot1.IsBotTakeover = false
	act, ok := g.botProposeStrategicTrade(bot1)
	if !ok || act.Type != ActionProposeTrade || act.ToPlayerID != "bot2" {
		t.Fatalf("expected bot-to-bot helper trade offer, got ok=%v act=%+v", ok, act)
	}
	// Within 8-turn cooldown -> blocked!
	g.TurnNumber = 25
	if _, ok := g.botProposeStrategicTrade(bot1); ok {
		t.Fatal("expected botProposeStrategicTrade blocked inside 8-turn cooldown")
	}
	// After cooldown, execute proposal + reject -> rejection memory permanently blocks repeating same (target, tile)!
	g.TurnNumber = 30
	if _, err := g.ProposeTrade("bot1", act); err != nil {
		t.Fatalf("ProposeTrade: %v", err)
	}
	if _, err := g.RejectTrade("bot2"); err != nil {
		t.Fatalf("RejectTrade: %v", err)
	}
	g.TurnNumber = 45
	if _, ok := g.botProposeStrategicTrade(bot1); ok {
		t.Fatal("expected botProposeStrategicTrade to respect rejected (target, tile) memory")
	}

	// 3. Human-initiated trade to a bot IS still evaluated and responded to by StepAI!
	_, hIdx := g.findPlayer("human1")
	g.CurrentPlayerIdx = hIdx
	g.Phase = PhasePreRoll
	g.PendingTrade = nil
	if _, err := g.ApplyAction("human1", ActionPayload{
		Type: ActionProposeTrade, ToPlayerID: "bot1", OfferCash: 3000, RequestTileIDs: []int{1},
	}); err != nil {
		t.Fatalf("human ProposeTrade failed: %v", err)
	}
	ev, acted, err := g.StepAI()
	if err != nil || !acted || ev == nil || (ev.Type != "trade_accepted" && ev.Type != "trade_rejected") {
		t.Fatalf("expected bot to evaluate human-initiated trade, got acted=%v ev=%+v err=%v", acted, ev, err)
	}
}

func TestStalePendingTradeClearedOnRollAndTurnAdvanceAndStableIDs(t *testing.T) {
	g, err := NewGame("clear-trade-ids", ModeOnline, GameRulesConfig{}, BotMedium, []PlayerConfig{
		{ID: "p1", PlayerType: PlayerTypeUser, DisplayName: "P1", TokenID: TokenDragon},
		{ID: "p2", PlayerType: PlayerTypeUser, DisplayName: "P2", TokenID: TokenLotus},
	}, 99, func() (int, int) { return 1, 2 })
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	// Put p1 first in turn order for deterministic testing.
	_, p1Idx := g.findPlayer("p1")
	g.CurrentPlayerIdx = p1Idx
	g.Phase = PhasePreRoll

	// 1. Stale PendingTrade cleared on RollDice + HasRolledThisTurn flips true.
	if _, err := g.ApplyAction("p1", ActionPayload{
		Type: ActionProposeTrade, ToPlayerID: "p2", OfferCash: 100, RequestCash: 50,
	}); err != nil {
		t.Fatalf("ProposeTrade: %v", err)
	}
	if g.PendingTrade == nil || g.PendingTrade.CreatedAt == "" {
		t.Fatalf("expected PendingTrade with CreatedAt timestamp, got %+v", g.PendingTrade)
	}
	if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionRollDice}); err != nil {
		t.Fatalf("RollDice: %v", err)
	}
	if g.PendingTrade != nil || !g.HasRolledThisTurn {
		t.Fatalf("expected RollDice to clear PendingTrade and set HasRolledThisTurn=true, trade=%+v rolled=%v",
			g.PendingTrade, g.HasRolledThisTurn)
	}

	// 2. Stable Auction.ID and Auction.StartedAt across bids!
	if g.Phase == PhaseBuyOrAuction {
		if _, err := g.ApplyAction("p1", ActionPayload{Type: ActionDeclineProperty}); err != nil {
			t.Fatalf("DeclineProperty: %v", err)
		}
	} else {
		g.startAuction(1, "declined_purchase", nil, PhasePostRoll)
	}
	if g.Auction == nil || g.Auction.ID == "" || g.Auction.StartedAt == "" {
		t.Fatalf("expected Auction with stable ID and StartedAt, got %+v", g.Auction)
	}
	initialAucID := g.Auction.ID
	initialAucStart := g.Auction.StartedAt
	bidder := g.Auction.CurrentBidderID
	if _, err := g.ApplyAction(bidder, ActionPayload{Type: ActionAuctionBid, Amount: 20}); err != nil {
		t.Fatalf("AuctionBid: %v", err)
	}
	if g.Auction.ID != initialAucID || g.Auction.StartedAt != initialAucStart {
		t.Fatalf("Auction ID/StartedAt mutated after bid: id %q->%q start %q->%q",
			initialAucID, g.Auction.ID, initialAucStart, g.Auction.StartedAt)
	}
	// Pass remaining bidder to finish auction.
	if _, err := g.ApplyAction(g.Auction.CurrentBidderID, ActionPayload{Type: ActionAuctionPass}); err != nil {
		t.Fatalf("AuctionPass: %v", err)
	}

	// 3. Stale PendingTrade cleared inside advanceToNextPlayer + HasRolledThisTurn reset false.
	g.PendingTrade = &TradeOffer{ID: "stale-tr", FromPlayerID: "p1", ToPlayerID: "p2", OfferCash: 50, Status: "pending"}
	g.advanceToNextPlayer()
	if g.PendingTrade != nil || g.HasRolledThisTurn {
		t.Fatalf("expected advanceToNextPlayer to clear PendingTrade and reset HasRolledThisTurn, trade=%+v rolled=%v",
			g.PendingTrade, g.HasRolledThisTurn)
	}
	if len(g.Events) == 0 || g.Events[0].Timestamp == "" {
		t.Fatalf("expected GameEvent.Timestamp populated, got %+v", g.Events)
	}
}
