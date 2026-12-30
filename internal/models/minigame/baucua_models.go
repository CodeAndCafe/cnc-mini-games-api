package minigame

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	DefaultBauCuaLeaderboardSize = 20
	MaxBauCuaLeaderboardSize     = 100
)

// BauCuaLeaderboardEntry is one ranked row returned by GET /api/minigames/baucua/leaderboard.
type BauCuaLeaderboardEntry struct {
	Rank           int      `json:"rank"`
	PlayerType     string   `json:"playerType"` // "user" | "guest"
	PlayerID       string   `json:"playerId"`
	DisplayName    string   `json:"displayName"`
	Username       *string  `json:"username"`
	AvatarURL      *string  `json:"avatarUrl"`
	AvatarSeed     *string  `json:"avatarSeed"`
	EloRating      int      `json:"eloRating"`
	PeakElo        int      `json:"peakElo"`
	GamesPlayed    int      `json:"gamesPlayed"`
	Wins           int      `json:"wins"`
	Losses         int      `json:"losses"`
	WinRate        float64  `json:"winRate"`
	CurrentStreak  int      `json:"currentStreak"`
	BestStreak     int      `json:"bestStreak"`
	BestCoins      int      `json:"bestCoins"`
	TotalProfit    int64    `json:"totalProfit"`
	TripleHits     int      `json:"tripleHits"`
	JackpotsWon    int      `json:"jackpotsWon"`
	DealerWins     int      `json:"dealerWins"`
	ClassicWins    int      `json:"classicWins"`
	FestivalWins   int      `json:"festivalWins"`
	DealerDuelWins int      `json:"dealerDuelWins"`
	RankTier       RankTier `json:"rankTier"`
	LastPlayedAt   *string  `json:"lastPlayedAt"`
}

// BauCuaLeaderboardQuery encapsulates validated filter, mode, sort, search, and pagination params.
type BauCuaLeaderboardQuery struct {
	Filter string // "all" | "member" | "guest" (accepts "registered" alias)
	Mode   string // "all" | "classic_tet" | "festival_chaos" | "dealer_duel"
	Sort   string // "elo" | "wins" | "best_coins" | "total_profit" | "triple_hits" | "jackpots_won" | "best_streak"
	Search string
	Limit  int
	Offset int
}

// Normalize clamps and validates BauCuaLeaderboardQuery fields to safe allow-listed values.
func (q BauCuaLeaderboardQuery) Normalize() BauCuaLeaderboardQuery {
	switch strings.ToLower(strings.TrimSpace(q.Filter)) {
	case "member", "members", "registered", "user", "users":
		q.Filter = "member"
	case "guest", "guests":
		q.Filter = "guest"
	default:
		q.Filter = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Mode)) {
	case "classic_tet", "classic":
		q.Mode = "classic_tet"
	case "festival_chaos", "festival", "chaos":
		q.Mode = "festival_chaos"
	case "dealer_duel", "dealer":
		q.Mode = "dealer_duel"
	default:
		q.Mode = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Sort)) {
	case "wins":
		q.Sort = "wins"
	case "best_coins", "coins":
		q.Sort = "best_coins"
	case "total_profit", "profit":
		q.Sort = "total_profit"
	case "triple_hits", "triples":
		q.Sort = "triple_hits"
	case "jackpots_won", "jackpots":
		q.Sort = "jackpots_won"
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
		q.Limit = DefaultBauCuaLeaderboardSize
	}
	if q.Limit > MaxBauCuaLeaderboardSize {
		q.Limit = MaxBauCuaLeaderboardSize
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return q
}

// CacheSignature returns a deterministic key string for Valkey caching.
func (q BauCuaLeaderboardQuery) CacheSignature() string {
	return fmt.Sprintf("%s|%s|%s|%s|%d|%d", q.Filter, q.Mode, q.Sort, strings.ToLower(q.Search), q.Limit, q.Offset)
}

// BauCuaLeaderboardPage is the cacheable shared page of Bau Cua leaderboard entries.
type BauCuaLeaderboardPage struct {
	Entries []BauCuaLeaderboardEntry `json:"entries"`
	Total   int                      `json:"total"`
	Limit   int                      `json:"limit"`
	Offset  int                      `json:"offset"`
	Filter  string                   `json:"filter"`
	Mode    string                   `json:"mode"`
	Sort    string                   `json:"sort"`
	Search  string                   `json:"search,omitempty"`
}

// BauCuaLeaderboardResponse is the full JSON envelope returned to clients.
type BauCuaLeaderboardResponse struct {
	Entries []BauCuaLeaderboardEntry `json:"entries"`
	MyEntry *BauCuaLeaderboardEntry  `json:"myEntry,omitempty"`
	Total   int                      `json:"total"`
	Limit   int                      `json:"limit"`
	Offset  int                      `json:"offset"`
	Filter  string                   `json:"filter"`
	Mode    string                   `json:"mode"`
	Sort    string                   `json:"sort"`
	Search  string                   `json:"search,omitempty"`
}

// BauCuaMatchHistoryItem represents one finished Bau Cua match from a viewer's perspective.
type BauCuaMatchHistoryItem struct {
	ID               string `json:"id"`
	MatchID          string `json:"matchId"`
	RoomCode         string `json:"roomCode"`
	Mode             string `json:"mode"`
	IsSolo           bool   `json:"isSolo"`
	RoundsPlayed     int    `json:"roundsPlayed"`
	WinnerName       string `json:"winnerName"`
	WinnerPlayerType string `json:"winnerPlayerType"`
	WinningCoins     int    `json:"winningCoins"`
	Won              bool   `json:"won"`
	DurationSec      int    `json:"durationSec"`
	SeatIndex        int    `json:"seatIndex"`
	Placement        int    `json:"placement"`
	FinalCoins       int    `json:"finalCoins"`
	StartingCoins    int    `json:"startingCoins"`
	RescuesUsed      int    `json:"rescuesUsed"`
	NetProfit        int    `json:"netProfit"`
	RoundsWon        int    `json:"roundsWon"`
	TripleHits       int    `json:"tripleHits"`
	JackpotsWon      int    `json:"jackpotsWon"`
	DealerWins       int    `json:"dealerWins"`
	BestRoundGain    int    `json:"bestRoundGain"`
	EloBefore        int    `json:"eloBefore"`
	EloAfter         int    `json:"eloAfter"`
	EloDelta         int    `json:"eloDelta"`
	FinishedAt       string `json:"finishedAt"`
}

// BauCuaPlayerStats stores pre-match ELO and games played.
type BauCuaPlayerStats struct {
	EloRating   int
	GamesPlayed int
}

// BauCuaMatchPlayerInput carries one player's authoritative Bau Cua finish stats.
type BauCuaMatchPlayerInput struct {
	SeatIndex     int
	PlayerType    string
	PlayerID      *uuid.UUID
	DisplayName   string
	Username      string
	AvatarURL     string
	AvatarSeed    string
	Placement     int
	FinalCoins    int
	StartingCoins int
	RescuesUsed   int
	NetProfit     int
	RoundsWon     int
	TripleHits    int
	JackpotsWon   int
	DealerWins    int
	BestRoundGain int
	EloBefore     int
	EloAfter      int
	EloDelta      int
	IsBot         bool
}

// BauCuaMatchRecordInput carries one completed Bau Cua match or solo record for atomic persistence.
type BauCuaMatchRecordInput struct {
	MatchID            uuid.UUID
	RoomCode           string
	Mode               string
	IsSolo             bool
	RoundsPlayed       int
	VerifiedResultJSON []byte
	WinnerPlayerType   string
	WinnerPlayerID     *uuid.UUID
	WinnerName         string
	WinningCoins       int
	DurationSec        int
	StartedAt          time.Time
	FinishedAt         time.Time
	Players            []BauCuaMatchPlayerInput
}
