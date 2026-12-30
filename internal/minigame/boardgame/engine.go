package boardgame

import "strings"

// GameSlug identifies one of the 4 canonical Luxury 2027 Board Games.
type GameSlug string

const (
	GameChess   GameSlug = "chess"
	GameXiangqi GameSlug = "xiangqi"
	GameDomino  GameSlug = "domino"
	GameGo      GameSlug = "go"
)

// AllSlugs lists all 4 board game slugs in canonical order.
var AllSlugs = []GameSlug{GameChess, GameXiangqi, GameDomino, GameGo}

// IsValidSlug reports whether raw matches one of the 4 canonical board game slugs.
func IsValidSlug(raw string) bool {
	switch GameSlug(strings.ToLower(strings.TrimSpace(raw))) {
	case GameChess, GameXiangqi, GameDomino, GameGo:
		return true
	default:
		return false
	}
}

// ParseSlug normalizes raw into a canonical GameSlug.
func ParseSlug(raw string) (GameSlug, bool) {
	s := GameSlug(strings.ToLower(strings.TrimSpace(raw)))
	if IsValidSlug(string(s)) {
		return s, true
	}
	return "", false
}

// AIDifficulty specifies the bot strength tier.
type AIDifficulty string

const (
	AIEasy   AIDifficulty = "easy"
	AIMedium AIDifficulty = "medium"
	AIHard   AIDifficulty = "hard"
)

// ParseDifficulty normalizes a raw difficulty string to a valid AIDifficulty.
func ParseDifficulty(raw string, fallback AIDifficulty) AIDifficulty {
	switch AIDifficulty(strings.ToLower(strings.TrimSpace(raw))) {
	case AIEasy:
		return AIEasy
	case AIMedium:
		return AIMedium
	case AIHard:
		return AIHard
	default:
		if fallback != "" {
			return fallback
		}
		return AIMedium
	}
}

// SeatConfig describes one seated player or bot when initializing a match.
type SeatConfig struct {
	SeatIndex   int    `json:"seatIndex"`
	ActorID     string `json:"actorId"`
	DisplayName string `json:"displayName"`
	IsBot       bool   `json:"isBot"`
	SeatSide    string `json:"seatSide"`
}

// MatchConfig carries unified configuration across all 4 board games.
type MatchConfig struct {
	Mode           string       `json:"mode"`
	BoardTheme     string       `json:"boardTheme"`
	AIDifficulty   AIDifficulty `json:"aiDifficulty"`
	MaxPlayers     int          `json:"maxPlayers"`
	TimeControlSec int          `json:"timeControlSec"` // Chess/Xiangqi/Go: 0 (unlimited), 180, 300, 600, 900
	IncrementSec   int          `json:"incrementSec"`   // 0, 2, 5, 10
	BoardSize      int          `json:"boardSize"`      // Go: 9, 13, 19
	Komi           float64      `json:"komi"`           // Go: 6.5 (9/13) or 7.5 (19)
	TargetScore    int          `json:"targetScore"`    // Domino: 1 (single round), 50, 100
	DominoMode     string       `json:"dominoMode"`     // Domino: "draw" | "block"
}

// ActionInput is the unified player or AI move input passed into Engine.ApplyAction.
type ActionInput struct {
	SeatIndex int            `json:"seatIndex"`
	ActorID   string         `json:"actorId"`
	Type      string         `json:"type"`
	Payload   map[string]any `json:"payload"`
}

// MatchOutcome captures the terminal result of any board game match.
type MatchOutcome struct {
	Finished    bool   `json:"finished"`
	WinnerSeat  int    `json:"winnerSeat"`  // -1 for draw
	WinnerSide  string `json:"winnerSide"`  // "white"|"black"|"red"|"draw"|"p0"..
	Reason      string `json:"reason"`      // "checkmate"|"stalemate"|"resign"|"timeout"|"score"|"domino"|"blocked"|...
	Scores      []int  `json:"scores"`      // per-seat final score
	SummaryText string `json:"summaryText"` // Vietnamese concise summary
}

// Engine is the authoritative state-machine interface shared by chess, xiangqi, domino, and weiqi.
type Engine interface {
	Slug() GameSlug
	CurrentTurnSeat() int
	IsFinished() bool
	Outcome() MatchOutcome
	ApplyAction(in ActionInput) error
	StepAI(difficulty AIDifficulty) (ActionInput, error)
	ForceResign(seatIndex int) error
	ForceTimeout(seatIndex int) error
	SnapshotForViewer(viewerSeat int) any
	TickClock(elapsedMs int64) (timedOutSeat int)
	SeatTimeLeftMs(seatIndex int) int64
}

// DefaultConfig returns canonical defaults for a given board game slug.
func DefaultConfig(slug GameSlug) MatchConfig {
	switch slug {
	case GameChess:
		return MatchConfig{
			Mode:           "rapid",
			BoardTheme:     "obsidian_marble",
			AIDifficulty:   AIMedium,
			MaxPlayers:     2,
			TimeControlSec: 600,
			IncrementSec:   5,
		}
	case GameXiangqi:
		return MatchConfig{
			Mode:           "rapid",
			BoardTheme:     "imperial_rosewood",
			AIDifficulty:   AIMedium,
			MaxPlayers:     2,
			TimeControlSec: 600,
			IncrementSec:   5,
		}
	case GameDomino:
		return MatchConfig{
			Mode:         "draw",
			BoardTheme:   "monte_carlo_emerald",
			AIDifficulty: AIMedium,
			MaxPlayers:   2,
			TargetScore:  100,
			DominoMode:   "draw",
		}
	case GameGo:
		return MatchConfig{
			Mode:           "go_9",
			BoardTheme:     "kyoto_hinoki",
			AIDifficulty:   AIMedium,
			MaxPlayers:     2,
			TimeControlSec: 600,
			IncrementSec:   5,
			BoardSize:      9,
			Komi:           6.5,
		}
	default:
		return MatchConfig{AIDifficulty: AIMedium, MaxPlayers: 2}
	}
}
