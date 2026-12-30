package xiangqi

import (
	"sort"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
)

const (
	mateScore = 100000
	infScore  = 1000000
)

var pieceScore = map[byte]int{
	'P': 100,
	'A': 200,
	'E': 210,
	'H': 420,
	'C': 460,
	'R': 900,
	'K': 20000,
}

// Xiangqi piece-square tables from Red's perspective (row 0 = top enemy home, row 9 = Red home).
var pstSoldier = [10][9]int{
	{9, 9, 9, 11, 13, 11, 9, 9, 9},
	{19, 24, 34, 42, 44, 42, 34, 24, 19},
	{19, 24, 32, 37, 37, 37, 32, 24, 19},
	{19, 23, 27, 29, 30, 29, 27, 23, 19},
	{14, 18, 20, 27, 29, 27, 20, 18, 14},
	{7, 0, 13, 0, 16, 0, 13, 0, 7},
	{7, 0, 7, 0, 15, 0, 7, 0, 7},
	{0, 0, 0, 0, 0, 0, 0, 0, 0},
	{0, 0, 0, 0, 0, 0, 0, 0, 0},
	{0, 0, 0, 0, 0, 0, 0, 0, 0},
}

var pstHorse = [10][9]int{
	{4, 8, 16, 12, 4, 12, 16, 8, 4},
	{4, 10, 28, 16, 8, 16, 28, 10, 4},
	{12, 14, 16, 20, 18, 20, 16, 14, 12},
	{8, 24, 18, 24, 20, 24, 18, 24, 8},
	{6, 16, 14, 18, 16, 18, 14, 16, 6},
	{4, 12, 16, 14, 12, 14, 16, 12, 4},
	{2, 6, 8, 6, 10, 6, 8, 6, 2},
	{4, 2, 8, 8, 4, 8, 8, 2, 4},
	{0, 2, 4, 4, -2, 4, 4, 2, 0},
	{0, -4, 0, 0, 0, 0, 0, -4, 0},
}

var pstCannon = [10][9]int{
	{6, 4, 0, -10, -12, -10, 0, 4, 6},
	{2, 2, 0, -4, -14, -4, 0, 2, 2},
	{2, 2, 0, -10, -8, -10, 0, 2, 2},
	{0, 0, -2, 4, 10, 4, -2, 0, 0},
	{0, 0, 0, 2, 8, 2, 0, 0, 0},
	{-2, 0, 4, 2, 6, 2, 4, 0, -2},
	{0, 0, 0, 2, 4, 2, 0, 0, 0},
	{4, 0, 8, 6, 14, 6, 8, 0, 4},
	{0, 2, 4, 6, 6, 6, 4, 2, 0},
	{0, 0, 2, 6, 6, 6, 2, 0, 0},
}

var pstChariot = [10][9]int{
	{14, 14, 12, 18, 16, 18, 12, 14, 14},
	{16, 20, 18, 24, 26, 24, 18, 20, 16},
	{12, 12, 12, 18, 18, 18, 12, 12, 12},
	{12, 18, 16, 22, 22, 22, 16, 18, 12},
	{12, 14, 12, 18, 18, 18, 12, 14, 12},
	{12, 16, 14, 20, 20, 20, 14, 16, 12},
	{6, 10, 8, 14, 14, 14, 8, 10, 6},
	{4, 8, 6, 14, 12, 14, 6, 8, 4},
	{8, 4, 8, 16, 8, 16, 8, 4, 8},
	{-2, 10, 6, 14, 12, 14, 6, 10, -2},
}

func pstBonus(kind byte, r, c int, isRed bool) int {
	row := r
	if !isRed {
		row = 9 - r
	}
	switch kind {
	case 'P':
		return pstSoldier[row][c]
	case 'H':
		return pstHorse[row][c]
	case 'C':
		return pstCannon[row][c]
	case 'R':
		return pstChariot[row][c]
	case 'A':
		if row == 8 && c == 4 {
			return 18
		}
		return 6
	case 'E':
		if row == 7 && c == 4 {
			return 14
		}
		return 4
	case 'K':
		if row == 9 && c == 4 {
			return 16
		}
		return 0
	default:
		return 0
	}
}

func evaluatePosition(pos *positionState, kingSafety bool) int {
	scoreRed := 0
	for r := 0; r < 10; r++ {
		for c := 0; c < 9; c++ {
			p := pos.board[r][c]
			if p == "" {
				continue
			}
			isRed := p[0] == 'r'
			val := pieceScore[p[1]] + pstBonus(p[1], r, c, isRed)
			if isRed {
				scoreRed += val
			} else {
				scoreRed -= val
			}
		}
	}
	if kingSafety {
		if isInCheck(&pos.board, SideRed) {
			scoreRed -= 35
		}
		if isInCheck(&pos.board, SideBlack) {
			scoreRed += 35
		}
	}
	if pos.turn == SideRed {
		return scoreRed
	}
	return -scoreRed
}

func scoreMoveForOrdering(m internalMove) int {
	s := 0
	if m.captured != "" {
		s += 10*pieceScore[m.captured[1]] - pieceScore[m.piece[1]]
	}
	if m.piece[1] == 'C' && m.toCol == 4 {
		s += 25 // Central cannon control
	}
	return s
}

func orderMoves(moves []internalMove) {
	sort.Slice(moves, func(i, j int) bool {
		return scoreMoveForOrdering(moves[i]) > scoreMoveForOrdering(moves[j])
	})
}

func negamax(pos *positionState, depth, alpha, beta int, kingSafety bool) int {
	legal := generateLegalMoves(pos)
	if len(legal) == 0 {
		// In Xiangqi, 0 legal moves is always a loss (both checkmate and stalemate)
		return -mateScore - depth
	}
	if pos.nonCapturePlies >= 120 {
		return 0
	}
	if depth <= 0 {
		return evaluatePosition(pos, kingSafety)
	}

	orderMoves(legal)
	best := -infScore
	for _, m := range legal {
		next := applyInternalMove(*pos, m)
		score := -negamax(&next, depth-1, -beta, -alpha, kingSafety)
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

// StepAI selects and applies a move for the current side according to difficulty.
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
	kingSafety := false
	noise := 0
	switch diff {
	case boardgame.AIEasy:
		depth = 1
		noise = 95
	case boardgame.AIMedium:
		depth = 2
		noise = 20
	case boardgame.AIHard:
		depth = 3
		kingSafety = true
		noise = 0
	}

	orderMoves(legal)
	bestScore := -infScore
	bestIdx := 0
	alpha := -infScore
	beta := infScore

	for i, m := range legal {
		next := applyInternalMove(e.pos, m)
		score := -negamax(&next, depth-1, -beta, -alpha, kingSafety)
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
	act := boardgame.ActionInput{
		SeatIndex: seat,
		ActorID:   actorID,
		Type:      "move",
		Payload: map[string]any{
			"fromRow": chosen.fromRow,
			"fromCol": chosen.fromCol,
			"toRow":   chosen.toRow,
			"toCol":   chosen.toCol,
		},
	}
	e.commitMove(chosen)
	return act, nil
}
