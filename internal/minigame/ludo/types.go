// Package ludo implements the deterministic Vietnamese Co Ca Ngua HD (Ludo) engine,
// supporting classic_vn (2 dice) and turbo_arcade (1 die + Boost/Lucky tiles),
// explicit legalMoves, monotonic animation events, strategic bot AI, and pairwise ELO.
package ludo

import "errors"

const (
	TrackLength = 56
	HomeSteps   = 6
	HorsesCount = 4

	MinPlayers = 2
	MaxPlayers = 4

	MaxConsecutiveDoubles = 3
	MaxTurnsCap           = 600
	MaxEventHistory       = 40

	MinELO      = 100
	DefaultELO  = 1200
	MaxEloDelta = 100
)

var (
	SafeStarTiles = [4]int{6, 20, 34, 48}
	BoostTiles    = [4]int{4, 18, 32, 46}
	LuckyTiles    = [4]int{10, 24, 38, 52}
)

var (
	ErrNotYourTurn     = errors.New("chưa đến lượt của bạn")
	ErrInvalidPhase    = errors.New("hành động không hợp lệ ở giai đoạn hiện tại")
	ErrInvalidMove     = errors.New("nước đi không hợp lệ")
	ErrGameAlreadyOver = errors.New("ván Cờ Cá Ngựa đã kết thúc")
	ErrInvalidAction   = errors.New("hành động Cờ Cá Ngựa không hợp lệ")
)

type PlayerType string

const (
	PlayerTypeUser  PlayerType = "user"
	PlayerTypeGuest PlayerType = "guest"
	PlayerTypeBot   PlayerType = "bot"
)

type Mode string

const (
	ModeClassicVN   Mode = "classic_vn"
	ModeTurboArcade Mode = "turbo_arcade"
)

func IsValidMode(m Mode) bool {
	return m == ModeClassicVN || m == ModeTurboArcade
}

type BoardTheme string

const (
	ThemeRoyalWood      BoardTheme = "royal_wood"
	ThemeJadeCafe       BoardTheme = "jade_cafe"
	ThemeSakuraFestival BoardTheme = "sakura_festival"
	ThemeNeonArcade     BoardTheme = "neon_arcade"
)

func IsValidBoardTheme(t BoardTheme) bool {
	switch t {
	case ThemeRoyalWood, ThemeJadeCafe, ThemeSakuraFestival, ThemeNeonArcade:
		return true
	default:
		return false
	}
}

type SeatColor string

const (
	ColorRed    SeatColor = "red"
	ColorBlue   SeatColor = "blue"
	ColorYellow SeatColor = "yellow"
	ColorGreen  SeatColor = "green"
)

// StartCellForColor returns the canonical Vietnamese counter-clockwise spawn index on the 56-cell track:
// Red (Top-Right) = 0 -> Blue (Top-Left) = 14 -> Yellow (Bottom-Left) = 28 -> Green (Bottom-Right) = 42.
func StartCellForColor(c SeatColor) int {
	switch c {
	case ColorBlue:
		return 14
	case ColorYellow:
		return 28
	case ColorGreen:
		return 42
	default:
		return 0
	}
}

// HomeEntryCellForColor returns the gate cell directly before each color's 1..6 home ladder
// (Steps == 55 on the 56-cell counter-clockwise circuit).
func HomeEntryCellForColor(c SeatColor) int {
	return (StartCellForColor(c) + TrackLength - 1) % TrackLength
}

// SeatColorsForCount returns canonical counter-clockwise / opposite Vietnamese colors for 2, 3, or 4 players.
func SeatColorsForCount(n int) []SeatColor {
	switch n {
	case 2:
		return []SeatColor{ColorRed, ColorYellow}
	case 3:
		return []SeatColor{ColorRed, ColorBlue, ColorYellow}
	default:
		return []SeatColor{ColorRed, ColorBlue, ColorYellow, ColorGreen}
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

type Phase string

const (
	PhaseAwaitingRoll Phase = "awaiting_roll"
	PhaseAwaitingMove Phase = "awaiting_move"
	PhaseMatchOver    Phase = "match_over"
)

type HorseLocation string

const (
	LocationStable HorseLocation = "stable"
	LocationTrack  HorseLocation = "track"
	LocationHome   HorseLocation = "home"
)

type MoveActionType string

const (
	MoveDeploy   MoveActionType = "deploy"
	MoveDie      MoveActionType = "move_die"
	MoveCombined MoveActionType = "move_combined"
)

type ActionType string

const (
	ActionRoll      ActionType = "roll"
	ActionMove      ActionType = "move"
	ActionPass      ActionType = "pass"
	ActionSendEmote ActionType = "send_emote"
	ActionForfeit   ActionType = "forfeit"
)

type ActionPayload struct {
	Action     ActionType `json:"action"`
	MoveID     string     `json:"moveId,omitempty"`
	HorseIndex *int       `json:"horseIndex,omitempty"`
	DieIndex   *int       `json:"dieIndex,omitempty"`
	EmoteID    string     `json:"emoteId,omitempty"`
}

type StepCoord struct {
	Location HorseLocation `json:"location"`
	TrackPos int           `json:"trackPos"`
	HomeRank int           `json:"homeRank"`
}

type HorseState struct {
	Index    int           `json:"index"`
	Location HorseLocation `json:"location"`
	TrackPos int           `json:"trackPos"` // 0..55 on track, -1 otherwise
	Steps    int           `json:"steps"`    // -1 in stable, 0..55 on track, 56..61 in home
	HomeRank int           `json:"homeRank"` // 1..6 in home, 0 otherwise
	Locked   bool          `json:"locked"`
	Shielded bool          `json:"shielded"`
}

// CaptureTarget identifies one opponent horse kicked back to stable along a move's path.
type CaptureTarget struct {
	TrackPos   int       `json:"trackPos"`
	SeatColor  SeatColor `json:"seatColor"`
	HorseIndex int       `json:"horseIndex"`
}

type LegalMove struct {
	ID             string          `json:"id"`
	ActionType     MoveActionType  `json:"actionType"`
	HorseIndex     int             `json:"horseIndex"`
	DieIndex       int             `json:"dieIndex"`
	DieValue       int             `json:"dieValue"`
	Path           []StepCoord     `json:"path"`
	WillCapture    bool            `json:"willCapture"`
	CaptureSeat    SeatColor       `json:"captureSeat,omitempty"`
	CaptureHorse   int             `json:"captureHorse,omitempty"`
	CaptureTargets []CaptureTarget `json:"captureTargets,omitempty"`
	WillCrown      bool            `json:"willCrown"`
	WillBoost      bool            `json:"willBoost"`
	WillLucky      bool            `json:"willLucky"`
	TargetTrack    int             `json:"targetTrack"`
	TargetHomeRank int             `json:"targetHomeRank"`
}

type GameEvent struct {
	Seq          int64       `json:"seq"`
	Type         string      `json:"type"`
	PlayerID     string      `json:"playerId,omitempty"`
	SeatColor    SeatColor   `json:"seatColor,omitempty"`
	HorseIndex   int         `json:"horseIndex"`
	Dice         []int       `json:"dice,omitempty"`
	Path         []StepCoord `json:"path,omitempty"`
	TargetPlayer string      `json:"targetPlayer,omitempty"`
	TargetSeat   SeatColor   `json:"targetSeat,omitempty"`
	TargetHorse  int         `json:"targetHorse,omitempty"`
	HomeRank     int         `json:"homeRank,omitempty"`
	Detail       string      `json:"detail,omitempty"`
}

type EmoteEvent struct {
	Seq      int64  `json:"seq"`
	PlayerID string `json:"playerId"`
	EmoteID  string `json:"emoteId"`
}

type PlayerConfig struct {
	ID            string
	SeatIndex     int
	PlayerType    PlayerType
	DisplayName   string
	SeatColor     SeatColor
	IsBot         bool
	BotDifficulty AIDifficulty
	CurrentELO    int
	GamesPlayed   int
}

type NewGameConfig struct {
	MatchID       string
	Mode          Mode
	BoardTheme    BoardTheme
	BotDifficulty AIDifficulty
	Seed          int64
	Players       []PlayerConfig
}

type PlayerState struct {
	ID             string                  `json:"id"`
	SeatIndex      int                     `json:"seatIndex"`
	PlayerType     PlayerType              `json:"playerType"`
	DisplayName    string                  `json:"displayName"`
	SeatColor      SeatColor               `json:"seatColor"`
	StartCell      int                     `json:"startCell"`
	IsBot          bool                    `json:"isBot"`
	BotDifficulty  AIDifficulty            `json:"botDifficulty,omitempty"`
	Forfeited      bool                    `json:"forfeited,omitempty"`
	Horses         [HorsesCount]HorseState `json:"horses"`
	HorsesFinished int                     `json:"horsesFinished"`
	Captures       int                     `json:"captures"`
	TimesCaptured  int                     `json:"timesCaptured"`
	DoubleRolls    int                     `json:"doubleRolls"`
	BonusScore     int                     `json:"bonusScore"`
	Score          int                     `json:"score"`
	CurrentELO     int                     `json:"currentElo"`
	GamesPlayed    int                     `json:"-"`
}

type FinalStanding struct {
	PlayerID       string     `json:"playerId"`
	SeatIndex      int        `json:"seatIndex"`
	PlayerType     PlayerType `json:"playerType"`
	DisplayName    string     `json:"displayName"`
	SeatColor      SeatColor  `json:"seatColor"`
	IsBot          bool       `json:"isBot"`
	Placement      int        `json:"placement"`
	HorsesFinished int        `json:"horsesFinished"`
	Captures       int        `json:"captures"`
	TimesCaptured  int        `json:"timesCaptured"`
	DoubleRolls    int        `json:"doubleRolls"`
	Score          int        `json:"score"`
	EloBefore      int        `json:"eloBefore"`
	EloAfter       int        `json:"eloAfter"`
	EloDelta       int        `json:"eloDelta"`
}

// GameState holds authoritative server-side match state.
// Never serialize GameState directly to wire clients; always use ProjectForViewer.
type GameState struct {
	MatchID            string
	Mode               Mode
	BoardTheme         BoardTheme
	Phase              Phase
	TurnNumber         int
	TotalCaptures      int
	CurrentTurnSeat    int
	Dice               []int
	DiceUsed           []bool
	ConsecutiveDoubles int
	BonusTurnEarned    bool
	Players            []PlayerState
	LegalMoves         []LegalMove
	EventSeq           int64
	LastEvents         []GameEvent
	WinnerID           string
	EndReason          string
	LastEmote          *EmoteEvent
	FinalStandings     []FinalStanding

	// Strictly server-internal fields (NEVER leaked to ProjectedGameState).
	seed     int64
	rngState uint64
	emoteSeq int64
}

// ProjectedGameState is the zero-leak wire snapshot sent to REST and SSE clients.
type ProjectedGameState struct {
	MatchID            string          `json:"matchId"`
	Mode               Mode            `json:"mode"`
	BoardTheme         BoardTheme      `json:"boardTheme"`
	Phase              Phase           `json:"phase"`
	TurnNumber         int             `json:"turnNumber"`
	TotalCaptures      int             `json:"totalCaptures"`
	CurrentTurnSeat    int             `json:"currentTurnSeat"`
	CurrentTurnID      string          `json:"currentTurnId"`
	Dice               []int           `json:"dice"`
	DiceUsed           []bool          `json:"diceUsed"`
	ConsecutiveDoubles int             `json:"consecutiveDoubles"`
	BonusTurnEarned    bool            `json:"bonusTurnEarned"`
	Players            []PlayerState   `json:"players"`
	LegalMoves         []LegalMove     `json:"legalMoves"`
	EventSeq           int64           `json:"eventSeq"`
	LastEvents         []GameEvent     `json:"lastEvents"`
	WinnerID           string          `json:"winnerId,omitempty"`
	EndReason          string          `json:"endReason,omitempty"`
	LastEmote          *EmoteEvent     `json:"lastEmote,omitempty"`
	FinalStandings     []FinalStanding `json:"finalStandings,omitempty"`
}

func IsSafeStar(trackPos int) bool {
	for _, s := range SafeStarTiles {
		if s == trackPos {
			return true
		}
	}
	return false
}

func IsBoostTile(trackPos int) bool {
	for _, b := range BoostTiles {
		if b == trackPos {
			return true
		}
	}
	return false
}

func IsLuckyTile(trackPos int) bool {
	for _, l := range LuckyTiles {
		if l == trackPos {
			return true
		}
	}
	return false
}
