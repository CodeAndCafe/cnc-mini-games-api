package chess

import (
	"sort"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
)

const (
	mateScore = 100000
	infScore  = 1000000
)

var pieceCentipawn = map[byte]int{
	'P': 100,
	'N': 320,
	'B': 330,
	'R': 500,
	'Q': 900,
	'K': 20000,
}

// Piece-square tables from White's perspective (row 0 = rank 8, row 7 = rank 1).
var pstPawn = [8][8]int{
	{0, 0, 0, 0, 0, 0, 0, 0},
	{50, 50, 50, 50, 50, 50, 50, 50},
	{10, 10, 20, 30, 30, 20, 10, 10},
	{5, 5, 10, 25, 25, 10, 5, 5},
	{0, 0, 0, 20, 20, 0, 0, 0},
	{5, -5, -10, 0, 0, -10, -5, 5},
	{5, 10, 10, -20, -20, 10, 10, 5},
	{0, 0, 0, 0, 0, 0, 0, 0},
}

var pstKnight = [8][8]int{
	{-50, -40, -30, -30, -30, -30, -40, -50},
	{-40, -20, 0, 0, 0, 0, -20, -40},
	{-30, 0, 10, 15, 15, 10, 0, -30},
	{-30, 5, 15, 20, 20, 15, 5, -30},
	{-30, 0, 15, 20, 20, 15, 0, -30},
	{-30, 5, 10, 15, 15, 10, 5, -30},
	{-40, -20, 0, 5, 5, 0, -20, -40},
	{-50, -40, -30, -30, -30, -30, -40, -50},
}

var pstBishop = [8][8]int{
	{-20, -10, -10, -10, -10, -10, -10, -20},
	{-10, 0, 0, 0, 0, 0, 0, -10},
	{-10, 0, 5, 10, 10, 5, 0, -10},
	{-10, 5, 5, 10, 10, 5, 5, -10},
	{-10, 0, 10, 10, 10, 10, 0, -10},
	{-10, 10, 10, 10, 10, 10, 10, -10},
	{-10, 5, 0, 0, 0, 0, 5, -10},
	{-20, -10, -10, -10, -10, -10, -10, -20},
}

var pstRook = [8][8]int{
	{0, 0, 0, 0, 0, 0, 0, 0},
	{5, 10, 10, 10, 10, 10, 10, 5},
	{-5, 0, 0, 0, 0, 0, 0, -5},
	{-5, 0, 0, 0, 0, 0, 0, -5},
	{-5, 0, 0, 0, 0, 0, 0, -5},
	{-5, 0, 0, 0, 0, 0, 0, -5},
	{-5, 0, 0, 0, 0, 0, 0, -5},
	{0, 0, 0, 5, 5, 0, 0, 0},
}

var pstQueen = [8][8]int{
	{-20, -10, -10, -5, -5, -10, -10, -20},
	{-10, 0, 0, 0, 0, 0, 0, -10},
	{-10, 0, 5, 5, 5, 5, 0, -10},
	{-5, 0, 5, 5, 5, 5, 0, -5},
	{0, 0, 5, 5, 5, 5, 0, -5},
	{-10, 5, 5, 5, 5, 5, 0, -10},
	{-10, 0, 5, 0, 0, 0, 0, -10},
	{-20, -10, -10, -5, -5, -10, -10, -20},
}

var pstKing = [8][8]int{
	{-30, -40, -40, -50, -50, -40, -40, -30},
	{-30, -40, -40, -50, -50, -40, -40, -30},
	{-30, -40, -40, -50, -50, -40, -40, -30},
	{-30, -40, -40, -50, -50, -40, -40, -30},
	{-20, -30, -30, -40, -40, -30, -30, -20},
	{-10, -20, -20, -20, -20, -20, -20, -10},
	{20, 20, 0, 0, 0, 0, 20, 20},
	{20, 30, 10, 0, 0, 10, 30, 20},
}

func pstBonus(kind byte, r, c int, isWhite bool) int {
	row := r
	if !isWhite {
		row = 7 - r
	}
	switch kind {
	case 'P':
		return pstPawn[row][c]
	case 'N':
		return pstKnight[row][c]
	case 'B':
		return pstBishop[row][c]
	case 'R':
		return pstRook[row][c]
	case 'Q':
		return pstQueen[row][c]
	case 'K':
		return pstKing[row][c]
	default:
		return 0
	}
}

// evaluatePosition scores position in centipawns relative to pos.turn (positive = good for side to move).
func evaluatePosition(pos *positionState) int {
	scoreWhite := 0
	for r := 0; r < 8; r++ {
		for c := 0; c < 8; c++ {
			p := pos.board[r][c]
			if p == "" {
				continue
			}
			isWhite := p[0] == 'w'
			val := pieceCentipawn[p[1]] + pstBonus(p[1], r, c, isWhite)
			if isWhite {
				scoreWhite += val
			} else {
				scoreWhite -= val
			}
		}
	}
	if pos.turn == ColorWhite {
		return scoreWhite
	}
	return -scoreWhite
}

func scoreMoveForOrdering(m internalMove) int {
	s := 0
	if m.captured != "" {
		s += 10*pieceCentipawn[m.captured[1]] - pieceCentipawn[m.piece[1]]
	}
	if m.promotion != 0 {
		s += 800
	}
	if m.isCastle {
		s += 60
	}
	return s
}

func orderMoves(moves []internalMove) {
	sort.Slice(moves, func(i, j int) bool {
		return scoreMoveForOrdering(moves[i]) > scoreMoveForOrdering(moves[j])
	})
}

func quiescence(pos *positionState, alpha, beta, qDepth int) int {
	standPat := evaluatePosition(pos)
	if standPat >= beta {
		return beta
	}
	if standPat > alpha {
		alpha = standPat
	}
	if qDepth <= 0 {
		return alpha
	}

	legal := generateLegalMoves(pos)
	captures := make([]internalMove, 0, 12)
	for _, m := range legal {
		if m.captured != "" || m.promotion == 'q' {
			captures = append(captures, m)
		}
	}
	orderMoves(captures)

	for _, m := range captures {
		next := applyInternalMove(*pos, m)
		score := -quiescence(&next, -beta, -alpha, qDepth-1)
		if score >= beta {
			return beta
		}
		if score > alpha {
			alpha = score
		}
	}
	return alpha
}

func negamax(pos *positionState, depth, alpha, beta int, useQuiescence bool) int {
	legal := generateLegalMoves(pos)
	if len(legal) == 0 {
		if isInCheck(&pos.board, pos.turn) {
			return -mateScore - depth
		}
		return 0
	}
	if isInsufficientMaterial(&pos.board) || pos.halfMoveClock >= 100 {
		return 0
	}
	if depth <= 0 {
		if useQuiescence {
			return quiescence(pos, alpha, beta, 3)
		}
		return evaluatePosition(pos)
	}

	orderMoves(legal)
	best := -infScore
	for _, m := range legal {
		next := applyInternalMove(*pos, m)
		score := -negamax(&next, depth-1, -beta, -alpha, useQuiescence)
		if score > best {
			best = score
		}
		if score > alpha {
			alpha = score
		}
		if alpha >= beta {
			break
		}
	}
	return best
}

// StepAI selects and applies a move for the current turn according to difficulty.
func (e *Engine) StepAI(difficulty boardgame.AIDifficulty) (boardgame.ActionInput, error) {
	if e.outcome.Finished {
		return boardgame.ActionInput{}, ErrGameFinished
	}
	diff := boardgame.ParseDifficulty(string(difficulty), e.cfg.AIDifficulty)
	legal := generateLegalMoves(&e.pos)
	if len(legal) == 0 {
		return boardgame.ActionInput{}, ErrGameFinished
	}

	depth := 2
	useQ := false
	noise := 0
	switch diff {
	case boardgame.AIEasy:
		depth = 1
		noise = 85
	case boardgame.AIMedium:
		depth = 2
		noise = 18
	case boardgame.AIHard:
		depth = 3
		useQ = true
		noise = 0
	}

	orderMoves(legal)
	bestScore := -infScore
	bestIdx := 0
	alpha := -infScore
	beta := infScore

	for i, m := range legal {
		next := applyInternalMove(e.pos, m)
		score := -negamax(&next, depth-1, -beta, -alpha, useQ)
		// Discourage repeating a position when winning
		if e.repCounts[positionRepetitionKey(&next)] >= 2 && score > 0 {
			score -= 150
		}
		if noise > 0 {
			score += e.rng.Intn(noise*2+1) - noise
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
		if noise == 0 && score > alpha {
			alpha = score
		}
	}

	chosen := legal[bestIdx]
	seat := e.CurrentTurnSeat()
	actorID := ""
	if seat >= 0 && seat < len(e.seats) {
		actorID = e.seats[seat].ActorID
	}
	payload := map[string]any{
		"from": toSquare(chosen.fromR, chosen.fromC),
		"to":   toSquare(chosen.toR, chosen.toC),
	}
	if chosen.promotion != 0 {
		payload["promotion"] = string(chosen.promotion)
	}
	act := boardgame.ActionInput{
		SeatIndex: seat,
		ActorID:   actorID,
		Type:      "move",
		Payload:   payload,
	}
	e.commitMove(chosen, legal)
	return act, nil
}
