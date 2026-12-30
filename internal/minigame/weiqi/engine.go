package weiqi

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"time"
)

type Engine struct {
	cfg               Config
	boardSize         int
	komi              float64
	seats             [2]SeatConfig
	rng               *rand.Rand
	phase             Phase
	board             [MaxCells]uint8
	deadMask          [MaxCells]bool
	turn              uint8
	koPoint           *Point
	historySet        map[string]struct{}
	capturesBlack     int
	capturesWhite     int
	consecutivePasses int
	lastMove          *LastMove
	moves             []MoveRecord
	scoreConfirmedBy  ScoreConfirm
	timeLeftMs        [2]int64
	timedGame         bool
	outcome           *MatchOutcome
}

func NewEngine(cfg Config, seats []SeatConfig) *Engine {
	seed := cfg.Seed
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	return NewEngineWithSeed(cfg, seats, seed)
}

func NewEngineWithSeed(cfg Config, seats []SeatConfig, seed int64) *Engine {
	size := resolveBoardSize(cfg)
	komi := cfg.Komi
	if komi <= 0 {
		komi = DefaultKomiForSize(size)
	}
	cfg.BoardSize = size
	cfg.Komi = komi
	cfg.MaxPlayers = 2
	cfg.AIDifficulty = normalizeDifficulty(cfg.AIDifficulty)
	if !IsValidTheme(cfg.BoardTheme) {
		cfg.BoardTheme = ThemeKyotoHinoki
	}

	normSeats := normalizeSeats(seats)
	e := &Engine{
		cfg:        cfg,
		boardSize:  size,
		komi:       komi,
		seats:      normSeats,
		rng:        rand.New(rand.NewSource(seed)),
		phase:      PhasePlaying,
		turn:       Black,
		historySet: make(map[string]struct{}, 64),
		moves:      make([]MoveRecord, 0, 64),
	}
	e.historySet[boardKey(&e.board, size)] = struct{}{}

	if cfg.TimeControlSec > 0 {
		e.timedGame = true
		baseMs := int64(cfg.TimeControlSec) * 1000
		e.timeLeftMs = [2]int64{baseMs, baseMs}
	}
	return e
}

func normalizeSeats(seats []SeatConfig) [2]SeatConfig {
	var out [2]SeatConfig
	defaultSides := [2]string{"black", "white"}
	defaultNames := [2]string{"Kỳ thủ Đen", "Kỳ thủ Trắng"}
	for i := 0; i < 2; i++ {
		if i < len(seats) {
			out[i] = seats[i]
		}
		out[i].SeatIndex = i
		out[i].SeatSide = defaultSides[i]
		if out[i].ActorID == "" {
			out[i].ActorID = fmt.Sprintf("seat-%d", i)
		}
		if out[i].DisplayName == "" {
			out[i].DisplayName = defaultNames[i]
		}
	}
	return out
}

func (e *Engine) Slug() string {
	return GameSlug
}

func (e *Engine) BoardSize() int {
	return e.boardSize
}

func (e *Engine) Komi() float64 {
	return e.komi
}

func (e *Engine) CurrentTurnSeat() int {
	if e.phase == PhaseScoring {
		if !e.scoreConfirmedBy.Black && e.scoreConfirmedBy.White {
			return 0
		}
		if e.scoreConfirmedBy.Black && !e.scoreConfirmedBy.White {
			return 1
		}
	}
	return seatForColor(e.turn)
}

func (e *Engine) IsFinished() bool {
	return e.phase == PhaseFinished && e.outcome != nil && e.outcome.Finished
}

func (e *Engine) Outcome() MatchOutcome {
	if e.outcome == nil {
		_, sb := computeChineseScoring(&e.board, &e.deadMask, e.boardSize, e.komi)
		return MatchOutcome{
			Finished:   false,
			WinnerSeat: -1,
			Scores:     []int{int(math.Round(sb.BlackTotal)), int(math.Round(sb.WhiteTotal))},
		}
	}
	cp := *e.outcome
	cp.Scores = cloneInts(e.outcome.Scores)
	return cp
}

func (e *Engine) SeatTimeLeftMs(seatIndex int) int64 {
	if seatIndex < 0 || seatIndex > 1 {
		return 0
	}
	return e.timeLeftMs[seatIndex]
}

func (e *Engine) TickClock(elapsedMs int64) int {
	if e.phase != PhasePlaying || !e.timedGame || elapsedMs <= 0 {
		return -1
	}
	seat := seatForColor(e.turn)
	e.timeLeftMs[seat] -= elapsedMs
	if e.timeLeftMs[seat] <= 0 {
		e.timeLeftMs[seat] = 0
		_ = e.ForceTimeout(seat)
		return seat
	}
	return -1
}

func (e *Engine) ApplyAction(in ActionInput) error {
	if e.IsFinished() {
		return ErrGameAlreadyOver
	}
	if in.SeatIndex < 0 || in.SeatIndex > 1 {
		return ErrInvalidSeat
	}

	switch strings.TrimSpace(strings.ToLower(in.Type)) {
	case "place":
		return e.applyPlace(in)
	case "pass":
		return e.applyPass(in)
	case "toggle_dead":
		return e.applyToggleDead(in)
	case "confirm_score":
		return e.applyConfirmScore(in)
	case "resume_play":
		return e.applyResumePlay(in)
	case "resign":
		return e.ForceResign(in.SeatIndex)
	case "claim_timeout":
		return e.applyClaimTimeout(in)
	default:
		return ErrInvalidAction
	}
}

func (e *Engine) applyPlace(in ActionInput) error {
	if e.phase != PhasePlaying {
		return ErrInvalidPhase
	}
	if in.SeatIndex != seatForColor(e.turn) {
		return ErrNotYourTurn
	}
	row, okR := intPayload(in.Payload, "row")
	col, okC := intPayload(in.Payload, "col")
	if !okR || !okC {
		return ErrOutOfBounds
	}

	res, err := simulatePlace(&e.board, e.boardSize, row, col, e.turn, e.historySet)
	if err != nil {
		return err
	}

	e.board = res.nextBoard
	e.historySet[res.nextKey] = struct{}{}
	e.koPoint = res.koPoint
	e.consecutivePasses = 0

	if e.turn == Black {
		e.capturesBlack += res.capturedCount
	} else {
		e.capturesWhite += res.capturedCount
	}

	coord := FormatCoord(row, col, e.boardSize)
	cName := colorName(e.turn)
	e.lastMove = &LastMove{
		Row:           row,
		Col:           col,
		Color:         cName,
		Pass:          false,
		CapturedCount: res.capturedCount,
		Coord:         coord,
	}
	e.moves = append(e.moves, MoveRecord{
		Ply:   len(e.moves) + 1,
		Color: cName,
		Row:   row,
		Col:   col,
		Pass:  false,
		Coord: coord,
	})

	e.applyIncrement(in.SeatIndex)
	e.turn = opponentColor(e.turn)
	return nil
}

func (e *Engine) applyPass(in ActionInput) error {
	if e.phase != PhasePlaying {
		return ErrInvalidPhase
	}
	if in.SeatIndex != seatForColor(e.turn) {
		return ErrNotYourTurn
	}

	cName := colorName(e.turn)
	e.koPoint = nil
	e.consecutivePasses++
	e.lastMove = &LastMove{
		Row:           -1,
		Col:           -1,
		Color:         cName,
		Pass:          true,
		CapturedCount: 0,
		Coord:         "PASS",
	}
	e.moves = append(e.moves, MoveRecord{
		Ply:   len(e.moves) + 1,
		Color: cName,
		Row:   -1,
		Col:   -1,
		Pass:  true,
		Coord: "PASS",
	})

	e.applyIncrement(in.SeatIndex)
	e.turn = opponentColor(e.turn)

	if e.consecutivePasses >= 2 {
		e.phase = PhaseScoring
		e.deadMask = [MaxCells]bool{}
		e.scoreConfirmedBy = ScoreConfirm{}
	}
	return nil
}

func (e *Engine) applyToggleDead(in ActionInput) error {
	if e.phase != PhaseScoring {
		return ErrInvalidPhase
	}
	row, okR := intPayload(in.Payload, "row")
	col, okC := intPayload(in.Payload, "col")
	if !okR || !okC || row < 0 || row >= e.boardSize || col < 0 || col >= e.boardSize {
		return ErrOutOfBounds
	}
	idx := row*e.boardSize + col
	if e.board[idx] == Empty {
		return ErrEmptyPoint
	}

	g := collectGroup(&e.board, e.boardSize, idx)
	markDead := !e.deadMask[idx]
	for _, s := range g.stones {
		e.deadMask[s] = markDead
	}
	e.scoreConfirmedBy = ScoreConfirm{}
	return nil
}

func (e *Engine) applyConfirmScore(in ActionInput) error {
	if e.phase != PhaseScoring {
		return ErrInvalidPhase
	}
	if in.SeatIndex == 0 {
		e.scoreConfirmedBy.Black = true
	} else {
		e.scoreConfirmedBy.White = true
	}

	// Bots auto-confirm when a human confirms so solo vs AI finishes smoothly.
	otherSeat := 1 - in.SeatIndex
	if !e.seats[in.SeatIndex].IsBot && e.seats[otherSeat].IsBot {
		if otherSeat == 0 {
			e.scoreConfirmedBy.Black = true
		} else {
			e.scoreConfirmedBy.White = true
		}
	}

	if e.scoreConfirmedBy.Black && e.scoreConfirmedBy.White {
		e.finalizeScoreOutcome()
	}
	return nil
}

func (e *Engine) applyResumePlay(_ ActionInput) error {
	if e.phase != PhaseScoring {
		return ErrInvalidPhase
	}
	e.phase = PhasePlaying
	e.consecutivePasses = 0
	e.deadMask = [MaxCells]bool{}
	e.scoreConfirmedBy = ScoreConfirm{}
	return nil
}

func (e *Engine) applyClaimTimeout(in ActionInput) error {
	if e.phase != PhasePlaying || !e.timedGame {
		return ErrNotTimedOut
	}
	oppSeat := 1 - in.SeatIndex
	if e.timeLeftMs[oppSeat] > 0 {
		return ErrNotTimedOut
	}
	return e.ForceTimeout(oppSeat)
}

func (e *Engine) ForceResign(seatIndex int) error {
	return e.forceForfeit(seatIndex, "resign")
}

func (e *Engine) ForceTimeout(seatIndex int) error {
	return e.forceForfeit(seatIndex, "timeout")
}

func (e *Engine) forceForfeit(forfeitSeat int, reason string) error {
	if e.IsFinished() {
		return ErrGameAlreadyOver
	}
	if forfeitSeat < 0 || forfeitSeat > 1 {
		return ErrInvalidSeat
	}

	winnerSeat := 1 - forfeitSeat
	winnerSide := colorName(colorForSeat(winnerSeat))
	_, sb := computeChineseScoring(&e.board, &e.deadMask, e.boardSize, e.komi)
	scores := []int{int(math.Round(sb.BlackTotal)), int(math.Round(sb.WhiteTotal))}

	winnerLabel := "Đen"
	loserLabel := "Trắng"
	if winnerSeat == 1 {
		winnerLabel = "Trắng"
		loserLabel = "Đen"
	}
	summary := fmt.Sprintf("%s thắng vì %s xin thua", winnerLabel, loserLabel)
	if reason == "timeout" {
		summary = fmt.Sprintf("%s thắng vì %s hết giờ", winnerLabel, loserLabel)
	}

	e.phase = PhaseFinished
	e.outcome = &MatchOutcome{
		Finished:    true,
		WinnerSeat:  winnerSeat,
		WinnerSide:  winnerSide,
		Reason:      reason,
		Scores:      scores,
		SummaryText: summary,
	}
	return nil
}

func (e *Engine) finalizeScoreOutcome() {
	_, sb := computeChineseScoring(&e.board, &e.deadMask, e.boardSize, e.komi)
	scores := []int{int(math.Round(sb.BlackTotal)), int(math.Round(sb.WhiteTotal))}

	winnerSeat := -1
	winnerSide := "draw"
	summary := fmt.Sprintf("Hòa cờ (Đen %.1f - Trắng %.1f)", sb.BlackTotal, sb.WhiteTotal)

	if sb.BlackTotal > sb.WhiteTotal {
		winnerSeat = 0
		winnerSide = "black"
		summary = fmt.Sprintf("Đen thắng +%.1f điểm (Đen %.1f - Trắng %.1f)", sb.Margin, sb.BlackTotal, sb.WhiteTotal)
	} else if sb.WhiteTotal > sb.BlackTotal {
		winnerSeat = 1
		winnerSide = "white"
		summary = fmt.Sprintf("Trắng thắng +%.1f điểm (Trắng %.1f - Đen %.1f)", sb.Margin, sb.WhiteTotal, sb.BlackTotal)
	}

	e.phase = PhaseFinished
	e.outcome = &MatchOutcome{
		Finished:    true,
		WinnerSeat:  winnerSeat,
		WinnerSide:  winnerSide,
		Reason:      "score",
		Scores:      scores,
		SummaryText: summary,
	}
}

func (e *Engine) applyIncrement(seat int) {
	if !e.timedGame || e.cfg.IncrementSec <= 0 {
		return
	}
	if seat >= 0 && seat <= 1 {
		e.timeLeftMs[seat] += int64(e.cfg.IncrementSec) * 1000
	}
}

// SnapshotForViewer builds the canonical GoSnapshot (symmetric perfect-information game).
func (e *Engine) SnapshotForViewer(_ int) Snapshot {
	size := e.boardSize
	boardGrid := make([][]int, size)
	for r := 0; r < size; r++ {
		row := make([]int, size)
		for c := 0; c < size; c++ {
			row[c] = int(e.board[r*size+c])
		}
		boardGrid[r] = row
	}

	deadStones := make([]Point, 0)
	for idx := 0; idx < size*size; idx++ {
		if e.deadMask[idx] && e.board[idx] != Empty {
			deadStones = append(deadStones, Point{Row: idx / size, Col: idx % size})
		}
	}

	atari := computeAtariPoints(&e.board, &e.deadMask, size)
	territoryMap, breakdown := computeChineseScoring(&e.board, &e.deadMask, size, e.komi)

	var koCopy *Point
	if e.koPoint != nil {
		cp := *e.koPoint
		koCopy = &cp
	}

	var lastMoveCopy *LastMove
	if e.lastMove != nil {
		cp := *e.lastMove
		lastMoveCopy = &cp
	}

	movesCopy := make([]MoveRecord, len(e.moves))
	copy(movesCopy, e.moves)

	var outcomeCopy *MatchOutcome
	if e.outcome != nil {
		cp := *e.outcome
		cp.Scores = cloneInts(e.outcome.Scores)
		outcomeCopy = &cp
	}

	return Snapshot{
		BoardSize:         size,
		Komi:              e.komi,
		Phase:             e.phase,
		Board:             boardGrid,
		Turn:              colorName(e.turn),
		KoPoint:           koCopy,
		CapturesBlack:     e.capturesBlack,
		CapturesWhite:     e.capturesWhite,
		ConsecutivePasses: e.consecutivePasses,
		LastMove:          lastMoveCopy,
		AtariPoints:       atari,
		TerritoryMap:      territoryMap,
		DeadStones:        deadStones,
		ScoreConfirmedBy:  e.scoreConfirmedBy,
		ScoreBreakdown:    breakdown,
		Moves:             movesCopy,
		TimeLeftMs: TimeLeftMs{
			Black: e.timeLeftMs[0],
			White: e.timeLeftMs[1],
		},
		Outcome: outcomeCopy,
	}
}

func intPayload(payload map[string]any, key string) (int, bool) {
	if payload == nil {
		return 0, false
	}
	v, ok := payload[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case int:
		return n, true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	case float64:
		if math.Trunc(n) != n {
			return 0, false
		}
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	default:
		return 0, false
	}
}

func cloneInts(src []int) []int {
	if src == nil {
		return []int{}
	}
	out := make([]int, len(src))
	copy(out, src)
	return out
}
