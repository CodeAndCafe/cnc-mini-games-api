package minigame

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	DefaultGunnyLeaderboardSize = 20
	MaxGunnyLeaderboardSize     = 100
)

// GunnyLeaderboardEntry is one ranked row returned by GET /api/minigames/gunny/leaderboard.
type GunnyLeaderboardEntry struct {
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
	BossClears     int      `json:"bossClears"`
	TotalKills     int      `json:"totalKills"`
	PvPWins        int      `json:"pvpWins"`
	BossRushClears int      `json:"bossRushClears"`
	TotalDamage    int64    `json:"totalDamage"`
	PitKOs         int      `json:"pitKos"`
	BestHit        int      `json:"bestHit"`
	BestScore      int      `json:"bestScore"`
	CurrentStreak  int      `json:"currentStreak"`
	BestStreak     int      `json:"bestStreak"`
	RankTier       RankTier `json:"rankTier"`
	LastPlayedAt   *string  `json:"lastPlayedAt"`
}

// GunnyLeaderboardQuery encapsulates validated filter, mode, sort, search, and pagination parameters.
type GunnyLeaderboardQuery struct {
	Filter string // "all" | "member" | "guest"
	Mode   string // "all" | "solo_pvp" | "online_pvp" | "boss_raid" | "boss_rush" | "nightmare" | "chaos_mutator" | "timed_raid" | "pvp_2v2" | "pvp_4p_ffa"
	Sort   string // "elo" | "wins" | "boss_clears" | "pit_kos" | "best_score" | "total_kills" | "best_streak"
	Search string
	Limit  int
	Offset int
}

// Normalize clamps and validates GunnyLeaderboardQuery fields to safe allow-listed values.
func (q GunnyLeaderboardQuery) Normalize() GunnyLeaderboardQuery {
	switch strings.ToLower(strings.TrimSpace(q.Filter)) {
	case "member", "members", "registered", "user", "users":
		q.Filter = "member"
	case "guest", "guests":
		q.Filter = "guest"
	default:
		q.Filter = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Mode)) {
	case "solo_pvp", "solo":
		q.Mode = "solo_pvp"
	case "online_pvp", "online", "pvp":
		q.Mode = "online_pvp"
	case "boss_raid", "boss", "pve", "campaign":
		q.Mode = "boss_raid"
	case "boss_rush":
		q.Mode = "boss_rush"
	case "nightmare":
		q.Mode = "nightmare"
	case "chaos_mutator", "chaos":
		q.Mode = "chaos_mutator"
	case "timed_raid", "timed":
		q.Mode = "timed_raid"
	case "pvp_2v2", "2v2", "teams":
		q.Mode = "pvp_2v2"
	case "pvp_4p_ffa", "4p_ffa", "ffa":
		q.Mode = "pvp_4p_ffa"
	default:
		q.Mode = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Sort)) {
	case "wins":
		q.Sort = "wins"
	case "boss_clears", "boss":
		q.Sort = "boss_clears"
	case "pit_kos", "pit_ko", "bury":
		q.Sort = "pit_kos"
	case "best_score", "score":
		q.Sort = "best_score"
	case "total_kills", "kills":
		q.Sort = "total_kills"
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
		q.Limit = DefaultGunnyLeaderboardSize
	}
	if q.Limit > MaxGunnyLeaderboardSize {
		q.Limit = MaxGunnyLeaderboardSize
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return q
}

// CacheSignature returns a deterministic key string for Valkey caching.
func (q GunnyLeaderboardQuery) CacheSignature() string {
	return fmt.Sprintf("%s|%s|%s|%s|%d|%d", q.Filter, q.Mode, q.Sort, strings.ToLower(q.Search), q.Limit, q.Offset)
}

// GunnyLeaderboardPage is the cacheable shared page of Gunny leaderboard entries.
type GunnyLeaderboardPage struct {
	Entries []GunnyLeaderboardEntry `json:"entries"`
	Total   int                     `json:"total"`
	Limit   int                     `json:"limit"`
	Offset  int                     `json:"offset"`
	Filter  string                  `json:"filter"`
	Mode    string                  `json:"mode"`
	Sort    string                  `json:"sort"`
	Search  string                  `json:"search,omitempty"`
}

// GunnyLeaderboardResponse is the full JSON envelope returned to clients.
type GunnyLeaderboardResponse struct {
	Entries []GunnyLeaderboardEntry `json:"entries"`
	MyEntry *GunnyLeaderboardEntry  `json:"myEntry,omitempty"`
	Total   int                     `json:"total"`
	Limit   int                     `json:"limit"`
	Offset  int                     `json:"offset"`
	Filter  string                  `json:"filter"`
	Mode    string                  `json:"mode"`
	Sort    string                  `json:"sort"`
	Search  string                  `json:"search,omitempty"`
}

// GunnyMatchHistoryItem represents one finished Gunny match from a viewer's perspective.
type GunnyMatchHistoryItem struct {
	ID               string  `json:"id"`
	MatchID          string  `json:"matchId"`
	RoomCode         string  `json:"roomCode"`
	Mode             string  `json:"mode"`
	PvEMode          *string `json:"pveMode,omitempty"`
	PvPFormat        *string `json:"pvpFormat,omitempty"`
	MapID            string  `json:"mapId"`
	BossID           *string `json:"bossId"`
	BotDifficulty    *string `json:"botDifficulty"`
	WinnerName       string  `json:"winnerName"`
	WinnerPlayerType string  `json:"winnerPlayerType"`
	Won              bool    `json:"won"`
	TotalTurns       int     `json:"totalTurns"`
	DurationSeconds  int     `json:"durationSeconds"`
	Team             int     `json:"team"`
	WeaponID         string  `json:"weaponId"`
	AvatarID         string  `json:"avatarId"`
	Placement        int     `json:"placement"`
	DamageDealt      int     `json:"damageDealt"`
	Kills            int     `json:"kills"`
	PitKOs           int     `json:"pitKos"`
	BossKilled       bool    `json:"bossKilled"`
	Score            int     `json:"score"`
	EloDelta         int     `json:"eloDelta"`
	FinishedAt       string  `json:"finishedAt"`
}

// GunnyMatchPlayerInput carries one player's authoritative Gunny finish stats for DB persistence.
type GunnyMatchPlayerInput struct {
	PlayerType  string
	PlayerID    *uuid.UUID
	DisplayName string
	Username    string
	AvatarURL   string
	AvatarSeed  string
	Team        int
	WeaponID    string
	AvatarID    string
	Placement   int
	DamageDealt int
	Kills       int
	PitKOs      int
	BestHit     int
	BossKilled  bool
	Score       int
	EloDelta    int
	IsBot       bool
}

// GunnyMatchRecordInput carries one completed Gunny match for atomic persistence.
type GunnyMatchRecordInput struct {
	MatchID            uuid.UUID
	RoomCode           string
	Mode               string
	PvEMode            string
	PvPFormat          string
	MapID              string
	BossID             string
	BotDifficulty      string
	VerifiedResultJSON []byte
	WinnerPlayerType   string
	WinnerPlayerID     *uuid.UUID
	WinnerName         string
	TotalTurns         int
	DurationSeconds    int
	CreatedAt          time.Time
	FinishedAt         time.Time
	Players            []GunnyMatchPlayerInput
}
