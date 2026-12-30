package minigamehandler

import (
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

// LudoRoomPlayerSummaryDTO represents one seated player in a Co Ca Ngua lobby or match.
type LudoRoomPlayerSummaryDTO struct {
	ID            string            `json:"id"`
	SeatIndex     int               `json:"seatIndex"`
	PlayerType    ludo.PlayerType   `json:"playerType"`
	PlayerID      *string           `json:"playerId"`
	DisplayName   string            `json:"displayName"`
	Username      *string           `json:"username,omitempty"`
	AvatarURL     *string           `json:"avatarUrl,omitempty"`
	AvatarSeed    *string           `json:"avatarSeed,omitempty"`
	SeatColor     ludo.SeatColor    `json:"seatColor"`
	IsHost        bool              `json:"isHost"`
	IsBot         bool              `json:"isBot"`
	BotDifficulty ludo.AIDifficulty `json:"botDifficulty,omitempty"`
	Ready         bool              `json:"ready"`
	Connected     bool              `json:"connected"`
	IsBotTakeover bool              `json:"isBotTakeover,omitempty"`
}

// LudoRoomSnapshotDTO is the viewer-projected Co Ca Ngua room and match snapshot.
type LudoRoomSnapshotDTO struct {
	ID             string                        `json:"id"`
	RoomCode       string                        `json:"roomCode"`
	Name           string                        `json:"name"`
	Status         string                        `json:"status"` // "waiting" | "playing" | "finished"
	Mode           ludo.Mode                     `json:"mode"`
	BoardTheme     ludo.BoardTheme               `json:"boardTheme"`
	MaxPlayers     int                           `json:"maxPlayers"`
	IsPrivate      bool                          `json:"isPrivate"`
	HasPassword    bool                          `json:"hasPassword"`
	IsSoloAI       bool                          `json:"isSoloAi"`
	RequestedAI    int                           `json:"requestedAi"`
	AIDifficulty   ludo.AIDifficulty             `json:"aiDifficulty"`
	HostActorID    string                        `json:"hostActorId"`
	IsHost         bool                          `json:"isHost"`
	MyActorID      *string                       `json:"myActorId,omitempty"`
	Players        []LudoRoomPlayerSummaryDTO    `json:"players"`
	GameState      *ludo.ProjectedGameState      `json:"gameState"`
	LastEmote      *ludo.EmoteEvent              `json:"lastEmote,omitempty"`
	RematchRoomID  *string                       `json:"rematchRoomId,omitempty"`
	VerifiedResult *verifier.VerifiedMatchResult `json:"verifiedResult,omitempty"`
	Version        int64                         `json:"version"`
	CreatedAt      string                        `json:"createdAt"`
	UpdatedAt      string                        `json:"updatedAt"`
}

type ludoRoomsListResponse struct {
	Rooms []LudoRoomSnapshotDTO `json:"rooms"`
}

type ludoRoomEnvelopeResponse struct {
	Room LudoRoomSnapshotDTO `json:"room"`
}

type ludoStepAIResponse struct {
	Room  LudoRoomSnapshotDTO `json:"room"`
	Acted bool                `json:"acted"`
}

type ludoLeaveRoomResponse struct {
	OK   bool                 `json:"ok"`
	Room *LudoRoomSnapshotDTO `json:"room,omitempty"`
}

type ludoRematchResponse struct {
	RematchRoomID string              `json:"rematchRoomId"`
	Room          LudoRoomSnapshotDTO `json:"room"`
}

type ludoHistoryResponse struct {
	Matches []mgmodel.LudoMatchHistoryItem `json:"matches"`
	Total   int                            `json:"total"`
}

type ludoWireActionRequest struct {
	Action     string `json:"action"`
	Type       string `json:"type,omitempty"`
	MoveID     string `json:"moveId,omitempty"`
	HorseIndex *int   `json:"horseIndex,omitempty"`
	DieIndex   *int   `json:"dieIndex,omitempty"`
	EmoteID    string `json:"emoteId,omitempty"`
}

func (w ludoWireActionRequest) toEngineAction() ludo.ActionPayload {
	rawAction := strings.TrimSpace(w.Action)
	if rawAction == "" {
		rawAction = strings.TrimSpace(w.Type)
	}
	return ludo.ActionPayload{
		Action:     ludo.ActionType(strings.ToLower(rawAction)),
		MoveID:     strings.TrimSpace(w.MoveID),
		HorseIndex: w.HorseIndex,
		DieIndex:   w.DieIndex,
		EmoteID:    strings.TrimSpace(w.EmoteID),
	}
}

func formatLudoDurationSecs(start, end time.Time) int {
	if end.Before(start) {
		return 0
	}
	return int(end.Sub(start).Seconds())
}
