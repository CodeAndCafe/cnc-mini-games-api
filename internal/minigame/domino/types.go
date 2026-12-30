// Package domino implements the pure, deterministic Double-6 Domino engine
// supporting 2 to 4 players, draw and block modes, target score matches,
// canonical oriented chains, anti-cheat viewer hand masking, and 3-tier AI.
package domino

import "errors"

const (
	GameSlug = "domino"

	MinPlayers   = 2
	MaxPlayers   = 4
	TilesPerHand = 7
	TotalTiles   = 28
	MaxPip       = 6
)

type AIDifficulty string

const (
	AIEasy   AIDifficulty = "easy"
	AIMedium AIDifficulty = "medium"
	AIHard   AIDifficulty = "hard"
)

type Mode string

const (
	ModeDraw  Mode = "draw"
	ModeBlock Mode = "block"
)

type Phase string

const (
	PhasePlaying  Phase = "playing"
	PhaseRoundEnd Phase = "round_end"
	PhaseMatchEnd Phase = "match_end"
)

const (
	ThemeMonteCarloEmerald = "monte_carlo_emerald"
	ThemeObsidianVelvet    = "obsidian_velvet"
	ThemeIvoryWalnut       = "ivory_walnut"
)

var (
	ErrNotYourTurn     = errors.New("chưa đến lượt của bạn")
	ErrInvalidPhase    = errors.New("hành động không hợp lệ ở giai đoạn hiện tại")
	ErrInvalidAction   = errors.New("hành động Domino không hợp lệ")
	ErrInvalidMove     = errors.New("nước đánh quân Domino không hợp lệ")
	ErrTileNotInHand   = errors.New("bạn không có quân bài này trên tay")
	ErrInvalidSide     = errors.New("hướng đặt quân bài phải là left hoặc right")
	ErrCannotDraw      = errors.New("hiện tại không thể rút thêm bài từ kho")
	ErrCannotPass      = errors.New("bạn vẫn còn nước đánh hoặc phải rút bài trước khi bỏ lượt")
	ErrInvalidSeat     = errors.New("vị trí người chơi không hợp lệ")
	ErrGameAlreadyOver = errors.New("trận Domino đã kết thúc")
	ErrNotTimedOut     = errors.New("chưa có người chơi nào hết giờ")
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
	TargetScore    int          `json:"targetScore"`
	DominoMode     string       `json:"dominoMode"`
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

type Tile struct {
	ID string `json:"id"`
	A  int    `json:"a"`
	B  int    `json:"b"`
}

func (t Tile) PipSum() int {
	return t.A + t.B
}

func (t Tile) IsDouble() bool {
	return t.A == t.B
}

type ChainTile struct {
	ID           string `json:"id"`
	Left         int    `json:"left"`
	Right        int    `json:"right"`
	IsDouble     bool   `json:"isDouble"`
	PlayedBySeat int    `json:"playedBySeat"`
}

type HandView struct {
	SeatIndex int    `json:"seatIndex"`
	Count     int    `json:"count"`
	PipTotal  int    `json:"pipTotal"`
	Tiles     []Tile `json:"tiles,omitempty"`
}

type LegalPlay struct {
	TileID string `json:"tileId"`
	Side   string `json:"side"`
}

type LastAction struct {
	SeatIndex int    `json:"seatIndex"`
	Type      string `json:"type"`
	TileID    string `json:"tileId,omitempty"`
	Side      string `json:"side,omitempty"`
	Message   string `json:"message"`
}

type RoundResult struct {
	WinnerSeat    int    `json:"winnerSeat"`
	Reason        string `json:"reason"`
	PointsAwarded int    `json:"pointsAwarded"`
	SeatPips      []int  `json:"seatPips"`
}

type Snapshot struct {
	Phase             Phase         `json:"phase"`
	RoundNumber       int           `json:"roundNumber"`
	TargetScore       int           `json:"targetScore"`
	DominoMode        Mode          `json:"dominoMode"`
	TurnSeat          int           `json:"turnSeat"`
	Chain             []ChainTile   `json:"chain"`
	LeftEnd           int           `json:"leftEnd"`
	RightEnd          int           `json:"rightEnd"`
	BoneyardCount     int           `json:"boneyardCount"`
	Hands             []HandView    `json:"hands"`
	LegalPlays        []LegalPlay   `json:"legalPlays"`
	CanDraw           bool          `json:"canDraw"`
	CanPass           bool          `json:"canPass"`
	ConsecutivePasses int           `json:"consecutivePasses"`
	Scores            []int         `json:"scores"`
	LastAction        *LastAction   `json:"lastAction"`
	RoundResult       *RoundResult  `json:"roundResult"`
	TimeLeftMs        []int64       `json:"timeLeftMs,omitempty"`
	Outcome           *MatchOutcome `json:"outcome"`
}

func IsValidMode(m string) bool {
	return m == string(ModeDraw) || m == string(ModeBlock)
}

func IsValidTargetScore(score int) bool {
	return score == 1 || score == 50 || score == 100
}

func IsValidTheme(theme string) bool {
	switch theme {
	case ThemeMonteCarloEmerald, ThemeObsidianVelvet, ThemeIvoryWalnut:
		return true
	default:
		return false
	}
}

func normalizeDifficulty(d AIDifficulty) AIDifficulty {
	switch d {
	case AIEasy, AIMedium, AIHard:
		return d
	default:
		return AIMedium
	}
}

func normalizeMode(cfg Config) Mode {
	if cfg.DominoMode == string(ModeBlock) || cfg.Mode == string(ModeBlock) {
		return ModeBlock
	}
	return ModeDraw
}

func normalizeTargetScore(score int) int {
	if IsValidTargetScore(score) {
		return score
	}
	if score > 0 {
		return score
	}
	return 100
}
