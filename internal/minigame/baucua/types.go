// Package baucua implements the authoritative server-side game engine for
// Bau Cua Tom Ca 3D (7th CNC Mini Game), supporting 3 modes (classic_tet,
// festival_chaos, dealer_duel), 2..8 players, 3 Tet charms, special round events,
// progressive jackpot, rotating dealer, and deterministic pairwise ELO scoring.
package baucua

import (
	"errors"
	"strings"
)

const (
	MinPlayers        = 2
	MaxPlayers        = 8
	DefaultMaxPlayers = 4

	DefaultELO   = 1200
	MinELO       = 100
	MaxEloDelta  = 100
	RescueMin    = 50
	RescueAmount = 200
	MaxHistory   = 20
)

// Face identifies one of the 6 canonical Bau Cua mascots.
type Face string

const (
	FaceBau Face = "bau"
	FaceCua Face = "cua"
	FaceTom Face = "tom"
	FaceCa  Face = "ca"
	FaceGa  Face = "ga"
	FaceNai Face = "nai"
)

// CanonicalFaces defines the exact deterministic ordering of the 6 faces across API, Web, and Mobile.
var CanonicalFaces = []Face{FaceBau, FaceCua, FaceTom, FaceCa, FaceGa, FaceNai}

// ChipDenominations lists the canonical betting chip values.
var ChipDenominations = []int{50, 100, 200, 500}

// IsValidFace reports whether f is one of the 6 canonical faces.
func IsValidFace(f Face) bool {
	for _, cf := range CanonicalFaces {
		if f == cf {
			return true
		}
	}
	return false
}

// ParseFace normalizes raw string input into a canonical Face.
func ParseFace(raw string) (Face, bool) {
	f := Face(strings.ToLower(strings.TrimSpace(raw)))
	return f, IsValidFace(f)
}

// Mode identifies one of the 3 Bau Cua game modes.
type Mode string

const (
	ModeClassicTet    Mode = "classic_tet"
	ModeFestivalChaos Mode = "festival_chaos"
	ModeDealerDuel    Mode = "dealer_duel"
)

// ModeSpec holds the locked rule parameters for each Bau Cua mode.
type ModeSpec struct {
	Mode           Mode    `json:"mode"`
	LabelVi        string  `json:"labelVi"`
	TotalRounds    int     `json:"totalRounds"`
	StartingCoins  int     `json:"startingCoins"`
	MinBet         int     `json:"minBet"`
	MaxBetPerRound int     `json:"maxBetPerRound"`
	EloMult        float64 `json:"eloMult"`
	LuckyMascot    bool    `json:"luckyMascot"`
	Jackpot        bool    `json:"jackpot"`
	StartPot       int     `json:"startPot"`
	Charms         bool    `json:"charms"`
	RotatingDealer bool    `json:"rotatingDealer"`
	Events         bool    `json:"events"`
}

// ParseMode normalizes raw string input into a valid Mode (defaulting to classic_tet).
func ParseMode(raw string) Mode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "festival_chaos", "festival", "chaos":
		return ModeFestivalChaos
	case "dealer_duel", "dealer":
		return ModeDealerDuel
	default:
		return ModeClassicTet
	}
}

// IsValidMode reports whether m is a recognized Bau Cua mode.
func IsValidMode(m Mode) bool {
	return m == ModeClassicTet || m == ModeFestivalChaos || m == ModeDealerDuel
}

// SpecForMode returns the locked ModeSpec for m.
func SpecForMode(m Mode) ModeSpec {
	switch m {
	case ModeFestivalChaos:
		return ModeSpec{
			Mode:           ModeFestivalChaos,
			LabelVi:        "Lễ Hội Nổ Hũ",
			TotalRounds:    10,
			StartingCoins:  1200,
			MinBet:         50,
			MaxBetPerRound: 600,
			EloMult:        1.15,
			LuckyMascot:    true,
			Jackpot:        true,
			StartPot:       500,
			Charms:         true,
			RotatingDealer: false,
			Events:         true,
		}
	case ModeDealerDuel:
		return ModeSpec{
			Mode:           ModeDealerDuel,
			LabelVi:        "Làm Cái Tranh Tài",
			TotalRounds:    6,
			StartingCoins:  1500,
			MinBet:         50,
			MaxBetPerRound: 500,
			EloMult:        1.10,
			LuckyMascot:    true,
			Jackpot:        false,
			StartPot:       0,
			Charms:         true,
			RotatingDealer: true,
			Events:         false,
		}
	default:
		return ModeSpec{
			Mode:           ModeClassicTet,
			LabelVi:        "Tết Truyền Thống",
			TotalRounds:    8,
			StartingCoins:  1000,
			MinBet:         50,
			MaxBetPerRound: 500,
			EloMult:        1.0,
			LuckyMascot:    true,
			Jackpot:        false,
			StartPot:       0,
			Charms:         false,
			RotatingDealer: false,
			Events:         false,
		}
	}
}

// CharmType identifies one of the 3 tactical Tet charms.
type CharmType string

const (
	CharmNone         CharmType = ""
	CharmDoubleKimBai CharmType = "double_kim_bai"
	CharmLuckyShield  CharmType = "lucky_shield"
	CharmLuckyCharm   CharmType = "lucky_charm"
)

// AllCharms lists the 3 canonical Tet charms.
var AllCharms = []CharmType{CharmDoubleKimBai, CharmLuckyShield, CharmLuckyCharm}

// IsValidCharm reports whether c is one of the 3 charms.
func IsValidCharm(c CharmType) bool {
	return c == CharmDoubleKimBai || c == CharmLuckyShield || c == CharmLuckyCharm
}

// RoundEvent identifies the special round event in festival_chaos.
type RoundEvent string

const (
	EventNone            RoundEvent = "none"
	EventRedEnvelopeRain RoundEvent = "red_envelope_rain"
	EventGoldenDie       RoundEvent = "golden_die"
	EventSuperFinale     RoundEvent = "super_finale"
)

// Phase identifies the current game loop stage.
type Phase string

const (
	PhaseBetting   Phase = "betting"
	PhaseReveal    Phase = "reveal"
	PhaseMatchOver Phase = "match_over"
)

// PlayerType identifies a seated actor's identity class.
type PlayerType string

const (
	PlayerTypeUser  PlayerType = "user"
	PlayerTypeGuest PlayerType = "guest"
	PlayerTypeBot   PlayerType = "bot"
)

// AIDifficulty scales bot betting discipline and virtual ELO.
type AIDifficulty string

const (
	AIEasy   AIDifficulty = "easy"
	AIMedium AIDifficulty = "medium"
	AIHard   AIDifficulty = "hard"
)

// ParseAIDifficulty normalizes AI difficulty strings.
func ParseAIDifficulty(raw string) AIDifficulty {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "easy":
		return AIEasy
	case "hard":
		return AIHard
	default:
		return AIMedium
	}
}

// ActionType enumerates valid player actions on POST /api/minigames/baucua/rooms/{code}/action.
type ActionType string

const (
	ActionBet         ActionType = "bet"
	ActionClearBets   ActionType = "clear_bets"
	ActionRepeatBets  ActionType = "repeat_bets"
	ActionUseCharm    ActionType = "use_charm"
	ActionLockBets    ActionType = "lock_bets"
	ActionShakeReveal ActionType = "shake_reveal"
	ActionNextRound   ActionType = "next_round"
	ActionSendEmote   ActionType = "send_emote"
)

// ActionPayload carries one validated client action into GameState.ApplyAction.
type ActionPayload struct {
	Type    ActionType `json:"type"`
	Face    Face       `json:"face,omitempty"`
	Amount  int        `json:"amount,omitempty"`
	Charm   CharmType  `json:"charm,omitempty"`
	EmoteID string     `json:"emoteId,omitempty"`
}

// PlayerConfig supplies initial player setup for NewGame.
type PlayerConfig struct {
	ID            string
	SeatIndex     int
	PlayerType    PlayerType
	DisplayName   string
	Username      string
	AvatarURL     string
	AvatarSeed    string
	IsBot         bool
	BotDifficulty AIDifficulty
	BotStyle      string
	CurrentELO    int
}

// PlayerState holds one player's authoritative state across the match.
type PlayerState struct {
	ID            string            `json:"id"`
	SeatIndex     int               `json:"seatIndex"`
	PlayerType    PlayerType        `json:"playerType"`
	DisplayName   string            `json:"displayName"`
	Username      string            `json:"username,omitempty"`
	AvatarURL     string            `json:"avatarUrl,omitempty"`
	AvatarSeed    string            `json:"avatarSeed,omitempty"`
	IsBot         bool              `json:"isBot"`
	BotDifficulty AIDifficulty      `json:"botDifficulty,omitempty"`
	BotStyle      string            `json:"botStyle,omitempty"`
	CurrentELO    int               `json:"currentElo"`
	Coins         int               `json:"coins"`
	StartingCoins int               `json:"startingCoins"`
	RescuesUsed   int               `json:"rescuesUsed"`
	Bets          map[Face]int      `json:"bets"`
	LastRoundBets map[Face]int      `json:"lastRoundBets,omitempty"`
	Locked        bool              `json:"locked"`
	ActiveCharm   CharmType         `json:"activeCharm,omitempty"`
	CharmFace     Face              `json:"charmFace,omitempty"`
	CharmsLeft    map[CharmType]int `json:"charmsLeft"`
	RoundStreak   int               `json:"roundStreak"`
	BestStreak    int               `json:"bestStreak"`
	RoundsWon     int               `json:"roundsWon"`
	TripleHits    int               `json:"tripleHits"`
	JackpotsWon   int               `json:"jackpotsWon"`
	DealerWins    int               `json:"dealerWins"`
	BestRoundGain int               `json:"bestRoundGain"`
	LastRoundNet  int               `json:"lastRoundNet"`
}

// PlayerRoundSettlement records one player's detailed round settlement breakdown.
type PlayerRoundSettlement struct {
	PlayerID         string    `json:"playerId"`
	DisplayName      string    `json:"displayName"`
	IsDealer         bool      `json:"isDealer"`
	TotalBet         int       `json:"totalBet"`
	Returned         int       `json:"returned"`
	NetDelta         int       `json:"netDelta"`
	CoinsAfter       int       `json:"coinsAfter"`
	CharmUsed        CharmType `json:"charmUsed,omitempty"`
	StreakBonus      int       `json:"streakBonus"`
	RedEnvelopeBonus int       `json:"redEnvelopeBonus"`
	JackpotShare     int       `json:"jackpotShare"`
	ShieldRefund     int       `json:"shieldRefund"`
	TripleHit        bool      `json:"tripleHit"`
	StreakAfter      int       `json:"streakAfter"`
}

// RoundRecord captures one completed round's rolled dice, event, jackpot, and settlements.
type RoundRecord struct {
	Round            int                     `json:"round"`
	Dice             [3]Face                 `json:"dice"`
	IsTriple         bool                    `json:"isTriple"`
	LuckyMascot      Face                    `json:"luckyMascot"`
	Event            RoundEvent              `json:"event"`
	DealerSeat       int                     `json:"dealerSeat"`
	JackpotPotBefore int                     `json:"jackpotPotBefore"`
	JackpotPotAfter  int                     `json:"jackpotPotAfter"`
	JackpotTriggered bool                    `json:"jackpotTriggered"`
	Settlements      []PlayerRoundSettlement `json:"settlements"`
}

// FinalStanding is one player's authoritative end-of-match ranking row.
type FinalStanding struct {
	PlayerID      string     `json:"playerId"`
	SeatIndex     int        `json:"seatIndex"`
	PlayerType    PlayerType `json:"playerType"`
	DisplayName   string     `json:"displayName"`
	IsBot         bool       `json:"isBot"`
	Placement     int        `json:"placement"`
	FinalCoins    int        `json:"finalCoins"`
	StartingCoins int        `json:"startingCoins"`
	RescuesUsed   int        `json:"rescuesUsed"`
	NetProfit     int        `json:"netProfit"`
	RoundsWon     int        `json:"roundsWon"`
	TripleHits    int        `json:"tripleHits"`
	JackpotsWon   int        `json:"jackpotsWon"`
	DealerWins    int        `json:"dealerWins"`
	BestRoundGain int        `json:"bestRoundGain"`
	EloBefore     int        `json:"eloBefore"`
	EloAfter      int        `json:"eloAfter"`
	EloDelta      int        `json:"eloDelta"`
}

// EmoteEvent captures the most recent in-match quick emote.
type EmoteEvent struct {
	Seq         int64  `json:"seq"`
	ActorID     string `json:"actorId"`
	DisplayName string `json:"displayName"`
	EmoteID     string `json:"emoteId"`
	TimestampMs int64  `json:"timestampMs"`
}

// GameState is the complete authoritative Bau Cua match state.
type GameState struct {
	MatchID        string          `json:"matchId"`
	Mode           Mode            `json:"mode"`
	Spec           ModeSpec        `json:"spec"`
	Phase          Phase           `json:"phase"`
	Round          int             `json:"round"`
	TotalRounds    int             `json:"totalRounds"`
	MaxBetForRound int             `json:"maxBetForRound"`
	LuckyMascot    Face            `json:"luckyMascot"`
	Event          RoundEvent      `json:"event"`
	DealerSeat     int             `json:"dealerSeat"`
	JackpotPot     int             `json:"jackpotPot"`
	CurrentDice    [3]Face         `json:"currentDice"`
	HasRolled      bool            `json:"hasRolled"`
	Players        []PlayerState   `json:"players"`
	RollHistory    []RoundRecord   `json:"rollHistory"`
	LastRound      *RoundRecord    `json:"lastRound,omitempty"`
	FinalStandings []FinalStanding `json:"finalStandings,omitempty"`
	WinnerID       string          `json:"winnerId,omitempty"`
	LastEmote      *EmoteEvent     `json:"lastEmote,omitempty"`
	Seed           int64           `json:"-"`
	rngState       uint64
	emoteSeq       int64
}

var (
	ErrInvalidAction   = errors.New("hành động không hợp lệ")
	ErrInvalidPhase    = errors.New("không thể thực hiện ở giai đoạn hiện tại")
	ErrGameAlreadyOver = errors.New("ván đấu đã kết thúc")
	ErrNotSeated       = errors.New("người chơi không có mặt trong ván đấu")
	ErrInvalidBet      = errors.New("mức đặt cược không hợp lệ")
	ErrDealerCannotBet = errors.New("nhà cái không được đặt cược trong lượt làm cái")
	ErrAlreadyLocked   = errors.New("bạn đã chốt cược cho lượt này")
	ErrCharmDisabled   = errors.New("chế độ này không bật thẻ phép Tết")
	ErrCharmExhausted  = errors.New("bạn đã hết lượt dùng thẻ phép này")
)
