package chess

import (
	"fmt"
	"strings"
)

var (
	knightOffsets = [8][2]int{{-2, -1}, {-2, 1}, {-1, -2}, {-1, 2}, {1, -2}, {1, 2}, {2, -1}, {2, 1}}
	kingOffsets   = [8][2]int{{-1, -1}, {-1, 0}, {-1, 1}, {0, -1}, {0, 1}, {1, -1}, {1, 0}, {1, 1}}
	bishopDirs    = [4][2]int{{-1, -1}, {-1, 1}, {1, -1}, {1, 1}}
	rookDirs      = [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
	promoPieces   = [4]byte{'q', 'r', 'b', 'n'}
)

func inBounds(r, c int) bool {
	return r >= 0 && r < 8 && c >= 0 && c < 8
}

func findKing(board *[8][8]string, color string) (int, int, bool) {
	target := "wK"
	if color == ColorBlack {
		target = "bK"
	}
	for r := 0; r < 8; r++ {
		for c := 0; c < 8; c++ {
			if board[r][c] == target {
				return r, c, true
			}
		}
	}
	return -1, -1, false
}

// isSquareAttacked checks whether (tr, tc) is attacked by any piece of byColor.
func isSquareAttacked(board *[8][8]string, tr, tc int, byColor string) bool {
	prefix := byte('w')
	pawnSourceRow := tr + 1 // white pawns attack upwards (from r+1 to r)
	if byColor == ColorBlack {
		prefix = 'b'
		pawnSourceRow = tr - 1 // black pawns attack downwards (from r-1 to r)
	}

	// Pawn attacks
	if pawnSourceRow >= 0 && pawnSourceRow < 8 {
		pawnCode := string([]byte{prefix, 'P'})
		if tc-1 >= 0 && board[pawnSourceRow][tc-1] == pawnCode {
			return true
		}
		if tc+1 < 8 && board[pawnSourceRow][tc+1] == pawnCode {
			return true
		}
	}

	// Knight attacks
	knightCode := string([]byte{prefix, 'N'})
	for _, d := range knightOffsets {
		nr, nc := tr+d[0], tc+d[1]
		if inBounds(nr, nc) && board[nr][nc] == knightCode {
			return true
		}
	}

	// King attacks
	kingCode := string([]byte{prefix, 'K'})
	for _, d := range kingOffsets {
		nr, nc := tr+d[0], tc+d[1]
		if inBounds(nr, nc) && board[nr][nc] == kingCode {
			return true
		}
	}

	// Bishop / Queen diagonals
	bishopCode := string([]byte{prefix, 'B'})
	queenCode := string([]byte{prefix, 'Q'})
	for _, d := range bishopDirs {
		nr, nc := tr+d[0], tc+d[1]
		for inBounds(nr, nc) {
			p := board[nr][nc]
			if p != "" {
				if p == bishopCode || p == queenCode {
					return true
				}
				break
			}
			nr += d[0]
			nc += d[1]
		}
	}

	// Rook / Queen orthogonals
	rookCode := string([]byte{prefix, 'R'})
	for _, d := range rookDirs {
		nr, nc := tr+d[0], tc+d[1]
		for inBounds(nr, nc) {
			p := board[nr][nc]
			if p != "" {
				if p == rookCode || p == queenCode {
					return true
				}
				break
			}
			nr += d[0]
			nc += d[1]
		}
	}

	return false
}

func isInCheck(board *[8][8]string, color string) bool {
	kr, kc, ok := findKing(board, color)
	if !ok {
		return false
	}
	return isSquareAttacked(board, kr, kc, opponentOf(color))
}

func generatePseudoLegalMoves(pos *positionState) []internalMove {
	moves := make([]internalMove, 0, 48)
	side := pos.turn
	opp := opponentOf(side)

	for r := 0; r < 8; r++ {
		for c := 0; c < 8; c++ {
			p := pos.board[r][c]
			if sideOfPiece(p) != side {
				continue
			}
			switch p[1] {
			case 'P':
				dir := -1
				startRow := 6
				promoRow := 0
				if side == ColorBlack {
					dir = 1
					startRow = 1
					promoRow = 7
				}
				nr := r + dir
				if inBounds(nr, c) && pos.board[nr][c] == "" {
					if nr == promoRow {
						for _, pr := range promoPieces {
							moves = append(moves, internalMove{fromR: r, fromC: c, toR: nr, toC: c, piece: p, promotion: pr})
						}
					} else {
						moves = append(moves, internalMove{fromR: r, fromC: c, toR: nr, toC: c, piece: p})
						nnr := r + 2*dir
						if r == startRow && pos.board[nnr][c] == "" {
							moves = append(moves, internalMove{fromR: r, fromC: c, toR: nnr, toC: c, piece: p})
						}
					}
				}
				for _, dc := range [2]int{-1, 1} {
					nc := c + dc
					if !inBounds(nr, nc) {
						continue
					}
					target := pos.board[nr][nc]
					if sideOfPiece(target) == opp {
						if nr == promoRow {
							for _, pr := range promoPieces {
								moves = append(moves, internalMove{fromR: r, fromC: c, toR: nr, toC: nc, piece: p, captured: target, promotion: pr})
							}
						} else {
							moves = append(moves, internalMove{fromR: r, fromC: c, toR: nr, toC: nc, piece: p, captured: target})
						}
					} else if nr == pos.enPassantR && nc == pos.enPassantC {
						epCap := pos.board[r][nc]
						if sideOfPiece(epCap) == opp && epCap[1] == 'P' {
							moves = append(moves, internalMove{fromR: r, fromC: c, toR: nr, toC: nc, piece: p, captured: epCap, isEnPassant: true})
						}
					}
				}
			case 'N':
				for _, d := range knightOffsets {
					nr, nc := r+d[0], c+d[1]
					if !inBounds(nr, nc) {
						continue
					}
					target := pos.board[nr][nc]
					if sideOfPiece(target) != side {
						moves = append(moves, internalMove{fromR: r, fromC: c, toR: nr, toC: nc, piece: p, captured: target})
					}
				}
			case 'B':
				moves = appendSlidingMoves(moves, pos, r, c, p, side, bishopDirs[:])
			case 'R':
				moves = appendSlidingMoves(moves, pos, r, c, p, side, rookDirs[:])
			case 'Q':
				moves = appendSlidingMoves(moves, pos, r, c, p, side, bishopDirs[:])
				moves = appendSlidingMoves(moves, pos, r, c, p, side, rookDirs[:])
			case 'K':
				for _, d := range kingOffsets {
					nr, nc := r+d[0], c+d[1]
					if !inBounds(nr, nc) {
						continue
					}
					target := pos.board[nr][nc]
					if sideOfPiece(target) != side {
						moves = append(moves, internalMove{fromR: r, fromC: c, toR: nr, toC: nc, piece: p, captured: target})
					}
				}
				// Castling validation: king not in check, squares empty, does not pass through or land in check
				if side == ColorWhite && r == 7 && c == 4 && !isSquareAttacked(&pos.board, 7, 4, ColorBlack) {
					if pos.castling.WK && pos.board[7][7] == "wR" && pos.board[7][5] == "" && pos.board[7][6] == "" &&
						!isSquareAttacked(&pos.board, 7, 5, ColorBlack) && !isSquareAttacked(&pos.board, 7, 6, ColorBlack) {
						moves = append(moves, internalMove{fromR: 7, fromC: 4, toR: 7, toC: 6, piece: p, isCastle: true})
					}
					if pos.castling.WQ && pos.board[7][0] == "wR" && pos.board[7][1] == "" && pos.board[7][2] == "" && pos.board[7][3] == "" &&
						!isSquareAttacked(&pos.board, 7, 3, ColorBlack) && !isSquareAttacked(&pos.board, 7, 2, ColorBlack) {
						moves = append(moves, internalMove{fromR: 7, fromC: 4, toR: 7, toC: 2, piece: p, isCastle: true})
					}
				} else if side == ColorBlack && r == 0 && c == 4 && !isSquareAttacked(&pos.board, 0, 4, ColorWhite) {
					if pos.castling.BK && pos.board[0][7] == "bR" && pos.board[0][5] == "" && pos.board[0][6] == "" &&
						!isSquareAttacked(&pos.board, 0, 5, ColorWhite) && !isSquareAttacked(&pos.board, 0, 6, ColorWhite) {
						moves = append(moves, internalMove{fromR: 0, fromC: 4, toR: 0, toC: 6, piece: p, isCastle: true})
					}
					if pos.castling.BQ && pos.board[0][0] == "bR" && pos.board[0][1] == "" && pos.board[0][2] == "" && pos.board[0][3] == "" &&
						!isSquareAttacked(&pos.board, 0, 3, ColorWhite) && !isSquareAttacked(&pos.board, 0, 2, ColorWhite) {
						moves = append(moves, internalMove{fromR: 0, fromC: 4, toR: 0, toC: 2, piece: p, isCastle: true})
					}
				}
			}
		}
	}
	return moves
}

func appendSlidingMoves(moves []internalMove, pos *positionState, r, c int, p, side string, dirs [][2]int) []internalMove {
	for _, d := range dirs {
		nr, nc := r+d[0], c+d[1]
		for inBounds(nr, nc) {
			target := pos.board[nr][nc]
			if target == "" {
				moves = append(moves, internalMove{fromR: r, fromC: c, toR: nr, toC: nc, piece: p})
			} else {
				if sideOfPiece(target) != side {
					moves = append(moves, internalMove{fromR: r, fromC: c, toR: nr, toC: nc, piece: p, captured: target})
				}
				break
			}
			nr += d[0]
			nc += d[1]
		}
	}
	return moves
}

func applyInternalMove(pos positionState, m internalMove) positionState {
	next := pos
	moving := m.piece
	if m.promotion != 0 {
		moving = string([]byte{moving[0], byte(strings.ToUpper(string(m.promotion))[0])})
	}
	next.board[m.fromR][m.fromC] = ""
	if m.isEnPassant {
		next.board[m.fromR][m.toC] = ""
	}
	next.board[m.toR][m.toC] = moving

	// Move rook on castling
	if m.isCastle {
		if m.toC == 6 {
			next.board[m.toR][5] = next.board[m.toR][7]
			next.board[m.toR][7] = ""
		} else if m.toC == 2 {
			next.board[m.toR][3] = next.board[m.toR][0]
			next.board[m.toR][0] = ""
		}
	}

	// Update castling rights on king/rook move or rook capture
	if m.piece == "wK" {
		next.castling.WK = false
		next.castling.WQ = false
	} else if m.piece == "bK" {
		next.castling.BK = false
		next.castling.BQ = false
	}
	if (m.fromR == 7 && m.fromC == 7) || (m.toR == 7 && m.toC == 7) {
		next.castling.WK = false
	}
	if (m.fromR == 7 && m.fromC == 0) || (m.toR == 7 && m.toC == 0) {
		next.castling.WQ = false
	}
	if (m.fromR == 0 && m.fromC == 7) || (m.toR == 0 && m.toC == 7) {
		next.castling.BK = false
	}
	if (m.fromR == 0 && m.fromC == 0) || (m.toR == 0 && m.toC == 0) {
		next.castling.BQ = false
	}

	// En passant square
	next.enPassantR, next.enPassantC = -1, -1
	if m.piece[1] == 'P' && (m.toR-m.fromR == 2 || m.fromR-m.toR == 2) {
		next.enPassantR = (m.fromR + m.toR) / 2
		next.enPassantC = m.fromC
	}

	// Clocks and turn
	if m.piece[1] == 'P' || m.captured != "" {
		next.halfMoveClock = 0
	} else {
		next.halfMoveClock++
	}
	if pos.turn == ColorBlack {
		next.fullMoveNumber++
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

func formatSAN(pos *positionState, m internalMove, allLegal []internalMove) string {
	var b strings.Builder
	if m.isCastle {
		if m.toC == 6 {
			b.WriteString("O-O")
		} else {
			b.WriteString("O-O-O")
		}
	} else {
		pType := m.piece[1]
		if pType == 'P' {
			if m.captured != "" {
				b.WriteByte(byte('a' + m.fromC))
				b.WriteByte('x')
			}
			b.WriteString(toSquare(m.toR, m.toC))
			if m.promotion != 0 {
				b.WriteByte('=')
				b.WriteByte(byte(strings.ToUpper(string(m.promotion))[0]))
			}
		} else {
			b.WriteByte(pType)
			// Disambiguation among other legal moves of the same piece type to the same square
			needFile, needRank, anyOther := false, false, false
			sameFile, sameRank := false, false
			for _, o := range allLegal {
				if o.piece == m.piece && o.toR == m.toR && o.toC == m.toC && (o.fromR != m.fromR || o.fromC != m.fromC) {
					anyOther = true
					if o.fromC == m.fromC {
						sameFile = true
					}
					if o.fromR == m.fromR {
						sameRank = true
					}
				}
			}
			if anyOther {
				if !sameFile {
					needFile = true
				} else if !sameRank {
					needRank = true
				} else {
					needFile = true
					needRank = true
				}
			}
			if needFile {
				b.WriteByte(byte('a' + m.fromC))
			}
			if needRank {
				b.WriteByte(byte('8' - m.fromR))
			}
			if m.captured != "" {
				b.WriteByte('x')
			}
			b.WriteString(toSquare(m.toR, m.toC))
		}
	}

	next := applyInternalMove(*pos, m)
	if isInCheck(&next.board, next.turn) {
		if len(generateLegalMoves(&next)) == 0 {
			b.WriteByte('#')
		} else {
			b.WriteByte('+')
		}
	}
	return b.String()
}

// positionRepetitionKey returns a canonical string key for FIDE threefold repetition.
func positionRepetitionKey(pos *positionState) string {
	var b strings.Builder
	b.Grow(144)
	for r := 0; r < 8; r++ {
		for c := 0; c < 8; c++ {
			if pos.board[r][c] == "" {
				b.WriteString("..")
			} else {
				b.WriteString(pos.board[r][c])
			}
		}
	}
	b.WriteByte('|')
	b.WriteString(pos.turn)
	b.WriteByte('|')
	if pos.castling.WK {
		b.WriteByte('K')
	}
	if pos.castling.WQ {
		b.WriteByte('Q')
	}
	if pos.castling.BK {
		b.WriteByte('k')
	}
	if pos.castling.BQ {
		b.WriteByte('q')
	}
	// Only include en passant square if an opponent pawn can legally capture on it
	if pos.enPassantR >= 0 && pos.enPassantC >= 0 {
		for _, m := range generateLegalMoves(pos) {
			if m.isEnPassant {
				b.WriteString(fmt.Sprintf("|%d,%d", pos.enPassantR, pos.enPassantC))
				break
			}
		}
	}
	return b.String()
}

// isInsufficientMaterial checks FIDE dead-position draws:
// K vs K, K+B vs K, K+N vs K, K+B vs K+B on same-colored squares.
func isInsufficientMaterial(board *[8][8]string) bool {
	var wMinors, bMinors []struct {
		kind  byte
		color int // 0 light, 1 dark
	}
	for r := 0; r < 8; r++ {
		for c := 0; c < 8; c++ {
			p := board[r][c]
			if p == "" || p[1] == 'K' {
				continue
			}
			if p[1] == 'P' || p[1] == 'R' || p[1] == 'Q' {
				return false
			}
			item := struct {
				kind  byte
				color int
			}{kind: p[1], color: (r + c) % 2}
			if p[0] == 'w' {
				wMinors = append(wMinors, item)
			} else {
				bMinors = append(bMinors, item)
			}
		}
	}
	total := len(wMinors) + len(bMinors)
	if total <= 1 {
		return true
	}
	if total == 2 && len(wMinors) == 1 && len(bMinors) == 1 &&
		wMinors[0].kind == 'B' && bMinors[0].kind == 'B' && wMinors[0].color == bMinors[0].color {
		return true
	}
	return false
}

func computeMaterialDiff(board *[8][8]string) int {
	diff := 0
	for r := 0; r < 8; r++ {
		for c := 0; c < 8; c++ {
			p := board[r][c]
			if p == "" {
				continue
			}
			v := pieceValue(p)
			if p[0] == 'w' {
				diff += v
			} else {
				diff -= v
			}
		}
	}
	return diff
}
