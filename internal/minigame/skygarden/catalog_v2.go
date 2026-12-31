package skygarden

// DecorCatalog defines all 8 placeable cloud decors (Blueprint 4.3E).
var DecorCatalog = []DecorSpec{
	{ID: "cloud_windmill", NameVi: "Cối Xay Gió Mây", Cost: 950, Scope: "floor", SpeedBps: 1000},
	{ID: "dew_fountain", NameVi: "Đài Phun Sương Mai", Cost: 1600, Scope: "floor", SpeedBps: 500, WaterBonusBps: 1500},
	{ID: "honey_hive", NameVi: "Tổ Ong Vàng", Cost: 2800, Scope: "floor", GoldBonusBps: 1200},
	{ID: "sakura_lantern", NameVi: "Đèn Lồng Anh Đào", Cost: 4200, Scope: "floor", XPBonusBps: 1500, MutBps: 150},
	{ID: "crystal_chime", NameVi: "Chuông Gió Pha Lê", Cost: 6800, Scope: "floor", PestDefBps: 3500, StealDefBps: 2500},
	{ID: "rainbow_arch", NameVi: "Cổng Cầu Vồng", Cost: 11000, Scope: "global", MutBps: 300},
	{ID: "star_telescope", NameVi: "Kính Thiên Văn Sao", Cost: 16500, Scope: "floor", BonusDustHarvest: 2},
	{ID: "aurora_statue", NameVi: "Tượng Tinh Linh Cực Quang", Cost: 28000, Scope: "global", SpeedBps: 1200, AirshipBonusBps: 1500},
}

// BoosterCatalog defines all 8 consumable boosters (Blueprint 4.3F).
var BoosterCatalog = []BoosterSpec{
	{ID: "quick_dew", NameVi: "Sương Tăng Tốc", CostGold: 90, TargetKind: "plot"},
	{ID: "golden_fertilizer", NameVi: "Phân Bón Hoàng Kim", CostGold: 180, TargetKind: "plot"},
	{ID: "mutation_serum", NameVi: "Tinh Chất Đột Biến", CostGold: 320, CostGems: 6, TargetKind: "plot"},
	{ID: "pest_ward_bell", NameVi: "Chuông Đuổi Sâu", CostGold: 240, TargetKind: "global"},
	{ID: "rain_caller_scroll", NameVi: "Cuộn Gọi Mưa", CostGold: 420, CostGems: 8, TargetKind: "global"},
	{ID: "meteor_charm", NameVi: "Bùa Mưa Sao Băng", CostGold: 850, CostGems: 15, TargetKind: "global"},
	{ID: "lucky_clover_talisman", NameVi: "Bùa Cỏ Bốn Lá", CostGold: 500, CostGems: 10, TargetKind: "global"},
	{ID: "auto_harvester_drone", NameVi: "Ong Máy Thu Hoạch", CostGold: 350, TargetKind: "global"},
}

// CampaignStageCatalog defines all 18 playable campaign stages across 6 chapters (Blueprint 4.2).
var CampaignStageCatalog = []CampaignStageSpec{
	{ID: "1-1", Chapter: 1, Index: 1, TitleVi: "Bình Minh Trên Mây", HostNPC: "npc_cloud_grandma", TimeScale: 6, DurationSec: 120, WeatherHint: WeatherSunny, FirstClearGold: 250, FirstClearDust: 8, MasteryRewardKind: "booster", MasteryRewardID: "quick_dew", MasteryRewardQty: 2},
	{ID: "1-2", Chapter: 1, Index: 2, TitleVi: "Cơn Mưa Đầu Mùa", HostNPC: "npc_cloud_grandma", TimeScale: 8, DurationSec: 150, WeatherHint: WeatherRainy, FirstClearGold: 400, FirstClearDust: 10, MasteryRewardKind: "pot", MasteryRewardID: "bamboo_pot", MasteryRewardQty: 1},
	{ID: "1-3", Chapter: 1, Index: 3, TitleVi: "Bầy Quạ Mây", HostNPC: "npc_cloud_grandma", IsBoss: true, TimeScale: 10, DurationSec: 150, WeatherHint: WeatherSunny, FirstClearGold: 700, FirstClearDust: 15, FirstClearGems: 10, MasteryRewardKind: "decor", MasteryRewardID: "cloud_windmill", MasteryRewardQty: 1},

	{ID: "2-1", Chapter: 2, Index: 4, TitleVi: "Xưởng Ép Nắng Mai", HostNPC: "npc_wind_chef", TimeScale: 8, DurationSec: 160, WeatherHint: WeatherSunny, FirstClearGold: 850, FirstClearDust: 15, MasteryRewardKind: "booster", MasteryRewardID: "golden_fertilizer", MasteryRewardQty: 2},
	{ID: "2-2", Chapter: 2, Index: 5, TitleVi: "Chuyến Tàu Sương Mai", HostNPC: "npc_wind_chef", TimeScale: 10, DurationSec: 180, WeatherHint: WeatherRainy, FirstClearGold: 1100, FirstClearDust: 20, FirstClearGems: 8, MasteryRewardKind: "decor", MasteryRewardID: "dew_fountain", MasteryRewardQty: 1},
	{ID: "2-3", Chapter: 2, Index: 6, TitleVi: "Sương Pha Lê", HostNPC: "npc_star_alchemist", IsBoss: true, TimeScale: 10, DurationSec: 180, WeatherHint: WeatherCrystalMist, FirstClearGold: 1500, FirstClearDust: 25, FirstClearGems: 15, MasteryRewardKind: "pot", MasteryRewardID: "frost_crystal", MasteryRewardQty: 1},

	{ID: "3-1", Chapter: 3, Index: 7, TitleVi: "Bí Mật Lai Giống", HostNPC: "npc_star_alchemist", TimeScale: 10, DurationSec: 180, WeatherHint: WeatherCrystalMist, FirstClearGold: 1800, FirstClearDust: 25, MasteryRewardKind: "booster", MasteryRewardID: "mutation_serum", MasteryRewardQty: 2},
	{ID: "3-2", Chapter: 3, Index: 8, TitleVi: "Chợ Trời Bùng Nổ", HostNPC: "npc_wind_chef", TimeScale: 10, DurationSec: 180, WeatherHint: WeatherSunny, FirstClearGold: 2200, FirstClearDust: 30, MasteryRewardKind: "decor", MasteryRewardID: "honey_hive", MasteryRewardQty: 1},
	{ID: "3-3", Chapter: 3, Index: 9, TitleVi: "Cơn Bão Lửa Đỏ", HostNPC: "npc_jade_keeper", IsBoss: true, TimeScale: 10, DurationSec: 180, WeatherHint: WeatherSunny, FirstClearGold: 2800, FirstClearDust: 35, FirstClearGems: 20, MasteryRewardKind: "pot", MasteryRewardID: "ember_phoenix", MasteryRewardQty: 1},

	{ID: "4-1", Chapter: 4, Index: 10, TitleVi: "Vườn Anh Đào Bay", HostNPC: "npc_cloud_grandma", TimeScale: 12, DurationSec: 180, WeatherHint: WeatherSakuraBreeze, FirstClearGold: 3500, FirstClearDust: 40, MasteryRewardKind: "decor", MasteryRewardID: "sakura_lantern", MasteryRewardQty: 1},
	{ID: "4-2", Chapter: 4, Index: 11, TitleVi: "Cường Hóa Thần Chậu", HostNPC: "npc_jade_keeper", TimeScale: 12, DurationSec: 180, WeatherHint: WeatherSakuraBreeze, FirstClearGold: 4200, FirstClearDust: 50, FirstClearGems: 15, MasteryRewardKind: "pot", MasteryRewardID: "sakura_porcelain", MasteryRewardQty: 1},
	{ID: "4-3", Chapter: 4, Index: 12, TitleVi: "Đại Tiệc Bánh Mây", HostNPC: "npc_wind_chef", IsBoss: true, TimeScale: 12, DurationSec: 200, WeatherHint: WeatherSakuraBreeze, FirstClearGold: 5500, FirstClearDust: 55, FirstClearGems: 25, MasteryRewardKind: "pet", MasteryRewardID: "sakura_bunny", MasteryRewardQty: 1},

	{ID: "5-1", Chapter: 5, Index: 13, TitleVi: "Thánh Địa Sấm Chớp", HostNPC: "npc_jade_keeper", TimeScale: 12, DurationSec: 180, WeatherHint: WeatherAuroraStorm, FirstClearGold: 6800, FirstClearDust: 60, MasteryRewardKind: "decor", MasteryRewardID: "crystal_chime", MasteryRewardQty: 1},
	{ID: "5-2", Chapter: 5, Index: 14, TitleVi: "Rừng Pha Lê Cực Quang", HostNPC: "npc_star_alchemist", TimeScale: 12, DurationSec: 200, WeatherHint: WeatherAuroraStorm, FirstClearGold: 8500, FirstClearDust: 70, FirstClearGems: 25, MasteryRewardKind: "decor", MasteryRewardID: "rainbow_arch", MasteryRewardQty: 1},
	{ID: "5-3", Chapter: 5, Index: 15, TitleVi: "Vua Quạ Sấm Sét", HostNPC: "npc_jade_keeper", IsBoss: true, TimeScale: 12, DurationSec: 200, WeatherHint: WeatherAuroraStorm, FirstClearGold: 11000, FirstClearDust: 85, FirstClearGems: 35, MasteryRewardKind: "pot", MasteryRewardID: "thunder_gold", MasteryRewardQty: 1},

	{ID: "6-1", Chapter: 6, Index: 16, TitleVi: "Giao Lộ Tinh Vân", HostNPC: "npc_star_alchemist", TimeScale: 12, DurationSec: 210, WeatherHint: WeatherMeteorShower, FirstClearGold: 14000, FirstClearDust: 95, MasteryRewardKind: "decor", MasteryRewardID: "star_telescope", MasteryRewardQty: 1},
	{ID: "6-2", Chapter: 6, Index: 17, TitleVi: "Chuyến Tàu Hoàng Gia", HostNPC: "npc_wind_chef", TimeScale: 14, DurationSec: 210, WeatherHint: WeatherMeteorShower, FirstClearGold: 18000, FirstClearDust: 110, FirstClearGems: 40, MasteryRewardKind: "decor", MasteryRewardID: "aurora_statue", MasteryRewardQty: 1},
	{ID: "6-3", Chapter: 6, Index: 18, TitleVi: "Đại Lễ Ngân Hà", HostNPC: "npc_jade_keeper", IsBoss: true, TimeScale: 15, DurationSec: 240, WeatherHint: WeatherAuroraStorm, FirstClearGold: 30000, FirstClearDust: 150, FirstClearGems: 60, MasteryRewardKind: "pot", MasteryRewardID: "galaxy_throne", MasteryRewardQty: 1},
}

// ChapterStarChests defines the 6 campaign milestone chests at 6, 15, 24, 33, 42, 54 stars.
var ChapterStarChests = []ChapterChestSpec{
	{ID: "ch1", Chapter: 1, StarsRequired: 6, RewardGold: 800, RewardDust: 15, RewardGems: 10, BoosterID: "quick_dew", BoosterQty: 2},
	{ID: "ch2", Chapter: 2, StarsRequired: 15, RewardGold: 1800, RewardDust: 25, RewardGems: 15, BoosterID: "golden_fertilizer", BoosterQty: 2},
	{ID: "ch3", Chapter: 3, StarsRequired: 24, RewardGold: 3500, RewardDust: 40, RewardGems: 20, BoosterID: "mutation_serum", BoosterQty: 2},
	{ID: "ch4", Chapter: 4, StarsRequired: 33, RewardGold: 6500, RewardDust: 60, RewardGems: 30, BoosterID: "lucky_clover_talisman", BoosterQty: 2},
	{ID: "ch5", Chapter: 5, StarsRequired: 42, RewardGold: 12000, RewardDust: 90, RewardGems: 45, BoosterID: "meteor_charm", BoosterQty: 2},
	{ID: "ch6", Chapter: 6, StarsRequired: 54, RewardGold: 25000, RewardDust: 150, RewardGems: 80, BoosterID: "auto_harvester_drone", BoosterQty: 3},
}

// DailyChestCatalog defines the 3 daily quest milestone chests at 2, 4, and 6 completed quests.
var DailyChestCatalog = []DailyChestSpec{
	{ID: "daily_2", RequiredCount: 2, RewardGold: 350, RewardDust: 10, RewardGems: 5, BoosterID: "quick_dew", BoosterQty: 1, MasteryPoints: 50},
	{ID: "daily_4", RequiredCount: 4, RewardGold: 750, RewardDust: 20, RewardGems: 10, BoosterID: "golden_fertilizer", BoosterQty: 1, MasteryPoints: 80},
	{ID: "daily_6", RequiredCount: 6, RewardGold: 1500, RewardDust: 35, RewardGems: 20, BoosterID: "auto_harvester_drone", BoosterQty: 1, MasteryPoints: 150},
}

// StreakRewardCatalog defines the 7-day login streak rewards (Blueprint 4.4).
var StreakRewardCatalog = [7]StreakRewardSpec{
	{Day: 1, RewardGold: 300, BoosterID: "quick_dew", BoosterQty: 2},
	{Day: 2, RewardDust: 15, BoosterID: "golden_fertilizer", BoosterQty: 1},
	{Day: 3, RewardGems: 15, BoosterID: "rain_caller_scroll", BoosterQty: 1},
	{Day: 4, RewardGold: 800, BoosterID: "lucky_clover_talisman", BoosterQty: 1},
	{Day: 5, RewardDust: 30, BoosterID: "mutation_serum", BoosterQty: 1},
	{Day: 6, RewardGems: 25, BoosterID: "auto_harvester_drone", BoosterQty: 1},
	{Day: 7, RewardGold: 2500, RewardDust: 40, RewardGems: 40, DecorID: "cloud_windmill"},
}

// AchievementCatalog defines all 24 lifetime achievements (preserving legacy 8 milestone IDs + 16 new).
var AchievementCatalog = []AchievementSpec{
	// Legacy 8 Almanac Milestone IDs (indices 0..7)
	{ID: "plants_4", Category: "collection", LabelVi: "Khám phá 4 loài cây", Kind: "plants", Target: 4, RewardGold: 300, RewardDust: 10, RewardGems: 5, RewardXP: 40},
	{ID: "plants_8", Category: "collection", LabelVi: "Khám phá 8 loài cây", Kind: "plants", Target: 8, RewardGold: 800, RewardDust: 20, RewardGems: 10, RewardXP: 90},
	{ID: "plants_16", Category: "collection", LabelVi: "Bộ sưu tập 16 cây cơ bản", Kind: "plants", Target: 16, RewardGold: 2200, RewardDust: 45, RewardGems: 20, RewardXP: 200},
	{ID: "hybrids_4", Category: "collection", LabelVi: "Lai tạo 4 giống bí mật", Kind: "hybrids", Target: 4, RewardGold: 1800, RewardDust: 40, RewardGems: 15, RewardXP: 160},
	{ID: "hybrids_8", Category: "collection", LabelVi: "Bậc thầy 8 giống lai", Kind: "hybrids", Target: 8, RewardGold: 5500, RewardDust: 90, RewardGems: 35, RewardXP: 400},
	{ID: "products_6", Category: "collection", LabelVi: "Chế biến 6 sản phẩm mây", Kind: "products", Target: 6, RewardGold: 1200, RewardDust: 25, RewardGems: 12, RewardXP: 120},
	{ID: "products_18", Category: "collection", LabelVi: "Đủ 18 đặc sản Vườn Mây", Kind: "products", Target: 18, RewardGold: 6000, RewardDust: 100, RewardGems: 40, RewardXP: 450},
	{ID: "mutations_3", Category: "collection", LabelVi: "Thu hoạch đủ 3 đột biến quý", Kind: "mutations", Target: 3, RewardGold: 2500, RewardDust: 50, RewardGems: 25, RewardXP: 220},

	// 16 New v2.0 Achievements (indices 8..23)
	{ID: "plants_28", Category: "collection", LabelVi: "Nhà thực vật 28 loài cây", Kind: "plants", Target: 28, RewardGold: 6500, RewardDust: 90, RewardGems: 35, RewardXP: 380},
	{ID: "plants_36", Category: "collection", LabelVi: "Trọn bộ 36 loài cây Vườn Mây", Kind: "plants", Target: 36, RewardGold: 15000, RewardDust: 160, RewardGems: 65, RewardXP: 750},
	{ID: "hybrids_12", Category: "collection", LabelVi: "Huyền thoại 12 giống lai thần thoại", Kind: "hybrids", Target: 12, RewardGold: 14000, RewardDust: 150, RewardGems: 60, RewardXP: 700},
	{ID: "products_24", Category: "collection", LabelVi: "Nghệ nhân 24 đặc sản mây", Kind: "products", Target: 24, RewardGold: 13000, RewardDust: 140, RewardGems: 55, RewardXP: 650},
	{ID: "mutations_4", Category: "collection", LabelVi: "Chinh phục đột biến Lăng Kính", Kind: "mutations", Target: 4, RewardGold: 9500, RewardDust: 120, RewardGems: 50, RewardXP: 520},
	{ID: "harvests_25", Category: "farm", LabelVi: "Thu hoạch 25 lượt cây", Kind: "harvests", Target: 25, RewardGold: 600, RewardDust: 12, RewardGems: 6, RewardXP: 80},
	{ID: "harvests_150", Category: "farm", LabelVi: "Thu hoạch 150 lượt cây", Kind: "harvests", Target: 150, RewardGold: 2600, RewardDust: 45, RewardGems: 18, RewardXP: 240},
	{ID: "harvests_500", Category: "farm", LabelVi: "Thu hoạch 500 lượt cây", Kind: "harvests", Target: 500, RewardGold: 8500, RewardDust: 100, RewardGems: 40, RewardXP: 550},
	{ID: "pot_plus5", Category: "farm", LabelVi: "Cường hóa chậu đạt +5", Kind: "peak_pot", Target: 5, RewardGold: 1800, RewardDust: 35, RewardGems: 15, RewardXP: 180},
	{ID: "pot_plus10", Category: "farm", LabelVi: "Cường hóa chậu tối đa +10", Kind: "peak_pot", Target: 10, RewardGold: 9000, RewardDust: 110, RewardGems: 45, RewardXP: 600},
	{ID: "airships_5", Category: "farm", LabelVi: "Phóng 5 chuyến Khinh Khí Cầu", Kind: "airships", Target: 5, RewardGold: 2400, RewardDust: 40, RewardGems: 18, RewardXP: 220},
	{ID: "airships_25", Category: "farm", LabelVi: "Phóng 25 chuyến Khinh Khí Cầu", Kind: "airships", Target: 25, RewardGold: 11000, RewardDust: 120, RewardGems: 50, RewardXP: 650},
	{ID: "campaign_stars_12", Category: "campaign", LabelVi: "Đạt 12 Sao Hành Trình Mây", Kind: "campaign_stars", Target: 12, RewardGold: 2200, RewardDust: 35, RewardGems: 18, RewardXP: 220},
	{ID: "campaign_stars_36", Category: "campaign", LabelVi: "Đạt 36 Sao Hành Trình Mây", Kind: "campaign_stars", Target: 36, RewardGold: 8000, RewardDust: 95, RewardGems: 40, RewardXP: 520},
	{ID: "campaign_stars_54", Category: "campaign", LabelVi: "Chinh phục 54/54 Sao Vườn Mây", Kind: "campaign_stars", Target: 54, RewardGold: 22000, RewardDust: 200, RewardGems: 90, RewardXP: 1200},
	{ID: "neighbors_10", Category: "social", LabelVi: "Giúp đỡ vườn hàng xóm 10 lần", Kind: "neighbors", Target: 10, RewardGold: 1500, RewardDust: 30, RewardGems: 15, RewardXP: 160},
}

// VisitorCatalog defines the 4 Visiting Sky Merchants rotating every 30 minutes (1800s).
var VisitorCatalog = []VisitorSpec{
	{
		ID:     "visitor_merchant",
		NameVi: "Thương Nhân Bầu Trời",
		Offers: []VisitorOfferSpec{
			{OfferIndex: 0, LabelVi: "Gói 2x Sương Tăng Tốc", CostKind: "gold", CostAmount: 120, RewardKind: "booster", RewardID: "quick_dew", RewardQty: 2},
			{OfferIndex: 1, LabelVi: "Gói 2x Phân Bón Hoàng Kim", CostKind: "gold", CostAmount: 280, RewardKind: "booster", RewardID: "golden_fertilizer", RewardQty: 2},
			{OfferIndex: 2, LabelVi: "Ong Máy Thu Hoạch + 5 Bụi Sao", CostKind: "gold", CostAmount: 600, RewardKind: "booster", RewardID: "auto_harvester_drone", RewardQty: 1, BonusDust: 5},
		},
	},
	{
		ID:     "visitor_collector",
		NameVi: "Nhà Sưu Tầm Hiếm",
		Offers: []VisitorOfferSpec{
			{OfferIndex: 0, LabelVi: "Đổi 15 Bụi Sao lấy 12 Ngọc Mây", CostKind: "dust", CostAmount: 15, RewardKind: "gems", RewardQty: 12},
			{OfferIndex: 1, LabelVi: "Gói 2x Tinh Chất Đột Biến", CostKind: "gold", CostAmount: 450, RewardKind: "booster", RewardID: "mutation_serum", RewardQty: 2},
			{OfferIndex: 2, LabelVi: "Chậu Pha Lê Tuyết ưu đãi", CostKind: "gems", CostAmount: 12, RewardKind: "pot", RewardID: "frost_crystal", RewardQty: 1},
		},
	},
	{
		ID:     "visitor_sakura_fairy",
		NameVi: "Tiên Hoa Anh Đào",
		Offers: []VisitorOfferSpec{
			{OfferIndex: 0, LabelVi: "Gói 2x Cuộn Gọi Mưa", CostKind: "gold", CostAmount: 350, RewardKind: "booster", RewardID: "rain_caller_scroll", RewardQty: 2},
			{OfferIndex: 1, LabelVi: "Gói 2x Chuông Đuổi Sâu", CostKind: "gold", CostAmount: 380, RewardKind: "booster", RewardID: "pest_ward_bell", RewardQty: 2},
			{OfferIndex: 2, LabelVi: "Đèn Lồng Anh Đào đặc biệt", CostKind: "gems", CostAmount: 15, RewardKind: "decor", RewardID: "sakura_lantern", RewardQty: 1},
		},
	},
	{
		ID:     "visitor_master_chef",
		NameVi: "Bếp Trưởng Trên Mây",
		Offers: []VisitorOfferSpec{
			{OfferIndex: 0, LabelVi: "Bùa Cỏ Bốn Lá + 8 Bụi Sao", CostKind: "gold", CostAmount: 300, RewardKind: "booster", RewardID: "lucky_clover_talisman", RewardQty: 1, BonusDust: 8},
			{OfferIndex: 1, LabelVi: "Bùa Mưa Sao Băng + 10 Bụi Sao", CostKind: "gold", CostAmount: 650, RewardKind: "booster", RewardID: "meteor_charm", RewardQty: 1, BonusDust: 10},
			{OfferIndex: 2, LabelVi: "Kho Báu 1,200 Vàng + 15 Bụi Sao", CostKind: "gems", CostAmount: 10, RewardKind: "gold", RewardQty: 1200, BonusDust: 15},
		},
	},
}

// GardenPassCatalog holds all 30 free Garden Pass progression tiers.
var GardenPassCatalog []GardenPassTierSpec

// V2 fast lookup maps initialized once at package init.
var (
	DecorByID        map[string]DecorSpec
	BoosterByID      map[string]BoosterSpec
	CampaignByID     map[string]CampaignStageSpec
	ChapterChestByID map[string]ChapterChestSpec
	DailyChestByID   map[string]DailyChestSpec
	AchievementByID  map[string]AchievementSpec
	VisitorByID      map[string]VisitorSpec
	GardenPassByTier map[int]GardenPassTierSpec
)

func init() {
	DecorByID = make(map[string]DecorSpec, len(DecorCatalog))
	for _, d := range DecorCatalog {
		DecorByID[d.ID] = d
	}
	BoosterByID = make(map[string]BoosterSpec, len(BoosterCatalog))
	for _, b := range BoosterCatalog {
		BoosterByID[b.ID] = b
	}
	CampaignByID = make(map[string]CampaignStageSpec, len(CampaignStageCatalog))
	for _, st := range CampaignStageCatalog {
		CampaignByID[st.ID] = st
	}
	ChapterChestByID = make(map[string]ChapterChestSpec, len(ChapterStarChests))
	for _, c := range ChapterStarChests {
		ChapterChestByID[c.ID] = c
	}
	DailyChestByID = make(map[string]DailyChestSpec, len(DailyChestCatalog))
	for _, dc := range DailyChestCatalog {
		DailyChestByID[dc.ID] = dc
	}
	AchievementByID = make(map[string]AchievementSpec, len(AchievementCatalog))
	for _, a := range AchievementCatalog {
		AchievementByID[a.ID] = a
	}
	VisitorByID = make(map[string]VisitorSpec, len(VisitorCatalog))
	for _, v := range VisitorCatalog {
		VisitorByID[v.ID] = v
	}

	GardenPassCatalog = buildGardenPassCatalog()
	GardenPassByTier = make(map[int]GardenPassTierSpec, len(GardenPassCatalog))
	for _, gp := range GardenPassCatalog {
		GardenPassByTier[gp.Tier] = gp
	}
}

// GardenPassPointsForTier returns the cumulative Mastery Points needed to claim tier (1..30).
func GardenPassPointsForTier(tier int) int {
	if tier < 1 {
		tier = 1
	}
	return tier*100 + (tier-1)*tier*15
}

func buildGardenPassCatalog() []GardenPassTierSpec {
	out := make([]GardenPassTierSpec, MaxGardenPassTier)
	for t := 1; t <= MaxGardenPassTier; t++ {
		spec := GardenPassTierSpec{
			Tier:           t,
			PointsRequired: GardenPassPointsForTier(t),
			RewardGold:     250 + t*180,
			RewardDust:     6 + t*2,
			RewardGems:     2 + (t / 3),
		}
		switch t {
		case 3:
			spec.RewardKind, spec.RewardItemID, spec.RewardItemQty = "booster", "quick_dew", 2
		case 5:
			spec.RewardKind, spec.RewardItemID, spec.RewardItemQty = "decor", "cloud_windmill", 1
		case 8:
			spec.RewardKind, spec.RewardItemID, spec.RewardItemQty = "booster", "golden_fertilizer", 2
		case 10:
			spec.RewardKind, spec.RewardItemID, spec.RewardItemQty = "pot", "sakura_porcelain", 1
		case 12:
			spec.RewardKind, spec.RewardItemID, spec.RewardItemQty = "booster", "rain_caller_scroll", 2
		case 15:
			spec.RewardKind, spec.RewardItemID, spec.RewardItemQty = "booster", "mutation_serum", 2
		case 18:
			spec.RewardKind, spec.RewardItemID, spec.RewardItemQty = "booster", "lucky_clover_talisman", 2
		case 20:
			spec.RewardKind, spec.RewardItemID, spec.RewardItemQty = "decor", "rainbow_arch", 1
		case 25:
			spec.RewardKind, spec.RewardItemID, spec.RewardItemQty = "booster", "auto_harvester_drone", 2
		case 30:
			spec.RewardGold = 12000
			spec.RewardDust = 120
			spec.RewardGems = 60
			spec.RewardKind, spec.RewardItemID, spec.RewardItemQty = "decor", "aurora_statue", 1
		}
		out[t-1] = spec
	}
	return out
}

// MasteryRankTitle returns the Vietnamese Mastery Rank title for cumulative Garden Pass points.
func MasteryRankTitle(points int) string {
	switch {
	case points >= 10000:
		return "Huyền Thoại Ngân Hà"
	case points >= 5000:
		return "Chúa Tể Tinh Vân"
	case points >= 2000:
		return "Bậc Thầy Lai Giống"
	case points >= 500:
		return "Nghệ Nhân Hoa"
	default:
		return "Tân Binh Mây"
	}
}

// ActiveVisitorAt returns the deterministic Visiting Sky Merchant and 30-minute epoch for gardenSeed at nowSec.
func ActiveVisitorAt(gardenSeed uint32, nowSec int64) (VisitorSpec, int64) {
	epoch := floorDiv(nowSec, VisitorEpochSec)
	idx := int(SkyHash32(gardenSeed^0x44b9, uint32(epoch)) % uint32(len(VisitorCatalog)))
	return VisitorCatalog[idx], epoch
}
