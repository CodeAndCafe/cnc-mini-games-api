package xiangqi

import (
	"errors"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
)

const (
	SideRed   = "red"
	SideBlack = "black"
)

// PosDTO identifies a board intersection on the 10x9 Xiangqi grid.
type PosDTO struct {
	Row int `json:"row"`
	Col int `json:"col"`
}

// LegalMove describes one legal Xiangqi move, including Cannon screenPos when jumping.
type LegalMove struct {
	FromRow   int     `json:"fromRow"`
	FromCol   int     `json:"fromCol"`
	ToRow     int     `json:"toRow"`
	ToCol     int     `json:"toCol"`
	Notation  string  `json:"notation"`
	IsCapture bool    `json:"isCapture"`
	ScreenPos *PosDTO `json:"screenPos,omitempty"`
}

// LastMoveDTO summarizes the latest played Xiangqi move.
type LastMoveDTO struct {
	FromRow  int    `json:"fromRow"`
	FromCol  int    `json:"fromCol"`
	ToRow    int    `json:"toRow"`
	ToCol    int    `json:"toCol"`
	Piece    string `json:"piece"`
	Captured string `json:"captured,omitempty"`
	Notation string `json:"notation"`
}

// MoveRecord stores one ply in the Xiangqi move history.
type MoveRecord struct {
	Ply      int    `json:"ply"`
	Side     string `json:"side"`
	Notation string `json:"notation"`
	FromRow  int    `json:"fromRow"`
	FromCol  int    `json:"fromCol"`
	ToRow    int    `json:"toRow"`
	ToCol    int    `json:"toCol"`
}

// TimeLeftDTO holds remaining milliseconds for Red and Black.
type TimeLeftDTO struct {
	Red   int64 `json:"red"`
	Black int64 `json:"black"`
}

// XiangqiSnapshot is the canonical JSON state inside BoardRoomSnapshotDTO.State.
type XiangqiSnapshot struct {
	Board           [10][9]string           `json:"board"`
	Turn            string                  `json:"turn"`
	InCheck         bool                    `json:"inCheck"`
	CheckPos        *PosDTO                 `json:"checkPos"`
	LegalMoves      []LegalMove             `json:"legalMoves"`
	LastMove        *LastMoveDTO            `json:"lastMove"`
	CapturedByRed   []string                `json:"capturedByRed"`
	CapturedByBlack []string                `json:"capturedByBlack"`
	MaterialDiff    int                     `json:"materialDiff"`
	Moves           []MoveRecord            `json:"moves"`
	DrawOfferBy     string                  `json:"drawOfferBy"`
	TimeLeftMs      TimeLeftDTO             `json:"timeLeftMs"`
	Outcome         *boardgame.MatchOutcome `json:"outcome"`
}

type internalMove struct {
	fromRow, fromCol int
	toRow, toCol     int
	piece            string
	captured         string
	hasScreen        bool
	screenRow        int
	screenCol        int
}

type positionState struct {
	board           [10][9]string
	turn            string
	nonCapturePlies int
}

var (
	ErrGameFinished  = errors.New("ván Cờ Tướng đã kết thúc")
	ErrNotYourTurn   = errors.New("chưa đến lượt đi của bạn")
	ErrInvalidAction = errors.New("hành động Cờ Tướng không hợp lệ")
	ErrIllegalMove   = errors.New("nước đi không hợp lệ theo luật Cờ Tướng")
	ErrNoDrawOffer   = errors.New("hiện không có lời cầu hòa từ đối thủ")
)

func sideOfPiece(p string) string {
	if len(p) != 2 {
		return ""
	}
	if p[0] == 'r' {
		return SideRed
	}
	if p[0] == 'b' {
		return SideBlack
	}
	return ""
}

func opponentOf(side string) string {
	if side == SideRed {
		return SideBlack
	}
	return SideRed
}

func seatToSide(seat int) string {
	if seat == 0 {
		return SideRed
	}
	return SideBlack
}

func sideToSeat(side string) int {
	if side == SideRed {
		return 0
	}
	return 1
}

func pieceMaterial(p string) int {
	if len(p) != 2 {
		return 0
	}
	switch p[1] {
	case 'P':
		return 1
	case 'A', 'E':
		return 2
	case 'H':
		return 4
	case 'C':
		return 5
	case 'R':
		return 9
	default:
		return 0
	}
}

func initialPosition() positionState {
	var b [10][9]string
	// Black (rows 0..3)
	b[0] = [9]string{"bR", "bH", "bE", "bA", "bK", "bA", "bE", "bH", "bR"}
	b[2][1], b[2][7] = "bC", "bC"
	for _, c := range []int{0, 2, 4, 6, 8} {
		b[3][c] = "bP"
	}
	// Red (rows 6..9)
	for _, c := range []int{0, 2, 4, 6, 8} {
		b[6][c] = "rP"
	}
	b[7][1], b[7][7] = "rC", "rC"
	b[9] = [9]string{"rR", "rH", "rE", "rA", "rK", "rA", "rE", "rH", "rR"}
	return positionState{
		board:           b,
		turn:            SideRed,
		nonCapturePlies: 0,
	}
}
