package chess

import (
	"errors"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
)

const (
	ColorWhite = "white"
	ColorBlack = "black"
)

// CastlingRights tracks king-side and queen-side castling availability for both colors.
type CastlingRights struct {
	WK bool `json:"wK"`
	WQ bool `json:"wQ"`
	BK bool `json:"bK"`
	BQ bool `json:"bQ"`
}

// LegalMove describes one legal FIDE chess move in the current position.
type LegalMove struct {
	From        string `json:"from"`
	To          string `json:"to"`
	SAN         string `json:"san"`
	Promotion   string `json:"promotion,omitempty"`
	IsCapture   bool   `json:"isCapture"`
	IsCastle    bool   `json:"isCastle,omitempty"`
	IsEnPassant bool   `json:"isEnPassant,omitempty"`
}

// LastMoveDTO summarizes the most recent played chess move.
type LastMoveDTO struct {
	From     string `json:"from"`
	To       string `json:"to"`
	SAN      string `json:"san"`
	Piece    string `json:"piece"`
	Captured string `json:"captured,omitempty"`
}

// MoveRecord stores one ply in the move log.
type MoveRecord struct {
	Ply   int    `json:"ply"`
	Color string `json:"color"`
	SAN   string `json:"san"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// TimeLeftDTO holds remaining milliseconds for each side.
type TimeLeftDTO struct {
	White int64 `json:"white"`
	Black int64 `json:"black"`
}

// ChessSnapshot is the exact JSON state serialized inside BoardRoomSnapshotDTO.State.
type ChessSnapshot struct {
	Board           [8][8]string            `json:"board"`
	Turn            string                  `json:"turn"`
	Castling        CastlingRights          `json:"castling"`
	EnPassant       string                  `json:"enPassant"`
	HalfMoveClock   int                     `json:"halfMoveClock"`
	FullMoveNumber  int                     `json:"fullMoveNumber"`
	InCheck         bool                    `json:"inCheck"`
	CheckSquare     string                  `json:"checkSquare"`
	LegalMoves      []LegalMove             `json:"legalMoves"`
	LastMove        *LastMoveDTO            `json:"lastMove"`
	CapturedByWhite []string                `json:"capturedByWhite"`
	CapturedByBlack []string                `json:"capturedByBlack"`
	MaterialDiff    int                     `json:"materialDiff"`
	Moves           []MoveRecord            `json:"moves"`
	DrawOfferBy     string                  `json:"drawOfferBy"`
	TimeLeftMs      TimeLeftDTO             `json:"timeLeftMs"`
	Outcome         *boardgame.MatchOutcome `json:"outcome"`
}

type coord struct {
	r int
	c int
}

type internalMove struct {
	fromR, fromC int
	toR, toC     int
	piece        string
	captured     string
	promotion    byte // 0, 'q', 'r', 'b', 'n'
	isCastle     bool
	isEnPassant  bool
}

type positionState struct {
	board          [8][8]string
	turn           string
	castling       CastlingRights
	enPassantR     int // -1 if none
	enPassantC     int // -1 if none
	halfMoveClock  int
	fullMoveNumber int
}

var (
	ErrGameFinished  = errors.New("ván Cờ Vua đã kết thúc")
	ErrNotYourTurn   = errors.New("chưa đến lượt đi của bạn")
	ErrInvalidAction = errors.New("hành động Cờ Vua không hợp lệ")
	ErrIllegalMove   = errors.New("nước đi không hợp lệ theo luật Cờ Vua")
	ErrNoDrawOffer   = errors.New("hiện không có lời cầu hòa từ đối thủ")
)

func sideOfPiece(p string) string {
	if len(p) != 2 {
		return ""
	}
	if p[0] == 'w' {
		return ColorWhite
	}
	if p[0] == 'b' {
		return ColorBlack
	}
	return ""
}

func opponentOf(color string) string {
	if color == ColorWhite {
		return ColorBlack
	}
	return ColorWhite
}

func seatToColor(seat int) string {
	if seat == 0 {
		return ColorWhite
	}
	return ColorBlack
}

func colorToSeat(color string) int {
	if color == ColorWhite {
		return 0
	}
	return 1
}

func pieceValue(p string) int {
	if len(p) != 2 {
		return 0
	}
	switch p[1] {
	case 'P':
		return 1
	case 'N', 'B':
		return 3
	case 'R':
		return 5
	case 'Q':
		return 9
	default:
		return 0
	}
}

func toSquare(r, c int) string {
	if r < 0 || r > 7 || c < 0 || c > 7 {
		return ""
	}
	return string([]byte{byte('a' + c), byte('8' - r)})
}

func parseSquare(sq string) (int, int, bool) {
	if len(sq) != 2 {
		return -1, -1, false
	}
	file := sq[0]
	rank := sq[1]
	if file >= 'A' && file <= 'H' {
		file = file - 'A' + 'a'
	}
	if file < 'a' || file > 'h' || rank < '1' || rank > '8' {
		return -1, -1, false
	}
	return int('8' - rank), int(file - 'a'), true
}

func initialPosition() positionState {
	var b [8][8]string
	backBlack := [8]string{"bR", "bN", "bB", "bQ", "bK", "bB", "bN", "bR"}
	backWhite := [8]string{"wR", "wN", "wB", "wQ", "wK", "wB", "wN", "wR"}
	for c := 0; c < 8; c++ {
		b[0][c] = backBlack[c]
		b[1][c] = "bP"
		b[6][c] = "wP"
		b[7][c] = backWhite[c]
	}
	return positionState{
		board:          b,
		turn:           ColorWhite,
		castling:       CastlingRights{WK: true, WQ: true, BK: true, BQ: true},
		enPassantR:     -1,
		enPassantC:     -1,
		halfMoveClock:  0,
		fullMoveNumber: 1,
	}
}
