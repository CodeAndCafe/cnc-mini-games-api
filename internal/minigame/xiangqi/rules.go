package xiangqi

import "fmt"

var (
	orthoDirs = [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
	diagDirs  = [4][2]int{{-1, -1}, {-1, 1}, {1, -1}, {1, 1}}
	// Horse moves: {legDR, legDC, destDR, destDC}
	horseSteps = [8][4]int{
		{-1, 0, -2, -1}, {-1, 0, -2, 1},
		{1, 0, 2, -1}, {1, 0, 2, 1},
		{0, -1, -1, -2}, {0, -1, 1, -2},
		{0, 1, -1, 2}, {0, 1, 1, 2},
	}
)

func inBounds(r, c int) bool {
	return r >= 0 && r < 10 && c >= 0 && c < 9
}

func inPalace(r, c int, side string) bool {
	if c < 3 || c > 5 {
		return false
	}
	if side == SideRed {
		return r >= 7 && r <= 9
	}
	return r >= 0 && r <= 2
}

func onHomeSide(r int, side string) bool {
	if side == SideRed {
		return r >= 5
	}
	return r <= 4
}

func findGeneral(board *[10][9]string, side string) (int, int, bool) {
	target := "rK"
	if side == SideBlack {
		target = "bK"
	}
	rowStart, rowEnd := 7, 9
	if side == SideBlack {
		rowStart, rowEnd = 0, 2
	}
	for r := rowStart; r <= rowEnd; r++ {
		for c := 3; c <= 5; c++ {
			if board[r][c] == target {
				return r, c, true
			}
		}
	}
	// Fallback full scan for custom test boards
	for r := 0; r < 10; r++ {
		for c := 0; c < 9; c++ {
			if board[r][c] == target {
				return r, c, true
			}
		}
	}
	return -1, -1, false
}

// generalsFacing reports whether Red and Black generals face each other on the same file with 0 pieces between.
func generalsFacing(board *[10][9]string) bool {
	rr, rc, okR := findGeneral(board, SideRed)
	br, bc, okB := findGeneral(board, SideBlack)
	if !okR || !okB || rc != bc {
		return false
	}
	lo, hi := br, rr
	if lo > hi {
		lo, hi = hi, lo
	}
	for r := lo + 1; r < hi; r++ {
		if board[r][rc] != "" {
			return false
		}
	}
	return true
}

// isInCheck checks whether `side`'s general is attacked by any opponent piece OR faces the enemy general directly.
func isInCheck(board *[10][9]string, side string) bool {
	kr, kc, ok := findGeneral(board, side)
	if !ok {
		return true
	}
	if generalsFacing(board) {
		return true
	}

	oppPrefix := byte('b')
	if side == SideBlack {
		oppPrefix = 'r'
	}
	oppChariot := string([]byte{oppPrefix, 'R'})
	oppCannon := string([]byte{oppPrefix, 'C'})
	oppHorse := string([]byte{oppPrefix, 'H'})
	oppSoldier := string([]byte{oppPrefix, 'P'})

	// 1. Orthogonal rays: Chariot (0 blockers) and Cannon (exactly 1 blocker)
	for _, d := range orthoDirs {
		nr, nc := kr+d[0], kc+d[1]
		screenSeen := false
		for inBounds(nr, nc) {
			p := board[nr][nc]
			if p != "" {
				if !screenSeen {
					if p == oppChariot {
						return true
					}
					screenSeen = true
				} else {
					if p == oppCannon {
						return true
					}
					break
				}
			}
			nr += d[0]
			nc += d[1]
		}
	}

	// 2. Enemy Horse attacks (check attacker's horse leg, which is diagonally adjacent to target square!)
	// From target (kr, kc), an enemy horse at (kr+hr, kc+hc) has its leg at (kr+legR, kc+legC).
	reverseHorse := [8][4]int{
		{-2, -1, -1, -1}, {-2, 1, -1, 1},
		{2, -1, 1, -1}, {2, 1, 1, 1},
		{-1, -2, -1, -1}, {1, -2, 1, -1},
		{-1, 2, -1, 1}, {1, 2, 1, 1},
	}
	for _, rh := range reverseHorse {
		hr, hc := kr+rh[0], kc+rh[1]
		lr, lc := kr+rh[2], kc+rh[3]
		if inBounds(hr, hc) && board[hr][hc] == oppHorse && board[lr][lc] == "" {
			return true
		}
	}

	// 3. Enemy Soldier attacks
	// Black soldier moves down (+1), so to attack Red king at (kr,kc) it stands at (kr-1,kc) or (kr,kc+-1)
	// Red soldier moves up (-1), so to attack Black king at (kr,kc) it stands at (kr+1,kc) or (kr,kc+-1)
	fwdRow := kr - 1
	if side == SideBlack {
		fwdRow = kr + 1
	}
	if inBounds(fwdRow, kc) && board[fwdRow][kc] == oppSoldier {
		return true
	}
	if kc-1 >= 0 && board[kr][kc-1] == oppSoldier {
		return true
	}
	if kc+1 < 9 && board[kr][kc+1] == oppSoldier {
		return true
	}

	return false
}

func generatePseudoLegalMoves(pos *positionState) []internalMove {
	moves := make([]internalMove, 0, 56)
	side := pos.turn
	opp := opponentOf(side)

	for r := 0; r < 10; r++ {
		for c := 0; c < 9; c++ {
			p := pos.board[r][c]
			if sideOfPiece(p) != side {
				continue
			}
			switch p[1] {
			case 'K':
				for _, d := range orthoDirs {
					nr, nc := r+d[0], c+d[1]
					if !inPalace(nr, nc, side) {
						continue
					}
					target := pos.board[nr][nc]
					if sideOfPiece(target) != side {
						moves = append(moves, internalMove{fromRow: r, fromCol: c, toRow: nr, toCol: nc, piece: p, captured: target})
					}
				}
			case 'A':
				for _, d := range diagDirs {
					nr, nc := r+d[0], c+d[1]
					if !inPalace(nr, nc, side) {
						continue
					}
					target := pos.board[nr][nc]
					if sideOfPiece(target) != side {
						moves = append(moves, internalMove{fromRow: r, fromCol: c, toRow: nr, toCol: nc, piece: p, captured: target})
					}
				}
			case 'E':
				for _, d := range diagDirs {
					eyeR, eyeC := r+d[0], c+d[1]
					nr, nc := r+2*d[0], c+2*d[1]
					if !inBounds(nr, nc) || !onHomeSide(nr, side) {
						continue
					}
					if pos.board[eyeR][eyeC] != "" {
						continue // Elephant eye blocked (Can Mat Tuong)
					}
					target := pos.board[nr][nc]
					if sideOfPiece(target) != side {
						moves = append(moves, internalMove{fromRow: r, fromCol: c, toRow: nr, toCol: nc, piece: p, captured: target})
					}
				}
			case 'H':
				for _, hs := range horseSteps {
					legR, legC := r+hs[0], c+hs[1]
					nr, nc := r+hs[2], c+hs[3]
					if !inBounds(nr, nc) || pos.board[legR][legC] != "" {
						continue // Horse leg blocked (Can Chan Ma)
					}
					target := pos.board[nr][nc]
					if sideOfPiece(target) != side {
						moves = append(moves, internalMove{fromRow: r, fromCol: c, toRow: nr, toCol: nc, piece: p, captured: target})
					}
				}
			case 'R':
				for _, d := range orthoDirs {
					nr, nc := r+d[0], c+d[1]
					for inBounds(nr, nc) {
						target := pos.board[nr][nc]
						if target == "" {
							moves = append(moves, internalMove{fromRow: r, fromCol: c, toRow: nr, toCol: nc, piece: p})
						} else {
							if sideOfPiece(target) == opp {
								moves = append(moves, internalMove{fromRow: r, fromCol: c, toRow: nr, toCol: nc, piece: p, captured: target})
							}
							break
						}
						nr += d[0]
						nc += d[1]
					}
				}
			case 'C':
				for _, d := range orthoDirs {
					nr, nc := r+d[0], c+d[1]
					screenSeen := false
					sr, sc := -1, -1
					for inBounds(nr, nc) {
						target := pos.board[nr][nc]
						if !screenSeen {
							if target == "" {
								moves = append(moves, internalMove{fromRow: r, fromCol: c, toRow: nr, toCol: nc, piece: p})
							} else {
								screenSeen = true
								sr, sc = nr, nc
							}
						} else if target != "" {
							if sideOfPiece(target) == opp {
								moves = append(moves, internalMove{
									fromRow: r, fromCol: c, toRow: nr, toCol: nc,
									piece: p, captured: target,
									hasScreen: true, screenRow: sr, screenCol: sc,
								})
							}
							break
						}
						nr += d[0]
						nc += d[1]
					}
				}
			case 'P':
				fwd := -1
				crossed := r <= 4
				if side == SideBlack {
					fwd = 1
					crossed = r >= 5
				}
				if nr := r + fwd; inBounds(nr, c) {
					target := pos.board[nr][c]
					if sideOfPiece(target) != side {
						moves = append(moves, internalMove{fromRow: r, fromCol: c, toRow: nr, toCol: c, piece: p, captured: target})
					}
				}
				if crossed {
					for _, dc := range [2]int{-1, 1} {
						nc := c + dc
						if !inBounds(r, nc) {
							continue
						}
						target := pos.board[r][nc]
						if sideOfPiece(target) != side {
							moves = append(moves, internalMove{fromRow: r, fromCol: c, toRow: r, toCol: nc, piece: p, captured: target})
						}
					}
				}
			}
		}
	}
	return moves
}

func applyInternalMove(pos positionState, m internalMove) positionState {
	next := pos
	next.board[m.fromRow][m.fromCol] = ""
	next.board[m.toRow][m.toCol] = m.piece
	if m.captured != "" {
		next.nonCapturePlies = 0
	} else {
		next.nonCapturePlies++
	}
	next.turn = opponentOf(pos.turn)
	return next
}

func generateLegalMoves(pos *positionState) []internalMove {
	pseudo := generatePseudoLegalMoves(pos)
	legal := make([]internalMove, 0, len(pseudo))
	for _, m := range pseudo {
		next := applyInternalMove(*pos, m)
		if !isInCheck(&next.board, pos.turn) {
			legal = append(legal, m)
		}
	}
	return legal
}

func pieceNameVi(p string) string {
	if len(p) != 2 {
		return "?"
	}
	switch p[1] {
	case 'K':
		return "Tướng"
	case 'A':
		return "Sĩ"
	case 'E':
		return "Tượng"
	case 'H':
		return "Mã"
	case 'R':
		return "Xe"
	case 'C':
		return "Pháo"
	case 'P':
		return "Tốt"
	default:
		return "?"
	}
}

// formatNotation produces concise Vietnamese Xiangqi notation (e.g. "Pháo 2-5", "Mã 8.7", "Xe 9.1").
func formatNotation(m internalMove) string {
	side := sideOfPiece(m.piece)
	fromFile := 9 - m.fromCol
	toFile := 9 - m.toCol
	delta := m.fromRow - m.toRow // positive = forward for Red
	if side == SideBlack {
		fromFile = m.fromCol + 1
		toFile = m.toCol + 1
		delta = m.toRow - m.fromRow // positive = forward for Black
	}
	name := pieceNameVi(m.piece)
	if m.fromRow == m.toRow {
		return fmt.Sprintf("%s %d-%d", name, fromFile, toFile)
	}
	op := "."
	if delta < 0 {
		op = "/"
		delta = -delta
	}
	// Linear pieces (K, R, C, P) report step count on vertical moves; diagonal pieces (A, E, H) report destination file
	if m.fromCol == m.toCol && (m.piece[1] == 'K' || m.piece[1] == 'R' || m.piece[1] == 'C' || m.piece[1] == 'P') {
		return fmt.Sprintf("%s %d%s%d", name, fromFile, op, delta)
	}
	return fmt.Sprintf("%s %d%s%d", name, fromFile, op, toFile)
}

func computeMaterialDiff(board *[10][9]string) int {
	diff := 0
	for r := 0; r < 10; r++ {
		for c := 0; c < 9; c++ {
			p := board[r][c]
			if p == "" {
				continue
			}
			v := pieceMaterial(p)
			if p[0] == 'r' {
				diff += v
			} else {
				diff -= v
			}
		}
	}
	return diff
}
