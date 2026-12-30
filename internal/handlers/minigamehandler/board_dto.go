package minigamehandler

import (
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

// BoardRoomPlayerDTO represents one seated human or AI player in a Board Suite room.
type BoardRoomPlayerDTO struct {
	ID            string                 `json:"id"`
	ActorID       string                 `json:"actorId"`
	DisplayName   string                 `json:"displayName"`
	Username      *string                `json:"username,omitempty"`
	AvatarURL     string                 `json:"avatarUrl"`
	AvatarSeed    *string                `json:"avatarSeed,omitempty"`
	PlayerType    string                 `json:"playerType"` // "user" | "guest" | "bot"
	IsHost        bool                   `json:"isHost"`
	IsBot         bool                   `json:"isBot"`
	BotDifficulty boardgame.AIDifficulty `json:"botDifficulty,omitempty"`
	IsReady       bool                   `json:"isReady"`
	Ready         bool                   `json:"ready"`
	SeatIndex     int                    `json:"seatIndex"`
	SeatSide      string                 `json:"seatSide"`
	TimeLeftMs    int64                  `json:"timeLeftMs"`
	Score         int                    `json:"score"`
	Connected     bool                   `json:"connected"`
	IsBotTakeover bool                   `json:"isBotTakeover,omitempty"`
}

// BoardRoomSnapshotDTO is the canonical room snapshot for Chess, Xiangqi, Domino, and Go.
type BoardRoomSnapshotDTO struct {
	Game           boardgame.GameSlug      `json:"game"`
	ID             string                  `json:"id"`
	RoomCode       string                  `json:"roomCode"`
	RoomName       string                  `json:"roomName"`
	Name           string                  `json:"name"`
	Status         string                  `json:"status"` // "waiting" | "playing" | "finished"
	HostActorID    string                  `json:"hostActorId"`
	MyActorID      string                  `json:"myActorId"`
	MySeatIndex    int                     `json:"mySeatIndex"`
	IsHost         bool                    `json:"isHost"`
	IsPrivate      bool                    `json:"isPrivate"`
	HasPassword    bool                    `json:"hasPassword"`
	IsSoloAI       bool                    `json:"isSoloAi"`
	Mode           string                  `json:"mode"`
	BoardTheme     string                  `json:"boardTheme"`
	AIDifficulty   boardgame.AIDifficulty  `json:"aiDifficulty"`
	MaxPlayers     int                     `json:"maxPlayers"`
	TimeControlSec int                     `json:"timeControlSec"`
	IncrementSec   int                     `json:"incrementSec"`
	BoardSize      int                     `json:"boardSize"`
	Komi           float64                 `json:"komi"`
	TargetScore    int                     `json:"targetScore"`
	DominoMode     string                  `json:"dominoMode"`
	Version        int64                   `json:"version"`
	Players        []BoardRoomPlayerDTO    `json:"players"`
	State          any                     `json:"state"`
	Outcome        *boardgame.MatchOutcome `json:"outcome"`
	RematchRoomID  *string                 `json:"rematchRoomId,omitempty"`
	CreatedAt      string                  `json:"createdAt"`
	UpdatedAt      string                  `json:"updatedAt"`
}

type createBoardRoomRequest struct {
	Name           string   `json:"name,omitempty"`
	RoomName       string   `json:"roomName,omitempty"`
	Mode           string   `json:"mode,omitempty"`
	BoardTheme     string   `json:"boardTheme,omitempty"`
	AIDifficulty   string   `json:"aiDifficulty,omitempty"`
	MaxPlayers     int      `json:"maxPlayers,omitempty"`
	TimeControlSec *int     `json:"timeControlSec,omitempty"`
	IncrementSec   *int     `json:"incrementSec,omitempty"`
	BoardSize      int      `json:"boardSize,omitempty"`
	Komi           *float64 `json:"komi,omitempty"`
	TargetScore    int      `json:"targetScore,omitempty"`
	DominoMode     string   `json:"dominoMode,omitempty"`
	IsPrivate      bool     `json:"isPrivate,omitempty"`
	Password       string   `json:"password,omitempty"`
	IsSoloAI       bool     `json:"isSoloAi,omitempty"`
	AutoStart      *bool    `json:"autoStart,omitempty"`
	BotFill        bool     `json:"botFill,omitempty"`
	AICount        int      `json:"aiCount,omitempty"`
}

type joinBoardRoomRequest struct {
	Password string `json:"password,omitempty"`
}

type configBoardRoomRequest struct {
	Name           *string  `json:"name,omitempty"`
	RoomName       *string  `json:"roomName,omitempty"`
	Mode           string   `json:"mode,omitempty"`
	BoardTheme     string   `json:"boardTheme,omitempty"`
	AIDifficulty   string   `json:"aiDifficulty,omitempty"`
	MaxPlayers     *int     `json:"maxPlayers,omitempty"`
	TimeControlSec *int     `json:"timeControlSec,omitempty"`
	IncrementSec   *int     `json:"incrementSec,omitempty"`
	BoardSize      *int     `json:"boardSize,omitempty"`
	Komi           *float64 `json:"komi,omitempty"`
	TargetScore    *int     `json:"targetScore,omitempty"`
	DominoMode     string   `json:"dominoMode,omitempty"`
	IsPrivate      *bool    `json:"isPrivate,omitempty"`
	Password       *string  `json:"password,omitempty"`
	ClearPassword  bool     `json:"clearPassword,omitempty"`
	BotFill        *bool    `json:"botFill,omitempty"`
}

type startBoardRoomRequest struct {
	FillBots        bool `json:"fillBots,omitempty"`
	RequireAllReady bool `json:"requireAllReady,omitempty"`
}

type boardActionRequest struct {
	Type    string         `json:"type"`
	Action  string         `json:"action,omitempty"`
	Payload map[string]any `json:"payload,omitempty"`
}

type boardRoomEnvelopeResponse struct {
	Room BoardRoomSnapshotDTO `json:"room"`
}

type boardRoomsListResponse struct {
	Rooms []BoardRoomSnapshotDTO `json:"rooms"`
}

type boardLeaveRoomResponse struct {
	OK   bool                  `json:"ok"`
	Room *BoardRoomSnapshotDTO `json:"room"`
}

type boardRematchResponse struct {
	RematchRoomID string               `json:"rematchRoomId"`
	Room          BoardRoomSnapshotDTO `json:"room"`
}

type boardSoloRecordRequest struct {
	MatchID         string `json:"matchId,omitempty"`
	Mode            string `json:"mode,omitempty"`
	BoardTheme      string `json:"boardTheme,omitempty"`
	AIDifficulty    string `json:"aiDifficulty,omitempty"`
	DurationSeconds int    `json:"durationSeconds,omitempty"`
	DurationSec     int    `json:"durationSec,omitempty"`
	Outcome         string `json:"outcome,omitempty"` // "win" | "loss" | "draw"
	Result          string `json:"result,omitempty"`  // optional alias for Outcome
	Won             *bool  `json:"won,omitempty"`
	Draw            bool   `json:"draw,omitempty"`
	Score           int    `json:"score,omitempty"`
	Reason          string `json:"reason,omitempty"`
	SummaryText     string `json:"summaryText,omitempty"`
	MovesPlayed     int    `json:"movesPlayed,omitempty"`
	MovesCount      int    `json:"movesCount,omitempty"` // optional alias for MovesPlayed
}

type boardSoloRecordResponse struct {
	MatchID          string                         `json:"matchId"`
	Game             boardgame.GameSlug             `json:"game"`
	EloBefore        int                            `json:"eloBefore"`
	EloAfter         int                            `json:"eloAfter"`
	EloDelta         int                            `json:"eloDelta"`
	LeaderboardEntry *mgmodel.BoardLeaderboardEntry `json:"leaderboardEntry,omitempty"`
}

type boardHistoryResponse struct {
	Game    boardgame.GameSlug              `json:"game"`
	Matches []mgmodel.BoardMatchHistoryItem `json:"matches"`
	Total   int                             `json:"total"`
}
