// Package skygarden implements the server-authoritative deterministic simulation engine
// for mini-game #8 "Vuon May" (Sky Garden) 2.0: 10 cloud tiers (80 plots, 3 decor pads/floor),
// 36 plants (24 base + 12 hybrids with rarity tiers), 16 magic pots (+0..+10 enhancement with
// pity & 4 elemental gems), 8 cloud machines (24 products), 8 evolvable guardian pets,
// 8 placeable cloud decors, 8 consumable boosters, 6 global weathers, 4 mutations (incl. prism),
// 18 campaign stages (6 chapters + star chests), 6 daily quests + 3 daily chests, 7-day streak,
// 30-tier Garden Pass, 24 achievements, 4 visiting sky merchants, Airship orders, Dynamic Sky Market
// with Hot Deals, NPC & online neighbor interactions, and multiplayer rooms.
package skygarden

import "errors"

const (
	ContractVersion      = "skygarden-v2"
	SchemaVersionV2      = 2
	GameSlug             = "skygarden"
	NumTiers             = 10
	PlotsPerTier         = 8
	TotalPlots           = NumTiers * PlotsPerTier // 80
	LegacyTotalPlots     = 48                      // 6 * 8 (v1)
	DecorsPerTier        = 3
	ProgressMax          = 10000
	WeatherCycleSec      = 180
	MarketEpochSec       = 300
	VisitorEpochSec      = 1800
	HybridCraftSec       = 45
	MaxPotLevel          = 10
	MaxPetStage          = 3
	MaxGardenPassTier    = 30
	MaxActionLog         = 64
	MaxRoomEvents        = 80
	MinRoomPlayers       = 2
	MaxRoomPlayers       = 4
	DefaultMatchSec      = 180
	FestivalScale        = 12
	CoopGoalScore        = 14000
	DefaultELO           = 1200
	MinELO               = 100
	MaxEloDelta          = 60
	WateredSpeedBps      = 2000
	BugPenaltyBps        = 3500
	CrowPenaltyBps       = 5000
	MinEffSpeedBps       = 4000
	MarketMinMultBps     = 7000
	MarketMaxMultBps     = 15500
	MarketHotDealMultBps = 18000
	StartingGold         = 500
	StartingStarDust     = 15
	StartingGems         = 20
)

// Mode identifies the playable Sky Garden game modes.
type Mode string

const (
	ModeZenGarden       Mode = "zen_garden"
	ModeHarvestFestival Mode = "harvest_festival"
	ModeCoopBeanstalk   Mode = "coop_beanstalk"
)

// IsValidMode reports whether m is a supported Sky Garden mode.
func IsValidMode(m Mode) bool {
	return m == ModeZenGarden || m == ModeHarvestFestival || m == ModeCoopBeanstalk
}

// ParseMode normalizes a mode string, defaulting to harvest_festival for rooms or zen_garden when empty.
func ParseMode(raw string, defaultMode Mode) Mode {
	switch Mode(raw) {
	case ModeZenGarden:
		return ModeZenGarden
	case ModeHarvestFestival:
		return ModeHarvestFestival
	case ModeCoopBeanstalk:
		return ModeCoopBeanstalk
	default:
		if IsValidMode(defaultMode) {
			return defaultMode
		}
		return ModeHarvestFestival
	}
}

// AIDifficulty controls bot speed and decision priority in solo/mixed rooms.
type AIDifficulty string

const (
	AIEasy   AIDifficulty = "easy"
	AIMedium AIDifficulty = "medium"
	AIHard   AIDifficulty = "hard"
)

// ParseAIDifficulty normalizes a bot difficulty string.
func ParseAIDifficulty(raw string) AIDifficulty {
	switch AIDifficulty(raw) {
	case AIEasy:
		return AIEasy
	case AIHard:
		return AIHard
	default:
		return AIMedium
	}
}

// PlayerType distinguishes registered users, signed guests, and AI bots.
type PlayerType string

const (
	PlayerTypeUser  PlayerType = "user"
	PlayerTypeGuest PlayerType = "guest"
	PlayerTypeBot   PlayerType = "bot"
)

// WeatherID identifies the 6 deterministic global weather states.
type WeatherID string

const (
	WeatherSunny        WeatherID = "sunny"
	WeatherRainy        WeatherID = "rainy"
	WeatherSakuraBreeze WeatherID = "sakura_breeze"
	WeatherCrystalMist  WeatherID = "crystal_mist"
	WeatherMeteorShower WeatherID = "meteor_shower"
	WeatherAuroraStorm  WeatherID = "aurora_storm"
)

// WeatherSpec describes deterministic gameplay modifiers for a weather state.
type WeatherSpec struct {
	ID          WeatherID `json:"id"`
	NameVi      string    `json:"nameVi"`
	SpeedBps    int       `json:"speedBps"`
	PestBps     int       `json:"pestBps"`
	MutBonusBps int       `json:"mutBonusBps"`
	XPBonusBps  int       `json:"xpBonusBps,omitempty"`
	AutoWater   bool      `json:"autoWater"`
}

// MutationTier identifies crop mutation rarities.
type MutationTier string

const (
	MutationNone    MutationTier = "none"
	MutationGolden  MutationTier = "golden"
	MutationCrystal MutationTier = "crystal"
	MutationNebula  MutationTier = "nebula"
	MutationPrism   MutationTier = "prism"
)

// PestType identifies garden pest hazards.
type PestType string

const (
	PestNone PestType = "none"
	PestBug  PestType = "bug"
	PestCrow PestType = "crow"
)

// PlantFamily groups the 36 plants across 8 elemental families.
type PlantFamily string

const (
	FamilySun    PlantFamily = "sun"
	FamilyAqua   PlantFamily = "aqua"
	FamilyFrost  PlantFamily = "frost"
	FamilyEmber  PlantFamily = "ember"
	FamilyWind   PlantFamily = "wind"
	FamilyCosmic PlantFamily = "cosmic"
	FamilyStorm  PlantFamily = "storm"
	FamilyAurora PlantFamily = "aurora"
)

// PlantRarity classifies plant rarity tiers for UI frames and rewards.
type PlantRarity string

const (
	RarityCommon    PlantRarity = "common"
	RarityUncommon  PlantRarity = "uncommon"
	RarityRare      PlantRarity = "rare"
	RarityEpic      PlantRarity = "epic"
	RarityLegendary PlantRarity = "legendary"
	RarityMythic    PlantRarity = "mythic"
)

// TierSpec describes one of the 10 cloud floors and its floor-wide passive buff.
type TierSpec struct {
	Index            int    `json:"index"`
	NameVi           string `json:"nameVi"`
	SkyTheme         string `json:"skyTheme"`
	UnlockLevel      int    `json:"unlockLevel"`
	UnlockGold       int    `json:"unlockGold"`
	UnlockStars      int    `json:"unlockStars"`
	SpeedBps         int    `json:"speedBps,omitempty"`
	MutBps           int    `json:"mutBps,omitempty"`
	PestDefBps       int    `json:"pestDefBps,omitempty"`
	GoldBonusBps     int    `json:"goldBonusBps,omitempty"`
	XPBonusBps       int    `json:"xpBonusBps,omitempty"`
	BonusDustHarvest int    `json:"bonusDustHarvest,omitempty"`
	AutoWaterOnStorm bool   `json:"autoWaterOnStorm,omitempty"`
	PassiveDescVi    string `json:"passiveDescVi"`
}

// PlantSpec describes one of the 36 plants (24 base + 12 secret hybrids).
type PlantSpec struct {
	ID         string      `json:"id"`
	NameVi     string      `json:"nameVi"`
	Family     PlantFamily `json:"family"`
	Rarity     PlantRarity `json:"rarity"`
	Tier       int         `json:"tier"`
	SeedCost   int         `json:"seedCost"`
	BaseSell   int         `json:"baseSell"`
	GrowthSec  int         `json:"growthSec"`
	XP         int         `json:"xp"`
	BaseMutBps int         `json:"baseMutBps"`
	IsHybrid   bool        `json:"isHybrid"`
	ParentA    string      `json:"parentA,omitempty"`
	ParentB    string      `json:"parentB,omitempty"`
}

// PotSpec describes one of the 16 magic pots across 6 tiers.
type PotSpec struct {
	ID           string `json:"id"`
	NameVi       string `json:"nameVi"`
	Tier         int    `json:"tier"`
	Cost         int    `json:"cost"`
	SpeedBps     int    `json:"speedBps"`
	MutBps       int    `json:"mutBps"`
	PestDefBps   int    `json:"pestDefBps"`
	StealDefBps  int    `json:"stealDefBps"`
	GoldBonusBps int    `json:"goldBonusBps,omitempty"`
	XPBonusBps   int    `json:"xpBonusBps,omitempty"`
}

// GemSpec describes one of the 4 elemental pot gems.
type GemSpec struct {
	ID          string `json:"id"`
	NameVi      string `json:"nameVi"`
	CostGold    int    `json:"costGold"`
	CostGems    int    `json:"costGems"`
	SpeedBps    int    `json:"speedBps"`
	MutBps      int    `json:"mutBps"`
	PestDefBps  int    `json:"pestDefBps"`
	StealDefBps int    `json:"stealDefBps"`
}

// MachineSpec describes one of the 8 cloud processing machines.
type MachineSpec struct {
	ID     string `json:"id"`
	NameVi string `json:"nameVi"`
	Cost   int    `json:"cost"`
	Tier   int    `json:"tier"`
}

// ProductSpec describes one of the 24 crafted machine products.
type ProductSpec struct {
	ID          string         `json:"id"`
	NameVi      string         `json:"nameVi"`
	MachineID   string         `json:"machineId"`
	Ingredients map[string]int `json:"ingredients"`
	CraftSec    int            `json:"craftSec"`
	BaseSell    int            `json:"baseSell"`
	XP          int            `json:"xp"`
}

// PetSpec describes one of the 8 evolvable guardian pets (stage 1..3).
type PetSpec struct {
	ID              string `json:"id"`
	NameVi          string `json:"nameVi"`
	UnlockCost      int    `json:"unlockCost"`
	EvolveCosts     [2]int `json:"evolveCosts"` // stage 1->2, 2->3
	SpeedBps        [3]int `json:"speedBps"`
	MutBps          [3]int `json:"mutBps"`
	PestDefBps      [3]int `json:"pestDefBps"`
	StealDefBps     [3]int `json:"stealDefBps"`
	GoldBonusBps    [3]int `json:"goldBonusBps,omitempty"`
	XPBonusBps      [3]int `json:"xpBonusBps,omitempty"`
	AutoWaterPlots  [3]int `json:"autoWaterPlots,omitempty"`
	PestRewardBps   int    `json:"pestRewardBps"`
	AirshipBonusBps int    `json:"airshipBonusBps"`
}

// DecorSpec describes one of the 8 placeable cloud decors with floor or global buffs.
type DecorSpec struct {
	ID               string `json:"id"`
	NameVi           string `json:"nameVi"`
	Cost             int    `json:"cost"`
	Scope            string `json:"scope"` // "floor" | "global"
	SpeedBps         int    `json:"speedBps,omitempty"`
	WaterBonusBps    int    `json:"waterBonusBps,omitempty"`
	GoldBonusBps     int    `json:"goldBonusBps,omitempty"`
	XPBonusBps       int    `json:"xpBonusBps,omitempty"`
	MutBps           int    `json:"mutBps,omitempty"`
	PestDefBps       int    `json:"pestDefBps,omitempty"`
	StealDefBps      int    `json:"stealDefBps,omitempty"`
	BonusDustHarvest int    `json:"bonusDustHarvest,omitempty"`
	AirshipBonusBps  int    `json:"airshipBonusBps,omitempty"`
}

// BoosterSpec describes one of the 8 consumable boosters.
type BoosterSpec struct {
	ID         string `json:"id"`
	NameVi     string `json:"nameVi"`
	CostGold   int    `json:"costGold"`
	CostGems   int    `json:"costGems,omitempty"`
	TargetKind string `json:"targetKind"` // "plot" | "global"
}

// CampaignStageSpec describes one of the 18 playable campaign stages (6 chapters x 3 stages).
type CampaignStageSpec struct {
	ID                string    `json:"id"`
	Chapter           int       `json:"chapter"`
	Index             int       `json:"index"` // 1..18
	TitleVi           string    `json:"titleVi"`
	HostNPC           string    `json:"hostNpc"`
	IsBoss            bool      `json:"isBoss,omitempty"`
	TimeScale         int       `json:"timeScale"`
	DurationSec       int       `json:"durationSec"`
	WeatherHint       WeatherID `json:"weatherHint"`
	FirstClearGold    int       `json:"firstClearGold"`
	FirstClearDust    int       `json:"firstClearDust"`
	FirstClearGems    int       `json:"firstClearGems,omitempty"`
	MasteryRewardKind string    `json:"masteryRewardKind"` // "booster" | "pot" | "decor" | "pet"
	MasteryRewardID   string    `json:"masteryRewardId"`
	MasteryRewardQty  int       `json:"masteryRewardQty"`
}

// ChapterChestSpec describes one of the 6 campaign star milestone chests.
type ChapterChestSpec struct {
	ID            string `json:"id"`
	Chapter       int    `json:"chapter"`
	StarsRequired int    `json:"starsRequired"`
	RewardGold    int    `json:"rewardGold"`
	RewardDust    int    `json:"rewardStarDust"`
	RewardGems    int    `json:"rewardGems"`
	BoosterID     string `json:"boosterId,omitempty"`
	BoosterQty    int    `json:"boosterQty,omitempty"`
}

// DailyChestSpec describes one of the 3 daily quest milestone chests (2, 4, 6 completed).
type DailyChestSpec struct {
	ID            string `json:"id"`
	RequiredCount int    `json:"requiredCount"`
	RewardGold    int    `json:"rewardGold"`
	RewardDust    int    `json:"rewardStarDust"`
	RewardGems    int    `json:"rewardGems"`
	BoosterID     string `json:"boosterId,omitempty"`
	BoosterQty    int    `json:"boosterQty,omitempty"`
	MasteryPoints int    `json:"masteryPoints"`
}

// StreakRewardSpec describes one day (1..7) of the 7-day login streak calendar.
type StreakRewardSpec struct {
	Day        int    `json:"day"`
	RewardGold int    `json:"rewardGold,omitempty"`
	RewardDust int    `json:"rewardStarDust,omitempty"`
	RewardGems int    `json:"rewardGems,omitempty"`
	BoosterID  string `json:"boosterId,omitempty"`
	BoosterQty int    `json:"boosterQty,omitempty"`
	DecorID    string `json:"decorId,omitempty"`
}

// GardenPassTierSpec describes one of the 30 free Garden Pass progression tiers.
type GardenPassTierSpec struct {
	Tier           int    `json:"tier"`
	PointsRequired int    `json:"pointsRequired"`
	RewardGold     int    `json:"rewardGold,omitempty"`
	RewardDust     int    `json:"rewardStarDust,omitempty"`
	RewardGems     int    `json:"rewardGems,omitempty"`
	RewardKind     string `json:"rewardKind,omitempty"` // "booster" | "pot" | "decor"
	RewardItemID   string `json:"rewardItemId,omitempty"`
	RewardItemQty  int    `json:"rewardItemQty,omitempty"`
}

// AlmanacMilestoneSpec describes one claimable discovery milestone (legacy 8).
type AlmanacMilestoneSpec struct {
	ID         string `json:"id"`
	LabelVi    string `json:"labelVi"`
	Kind       string `json:"kind"` // "plants" | "hybrids" | "products" | "mutations"
	Target     int    `json:"target"`
	RewardGold int    `json:"rewardGold"`
	RewardDust int    `json:"rewardStarDust"`
	RewardGems int    `json:"rewardGems"`
	RewardXP   int    `json:"rewardXp"`
}

// AchievementSpec describes one of the 24 claimable lifetime achievements (incl. legacy 8).
type AchievementSpec struct {
	ID         string `json:"id"`
	Category   string `json:"category"` // "collection" | "farm" | "campaign" | "social"
	LabelVi    string `json:"labelVi"`
	Kind       string `json:"kind"`
	Target     int    `json:"target"`
	RewardGold int    `json:"rewardGold"`
	RewardDust int    `json:"rewardStarDust"`
	RewardGems int    `json:"rewardGems"`
	RewardXP   int    `json:"rewardXp"`
}

// VisitorOfferSpec describes one trade deal offered by a Visiting Sky Merchant.
type VisitorOfferSpec struct {
	OfferIndex int    `json:"offerIndex"`
	LabelVi    string `json:"labelVi"`
	CostKind   string `json:"costKind"` // "gold" | "dust" | "gems"
	CostAmount int    `json:"costAmount"`
	RewardKind string `json:"rewardKind"` // "booster" | "pot" | "decor" | "gems" | "gold"
	RewardID   string `json:"rewardId,omitempty"`
	RewardQty  int    `json:"rewardQty"`
	BonusDust  int    `json:"bonusStarDust,omitempty"`
}

// VisitorSpec describes one of the 4 Visiting Sky Merchants rotating every 30 minutes.
type VisitorSpec struct {
	ID     string             `json:"id"`
	NameVi string             `json:"nameVi"`
	Offers []VisitorOfferSpec `json:"offers"`
}

// PlotState represents one of the 80 cloud garden plots.
type PlotState struct {
	PlotIndex   int          `json:"plotIndex"`
	PotID       string       `json:"potId,omitempty"`
	PotLevel    int          `json:"potLevel"`
	PotPityBps  int          `json:"potPityBps"`
	GemID       string       `json:"gemId,omitempty"`
	PlantID     string       `json:"plantId,omitempty"`
	PlantSeq    int          `json:"plantSeq"`
	Progress    int          `json:"progress"` // 0..10000
	ProgressRem int64        `json:"progressRem"`
	Watered     bool         `json:"watered"`
	Mutation    MutationTier `json:"mutation"`
	Pest        PestType     `json:"pest"`
	StealLocked bool         `json:"stealLocked"`
	StolenCount int          `json:"stolenCount"`
	BoostFert   bool         `json:"boostFert,omitempty"`
	BoostMut    bool         `json:"boostMut,omitempty"`
}

// ActiveBuffsState tracks timed global booster buffs and enhance charges.
type ActiveBuffsState struct {
	PestWardUntilSec        int64     `json:"pestWardUntilSec,omitempty"`
	WeatherOverrideID       WeatherID `json:"weatherOverrideId,omitempty"`
	WeatherOverrideUntilSec int64     `json:"weatherOverrideUntilSec,omitempty"`
	LuckyEnhanceCharges     int       `json:"luckyEnhanceCharges,omitempty"`
}

// CampaignProgressState tracks player progress across the 18 campaign stages and 6 star chests.
type CampaignProgressState struct {
	StarsByStage         map[string]int  `json:"starsByStage"`
	BestScoreByStage     map[string]int  `json:"bestScoreByStage"`
	ClaimedChapterChests map[string]bool `json:"claimedChapterChests"`
}

// StreakState tracks the 7-day login streak cycle.
type StreakState struct {
	Day             int   `json:"day"`
	LastClaimDayKey int64 `json:"lastClaimDayKey"`
}

// GardenPassState tracks free 30-tier Garden Pass mastery points and claimed tiers.
type GardenPassState struct {
	Points       int          `json:"points"`
	ClaimedTiers map[int]bool `json:"claimedTiers"`
}

// MachineState tracks one owned cloud machine and its active/completed craft job.
type MachineState struct {
	MachineID      string `json:"machineId"`
	Owned          bool   `json:"owned"`
	ActiveRecipeID string `json:"activeRecipeId,omitempty"`
	RemainingSec   int64  `json:"remainingSec"`
	ReadyOutputID  string `json:"readyOutputId,omitempty"`
}

// HybridBenchState tracks cross-pollination breeding progress.
type HybridBenchState struct {
	ActiveHybridID string `json:"activeHybridId,omitempty"`
	ParentA        string `json:"parentA,omitempty"`
	ParentB        string `json:"parentB,omitempty"`
	RemainingSec   int64  `json:"remainingSec"`
	ReadyHybridID  string `json:"readyHybridId,omitempty"`
}

// AirshipCrate represents one deliverable item slot on the current airship.
type AirshipCrate struct {
	CrateIndex int    `json:"crateIndex"`
	ItemID     string `json:"itemId"`
	ItemKind   string `json:"itemKind"` // "crop" | "product"
	Quantity   int    `json:"quantity"`
	RewardGold int    `json:"rewardGold"`
	RewardXP   int    `json:"rewardXp"`
	RewardDust int    `json:"rewardStarDust"`
	Fulfilled  bool   `json:"fulfilled"`
}

// AirshipOrder tracks the active 3-crate sky airship delivery order.
type AirshipOrder struct {
	OrderSeq        int            `json:"orderSeq"`
	Crates          []AirshipCrate `json:"crates"`
	GrandRewardGold int            `json:"grandRewardGold"`
	GrandRewardDust int            `json:"grandRewardStarDust"`
	GrandRewardGems int            `json:"grandRewardGems"`
	GrandRewardXP   int            `json:"grandRewardXp"`
}

// PetState tracks ownership and stage (1..3) for one guardian pet.
type PetState struct {
	PetID    string `json:"petId"`
	Unlocked bool   `json:"unlocked"`
	Stage    int    `json:"stage"` // 0 if locked, 1..3 when unlocked
}

// DailyQuestState tracks one daily quest progress item.
type DailyQuestState struct {
	ID         string `json:"id"`
	LabelVi    string `json:"labelVi"`
	Progress   int    `json:"progress"`
	Target     int    `json:"target"`
	RewardGold int    `json:"rewardGold"`
	RewardDust int    `json:"rewardStarDust"`
	RewardGems int    `json:"rewardGems"`
	Claimed    bool   `json:"claimed"`
}

// GardenStats aggregates lifetime counters used for ProsperityScore and leaderboards.
type GardenStats struct {
	TotalHarvests    int `json:"totalHarvests"`
	RareHarvests     int `json:"rareHarvests"`
	HybridsBred      int `json:"hybridsBred"`
	ProductsCrafted  int `json:"productsCrafted"`
	AirshipsLaunched int `json:"airshipsLaunched"`
	PestsCleared     int `json:"pestsCleared"`
	NeighborsHelped  int `json:"neighborsHelped"`
	StealsSucceeded  int `json:"stealsSucceeded"`
	PeakPotLevel     int `json:"peakPotLevel"`
	TotalGoldEarned  int `json:"totalGoldEarned"`
}

// GardenState is the complete authoritative state for one player's Sky Garden.
type GardenState struct {
	SchemaVersion            int                      `json:"schemaVersion,omitempty"`
	OwnerID                  string                   `json:"ownerId"`
	OwnerName                string                   `json:"ownerName"`
	Mode                     Mode                     `json:"mode"`
	GardenSeed               uint32                   `json:"gardenSeed"`
	TimeScale                int                      `json:"timeScale"`
	LastTickSec              int64                    `json:"lastTickSec"`
	ActionSeq                int                      `json:"actionSeq"`
	PlantCounter             int                      `json:"plantCounter"`
	Weather                  WeatherSpec              `json:"weather"`
	MarketEpoch              int64                    `json:"marketEpoch"`
	Gold                     int                      `json:"gold"`
	StarDust                 int                      `json:"starDust"`
	Gems                     int                      `json:"gems"`
	Level                    int                      `json:"level"`
	XP                       int                      `json:"xp"`
	NextLevelXP              int                      `json:"nextLevelXp"`
	UnlockedTiers            int                      `json:"unlockedTiers"` // 1..10
	Plots                    []PlotState              `json:"plots"`         // len 80
	Seeds                    map[string]int           `json:"seeds"`
	Crops                    map[string]int           `json:"crops"`
	RareCrops                map[string]int           `json:"rareCrops"` // key: plantId:mutation
	SparePots                map[string]int           `json:"sparePots"`
	GemsBag                  map[string]int           `json:"gemsBag"`
	Products                 map[string]int           `json:"products"`
	Machines                 map[string]*MachineState `json:"machines"`
	HybridBench              HybridBenchState         `json:"hybridBench"`
	Airship                  AirshipOrder             `json:"airship"`
	Pets                     map[string]*PetState     `json:"pets"`
	ActivePetID              string                   `json:"activePetId"`
	DiscoveredPlants         map[string]bool          `json:"discoveredPlants"`
	DiscoveredMutations      map[string]bool          `json:"discoveredMutations"`
	DiscoveredProducts       map[string]bool          `json:"discoveredProducts"`
	ClaimedAlmanacMilestones map[string]bool          `json:"claimedAlmanacMilestones"`
	DailyDayKey              int64                    `json:"dailyDayKey"`
	DailyQuests              []DailyQuestState        `json:"dailyQuests"`
	Stats                    GardenStats              `json:"stats"`
	ProsperityScore          int                      `json:"prosperityScore"`
	AppliedActionIDs         []string                 `json:"appliedActionIds,omitempty"`

	// Additive v2.0 extension fields (all omitempty for seamless v1->v2 migration).
	DecorsBag           map[string]int         `json:"decorsBag,omitempty"`
	FloorDecors         map[int][]string       `json:"floorDecors,omitempty"`
	BoostersBag         map[string]int         `json:"boostersBag,omitempty"`
	ActiveBuffs         *ActiveBuffsState      `json:"activeBuffs,omitempty"`
	Campaign            *CampaignProgressState `json:"campaign,omitempty"`
	Streak              *StreakState           `json:"streak,omitempty"`
	GardenPass          *GardenPassState       `json:"gardenPass,omitempty"`
	AchievementsClaimed map[string]bool        `json:"achievementsClaimed,omitempty"`
	DailyChestsClaimed  map[string]bool        `json:"dailyChestsClaimed,omitempty"`
	VisitorClaims       map[string]bool        `json:"visitorClaims,omitempty"`
}

// GardenActionPayload is the unified client request payload for /garden/action and /rooms/{id}/action.
type GardenActionPayload struct {
	ActionID      string `json:"actionId,omitempty"`
	Type          string `json:"type"`
	PlotIndex     *int   `json:"plotIndex,omitempty"`
	PlotIndices   []int  `json:"plotIndices,omitempty"`
	TierIndex     *int   `json:"tierIndex,omitempty"`
	ItemID        string `json:"itemId,omitempty"`
	ItemKind      string `json:"itemKind,omitempty"` // "seed" | "pot" | "gem" | "decor" | "booster" | "crop" | "rare_crop" | "product"
	Quantity      int    `json:"quantity,omitempty"`
	PotID         string `json:"potId,omitempty"`
	GemID         string `json:"gemId,omitempty"`
	PlantID       string `json:"plantId,omitempty"`
	ParentA       string `json:"parentA,omitempty"`
	ParentB       string `json:"parentB,omitempty"`
	MachineID     string `json:"machineId,omitempty"`
	RecipeID      string `json:"recipeId,omitempty"`
	CrateIndex    *int   `json:"crateIndex,omitempty"`
	PetID         string `json:"petId,omitempty"`
	QuestID       string `json:"questId,omitempty"`
	Milestone     string `json:"milestoneId,omitempty"`
	Mutation      string `json:"mutation,omitempty"`
	DecorID       string `json:"decorId,omitempty"`
	DecorSlot     *int   `json:"decorSlot,omitempty"`
	BoosterID     string `json:"boosterId,omitempty"`
	StageID       string `json:"stageId,omitempty"`
	Stars         int    `json:"stars,omitempty"`
	Score         int    `json:"score,omitempty"`
	PassTier      *int   `json:"passTier,omitempty"`
	ChapterID     string `json:"chapterId,omitempty"`
	AchievementID string `json:"achievementId,omitempty"`
	ChestID       string `json:"chestId,omitempty"`
	OfferIndex    *int   `json:"offerIndex,omitempty"`
	// AtSec is when the player really acted. Clients send it for actions made while disconnected.
	AtSec int64 `json:"atSec,omitempty"`
}

// GardenActionResult summarizes the outcome of one applied action.
type GardenActionResult struct {
	Deduplicated bool   `json:"deduplicated,omitempty"`
	ActionType   string `json:"actionType"`
	MessageVi    string `json:"messageVi"`
	GoldDelta    int    `json:"goldDelta,omitempty"`
	DustDelta    int    `json:"starDustDelta,omitempty"`
	GemsDelta    int    `json:"gemsDelta,omitempty"`
	XPDelta      int    `json:"xpDelta,omitempty"`
	Success      bool   `json:"success"`
}

// NeighborSummary describes an NPC or online neighbor in GET /neighbors.
type NeighborSummary struct {
	TargetID        string `json:"targetId"`
	DisplayName     string `json:"displayName"`
	IsNPC           bool   `json:"isNpc"`
	AvatarSeed      string `json:"avatarSeed,omitempty"`
	Level           int    `json:"level"`
	UnlockedTiers   int    `json:"unlockedTiers"`
	ProsperityScore int    `json:"prosperityScore"`
	RipePlots       int    `json:"ripePlots"`
	PestPlots       int    `json:"pestPlots"`
	UnwateredPlots  int    `json:"unwateredPlots"`
	ActivePetID     string `json:"activePetId,omitempty"`
}

// NeighborInteractPayload represents POST /neighbors/{targetId}/interact.
type NeighborInteractPayload struct {
	ActionID  string `json:"actionId,omitempty"`
	Action    string `json:"action"` // "water" | "clear_pest" | "steal"
	PlotIndex int    `json:"plotIndex"`
}

// NeighborInteractResult summarizes one neighbor interaction outcome.
type NeighborInteractResult struct {
	Deduplicated bool   `json:"deduplicated,omitempty"`
	Action       string `json:"action"`
	PlotIndex    int    `json:"plotIndex"`
	Success      bool   `json:"success"`
	Caught       bool   `json:"caught,omitempty"`
	StolenItemID string `json:"stolenItemId,omitempty"`
	GoldEarned   int    `json:"goldEarned,omitempty"`
	DustEarned   int    `json:"starDustEarned,omitempty"`
	XPEarned     int    `json:"xpEarned,omitempty"`
	MessageVi    string `json:"messageVi"`
}

// Sentinel errors returned by the Sky Garden engine.
var (
	ErrInvalidAction      = errors.New("hành động Vườn Mây không hợp lệ")
	ErrInvalidPlot        = errors.New("ô trồng không hợp lệ hoặc tầng mây chưa mở khóa")
	ErrInvalidItem        = errors.New("vật phẩm không hợp lệ")
	ErrInsufficientFunds  = errors.New("không đủ tài nguyên để thực hiện")
	ErrInsufficientItems  = errors.New("không đủ số lượng vật phẩm trong kho")
	ErrPlotOccupied       = errors.New("ô này đã có cây đang trồng")
	ErrPlotEmpty          = errors.New("ô này chưa có cây")
	ErrPotRequired        = errors.New("cần đặt chậu trước khi trồng cây")
	ErrNotRipe            = errors.New("cây chưa chín để thu hoạch")
	ErrMaxLevelReached    = errors.New("đã đạt cấp độ tối đa")
	ErrMachineBusy        = errors.New("máy chế biến đang bận hoặc có thành phẩm chờ nhận")
	ErrMachineNotOwned    = errors.New("chưa sở hữu máy chế biến này")
	ErrNothingReady       = errors.New("chưa có thành phẩm sẵn sàng để nhận")
	ErrInvalidHybridPair  = errors.New("cặp cây này không tạo ra giống lai bí mật")
	ErrAlreadyClaimed     = errors.New("phần thưởng này đã được nhận")
	ErrRequirementNotMet  = errors.New("chưa đạt điều kiện yêu cầu")
	ErrAlreadyStealLocked = errors.New("cây này đã được tương tác trộm trong đợt thu hoạch hiện tại")
	ErrNoPestOnPlot       = errors.New("ô này không có sâu bệnh hoặc quạ")
	ErrAlreadyWatered     = errors.New("ô này đã được tưới nước")
	ErrMatchFinished      = errors.New("ván đấu Vườn Mây đã kết thúc")
)
