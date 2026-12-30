package ludo

import (
	"encoding/json"
	"strings"
	"testing"
)

func testTwoLudoPlayers() []PlayerConfig {
	return []PlayerConfig{
		{ID: "p1", SeatIndex: 0, PlayerType: PlayerTypeUser, DisplayName: "RedHero", CurrentELO: 1200},
		{ID: "p2", SeatIndex: 1, PlayerType: PlayerTypeBot, DisplayName: "GreenBot", IsBot: true, BotDifficulty: AIMedium, CurrentELO: 1180},
	}
}

func TestLudoSeatColorsAndZeroLeakProjection(t *testing.T) {
	g, err := NewGame(NewGameConfig{
		MatchID: "ludo-sec-1", Mode: ModeClassicVN, BoardTheme: ThemeRoyalWood,
		Seed: 123456789, Players: testTwoLudoPlayers(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if g.Players[0].SeatColor != ColorRed || g.Players[1].SeatColor != ColorGreen {
		t.Fatalf("2P seats must be opposite red/green, got %s/%s", g.Players[0].SeatColor, g.Players[1].SeatColor)
	}
	raw, _ := json.Marshal(g.ProjectForViewer("p1"))
	text := string(raw)
	if strings.Contains(text, "123456789") || strings.Contains(text, "rngState") {
		t.Fatalf("projection leaked seed/rngState: %s", text)
	}
}

func TestClassicVNDeployBlockingCaptureCrownLockAndTripleDoubleBust(t *testing.T) {
	g, err := NewGame(NewGameConfig{
		MatchID: "ludo-rules-1", Mode: ModeClassicVN, BoardTheme: ThemeJadeCafe,
		Seed: 77, Players: testTwoLudoPlayers(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Deploy on 1-6 + capture opponent standing on StartCell (0).
	g.Players[1].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 0, Steps: 28}
	g.Dice = []int{1, 6}
	g.DiceUsed = []bool{false, false}
	g.BonusTurnEarned = true
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)

	var deployMv *LegalMove
	for i := range g.LegalMoves {
		if g.LegalMoves[i].ActionType == MoveDeploy && g.LegalMoves[i].HorseIndex == 0 {
			cp := g.LegalMoves[i]
			deployMv = &cp
			break
		}
	}
	if deployMv == nil || !deployMv.WillCapture {
		t.Fatalf("expected deploy capture move on 1-6, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: deployMv.ID}); err != nil {
		t.Fatalf("deploy capture move: %v", err)
	}
	if g.Players[1].Horses[0].Location != LocationStable || g.Players[0].Captures != 1 {
		t.Fatalf("expected opponent kicked to stable and captures=1, got loc=%s cap=%d", g.Players[1].Horses[0].Location, g.Players[0].Captures)
	}
	// Bonus turn keeps p1 active in awaiting_roll.
	if g.CurrentTurnSeat != 0 || g.Phase != PhaseAwaitingRoll {
		t.Fatalf("expected bonus turn for p1 awaiting_roll, got seat=%d phase=%s", g.CurrentTurnSeat, g.Phase)
	}

	// 2. Strict blocking on outer track: horse at track 0 cannot jump over blocker at track 2.
	g.Players[1].Horses[1] = HorseState{Index: 1, Location: LocationTrack, TrackPos: 2, Steps: 30}
	g.Dice = []int{4, 1}
	g.DiceUsed = []bool{false, false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	for _, mv := range g.LegalMoves {
		if mv.HorseIndex == 0 && (mv.DieValue == 4 || mv.DieValue == 5) {
			t.Fatalf("strict blocking violated: horse 0 jumped over blocker at track 2 (%+v)", mv)
		}
	}

	// 3. Descending crown locks 6 -> 5 -> 4 -> 3 wins the game!
	g.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationHome, TrackPos: -1, Steps: 61, HomeRank: 6, Locked: true}
	g.Players[0].Horses[1] = HorseState{Index: 1, Location: LocationHome, TrackPos: -1, Steps: 60, HomeRank: 5, Locked: true}
	g.Players[0].Horses[2] = HorseState{Index: 2, Location: LocationHome, TrackPos: -1, Steps: 59, HomeRank: 4, Locked: true}
	g.Players[0].Horses[3] = HorseState{Index: 3, Location: LocationTrack, TrackPos: 55, Steps: 55}
	g.Players[0].HorsesFinished = 3
	g.Dice = []int{3, 2}
	g.DiceUsed = []bool{false, false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	var winMv *LegalMove
	for i := range g.LegalMoves {
		if g.LegalMoves[i].HorseIndex == 3 && g.LegalMoves[i].WillCrown && g.LegalMoves[i].TargetHomeRank == 3 {
			cp := g.LegalMoves[i]
			winMv = &cp
			break
		}
	}
	if winMv == nil {
		t.Fatalf("expected crown-locking winning move to homeRank 3, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: winMv.ID}); err != nil {
		t.Fatalf("winning crown move: %v", err)
	}
	if g.Phase != PhaseMatchOver || g.WinnerID != "p1" || g.Players[0].HorsesFinished != 4 {
		t.Fatalf("expected p1 match win with 4 crowned horses, got phase=%s winner=%s finished=%d", g.Phase, g.WinnerID, g.Players[0].HorsesFinished)
	}
}

func TestTurboArcadeBoostLuckyAndBotFullSimulation(t *testing.T) {
	// Verify Turbo Boost (+3) and Safe Star protection.
	g, err := NewGame(NewGameConfig{
		MatchID: "ludo-turbo-1", Mode: ModeTurboArcade, BoardTheme: ThemeNeonArcade,
		Seed: 42, Players: testTwoLudoPlayers(),
	})
	if err != nil {
		t.Fatal(err)
	}
	g.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 1, Steps: 1}
	g.Dice = []int{3}
	g.DiceUsed = []bool{false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	if len(g.LegalMoves) != 1 || !g.LegalMoves[0].WillBoost {
		t.Fatalf("expected boost tile move onto track 4, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: g.LegalMoves[0].ID}); err != nil {
		t.Fatal(err)
	}
	if g.Players[0].Horses[0].TrackPos != 7 || g.Players[0].Horses[0].Steps != 7 {
		t.Fatalf("expected boost +3 from 4 -> 7, got track=%d steps=%d", g.Players[0].Horses[0].TrackPos, g.Players[0].Horses[0].Steps)
	}

	// Full bot-vs-bot match completes cleanly within MaxTurnsCap.
	sim, err := NewGame(NewGameConfig{
		MatchID: "ludo-sim-1", Mode: ModeClassicVN, BoardTheme: ThemeSakuraFestival,
		Seed: 999,
		Players: []PlayerConfig{
			{ID: "b1", SeatIndex: 0, PlayerType: PlayerTypeBot, DisplayName: "Bot1", IsBot: true, BotDifficulty: AIHard},
			{ID: "b2", SeatIndex: 1, PlayerType: PlayerTypeBot, DisplayName: "Bot2", IsBot: true, BotDifficulty: AIMedium},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for steps := 0; steps < 3000 && sim.Phase != PhaseMatchOver; steps++ {
		act, ok := DecideBotAction(sim)
		if !ok {
			t.Fatalf("bot stalled at turn %d phase %s", sim.TurnNumber, sim.Phase)
		}
		if err := sim.ApplyAction(sim.CurrentTurnPlayer().ID, act); err != nil {
			t.Fatalf("bot action %+v failed: %v", act, err)
		}
	}
	if sim.Phase != PhaseMatchOver || sim.WinnerID == "" || len(sim.FinalStandings) != 2 {
		t.Fatalf("expected completed bot simulation, got phase=%s winner=%s", sim.Phase, sim.WinnerID)
	}
}

func TestSafeStarCoOccupancyShieldBlockAndTripleDoubleBust(t *testing.T) {
	// 1. Safe Star (track 6) allows co-occupancy without capturing opponent.
	g, err := NewGame(NewGameConfig{
		MatchID: "ludo-safe-1", Mode: ModeClassicVN, BoardTheme: ThemeRoyalWood,
		Seed: 10, Players: testTwoLudoPlayers(),
	})
	if err != nil {
		t.Fatal(err)
	}
	g.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 3, Steps: 3}
	g.Players[1].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 6, Steps: 34}
	g.Dice = []int{3, 2}
	g.DiceUsed = []bool{false, false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	var starMv *LegalMove
	for i := range g.LegalMoves {
		if g.LegalMoves[i].HorseIndex == 0 && g.LegalMoves[i].TargetTrack == 6 {
			cp := g.LegalMoves[i]
			starMv = &cp
			break
		}
	}
	if starMv == nil || starMv.WillCapture {
		t.Fatalf("expected non-capturing move onto safe star 6, got %+v", starMv)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: starMv.ID}); err != nil {
		t.Fatal(err)
	}
	if g.Players[1].Horses[0].Location != LocationTrack || g.Players[1].Horses[0].TrackPos != 6 {
		t.Fatalf("safe star opponent should NOT be captured: %+v", g.Players[1].Horses[0])
	}

	// 2. Shielded opponent on non-safe track tile blocks capture landing.
	g2, _ := NewGame(NewGameConfig{
		MatchID: "ludo-shield-1", Mode: ModeTurboArcade, BoardTheme: ThemeNeonArcade,
		Seed: 12, Players: testTwoLudoPlayers(),
	})
	g2.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 2, Steps: 2}
	g2.Players[1].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 5, Steps: 33, Shielded: true}
	g2.Dice = []int{3}
	g2.DiceUsed = []bool{false}
	g2.Phase = PhaseAwaitingMove
	g2.LegalMoves = ComputeLegalMoves(g2)
	if len(g2.LegalMoves) != 0 {
		t.Fatalf("expected shielded opponent at track 5 to block landing, got %+v", g2.LegalMoves)
	}

	// 3. 3rd consecutive double busts and advances turn immediately.
	// Find a deterministic seed whose first classic_vn roll is a double.
	var doubleSeed int64
	for s := int64(1); s < 500; s++ {
		probe, _ := NewGame(NewGameConfig{MatchID: "probe", Mode: ModeClassicVN, Seed: s, Players: testTwoLudoPlayers()})
		d1, d2 := probe.rollDie(), probe.rollDie()
		if d1 == d2 {
			doubleSeed = s
			break
		}
	}
	g3, _ := NewGame(NewGameConfig{MatchID: "ludo-bust-1", Mode: ModeClassicVN, Seed: doubleSeed, Players: testTwoLudoPlayers()})
	g3.ConsecutiveDoubles = 2
	if err := g3.ApplyAction("p1", ActionPayload{Action: ActionRoll}); err != nil {
		t.Fatal(err)
	}
	if g3.CurrentTurnSeat != 1 || g3.ConsecutiveDoubles != 0 || g3.Phase != PhaseAwaitingRoll {
		t.Fatalf("expected triple-double bust to advance to seat 1 awaiting_roll, got seat=%d doubles=%d phase=%s",
			g3.CurrentTurnSeat, g3.ConsecutiveDoubles, g3.Phase)
	}
	sawBust := false
	for _, ev := range g3.LastEvents {
		if ev.Type == "no_moves" && ev.Detail == "triple_double_bust" {
			sawBust = true
		}
	}
	if !sawBust {
		t.Fatalf("expected triple_double_bust event, got %+v", g3.LastEvents)
	}
}

func TestLudoEmoteAuthForfeitCleanupAndTurboShieldSafeStar(t *testing.T) {
	// 1. Unseated caller cannot send emote.
	g, err := NewGame(NewGameConfig{
		MatchID: "ludo-reg-1", Mode: ModeClassicVN, BoardTheme: ThemeRoyalWood,
		Seed: 101,
		Players: []PlayerConfig{
			{ID: "h1", SeatIndex: 0, PlayerType: PlayerTypeUser, DisplayName: "Human1", CurrentELO: 1200},
			{ID: "h2", SeatIndex: 1, PlayerType: PlayerTypeUser, DisplayName: "Human2", CurrentELO: 1200},
			{ID: "b1", SeatIndex: 2, PlayerType: PlayerTypeBot, DisplayName: "Bot1", IsBot: true, BotDifficulty: AIMedium},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyAction("intruder", ActionPayload{Action: ActionSendEmote, EmoteID: "horse"}); err != ErrNotYourTurn {
		t.Fatalf("unseated emote err = %v, want ErrNotYourTurn", err)
	}
	if g.LastEmote != nil {
		t.Fatalf("unseated emote mutated LastEmote: %+v", g.LastEmote)
	}

	// 2. Forfeit in 3P (2 humans + 1 bot): forfeited player's non-locked track horses
	// (including shielded ones) return to stable, locked home horses stay, match continues.
	g.Players[1].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 20, Steps: 6, Shielded: true}
	g.Players[1].Horses[1] = HorseState{Index: 1, Location: LocationHome, TrackPos: -1, Steps: 61, HomeRank: 6, Locked: true}
	g.Players[1].HorsesFinished = 1
	if err := g.ApplyAction("h2", ActionPayload{Action: ActionForfeit}); err != nil {
		t.Fatalf("h2 forfeit: %v", err)
	}
	if g.Phase == PhaseMatchOver {
		t.Fatalf("expected match to continue with h1 + b1 still active")
	}
	h0 := g.Players[1].Horses[0]
	if h0.Location != LocationStable || h0.TrackPos != -1 || h0.Steps != -1 || h0.Shielded {
		t.Fatalf("forfeited shielded track horse not cleared to stable: %+v", h0)
	}
	if g.Players[1].Horses[1].Location != LocationHome || !g.Players[1].Horses[1].Locked {
		t.Fatalf("forfeited locked home horse should remain locked: %+v", g.Players[1].Horses[1])
	}

	// 3. Solo human vs 2 bots: when sole human forfeits, match ends immediately
	// awarding victory to the highest-ranked active bot.
	gSolo, err := NewGame(NewGameConfig{
		MatchID: "ludo-reg-solo", Mode: ModeClassicVN, BoardTheme: ThemeJadeCafe,
		Seed: 202,
		Players: []PlayerConfig{
			{ID: "h1", SeatIndex: 0, PlayerType: PlayerTypeUser, DisplayName: "SoloHuman", CurrentELO: 1200},
			{ID: "b1", SeatIndex: 1, PlayerType: PlayerTypeBot, DisplayName: "BotA", IsBot: true, BotDifficulty: AIMedium},
			{ID: "b2", SeatIndex: 2, PlayerType: PlayerTypeBot, DisplayName: "BotB", IsBot: true, BotDifficulty: AIHard},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	gSolo.Players[2].Captures = 2
	gSolo.Players[2].Horses[0] = HorseState{Index: 0, Location: LocationHome, TrackPos: -1, Steps: 61, HomeRank: 6, Locked: true}
	gSolo.Players[2].HorsesFinished = 1
	if err := gSolo.ApplyAction("h1", ActionPayload{Action: ActionForfeit}); err != nil {
		t.Fatalf("sole human forfeit: %v", err)
	}
	if gSolo.Phase != PhaseMatchOver || gSolo.EndReason != "forfeit" || gSolo.WinnerID != "b2" {
		t.Fatalf("expected immediate forfeit finish with winner=b2, got phase=%s reason=%s winner=%s",
			gSolo.Phase, gSolo.EndReason, gSolo.WinnerID)
	}

	// 4. Turbo Boost (+3) sliding onto Safe Star (track 6) occupied by shielded opponent
	// co-occupies the safe star and stops sliding without capturing.
	gTurbo, err := NewGame(NewGameConfig{
		MatchID: "ludo-reg-turbo", Mode: ModeTurboArcade, BoardTheme: ThemeNeonArcade,
		Seed: 303, Players: testTwoLudoPlayers(),
	})
	if err != nil {
		t.Fatal(err)
	}
	gTurbo.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 2, Steps: 2}
	gTurbo.Players[1].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 6, Steps: 34, Shielded: true}
	gTurbo.Dice = []int{2}
	gTurbo.DiceUsed = []bool{false}
	gTurbo.Phase = PhaseAwaitingMove
	gTurbo.LegalMoves = ComputeLegalMoves(gTurbo)
	if len(gTurbo.LegalMoves) != 1 || !gTurbo.LegalMoves[0].WillBoost {
		t.Fatalf("expected boost tile landing on track 4, got %+v", gTurbo.LegalMoves)
	}
	if err := gTurbo.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: gTurbo.LegalMoves[0].ID}); err != nil {
		t.Fatalf("turbo boost onto safe star: %v", err)
	}
	if gTurbo.Players[0].Horses[0].TrackPos != 6 || gTurbo.Players[0].Horses[0].Steps != 6 {
		t.Fatalf("expected horse to slide onto safe star 6 and stop, got track=%d steps=%d",
			gTurbo.Players[0].Horses[0].TrackPos, gTurbo.Players[0].Horses[0].Steps)
	}
	if gTurbo.Players[1].Horses[0].Location != LocationTrack || gTurbo.Players[1].Horses[0].TrackPos != 6 || !gTurbo.Players[1].Horses[0].Shielded {
		t.Fatalf("shielded opponent on safe star should remain untouched: %+v", gTurbo.Players[1].Horses[0])
	}
}
