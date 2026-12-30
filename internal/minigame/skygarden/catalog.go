package skygarden

// TierCatalog lists all 6 cloud floors in order 0..5.
var TierCatalog = [NumTiers]TierSpec{
	{Index: 0, NameVi: "Tầng Mây Nắng", UnlockLevel: 1, UnlockGold: 0},
	{Index: 1, NameVi: "Tầng Mây Sương", UnlockLevel: 2, UnlockGold: 600},
	{Index: 2, NameVi: "Tầng Mây Băng", UnlockLevel: 4, UnlockGold: 2200},
	{Index: 3, NameVi: "Tầng Mây Lửa", UnlockLevel: 7, UnlockGold: 6500},
	{Index: 4, NameVi: "Tầng Mây Gió", UnlockLevel: 11, UnlockGold: 16000},
	{Index: 5, NameVi: "Tầng Tinh Vân", UnlockLevel: 15, UnlockGold: 38000},
}

// WeatherCatalog maps all 4 deterministic weather states.
var WeatherCatalog = map[WeatherID]WeatherSpec{
	WeatherSunny:        {ID: WeatherSunny, NameVi: "Nắng Vàng", SpeedBps: 11500, PestBps: 10000, MutBonusBps: 0, AutoWater: false},
	WeatherRainy:        {ID: WeatherRainy, NameVi: "Mưa Rào", SpeedBps: 13000, PestBps: 14000, MutBonusBps: 150, AutoWater: true},
	WeatherCrystalMist:  {ID: WeatherCrystalMist, NameVi: "Sương Pha Lê", SpeedBps: 11000, PestBps: 7000, MutBonusBps: 550, AutoWater: false},
	WeatherMeteorShower: {ID: WeatherMeteorShower, NameVi: "Mưa Sao Băng", SpeedBps: 15000, PestBps: 4000, MutBonusBps: 1400, AutoWater: false},
}

// PlantCatalog defines all 24 canonical plants (16 base + 8 secret hybrids) verbatim from contract.
var PlantCatalog = []PlantSpec{
	// Base 16 (tier 0..5)
	{ID: "sunflower", NameVi: "Hướng Dương Mây", Family: FamilySun, Tier: 0, SeedCost: 15, BaseSell: 36, GrowthSec: 30, XP: 8, BaseMutBps: 300},
	{ID: "sun_rose", NameVi: "Hồng Ánh Dương", Family: FamilySun, Tier: 0, SeedCost: 28, BaseSell: 68, GrowthSec: 55, XP: 14, BaseMutBps: 350},
	{ID: "sunberry", NameVi: "Dâu Nắng Mai", Family: FamilySun, Tier: 1, SeedCost: 45, BaseSell: 112, GrowthSec: 85, XP: 22, BaseMutBps: 400},
	{ID: "dew_fern", NameVi: "Dương Xỉ Sương", Family: FamilyAqua, Tier: 0, SeedCost: 22, BaseSell: 54, GrowthSec: 45, XP: 12, BaseMutBps: 320},
	{ID: "water_lotus", NameVi: "Sen Bạch Thủy", Family: FamilyAqua, Tier: 1, SeedCost: 58, BaseSell: 145, GrowthSec: 105, XP: 26, BaseMutBps: 420},
	{ID: "rainbell", NameVi: "Chuông Mưa Xanh", Family: FamilyAqua, Tier: 1, SeedCost: 72, BaseSell: 180, GrowthSec: 125, XP: 32, BaseMutBps: 450},
	{ID: "frost_tulip", NameVi: "Tulip Băng Giá", Family: FamilyFrost, Tier: 2, SeedCost: 95, BaseSell: 240, GrowthSec: 150, XP: 40, BaseMutBps: 480},
	{ID: "snow_orchid", NameVi: "Lan Tuyết Trắng", Family: FamilyFrost, Tier: 2, SeedCost: 120, BaseSell: 310, GrowthSec: 180, XP: 48, BaseMutBps: 520},
	{ID: "ice_mint", NameVi: "Bạc Hà Băng", Family: FamilyFrost, Tier: 2, SeedCost: 110, BaseSell: 280, GrowthSec: 165, XP: 44, BaseMutBps: 500},
	{ID: "flame_poppy", NameVi: "Anh Túc Lửa", Family: FamilyEmber, Tier: 3, SeedCost: 165, BaseSell: 430, GrowthSec: 210, XP: 60, BaseMutBps: 560},
	{ID: "pepper_lantern", NameVi: "Ớt Lồng Đèn", Family: FamilyEmber, Tier: 3, SeedCost: 195, BaseSell: 510, GrowthSec: 240, XP: 68, BaseMutBps: 600},
	{ID: "cloud_dandelion", NameVi: "Bồ Công Anh Mây", Family: FamilyWind, Tier: 4, SeedCost: 240, BaseSell: 640, GrowthSec: 270, XP: 82, BaseMutBps: 650},
	{ID: "wind_clover", NameVi: "Cỏ Ba Lá Gió", Family: FamilyWind, Tier: 4, SeedCost: 275, BaseSell: 740, GrowthSec: 290, XP: 90, BaseMutBps: 680},
	{ID: "cloud_sakura", NameVi: "Anh Đào Tầng Mây", Family: FamilyWind, Tier: 4, SeedCost: 320, BaseSell: 880, GrowthSec: 330, XP: 105, BaseMutBps: 720},
	{ID: "star_jasmine", NameVi: "Nhài Sao Đêm", Family: FamilyCosmic, Tier: 5, SeedCost: 420, BaseSell: 1180, GrowthSec: 380, XP: 135, BaseMutBps: 780},
	{ID: "moonberry", NameVi: "Dâu Ánh Trăng", Family: FamilyCosmic, Tier: 5, SeedCost: 520, BaseSell: 1480, GrowthSec: 420, XP: 160, BaseMutBps: 850},

	// Secret Hybrids 8
	{ID: "golden_sunblossom", NameVi: "Kim Dương Hoa", Family: FamilySun, Tier: 1, SeedCost: 140, BaseSell: 420, GrowthSec: 120, XP: 65, BaseMutBps: 800, IsHybrid: true, ParentA: "sunflower", ParentB: "sun_rose"},
	{ID: "crystal_lotus", NameVi: "Liên Hoa Pha Lê", Family: FamilyAqua, Tier: 2, SeedCost: 240, BaseSell: 720, GrowthSec: 180, XP: 95, BaseMutBps: 850, IsHybrid: true, ParentA: "water_lotus", ParentB: "snow_orchid"},
	{ID: "phoenix_fern", NameVi: "Dương Xỉ Phượng Hoàng", Family: FamilyEmber, Tier: 3, SeedCost: 280, BaseSell: 860, GrowthSec: 200, XP: 115, BaseMutBps: 900, IsHybrid: true, ParentA: "dew_fern", ParentB: "flame_poppy"},
	{ID: "rainbow_rose", NameVi: "Hồng Cầu Vồng", Family: FamilySun, Tier: 1, SeedCost: 180, BaseSell: 540, GrowthSec: 145, XP: 78, BaseMutBps: 820, IsHybrid: true, ParentA: "sun_rose", ParentB: "rainbell"},
	{ID: "starfruit_vine", NameVi: "Khế Tinh Tú", Family: FamilyCosmic, Tier: 5, SeedCost: 520, BaseSell: 1650, GrowthSec: 300, XP: 190, BaseMutBps: 950, IsHybrid: true, ParentA: "sunberry", ParentB: "star_jasmine"},
	{ID: "thunder_clover", NameVi: "Cỏ Sấm Sét", Family: FamilyWind, Tier: 4, SeedCost: 380, BaseSell: 1180, GrowthSec: 240, XP: 145, BaseMutBps: 920, IsHybrid: true, ParentA: "wind_clover", ParentB: "pepper_lantern"},
	{ID: "jade_bamboo", NameVi: "Trúc Ngọc Bích", Family: FamilyFrost, Tier: 4, SeedCost: 410, BaseSell: 1290, GrowthSec: 260, XP: 155, BaseMutBps: 920, IsHybrid: true, ParentA: "ice_mint", ParentB: "cloud_sakura"},
	{ID: "celestial_bonsai", NameVi: "Bonsai Thiên Hà", Family: FamilyCosmic, Tier: 5, SeedCost: 680, BaseSell: 2250, GrowthSec: 360, XP: 240, BaseMutBps: 1000, IsHybrid: true, ParentA: "cloud_dandelion", ParentB: "moonberry"},
}

// PotCatalog defines all 12 magic pots across 4 tiers verbatim from contract.
var PotCatalog = []PotSpec{
	// Tier 1
	{ID: "terracotta", NameVi: "Chậu Đất Nung", Tier: 1, Cost: 80, SpeedBps: 0, MutBps: 0, PestDefBps: 0, StealDefBps: 500},
	{ID: "bamboo_pot", NameVi: "Chậu Tre Mây", Tier: 1, Cost: 160, SpeedBps: 600, MutBps: 100, PestDefBps: 800, StealDefBps: 800},
	{ID: "sky_ceramic", NameVi: "Chậu Gốm Thiên Thanh", Tier: 1, Cost: 280, SpeedBps: 1000, MutBps: 200, PestDefBps: 1000, StealDefBps: 1200},
	// Tier 2
	{ID: "sun_brass", NameVi: "Chậu Đồng Ánh Dương", Tier: 2, Cost: 520, SpeedBps: 1600, MutBps: 300, PestDefBps: 1200, StealDefBps: 1600},
	{ID: "dew_porcelain", NameVi: "Chậu Sứ Sương Mai", Tier: 2, Cost: 680, SpeedBps: 1800, MutBps: 420, PestDefBps: 1800, StealDefBps: 1800},
	{ID: "frost_crystal", NameVi: "Chậu Pha Lê Tuyết", Tier: 2, Cost: 880, SpeedBps: 1500, MutBps: 650, PestDefBps: 2200, StealDefBps: 2200},
	// Tier 3
	{ID: "cloud_silver", NameVi: "Chậu Bạc Tầng Mây", Tier: 3, Cost: 1450, SpeedBps: 2400, MutBps: 700, PestDefBps: 2600, StealDefBps: 2800},
	{ID: "ember_phoenix", NameVi: "Chậu Phượng Lửa", Tier: 3, Cost: 1950, SpeedBps: 2800, MutBps: 900, PestDefBps: 2800, StealDefBps: 3200},
	{ID: "star_obsidian", NameVi: "Chậu Hắc Diệu Tinh", Tier: 3, Cost: 2600, SpeedBps: 2600, MutBps: 1250, PestDefBps: 3200, StealDefBps: 3800},
	// Tier 4
	{ID: "dragon_jade", NameVi: "Chậu Ngọc Long", Tier: 4, Cost: 4200, SpeedBps: 3400, MutBps: 1400, PestDefBps: 4200, StealDefBps: 4600},
	{ID: "nebula_prism", NameVi: "Chậu Lăng Kính Tinh Vân", Tier: 4, Cost: 5800, SpeedBps: 3600, MutBps: 1900, PestDefBps: 4400, StealDefBps: 5000},
	{ID: "celestial_crown", NameVi: "Chậu Vương Miện Thiên Hà", Tier: 4, Cost: 8500, SpeedBps: 4200, MutBps: 2400, PestDefBps: 5200, StealDefBps: 6000},
}

// GemCatalog defines all 4 elemental pot gems verbatim from contract.
var GemCatalog = []GemSpec{
	{ID: "gem_sun", NameVi: "Ngọc Mặt Trời", CostGold: 180, CostGems: 12, SpeedBps: 1800},
	{ID: "gem_crystal", NameVi: "Ngọc Pha Lê", CostGold: 220, CostGems: 12, MutBps: 450},
	{ID: "gem_jade", NameVi: "Ngọc Bích Hộ Vườn", CostGold: 260, CostGems: 12, PestDefBps: 4000},
	{ID: "gem_shield", NameVi: "Ngọc Khiên Mây", CostGold: 320, CostGems: 12, StealDefBps: 4500},
}

// MachineCatalog defines all 6 cloud processing machines verbatim from contract.
var MachineCatalog = []MachineSpec{
	{ID: "juice_press", NameVi: "Máy Ép Hoa Quả Mây", Cost: 350, Tier: 0},
	{ID: "tea_mill", NameVi: "Xưởng Trà Tiên", Cost: 750, Tier: 1},
	{ID: "perfumery", NameVi: "Xưởng Nước Hoa Mây", Cost: 1400, Tier: 1},
	{ID: "cloud_bakery", NameVi: "Lò Bánh Tầng Mây", Cost: 2200, Tier: 3},
	{ID: "alchemist_lab", NameVi: "Phòng Giả Kim", Cost: 3600, Tier: 2},
	{ID: "star_confectionery", NameVi: "Tiệm Kẹo Tinh Tú", Cost: 5200, Tier: 4},
}

// ProductCatalog defines all 18 crafted products verbatim from contract.
var ProductCatalog = []ProductSpec{
	// juice_press
	{ID: "sun_juice", NameVi: "Nước Ép Hướng Dương", MachineID: "juice_press", Ingredients: map[string]int{"sunflower": 2}, CraftSec: 35, BaseSell: 135, XP: 20},
	{ID: "berry_smoothie", NameVi: "Sinh Tố Dâu Nắng", MachineID: "juice_press", Ingredients: map[string]int{"sunberry": 2}, CraftSec: 55, BaseSell: 360, XP: 38},
	{ID: "star_nectar", NameVi: "Mật Hoa Tinh Tú", MachineID: "juice_press", Ingredients: map[string]int{"starfruit_vine": 1, "sunberry": 1}, CraftSec: 90, BaseSell: 2450, XP: 140},
	// tea_mill
	{ID: "lotus_tea", NameVi: "Trà Sen Bạch Thủy", MachineID: "tea_mill", Ingredients: map[string]int{"water_lotus": 2}, CraftSec: 55, BaseSell: 450, XP: 44},
	{ID: "mint_iced_tea", NameVi: "Trà Bạc Hà Tuyết", MachineID: "tea_mill", Ingredients: map[string]int{"ice_mint": 2}, CraftSec: 70, BaseSell: 820, XP: 68},
	{ID: "jade_oolong", NameVi: "Ô Long Trúc Ngọc", MachineID: "tea_mill", Ingredients: map[string]int{"jade_bamboo": 1, "dew_fern": 1}, CraftSec: 95, BaseSell: 1950, XP: 120},
	// perfumery
	{ID: "rose_perfume", NameVi: "Nước Hoa Hồng Nắng", MachineID: "perfumery", Ingredients: map[string]int{"sun_rose": 2}, CraftSec: 50, BaseSell: 230, XP: 30},
	{ID: "sakura_mist", NameVi: "Sương Anh Đào Mây", MachineID: "perfumery", Ingredients: map[string]int{"cloud_sakura": 2}, CraftSec: 95, BaseSell: 2450, XP: 135},
	{ID: "rainbow_elixir", NameVi: "Tinh Chất Cầu Vồng", MachineID: "perfumery", Ingredients: map[string]int{"rainbow_rose": 1, "golden_sunblossom": 1}, CraftSec: 110, BaseSell: 1680, XP: 115},
	// cloud_bakery
	{ID: "dandelion_puff", NameVi: "Bánh Su Bồ Công Anh", MachineID: "cloud_bakery", Ingredients: map[string]int{"cloud_dandelion": 2}, CraftSec: 85, BaseSell: 1780, XP: 110},
	{ID: "chili_tart", NameVi: "Bánh Tart Ớt Lửa", MachineID: "cloud_bakery", Ingredients: map[string]int{"pepper_lantern": 2}, CraftSec: 80, BaseSell: 1450, XP: 95},
	{ID: "moonberry_pie", NameVi: "Bánh Nướng Dâu Trăng", MachineID: "cloud_bakery", Ingredients: map[string]int{"moonberry": 2}, CraftSec: 115, BaseSell: 3950, XP: 210},
	// alchemist_lab
	{ID: "frost_tonic", NameVi: "Dược Liệu Băng Tuyết", MachineID: "alchemist_lab", Ingredients: map[string]int{"frost_tulip": 2}, CraftSec: 65, BaseSell: 720, XP: 60},
	{ID: "phoenix_oil", NameVi: "Tinh Dầu Phượng Hoàng", MachineID: "alchemist_lab", Ingredients: map[string]int{"phoenix_fern": 1, "flame_poppy": 1}, CraftSec: 105, BaseSell: 2100, XP: 130},
	{ID: "crystal_serum", NameVi: "Huyết Thanh Pha Lê", MachineID: "alchemist_lab", Ingredients: map[string]int{"crystal_lotus": 1, "snow_orchid": 1}, CraftSec: 110, BaseSell: 1820, XP: 120},
	// star_confectionery
	{ID: "jasmine_candy", NameVi: "Kẹo Nhài Ánh Sao", MachineID: "star_confectionery", Ingredients: map[string]int{"star_jasmine": 2}, CraftSec: 100, BaseSell: 3100, XP: 175},
	{ID: "thunder_drop", NameVi: "Kẹo Chớp Gió", MachineID: "star_confectionery", Ingredients: map[string]int{"thunder_clover": 1, "wind_clover": 1}, CraftSec: 105, BaseSell: 2850, XP: 165},
	{ID: "celestial_macaron", NameVi: "Macaron Thiên Hà", MachineID: "star_confectionery", Ingredients: map[string]int{"celestial_bonsai": 1, "star_jasmine": 1}, CraftSec: 130, BaseSell: 4950, XP: 260},
}

// PetCatalog defines all 4 evolvable guardian pets verbatim from contract.
var PetCatalog = []PetSpec{
	{ID: "cloud_puppy", NameVi: "Cún Mây", UnlockCost: 0, EvolveCosts: [2]int{600, 2400}, StealDefBps: [3]int{3000, 4500, 6000}},
	{ID: "sky_owl", NameVi: "Cú Thiên Thanh", UnlockCost: 900, EvolveCosts: [2]int{1500, 4200}, PestDefBps: [3]int{2800, 4200, 5800}, PestRewardBps: 3500},
	{ID: "jade_fox", NameVi: "Hồ Ly Ngọc Bích", UnlockCost: 2200, EvolveCosts: [2]int{3200, 7800}, MutBps: [3]int{300, 520, 750}},
	{ID: "cloud_dragon", NameVi: "Rồng Mây", UnlockCost: 4800, EvolveCosts: [2]int{6500, 15000}, SpeedBps: [3]int{1500, 2500, 3500}, AirshipBonusBps: 2000},
}

// AlmanacMilestones defines all claimable collection milestones.
var AlmanacMilestones = []AlmanacMilestoneSpec{
	{ID: "plants_4", LabelVi: "Khám phá 4 loài cây", Kind: "plants", Target: 4, RewardGold: 300, RewardDust: 10, RewardGems: 5, RewardXP: 40},
	{ID: "plants_8", LabelVi: "Khám phá 8 loài cây", Kind: "plants", Target: 8, RewardGold: 800, RewardDust: 20, RewardGems: 10, RewardXP: 90},
	{ID: "plants_16", LabelVi: "Bộ sưu tập 16 cây cơ bản", Kind: "plants", Target: 16, RewardGold: 2200, RewardDust: 45, RewardGems: 20, RewardXP: 200},
	{ID: "hybrids_4", LabelVi: "Lai tạo 4 giống bí mật", Kind: "hybrids", Target: 4, RewardGold: 1800, RewardDust: 40, RewardGems: 15, RewardXP: 160},
	{ID: "hybrids_8", LabelVi: "Bậc thầy 8 giống lai", Kind: "hybrids", Target: 8, RewardGold: 5500, RewardDust: 90, RewardGems: 35, RewardXP: 400},
	{ID: "products_6", LabelVi: "Chế biến 6 sản phẩm mây", Kind: "products", Target: 6, RewardGold: 1200, RewardDust: 25, RewardGems: 12, RewardXP: 120},
	{ID: "products_18", LabelVi: "Đủ 18 đặc sản Vườn Mây", Kind: "products", Target: 18, RewardGold: 6000, RewardDust: 100, RewardGems: 40, RewardXP: 450},
	{ID: "mutations_3", LabelVi: "Thu hoạch đủ 3 đột biến quý", Kind: "mutations", Target: 3, RewardGold: 2500, RewardDust: 50, RewardGems: 25, RewardXP: 220},
}

// Fast lookup maps built once at package init.
var (
	PlantByID        map[string]PlantSpec
	PotByID          map[string]PotSpec
	GemByID          map[string]GemSpec
	MachineByID      map[string]MachineSpec
	ProductByID      map[string]ProductSpec
	PetByID          map[string]PetSpec
	MilestoneByID    map[string]AlmanacMilestoneSpec
	MarketItemOrder  []string
	MarketIndexByID  map[string]int
	HybridRecipeByAB map[string]PlantSpec
)

func init() {
	PlantByID = make(map[string]PlantSpec, len(PlantCatalog))
	HybridRecipeByAB = make(map[string]PlantSpec, 16)
	for _, p := range PlantCatalog {
		PlantByID[p.ID] = p
		if p.IsHybrid && p.ParentA != "" && p.ParentB != "" {
			HybridRecipeByAB[p.ParentA+"+"+p.ParentB] = p
			HybridRecipeByAB[p.ParentB+"+"+p.ParentA] = p
		}
	}
	PotByID = make(map[string]PotSpec, len(PotCatalog))
	for _, p := range PotCatalog {
		PotByID[p.ID] = p
	}
	GemByID = make(map[string]GemSpec, len(GemCatalog))
	for _, g := range GemCatalog {
		GemByID[g.ID] = g
	}
	MachineByID = make(map[string]MachineSpec, len(MachineCatalog))
	for _, m := range MachineCatalog {
		MachineByID[m.ID] = m
	}
	ProductByID = make(map[string]ProductSpec, len(ProductCatalog))
	for _, pr := range ProductCatalog {
		ProductByID[pr.ID] = pr
	}
	PetByID = make(map[string]PetSpec, len(PetCatalog))
	for _, pet := range PetCatalog {
		PetByID[pet.ID] = pet
	}
	MilestoneByID = make(map[string]AlmanacMilestoneSpec, len(AlmanacMilestones))
	for _, ms := range AlmanacMilestones {
		MilestoneByID[ms.ID] = ms
	}
	MarketItemOrder = make([]string, 0, len(PlantCatalog)+len(ProductCatalog))
	MarketIndexByID = make(map[string]int, len(PlantCatalog)+len(ProductCatalog))
	for _, p := range PlantCatalog {
		MarketIndexByID[p.ID] = len(MarketItemOrder)
		MarketItemOrder = append(MarketItemOrder, p.ID)
	}
	for _, pr := range ProductCatalog {
		MarketIndexByID[pr.ID] = len(MarketItemOrder)
		MarketItemOrder = append(MarketItemOrder, pr.ID)
	}
}

// MutationValueMultiplierBps returns the gold value multiplier in bps for a crop mutation tier.
func MutationValueMultiplierBps(m MutationTier) int {
	switch m {
	case MutationGolden:
		return 22000 // 220%
	case MutationCrystal:
		return 30000 // 300%
	case MutationNebula:
		return 45000 // 450%
	default:
		return 10000 // 100%
	}
}

// GrowthStage returns 0 (seed), 1 (sprout), 2 (bud), or 3 (bloom) for progress in 0..10000.
func GrowthStage(progress int) int {
	switch {
	case progress >= ProgressMax:
		return 3
	case progress >= 6000:
		return 2
	case progress >= 2500:
		return 1
	default:
		return 0
	}
}

// XPForNextLevel returns the XP threshold to advance from level -> level+1.
func XPForNextLevel(level int) int {
	if level < 1 {
		level = 1
	}
	return 80 + (level-1)*65 + (level-1)*(level-1)*12
}

// EnhancePotCost returns (goldCost, starDustCost) for enhancing a pot of potTier from curLevel -> curLevel+1.
func EnhancePotCost(potTier, curLevel int) (goldCost int, dustCost int) {
	if potTier < 1 {
		potTier = 1
	}
	return 90 * (curLevel + 1) * potTier, (curLevel + 1) * 2
}

// EnhanceSuccessBps returns clamped enhancement success chance in bps [2500..10000].
func EnhanceSuccessBps(curLevel, pityBps int) int {
	chance := 9500 - curLevel*750 + pityBps
	if chance < 2500 {
		return 2500
	}
	if chance > 10000 {
		return 10000
	}
	return chance
}
