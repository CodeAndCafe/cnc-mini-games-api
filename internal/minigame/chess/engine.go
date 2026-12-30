package chess

import (
	"fmt"
	"math/rand"
	"strings"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
)

// Engine implements boardgame.Engine for full FIDE Chess.
type Engine struct {
	pos             positionState
	cfg             boardgame.MatchConfig
	seats           []boardgame.SeatConfig
	timeLeftMs      [2]int64
	incrementMs     int64
	hasClock        bool
	capturedByWhite []string
	capturedByBlack []string
	moves           []MoveRecord
	lastMove        *LastMoveDTO
	drawOfferBy     string
	repCounts       map[string]int
	outcome         boardgame.MatchOutcome
	rng             *rand.Rand
}

var _ boardgame.Engine = (*Engine)(nil)

// NewEngine initializes a fresh FIDE Chess match with optional deterministic seed.
func NewEngine(seats []boardgame.SeatConfig, cfg boardgame.MatchConfig, seed int64) *Engine {
	if cfg.TimeControlSec < 0 {
		cfg.TimeControlSec = 0
	}
	if cfg.IncrementSec < 0 {
		cfg.IncrementSec = 0
	}
	if seed == 0 {
		seed = 202701
	}
	pos := initialPosition()
	hasClock := cfg.TimeControlSec > 0
	initMs := int64(cfg.TimeControlSec) * 1000
	e := &Engine{
		pos:             pos,
		cfg:             cfg,
		seats:           append([]boardgame.SeatConfig(nil), seats...),
		timeLeftMs:      [2]int64{initMs, initMs},
		incrementMs:     int64(cfg.IncrementSec) * 1000,
		hasClock:        hasClock,
		capturedByWhite: []string{},
		capturedByBlack: []string{},
		moves:           []MoveRecord{},
		repCounts:       make(map[string]int, 64),
		rng:             rand.New(rand.NewSource(seed)),
	}
	e.repCounts[positionRepetitionKey(&e.pos)] = 1
	return e
}

func (e *Engine) Slug() boardgame.GameSlug { return boardgame.GameChess }

func (e *Engine) CurrentTurnSeat() int { return colorToSeat(e.pos.turn) }

func (e *Engine) IsFinished() bool { return e.outcome.Finished }

func (e *Engine) Outcome() boardgame.MatchOutcome { return e.outcome }

func (e *Engine) SeatTimeLeftMs(seatIndex int) int64 {
	if seatIndex < 0 || seatIndex > 1 {
		return 0
	}
	return e.timeLeftMs[seatIndex]
}

// TickClock advances the active player's clock by elapsedMs. Returns timed-out seat (0/1) or -1.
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
	winnerSide := seatToColor(winnerSeat)
	winnerLabel := "Trắng"
	if winnerSide == ColorBlack {
		winnerLabel = "Đen"
	}
	scores := []int{0, 0}
	scores[winnerSeat] = 1
	e.outcome = boardgame.MatchOutcome{
		Finished:    true,
		WinnerSeat:  winnerSeat,
		WinnerSide:  winnerSide,
		Reason:      "resign",
		Scores:      scores,
		SummaryText: fmt.Sprintf("Quân %s thắng do đối thủ xin thua", winnerLabel),
	}
	e.drawOfferBy = ""
	return nil
}

// ForceTimeout ends the match with seatIndex losing on time (or draw if opponent lacks mating material).
func (e *Engine) ForceTimeout(seatIndex int) error {
	if e.outcome.Finished {
		return ErrGameFinished
	}
	if seatIndex < 0 || seatIndex > 1 {
		return ErrInvalidAction
	}
	e.timeLeftMs[seatIndex] = 0
	winnerSeat := 1 - seatIndex
	winnerSide := seatToColor(winnerSeat)
	winnerLabel := "Trắng"
	if winnerSide == ColorBlack {
		winnerLabel = "Đen"
	}
	scores := []int{0, 0}
	scores[winnerSeat] = 1
	e.outcome = boardgame.MatchOutcome{
		Finished:    true,
		WinnerSeat:  winnerSeat,
		WinnerSide:  winnerSide,
		Reason:      "timeout",
		Scores:      scores,
		SummaryText: fmt.Sprintf("Quân %s thắng do đối thủ hết thời gian", winnerLabel),
	}
	e.drawOfferBy = ""
	return nil
}

// ApplyAction validates and applies one move or match control action.
func (e *Engine) ApplyAction(in boardgame.ActionInput) error {
	if e.outcome.Finished {
		return ErrGameFinished
	}
	if in.SeatIndex < 0 || in.SeatIndex > 1 {
		return ErrInvalidAction
	}
	actType := strings.ToLower(strings.TrimSpace(in.Type))
	actorColor := seatToColor(in.SeatIndex)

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
		e.drawOfferBy = actorColor
		return nil

	case "decline_draw":
		if e.drawOfferBy == "" || e.drawOfferBy == actorColor {
			return ErrNoDrawOffer
		}
		e.drawOfferBy = ""
		return nil

	case "accept_draw":
		if e.drawOfferBy == "" || e.drawOfferBy == actorColor {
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
		if actorColor != e.pos.turn {
			return ErrNotYourTurn
		}
		fromSq, _ := in.Payload["from"].(string)
		toSq, _ := in.Payload["to"].(string)
		promoStr, _ := in.Payload["promotion"].(string)
		fr, fc, ok1 := parseSquare(strings.TrimSpace(fromSq))
		tr, tc, ok2 := parseSquare(strings.TrimSpace(toSq))
		if !ok1 || !ok2 {
			return ErrIllegalMove
		}
		var wantPromo byte
		if p := strings.ToLower(strings.TrimSpace(promoStr)); len(p) > 0 {
			switch p[0] {
			case 'q', 'r', 'b', 'n':
				wantPromo = p[0]
			default:
				return ErrIllegalMove
			}
		}

		legal := generateLegalMoves(&e.pos)
		var matched *internalMove
		for i := range legal {
			m := &legal[i]
			if m.fromR == fr && m.fromC == fc && m.toR == tr && m.toC == tc {
				if m.promotion != 0 {
					targetPromo := wantPromo
					if targetPromo == 0 {
						targetPromo = 'q'
					}
					if m.promotion != targetPromo {
						continue
					}
				}
				matched = m
				break
			}
		}
		if matched == nil {
			return ErrIllegalMove
		}

		e.commitMove(*matched, legal)
		return nil

	default:
		return ErrInvalidAction
	}
}

func (e *Engine) commitMove(m internalMove, allLegal []internalMove) {
	moverColor := e.pos.turn
	moverSeat := colorToSeat(moverColor)
	san := formatSAN(&e.pos, m, allLegal)

	if m.captured != "" {
		if moverColor == ColorWhite {
			e.capturedByWhite = append(e.capturedByWhite, m.captured)
		} else {
			e.capturedByBlack = append(e.capturedByBlack, m.captured)
		}
	}

	e.pos = applyInternalMove(e.pos, m)
	if e.hasClock && e.incrementMs > 0 {
		e.timeLeftMs[moverSeat] += e.incrementMs
	}
	e.drawOfferBy = ""

	fromSq := toSquare(m.fromR, m.fromC)
	toSq := toSquare(m.toR, m.toC)
	e.lastMove = &LastMoveDTO{
		From:     fromSq,
		To:       toSq,
		SAN:      san,
		Piece:    m.piece,
		Captured: m.captured,
	}
	e.moves = append(e.moves, MoveRecord{
		Ply:   len(e.moves) + 1,
		Color: moverColor,
		SAN:   san,
		From:  fromSq,
		To:    toSq,
	})

	key := positionRepetitionKey(&e.pos)
	e.repCounts[key]++

	e.evaluateOutcome(moverSeat, moverColor, key)
}

func (e *Engine) evaluateOutcome(lastMoverSeat int, lastMoverColor, posKey string) {
	nextLegal := generateLegalMoves(&e.pos)
	inChk := isInCheck(&e.pos.board, e.pos.turn)

	if len(nextLegal) == 0 {
		if inChk {
			scores := []int{0, 0}
			scores[lastMoverSeat] = 1
			winLabel := "Trắng"
			if lastMoverColor == ColorBlack {
				winLabel = "Đen"
			}
			e.outcome = boardgame.MatchOutcome{
				Finished:    true,
				WinnerSeat:  lastMoverSeat,
				WinnerSide:  lastMoverColor,
				Reason:      "checkmate",
				Scores:      scores,
				SummaryText: fmt.Sprintf("Chiếu hết! Quân %s giành chiến thắng", winLabel),
			}
		} else {
			e.outcome = boardgame.MatchOutcome{
				Finished:    true,
				WinnerSeat:  -1,
				WinnerSide:  "draw",
				Reason:      "stalemate",
				Scores:      []int{0, 0},
				SummaryText: "Hòa cờ do hết nước đi hợp lệ (Stalemate)",
			}
		}
		return
	}

	if isInsufficientMaterial(&e.pos.board) {
		e.outcome = boardgame.MatchOutcome{
			Finished:    true,
			WinnerSeat:  -1,
			WinnerSide:  "draw",
			Reason:      "insufficient_material",
			Scores:      []int{0, 0},
			SummaryText: "Hòa cờ do không đủ lực lượng chiếu hết",
		}
		return
	}

	if e.pos.halfMoveClock >= 100 {
		e.outcome = boardgame.MatchOutcome{
			Finished:    true,
			WinnerSeat:  -1,
			WinnerSide:  "draw",
			Reason:      "fifty_move",
			Scores:      []int{0, 0},
			SummaryText: "Hòa cờ theo luật 50 nước không ăn quân hoặc đẩy tốt",
		}
		return
	}

	if e.repCounts[posKey] >= 3 {
		e.outcome = boardgame.MatchOutcome{
			Finished:    true,
			WinnerSeat:  -1,
			WinnerSide:  "draw",
			Reason:      "threefold_repetition",
			Scores:      []int{0, 0},
			SummaryText: "Hòa cờ do lặp lại thế cờ 3 lần",
		}
	}
}

// SnapshotForViewer builds the canonical ChessSnapshot DTO.
func (e *Engine) SnapshotForViewer(_ int) any {
	inChk := isInCheck(&e.pos.board, e.pos.turn)
	chkSq := ""
	if inChk {
		if kr, kc, ok := findKing(&e.pos.board, e.pos.turn); ok {
			chkSq = toSquare(kr, kc)
		}
	}

	var legalDTO []LegalMove
	if e.outcome.Finished {
		legalDTO = []LegalMove{}
	} else {
		allLegal := generateLegalMoves(&e.pos)
		legalDTO = make([]LegalMove, len(allLegal))
		for i, m := range allLegal {
			var promo string
			if m.promotion != 0 {
				promo = string(m.promotion)
			}
			legalDTO[i] = LegalMove{
				From:        toSquare(m.fromR, m.fromC),
				To:          toSquare(m.toR, m.toC),
				SAN:         formatSAN(&e.pos, m, allLegal),
				Promotion:   promo,
				IsCapture:   m.captured != "",
				IsCastle:    m.isCastle,
				IsEnPassant: m.isEnPassant,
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

	epSq := ""
	if e.pos.enPassantR >= 0 && e.pos.enPassantC >= 0 {
		epSq = toSquare(e.pos.enPassantR, e.pos.enPassantC)
	}

	return ChessSnapshot{
		Board:           e.pos.board,
		Turn:            e.pos.turn,
		Castling:        e.pos.castling,
		EnPassant:       epSq,
		HalfMoveClock:   e.pos.halfMoveClock,
		FullMoveNumber:  e.pos.fullMoveNumber,
		InCheck:         inChk,
		CheckSquare:     chkSq,
		LegalMoves:      legalDTO,
		LastMove:        lastCopy,
		CapturedByWhite: append([]string{}, e.capturedByWhite...),
		CapturedByBlack: append([]string{}, e.capturedByBlack...),
		MaterialDiff:    computeMaterialDiff(&e.pos.board),
		Moves:           append([]MoveRecord{}, e.moves...),
		DrawOfferBy:     e.drawOfferBy,
		TimeLeftMs:      TimeLeftDTO{White: e.timeLeftMs[0], Black: e.timeLeftMs[1]},
		Outcome:         outCopy,
	}
}
