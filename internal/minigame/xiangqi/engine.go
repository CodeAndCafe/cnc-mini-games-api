package xiangqi

import (
	"fmt"
	"math/rand"
	"strings"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
)

// Engine implements boardgame.Engine for official 10x9 Xiangqi (Co Tuong).
type Engine struct {
	pos             positionState
	cfg             boardgame.MatchConfig
	seats           []boardgame.SeatConfig
	timeLeftMs      [2]int64
	incrementMs     int64
	hasClock        bool
	capturedByRed   []string
	capturedByBlack []string
	moves           []MoveRecord
	lastMove        *LastMoveDTO
	drawOfferBy     string
	outcome         boardgame.MatchOutcome
	rng             *rand.Rand
}

var _ boardgame.Engine = (*Engine)(nil)

// NewEngine initializes a fresh 10x9 Xiangqi match.
func NewEngine(seats []boardgame.SeatConfig, cfg boardgame.MatchConfig, seed int64) *Engine {
	if cfg.TimeControlSec < 0 {
		cfg.TimeControlSec = 0
	}
	if cfg.IncrementSec < 0 {
		cfg.IncrementSec = 0
	}
	if seed == 0 {
		seed = 202702
	}
	hasClock := cfg.TimeControlSec > 0
	initMs := int64(cfg.TimeControlSec) * 1000
	return &Engine{
		pos:             initialPosition(),
		cfg:             cfg,
		seats:           append([]boardgame.SeatConfig(nil), seats...),
		timeLeftMs:      [2]int64{initMs, initMs},
		incrementMs:     int64(cfg.IncrementSec) * 1000,
		hasClock:        hasClock,
		capturedByRed:   []string{},
		capturedByBlack: []string{},
		moves:           []MoveRecord{},
		rng:             rand.New(rand.NewSource(seed)),
	}
}

func (e *Engine) Slug() boardgame.GameSlug { return boardgame.GameXiangqi }

func (e *Engine) CurrentTurnSeat() int { return sideToSeat(e.pos.turn) }

func (e *Engine) IsFinished() bool { return e.outcome.Finished }

func (e *Engine) Outcome() boardgame.MatchOutcome { return e.outcome }

func (e *Engine) SeatTimeLeftMs(seatIndex int) int64 {
	if seatIndex < 0 || seatIndex > 1 {
		return 0
	}
	return e.timeLeftMs[seatIndex]
}

// TickClock advances the active side's clock by elapsedMs. Returns timed-out seat (0/1) or -1.
func (e *Engine) TickClock(elapsedMs int64) int {
	if e.outcome.Finished || !e.hasClock || elapsedMs <= 0 {
		return -1
	}
	seat := e.CurrentTurnSeat()
	e.timeLeftMs[seat] -= elapsedMs
	if e.timeLeftMs[seat] <= 0 {
		e.timeLeftMs[seat] = 0
		_ = e.ForceTimeout(seat)
		return seat
	}
	return -1
}

// ForceResign ends the match with seatIndex resigning.
func (e *Engine) ForceResign(seatIndex int) error {
	if e.outcome.Finished {
		return ErrGameFinished
	}
	if seatIndex < 0 || seatIndex > 1 {
		return ErrInvalidAction
	}
	winnerSeat := 1 - seatIndex
	winnerSide := seatToSide(winnerSeat)
	label := "Đỏ"
	if winnerSide == SideBlack {
		label = "Đen"
	}
	scores := []int{0, 0}
	scores[winnerSeat] = 1
	e.outcome = boardgame.MatchOutcome{
		Finished:    true,
		WinnerSeat:  winnerSeat,
		WinnerSide:  winnerSide,
		Reason:      "resign",
		Scores:      scores,
		SummaryText: fmt.Sprintf("Bên %s thắng do đối thủ xin thua", label),
	}
	e.drawOfferBy = ""
	return nil
}

// ForceTimeout ends the match with seatIndex losing on time.
func (e *Engine) ForceTimeout(seatIndex int) error {
	if e.outcome.Finished {
		return ErrGameFinished
	}
	if seatIndex < 0 || seatIndex > 1 {
		return ErrInvalidAction
	}
	e.timeLeftMs[seatIndex] = 0
	winnerSeat := 1 - seatIndex
	winnerSide := seatToSide(winnerSeat)
	label := "Đỏ"
	if winnerSide == SideBlack {
		label = "Đen"
	}
	scores := []int{0, 0}
	scores[winnerSeat] = 1
	e.outcome = boardgame.MatchOutcome{
		Finished:    true,
		WinnerSeat:  winnerSeat,
		WinnerSide:  winnerSide,
		Reason:      "timeout",
		Scores:      scores,
		SummaryText: fmt.Sprintf("Bên %s thắng do đối thủ hết thời gian", label),
	}
	e.drawOfferBy = ""
	return nil
}

func payloadInt(payload map[string]any, key string) (int, bool) {
	if payload == nil {
		return 0, false
	}
	raw, ok := payload[key]
	if !ok || raw == nil {
		return 0, false
	}
	switch v := raw.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	default:
		return 0, false
	}
}

// ApplyAction validates and applies one Xiangqi move or match control action.
func (e *Engine) ApplyAction(in boardgame.ActionInput) error {
	if e.outcome.Finished {
		return ErrGameFinished
	}
	if in.SeatIndex < 0 || in.SeatIndex > 1 {
		return ErrInvalidAction
	}
	actType := strings.ToLower(strings.TrimSpace(in.Type))
	actorSide := seatToSide(in.SeatIndex)

	switch actType {
	case "resign":
		return e.ForceResign(in.SeatIndex)

	case "claim_timeout":
		if !e.hasClock {
			return ErrInvalidAction
		}
		oppSeat := 1 - in.SeatIndex
		if e.timeLeftMs[oppSeat] > 0 {
			return ErrInvalidAction
		}
		return e.ForceTimeout(oppSeat)

	case "offer_draw":
		e.drawOfferBy = actorSide
		return nil

	case "decline_draw":
		if e.drawOfferBy == "" || e.drawOfferBy == actorSide {
			return ErrNoDrawOffer
		}
		e.drawOfferBy = ""
		return nil

	case "accept_draw":
		if e.drawOfferBy == "" || e.drawOfferBy == actorSide {
			return ErrNoDrawOffer
		}
		e.drawOfferBy = ""
		e.outcome = boardgame.MatchOutcome{
			Finished:    true,
			WinnerSeat:  -1,
			WinnerSide:  "draw",
			Reason:      "draw_agreed",
			Scores:      []int{0, 0},
			SummaryText: "Hai kỳ thủ đồng ý hòa cờ",
		}
		return nil

	case "move":
		if actorSide != e.pos.turn {
			return ErrNotYourTurn
		}
		fr, ok1 := payloadInt(in.Payload, "fromRow")
		fc, ok2 := payloadInt(in.Payload, "fromCol")
		tr, ok3 := payloadInt(in.Payload, "toRow")
		tc, ok4 := payloadInt(in.Payload, "toCol")
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return ErrIllegalMove
		}
		legal := generateLegalMoves(&e.pos)
		var matched *internalMove
		for i := range legal {
			m := &legal[i]
			if m.fromRow == fr && m.fromCol == fc && m.toRow == tr && m.toCol == tc {
				matched = m
				break
			}
		}
		if matched == nil {
			return ErrIllegalMove
		}
		e.commitMove(*matched)
		return nil

	default:
		return ErrInvalidAction
	}
}

func (e *Engine) commitMove(m internalMove) {
	moverSide := e.pos.turn
	moverSeat := sideToSeat(moverSide)
	notation := formatNotation(m)

	if m.captured != "" {
		if moverSide == SideRed {
			e.capturedByRed = append(e.capturedByRed, m.captured)
		} else {
			e.capturedByBlack = append(e.capturedByBlack, m.captured)
		}
	}

	e.pos = applyInternalMove(e.pos, m)
	if e.hasClock && e.incrementMs > 0 {
		e.timeLeftMs[moverSeat] += e.incrementMs
	}
	e.drawOfferBy = ""

	e.lastMove = &LastMoveDTO{
		FromRow:  m.fromRow,
		FromCol:  m.fromCol,
		ToRow:    m.toRow,
		ToCol:    m.toCol,
		Piece:    m.piece,
		Captured: m.captured,
		Notation: notation,
	}
	e.moves = append(e.moves, MoveRecord{
		Ply:      len(e.moves) + 1,
		Side:     moverSide,
		Notation: notation,
		FromRow:  m.fromRow,
		FromCol:  m.fromCol,
		ToRow:    m.toRow,
		ToCol:    m.toCol,
	})

	e.evaluateOutcome(moverSeat, moverSide)
}

func (e *Engine) evaluateOutcome(lastMoverSeat int, lastMoverSide string) {
	nextLegal := generateLegalMoves(&e.pos)
	if len(nextLegal) == 0 {
		// In official Xiangqi, BOTH checkmate AND stalemate (Khon Tuong) are a WIN for the opponent!
		inChk := isInCheck(&e.pos.board, e.pos.turn)
		scores := []int{0, 0}
		scores[lastMoverSeat] = 1
		winLabel := "Đỏ"
		if lastMoverSide == SideBlack {
			winLabel = "Đen"
		}
		reason := "stalemate"
		summary := fmt.Sprintf("Khốn Tướng! Bên %s giành chiến thắng", winLabel)
		if inChk {
			reason = "checkmate"
			summary = fmt.Sprintf("Chiếu bí! Bên %s giành chiến thắng", winLabel)
		}
		e.outcome = boardgame.MatchOutcome{
			Finished:    true,
			WinnerSeat:  lastMoverSeat,
			WinnerSide:  lastMoverSide,
			Reason:      reason,
			Scores:      scores,
			SummaryText: summary,
		}
		return
	}

	if e.pos.nonCapturePlies >= 120 {
		e.outcome = boardgame.MatchOutcome{
			Finished:    true,
			WinnerSeat:  -1,
			WinnerSide:  "draw",
			Reason:      "draw_120_ply",
			Scores:      []int{0, 0},
			SummaryText: "Hòa cờ sau 120 nước đi liên tiếp không ăn quân",
		}
	}
}

// SnapshotForViewer builds the canonical XiangqiSnapshot DTO.
func (e *Engine) SnapshotForViewer(_ int) any {
	inChk := isInCheck(&e.pos.board, e.pos.turn)
	var chkPos *PosDTO
	if inChk {
		if kr, kc, ok := findGeneral(&e.pos.board, e.pos.turn); ok {
			chkPos = &PosDTO{Row: kr, Col: kc}
		}
	}

	var legalDTO []LegalMove
	if e.outcome.Finished {
		legalDTO = []LegalMove{}
	} else {
		allLegal := generateLegalMoves(&e.pos)
		legalDTO = make([]LegalMove, len(allLegal))
		for i, m := range allLegal {
			var scr *PosDTO
			if m.hasScreen {
				scr = &PosDTO{Row: m.screenRow, Col: m.screenCol}
			}
			legalDTO[i] = LegalMove{
				FromRow:   m.fromRow,
				FromCol:   m.fromCol,
				ToRow:     m.toRow,
				ToCol:     m.toCol,
				Notation:  formatNotation(m),
				IsCapture: m.captured != "",
				ScreenPos: scr,
			}
		}
	}

	var lastCopy *LastMoveDTO
	if e.lastMove != nil {
		cp := *e.lastMove
		lastCopy = &cp
	}
	var outCopy *boardgame.MatchOutcome
	if e.outcome.Finished {
		cp := e.outcome
		cp.Scores = append([]int(nil), e.outcome.Scores...)
		outCopy = &cp
	}

	return XiangqiSnapshot{
		Board:           e.pos.board,
		Turn:            e.pos.turn,
		InCheck:         inChk,
		CheckPos:        chkPos,
		LegalMoves:      legalDTO,
		LastMove:        lastCopy,
		CapturedByRed:   append([]string{}, e.capturedByRed...),
		CapturedByBlack: append([]string{}, e.capturedByBlack...),
		MaterialDiff:    computeMaterialDiff(&e.pos.board),
		Moves:           append([]MoveRecord{}, e.moves...),
		DrawOfferBy:     e.drawOfferBy,
		TimeLeftMs:      TimeLeftDTO{Red: e.timeLeftMs[0], Black: e.timeLeftMs[1]},
		Outcome:         outCopy,
	}
}
