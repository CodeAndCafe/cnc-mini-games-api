package ludo

import (
	"encoding/json"
	"strings"
	"testing"
)

func testTwoLudoPlayers() []PlayerConfig {
	return []PlayerConfig{
		{ID: "p1", SeatIndex: 0, PlayerType: PlayerTypeUser, DisplayName: "RedHero", CurrentELO: 1200},
		{ID: "p2", SeatIndex: 1, PlayerType: PlayerTypeBot, DisplayName: "YellowBot", IsBot: true, BotDifficulty: AIMedium, CurrentELO: 1180},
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
	if g.Players[0].SeatColor != ColorRed || g.Players[1].SeatColor != ColorYellow {
		t.Fatalf("2P seats must be canonical opposite red/yellow, got %s/%s", g.Players[0].SeatColor, g.Players[1].SeatColor)
	}
	if g.Players[0].StartCell != 0 || g.Players[1].StartCell != 28 {
		t.Fatalf("2P opposite start cells must be 0/28, got %d/%d", g.Players[0].StartCell, g.Players[1].StartCell)
	}
	// Verify canonical Vietnamese CCW quadrant order: Red(0) -> Blue(14) -> Yellow(28) -> Green(42)
	want4 := []struct {
		color SeatColor
		start int
		gate  int
	}{
		{ColorRed, 0, 55},
		{ColorBlue, 14, 13},
		{ColorYellow, 28, 27},
		{ColorGreen, 42, 41},
	}
	got4 := SeatColorsForCount(4)
	for i, w := range want4 {
		if got4[i] != w.color || StartCellForColor(w.color) != w.start || HomeEntryCellForColor(w.color) != w.gate {
			t.Fatalf("CCW seat %d mismatch: got color=%s start=%d gate=%d, want %+v",
				i, got4[i], StartCellForColor(w.color), HomeEntryCellForColor(w.color), w)
		}
	}
	got3 := SeatColorsForCount(3)
	if len(got3) != 3 || got3[0] != ColorRed || got3[1] != ColorBlue || got3[2] != ColorYellow {
		t.Fatalf("3P CCW seats must be red/blue/yellow, got %v", got3)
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

	// 2. Pass-Through Sweep Kick on outer track: horse at track 0 sweeps over opponent at track 2 and kicks them!
	g.Players[1].Horses[1] = HorseState{Index: 1, Location: LocationTrack, TrackPos: 2, Steps: 30}
	g.Dice = []int{4, 1}
	g.DiceUsed = []bool{false, false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	var sweepMv *LegalMove
	for i := range g.LegalMoves {
		if g.LegalMoves[i].HorseIndex == 0 && g.LegalMoves[i].DieValue == 4 && g.LegalMoves[i].ActionType == MoveDie {
			cp := g.LegalMoves[i]
			sweepMv = &cp
			break
		}
	}
	if sweepMv == nil || !sweepMv.WillCapture || len(sweepMv.CaptureTargets) != 1 || sweepMv.CaptureTargets[0].TrackPos != 2 {
		t.Fatalf("expected pass-through sweep kick move across track 2, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: sweepMv.ID}); err != nil {
		t.Fatalf("pass-through sweep move: %v", err)
	}
	if g.Players[1].Horses[1].Location != LocationStable || g.Players[0].Captures != 2 || !g.BonusTurnEarned {
		t.Fatalf("expected opponent at track 2 kicked to stable + bonus turn, got loc=%s cap=%d bonus=%v",
			g.Players[1].Horses[1].Location, g.Players[0].Captures, g.BonusTurnEarned)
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

	// 4. Turbo Boost (+3) from track 4 sweeps past Safe Star (track 6, shielded opponent untouched)
	// and kicks unshielded opponents along non-Safe-Star boost cells (track 5 & 7)!
	gTurbo, err := NewGame(NewGameConfig{
		MatchID: "ludo-reg-turbo", Mode: ModeTurboArcade, BoardTheme: ThemeNeonArcade,
		Seed: 303, Players: testTwoLudoPlayers(),
	})
	if err != nil {
		t.Fatal(err)
	}
	gTurbo.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 2, Steps: 2}
	gTurbo.Players[1].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 6, Steps: 34, Shielded: true}
	gTurbo.Players[1].Horses[1] = HorseState{Index: 1, Location: LocationTrack, TrackPos: 5, Steps: 33}
	gTurbo.Players[1].Horses[2] = HorseState{Index: 2, Location: LocationTrack, TrackPos: 7, Steps: 35}
	gTurbo.Dice = []int{2}
	gTurbo.DiceUsed = []bool{false}
	gTurbo.Phase = PhaseAwaitingMove
	gTurbo.LegalMoves = ComputeLegalMoves(gTurbo)
	if len(gTurbo.LegalMoves) != 1 || !gTurbo.LegalMoves[0].WillBoost {
		t.Fatalf("expected boost tile landing on track 4, got %+v", gTurbo.LegalMoves)
	}
	if err := gTurbo.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: gTurbo.LegalMoves[0].ID}); err != nil {
		t.Fatalf("turbo boost sweep: %v", err)
	}
	if gTurbo.Players[0].Horses[0].TrackPos != 7 || gTurbo.Players[0].Horses[0].Steps != 7 {
		t.Fatalf("expected horse to boost +3 across 5->6->7, got track=%d steps=%d",
			gTurbo.Players[0].Horses[0].TrackPos, gTurbo.Players[0].Horses[0].Steps)
	}
	if gTurbo.Players[1].Horses[0].Location != LocationTrack || gTurbo.Players[1].Horses[0].TrackPos != 6 || !gTurbo.Players[1].Horses[0].Shielded {
		t.Fatalf("shielded opponent on safe star 6 must remain untouched: %+v", gTurbo.Players[1].Horses[0])
	}
	if gTurbo.Players[1].Horses[1].Location != LocationStable || gTurbo.Players[1].Horses[2].Location != LocationStable || gTurbo.Players[0].Captures != 2 {
		t.Fatalf("expected boost sweep to kick both unshielded opponents on tracks 5 and 7, got h1=%s h2=%s caps=%d",
			gTurbo.Players[1].Horses[1].Location, gTurbo.Players[1].Horses[2].Location, gTurbo.Players[0].Captures)
	}
}

func TestPassThroughSweepKickMultiCaptureSafeStarOwnHorseAndAI(t *testing.T) {
	// 1. Multi-opponent sweep kick in a single roll across 2 opponents + Safe Star immunity + Shielded pass-through.
	g, err := NewGame(NewGameConfig{
		MatchID: "ludo-sweep-multi", Mode: ModeClassicVN, BoardTheme: ThemeRoyalWood,
		Seed: 505,
		Players: []PlayerConfig{
			{ID: "p0", SeatIndex: 0, PlayerType: PlayerTypeBot, DisplayName: "RedBot", IsBot: true, BotDifficulty: AIHard},
			{ID: "p1", SeatIndex: 1, PlayerType: PlayerTypeUser, DisplayName: "BlueP"},
			{ID: "p2", SeatIndex: 2, PlayerType: PlayerTypeUser, DisplayName: "YellowP"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Red horse 0 at track 1; Red own horse 1 at track 3 (pass over allowed, landing on 3 blocked!).
	// Blue at track 2 (unshielded -> kicked!), Yellow at track 5 (unshielded -> kicked!),
	// Blue at Safe Star 6 (protected!), Yellow shielded at track 4 (passed safely, NOT kicked!).
	g.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 1, Steps: 1}
	g.Players[0].Horses[1] = HorseState{Index: 1, Location: LocationTrack, TrackPos: 3, Steps: 3}
	g.Players[1].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 2, Steps: 44}
	g.Players[2].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 4, Steps: 32, Shielded: true}
	g.Players[2].Horses[1] = HorseState{Index: 1, Location: LocationTrack, TrackPos: 5, Steps: 33}
	g.Players[1].Horses[1] = HorseState{Index: 1, Location: LocationTrack, TrackPos: 6, Steps: 48}

	// Dice [2, 6]:
	// - h0 with die 2 -> track 3 (own horse!) MUST be blocked!
	// - h0 with die 6 -> track 7 sweeps 2(kick), 3(own pass), 4(shielded pass), 5(kick), 6(safe star pass), 7(land)!
	// - h1 with die 2 -> track 5 kicks ONLY 1 opponent (Yellow h1 at 5), while h0 die 6 kicks 2 opponents!
	g.Dice = []int{2, 6}
	g.DiceUsed = []bool{false, false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)

	for _, mv := range g.LegalMoves {
		if mv.HorseIndex == 0 && mv.TargetTrack == 3 {
			t.Fatalf("own-horse final-cell stacking must remain blocked: %+v", mv)
		}
	}
	var multiMv *LegalMove
	for i := range g.LegalMoves {
		if g.LegalMoves[i].HorseIndex == 0 && g.LegalMoves[i].TargetTrack == 7 {
			cp := g.LegalMoves[i]
			multiMv = &cp
			break
		}
	}
	if multiMv == nil || !multiMv.WillCapture || len(multiMv.CaptureTargets) != 2 {
		t.Fatalf("expected 2-target sweep move for h0->7, got %+v", multiMv)
	}
	if multiMv.CaptureTargets[0].TrackPos != 2 || multiMv.CaptureTargets[1].TrackPos != 5 {
		t.Fatalf("expected captureTargets at track 2 then 5, got %+v", multiMv.CaptureTargets)
	}

	// AI Hard bot must prioritize the 2-kick sweep over 1-kick move!
	act, ok := DecideBotAction(g)
	if !ok || act.Action != ActionMove {
		t.Fatalf("expected AI move decision, got ok=%v act=%+v", ok, act)
	}
	if act.MoveID != multiMv.ID && !strings.HasPrefix(act.MoveID, "combined-h0") {
		t.Fatalf("expected AI to pick multi-capture h0 sweep (%s or combined-h0), picked %s", multiMv.ID, act.MoveID)
	}

	if err := g.ApplyAction("p0", ActionPayload{Action: ActionMove, MoveID: multiMv.ID}); err != nil {
		t.Fatalf("apply multi-sweep: %v", err)
	}
	if g.Players[1].Horses[0].Location != LocationStable || g.Players[2].Horses[1].Location != LocationStable {
		t.Fatalf("expected both swept opponents kicked to stable: blue0=%s yellow1=%s",
			g.Players[1].Horses[0].Location, g.Players[2].Horses[1].Location)
	}
	if g.Players[0].Horses[1].Location != LocationTrack || g.Players[0].Horses[1].TrackPos != 3 {
		t.Fatalf("own horse at track 3 must remain untouched: %+v", g.Players[0].Horses[1])
	}
	if g.Players[2].Horses[0].Location != LocationTrack || g.Players[2].Horses[0].TrackPos != 4 {
		t.Fatalf("shielded opponent at intermediate track 4 must remain untouched: %+v", g.Players[2].Horses[0])
	}
	if g.Players[1].Horses[1].Location != LocationTrack || g.Players[1].Horses[1].TrackPos != 6 {
		t.Fatalf("safe-star opponent at intermediate track 6 must remain untouched: %+v", g.Players[1].Horses[1])
	}
	if g.Players[0].Captures != 2 || g.TotalCaptures != 2 || !g.BonusTurnEarned {
		t.Fatalf("expected captures=2 and bonusTurnEarned=true, got p0=%d total=%d bonus=%v",
			g.Players[0].Captures, g.TotalCaptures, g.BonusTurnEarned)
	}
	captureTrackHits := make(map[int]bool)
	for _, ev := range g.LastEvents {
		if ev.Type == "horse_capture" && len(ev.Path) == 1 {
			captureTrackHits[ev.Path[0].TrackPos] = true
		}
	}
	if !captureTrackHits[2] || !captureTrackHits[5] {
		t.Fatalf("expected horse_capture events carrying exact TrackPos 2 and 5, got %+v", captureTrackHits)
	}

	// 2. Sweep-kick on outer track right before entering Home Ladder + Home Ladder remains strictly blocked!
	g2, _ := NewGame(NewGameConfig{
		MatchID: "ludo-sweep-home", Mode: ModeClassicVN, Seed: 606, Players: testTwoLudoPlayers(),
	})
	g2.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 53, Steps: 53}
	g2.Players[0].Horses[1] = HorseState{Index: 1, Location: LocationHome, TrackPos: -1, Steps: 58, HomeRank: 3}
	g2.Players[1].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 55, Steps: 27}
	g2.Dice = []int{4, 6}
	g2.DiceUsed = []bool{false, false}
	g2.Phase = PhaseAwaitingMove
	g2.LegalMoves = ComputeLegalMoves(g2)
	// Die 6 from Steps=53 -> Steps=59 (HomeRank 4) must be BLOCKED because own horse sits at HomeRank 3!
	// Die 4 from Steps=53 -> Steps=57 (HomeRank 2) sweeps Gate 55 (kicking Yellow!) and enters HomeRank 2!
	var enterHomeSweep *LegalMove
	for i := range g2.LegalMoves {
		mv := g2.LegalMoves[i]
		if mv.HorseIndex == 0 && mv.TargetHomeRank == 4 {
			t.Fatalf("home ladder strict blocking violated: jumped over own horse at rank 3 (%+v)", mv)
		}
		if mv.HorseIndex == 0 && mv.TargetHomeRank == 2 {
			cp := mv
			enterHomeSweep = &cp
		}
	}
	if enterHomeSweep == nil || len(enterHomeSweep.CaptureTargets) != 1 || enterHomeSweep.CaptureTargets[0].TrackPos != 55 {
		t.Fatalf("expected home-entry sweep kick at gate 55, got %+v", g2.LegalMoves)
	}
	if err := g2.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: enterHomeSweep.ID}); err != nil {
		t.Fatalf("apply home-entry sweep: %v", err)
	}
	if g2.Players[0].Horses[0].Location != LocationHome || g2.Players[0].Horses[0].HomeRank != 2 || g2.Players[1].Horses[0].Location != LocationStable {
		t.Fatalf("expected Red at HomeRank 2 and Yellow at gate 55 kicked to stable: red=%+v yellow=%+v",
			g2.Players[0].Horses[0], g2.Players[1].Horses[0])
	}
}
