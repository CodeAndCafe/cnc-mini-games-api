// Package bomber implements the deterministic 15x11 grid game engine for
// Dat Boom Dai Chien HD (Bomberman arena battles + scoring + AI bots).
package bomber

import "errors"

const (
	GridCols = 15
	GridRows = 11

	MinPlayers = 2
	MaxPlayers = 4

	TickRateHz           = 12
	DefaultBombFuseTicks = 30   // 2.5s at 12 Hz
	RemoteFailsafeTicks  = 96   // 8.0s failsafe for remote bombs
	ExplosionDuration    = 7    // ~0.58s flame persistence
	IceFreezeTicks       = 36   // 3.0s freeze from ice_bomb
	StarInvulnTicks      = 96   // 8.0s invulnerability
	SkullCurseTicks      = 120  // 10.0s curse duration
	PortalCooldownTicks  = 8    // prevents immediate ping-pong
	SuddenDeathStartTick = 960  // 80s at 12 Hz
	SuddenDeathStepTicks = 4    // crush 1 cell every 4 ticks (~0.33s)
	MaxMatchTicks        = 2160 // 3m hard match cap

	MinELO           = 100
	DefaultELO       = 1200
	MaxEloDelta      = 100
	MaxRunEloGain    = 28
	MaxRunEloLoss    = 18
	MaxCampaignStage = 11
)

var (
	ErrInvalidAction   = errors.New("hành động Đặt Boom không hợp lệ")
	ErrGameAlreadyOver = errors.New("trận đấu Đặt Boom đã kết thúc")
	ErrPlayerNotFound  = errors.New("không tìm thấy người chơi trong trận")
	ErrPlayerDead      = errors.New("người chơi đã bị loại")
	ErrBombLimit       = errors.New("đã đạt giới hạn số bom cùng lúc")
	ErrCellOccupied    = errors.New("ô này đã có bom")
	ErrNoAbility       = errors.New("chưa sở hữu kỹ năng này")
)

type PlayerType string

const (
	PlayerTypeUser  PlayerType = "user"
	PlayerTypeGuest PlayerType = "guest"
	PlayerTypeBot   PlayerType = "bot"
)

type GameMode string

const (
	ModeCampaign    GameMode = "campaign"
	ModeSurvival    GameMode = "survival"
	ModeAIBattle    GameMode = "ai_battle"
	ModeOnlinePvP   GameMode = "online_pvp"
	ModeOnlineMixed GameMode = "online_mixed"
)

type MapID string

const (
	MapCafePlaza       MapID = "cafe_plaza"
	MapIceCavern       MapID = "ice_cavern"
	MapConveyorFactory MapID = "conveyor_factory"
	MapPortalLab       MapID = "portal_lab"
	MapLavaForge       MapID = "lava_forge"
	MapNeonCyber       MapID = "neon_cyber"
	MapServer404       MapID = "server_404"
)

func IsValidMapID(m MapID) bool {
	switch m {
	case MapCafePlaza, MapIceCavern, MapConveyorFactory, MapPortalLab,
		MapLavaForge, MapNeonCyber, MapServer404:
		return true
	default:
		return false
	}
}

type CharacterID string

const (
	CharClassic CharacterID = "classic"
	CharCyber   CharacterID = "cyber"
	CharNinja   CharacterID = "ninja"
	CharBarista CharacterID = "barista"
	CharGolden  CharacterID = "golden"
	CharGlitch  CharacterID = "glitch"
)

var AllCharacters = []CharacterID{
	CharClassic, CharCyber, CharNinja, CharBarista, CharGolden, CharGlitch,
}

func IsValidCharacterID(c CharacterID) bool {
	switch c {
	case CharClassic, CharCyber, CharNinja, CharBarista, CharGolden, CharGlitch:
		return true
	default:
		return false
	}
}

type AIDifficulty string

const (
	AIEasy   AIDifficulty = "easy"
	AIMedium AIDifficulty = "medium"
	AIHard   AIDifficulty = "hard"
)

func IsValidDifficulty(d AIDifficulty) bool {
	return d == AIEasy || d == AIMedium || d == AIHard
}

type TileType string

const (
	TileEmpty     TileType = "empty"
	TileWall      TileType = "wall"
	TileCrate     TileType = "crate"
	TileBarrel    TileType = "barrel"
	TileIce       TileType = "ice"
	TileConveyorU TileType = "conveyor_u"
	TileConveyorD TileType = "conveyor_d"
	TileConveyorL TileType = "conveyor_l"
	TileConveyorR TileType = "conveyor_r"
	TilePortalA   TileType = "portal_a"
	TilePortalB   TileType = "portal_b"
	TileCracked   TileType = "cracked"
	TileLava      TileType = "lava"
	TileCrush     TileType = "crush"
)

type PowerUpKind string

const (
	PowerBomb    PowerUpKind = "bomb"
	PowerFlame   PowerUpKind = "flame"
	PowerSpeed   PowerUpKind = "speed"
	PowerShield  PowerUpKind = "shield"
	PowerKick    PowerUpKind = "kick"
	PowerThrow   PowerUpKind = "throw"
	PowerRemote  PowerUpKind = "remote"
	PowerPierce  PowerUpKind = "pierce"
	PowerIceBomb PowerUpKind = "ice_bomb"
	PowerStar    PowerUpKind = "star"
	PowerSkull   PowerUpKind = "skull"
)

type Direction string

const (
	DirNone  Direction = ""
	DirUp    Direction = "up"
	DirDown  Direction = "down"
	DirLeft  Direction = "left"
	DirRight Direction = "right"
)

func dirDelta(d Direction) (int, int) {
	switch d {
	case DirUp:
		return 0, -1
	case DirDown:
		return 0, 1
	case DirLeft:
		return -1, 0
	case DirRight:
		return 1, 0
	default:
		return 0, 0
	}
}

func IsValidDirection(d Direction) bool {
	return d == DirUp || d == DirDown || d == DirLeft || d == DirRight
}

type ActionType string

const (
	ActionMove      ActionType = "move"
	ActionPlaceBomb ActionType = "place_bomb"
	ActionDetonate  ActionType = "detonate"
	ActionKick      ActionType = "kick"
	ActionThrow     ActionType = "throw"
	ActionEmote     ActionType = "send_emote"
	ActionForfeit   ActionType = "forfeit"
)

type Phase string

const (
	PhasePlaying   Phase = "playing"
	PhaseMatchOver Phase = "match_over"
)

type Coord struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type ActionPayload struct {
	Action    ActionType `json:"action"`
	Direction Direction  `json:"direction,omitempty"`
	EmoteID   string     `json:"emoteId,omitempty"`
}

type PlayerConfig struct {
	ID            string
	SeatIndex     int
	PlayerType    PlayerType
	DisplayName   string
	CharacterID   CharacterID
	IsBot         bool
	BotDifficulty AIDifficulty
	CurrentELO    int
	GamesPlayed   int
}

type NewGameConfig struct {
	MatchID       string
	Mode          GameMode
	MapID         MapID
	BotDifficulty AIDifficulty
	Seed          int64
	Players       []PlayerConfig
}

type PlayerState struct {
	ID                string       `json:"id"`
	SeatIndex         int          `json:"seatIndex"`
	PlayerType        PlayerType   `json:"playerType"`
	DisplayName       string       `json:"displayName"`
	CharacterID       CharacterID  `json:"characterId"`
	IsBot             bool         `json:"isBot"`
	BotDifficulty     AIDifficulty `json:"botDifficulty,omitempty"`
	X                 int          `json:"x"`
	Y                 int          `json:"y"`
	Facing            Direction    `json:"facing"`
	SlideDir          Direction    `json:"slideDir,omitempty"`
	Alive             bool         `json:"alive"`
	EliminatedOrder   int          `json:"eliminatedOrder"`
	EliminatedBy      string       `json:"eliminatedBy,omitempty"`
	MaxBombs          int          `json:"maxBombs"`
	FlameRange        int          `json:"flameRange"`
	Speed             int          `json:"speed"`
	HasShield         bool         `json:"hasShield"`
	CanKick           bool         `json:"canKick"`
	CanThrow          bool         `json:"canThrow"`
	HasRemote         bool         `json:"hasRemote"`
	HasPierce         bool         `json:"hasPierce"`
	HasIceBomb        bool         `json:"hasIceBomb"`
	FreezeTicks       int          `json:"freezeTicks"`
	StarTicks         int          `json:"starTicks"`
	SkullTicks        int          `json:"skullTicks"`
	PortalCooldown    int          `json:"portalCooldown"`
	MoveCooldown      int          `json:"moveCooldown"`
	Score             int          `json:"score"`
	Kills             int          `json:"kills"`
	CratesBroken      int          `json:"cratesBroken"`
	PowerupsCollected int          `json:"powerupsCollected"`
	CurrentELO        int          `json:"currentElo"`
	GamesPlayed       int          `json:"-"`
}

type BombState struct {
	ID         int       `json:"id"`
	OwnerID    string    `json:"ownerId"`
	X          int       `json:"x"`
	Y          int       `json:"y"`
	Range      int       `json:"range"`
	FuseTicks  int       `json:"fuseTicks"`
	SlideDir   Direction `json:"slideDir,omitempty"`
	Remote     bool      `json:"remote,omitempty"`
	Pierce     bool      `json:"pierce,omitempty"`
	IceBomb    bool      `json:"iceBomb,omitempty"`
	PortalCool int       `json:"-"`
}

type ExplosionCell struct {
	X       int    `json:"x"`
	Y       int    `json:"y"`
	OwnerID string `json:"ownerId"`
	TTL     int    `json:"ttl"`
	IceBomb bool   `json:"iceBomb,omitempty"`
	FromBrl bool   `json:"fromBarrel,omitempty"`
}

type PowerUpItem struct {
	ID   int         `json:"id"`
	X    int         `json:"x"`
	Y    int         `json:"y"`
	Kind PowerUpKind `json:"kind"`
}

type EmoteEvent struct {
	Seq      int64  `json:"seq"`
	PlayerID string `json:"playerId"`
	EmoteID  string `json:"emoteId"`
}

type GameEvent struct {
	Tick    int    `json:"tick"`
	Type    string `json:"type"`
	ActorID string `json:"actorId,omitempty"`
	Target  string `json:"target,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

type FinalStanding struct {
	PlayerID          string      `json:"playerId"`
	SeatIndex         int         `json:"seatIndex"`
	PlayerType        PlayerType  `json:"playerType"`
	DisplayName       string      `json:"displayName"`
	CharacterID       CharacterID `json:"characterId"`
	IsBot             bool        `json:"isBot"`
	Placement         int         `json:"placement"`
	Survived          bool        `json:"survived"`
	Score             int         `json:"score"`
	Kills             int         `json:"kills"`
	CratesBroken      int         `json:"cratesBroken"`
	PowerupsCollected int         `json:"powerupsCollected"`
	EloBefore         int         `json:"eloBefore"`
	EloAfter          int         `json:"eloAfter"`
	EloDelta          int         `json:"eloDelta"`
}

// GameState holds authoritative server-side match state.
// Never serialize GameState directly to wire clients; always use ProjectForViewer.
type GameState struct {
	MatchID           string
	Mode              GameMode
	MapID             MapID
	Phase             Phase
	Tick              int
	Cols              int
	Rows              int
	Grid              [GridRows][GridCols]TileType
	Players           []PlayerState
	Bombs             []BombState
	Explosions        []ExplosionCell
	PowerUps          []PowerUpItem
	SuddenDeathActive bool
	SuddenDeathCursor int
	WinnerID          string
	IsDraw            bool
	EndReason         string
	ComboMax          int
	LastEmote         *EmoteEvent
	Events            []GameEvent
	FinalStandings    []FinalStanding

	// Strictly server-internal fields (NEVER leaked to ProjectedGameState).
	seed           int64
	rngState       uint64
	nextBombID     int
	nextPowerUpID  int
	emoteSeq       int64
	elimCounter    int
	portalA        *Coord
	portalB        *Coord
	crushOrder     []Coord
	hiddenPowerUps map[Coord]PowerUpKind
}

// ProjectedGameState is the zero-leak wire snapshot sent to clients via REST and SSE.
// Intentionally excludes seed, rngState, and hiddenPowerUps under unbroken crates.
type ProjectedGameState struct {
	MatchID           string          `json:"matchId"`
	Mode              GameMode        `json:"mode"`
	MapID             MapID           `json:"mapId"`
	Phase             Phase           `json:"phase"`
	Tick              int             `json:"tick"`
	Cols              int             `json:"cols"`
	Rows              int             `json:"rows"`
	Grid              [][]TileType    `json:"grid"`
	Players           []PlayerState   `json:"players"`
	Bombs             []BombState     `json:"bombs"`
	Explosions        []ExplosionCell `json:"explosions"`
	PowerUps          []PowerUpItem   `json:"powerUps"`
	SuddenDeathActive bool            `json:"suddenDeathActive"`
	SuddenDeathCursor int             `json:"suddenDeathCursor"`
	WinnerID          string          `json:"winnerId,omitempty"`
	IsDraw            bool            `json:"isDraw"`
	EndReason         string          `json:"endReason,omitempty"`
	ComboMax          int             `json:"comboMax"`
	LastEmote         *EmoteEvent     `json:"lastEmote,omitempty"`
	Events            []GameEvent     `json:"events"`
	FinalStandings    []FinalStanding `json:"finalStandings,omitempty"`
}
