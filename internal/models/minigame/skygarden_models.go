package minigame

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	DefaultSkyGardenLeaderboardSize = 20
	MaxSkyGardenLeaderboardSize     = 100
)

// SkyGardenStoredGarden holds one player's persisted JSONB Zen Garden record.
type SkyGardenStoredGarden struct {
	PlayerType      string
	PlayerID        uuid.UUID
	DisplayName     string
	AvatarSeed      string
	Level           int
	UnlockedTiers   int
	ProsperityScore int
	StateJSON       []byte
	UpdatedAt       time.Time
}

// SkyGardenLeaderboardEntry is one ranked row returned by GET /api/minigames/skygarden/leaderboard.
type SkyGardenLeaderboardEntry struct {
	Rank             int      `json:"rank"`
	PlayerType       string   `json:"playerType"` // "user" | "guest"
	PlayerID         string   `json:"playerId"`
	DisplayName      string   `json:"displayName"`
	Username         *string  `json:"username"`
	AvatarURL        *string  `json:"avatarUrl"`
	AvatarSeed       *string  `json:"avatarSeed"`
	EloRating        int      `json:"eloRating"`
	PeakElo          int      `json:"peakElo"`
	GamesPlayed      int      `json:"gamesPlayed"`
	Wins             int      `json:"wins"`
	Losses           int      `json:"losses"`
	WinRate          float64  `json:"winRate"`
	CurrentStreak    int      `json:"currentStreak"`
	BestStreak       int      `json:"bestStreak"`
	BestProsperity   int      `json:"bestProsperity"`
	TotalHarvests    int64    `json:"totalHarvests"`
	RareHarvests     int      `json:"rareHarvests"`
	HybridsBred      int      `json:"hybridsBred"`
	ProductsCrafted  int      `json:"productsCrafted"`
	AirshipsLaunched int      `json:"airshipsLaunched"`
	PeakPotLevel     int      `json:"peakPotLevel"`
	ZenSessions      int      `json:"zenSessions"`
	FestivalWins     int      `json:"festivalWins"`
	CoopClears       int      `json:"coopClears"`
	RankTier         RankTier `json:"rankTier"`
	LastPlayedAt     *string  `json:"lastPlayedAt"`
}

// SkyGardenLeaderboardQuery encapsulates validated filter, mode, sort, search, and pagination params.
type SkyGardenLeaderboardQuery struct {
	Filter string // "all" | "member" | "guest" (accepts "registered" alias)
	Mode   string // "all" | "zen_garden" | "harvest_festival" | "coop_beanstalk"
	Sort   string // "elo" | "wins" | "best_prosperity" | "total_harvests" | "airships_launched" | "hybrids_bred" | "best_streak"
	Search string
	Limit  int
	Offset int
}

// Normalize clamps and validates SkyGardenLeaderboardQuery fields to safe allow-listed values.
func (q SkyGardenLeaderboardQuery) Normalize() SkyGardenLeaderboardQuery {
	switch strings.ToLower(strings.TrimSpace(q.Filter)) {
	case "member", "members", "registered", "user", "users":
		q.Filter = "member"
	case "guest", "guests":
		q.Filter = "guest"
	default:
		q.Filter = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Mode)) {
	case "zen_garden", "zen":
		q.Mode = "zen_garden"
	case "harvest_festival", "festival":
		q.Mode = "harvest_festival"
	case "coop_beanstalk", "coop":
		q.Mode = "coop_beanstalk"
	default:
		q.Mode = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Sort)) {
	case "wins":
		q.Sort = "wins"
	case "best_prosperity", "prosperity", "score":
		q.Sort = "best_prosperity"
	case "total_harvests", "harvests":
		q.Sort = "total_harvests"
	case "airships_launched", "airships":
		q.Sort = "airships_launched"
	case "hybrids_bred", "hybrids":
		q.Sort = "hybrids_bred"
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
		q.Limit = DefaultSkyGardenLeaderboardSize
	}
	if q.Limit > MaxSkyGardenLeaderboardSize {
		q.Limit = MaxSkyGardenLeaderboardSize
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return q
}

// CacheSignature returns a deterministic key string for Valkey caching.
func (q SkyGardenLeaderboardQuery) CacheSignature() string {
	return fmt.Sprintf("%s|%s|%s|%s|%d|%d", q.Filter, q.Mode, q.Sort, strings.ToLower(q.Search), q.Limit, q.Offset)
}

// SkyGardenLeaderboardPage is the cacheable shared page of Sky Garden leaderboard entries.
type SkyGardenLeaderboardPage struct {
	Entries []SkyGardenLeaderboardEntry `json:"entries"`
	Total   int                         `json:"total"`
	Limit   int                         `json:"limit"`
	Offset  int                         `json:"offset"`
	Filter  string                      `json:"filter"`
	Mode    string                      `json:"mode"`
	Sort    string                      `json:"sort"`
	Search  string                      `json:"search,omitempty"`
}

// SkyGardenLeaderboardResponse is the full JSON envelope returned to clients.
type SkyGardenLeaderboardResponse struct {
	Entries []SkyGardenLeaderboardEntry `json:"entries"`
	MyEntry *SkyGardenLeaderboardEntry  `json:"myEntry,omitempty"`
	Total   int                         `json:"total"`
	Limit   int                         `json:"limit"`
	Offset  int                         `json:"offset"`
	Filter  string                      `json:"filter"`
	Mode    string                      `json:"mode"`
	Sort    string                      `json:"sort"`
	Search  string                      `json:"search,omitempty"`
}

// SkyGardenMatchHistoryItem represents one finished Sky Garden match or solo session.
type SkyGardenMatchHistoryItem struct {
	ID               string `json:"id"`
	MatchID          string `json:"matchId"`
	RoomCode         string `json:"roomCode"`
	Mode             string `json:"mode"`
	IsSolo           bool   `json:"isSolo"`
	WinnerName       string `json:"winnerName"`
	WinnerPlayerType string `json:"winnerPlayerType"`
	WinningScore     int    `json:"winningScore"`
	Won              bool   `json:"won"`
	DurationSec      int    `json:"durationSec"`
	SeatIndex        int    `json:"seatIndex"`
	Placement        int    `json:"placement"`
	ProsperityScore  int    `json:"prosperityScore"`
	FinalGold        int    `json:"finalGold"`
	GardenLevel      int    `json:"gardenLevel"`
	TotalHarvests    int    `json:"totalHarvests"`
	RareHarvests     int    `json:"rareHarvests"`
	HybridsBred      int    `json:"hybridsBred"`
	ProductsCrafted  int    `json:"productsCrafted"`
	AirshipsLaunched int    `json:"airshipsLaunched"`
	PeakPotLevel     int    `json:"peakPotLevel"`
	EloBefore        int    `json:"eloBefore"`
	EloAfter         int    `json:"eloAfter"`
	EloDelta         int    `json:"eloDelta"`
	FinishedAt       string `json:"finishedAt"`
}

// SkyGardenPlayerStats stores pre-match ELO and games played.
type SkyGardenPlayerStats struct {
	EloRating   int
	GamesPlayed int
}

// SkyGardenMatchPlayerInput carries one player's authoritative Sky Garden finish stats.
type SkyGardenMatchPlayerInput struct {
	SeatIndex        int
	PlayerType       string
	PlayerID         *uuid.UUID
	DisplayName      string
	Username         string
	AvatarURL        string
	AvatarSeed       string
	Placement        int
	ProsperityScore  int
	FinalGold        int
	GardenLevel      int
	TotalHarvests    int
	RareHarvests     int
	HybridsBred      int
	ProductsCrafted  int
	AirshipsLaunched int
	PeakPotLevel     int
	EloBefore        int
	EloAfter         int
	EloDelta         int
	IsBot            bool
}

// SkyGardenMatchRecordInput carries one completed Sky Garden match or solo record for persistence.
type SkyGardenMatchRecordInput struct {
	MatchID            uuid.UUID
	RoomCode           string
	Mode               string
	IsSolo             bool
	VerifiedResultJSON []byte
	WinnerPlayerType   string
	WinnerPlayerID     *uuid.UUID
	WinnerName         string
	WinningScore       int
	DurationSec        int
	StartedAt          time.Time
	FinishedAt         time.Time
	Players            []SkyGardenMatchPlayerInput
}
