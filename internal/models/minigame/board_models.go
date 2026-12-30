package minigame

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	DefaultBoardLeaderboardSize = 20
	MaxBoardLeaderboardSize     = 100
	BoardInitialELO             = 1200
	BoardMinELO                 = 100
)

// BoardLeaderboardEntry is one ranked player row returned by GET /api/minigames/{game}/leaderboard.
type BoardLeaderboardEntry struct {
	Rank          int      `json:"rank"`
	Game          string   `json:"game"`
	PlayerType    string   `json:"playerType"` // "user" | "guest"
	PlayerID      string   `json:"playerId"`
	DisplayName   string   `json:"displayName"`
	Username      *string  `json:"username"`
	AvatarURL     *string  `json:"avatarUrl"`
	AvatarSeed    *string  `json:"avatarSeed"`
	EloRating     int      `json:"eloRating"`
	PeakElo       int      `json:"peakElo"`
	GamesPlayed   int      `json:"gamesPlayed"`
	Wins          int      `json:"wins"`
	Losses        int      `json:"losses"`
	Draws         int      `json:"draws"`
	WinRate       float64  `json:"winRate"`
	CurrentStreak int      `json:"currentStreak"`
	BestStreak    int      `json:"bestStreak"`
	BestScore     int      `json:"bestScore"`
	RankTier      RankTier `json:"rankTier"`
	LastPlayedAt  *string  `json:"lastPlayedAt"`
}

// BoardLeaderboardQuery encapsulates validated filter, mode, sort, search, and pagination params.
type BoardLeaderboardQuery struct {
	Game   string // "chess" | "xiangqi" | "domino" | "go"
	Filter string // "all" | "member" | "guest"
	Mode   string // "all" or game-specific mode
	Sort   string // "elo" | "wins" | "games_played" | "best_score" | "best_streak"
	Search string
	Limit  int
	Offset int
}

// Normalize clamps and validates BoardLeaderboardQuery fields to safe allow-listed values.
func (q BoardLeaderboardQuery) Normalize() BoardLeaderboardQuery {
	q.Game = strings.ToLower(strings.TrimSpace(q.Game))
	switch strings.ToLower(strings.TrimSpace(q.Filter)) {
	case "member", "members", "registered", "user", "users":
		q.Filter = "member"
	case "guest", "guests":
		q.Filter = "guest"
	default:
		q.Filter = "all"
	}
	q.Mode = strings.ToLower(strings.TrimSpace(q.Mode))
	if q.Mode == "" {
		q.Mode = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Sort)) {
	case "wins":
		q.Sort = "wins"
	case "games", "games_played", "matches":
		q.Sort = "games_played"
	case "best_score", "score":
		q.Sort = "best_score"
	case "best_streak", "streak":
		q.Sort = "best_streak"
	default:
		q.Sort = "elo"
	}
	q.Search = strings.TrimSpace(q.Search)
	if runes := []rune(q.Search); len(runes) > MaxArcadeSearchRunes {
		q.Search = string(runes[:MaxArcadeSearchRunes])
	}
	if q.Limit <= 0 {
		q.Limit = DefaultBoardLeaderboardSize
	}
	if q.Limit > MaxBoardLeaderboardSize {
		q.Limit = MaxBoardLeaderboardSize
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return q
}

// CacheSignature returns a deterministic Valkey cache signature for q.
func (q BoardLeaderboardQuery) CacheSignature() string {
	return fmt.Sprintf("%s|%s|%s|%s|%s|%d|%d", q.Game, q.Filter, q.Mode, q.Sort, strings.ToLower(q.Search), q.Limit, q.Offset)
}

// BoardLeaderboardPage is the cacheable leaderboard page for one board game.
type BoardLeaderboardPage struct {
	Game    string                  `json:"game"`
	Entries []BoardLeaderboardEntry `json:"entries"`
	Total   int                     `json:"total"`
	Filter  string                  `json:"filter"`
	Mode    string                  `json:"mode"`
	Sort    string                  `json:"sort"`
	Search  string                  `json:"search"`
	Limit   int                     `json:"limit"`
	Offset  int                     `json:"offset"`
}

// BoardLeaderboardResponse is returned by GET /api/minigames/{game}/leaderboard.
type BoardLeaderboardResponse struct {
	Game    string                  `json:"game"`
	Entries []BoardLeaderboardEntry `json:"entries"`
	MyEntry *BoardLeaderboardEntry  `json:"myEntry"`
	Total   int                     `json:"total"`
	Filter  string                  `json:"filter"`
	Mode    string                  `json:"mode"`
	Sort    string                  `json:"sort"`
	Search  string                  `json:"search"`
	Limit   int                     `json:"limit"`
	Offset  int                     `json:"offset"`
}

// BoardMatchHistoryItem is one row returned by GET /api/minigames/{game}/history.
type BoardMatchHistoryItem struct {
	MatchID         string `json:"matchId"`
	Game            string `json:"game"`
	RoomCode        string `json:"roomCode"`
	Mode            string `json:"mode"`
	BoardTheme      string `json:"boardTheme"`
	AIDifficulty    string `json:"aiDifficulty"`
	WinnerName      string `json:"winnerName"`
	Reason          string `json:"reason"`
	SummaryText     string `json:"summaryText"`
	DurationSeconds int    `json:"durationSeconds"`
	MyPlacement     int    `json:"myPlacement"`
	MyScore         int    `json:"myScore"`
	MyEloDelta      int    `json:"myEloDelta"`
	Won             bool   `json:"won"`
	Draw            bool   `json:"draw"`
	FinishedAt      string `json:"finishedAt"`
}

// BoardMatchPlayerInput holds one participant's persisted result for a completed board match.
type BoardMatchPlayerInput struct {
	SeatIndex   int
	PlayerType  string // "user" | "guest" | "bot"
	PlayerID    *uuid.UUID
	DisplayName string
	Username    string
	AvatarURL   string
	AvatarSeed  string
	SeatSide    string
	Placement   int
	Score       int
	EloBefore   int
	EloAfter    int
	EloDelta    int
	Won         bool
	Draw        bool
}

// BoardMatchRecordInput holds the completed match payload persisted to PostgreSQL or memory.
type BoardMatchRecordInput struct {
	MatchID          uuid.UUID
	Game             string // "chess" | "xiangqi" | "domino" | "go"
	RoomCode         string
	Mode             string
	BoardTheme       string
	AIDifficulty     string
	WinnerPlayerType string
	WinnerPlayerID   *uuid.UUID
	WinnerName       string
	Reason           string
	SummaryText      string
	DurationSeconds  int
	OutcomeJSON      []byte
	CreatedAt        time.Time
	FinishedAt       time.Time
	Players          []BoardMatchPlayerInput
}

// BoardPlayerStats captures current ELO & match count for ELO calculations.
type BoardPlayerStats struct {
	EloRating   int
	GamesPlayed int
}
