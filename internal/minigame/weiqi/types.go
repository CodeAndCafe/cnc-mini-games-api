// Package weiqi implements the pure, deterministic Go (Weiqi / Co Vay) engine
// supporting 9x9, 13x13, and 19x19 boards, Komi, exact flood-fill liberties and
// captures, suicide prevention, Simple Ko and positional Superko, 2-pass scoring
// phase with dead-group toggling, Chinese Area Scoring, chess clocks, and 3-tier AI.
package weiqi

import "errors"

const (
	GameSlug = "go"

	Empty uint8 = 0
	Black uint8 = 1
	White uint8 = 2

	BoardSize9   = 9
	BoardSize13  = 13
	BoardSize19  = 19
	MaxBoardSize = 19
	MaxCells     = MaxBoardSize * MaxBoardSize

	DefaultKomi9  = 6.5
	DefaultKomi13 = 6.5
	DefaultKomi19 = 7.5
)

type AIDifficulty string

const (
	AIEasy   AIDifficulty = "easy"
	AIMedium AIDifficulty = "medium"
	AIHard   AIDifficulty = "hard"
)

type Phase string

const (
	PhasePlaying  Phase = "playing"
	PhaseScoring  Phase = "scoring"
	PhaseFinished Phase = "finished"
)

const (
	ModeGo9  = "go_9"
	ModeGo13 = "go_13"
	ModeGo19 = "go_19"

	ThemeKyotoHinoki = "kyoto_hinoki"
	ThemeObsidianZen = "obsidian_zen"
	ThemeCeladonMist = "celadon_mist"
)

var (
	ErrNotYourTurn     = errors.New("chưa đến lượt của bạn")
	ErrInvalidPhase    = errors.New("hành động không hợp lệ ở giai đoạn hiện tại")
	ErrInvalidAction   = errors.New("hành động Cờ Vây không hợp lệ")
	ErrInvalidSeat     = errors.New("vị trí người chơi không hợp lệ")
	ErrOutOfBounds     = errors.New("tọa độ nằm ngoài bàn cờ")
	ErrPointOccupied   = errors.New("giao điểm đã có quân cờ")
	ErrEmptyPoint      = errors.New("giao điểm không có quân cờ để đánh dấu")
	ErrSuicide         = errors.New("nước đi tự sát không được phép")
	ErrKoViolation     = errors.New("vi phạm luật Cướp Cờ (Ko/Superko)")
	ErrGameAlreadyOver = errors.New("ván Cờ Vây đã kết thúc")
	ErrNotTimedOut     = errors.New("đối thủ chưa hết thời gian")
)

type SeatConfig struct {
	SeatIndex   int    `json:"seatIndex"`
	ActorID     string `json:"actorId"`
	DisplayName string `json:"displayName"`
	IsBot       bool   `json:"isBot"`
	SeatSide    string `json:"seatSide"`
}

type Config struct {
	Mode           string       `json:"mode"`
	BoardTheme     string       `json:"boardTheme"`
	AIDifficulty   AIDifficulty `json:"aiDifficulty"`
	MaxPlayers     int          `json:"maxPlayers"`
	TimeControlSec int          `json:"timeControlSec"`
	IncrementSec   int          `json:"incrementSec"`
	BoardSize      int          `json:"boardSize"`
	Komi           float64      `json:"komi"`
	Seed           int64        `json:"seed,omitempty"`
}

type ActionInput struct {
	SeatIndex int            `json:"seatIndex"`
	ActorID   string         `json:"actorId"`
	Type      string         `json:"type"`
	Payload   map[string]any `json:"payload"`
}

type MatchOutcome struct {
	Finished    bool   `json:"finished"`
	WinnerSeat  int    `json:"winnerSeat"`
	WinnerSide  string `json:"winnerSide"`
	Reason      string `json:"reason"`
	Scores      []int  `json:"scores"`
	SummaryText string `json:"summaryText"`
}

type Point struct {
	Row int `json:"row"`
	Col int `json:"col"`
}

type LastMove struct {
	Row           int    `json:"row"`
	Col           int    `json:"col"`
	Color         string `json:"color"`
	Pass          bool   `json:"pass"`
	CapturedCount int    `json:"capturedCount"`
	Coord         string `json:"coord"`
}

type AtariPoint struct {
	Row   int    `json:"row"`
	Col   int    `json:"col"`
	Color string `json:"color"`
}

type ScoreConfirm struct {
	Black bool `json:"black"`
	White bool `json:"white"`
}

type ScoreBreakdown struct {
	BlackStones    int     `json:"blackStones"`
	BlackTerritory int     `json:"blackTerritory"`
	WhiteStones    int     `json:"whiteStones"`
	WhiteTerritory int     `json:"whiteTerritory"`
	Komi           float64 `json:"komi"`
	BlackTotal     float64 `json:"blackTotal"`
	WhiteTotal     float64 `json:"whiteTotal"`
	Margin         float64 `json:"margin"`
	Leader         string  `json:"leader"`
}

type MoveRecord struct {
	Ply   int    `json:"ply"`
	Color string `json:"color"`
	Row   int    `json:"row"`
	Col   int    `json:"col"`
	Pass  bool   `json:"pass"`
	Coord string `json:"coord"`
}

type TimeLeftMs struct {
	Black int64 `json:"black"`
	White int64 `json:"white"`
}

type Snapshot struct {
	BoardSize         int            `json:"boardSize"`
	Komi              float64        `json:"komi"`
	Phase             Phase          `json:"phase"`
	Board             [][]int        `json:"board"`
	Turn              string         `json:"turn"`
	KoPoint           *Point         `json:"koPoint"`
	CapturesBlack     int            `json:"capturesBlack"`
	CapturesWhite     int            `json:"capturesWhite"`
	ConsecutivePasses int            `json:"consecutivePasses"`
	LastMove          *LastMove      `json:"lastMove"`
	AtariPoints       []AtariPoint   `json:"atariPoints"`
	TerritoryMap      [][]int        `json:"territoryMap"`
	DeadStones        []Point        `json:"deadStones"`
	ScoreConfirmedBy  ScoreConfirm   `json:"scoreConfirmedBy"`
	ScoreBreakdown    ScoreBreakdown `json:"scoreBreakdown"`
	Moves             []MoveRecord   `json:"moves"`
	TimeLeftMs        TimeLeftMs     `json:"timeLeftMs"`
	Outcome           *MatchOutcome  `json:"outcome"`
}

func IsValidBoardSize(size int) bool {
	return size == BoardSize9 || size == BoardSize13 || size == BoardSize19
}

func IsValidTheme(theme string) bool {
	switch theme {
	case ThemeKyotoHinoki, ThemeObsidianZen, ThemeCeladonMist:
		return true
	default:
		return false
	}
}

func DefaultKomiForSize(size int) float64 {
	if size == BoardSize19 {
		return DefaultKomi19
	}
	return DefaultKomi9
}

func colorName(c uint8) string {
	if c == White {
		return "white"
	}
	return "black"
}

func opponentColor(c uint8) uint8 {
	if c == Black {
		return White
	}
	return Black
}

func colorForSeat(seat int) uint8 {
	if seat == 1 {
		return White
	}
	return Black
}

func seatForColor(c uint8) int {
	if c == White {
		return 1
	}
	return 0
}

func normalizeDifficulty(d AIDifficulty) AIDifficulty {
	switch d {
	case AIEasy, AIMedium, AIHard:
		return d
	default:
		return AIMedium
	}
}

func resolveBoardSize(cfg Config) int {
	if IsValidBoardSize(cfg.BoardSize) {
		return cfg.BoardSize
	}
	switch cfg.Mode {
	case ModeGo13:
		return BoardSize13
	case ModeGo19:
		return BoardSize19
	default:
		return BoardSize9
	}
}
