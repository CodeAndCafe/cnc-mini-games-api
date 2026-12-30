// Package minigame provides PostgreSQL models, sanitization helpers, and parameterized queries
// for the Mini Game guest sessions, Monopoly match history, and global leaderboard.
package minigame

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
)

const (
	MaxGuestNameRunes      = 28
	MinGuestNameRunes      = 2
	DefaultLeaderboardSize = 25
	MaxLeaderboardSize     = 100
)

// GuestStats summarizes a guest profile's Monopoly leaderboard metrics.
type GuestStats struct {
	ELO         int  `json:"elo"`
	BestScore   int  `json:"bestScore"`
	GamesPlayed int  `json:"gamesPlayed"`
	Wins        int  `json:"wins"`
	Rank        *int `json:"rank"`
}

// GuestProfileDoc represents a persistent minigame_guest_profiles record.
type GuestProfileDoc struct {
	ID              uuid.UUID   `json:"id"`
	DisplayName     string      `json:"displayName"`
	AvatarSeed      string      `json:"avatarSeed"`
	ClaimedByUserID *uuid.UUID  `json:"claimedByUserId"`
	Stats           *GuestStats `json:"stats,omitempty"`
	CreatedAt       time.Time   `json:"-"`
	UpdatedAt       time.Time   `json:"-"`
}

// GuestProfileJSON is the wire JSON payload for a GuestProfile matching web/mobile contracts.
type GuestProfileJSON struct {
	ID              string      `json:"id"`
	DisplayName     string      `json:"displayName"`
	AvatarSeed      string      `json:"avatarSeed"`
	GuestToken      string      `json:"guestToken,omitempty"`
	ClaimedByUserID *string     `json:"claimedByUserId"`
	Stats           *GuestStats `json:"stats,omitempty"`
	CreatedAt       string      `json:"createdAt"`
	UpdatedAt       string      `json:"updatedAt"`
}

// ToJSON serializes GuestProfileDoc with JS-compatible ISO timestamps.
func (g *GuestProfileDoc) ToJSON(guestToken string) GuestProfileJSON {
	var claimed *string
	if g.ClaimedByUserID != nil && *g.ClaimedByUserID != uuid.Nil {
		s := g.ClaimedByUserID.String()
		claimed = &s
	}
	stats := g.Stats
	if stats == nil {
		stats = &GuestStats{ELO: 1200}
	}
	return GuestProfileJSON{
		ID:              g.ID.String(),
		DisplayName:     g.DisplayName,
		AvatarSeed:      g.AvatarSeed,
		GuestToken:      guestToken,
		ClaimedByUserID: claimed,
		Stats:           stats,
		CreatedAt:       base.FormatJSISO(g.CreatedAt),
		UpdatedAt:       base.FormatJSISO(g.UpdatedAt),
	}
}

// LeaderboardEntry is one ranked row returned by GET /api/minigames/monopoly/leaderboard.
type LeaderboardEntry struct {
	Rank                  int      `json:"rank"`
	PlayerType            string   `json:"playerType"` // "user" | "guest"
	PlayerID              string   `json:"playerId"`
	DisplayName           string   `json:"displayName"`
	Username              *string  `json:"username"`
	AvatarURL             *string  `json:"avatarUrl"`
	AvatarSeed            *string  `json:"avatarSeed"`
	ELO                   int      `json:"elo"`
	PeakElo               int      `json:"peakElo"`
	BestScore             int      `json:"bestScore"`
	TotalScore            int64    `json:"totalScore"`
	GamesPlayed           int      `json:"gamesPlayed"`
	OfficialGamesPlayed   int      `json:"officialGamesPlayed"`
	Wins                  int      `json:"wins"`
	Losses                int      `json:"losses"`
	WinRate               float64  `json:"winRate"`
	PeakNetWorth          int      `json:"peakNetWorth"`
	BankruptciesInflicted int      `json:"bankruptciesInflicted"`
	BestTurnWin           *int     `json:"bestTurnWin"`
	CurrentStreak         int      `json:"currentStreak"`
	BestStreak            int      `json:"bestStreak"`
	RankTier              RankTier `json:"rankTier"`
	LastPlayedAt          *string  `json:"lastPlayedAt"`
}

// LeaderboardQuery encapsulates validated filter, ruleMode, mode, sort, search, and pagination parameters.
type LeaderboardQuery struct {
	Filter   string // "all" | "registered" | "guest" (accepts "member" alias)
	RuleMode string // "official" | "all"
	Mode     string // "all" | "solo_ai" | "online_pvp" | "online_mixed"
	Sort     string // "elo" | "best_score" | "wins" | "peak_net_worth" | "best_streak"
	Search   string
	Limit    int
	Offset   int
}

// Normalize clamps and validates LeaderboardQuery fields to safe allow-listed values.
func (q LeaderboardQuery) Normalize() LeaderboardQuery {
	switch strings.ToLower(strings.TrimSpace(q.Filter)) {
	case "member", "members", "registered", "user", "users":
		q.Filter = "registered"
	case "guest", "guests":
		q.Filter = "guest"
	default:
		q.Filter = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.RuleMode)) {
	case "all":
		q.RuleMode = "all"
	default:
		q.RuleMode = "official"
	}
	switch strings.ToLower(strings.TrimSpace(q.Mode)) {
	case "solo_ai", "solo":
		q.Mode = "solo_ai"
	case "online_pvp", "online", "pvp":
		q.Mode = "online_pvp"
	case "online_mixed", "mixed":
		q.Mode = "online_mixed"
	default:
		q.Mode = "all"
	}
	switch strings.ToLower(strings.TrimSpace(q.Sort)) {
	case "best_score", "score":
		q.Sort = "best_score"
	case "wins":
		q.Sort = "wins"
	case "peak_net_worth", "net_worth":
		q.Sort = "peak_net_worth"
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
		q.Limit = DefaultLeaderboardSize
	}
	if q.Limit > MaxLeaderboardSize {
		q.Limit = MaxLeaderboardSize
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return q
}

// CacheSignature returns a deterministic key string for Valkey caching.
func (q LeaderboardQuery) CacheSignature() string {
	return fmt.Sprintf("%s|%s|%s|%s|%s|%d|%d", q.Filter, q.RuleMode, q.Mode, q.Sort, strings.ToLower(q.Search), q.Limit, q.Offset)
}

// LeaderboardPage is the cacheable shared page of leaderboard entries.
type LeaderboardPage struct {
	Entries  []LeaderboardEntry `json:"entries"`
	Total    int                `json:"total"`
	Limit    int                `json:"limit"`
	Offset   int                `json:"offset"`
	Filter   string             `json:"filter"`
	RuleMode string             `json:"ruleMode"`
	Mode     string             `json:"mode"`
	Sort     string             `json:"sort"`
	Search   string             `json:"search,omitempty"`
}

// LeaderboardResponse is the full JSON envelope returned to clients (with per-viewer myEntry).
type LeaderboardResponse struct {
	Entries  []LeaderboardEntry `json:"entries"`
	Total    int                `json:"total"`
	Limit    int                `json:"limit"`
	Offset   int                `json:"offset"`
	Filter   string             `json:"filter"`
	RuleMode string             `json:"ruleMode"`
	Mode     string             `json:"mode"`
	Sort     string             `json:"sort"`
	Search   string             `json:"search,omitempty"`
	MyEntry  *LeaderboardEntry  `json:"myEntry"`
}

// MatchHistoryItem represents one finished Monopoly match from a viewer's perspective.
type MatchHistoryItem struct {
	MatchID          string  `json:"matchId"`
	RoomCode         string  `json:"roomCode"`
	Mode             string  `json:"mode"`
	RuleMode         string  `json:"ruleMode"`
	BotDifficulty    *string `json:"botDifficulty"`
	WinnerName       string  `json:"winnerName"`
	WinnerPlayerType string  `json:"winnerPlayerType"`
	TotalTurns       int     `json:"totalTurns"`
	DurationSeconds  int     `json:"durationSeconds"`
	MyPlacement      int     `json:"myPlacement"`
	MyScore          int     `json:"myScore"`
	MyNetWorth       int     `json:"myNetWorth"`
	MyEloDelta       int     `json:"myEloDelta"`
	MyTokenID        string  `json:"myTokenId"`
	FinishedAt       string  `json:"finishedAt"`
}

// PlayerKey uniquely identifies a registered user or guest in minigame_monopoly_leaderboard.
type PlayerKey struct {
	PlayerType string
	PlayerID   uuid.UUID
}

// MatchPlayerInput carries one player's authoritative finish stats for DB persistence.
type MatchPlayerInput struct {
	PlayerType            string
	PlayerID              *uuid.UUID
	DisplayName           string
	Username              string
	AvatarURL             string
	AvatarSeed            string
	TokenID               string
	Placement             int
	NetWorth              int
	FinalCash             int
	PropertiesOwned       int
	MonopoliesCount       int
	BankruptciesInflicted int
	Score                 int
	EloDelta              int
}

// MatchRecordInput carries one completed Monopoly match for atomic persistence.
type MatchRecordInput struct {
	MatchID            uuid.UUID
	RoomCode           string
	Mode               string
	RuleMode           string
	BotDifficulty      string
	RulesJSON          []byte
	VerifiedResultJSON []byte
	WinnerPlayerType   string
	WinnerPlayerID     *uuid.UUID
	WinnerName         string
	TotalTurns         int
	DurationSeconds    int
	CreatedAt          time.Time
	FinishedAt         time.Time
	Players            []MatchPlayerInput
}

// SanitizeGuestDisplayName strips control characters, collapses whitespace, and enforces length bounds.
func SanitizeGuestDisplayName(raw string) string {
	var b strings.Builder
	prevSpace := false
	for _, r := range strings.TrimSpace(raw) {
		if unicode.IsControl(r) || r == '<' || r == '>' {
			continue
		}
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())
	runes := []rune(cleaned)
	if len(runes) > MaxGuestNameRunes {
		cleaned = strings.TrimSpace(string(runes[:MaxGuestNameRunes]))
	}
	return cleaned
}

// GenerateDefaultGuestName generates a friendly Vietnamese fallback guest name.
func GenerateDefaultGuestName(seed string) string {
	suffix := strings.ToUpper(seed)
	if len(suffix) > 4 {
		suffix = suffix[:4]
	}
	if suffix == "" {
		suffix = "VN88"
	}
	return fmt.Sprintf("Khách Tỷ Phú #%s", suffix)
}

// GenerateAvatarSeed creates a short random hex seed for deterministic guest avatars.
func GenerateAvatarSeed() string {
	var buf [6]byte
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

func computeWinRate(wins, games int) float64 {
	if games <= 0 {
		return 0
	}
	return math.Round((float64(wins)/float64(games))*1000) / 10
}
