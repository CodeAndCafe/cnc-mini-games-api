package weiqi

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
)

func makeGoSeats(blackBot, whiteBot bool) []SeatConfig {
	return []SeatConfig{
		{SeatIndex: 0, ActorID: "p0", DisplayName: "Đen", IsBot: blackBot, SeatSide: "black"},
		{SeatIndex: 1, ActorID: "p1", DisplayName: "Trắng", IsBot: whiteBot, SeatSide: "white"},
	}
}

func place(t *testing.T, eng *Engine, seat, r, c int) {
	t.Helper()
	if err := eng.ApplyAction(ActionInput{
		SeatIndex: seat,
		Type:      "place",
		Payload:   map[string]any{"row": r, "col": c},
	}); err != nil {
		t.Fatalf("place(seat=%d, r=%d, c=%d) failed: %v", seat, r, c, err)
	}
}

func passTurn(t *testing.T, eng *Engine, seat int) {
	t.Helper()
	if err := eng.ApplyAction(ActionInput{SeatIndex: seat, Type: "pass"}); err != nil {
		t.Fatalf("pass(seat=%d) failed: %v", seat, err)
	}
}

func TestBoardSizesKomiCoordsAndStarPoints(t *testing.T) {
	for _, tc := range []struct {
		mode      string
		size      int
		komi      float64
		starCount int
	}{
		{ModeGo9, 9, 6.5, 5},
		{ModeGo13, 13, 6.5, 9},
		{ModeGo19, 19, 7.5, 9},
	} {
		eng := NewEngineWithSeed(Config{Mode: tc.mode}, makeGoSeats(false, false), 1)
		if eng.BoardSize() != tc.size || eng.Komi() != tc.komi {
			t.Fatalf("mode %s: got size=%d komi=%.1f want %d/%.1f", tc.mode, eng.BoardSize(), eng.Komi(), tc.size, tc.komi)
		}
		if len(StarPoints(tc.size)) != tc.starCount {
			t.Fatalf("size %d: expected %d star points", tc.size, tc.starCount)
		}
	}

	if got := FormatCoord(0, 0, 9); got != "A9" {
		t.Fatalf("expected A9, got %s", got)
	}
	if got := FormatCoord(8, 8, 9); got != "J1" {
		t.Fatalf("expected J1 (skipping I), got %s", got)
	}
	if got := FormatCoord(0, 18, 19); got != "T19" {
		t.Fatalf("expected T19, got %s", got)
	}
}

func TestCaptureAtariAndSuicidePrevention(t *testing.T) {
	eng := NewEngineWithSeed(Config{BoardSize: 9}, makeGoSeats(false, false), 2)

	// Surround a White stone at (1,1) with Black at (0,1), (1,0), (2,1), then capture at (1,2).
	place(t, eng, 0, 0, 1) // B
	place(t, eng, 1, 1, 1) // W
	place(t, eng, 0, 1, 0) // B
	place(t, eng, 1, 8, 8) // W elsewhere
	place(t, eng, 0, 2, 1) // B -> White at (1,1) now has 1 liberty (1,2) -> in Atari!

	snap := eng.SnapshotForViewer(0)
	foundAtari := false
	for _, ap := range snap.AtariPoints {
		if ap.Row == 1 && ap.Col == 1 && ap.Color == "white" {
			foundAtari = true
		}
	}
	if !foundAtari {
		t.Fatalf("expected White (1,1) to be reported in atariPoints, got %+v", snap.AtariPoints)
	}

	place(t, eng, 1, 8, 7) // W ignores atari
	place(t, eng, 0, 1, 2) // B captures White (1,1)!

	snap = eng.SnapshotForViewer(0)
	if snap.Board[1][1] != 0 || snap.CapturesBlack != 1 {
		t.Fatalf("expected capture at (1,1) and capturesBlack=1, got cell=%d cap=%d", snap.Board[1][1], snap.CapturesBlack)
	}

	// Now (1,1) is completely surrounded by Black -> White playing (1,1) is SUICIDE and must fail!
	err := eng.ApplyAction(ActionInput{
		SeatIndex: 1,
		Type:      "place",
		Payload:   map[string]any{"row": 1, "col": 1},
	})
	if !errors.Is(err, ErrSuicide) {
		t.Fatalf("expected ErrSuicide at (1,1), got %v", err)
	}

	// Capture-in-eye: surround a 4-stone Black diamond around interior eye (4,4):
	// Black at (3,4), (5,4), (4,3), (4,5); White surrounds all 8 outer liberties,
	// then White plays (4,4) to capture all 4 Black stones (legal, NOT suicide!).
	engEye := NewEngineWithSeed(Config{BoardSize: 9}, makeGoSeats(false, false), 22)
	blackDiamond := []Point{{3, 4}, {5, 4}, {4, 3}, {4, 5}}
	whiteRing := []Point{{2, 4}, {6, 4}, {4, 2}, {4, 6}, {3, 3}, {3, 5}, {5, 3}, {5, 5}}
	for i := 0; i < len(whiteRing); i++ {
		if i < len(blackDiamond) {
			place(t, engEye, 0, blackDiamond[i].Row, blackDiamond[i].Col)
		} else {
			place(t, engEye, 0, 8, i) // B tenuki
		}
		place(t, engEye, 1, whiteRing[i].Row, whiteRing[i].Col)
	}
	place(t, engEye, 0, 8, 0) // B tenuki -> White's turn

	// Now White plays inside the eye at (4,4): captures all 4 Black stones simultaneously!
	place(t, engEye, 1, 4, 4)
	snap = engEye.SnapshotForViewer(1)
	if snap.CapturesWhite != 4 {
		t.Fatalf("expected White to capture 4 Black stones in eye, got %d", snap.CapturesWhite)
	}
	if snap.Board[4][4] != int(White) || snap.Board[3][4] != 0 || snap.Board[5][4] != 0 || snap.Board[4][3] != 0 || snap.Board[4][5] != 0 {
		t.Fatalf("unexpected board after 4-stone eye capture")
	}
}

func TestSimpleKoAndPositionalSuperko(t *testing.T) {
	eng := NewEngineWithSeed(Config{BoardSize: 9}, makeGoSeats(false, false), 3)

	// Construct classic Simple Ko shape:
	//   . B W .
	//   B . B W   (row 1: B at (1,0), empty (1,1), B at (1,2), W at (1,3))
	//   . B W .
	place(t, eng, 0, 0, 1) // B
	place(t, eng, 1, 0, 2) // W
	place(t, eng, 0, 1, 0) // B
	place(t, eng, 1, 1, 3) // W
	place(t, eng, 0, 2, 1) // B
	place(t, eng, 1, 2, 2) // W
	place(t, eng, 0, 1, 2) // B -> White can capture B(1,2) by playing (1,1)

	place(t, eng, 1, 1, 1) // W captures B(1,2) -> creates Simple Ko at (1,2)!

	snap := eng.SnapshotForViewer(0)
	if snap.KoPoint == nil || snap.KoPoint.Row != 1 || snap.KoPoint.Col != 2 {
		t.Fatalf("expected koPoint at (1,2), got %+v", snap.KoPoint)
	}

	// Immediate recapture by Black at (1,2) MUST fail with ErrKoViolation!
	err := eng.ApplyAction(ActionInput{
		SeatIndex: 0,
		Type:      "place",
		Payload:   map[string]any{"row": 1, "col": 2},
	})
	if !errors.Is(err, ErrKoViolation) {
		t.Fatalf("expected ErrKoViolation on immediate Ko recapture, got %v", err)
	}

	// Positional Superko check: even if both players pass (clearing simple koPoint),
	// recapturing at (1,2) STILL reproduces the exact earlier board state -> forbidden by Positional Superko!
	passTurn(t, eng, 0)
	passTurn(t, eng, 1)
	if err := eng.ApplyAction(ActionInput{SeatIndex: 0, Type: "resume_play"}); err != nil {
		t.Fatalf("resume_play failed: %v", err)
	}
	err = eng.ApplyAction(ActionInput{
		SeatIndex: 0,
		Type:      "place",
		Payload:   map[string]any{"row": 1, "col": 2},
	})
	if !errors.Is(err, ErrKoViolation) {
		t.Fatalf("expected Positional Superko ErrKoViolation after passes, got %v", err)
	}

	// After a ko threat elsewhere (changing the board state), Black CAN recapture (1,2)!
	place(t, eng, 0, 8, 8) // B ko threat
	place(t, eng, 1, 8, 7) // W answers
	place(t, eng, 0, 1, 2) // B legally recaptures W(1,1)!
	if eng.board[1*9+1] != Empty || eng.board[1*9+2] != Black {
		t.Fatalf("expected legal Ko recapture after ko threat")
	}
}

func TestSnapbackAllowedNotMistakenForKo(t *testing.T) {
	eng := NewEngineWithSeed(Config{BoardSize: 9}, makeGoSeats(false, false), 4)

	// Textbook corner snapback on 9x9:
	//   Row 0: . (0,0)  . (0,1)  W(0,2)  W(0,3)
	//   Row 1: W(1,0)   W(1,1)   B(1,2)  B(1,3)
	//   Row 2: B(2,0)   B(2,1)
	// Black throws in at (0,1): B(0,1) has 1 liberty at (0,0), while W{(0,2),(0,3)} stays alive via (0,4).
	// White captures B(0,1) by playing (0,0): W group {(0,0),(1,0),(1,1)} (size 3) now has ONLY 1 liberty at (0,1)!
	// Black IMMEDIATELY recaptures at (0,1), capturing all 3 White stones -> SNAPBACK!
	place(t, eng, 0, 1, 2) // B
	place(t, eng, 1, 1, 0) // W
	place(t, eng, 0, 1, 3) // B
	place(t, eng, 1, 1, 1) // W
	place(t, eng, 0, 2, 0) // B
	place(t, eng, 1, 0, 2) // W
	place(t, eng, 0, 2, 1) // B
	place(t, eng, 1, 0, 3) // W (gives W(0,2) liberty at (0,4))

	place(t, eng, 0, 0, 1) // B throw-in at (0,1)
	place(t, eng, 1, 0, 0) // W captures B(0,1)! White group {(0,0),(1,0),(1,1)} is in atari at (0,1).

	snap := eng.SnapshotForViewer(0)
	if snap.KoPoint != nil {
		t.Fatalf("snapback must NOT set koPoint, got %+v", snap.KoPoint)
	}

	// Black immediately recaptures 3 White stones at (0,1)!
	place(t, eng, 0, 0, 1)
	snap = eng.SnapshotForViewer(0)
	if snap.CapturesBlack != 3 {
		t.Fatalf("expected snapback to capture 3 White stones, got %d", snap.CapturesBlack)
	}
	if snap.Board[0][0] != 0 || snap.Board[1][0] != 0 || snap.Board[1][1] != 0 {
		t.Fatalf("expected all 3 snapped-back White stones removed")
	}
}

func TestTwoPassScoringToggleDeadResumeAndChineseAreaScore(t *testing.T) {
	eng := NewEngineWithSeed(Config{BoardSize: 9, Komi: 6.5}, makeGoSeats(false, false), 5)

	// Build a vertical wall dividing 9x9:
	// Black wall on col 4 (rows 0..8), White wall on col 5 (rows 0..8).
	// Plus one dead White stone inside Black's left territory at (4,1).
	for r := 0; r < 9; r++ {
		place(t, eng, 0, r, 4) // B wall: 9 stones
		place(t, eng, 1, r, 5) // W wall: 9 stones
	}
	// Black plays (0,0), White plays dead stone at (4,1) inside Black's territory.
	place(t, eng, 0, 0, 0) // B: 10 stones total
	place(t, eng, 1, 4, 1) // W: 10 stones total (inside left side -> makes left side neutral until marked dead!)

	// Two consecutive passes -> enters scoring phase.
	passTurn(t, eng, 0)
	passTurn(t, eng, 1)

	snap := eng.SnapshotForViewer(0)
	if snap.Phase != PhaseScoring {
		t.Fatalf("expected scoring phase after 2 passes, got %s", snap.Phase)
	}
	// Before marking W(4,1) dead: left region touches both B and W -> 0 Black territory!
	// Right region (cols 6..8, 27 empty cells) touches only W -> 27 White territory.
	if snap.ScoreBreakdown.BlackTerritory != 0 || snap.ScoreBreakdown.WhiteTerritory != 27 {
		t.Fatalf("unexpected pre-toggle territory: %+v", snap.ScoreBreakdown)
	}

	// Black confirms first -> not finished yet (PvP requires both).
	if err := eng.ApplyAction(ActionInput{SeatIndex: 0, Type: "confirm_score"}); err != nil {
		t.Fatalf("confirm_score seat 0 failed: %v", err)
	}
	if eng.IsFinished() || !eng.scoreConfirmedBy.Black || eng.scoreConfirmedBy.White {
		t.Fatalf("expected only Black confirmed in PvP")
	}

	// Toggle W(4,1) dead -> resets confirmations and converts all 35 left empty cells (36 - 1 B stone) to Black territory!
	if err := eng.ApplyAction(ActionInput{
		SeatIndex: 1,
		Type:      "toggle_dead",
		Payload:   map[string]any{"row": 4, "col": 1},
	}); err != nil {
		t.Fatalf("toggle_dead failed: %v", err)
	}
	snap = eng.SnapshotForViewer(0)
	if snap.ScoreConfirmedBy.Black || snap.ScoreConfirmedBy.White {
		t.Fatalf("toggle_dead must reset scoreConfirmedBy")
	}
	if len(snap.DeadStones) != 1 || snap.DeadStones[0] != (Point{Row: 4, Col: 1}) {
		t.Fatalf("expected deadStones=[(4,1)], got %+v", snap.DeadStones)
	}
	// Black: 10 living stones + 35 territory = 45.0.
	// White: 9 living stones + 27 territory + 6.5 komi = 42.5.
	sb := snap.ScoreBreakdown
	if sb.BlackStones != 10 || sb.BlackTerritory != 35 || sb.BlackTotal != 45.0 {
		t.Fatalf("unexpected Black Chinese score: %+v", sb)
	}
	if sb.WhiteStones != 9 || sb.WhiteTerritory != 27 || sb.WhiteTotal != 42.5 {
		t.Fatalf("unexpected White Chinese score: %+v", sb)
	}
	if math.Abs(sb.Margin-2.5) > 1e-6 || sb.Leader != "black" {
		t.Fatalf("expected Black leading by 2.5, got %+v", sb)
	}

	// Test resume_play returns to playing cleanly and clears deadStones.
	if err := eng.ApplyAction(ActionInput{SeatIndex: 0, Type: "resume_play"}); err != nil {
		t.Fatalf("resume_play failed: %v", err)
	}
	if eng.phase != PhasePlaying || len(eng.SnapshotForViewer(0).DeadStones) != 0 {
		t.Fatalf("expected resumed playing phase with cleared deadStones")
	}

	// Re-enter scoring, mark W(4,1) dead again, and both confirm -> finished!
	passTurn(t, eng, 0)
	passTurn(t, eng, 1)
	if err := eng.ApplyAction(ActionInput{
		SeatIndex: 0,
		Type:      "toggle_dead",
		Payload:   map[string]any{"row": 4, "col": 1},
	}); err != nil {
		t.Fatalf("toggle_dead #2 failed: %v", err)
	}
	if err := eng.ApplyAction(ActionInput{SeatIndex: 0, Type: "confirm_score"}); err != nil {
		t.Fatalf("confirm seat 0 failed: %v", err)
	}
	if err := eng.ApplyAction(ActionInput{SeatIndex: 1, Type: "confirm_score"}); err != nil {
		t.Fatalf("confirm seat 1 failed: %v", err)
	}
	if !eng.IsFinished() {
		t.Fatalf("expected finished after both confirmed")
	}
	out := eng.Outcome()
	if out.WinnerSeat != 0 || out.WinnerSide != "black" || out.Reason != "score" {
		t.Fatalf("unexpected score outcome: %+v", out)
	}
}

func TestBotAutoConfirmOnHumanConfirmAndClockTimeout(t *testing.T) {
	// Human (Black) vs Bot (White): human confirms -> bot auto-confirms -> finished!
	eng := NewEngineWithSeed(Config{BoardSize: 9, Komi: 6.5, TimeControlSec: 30, IncrementSec: 5}, makeGoSeats(false, true), 6)

	if eng.SeatTimeLeftMs(0) != 30000 {
		t.Fatalf("expected 30000ms for black")
	}
	if timedOut := eng.TickClock(5000); timedOut != -1 {
		t.Fatalf("unexpected timeout")
	}
	passTurn(t, eng, 0) // gains +5s increment -> 30000ms
	if eng.SeatTimeLeftMs(0) != 30000 {
		t.Fatalf("expected increment restored black clock to 30000ms, got %d", eng.SeatTimeLeftMs(0))
	}
	passTurn(t, eng, 1) // enters scoring; clock pauses in scoring!
	if timedOut := eng.TickClock(999999); timedOut != -1 {
		t.Fatalf("clock must pause during scoring phase")
	}

	if err := eng.ApplyAction(ActionInput{SeatIndex: 0, Type: "confirm_score"}); err != nil {
		t.Fatalf("human confirm_score failed: %v", err)
	}
	if !eng.IsFinished() {
		t.Fatalf("expected bot auto-confirm to finish game when human confirms")
	}
	// Empty board: Black 0.0 vs White 6.5 komi -> White wins!
	if eng.Outcome().WinnerSeat != 1 || eng.Outcome().WinnerSide != "white" {
		t.Fatalf("expected White to win empty board via Komi, got %+v", eng.Outcome())
	}

	// Test timeout & resign directly.
	eng2 := NewEngineWithSeed(Config{BoardSize: 9, TimeControlSec: 10}, makeGoSeats(false, false), 7)
	if to := eng2.TickClock(10000); to != 0 {
		t.Fatalf("expected black (seat 0) timeout, got %d", to)
	}
	if !eng2.IsFinished() || eng2.Outcome().WinnerSeat != 1 || eng2.Outcome().Reason != "timeout" {
		t.Fatalf("unexpected timeout outcome: %+v", eng2.Outcome())
	}

	eng3 := NewEngineWithSeed(Config{BoardSize: 9}, makeGoSeats(false, false), 8)
	if err := eng3.ApplyAction(ActionInput{SeatIndex: 1, Type: "resign"}); err != nil {
		t.Fatalf("resign failed: %v", err)
	}
	if !eng3.IsFinished() || eng3.Outcome().WinnerSeat != 0 || eng3.Outcome().Reason != "resign" {
		t.Fatalf("unexpected resign outcome: %+v", eng3.Outcome())
	}
}

func TestAITacticalCaptureAndAtariDefense(t *testing.T) {
	// Tactical capture: White stone at (1,1) in atari at (1,2) -> Hard AI (Black) captures it!
	eng := NewEngineWithSeed(Config{BoardSize: 9, AIDifficulty: AIHard}, makeGoSeats(true, true), 9)
	place(t, eng, 0, 0, 1)
	place(t, eng, 1, 1, 1)
	place(t, eng, 0, 1, 0)
	place(t, eng, 1, 8, 8)
	place(t, eng, 0, 2, 1)
	place(t, eng, 1, 8, 7)

	act, err := eng.StepAI(AIHard)
	if err != nil {
		t.Fatalf("StepAI failed: %v", err)
	}
	r, _ := intPayload(act.Payload, "row")
	c, _ := intPayload(act.Payload, "col")
	if act.Type != "place" || r != 1 || c != 2 {
		t.Fatalf("expected Hard AI to capture at (1,2), got %+v", act)
	}

	// Atari defense: Black 2-stone group {(4,4),(4,5)} in atari with single liberty (4,6) -> Hard AI saves it!
	engSave := NewEngineWithSeed(Config{BoardSize: 9, AIDifficulty: AIHard}, makeGoSeats(true, true), 12)
	place(t, engSave, 0, 4, 4) // B
	place(t, engSave, 1, 3, 4) // W
	place(t, engSave, 0, 4, 5) // B
	place(t, engSave, 1, 3, 5) // W
	place(t, engSave, 0, 0, 0) // B tenuki
	place(t, engSave, 1, 5, 4) // W
	place(t, engSave, 0, 0, 1) // B tenuki
	place(t, engSave, 1, 5, 5) // W
	place(t, engSave, 0, 0, 2) // B tenuki
	place(t, engSave, 1, 4, 3) // W -> Black {(4,4),(4,5)} now has 1 liberty at (4,6)!

	saveAct, err := engSave.StepAI(AIHard)
	if err != nil {
		t.Fatalf("StepAI defense failed: %v", err)
	}
	sr, _ := intPayload(saveAct.Payload, "row")
	sc, _ := intPayload(saveAct.Payload, "col")
	if saveAct.Type != "place" || sr != 4 || sc != 6 {
		t.Fatalf("expected Hard AI to save atari group at (4,6), got %+v", saveAct)
	}

	// Eye preservation: surrounded own corner eye at (0,0) must not be filled by AI.
	engEye := NewEngineWithSeed(Config{BoardSize: 9}, makeGoSeats(true, true), 10)
	engEye.board[0*9+1] = Black
	engEye.board[1*9+0] = Black
	engEye.board[1*9+1] = Black
	ba := analyzeBoard(&engEye.board, 9)
	if !isOwnTrueEye(&engEye.board, &ba, 9, 0, 0, Black) {
		t.Fatalf("expected corner (0,0) surrounded by Black to be recognized as true eye")
	}
}

func TestFullAIvsAIGames9x9And13x13And19x19(t *testing.T) {
	cases := []struct {
		name string
		size int
		diff AIDifficulty
		seed int64
	}{
		{"9x9_easy", 9, AIEasy, 11},
		{"9x9_medium", 9, AIMedium, 22},
		{"9x9_hard", 9, AIHard, 33},
		{"13x13_medium", 13, AIMedium, 44},
		{"19x19_medium", 19, AIMedium, 55},
		{"19x19_hard", 19, AIHard, 66},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eng := NewEngineWithSeed(Config{
				BoardSize:    tc.size,
				AIDifficulty: tc.diff,
			}, makeGoSeats(true, true), tc.seed)

			maxSteps := tc.size*tc.size*2 + 20
			steps := 0
			for !eng.IsFinished() && steps < maxSteps {
				act, err := eng.StepAI(tc.diff)
				if err != nil {
					t.Fatalf("StepAI failed at step %d: %v", steps, err)
				}
				if err := eng.ApplyAction(act); err != nil {
					t.Fatalf("ApplyAction(%+v) failed at step %d: %v", act, steps, err)
				}
				steps++
			}
			if !eng.IsFinished() {
				t.Fatalf("AI-vs-AI %s did not finish within %d steps (phase=%s moves=%d)", tc.name, maxSteps, eng.phase, len(eng.moves))
			}

			out := eng.Outcome()
			if !out.Finished || out.Reason != "score" || out.SummaryText == "" {
				t.Fatalf("unexpected outcome for %s: %+v", tc.name, out)
			}

			// Verify GoSnapshot JSON keys match Section 4D verbatim.
			raw, err := json.Marshal(eng.SnapshotForViewer(0))
			if err != nil {
				t.Fatalf("json.Marshal failed: %v", err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("json.Unmarshal failed: %v", err)
			}
			for _, key := range []string{
				"boardSize", "komi", "phase", "board", "turn", "koPoint",
				"capturesBlack", "capturesWhite", "consecutivePasses", "lastMove",
				"atariPoints", "territoryMap", "deadStones", "scoreConfirmedBy",
				"scoreBreakdown", "moves", "timeLeftMs", "outcome",
			} {
				if _, ok := decoded[key]; !ok {
					t.Fatalf("missing contract key %q in GoSnapshot JSON", key)
				}
			}
		})
	}
}
