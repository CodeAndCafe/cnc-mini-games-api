package minigame

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	DefaultLudoLeaderboardSize = 20
	MaxLudoLeaderboardSize     = 100
)

// LudoLeaderboardEntry is one ranked row returned by GET /api/minigames/ludo/leaderboard.
type LudoLeaderboardEntry struct {
	Rank                int      `json:"rank"`
	PlayerType          string   `json:"playerType"` // "user" | "guest"
	PlayerID            string   `json:"playerId"`
	DisplayName         string   `json:"displayName"`
	Username            *string  `json:"username"`
	AvatarURL           *string  `json:"avatarUrl"`
	AvatarSeed          *string  `json:"avatarSeed"`
	EloRating           int      `json:"eloRating"`
	PeakElo             int      `json:"peakElo"`
	MatchesPlayed       int      `json:"matchesPlayed"`
	Wins                int      `json:"wins"`
	Losses              int      `json:"losses"`
	WinRate             float64  `json:"winRate"`
	TotalCaptures       int      `json:"totalCaptures"`
	TotalHorsesFinished int      `json:"totalHorsesFinished"`
	ClassicVNWins       int      `json:"classicVnWins"`
	TurboArcadeWins     int      `json:"turboArcadeWins"`
	BestScore           int      `json:"bestScore"`
	CurrentStreak       int      `json:"currentStreak"`
	BestStreak          int      `json:"bestStreak"`
	RankTier            RankTier `json:"rankTier"`
	LastPlayedAt        *string  `json:"lastPlayedAt"`
}

// LudoLeaderboardQuery encapsulates validated filter, mode, sort, search, and pagination params.
type LudoLeaderboardQuery struct {
	Filter string // "all" | "member" | "guest"
	Mode   string // "all" | "classic_vn" | "turbo_arcade"
	Sort   string // "elo" | "wins" | "total_captures" | "total_horses_finished" | "best_score" | "best_streak"
	Search string
	Limit  int
	Offset int
}

// Normalize clamps and validates LudoLeaderboardQuery fields to safe allow-listed values.
func (q LudoLeaderboardQuery) Normalize() LudoLeaderboardQuery {
	switch strings.ToLower(strings.TrimSpace(q.Filter)) {
	case "member", "members", "registered", "user", "users":
		q.Filter = "member"
	case "guest", "guests":
		q.Filter = "guest"
	default:
		q.Filter = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Mode)) {
	case "classic_vn", "classic":
		q.Mode = "classic_vn"
	case "turbo_arcade", "turbo":
		q.Mode = "turbo_arcade"
	default:
		q.Mode = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Sort)) {
	case "wins":
		q.Sort = "wins"
	case "total_captures", "captures":
		q.Sort = "total_captures"
	case "total_horses_finished", "horses", "crowns":
		q.Sort = "total_horses_finished"
	case "best_score", "score":
		q.Sort = "best_score"
	case "best_streak", "streak":
		q.Sort = "best_streak"
	default:
		q.Sort = "elo"
	}
	q.Search = strings.TrimSpace(q.Search)
	if len([]rune(q.Search)) > 48 {
		q.Search = string([]rune(q.Search)[:48])
	}
	if q.Limit <= 0 {
		q.Limit = DefaultLudoLeaderboardSize
	}
	if q.Limit > MaxLudoLeaderboardSize {
		q.Limit = MaxLudoLeaderboardSize
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return q
}

// CacheSignature returns a deterministic key string for Valkey caching.
func (q LudoLeaderboardQuery) CacheSignature() string {
	return fmt.Sprintf("%s|%s|%s|%s|%d|%d", q.Filter, q.Mode, q.Sort, strings.ToLower(q.Search), q.Limit, q.Offset)
}

// LudoLeaderboardPage is the cacheable shared page of Ludo leaderboard entries.
type LudoLeaderboardPage struct {
	Entries []LudoLeaderboardEntry `json:"entries"`
	Total   int                    `json:"total"`
	Limit   int                    `json:"limit"`
	Offset  int                    `json:"offset"`
	Filter  string                 `json:"filter"`
	Mode    string                 `json:"mode"`
	Sort    string                 `json:"sort"`
	Search  string                 `json:"search,omitempty"`
}

// LudoLeaderboardResponse is the full JSON envelope returned to clients.
type LudoLeaderboardResponse struct {
	Entries []LudoLeaderboardEntry `json:"entries"`
	MyEntry *LudoLeaderboardEntry  `json:"myEntry,omitempty"`
	Total   int                    `json:"total"`
	Limit   int                    `json:"limit"`
	Offset  int                    `json:"offset"`
	Filter  string                 `json:"filter"`
	Mode    string                 `json:"mode"`
	Sort    string                 `json:"sort"`
	Search  string                 `json:"search,omitempty"`
}

// LudoMatchHistoryItem represents one finished Ludo match from a viewer's perspective.
type LudoMatchHistoryItem struct {
	ID               string `json:"id"`
	MatchID          string `json:"matchId"`
	RoomCode         string `json:"roomCode"`
	Mode             string `json:"mode"`
	BoardTheme       string `json:"boardTheme"`
	WinnerName       string `json:"winnerName"`
	WinnerPlayerType string `json:"winnerPlayerType"`
	Won              bool   `json:"won"`
	TotalTurns       int    `json:"totalTurns"`
	TotalCaptures    int    `json:"totalCaptures"`
	DurationSec      int    `json:"durationSec"`
	SeatIndex        int    `json:"seatIndex"`
	SeatColor        string `json:"seatColor"`
	Placement        int    `json:"placement"`
	HorsesFinished   int    `json:"horsesFinished"`
	Captures         int    `json:"captures"`
	TimesCaptured    int    `json:"timesCaptured"`
	DoubleRolls      int    `json:"doubleRolls"`
	Score            int    `json:"score"`
	EloBefore        int    `json:"eloBefore"`
	EloAfter         int    `json:"eloAfter"`
	EloDelta         int    `json:"eloDelta"`
	FinishedAt       string `json:"finishedAt"`
}

// LudoPlayerStats stores pre-match ELO and matches played for accurate K-factor computation.
type LudoPlayerStats struct {
	EloRating     int
	MatchesPlayed int
}

// LudoMatchPlayerInput carries one player's authoritative Ludo finish stats.
type LudoMatchPlayerInput struct {
	SeatIndex      int
	PlayerType     string
	PlayerID       *uuid.UUID
	DisplayName    string
	Username       string
	AvatarURL      string
	AvatarSeed     string
	SeatColor      string
	Placement      int
	HorsesFinished int
	Captures       int
	TimesCaptured  int
	DoubleRolls    int
	Score          int
	EloBefore      int
	EloAfter       int
	EloDelta       int
	IsBot          bool
}

// LudoMatchRecordInput carries one completed Ludo match for atomic persistence.
type LudoMatchRecordInput struct {
	MatchID            uuid.UUID
	RoomCode           string
	Mode               string
	BoardTheme         string
	VerifiedResultJSON []byte
	WinnerPlayerType   string
	WinnerPlayerID     *uuid.UUID
	WinnerName         string
	TotalTurns         int
	TotalCaptures      int
	DurationSec        int
	StartedAt          time.Time
	FinishedAt         time.Time
	Players            []LudoMatchPlayerInput
}
