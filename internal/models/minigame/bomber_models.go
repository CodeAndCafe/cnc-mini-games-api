package minigame

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	DefaultBomberLeaderboardSize = 20
	MaxBomberLeaderboardSize     = 100
)

// BomberLeaderboardEntry is one ranked row returned by GET /api/minigames/bomber/leaderboard.
type BomberLeaderboardEntry struct {
	Rank              int      `json:"rank"`
	PlayerType        string   `json:"playerType"` // "user" | "guest"
	PlayerID          string   `json:"playerId"`
	DisplayName       string   `json:"displayName"`
	Username          *string  `json:"username"`
	AvatarURL         *string  `json:"avatarUrl"`
	AvatarSeed        *string  `json:"avatarSeed"`
	EloRating         int      `json:"eloRating"`
	PeakElo           int      `json:"peakElo"`
	MatchesPlayed     int      `json:"matchesPlayed"`
	Wins              int      `json:"wins"`
	Losses            int      `json:"losses"`
	WinRate           float64  `json:"winRate"`
	CampaignBestStage int      `json:"campaignBestStage"`
	CampaignClears    int      `json:"campaignClears"`
	SurvivalBestScore int      `json:"survivalBestScore"`
	BestScore         int      `json:"bestScore"`
	TotalKills        int      `json:"totalKills"`
	BossKills         int      `json:"bossKills"`
	EasterEggsTotal   int      `json:"easterEggsTotal"`
	CurrentStreak     int      `json:"currentStreak"`
	BestStreak        int      `json:"bestStreak"`
	RankTier          RankTier `json:"rankTier"`
	LastPlayedAt      *string  `json:"lastPlayedAt"`
}

// BomberLeaderboardQuery encapsulates validated filter, mode, sort, search, and pagination params.
type BomberLeaderboardQuery struct {
	Filter string // "all" | "member" | "guest"
	Mode   string // "all" | "campaign" | "survival" | "ai_battle" | "online_pvp"
	Sort   string // "elo" | "wins" | "best_score" | "campaign_best_stage" | "survival_best_score" | "total_kills" | "boss_kills" | "easter_eggs_total" | "best_streak"
	Search string
	Limit  int
	Offset int
}

// Normalize clamps and validates BomberLeaderboardQuery fields to safe allow-listed values.
func (q BomberLeaderboardQuery) Normalize() BomberLeaderboardQuery {
	switch strings.ToLower(strings.TrimSpace(q.Filter)) {
	case "member", "members", "registered", "user", "users":
		q.Filter = "member"
	case "guest", "guests":
		q.Filter = "guest"
	default:
		q.Filter = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Mode)) {
	case "campaign":
		q.Mode = "campaign"
	case "survival":
		q.Mode = "survival"
	case "ai_battle", "ai", "battle":
		q.Mode = "ai_battle"
	case "online_pvp", "online", "pvp":
		q.Mode = "online_pvp"
	default:
		q.Mode = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Sort)) {
	case "wins":
		q.Sort = "wins"
	case "best_score", "score":
		q.Sort = "best_score"
	case "campaign_best_stage", "stage", "campaign":
		q.Sort = "campaign_best_stage"
	case "survival_best_score", "survival":
		q.Sort = "survival_best_score"
	case "total_kills", "kills":
		q.Sort = "total_kills"
	case "boss_kills", "bosses":
		q.Sort = "boss_kills"
	case "easter_eggs_total", "easter_eggs", "eggs":
		q.Sort = "easter_eggs_total"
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
		q.Limit = DefaultBomberLeaderboardSize
	}
	if q.Limit > MaxBomberLeaderboardSize {
		q.Limit = MaxBomberLeaderboardSize
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return q
}

// CacheSignature returns a deterministic key string for Valkey caching.
func (q BomberLeaderboardQuery) CacheSignature() string {
	return fmt.Sprintf("%s|%s|%s|%s|%d|%d", q.Filter, q.Mode, q.Sort, strings.ToLower(q.Search), q.Limit, q.Offset)
}

// BomberLeaderboardPage is the cacheable shared page of Bomber leaderboard entries.
type BomberLeaderboardPage struct {
	Entries []BomberLeaderboardEntry `json:"entries"`
	Total   int                      `json:"total"`
	Limit   int                      `json:"limit"`
	Offset  int                      `json:"offset"`
	Filter  string                   `json:"filter"`
	Mode    string                   `json:"mode"`
	Sort    string                   `json:"sort"`
	Search  string                   `json:"search,omitempty"`
}

// BomberLeaderboardResponse is the full JSON envelope returned to clients.
type BomberLeaderboardResponse struct {
	Entries []BomberLeaderboardEntry `json:"entries"`
	MyEntry *BomberLeaderboardEntry  `json:"myEntry,omitempty"`
	Total   int                      `json:"total"`
	Limit   int                      `json:"limit"`
	Offset  int                      `json:"offset"`
	Filter  string                   `json:"filter"`
	Mode    string                   `json:"mode"`
	Sort    string                   `json:"sort"`
	Search  string                   `json:"search,omitempty"`
}

// BomberMatchHistoryItem represents one finished Bomber match or solo run from a viewer's perspective.
type BomberMatchHistoryItem struct {
	ID                string `json:"id"`
	MatchID           string `json:"matchId"`
	RoomCode          string `json:"roomCode"`
	Mode              string `json:"mode"`
	MapID             string `json:"mapId"`
	StageReached      int    `json:"stageReached"`
	WinnerName        string `json:"winnerName"`
	WinnerPlayerType  string `json:"winnerPlayerType"`
	Won               bool   `json:"won"`
	DurationSec       int    `json:"durationSec"`
	SeatIndex         int    `json:"seatIndex"`
	CharacterID       string `json:"characterId"`
	Placement         int    `json:"placement"`
	Score             int    `json:"score"`
	Kills             int    `json:"kills"`
	MonstersKilled    int    `json:"monstersKilled"`
	CratesBroken      int    `json:"cratesBroken"`
	PowerupsCollected int    `json:"powerupsCollected"`
	StageCleared      int    `json:"stageCleared"`
	BossKilled        bool   `json:"bossKilled"`
	EasterEggsFound   int    `json:"easterEggsFound"`
	EloBefore         int    `json:"eloBefore"`
	EloAfter          int    `json:"eloAfter"`
	EloDelta          int    `json:"eloDelta"`
	FinishedAt        string `json:"finishedAt"`
}

// BomberPlayerStats stores pre-match ELO and matches played for accurate K-factor computation.
type BomberPlayerStats struct {
	EloRating     int
	MatchesPlayed int
}

// BomberMatchPlayerInput carries one player's authoritative Bomber finish stats.
type BomberMatchPlayerInput struct {
	SeatIndex         int
	PlayerType        string
	PlayerID          *uuid.UUID
	DisplayName       string
	Username          string
	AvatarURL         string
	AvatarSeed        string
	CharacterID       string
	Placement         int
	Score             int
	Kills             int
	MonstersKilled    int
	CratesBroken      int
	PowerupsCollected int
	StageCleared      int
	BossKilled        bool
	EasterEggsFound   int
	EloBefore         int
	EloAfter          int
	EloDelta          int
	IsBot             bool
}

// BomberMatchRecordInput carries one completed Bomber match or solo run for atomic persistence.
type BomberMatchRecordInput struct {
	MatchID            uuid.UUID
	RoomCode           string
	Mode               string
	MapID              string
	StageReached       int
	VerifiedResultJSON []byte
	WinnerPlayerType   string
	WinnerPlayerID     *uuid.UUID
	WinnerName         string
	DurationSec        int
	StartedAt          time.Time
	FinishedAt         time.Time
	Players            []BomberMatchPlayerInput
}
