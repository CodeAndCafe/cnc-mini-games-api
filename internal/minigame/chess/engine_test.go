package chess

import (
	"testing"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
)

func testSeats() []boardgame.SeatConfig {
	return []boardgame.SeatConfig{
		{SeatIndex: 0, ActorID: "p0", DisplayName: "Trắng", SeatSide: ColorWhite},
		{SeatIndex: 1, ActorID: "p1", DisplayName: "Đen", SeatSide: ColorBlack},
	}
}

func playMoves(t *testing.T, e *Engine, moves [][2]string) {
	t.Helper()
	for i, mv := range moves {
		seat := e.CurrentTurnSeat()
		err := e.ApplyAction(boardgame.ActionInput{
			SeatIndex: seat,
			Type:      "move",
			Payload:   map[string]any{"from": mv[0], "to": mv[1]},
		})
		if err != nil {
			t.Fatalf("move #%d (%s->%s) failed: %v", i+1, mv[0], mv[1], err)
		}
	}
}

func TestChessScholarsMateAndSAN(t *testing.T) {
	e := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameChess), 42)
	playMoves(t, e, [][2]string{
		{"e2", "e4"}, {"e7", "e5"},
		{"f1", "c4"}, {"b8", "c6"},
		{"d1", "h5"}, {"g8", "f6"},
		{"h5", "f7"},
	})
	if !e.IsFinished() {
		t.Fatal("expected checkmate after Qh5xf7#")
	}
	out := e.Outcome()
	if out.WinnerSeat != 0 || out.WinnerSide != ColorWhite || out.Reason != "checkmate" {
		t.Fatalf("unexpected outcome: %+v", out)
	}
	snap := e.SnapshotForViewer(0).(ChessSnapshot)
	if snap.LastMove == nil || snap.LastMove.SAN != "Qxf7#" {
		t.Fatalf("expected SAN Qxf7#, got %+v", snap.LastMove)
	}
}

func TestChessCastlingRulesAndThroughCheckPrevention(t *testing.T) {
	e := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameChess), 1)
	// Clear f1, g1 for white king-side castling and check legal O-O
	var b [8][8]string
	b[7][4] = "wK"
	b[7][7] = "wR"
	b[7][0] = "wR"
	b[0][4] = "bK"
	b[0][5] = "bR" // Black rook attacks f1 -> blocks O-O!
	e.pos = positionState{
		board:          b,
		turn:           ColorWhite,
		castling:       CastlingRights{WK: true, WQ: true, BK: false, BQ: false},
		enPassantR:     -1,
		enPassantC:     -1,
		fullMoveNumber: 1,
	}

	// O-O must be rejected because f1 is attacked
	if err := e.ApplyAction(boardgame.ActionInput{
		SeatIndex: 0, Type: "move", Payload: map[string]any{"from": "e1", "to": "g1"},
	}); err == nil {
		t.Fatal("expected castling through check on f1 to fail")
	}

	// O-O-O must succeed because d1 and c1 are safe
	if err := e.ApplyAction(boardgame.ActionInput{
		SeatIndex: 0, Type: "move", Payload: map[string]any{"from": "e1", "to": "c1"},
	}); err != nil {
		t.Fatalf("expected O-O-O to succeed, got %v", err)
	}
	if e.pos.board[7][2] != "wK" || e.pos.board[7][3] != "wR" {
		t.Fatalf("unexpected board after O-O-O: c1=%s d1=%s", e.pos.board[7][2], e.pos.board[7][3])
	}
	if e.lastMove.SAN != "O-O-O" {
		t.Fatalf("expected SAN O-O-O, got %s", e.lastMove.SAN)
	}
}

func TestChessEnPassantAndHorizontalPinGuard(t *testing.T) {
	// 1. Standard en passant
	e := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameChess), 7)
	playMoves(t, e, [][2]string{
		{"e2", "e4"}, {"a7", "a6"},
		{"e4", "e5"}, {"d7", "d5"},
		{"e5", "d6"},
	})
	if e.pos.board[3][3] != "" || e.pos.board[2][3] != "wP" {
		t.Fatalf("en passant failed: d5=%q d6=%q", e.pos.board[3][3], e.pos.board[2][3])
	}

	// 2. Horizontal pin guard: wK on a5, wP on d5, bP on e5, bR on h5 -> d5xe6 leaves wK in check!
	e2 := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameChess), 8)
	var b [8][8]string
	b[3][0] = "wK"
	b[3][3] = "wP"
	b[3][4] = "bP"
	b[3][7] = "bR"
	b[0][0] = "bK"
	e2.pos = positionState{
		board:      b,
		turn:       ColorWhite,
		enPassantR: 2,
		enPassantC: 4,
	}
	if err := e2.ApplyAction(boardgame.ActionInput{
		SeatIndex: 0, Type: "move", Payload: map[string]any{"from": "d5", "to": "e6"},
	}); err == nil {
		t.Fatal("expected horizontally pinned en passant to be rejected")
	}
}

func TestChessPromotionAllFourPieces(t *testing.T) {
	for _, promo := range []struct {
		code string
		want string
	}{{"q", "wQ"}, {"r", "wR"}, {"b", "wB"}, {"n", "wN"}} {
		e := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameChess), 3)
		var b [8][8]string
		b[1][0] = "wP"
		b[7][4] = "wK"
		b[0][7] = "bK"
		e.pos = positionState{board: b, turn: ColorWhite, enPassantR: -1, enPassantC: -1}
		if err := e.ApplyAction(boardgame.ActionInput{
			SeatIndex: 0, Type: "move", Payload: map[string]any{"from": "a7", "to": "a8", "promotion": promo.code},
		}); err != nil {
			t.Fatalf("promotion %s failed: %v", promo.code, err)
		}
		if e.pos.board[0][0] != promo.want {
			t.Fatalf("promotion %s produced %q, want %q", promo.code, e.pos.board[0][0], promo.want)
		}
	}
}

func TestChessStalemateInsufficientMaterial50MoveAndThreefold(t *testing.T) {
	// Stalemate: bK on h8, wQ on f7, wK on h6 -> Black has 0 legal moves and is not in check
	eStale := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameChess), 11)
	var b [8][8]string
	b[0][7] = "bK"
	b[1][4] = "wQ" // moves e7 -> f7
	b[2][7] = "wK"
	eStale.pos = positionState{board: b, turn: ColorWhite, enPassantR: -1, enPassantC: -1}
	playMoves(t, eStale, [][2]string{{"e7", "f7"}})
	if !eStale.IsFinished() || eStale.Outcome().Reason != "stalemate" || eStale.Outcome().WinnerSeat != -1 {
		t.Fatalf("expected stalemate draw, got %+v", eStale.Outcome())
	}

	// Insufficient material (K+B vs K+B same color)
	var ins [8][8]string
	ins[0][0] = "bK"
	ins[7][7] = "wK"
	ins[2][2] = "wB"
	ins[4][4] = "bB"
	if !isInsufficientMaterial(&ins) {
		t.Fatal("expected K+B vs K+B same color to be insufficient material")
	}
	ins[4][4] = ""
	ins[4][3] = "bB" // opposite color square
	if isInsufficientMaterial(&ins) {
		t.Fatal("expected K+B vs K+B opposite color NOT to be insufficient material")
	}

	// Threefold repetition via Nf3-Ng1 / Nf6-Ng8 loop
	eRep := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameChess), 12)
	playMoves(t, eRep, [][2]string{
		{"g1", "f3"}, {"g8", "f6"}, {"f3", "g1"}, {"f6", "g8"},
		{"g1", "f3"}, {"g8", "f6"}, {"f3", "g1"}, {"f6", "g8"},
	})
	if !eRep.IsFinished() || eRep.Outcome().Reason != "threefold_repetition" {
		t.Fatalf("expected threefold_repetition draw, got %+v", eRep.Outcome())
	}

	// 50-move draw
	e50 := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameChess), 13)
	e50.pos.halfMoveClock = 99
	playMoves(t, e50, [][2]string{{"g1", "f3"}})
	if !e50.IsFinished() || e50.Outcome().Reason != "fifty_move" {
		t.Fatalf("expected fifty_move draw, got %+v", e50.Outcome())
	}
}

func TestChessDrawOffersResignClockAndAIPlay(t *testing.T) {
	cfg := boardgame.DefaultConfig(boardgame.GameChess)
	cfg.TimeControlSec = 10
	cfg.IncrementSec = 2
	e := NewEngine(testSeats(), cfg, 99)

	// Move adds 2s increment to white
	playMoves(t, e, [][2]string{{"e2", "e4"}})
	if e.SeatTimeLeftMs(0) != 12000 {
		t.Fatalf("expected white clock 12000ms after +2s increment, got %d", e.SeatTimeLeftMs(0))
	}

	// Draw offer + accept
	if err := e.ApplyAction(boardgame.ActionInput{SeatIndex: 0, Type: "offer_draw"}); err != nil {
		t.Fatalf("offer_draw: %v", err)
	}
	if err := e.ApplyAction(boardgame.ActionInput{SeatIndex: 1, Type: "accept_draw"}); err != nil {
		t.Fatalf("accept_draw: %v", err)
	}
	if !e.IsFinished() || e.Outcome().Reason != "draw_agreed" {
		t.Fatalf("expected draw_agreed, got %+v", e.Outcome())
	}

	// Clock timeout
	eTime := NewEngine(testSeats(), cfg, 100)
	if timedOut := eTime.TickClock(10001); timedOut != 0 || !eTime.IsFinished() || eTime.Outcome().WinnerSeat != 1 {
		t.Fatalf("expected seat 0 timeout win for seat 1, got timedOut=%d out=%+v", timedOut, eTime.Outcome())
	}

	// AI vs AI smoke play (3 tiers)
	for _, diff := range []boardgame.AIDifficulty{boardgame.AIEasy, boardgame.AIMedium, boardgame.AIHard} {
		eAI := NewEngine(testSeats(), boardgame.DefaultConfig(boardgame.GameChess), 777)
		for ply := 0; ply < 16 && !eAI.IsFinished(); ply++ {
			if _, err := eAI.StepAI(diff); err != nil {
				t.Fatalf("StepAI(%s) ply %d failed: %v", diff, ply, err)
			}
		}
		if len(eAI.moves) == 0 {
			t.Fatalf("expected AI (%s) to play moves", diff)
		}
	}
}
