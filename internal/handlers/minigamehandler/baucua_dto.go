package minigamehandler

import (
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

// BauCuaRoomPlayerSummaryDTO represents one seated player in a Bau Cua lobby or match.
type BauCuaRoomPlayerSummaryDTO struct {
	ID            string              `json:"id"`
	SeatIndex     int                 `json:"seatIndex"`
	PlayerType    baucua.PlayerType   `json:"playerType"`
	PlayerID      *string             `json:"playerId"`
	DisplayName   string              `json:"displayName"`
	Username      *string             `json:"username,omitempty"`
	AvatarURL     *string             `json:"avatarUrl,omitempty"`
	AvatarSeed    *string             `json:"avatarSeed,omitempty"`
	IsHost        bool                `json:"isHost"`
	IsBot         bool                `json:"isBot"`
	BotDifficulty baucua.AIDifficulty `json:"botDifficulty,omitempty"`
	Ready         bool                `json:"ready"`
	Connected     bool                `json:"connected"`
	IsBotTakeover bool                `json:"isBotTakeover,omitempty"`
}

// BauCuaRoomSnapshotDTO is the viewer-projected Bau Cua 3D room and match snapshot.
type BauCuaRoomSnapshotDTO struct {
	ID             string                        `json:"id"`
	RoomCode       string                        `json:"roomCode"`
	Name           string                        `json:"name"`
	Status         string                        `json:"status"` // "waiting" | "playing" | "finished"
	Mode           baucua.Mode                   `json:"mode"`
	MaxPlayers     int                           `json:"maxPlayers"`
	IsPrivate      bool                          `json:"isPrivate"`
	HasPassword    bool                          `json:"hasPassword"`
	IsSoloAI       bool                          `json:"isSoloAi"`
	BotFill        bool                          `json:"botFill"`
	RequestedAI    int                           `json:"requestedAi"`
	AIDifficulty   baucua.AIDifficulty           `json:"aiDifficulty"`
	HostActorID    string                        `json:"hostActorId"`
	IsHost         bool                          `json:"isHost"`
	MyActorID      *string                       `json:"myActorId,omitempty"`
	Players        []BauCuaRoomPlayerSummaryDTO  `json:"players"`
	GameState      *baucua.GameState             `json:"gameState"`
	LastEmote      *baucua.EmoteEvent            `json:"lastEmote,omitempty"`
	RematchRoomID  *string                       `json:"rematchRoomId,omitempty"`
	VerifiedResult *verifier.VerifiedMatchResult `json:"verifiedResult,omitempty"`
	Version        int64                         `json:"version"`
	CreatedAt      string                        `json:"createdAt"`
	UpdatedAt      string                        `json:"updatedAt"`
}

type bauCuaRoomsListResponse struct {
	Rooms []BauCuaRoomSnapshotDTO `json:"rooms"`
}

type bauCuaRoomEnvelopeResponse struct {
	Room BauCuaRoomSnapshotDTO `json:"room"`
}

type bauCuaLeaveRoomResponse struct {
	OK   bool                   `json:"ok"`
	Room *BauCuaRoomSnapshotDTO `json:"room,omitempty"`
}

type bauCuaRematchResponse struct {
	RematchRoomID string                `json:"rematchRoomId"`
	Room          BauCuaRoomSnapshotDTO `json:"room"`
}

type bauCuaHistoryResponse struct {
	Matches []mgmodel.BauCuaMatchHistoryItem `json:"matches"`
	Total   int                              `json:"total"`
}

type bauCuaWireActionRequest struct {
	Type    string `json:"type"`
	Action  string `json:"action,omitempty"`
	Face    string `json:"face,omitempty"`
	Amount  int    `json:"amount,omitempty"`
	Charm   string `json:"charm,omitempty"`
	EmoteID string `json:"emoteId,omitempty"`
}

func (w bauCuaWireActionRequest) toEngineAction() baucua.ActionPayload {
	rawType := strings.TrimSpace(w.Type)
	if rawType == "" {
		rawType = strings.TrimSpace(w.Action)
	}
	return baucua.ActionPayload{
		Type:    baucua.ActionType(strings.ToLower(rawType)),
		Face:    baucua.Face(strings.ToLower(strings.TrimSpace(w.Face))),
		Amount:  w.Amount,
		Charm:   baucua.CharmType(strings.ToLower(strings.TrimSpace(w.Charm))),
		EmoteID: strings.TrimSpace(w.EmoteID),
	}
}

type bauCuaSoloRecordRequest struct {
	MatchID       string `json:"matchId,omitempty"`
	Mode          string `json:"mode"`
	BotDifficulty string `json:"botDifficulty,omitempty"`
	PlayerCount   int    `json:"playerCount,omitempty"`
	RoundsPlayed  int    `json:"roundsPlayed"`
	DurationSec   int    `json:"durationSec"`
	FinalCoins    int    `json:"finalCoins"`
	StartingCoins int    `json:"startingCoins,omitempty"`
	RescuesUsed   int    `json:"rescuesUsed,omitempty"`
	NetProfit     int    `json:"netProfit,omitempty"`
	Placement     int    `json:"placement"`
	Won           bool   `json:"won,omitempty"`
	RoundsWon     int    `json:"roundsWon"`
	TripleHits    int    `json:"tripleHits"`
	JackpotsWon   int    `json:"jackpotsWon"`
	DealerWins    int    `json:"dealerWins"`
	BestRoundGain int    `json:"bestRoundGain,omitempty"`
}

type bauCuaSoloRecordResponse struct {
	MatchID          string                          `json:"matchId"`
	EloBefore        int                             `json:"eloBefore"`
	EloAfter         int                             `json:"eloAfter"`
	EloDelta         int                             `json:"eloDelta"`
	VerifiedResult   verifier.VerifiedMatchResult    `json:"verifiedResult"`
	LeaderboardEntry *mgmodel.BauCuaLeaderboardEntry `json:"leaderboardEntry,omitempty"`
}

func formatBauCuaDurationSecs(start, end time.Time) int {
	if end.Before(start) {
		return 0
	}
	return int(end.Sub(start).Seconds())
}
