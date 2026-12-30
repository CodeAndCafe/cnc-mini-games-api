package weiqi

import "sort"

type boardAnalysis struct {
	groupID        [MaxCells]int
	groupColor     []uint8
	groupSize      []int
	groupLibs      []int
	groupSingleLib []int
	stoneCount     int
}

func analyzeBoard(cells *[MaxCells]uint8, size int) boardAnalysis {
	total := size * size
	ba := boardAnalysis{
		groupColor:     []uint8{0},
		groupSize:      []int{0},
		groupLibs:      []int{0},
		groupSingleLib: []int{-1},
	}

	nextID := 1
	for idx := 0; idx < total; idx++ {
		c := cells[idx]
		if c == Empty {
			continue
		}
		ba.stoneCount++
		if ba.groupID[idx] != 0 {
			continue
		}
		g := collectGroup(cells, size, idx)
		for _, s := range g.stones {
			ba.groupID[s] = nextID
		}
		ba.groupColor = append(ba.groupColor, c)
		ba.groupSize = append(ba.groupSize, len(g.stones))
		ba.groupLibs = append(ba.groupLibs, len(g.liberties))
		singleLib := -1
		if len(g.liberties) == 1 {
			singleLib = g.liberties[0]
		}
		ba.groupSingleLib = append(ba.groupSingleLib, singleLib)
		nextID++
	}
	return ba
}

// isOwnTrueEye returns true if (row, col) is a true eye owned by color that should not be filled.
func isOwnTrueEye(cells *[MaxCells]uint8, ba *boardAnalysis, size, row, col int, color uint8) bool {
	for _, d := range orthoDirs {
		nr := row + d[0]
		nc := col + d[1]
		if nr < 0 || nr >= size || nc < 0 || nc >= size {
			continue
		}
		nIdx := nr*size + nc
		if cells[nIdx] != color {
			return false
		}
		// If an adjacent own group is in atari, playing here might actually connect/save if capturing;
		// however with all ortho neighbors friendly, this point is the only liberty of that group so
		// filling it would be suicide unless another group shares it (still self-destructive).
		if ba.groupLibs[ba.groupID[nIdx]] <= 1 {
			return false
		}
	}

	opp := opponentColor(color)
	offBoardDiags := 0
	oppOrRiskDiags := 0
	for _, d := range diagDirs {
		nr := row + d[0]
		nc := col + d[1]
		if nr < 0 || nr >= size || nc < 0 || nc >= size {
			offBoardDiags++
			continue
		}
		if cells[nr*size+nc] == opp {
			oppOrRiskDiags++
		}
	}

	// Edge or corner eye requires 0 opponent diagonal stones; interior eye tolerates at most 1.
	if offBoardDiags > 0 {
		return oppOrRiskDiags == 0
	}
	return oppOrRiskDiags <= 1
}

type scoredMove struct {
	row      int
	col      int
	score    float64
	res      placeResult
	tactical bool
}

// StepAI computes the next legal move (place, pass, or confirm_score in scoring phase)
// for the current turn seat across easy, medium, and hard difficulty tiers.
func (e *Engine) StepAI(difficulty AIDifficulty) (ActionInput, error) {
	if e.IsFinished() {
		return ActionInput{}, ErrGameAlreadyOver
	}

	if e.phase == PhaseScoring {
		seat := e.CurrentTurnSeat()
		return ActionInput{
			SeatIndex: seat,
			ActorID:   e.seats[seat].ActorID,
			Type:      "confirm_score",
			Payload:   map[string]any{},
		}, nil
	}

	diff := normalizeDifficulty(difficulty)
	color := e.turn
	seat := seatForColor(color)
	actorID := e.seats[seat].ActorID

	passAction := ActionInput{
		SeatIndex: seat,
		ActorID:   actorID,
		Type:      "pass",
		Payload:   map[string]any{},
	}

	size := e.boardSize
	ba := analyzeBoard(&e.board, size)
	curTerr, curScore := computeChineseScoring(&e.board, &e.deadMask, size, e.komi)

	// Hard ceiling to guarantee AI-vs-AI games always conclude cleanly even on 19x19.
	if len(e.moves) >= size*size*2 {
		return passAction, nil
	}

	candidates := e.generateCandidates(&ba)
	scored := make([]scoredMove, 0, len(candidates))

	for _, pt := range candidates {
		if isOwnTrueEye(&e.board, &ba, size, pt.Row, pt.Col, color) {
			continue
		}
		res, err := simulatePlace(&e.board, size, pt.Row, pt.Col, color, e.historySet)
		if err != nil {
			continue
		}
		sc, tactical := e.evaluateCandidate(&ba, curTerr, pt.Row, pt.Col, color, &res, diff)
		scored = append(scored, scoredMove{
			row:      pt.Row,
			col:      pt.Col,
			score:    sc,
			res:      res,
			tactical: tactical,
		})
	}

	if len(scored) == 0 {
		return passAction, nil
	}

	sort.Slice(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})

	// Hard tier: 1-ply tactical verification + Chinese area delta on top candidates.
	if diff == AIHard {
		limit := 10
		if len(scored) < limit {
			limit = len(scored)
		}
		curDiff := curScore.BlackTotal - curScore.WhiteTotal
		if color == White {
			curDiff = -curDiff
		}
		for i := 0; i < limit; i++ {
			sm := &scored[i]
			sm.score += e.hardLookaheadBonus(sm, color, curDiff)
		}
		sort.Slice(scored[:limit], func(i, j int) bool {
			return scored[i].score > scored[j].score
		})
	}

	best := scored[0]
	if e.shouldPass(best, &curScore, &ba, color, diff) {
		return passAction, nil
	}

	chosen := e.pickByDifficulty(scored, diff)
	return ActionInput{
		SeatIndex: seat,
		ActorID:   actorID,
		Type:      "place",
		Payload: map[string]any{
			"row": chosen.row,
			"col": chosen.col,
		},
	}, nil
}

func (e *Engine) generateCandidates(ba *boardAnalysis) []Point {
	size := e.boardSize
	if size <= BoardSize13 || ba.stoneCount == 0 {
		if size == BoardSize19 && ba.stoneCount == 0 {
			return StarPoints(size)
		}
		pts := make([]Point, 0, size*size-ba.stoneCount)
		for r := 0; r < size; r++ {
			for c := 0; c < size; c++ {
				if e.board[r*size+c] == Empty {
					pts = append(pts, Point{Row: r, Col: c})
				}
			}
		}
		return pts
	}

	// On 19x19, focus on empty points near existing stones plus key Hoshi/corner points.
	var included [MaxCells]bool
	pts := make([]Point, 0, 128)
	addPt := func(r, c int) {
		if r < 0 || r >= size || c < 0 || c >= size {
			return
		}
		idx := r*size + c
		if e.board[idx] == Empty && !included[idx] {
			included[idx] = true
			pts = append(pts, Point{Row: r, Col: c})
		}
	}

	for _, sp := range StarPoints(size) {
		addPt(sp.Row, sp.Col)
	}
	for _, corner := range []Point{{2, 3}, {3, 2}, {2, 15}, {3, 16}, {15, 2}, {16, 3}, {15, 16}, {16, 15}} {
		addPt(corner.Row, corner.Col)
	}

	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if e.board[r*size+c] == Empty {
				continue
			}
			for dr := -2; dr <= 2; dr++ {
				for dc := -2; dc <= 2; dc++ {
					addPt(r+dr, c+dc)
				}
			}
		}
	}

	if len(pts) == 0 {
		for r := 0; r < size; r++ {
			for c := 0; c < size; c++ {
				addPt(r, c)
			}
		}
	}
	return pts
}

func (e *Engine) evaluateCandidate(
	ba *boardAnalysis,
	curTerr [][]int,
	row, col int,
	color uint8,
	res *placeResult,
	diff AIDifficulty,
) (float64, bool) {
	size := e.boardSize
	opp := opponentColor(color)
	score := 0.0
	tactical := false

	// 1. Capturing opponent stones.
	if res.capturedCount > 0 {
		tactical = true
		score += 48.0 + float64(res.capturedCount)*24.0
	}

	// Inspect orthogonal neighbors before move.
	var ownGroups [4]int
	ownGroupCount := 0
	var oppGroups [4]int
	oppGroupCount := 0
	ownAdj := 0
	oppAdj := 0
	emptyAdj := 0

	addUnique := func(arr *[4]int, count *int, id int) {
		for i := 0; i < *count; i++ {
			if arr[i] == id {
				return
			}
		}
		if *count < 4 {
			arr[*count] = id
			*count++
		}
	}

	for _, d := range orthoDirs {
		nr := row + d[0]
		nc := col + d[1]
		if nr < 0 || nr >= size || nc < 0 || nc >= size {
			continue
		}
		nIdx := nr*size + nc
		v := e.board[nIdx]
		if v == Empty {
			emptyAdj++
		} else if v == color {
			ownAdj++
			addUnique(&ownGroups, &ownGroupCount, ba.groupID[nIdx])
		} else if v == opp {
			oppAdj++
			addUnique(&oppGroups, &oppGroupCount, ba.groupID[nIdx])
		}
	}

	// 2. Atari defense (saving own threatened group).
	for i := 0; i < ownGroupCount; i++ {
		gid := ownGroups[i]
		if ba.groupLibs[gid] == 1 {
			if res.ownLiberties >= 2 {
				tactical = true
				score += 42.0 + float64(ba.groupSize[gid])*16.0
			} else {
				// Extending into a dead self-atari wastes stones.
				score -= 36.0 + float64(ba.groupSize[gid])*10.0
			}
		} else if ba.groupLibs[gid] == 2 && res.ownLiberties >= 3 {
			score += 9.0 + float64(ba.groupSize[gid])*2.0
		}
	}

	// 3. Putting opponent groups into atari (or squeezing liberties).
	for i := 0; i < oppGroupCount; i++ {
		gid := oppGroups[i]
		if ba.groupLibs[gid] == 2 && res.ownLiberties >= 2 {
			tactical = true
			score += 24.0 + float64(ba.groupSize[gid])*7.0
		} else if ba.groupLibs[gid] == 3 && res.ownLiberties >= 2 {
			score += 7.0 + float64(ba.groupSize[gid])*1.5
		}
	}

	// 4. Self-atari avoidance (unless capturing).
	if res.ownLiberties == 1 && res.capturedCount == 0 {
		score -= 34.0 + float64(res.ownGroupSize)*9.0
	} else if res.ownLiberties == 2 && ownAdj == 0 && oppAdj >= 2 {
		score -= 4.0
	}

	// 5. Connection and cut shape values.
	if ownGroupCount >= 2 && res.ownLiberties >= 2 {
		score += 12.0 * float64(ownGroupCount-1)
	}
	if oppGroupCount >= 2 && res.ownLiberties >= 2 {
		score += 13.0 * float64(oppGroupCount-1)
	}

	// Avoid pointless solid-clump filling when all neighbors are own stones or empty inside our territory.
	if oppAdj == 0 && ownAdj >= 3 && res.capturedCount == 0 {
		score -= 18.0
	}
	if oppAdj == 0 && ownAdj == 2 && emptyAdj == 0 && res.capturedCount == 0 {
		score -= 14.0
	}

	// 6. Opening Hoshi, corner/3rd-4th line territory expansion, and edge avoidance.
	distEdgeR := row
	if size-1-row < distEdgeR {
		distEdgeR = size - 1 - row
	}
	distEdgeC := col
	if size-1-col < distEdgeC {
		distEdgeC = size - 1 - col
	}
	minEdge := distEdgeR
	if distEdgeC < minEdge {
		minEdge = distEdgeC
	}

	earlyPhase := ba.stoneCount < (size*size)/3
	if isStarPoint(size, row, col) && earlyPhase {
		score += 11.0
	}
	if earlyPhase {
		switch {
		case minEdge == 0:
			score -= 9.0
		case minEdge == 1:
			score -= 2.5
		case minEdge == 2 || minEdge == 3:
			score += 6.5
		default:
			score += 2.5
		}
	} else if minEdge == 0 && res.capturedCount == 0 && oppAdj == 0 {
		score -= 5.0
	}

	// Reward liberties and local empty-space influence.
	score += float64(emptyAdj) * 1.6
	if res.ownLiberties >= 3 {
		score += 3.0
	}

	// Encourage diagonal contact / knight's move / bamboo extension in midgame.
	ownDiag := 0
	oppDiag := 0
	for _, d := range diagDirs {
		nr := row + d[0]
		nc := col + d[1]
		if nr < 0 || nr >= size || nc < 0 || nc >= size {
			continue
		}
		v := e.board[nr*size+nc]
		if v == color {
			ownDiag++
		} else if v == opp {
			oppDiag++
		}
	}
	if ownDiag > 0 && ownAdj == 0 {
		score += 4.5
	}
	if oppDiag > 0 && oppAdj == 0 && earlyPhase {
		score += 2.5
	}

	// Penalty for filling inside our own already-enclosed territory (zero Chinese area gain).
	if !tactical && curTerr != nil && curTerr[row][col] == int(color) && oppAdj == 0 && oppDiag == 0 {
		score -= 22.0
	}

	// Penalty for throwing lone stone deep into solid opponent encirclement with no capture.
	if ownAdj == 0 && ownDiag == 0 && oppAdj >= 2 && res.capturedCount == 0 && res.ownLiberties <= 2 {
		score -= 16.0
	}
	if !tactical && curTerr != nil && curTerr[row][col] == int(opp) && ownAdj == 0 && ownDiag == 0 && res.ownLiberties <= 2 {
		score -= 18.0
	}

	// Add slight controlled variety depending on tier.
	switch diff {
	case AIEasy:
		score += e.rng.Float64() * 18.0
	case AIMedium:
		score += e.rng.Float64() * 3.5
	case AIHard:
		score += e.rng.Float64() * 0.75
	}
	return score, tactical
}

func (e *Engine) hardLookaheadBonus(sm *scoredMove, color uint8, curDiff float64) float64 {
	size := e.boardSize
	opp := opponentColor(color)
	bonus := 0.0

	// Evaluate Chinese area score shift from making this move.
	_, nextScore := computeChineseScoring(&sm.res.nextBoard, nil, size, e.komi)
	nextDiff := nextScore.BlackTotal - nextScore.WhiteTotal
	if color == White {
		nextDiff = -nextDiff
	}
	delta := nextDiff - curDiff
	bonus += delta * 2.2

	// Check if opponent can immediately capture our newly placed group in 1 reply.
	if sm.res.ownLiberties == 1 {
		ownAfter := collectGroup(&sm.res.nextBoard, size, sm.row*size+sm.col)
		if len(ownAfter.liberties) == 1 {
			lib := ownAfter.liberties[0]
			oppRes, err := simulatePlace(&sm.res.nextBoard, size, lib/size, lib%size, opp, nil)
			if err == nil && oppRes.capturedCount >= len(ownAfter.stones) {
				bonus -= 28.0 + float64(len(ownAfter.stones))*10.0
			}
		}
	}

	// Check if our move leaves a friendly group in atari that opponent can capture immediately.
	if sm.res.ownLiberties >= 2 {
		bonus += 2.5
	}
	return bonus
}

func (e *Engine) shouldPass(
	best scoredMove,
	curScore *ScoreBreakdown,
	ba *boardAnalysis,
	color uint8,
	diff AIDifficulty,
) bool {
	size := e.boardSize
	total := size * size

	// Always pass if even the best legal move is self-destructive (negative score).
	if best.score < 0.0 {
		return true
	}

	// After a full board's worth of moves, pass if no real tactical move remains.
	if len(e.moves) >= total+size*2 && !best.tactical && best.score < 12.0 {
		return true
	}

	// If opponent just passed, accept scoring when board is settled and no meaningful gain remains.
	if e.consecutivePasses >= 1 {
		weLead := (color == Black && curScore.BlackTotal > curScore.WhiteTotal) ||
			(color == White && curScore.WhiteTotal > curScore.BlackTotal)
		if !best.tactical && best.score < 6.0 {
			return true
		}
		if weLead && !best.tactical && ba.stoneCount >= total/3 && best.score < 13.0 {
			return true
		}
		if ba.stoneCount >= (total*3)/5 && !best.tactical && best.score < 16.0 {
			return true
		}
	}

	// Late-game pass when the board is densely filled and no worthwhile tactical moves remain.
	densityRatio := float64(ba.stoneCount) / float64(total)
	if densityRatio >= 0.55 && !best.tactical && best.score < 5.0 {
		return true
	}
	if densityRatio >= 0.68 && !best.tactical && best.score < 10.0 {
		return true
	}
	if diff == AIEasy && densityRatio >= 0.50 && !best.tactical && best.score < 9.0 {
		return true
	}
	return false
}

func (e *Engine) pickByDifficulty(scored []scoredMove, diff AIDifficulty) scoredMove {
	if len(scored) == 1 {
		return scored[0]
	}
	switch diff {
	case AIEasy:
		pool := len(scored) / 3
		if pool < 3 {
			pool = 3
		}
		if pool > 8 {
			pool = 8
		}
		if pool > len(scored) {
			pool = len(scored)
		}
		// Keep easy tier away from blatantly terrible negative moves when positive ones exist.
		validPool := 1
		for i := 1; i < pool; i++ {
			if scored[i].score >= 0 {
				validPool = i + 1
			}
		}
		return scored[e.rng.Intn(validPool)]
	case AIMedium:
		if len(scored) >= 2 && scored[0].score-scored[1].score < 3.0 {
			return scored[e.rng.Intn(2)]
		}
		return scored[0]
	default:
		return scored[0]
	}
}

func isStarPoint(size, row, col int) bool {
	for _, sp := range StarPoints(size) {
		if sp.Row == row && sp.Col == col {
			return true
		}
	}
	return false
}
