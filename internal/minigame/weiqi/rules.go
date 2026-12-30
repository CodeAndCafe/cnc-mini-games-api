package weiqi

import (
	"fmt"
	"math"
)

const coordLetters = "ABCDEFGHJKLMNOPQRST"

var orthoDirs = [4][2]int{
	{-1, 0},
	{1, 0},
	{0, -1},
	{0, 1},
}

var diagDirs = [4][2]int{
	{-1, -1},
	{-1, 1},
	{1, -1},
	{1, 1},
}

// FormatCoord returns the canonical Go coordinate (skipping 'I'), e.g. A9..J1 on 9x9.
func FormatCoord(row, col, size int) string {
	if row < 0 || col < 0 || row >= size || col >= size {
		return "PASS"
	}
	return fmt.Sprintf("%c%d", coordLetters[col], size-row)
}

// StarPoints returns exact Hoshi star-point coordinates for 9x9, 13x13, and 19x19.
func StarPoints(size int) []Point {
	switch size {
	case BoardSize9:
		return []Point{
			{2, 2}, {2, 6},
			{4, 4},
			{6, 2}, {6, 6},
		}
	case BoardSize13:
		return []Point{
			{3, 3}, {3, 6}, {3, 9},
			{6, 3}, {6, 6}, {6, 9},
			{9, 3}, {9, 6}, {9, 9},
		}
	case BoardSize19:
		return []Point{
			{3, 3}, {3, 9}, {3, 15},
			{9, 3}, {9, 9}, {9, 15},
			{15, 3}, {15, 9}, {15, 15},
		}
	default:
		return []Point{}
	}
}

func boardKey(cells *[MaxCells]uint8, size int) string {
	return string(cells[:size*size])
}

type groupInfo struct {
	stones    []int
	liberties []int
}

// collectGroup flood-fills the connected same-color stone group containing startIdx
// and collects its unique orthogonal liberties.
func collectGroup(cells *[MaxCells]uint8, size, startIdx int) groupInfo {
	color := cells[startIdx]
	if color == Empty {
		return groupInfo{}
	}

	var visited [MaxCells]bool
	var libSeen [MaxCells]bool
	queue := make([]int, 0, 16)
	stones := make([]int, 0, 16)
	libs := make([]int, 0, 16)

	visited[startIdx] = true
	queue = append(queue, startIdx)

	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		stones = append(stones, cur)
		r := cur / size
		c := cur % size
		for _, d := range orthoDirs {
			nr := r + d[0]
			nc := c + d[1]
			if nr < 0 || nr >= size || nc < 0 || nc >= size {
				continue
			}
			nIdx := nr*size + nc
			val := cells[nIdx]
			if val == Empty {
				if !libSeen[nIdx] {
					libSeen[nIdx] = true
					libs = append(libs, nIdx)
				}
			} else if val == color && !visited[nIdx] {
				visited[nIdx] = true
				queue = append(queue, nIdx)
			}
		}
	}

	return groupInfo{stones: stones, liberties: libs}
}

type placeResult struct {
	nextBoard     [MaxCells]uint8
	nextKey       string
	capturedCount int
	ownGroupSize  int
	ownLiberties  int
	koPoint       *Point
}

// simulatePlace validates and executes placing color at (row, col), enforcing:
// 1) Bounds & empty intersection
// 2) Capturing 0-liberty opponent groups first
// 3) Suicide prohibition (own group must have >= 1 liberty after captures)
// 4) Positional Superko + Simple Ko prohibition against historySet
func simulatePlace(
	cells *[MaxCells]uint8,
	size int,
	row, col int,
	color uint8,
	historySet map[string]struct{},
) (placeResult, error) {
	if row < 0 || row >= size || col < 0 || col >= size {
		return placeResult{}, ErrOutOfBounds
	}
	idx := row*size + col
	if cells[idx] != Empty {
		return placeResult{}, ErrPointOccupied
	}

	next := *cells
	next[idx] = color
	opp := opponentColor(color)

	capturedCount := 0
	lastCapturedIdx := -1
	var checkedOpp [MaxCells]bool

	for _, d := range orthoDirs {
		nr := row + d[0]
		nc := col + d[1]
		if nr < 0 || nr >= size || nc < 0 || nc >= size {
			continue
		}
		nIdx := nr*size + nc
		if next[nIdx] != opp || checkedOpp[nIdx] {
			continue
		}
		g := collectGroup(&next, size, nIdx)
		for _, s := range g.stones {
			checkedOpp[s] = true
		}
		if len(g.liberties) == 0 {
			for _, s := range g.stones {
				next[s] = Empty
				capturedCount++
				lastCapturedIdx = s
			}
		}
	}

	own := collectGroup(&next, size, idx)
	if len(own.liberties) == 0 {
		return placeResult{}, ErrSuicide
	}

	key := boardKey(&next, size)
	if historySet != nil {
		if _, seen := historySet[key]; seen {
			return placeResult{}, ErrKoViolation
		}
	}

	var koPt *Point
	if capturedCount == 1 && len(own.stones) == 1 && len(own.liberties) == 1 && own.liberties[0] == lastCapturedIdx {
		koPt = &Point{
			Row: lastCapturedIdx / size,
			Col: lastCapturedIdx % size,
		}
	}

	return placeResult{
		nextBoard:     next,
		nextKey:       key,
		capturedCount: capturedCount,
		ownGroupSize:  len(own.stones),
		ownLiberties:  len(own.liberties),
		koPoint:       koPt,
	}, nil
}

// computeAtariPoints returns every living stone belonging to a group with exactly 1 liberty,
// ordered deterministically by (row, col).
func computeAtariPoints(cells *[MaxCells]uint8, deadMask *[MaxCells]bool, size int) []AtariPoint {
	total := size * size
	var visited [MaxCells]bool
	var inAtari [MaxCells]uint8

	for idx := 0; idx < total; idx++ {
		c := cells[idx]
		if c == Empty || visited[idx] || (deadMask != nil && deadMask[idx]) {
			continue
		}
		g := collectGroup(cells, size, idx)
		for _, s := range g.stones {
			visited[s] = true
		}
		if len(g.liberties) == 1 {
			for _, s := range g.stones {
				if deadMask == nil || !deadMask[s] {
					inAtari[s] = c
				}
			}
		}
	}

	out := make([]AtariPoint, 0)
	for idx := 0; idx < total; idx++ {
		if inAtari[idx] != Empty {
			out = append(out, AtariPoint{
				Row:   idx / size,
				Col:   idx % size,
				Color: colorName(inAtari[idx]),
			})
		}
	}
	return out
}

// computeChineseScoring evaluates exact Chinese Area Scoring on the effective board
// (stones marked in deadMask are removed before flood-filling surrounded empty territory).
func computeChineseScoring(
	cells *[MaxCells]uint8,
	deadMask *[MaxCells]bool,
	size int,
	komi float64,
) ([][]int, ScoreBreakdown) {
	total := size * size
	var eff [MaxCells]uint8
	blackStones := 0
	whiteStones := 0

	for idx := 0; idx < total; idx++ {
		c := cells[idx]
		if deadMask != nil && deadMask[idx] {
			c = Empty
		}
		eff[idx] = c
		if c == Black {
			blackStones++
		} else if c == White {
			whiteStones++
		}
	}

	territory := make([][]int, size)
	for r := 0; r < size; r++ {
		territory[r] = make([]int, size)
	}

	blackTerritory := 0
	whiteTerritory := 0
	var visited [MaxCells]bool
	queue := make([]int, 0, 32)
	region := make([]int, 0, 32)

	for idx := 0; idx < total; idx++ {
		if eff[idx] != Empty || visited[idx] {
			continue
		}
		queue = queue[:0]
		region = region[:0]
		visited[idx] = true
		queue = append(queue, idx)
		touchesBlack := false
		touchesWhite := false

		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			region = append(region, cur)
			r := cur / size
			c := cur % size
			for _, d := range orthoDirs {
				nr := r + d[0]
				nc := c + d[1]
				if nr < 0 || nr >= size || nc < 0 || nc >= size {
					continue
				}
				nIdx := nr*size + nc
				v := eff[nIdx]
				if v == Empty {
					if !visited[nIdx] {
						visited[nIdx] = true
						queue = append(queue, nIdx)
					}
				} else if v == Black {
					touchesBlack = true
				} else if v == White {
					touchesWhite = true
				}
			}
		}

		owner := 0
		if touchesBlack && !touchesWhite {
			owner = int(Black)
			blackTerritory += len(region)
		} else if touchesWhite && !touchesBlack {
			owner = int(White)
			whiteTerritory += len(region)
		}
		if owner != 0 {
			for _, p := range region {
				territory[p/size][p%size] = owner
			}
		}
	}

	blackTotal := float64(blackStones + blackTerritory)
	whiteTotal := float64(whiteStones+whiteTerritory) + komi
	diff := blackTotal - whiteTotal
	margin := math.Round(math.Abs(diff)*10) / 10
	leader := "white"
	if blackTotal > whiteTotal {
		leader = "black"
	}

	return territory, ScoreBreakdown{
		BlackStones:    blackStones,
		BlackTerritory: blackTerritory,
		WhiteStones:    whiteStones,
		WhiteTerritory: whiteTerritory,
		Komi:           komi,
		BlackTotal:     blackTotal,
		WhiteTotal:     whiteTotal,
		Margin:         margin,
		Leader:         leader,
	}
}
