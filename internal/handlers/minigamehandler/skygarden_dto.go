package minigamehandler

import (
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/skygarden"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/verifier"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

// SkyGardenRoomPlayerSummaryDTO represents one seated player in a Sky Garden lobby/match.
type SkyGardenRoomPlayerSummaryDTO struct {
	ID            string                 `json:"id"`
	SeatIndex     int                    `json:"seatIndex"`
	PlayerType    skygarden.PlayerType   `json:"playerType"`
	PlayerID      *string                `json:"playerId"`
	DisplayName   string                 `json:"displayName"`
	Username      *string                `json:"username"`
	AvatarURL     *string                `json:"avatarUrl"`
	AvatarSeed    *string                `json:"avatarSeed"`
	IsHost        bool                   `json:"isHost"`
	IsBot         bool                   `json:"isBot"`
	BotDifficulty skygarden.AIDifficulty `json:"botDifficulty,omitempty"`
	Ready         bool                   `json:"ready"`
	Connected     bool                   `json:"connected"`
	IsBotTakeover bool                   `json:"isBotTakeover,omitempty"`
}

// SkyGardenRoomSnapshotDTO is the complete room/match snapshot for REST and SSE.
type SkyGardenRoomSnapshotDTO struct {
	ID             string                          `json:"id"`
	RoomCode       string                          `json:"roomCode"`
	Name           string                          `json:"name"`
	Status         string                          `json:"status"` // "waiting" | "playing" | "finished"
	Mode           skygarden.Mode                  `json:"mode"`
	MaxPlayers     int                             `json:"maxPlayers"`
	IsPrivate      bool                            `json:"isPrivate"`
	HasPassword    bool                            `json:"hasPassword"`
	IsSoloAI       bool                            `json:"isSoloAi"`
	BotFill        bool                            `json:"botFill"`
	RequestedAI    int                             `json:"requestedAi"`
	AIDifficulty   skygarden.AIDifficulty          `json:"aiDifficulty"`
	HostActorID    string                          `json:"hostActorId"`
	IsHost         bool                            `json:"isHost"`
	MyActorID      *string                         `json:"myActorId,omitempty"`
	Players        []SkyGardenRoomPlayerSummaryDTO `json:"players"`
	GameState      *skygarden.RoomGameState        `json:"gameState"`
	RematchRoomID  *string                         `json:"rematchRoomId,omitempty"`
	VerifiedResult *verifier.VerifiedMatchResult   `json:"verifiedResult,omitempty"`
	Version        int64                           `json:"version"`
	CreatedAt      string                          `json:"createdAt"`
	UpdatedAt      string                          `json:"updatedAt"`
}

type skyGardenGardenResponse struct {
	Garden       *skygarden.GardenState `json:"garden"`
	MarketPrices map[string]int         `json:"marketPrices"`
	HotDealItems []string               `json:"hotDealItems,omitempty"`
	ServerNowSec int64                  `json:"serverNowSec"`
}

type skyGardenGardenActionResponse struct {
	Garden       *skygarden.GardenState       `json:"garden"`
	Result       skygarden.GardenActionResult `json:"result"`
	MarketPrices map[string]int               `json:"marketPrices"`
	HotDealItems []string                     `json:"hotDealItems,omitempty"`
	ServerNowSec int64                        `json:"serverNowSec"`
}

type skyGardenNeighborsResponse struct {
	Neighbors    []skygarden.NeighborSummary `json:"neighbors"`
	ServerNowSec int64                       `json:"serverNowSec"`
}

type skyGardenNeighborDetailResponse struct {
	Summary      skygarden.NeighborSummary `json:"summary"`
	Garden       *skygarden.GardenState    `json:"garden"`
	ServerNowSec int64                     `json:"serverNowSec"`
}

type skyGardenNeighborInteractResponse struct {
	Result         skygarden.NeighborInteractResult `json:"result"`
	VisitorGarden  *skygarden.GardenState           `json:"visitorGarden"`
	NeighborGarden *skygarden.GardenState           `json:"neighborGarden"`
	ServerNowSec   int64                            `json:"serverNowSec"`
}

type createSkyGardenRoomRequest struct {
	Name             string `json:"name"`
	Mode             string `json:"mode"`
	MaxPlayers       int    `json:"maxPlayers"`
	IsPrivate        bool   `json:"isPrivate"`
	Password         string `json:"password,omitempty"`
	IsSoloAI         bool   `json:"isSoloAi"`
	BotFill          bool   `json:"botFill"`
	AICount          int    `json:"aiCount"`
	AIDifficulty     string `json:"aiDifficulty"`
	MatchDurationSec int    `json:"matchDurationSec,omitempty"`
}

type joinSkyGardenRoomRequest struct {
	Password string `json:"password,omitempty"`
}

type readySkyGardenRoomRequest struct {
	Ready *bool `json:"ready,omitempty"`
}

type configSkyGardenRoomRequest struct {
	Name          *string `json:"name,omitempty"`
	Mode          string  `json:"mode,omitempty"`
	MaxPlayers    *int    `json:"maxPlayers,omitempty"`
	IsPrivate     *bool   `json:"isPrivate,omitempty"`
	Password      *string `json:"password,omitempty"`
	ClearPassword bool    `json:"clearPassword,omitempty"`
	BotFill       *bool   `json:"botFill,omitempty"`
	AIDifficulty  string  `json:"aiDifficulty,omitempty"`
}

type startSkyGardenRoomRequest struct {
	FillBots        bool `json:"fillBots"`
	RequireAllReady bool `json:"requireAllReady,omitempty"`
}

type skyGardenRoomEnvelopeResponse struct {
	Room SkyGardenRoomSnapshotDTO `json:"room"`
}

type skyGardenRoomActionResponse struct {
	Room   SkyGardenRoomSnapshotDTO     `json:"room"`
	Result skygarden.GardenActionResult `json:"result"`
}

type skyGardenRoomsListResponse struct {
	Rooms []SkyGardenRoomSnapshotDTO `json:"rooms"`
}

type skyGardenLeaveRoomResponse struct {
	OK   bool                      `json:"ok"`
	Room *SkyGardenRoomSnapshotDTO `json:"room"`
}

type skyGardenRematchResponse struct {
	RematchRoomID string                   `json:"rematchRoomId"`
	Room          SkyGardenRoomSnapshotDTO `json:"room"`
}

type skyGardenSoloSubmitRequest struct {
	MatchID          string `json:"matchId,omitempty"`
	Mode             string `json:"mode"`
	DurationSec      int    `json:"durationSec"`
	ProsperityScore  int    `json:"prosperityScore"`
	Gold             int    `json:"gold"`
	Level            int    `json:"level"`
	TotalHarvests    int    `json:"totalHarvests"`
	RareHarvests     int    `json:"rareHarvests"`
	HybridsBred      int    `json:"hybridsBred"`
	ProductsCrafted  int    `json:"productsCrafted"`
	AirshipsLaunched int    `json:"airshipsLaunched"`
	PeakPotLevel     int    `json:"peakPotLevel"`
	Won              bool   `json:"won"`
}

type skyGardenSoloSubmitResponse struct {
	MatchID          string                             `json:"matchId"`
	EloBefore        int                                `json:"eloBefore"`
	EloAfter         int                                `json:"eloAfter"`
	EloDelta         int                                `json:"eloDelta"`
	VerifiedResult   verifier.VerifiedMatchResult       `json:"verifiedResult"`
	LeaderboardEntry *mgmodel.SkyGardenLeaderboardEntry `json:"leaderboardEntry,omitempty"`
}

type skyGardenHistoryResponse struct {
	Matches []mgmodel.SkyGardenMatchHistoryItem `json:"matches"`
	Total   int                                 `json:"total"`
}
