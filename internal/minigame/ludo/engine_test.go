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

func TestClassicVNDeployExactCaptureAndCrownWin(t *testing.T) {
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
	g.BonusTurnEarned = true // earned by 1-6 roll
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
	// Bonus turn from 1-6 keeps p1 active in awaiting_roll.
	if g.CurrentTurnSeat != 0 || g.Phase != PhaseAwaitingRoll {
		t.Fatalf("expected bonus turn for p1 awaiting_roll from 1-6, got seat=%d phase=%s", g.CurrentTurnSeat, g.Phase)
	}

	// 2. Exact single-die capture at distance 2 (no bonus turn from capture on [2, 1]).
	g.Players[1].Horses[1] = HorseState{Index: 1, Location: LocationTrack, TrackPos: 2, Steps: 30}
	g.Dice = []int{2, 1}
	g.DiceUsed = []bool{false, false}
	g.BonusTurnEarned = false
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	var capMv *LegalMove
	for i := range g.LegalMoves {
		if g.LegalMoves[i].HorseIndex == 0 && g.LegalMoves[i].DieValue == 2 && g.LegalMoves[i].ActionType == MoveDie {
			cp := g.LegalMoves[i]
			capMv = &cp
			break
		}
	}
	if capMv == nil || !capMv.WillCapture || len(capMv.CaptureTargets) != 1 || capMv.CaptureTargets[0].TrackPos != 2 {
		t.Fatalf("expected exact single-die capture at track 2, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: capMv.ID}); err != nil {
		t.Fatalf("exact capture move: %v", err)
	}
	if g.Players[1].Horses[1].Location != LocationStable || g.Players[0].Captures != 2 || g.BonusTurnEarned {
		t.Fatalf("expected opponent kicked with captures=2 and bonus=false, got loc=%s cap=%d bonus=%v",
			g.Players[1].Horses[1].Location, g.Players[0].Captures, g.BonusTurnEarned)
	}

	// 3. Descending crown locks 6 -> 5 -> 4 -> 3 wins the game from doorway 55!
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

func TestRule1ExactSingleDieCaptureBlockingAndNoCombinedCapture(t *testing.T) {
	g, err := NewGame(NewGameConfig{
		MatchID: "ludo-rule1", Mode: ModeClassicVN, BoardTheme: ThemeRoyalWood,
		Seed: 505,
		Players: []PlayerConfig{
			{ID: "p0", SeatIndex: 0, PlayerType: PlayerTypeUser, DisplayName: "RedP"},
			{ID: "p1", SeatIndex: 1, PlayerType: PlayerTypeUser, DisplayName: "BlueP"},
			{ID: "p2", SeatIndex: 2, PlayerType: PlayerTypeUser, DisplayName: "YellowP"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Case A: Strict outer-track blocking (can ngua) - neither friendly nor opponent horse can be jumped!
	// Red h0 at 1, Blue at 3 (distance 2), Red h1 at 6 (distance 5 from h0).
	// Dice [4, 1]:
	// - h0 with die 4 (1->5) MUST be blocked by Blue at 3 (no pass-through kick!).
	// - h0 with combined 5 (1->6) MUST be blocked by Blue at 3 AND own horse at 6!
	// - h0 with die 1 (1->2) IS legal (cell 2 empty).
	g.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 1, Steps: 1}
	g.Players[0].Horses[1] = HorseState{Index: 1, Location: LocationTrack, TrackPos: 6, Steps: 6}
	g.Players[1].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 3, Steps: 45}
	g.Dice = []int{4, 1}
	g.DiceUsed = []bool{false, false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)

	for _, mv := range g.LegalMoves {
		if mv.HorseIndex == 0 && (mv.DieValue == 4 || mv.ActionType == MoveCombined) {
			t.Fatalf("h0 must be blocked by opponent at track 3 (no pass-through jump/kick): %+v", mv)
		}
	}

	// Friendly horse blocking: Red h0 at 10, Red h1 at 12 (distance 2), dice [4, 1] -> h0 cannot jump over h1 to 14!
	g.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 10, Steps: 10}
	g.Players[0].Horses[1] = HorseState{Index: 1, Location: LocationTrack, TrackPos: 12, Steps: 12}
	g.Players[1].Horses[0] = HorseState{Index: 0, Location: LocationStable, TrackPos: -1, Steps: -1}
	g.Dice = []int{4, 1}
	g.DiceUsed = []bool{false, false}
	g.LegalMoves = ComputeLegalMoves(g)
	for _, mv := range g.LegalMoves {
		if mv.HorseIndex == 0 && (mv.TargetTrack == 14 || mv.ActionType == MoveCombined) {
			t.Fatalf("h0 must be blocked by own horse at track 12: %+v", mv)
		}
	}

	// Case B: Combined d1+d2 NEVER captures! Sequential d1 then exact d2 DOES capture!
	// Red h0 at 1, Yellow at 7 (distance 6 = 2 + 4), cells 2..6 empty, dice [2, 4].
	g.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 1, Steps: 1}
	g.Players[0].Horses[1] = HorseState{Index: 1, Location: LocationStable, TrackPos: -1, Steps: -1}
	g.Players[2].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 7, Steps: 35}
	g.Dice = []int{2, 4}
	g.DiceUsed = []bool{false, false}
	g.BonusTurnEarned = false
	g.LegalMoves = ComputeLegalMoves(g)

	for _, mv := range g.LegalMoves {
		if mv.ActionType == MoveCombined && mv.TargetTrack == 7 {
			t.Fatalf("MoveCombined must NEVER capture opponent at d1+d2 (track 7): %+v", mv)
		}
	}
	// Step 1: move die 2 (1 -> 3).
	var step2ID string
	for _, mv := range g.LegalMoves {
		if mv.HorseIndex == 0 && mv.ActionType == MoveDie && mv.DieValue == 2 {
			step2ID = mv.ID
			break
		}
	}
	if step2ID == "" {
		t.Fatalf("expected single-die 2 move 1->3, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p0", ActionPayload{Action: ActionMove, MoveID: step2ID}); err != nil {
		t.Fatalf("step 1 (die 2): %v", err)
	}
	// Step 2: remaining single die 4 now matches exact distance 4 (3 -> 7) and CAPTURES Yellow!
	var cap4 *LegalMove
	for i := range g.LegalMoves {
		if g.LegalMoves[i].HorseIndex == 0 && g.LegalMoves[i].ActionType == MoveDie && g.LegalMoves[i].DieValue == 4 {
			cp := g.LegalMoves[i]
			cap4 = &cp
			break
		}
	}
	if cap4 == nil || !cap4.WillCapture || cap4.TargetTrack != 7 {
		t.Fatalf("expected exact single-die 4 capture 3->7, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p0", ActionPayload{Action: ActionMove, MoveID: cap4.ID}); err != nil {
		t.Fatalf("step 2 (die 4 capture): %v", err)
	}
	if g.Players[2].Horses[0].Location != LocationStable || g.Players[0].Captures != 1 {
		t.Fatalf("expected Yellow kicked to stable and captures=1, got loc=%s caps=%d", g.Players[2].Horses[0].Location, g.Players[0].Captures)
	}
	// Capture does NOT grant extra roll on [2, 4] -> turn advances to seat 1!
	if g.CurrentTurnSeat != 1 || g.Phase != PhaseAwaitingRoll {
		t.Fatalf("expected turn to advance to seat 1 after non-bonus capture, got seat=%d phase=%s", g.CurrentTurnSeat, g.Phase)
	}
}

func TestRule2MandatoryDoorwayStopAt55(t *testing.T) {
	g, err := NewGame(NewGameConfig{
		MatchID: "ludo-rule2", Mode: ModeClassicVN, BoardTheme: ThemeRoyalWood,
		Seed: 606, Players: testTwoLudoPlayers(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Horse at Steps=53 with dice [4, 6]: both dice overshoot doorway 55 -> ZERO legal moves!
	g.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 53, Steps: 53}
	g.Dice = []int{4, 6}
	g.DiceUsed = []bool{false, false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	if len(g.LegalMoves) != 0 {
		t.Fatalf("horse at Steps=53 must NOT overshoot doorway 55 with [4,6], got %+v", g.LegalMoves)
	}

	// 2. Horse at Steps=52 with dice [3, 6]:
	// - Die 6 (52+6=58 > 55) and Combined (9) are ILLEGAL.
	// - Die 3 lands cleanly on doorway 55, THEN remaining die 6 enters stair 6 directly in same turn!
	g.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 52, Steps: 52}
	g.Dice = []int{3, 6}
	g.DiceUsed = []bool{false, false}
	g.BonusTurnEarned = false
	g.LegalMoves = ComputeLegalMoves(g)
	if len(g.LegalMoves) != 1 || g.LegalMoves[0].DieValue != 3 || g.LegalMoves[0].TargetTrack != 55 {
		t.Fatalf("expected ONLY single-die 3 to doorway 55, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: g.LegalMoves[0].ID}); err != nil {
		t.Fatalf("move to doorway 55: %v", err)
	}
	if g.Players[0].Horses[0].Steps != 55 || g.Players[0].Horses[0].TrackPos != 55 {
		t.Fatalf("expected horse at doorway 55, got %+v", g.Players[0].Horses[0])
	}
	// Remaining die 6 from doorway 55 now enters HomeRank 6 directly!
	if len(g.LegalMoves) != 1 || g.LegalMoves[0].TargetHomeRank != 6 || !g.LegalMoves[0].WillCrown || len(g.LegalMoves[0].Path) != 6 {
		t.Fatalf("expected direct doorway entry to rank 6 with 6-step path, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: g.LegalMoves[0].ID}); err != nil {
		t.Fatalf("doorway entry to rank 6: %v", err)
	}
	h0 := g.Players[0].Horses[0]
	if h0.Location != LocationHome || h0.HomeRank != 6 || h0.Steps != 61 || !h0.Locked || g.Players[0].HorsesFinished != 1 {
		t.Fatalf("expected horse locked at rank 6 (Steps=61), got %+v finished=%d", h0, g.Players[0].HorsesFinished)
	}
	// Crowning on [3, 6] does NOT grant bonus turn -> advances to seat 1!
	if g.CurrentTurnSeat != 1 || g.Phase != PhaseAwaitingRoll {
		t.Fatalf("expected turn to advance after non-bonus crown, got seat=%d phase=%s", g.CurrentTurnSeat, g.Phase)
	}
}

func TestRule3DoorwayDirectEntryAndStepByStepStairClimb(t *testing.T) {
	g, err := NewGame(NewGameConfig{
		MatchID: "ludo-rule3", Mode: ModeClassicVN, BoardTheme: ThemeJadeCafe,
		Seed: 707, Players: testTwoLudoPlayers(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. At doorway 55 with dice [2, 4]:
	// - MoveCombined (2+4=6) MUST be illegal (must roll single die 6 to jump directly to 6!).
	// - MoveDie(2) enters rank 2; MoveDie(4) enters rank 4.
	g.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 55, Steps: 55}
	g.Dice = []int{2, 4}
	g.DiceUsed = []bool{false, false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	for _, mv := range g.LegalMoves {
		if mv.ActionType == MoveCombined {
			t.Fatalf("MoveCombined must NEVER enter home stairs: %+v", mv)
		}
	}
	var enter2ID string
	for _, mv := range g.LegalMoves {
		if mv.ActionType == MoveDie && mv.TargetHomeRank == 2 {
			enter2ID = mv.ID
			break
		}
	}
	if enter2ID == "" {
		t.Fatalf("expected doorway entry to rank 2, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: enter2ID}); err != nil {
		t.Fatalf("enter rank 2: %v", err)
	}
	// Remaining die is 4, horse is at rank 2 -> die 4 CANNOT jump 2->6 or 2->4! Turn ends!
	h0 := g.Players[0].Horses[0]
	if h0.Location != LocationHome || h0.HomeRank != 2 || h0.Steps != 57 {
		t.Fatalf("expected horse at HomeRank=2 Steps=57, got %+v", h0)
	}
	if g.CurrentTurnSeat != 1 {
		t.Fatalf("expected remaining die 4 to be unusable at rank 2 and end turn, got seat=%d moves=%+v", g.CurrentTurnSeat, g.LegalMoves)
	}

	// 2. Back to p1 at rank 2: dice [4, 6] has ZERO legal moves (needs exact die 3 to reach rank 3).
	g.CurrentTurnSeat = 0
	g.Dice = []int{4, 6}
	g.DiceUsed = []bool{false, false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	if len(g.LegalMoves) != 0 {
		t.Fatalf("at rank 2, dice [4, 6] must have ZERO legal moves, got %+v", g.LegalMoves)
	}

	// 3. At rank 2 with dice [3, 4]: sequential climb 2 -> 3 (die 3), then 3 -> 4 (die 4) in one turn!
	g.Dice = []int{3, 4}
	g.DiceUsed = []bool{false, false}
	g.LegalMoves = ComputeLegalMoves(g)
	if len(g.LegalMoves) != 1 || g.LegalMoves[0].DieValue != 3 || g.LegalMoves[0].TargetHomeRank != 3 || len(g.LegalMoves[0].Path) != 1 {
		t.Fatalf("expected ONLY exact-face die 3 climb 2->3, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: g.LegalMoves[0].ID}); err != nil {
		t.Fatalf("climb 2->3: %v", err)
	}
	if g.Players[0].Horses[0].HomeRank != 3 || g.Players[0].Horses[0].Steps != 58 {
		t.Fatalf("expected rank 3 Steps=58 after climbing with die 3, got %+v", g.Players[0].Horses[0])
	}
	// Remaining die 4 now immediately unlocks climb 3 -> 4!
	if len(g.LegalMoves) != 1 || g.LegalMoves[0].DieValue != 4 || g.LegalMoves[0].TargetHomeRank != 4 {
		t.Fatalf("expected sequential die 4 climb 3->4, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: g.LegalMoves[0].ID}); err != nil {
		t.Fatalf("climb 3->4: %v", err)
	}
	if g.Players[0].Horses[0].HomeRank != 4 || g.Players[0].Horses[0].Steps != 59 {
		t.Fatalf("expected rank 4 Steps=59 after climbing with die 4, got %+v", g.Players[0].Horses[0])
	}

	// 4. Climb 4 -> 5 (die 5) and 5 -> 6 (die 6, crowns!).
	g.CurrentTurnSeat = 0
	g.Dice = []int{5, 6}
	g.DiceUsed = []bool{false, false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	if len(g.LegalMoves) != 1 || g.LegalMoves[0].TargetHomeRank != 5 {
		t.Fatalf("expected die 5 climb 4->5, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: g.LegalMoves[0].ID}); err != nil {
		t.Fatalf("climb 4->5: %v", err)
	}
	if len(g.LegalMoves) != 1 || g.LegalMoves[0].TargetHomeRank != 6 || !g.LegalMoves[0].WillCrown {
		t.Fatalf("expected die 6 climb 5->6 with WillCrown, got %+v", g.LegalMoves)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: g.LegalMoves[0].ID}); err != nil {
		t.Fatalf("climb 5->6: %v", err)
	}
	if !g.Players[0].Horses[0].Locked || g.Players[0].Horses[0].HomeRank != 6 || g.Players[0].Horses[0].Steps != 61 {
		t.Fatalf("expected h0 crowned at rank 6 Steps=61, got %+v", g.Players[0].Horses[0])
	}

	// 5. Blocked by locked rank 6 and unlocked rank 2:
	// h0 locked at 6, h1 sitting at rank 2, h2 at doorway 55 -> from doorway, die 1 enters rank 1,
	// while die 2/3/4/5/6 are all blocked by h1 at 2 (or h0 at 6)!
	g.CurrentTurnSeat = 0
	g.Players[0].Horses[1] = HorseState{Index: 1, Location: LocationHome, TrackPos: -1, Steps: 57, HomeRank: 2}
	g.Players[0].Horses[2] = HorseState{Index: 2, Location: LocationTrack, TrackPos: 55, Steps: 55}
	g.Dice = []int{1, 5}
	g.DiceUsed = []bool{false, false}
	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	for _, mv := range g.LegalMoves {
		if mv.HorseIndex == 2 && mv.TargetHomeRank == 5 {
			t.Fatalf("h2 at doorway must NOT jump over own horse h1 at rank 2: %+v", mv)
		}
	}
}

func TestRule4ExtraRollStrictlyDoublesOrOneSix(t *testing.T) {
	// Helper to find deterministic seed producing specific (d1, d2) in classic_vn.
	findSeed := func(wantD1, wantD2 int) int64 {
		for s := int64(1); s < 5000; s++ {
			probe, _ := NewGame(NewGameConfig{MatchID: "probe", Mode: ModeClassicVN, Seed: s, Players: testTwoLudoPlayers()})
			d1, d2 := probe.rollDie(), probe.rollDie()
			if d1 == wantD1 && d2 == wantD2 {
				return s
			}
		}
		t.Fatalf("could not find seed for (%d, %d)", wantD1, wantD2)
		return 0
	}

	// 1. Single 6 with non-1 partner (e.g. [6, 2]) must NOT grant bonus turn!
	gSingle6, _ := NewGame(NewGameConfig{MatchID: "r4-s6", Mode: ModeClassicVN, Seed: findSeed(6, 2), Players: testTwoLudoPlayers()})
	gSingle6.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 5, Steps: 5}
	if err := gSingle6.ApplyAction("p1", ActionPayload{Action: ActionRoll}); err != nil {
		t.Fatal(err)
	}
	if gSingle6.BonusTurnEarned {
		t.Fatalf("classic_vn [6, 2] must NOT grant bonus turn")
	}

	// 2. Doubles (e.g. [3, 3]) MUST grant bonus turn!
	gDouble, _ := NewGame(NewGameConfig{MatchID: "r4-dbl", Mode: ModeClassicVN, Seed: findSeed(3, 3), Players: testTwoLudoPlayers()})
	if err := gDouble.ApplyAction("p1", ActionPayload{Action: ActionRoll}); err != nil {
		t.Fatal(err)
	}
	if !gDouble.BonusTurnEarned || gDouble.ConsecutiveDoubles != 1 {
		t.Fatalf("classic_vn [3, 3] must grant bonus turn and consecutiveDoubles=1, got bonus=%v dbl=%d", gDouble.BonusTurnEarned, gDouble.ConsecutiveDoubles)
	}

	// 3. 1-6 (and 6-1) MUST grant bonus turn and reset ConsecutiveDoubles to 0!
	for _, pair := range [][2]int{{1, 6}, {6, 1}} {
		gOneSix, _ := NewGame(NewGameConfig{MatchID: "r4-16", Mode: ModeClassicVN, Seed: findSeed(pair[0], pair[1]), Players: testTwoLudoPlayers()})
		gOneSix.ConsecutiveDoubles = 2
		if err := gOneSix.ApplyAction("p1", ActionPayload{Action: ActionRoll}); err != nil {
			t.Fatal(err)
		}
		if !gOneSix.BonusTurnEarned || gOneSix.ConsecutiveDoubles != 0 {
			t.Fatalf("classic_vn %v must grant bonus turn and reset doubles streak, got bonus=%v dbl=%d", pair, gOneSix.BonusTurnEarned, gOneSix.ConsecutiveDoubles)
		}
	}

	// 4. Turbo 1-die capture & crowning do NOT grant bonus turn (only rolling 6 or Lucky bonus_turn does).
	gTurbo, _ := NewGame(NewGameConfig{MatchID: "r4-turbo", Mode: ModeTurboArcade, Seed: 42, Players: testTwoLudoPlayers()})
	gTurbo.Players[0].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 1, Steps: 1}
	gTurbo.Players[1].Horses[0] = HorseState{Index: 0, Location: LocationTrack, TrackPos: 3, Steps: 31}
	gTurbo.Dice = []int{2}
	gTurbo.DiceUsed = []bool{false}
	gTurbo.BonusTurnEarned = false
	gTurbo.Phase = PhaseAwaitingMove
	gTurbo.LegalMoves = ComputeLegalMoves(gTurbo)
	if len(gTurbo.LegalMoves) != 1 || !gTurbo.LegalMoves[0].WillCapture {
		t.Fatalf("expected turbo exact capture on die 2, got %+v", gTurbo.LegalMoves)
	}
	if err := gTurbo.ApplyAction("p1", ActionPayload{Action: ActionMove, MoveID: gTurbo.LegalMoves[0].ID}); err != nil {
		t.Fatal(err)
	}
	if gTurbo.CurrentTurnSeat != 1 || gTurbo.BonusTurnEarned {
		t.Fatalf("turbo capture on die 2 must NOT grant bonus turn, got seat=%d bonus=%v", gTurbo.CurrentTurnSeat, gTurbo.BonusTurnEarned)
	}
}

func TestTurboArcadeBoostLuckyAndBotFullSimulation(t *testing.T) {
	// Verify Turbo Boost (+3) on empty cells.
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

	// Full 4-bot classic_vn simulation completes cleanly within MaxTurnsCap!
	sim, err := NewGame(NewGameConfig{
		MatchID: "ludo-sim-4p", Mode: ModeClassicVN, BoardTheme: ThemeSakuraFestival,
		Seed: 999,
		Players: []PlayerConfig{
			{ID: "b1", SeatIndex: 0, PlayerType: PlayerTypeBot, DisplayName: "Bot1", IsBot: true, BotDifficulty: AIHard},
			{ID: "b2", SeatIndex: 1, PlayerType: PlayerTypeBot, DisplayName: "Bot2", IsBot: true, BotDifficulty: AIMedium},
			{ID: "b3", SeatIndex: 2, PlayerType: PlayerTypeBot, DisplayName: "Bot3", IsBot: true, BotDifficulty: AIHard},
			{ID: "b4", SeatIndex: 3, PlayerType: PlayerTypeBot, DisplayName: "Bot4", IsBot: true, BotDifficulty: AIEasy},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for steps := 0; steps < 5000 && sim.Phase != PhaseMatchOver; steps++ {
		act, ok := DecideBotAction(sim)
		if !ok {
			t.Fatalf("bot stalled at turn %d phase %s", sim.TurnNumber, sim.Phase)
		}
		if err := sim.ApplyAction(sim.CurrentTurnPlayer().ID, act); err != nil {
			t.Fatalf("bot action %+v failed: %v", act, err)
		}
	}
	if sim.Phase != PhaseMatchOver || sim.WinnerID == "" || len(sim.FinalStandings) != 4 {
		t.Fatalf("expected completed 4-bot simulation, got phase=%s winner=%s", sim.Phase, sim.WinnerID)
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

func TestLudoEmoteAuthForfeitCleanupAndTurboBlockingBoost(t *testing.T) {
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

	// 2. Forfeit in 3P: forfeited player's non-locked track horses return to stable, locked home stays.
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

	// 3. Solo human vs 2 bots: when sole human forfeits, match ends immediately awarding best bot.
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

	// 4. Turbo Boost (+3) from track 4 respects blocking (stops on first opponent at 5, capturing ONLY 5;
	// never sweeps past 5 onto 6/7!).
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
		t.Fatalf("turbo boost blocking capture: %v", err)
	}
	if gTurbo.Players[0].Horses[0].TrackPos != 5 || gTurbo.Players[0].Horses[0].Steps != 5 {
		t.Fatalf("expected boost to stop on first opponent at track 5, got track=%d steps=%d",
			gTurbo.Players[0].Horses[0].TrackPos, gTurbo.Players[0].Horses[0].Steps)
	}
	if gTurbo.Players[1].Horses[1].Location != LocationStable || gTurbo.Players[0].Captures != 1 {
		t.Fatalf("expected ONLY opponent on landing cell 5 kicked (caps=1), got h1=%s caps=%d",
			gTurbo.Players[1].Horses[1].Location, gTurbo.Players[0].Captures)
	}
	if gTurbo.Players[1].Horses[0].Location != LocationTrack || gTurbo.Players[1].Horses[2].Location != LocationTrack {
		t.Fatalf("horses beyond blocking cell 5 (at 6 and 7) must remain untouched: h0=%+v h2=%+v",
			gTurbo.Players[1].Horses[0], gTurbo.Players[1].Horses[2])
	}
}
