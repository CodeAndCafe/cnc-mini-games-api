package xiangqi

import (
	"testing"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
)

func testSeats() []boardgame.SeatConfig {
	return []boardgame.SeatConfig{
		{SeatIndex: 0, ActorID: "r0", DisplayName: "Đỏ", SeatSide: SideRed},
		{SeatIndex: 1, ActorID: "b1", DisplayName: "Đen", SeatSide: SideBlack},
	}
}

func move(e *Engine, seat, fr, fc, tr, tc int) error {
	return e.ApplyAction(boardgame.ActionInput{
		SeatIndex: seat,
		Type:      "move",
		Payload: map[string]any{
			"fromRow": fr,
			"fromCol": fc,
			"toRow":   tr,
			"toCol":   tc,
		},
	})
}

func TestXiangqiElephantEyeRiverAndHorseLegBlocks(t *testing.T) {
	e := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameXiangqi), 1)
	var b [10][9]string
	b[9][4] = "rK"
	b[0][3] = "bK"
	b[5][2] = "rE" // At river edge
	b[7][4] = "rE" // Center elephant
	b[6][3] = "rP" // Blocks eye between (5,2) and (7,4)
	b[8][4] = "rH" // Horse
	b[7][4] = "rE" // Also blocks upward horse leg (7,4)!
	e.pos = positionState{board: b, turn: SideRed}

	// Elephant at (5,2) CANNOT cross river to (3,4)
	if err := move(e, 0, 5, 2, 3, 4); err == nil {
		t.Fatal("expected Elephant crossing river to fail")
	}
	// Elephant at (5,2) CANNOT jump over blocked eye (6,3) to (7,4)
	if err := move(e, 0, 5, 2, 7, 4); err == nil {
		t.Fatal("expected Elephant blocked by eye to fail")
	}
	// Horse at (8,4) CANNOT move up to (6,3) or (6,5) because leg (7,4) is occupied
	if err := move(e, 0, 8, 4, 6, 5); err == nil {
		t.Fatal("expected Horse blocked by leg to fail")
	}
	// Horse at (8,4) CAN move right to (7,6) because leg (8,5) is empty
	if err := move(e, 0, 8, 4, 7, 6); err != nil {
		t.Fatalf("expected unblocked Horse move to succeed, got %v", err)
	}
}

func TestXiangqiCannonExactOneScreenCaptureAndScreenPos(t *testing.T) {
	e := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameXiangqi), 2)
	var b [10][9]string
	b[9][4] = "rK"
	b[0][3] = "bK"
	b[7][1] = "rC"
	b[5][1] = "rP" // Screen 1
	b[2][1] = "bR" // Target behind 1 screen
	b[0][1] = "bH" // Target behind 2 screens
	e.pos = positionState{board: b, turn: SideRed}

	// Verify snapshot legalMoves includes screenPos=(5,1) for (7,1)->(2,1)
	snap := e.SnapshotForViewer(0).(XiangqiSnapshot)
	foundScreen := false
	for _, lm := range snap.LegalMoves {
		if lm.FromRow == 7 && lm.FromCol == 1 && lm.ToRow == 2 && lm.ToCol == 1 {
			if lm.IsCapture && lm.ScreenPos != nil && lm.ScreenPos.Row == 5 && lm.ScreenPos.Col == 1 {
				foundScreen = true
			}
		}
	}
	if !foundScreen {
		t.Fatal("expected Cannon capture move to carry exact screenPos (5,1)")
	}

	// Jumping over 2 screens to (0,1) MUST fail
	if err := move(e, 0, 7, 1, 0, 1); err == nil {
		t.Fatal("expected Cannon jumping 2 screens to fail")
	}
	// Non-capture jump over screen to (4,1) MUST fail
	if err := move(e, 0, 7, 1, 4, 1); err == nil {
		t.Fatal("expected Cannon non-capture jump over screen to fail")
	}
	// Exact 1-screen capture (7,1)->(2,1) MUST succeed
	if err := move(e, 0, 7, 1, 2, 1); err != nil {
		t.Fatalf("expected Cannon 1-screen capture to succeed, got %v", err)
	}
	if e.pos.board[2][1] != "rC" || len(e.capturedByRed) != 1 {
		t.Fatalf("unexpected board after Cannon capture")
	}
}

func TestXiangqiSoldierRiverAndFlyingGeneralBan(t *testing.T) {
	e := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameXiangqi), 3)
	var b [10][9]string
	b[9][4] = "rK"
	b[0][4] = "bK"
	b[5][4] = "rP" // Only blocker between facing generals! Also before river!
	b[4][2] = "rP" // Already crossed river
	e.pos = positionState{board: b, turn: SideRed}

	// Pre-river soldier at (5,4) cannot move sideways
	if err := move(e, 0, 5, 4, 5, 3); err == nil {
		t.Fatal("expected pre-river soldier sideways move to fail")
	}
	// Post-river soldier at (4,2) CAN move sideways to (4,3), wait -> (5,4) stays blocking generals
	if err := move(e, 0, 4, 2, 4, 3); err != nil {
		t.Fatalf("expected post-river soldier sideways move to succeed, got %v", err)
	}

	// Flying general ban: if only (4,4) blocks rK(9,4) and bK(0,4), moving (4,4) sideways MUST be rejected!
	e2 := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameXiangqi), 4)
	var b2 [10][9]string
	b2[9][4] = "rK"
	b2[0][4] = "bK"
	b2[4][4] = "rP"
	e2.pos = positionState{board: b2, turn: SideRed}
	if err := move(e2, 0, 4, 4, 4, 3); err == nil {
		t.Fatal("expected Flying General (Lo Mat Tuong) exposing move to be rejected")
	}
}

func TestXiangqiStalemateIsLossAnd120PlyDraw(t *testing.T) {
	// Stalemate (Khon Tuong): Black king at (0,3) NOT in check, but all moves put it in check -> Red WINS!
	e := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameXiangqi), 5)
	var b [10][9]string
	b[9][5] = "rK"
	b[0][3] = "bK"
	b[1][5] = "rR" // Controls row 1 -> bK cannot move to (1,3)
	b[5][4] = "rR" // Moves from (5,4) to (2,4) controlling col 4 -> bK cannot move to (0,4)!
	e.pos = positionState{board: b, turn: SideRed}

	if err := move(e, 0, 5, 4, 2, 4); err != nil {
		t.Fatalf("move rR (5,4)->(2,4) failed: %v", err)
	}
	if !e.IsFinished() {
		t.Fatal("expected Xiangqi stalemate to end the match")
	}
	out := e.Outcome()
	if out.WinnerSeat != 0 || out.WinnerSide != SideRed || out.Reason != "stalemate" {
		t.Fatalf("expected Red win by stalemate (Khon Tuong), got %+v", out)
	}

	// 120-ply non-capture draw
	e120 := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameXiangqi), 6)
	e120.pos.nonCapturePlies = 119
	if err := move(e120, 0, 7, 1, 7, 4); err != nil {
		t.Fatalf("120th ply move failed: %v", err)
	}
	if !e120.IsFinished() || e120.Outcome().Reason != "draw_120_ply" || e120.Outcome().WinnerSeat != -1 {
		t.Fatalf("expected draw_120_ply, got %+v", e120.Outcome())
	}
}

func TestXiangqiClockAndAISmoke(t *testing.T) {
	cfg := boardgame.DefaultConfig(boardgame.GameXiangqi)
	cfg.TimeControlSec = 10
	cfg.IncrementSec = 3
	e := NewEngine(testSeats(), cfg, 77)
	if err := move(e, 0, 7, 1, 7, 4); err != nil {
		t.Fatalf("central cannon opening failed: %v", err)
	}
	if e.SeatTimeLeftMs(0) != 13000 {
		t.Fatalf("expected red clock 13000ms after +3s increment, got %d", e.SeatTimeLeftMs(0))
	}
	if timedOut := e.TickClock(10001); timedOut != 1 || !e.IsFinished() || e.Outcome().WinnerSeat != 0 {
		t.Fatalf("expected black timeout win for red, got timedOut=%d out=%+v", timedOut, e.Outcome())
	}

	for _, diff := range []boardgame.AIDifficulty{boardgame.AIEasy, boardgame.AIMedium, boardgame.AIHard} {
		eAI := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameXiangqi), 888)
		for ply := 0; ply < 12 && !eAI.IsFinished(); ply++ {
			if _, err := eAI.StepAI(diff); err != nil {
				t.Fatalf("StepAI(%s) ply %d failed: %v", diff, ply, err)
			}
		}
		if len(eAI.moves) == 0 {
			t.Fatalf("expected AI (%s) to play moves", diff)
		}
	}
}
