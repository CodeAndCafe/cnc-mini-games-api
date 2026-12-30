package minigamehandler

import (
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

// BomberRoomPlayerSummaryDTO represents one seated player in a Bomber lobby or match.
type BomberRoomPlayerSummaryDTO struct {
	ID            string              `json:"id"`
	SeatIndex     int                 `json:"seatIndex"`
	PlayerType    bomber.PlayerType   `json:"playerType"`
	PlayerID      *string             `json:"playerId"`
	DisplayName   string              `json:"displayName"`
	Username      *string             `json:"username,omitempty"`
	AvatarURL     *string             `json:"avatarUrl,omitempty"`
	AvatarSeed    *string             `json:"avatarSeed,omitempty"`
	CharacterID   bomber.CharacterID  `json:"characterId"`
	IsHost        bool                `json:"isHost"`
	IsBot         bool                `json:"isBot"`
	BotDifficulty bomber.AIDifficulty `json:"botDifficulty,omitempty"`
	Ready         bool                `json:"ready"`
	Connected     bool                `json:"connected"`
	IsBotTakeover bool                `json:"isBotTakeover,omitempty"`
}

// BomberRoomSnapshotDTO is the viewer-projected Bomber room and match snapshot.
type BomberRoomSnapshotDTO struct {
	ID             string                        `json:"id"`
	RoomCode       string                        `json:"roomCode"`
	Name           string                        `json:"name"`
	Status         string                        `json:"status"` // "waiting" | "playing" | "finished"
	Mode           bomber.GameMode               `json:"mode"`
	MapID          bomber.MapID                  `json:"mapId"`
	MaxPlayers     int                           `json:"maxPlayers"`
	IsPrivate      bool                          `json:"isPrivate"`
	HasPassword    bool                          `json:"hasPassword"`
	IsSoloAI       bool                          `json:"isSoloAi"`
	RequestedAI    int                           `json:"requestedAi"`
	AIDifficulty   bomber.AIDifficulty           `json:"aiDifficulty"`
	HostActorID    string                        `json:"hostActorId"`
	IsHost         bool                          `json:"isHost"`
	MyActorID      *string                       `json:"myActorId,omitempty"`
	Players        []BomberRoomPlayerSummaryDTO  `json:"players"`
	GameState      *bomber.ProjectedGameState    `json:"gameState"`
	LastEmote      *bomber.EmoteEvent            `json:"lastEmote,omitempty"`
	RematchRoomID  *string                       `json:"rematchRoomId,omitempty"`
	VerifiedResult *verifier.VerifiedMatchResult `json:"verifiedResult,omitempty"`
	Version        int64                         `json:"version"`
	CreatedAt      string                        `json:"createdAt"`
	UpdatedAt      string                        `json:"updatedAt"`
}

type bomberRoomsListResponse struct {
	Rooms []BomberRoomSnapshotDTO `json:"rooms"`
}

type bomberRoomEnvelopeResponse struct {
	Room BomberRoomSnapshotDTO `json:"room"`
}

type bomberStepAIResponse struct {
	Room  BomberRoomSnapshotDTO `json:"room"`
	Acted bool                  `json:"acted"`
}

type bomberLeaveRoomResponse struct {
	OK   bool                   `json:"ok"`
	Room *BomberRoomSnapshotDTO `json:"room,omitempty"`
}

type bomberRematchResponse struct {
	RematchRoomID string                `json:"rematchRoomId"`
	Room          BomberRoomSnapshotDTO `json:"room"`
}

type bomberHistoryResponse struct {
	Matches []mgmodel.BomberMatchHistoryItem `json:"matches"`
	Total   int                              `json:"total"`
}

type bomberWireActionRequest struct {
	Action    string `json:"action"`
	Type      string `json:"type,omitempty"`
	Direction string `json:"direction,omitempty"`
	Dir       string `json:"dir,omitempty"`
	EmoteID   string `json:"emoteId,omitempty"`
}

func (w bomberWireActionRequest) toEngineAction() bomber.ActionPayload {
	rawAction := strings.TrimSpace(w.Action)
	if rawAction == "" {
		rawAction = strings.TrimSpace(w.Type)
	}
	rawDir := strings.TrimSpace(w.Direction)
	if rawDir == "" {
		rawDir = strings.TrimSpace(w.Dir)
	}
	return bomber.ActionPayload{
		Action:    bomber.ActionType(strings.ToLower(rawAction)),
		Direction: bomber.Direction(strings.ToLower(rawDir)),
		EmoteID:   strings.TrimSpace(w.EmoteID),
	}
}

type createBomberRunRequest struct {
	Mode        string `json:"mode"`
	Stage       int    `json:"stage"`
	CharacterID string `json:"characterId"`
	Difficulty  string `json:"difficulty"`
}

type createBomberRunResponse struct {
	RunID       string `json:"runId"`
	Seed        int64  `json:"seed"`
	Mode        string `json:"mode"`
	Stage       int    `json:"stage"`
	CharacterID string `json:"characterId"`
	Difficulty  string `json:"difficulty"`
	StartedAt   string `json:"startedAt"`
	ExpiresAt   string `json:"expiresAt"`
}

type completeBomberRunRequest struct {
	Victory           bool     `json:"victory"`
	Won               bool     `json:"won,omitempty"`
	StageReached      int      `json:"stageReached"`
	StageCleared      int      `json:"stageCleared"`
	MonstersKilled    int      `json:"monstersKilled"`
	CratesBroken      int      `json:"cratesBroken"`
	PowerupsCollected int      `json:"powerupsCollected"`
	BossKilled        bool     `json:"bossKilled"`
	EasterEggsFound   int      `json:"easterEggsFound"`
	EasterEggIDs      []string `json:"easterEggIds,omitempty"`
	ComboMax          int      `json:"comboMax"`
	SurvivalTimeSec   int      `json:"survivalTimeSec"`
	DurationSec       int      `json:"durationSec,omitempty"`
	ClientScore       int      `json:"clientScore,omitempty"`
}

type completeBomberRunResponse struct {
	MatchID          string                          `json:"matchId"`
	Score            int                             `json:"score"`
	EloDelta         int                             `json:"eloDelta"`
	VerifiedResult   verifier.VerifiedMatchResult    `json:"verifiedResult"`
	LeaderboardEntry *mgmodel.BomberLeaderboardEntry `json:"leaderboardEntry,omitempty"`
}

func formatBomberDurationSecs(start, end time.Time) int {
	if end.Before(start) {
		return 0
	}
	return int(end.Sub(start).Seconds())
}
