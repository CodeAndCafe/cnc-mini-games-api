package skygarden

import (
	"fmt"
	"strconv"
	"strings"
)

func (s *GardenState) actBuyDecor(p GardenActionPayload) (GardenActionResult, error) {
	id := strings.TrimSpace(p.DecorID)
	if id == "" {
		id = strings.TrimSpace(p.ItemID)
	}
	spec, ok := DecorByID[id]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	qty := p.Quantity
	if qty <= 0 {
		qty = 1
	}
	if qty > 20 {
		qty = 20
	}
	total := spec.Cost * qty
	if s.Gold < total {
		return GardenActionResult{}, ErrInsufficientFunds
	}
	s.Gold -= total
	if s.DecorsBag == nil {
		s.DecorsBag = map[string]int{}
	}
	s.DecorsBag[id] += qty
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Đã mua %dx %s", qty, spec.NameVi),
	}, nil
}

func (s *GardenState) actPlaceDecor(p GardenActionPayload) (GardenActionResult, error) {
	if p.TierIndex == nil || *p.TierIndex < 0 || *p.TierIndex >= s.UnlockedTiers {
		return GardenActionResult{}, ErrInvalidPlot
	}
	if p.DecorSlot == nil || *p.DecorSlot < 0 || *p.DecorSlot >= DecorsPerTier {
		return GardenActionResult{}, ErrInvalidAction
	}
	id := strings.TrimSpace(p.DecorID)
	if id == "" {
		id = strings.TrimSpace(p.ItemID)
	}
	spec, ok := DecorByID[id]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if s.DecorsBag == nil {
		s.DecorsBag = map[string]int{}
	}
	if s.DecorsBag[id] <= 0 {
		if s.Gold < spec.Cost {
			return GardenActionResult{}, ErrInsufficientFunds
		}
		s.Gold -= spec.Cost
	} else {
		s.DecorsBag[id]--
	}

	if s.FloorDecors == nil {
		s.FloorDecors = map[int][]string{}
	}
	tierIdx := *p.TierIndex
	slot := *p.DecorSlot
	slots := s.FloorDecors[tierIdx]
	if len(slots) < DecorsPerTier {
		padded := make([]string, DecorsPerTier)
		copy(padded, slots)
		slots = padded
	}
	if prev := slots[slot]; prev != "" {
		s.DecorsBag[prev]++
	}
	slots[slot] = id
	s.FloorDecors[tierIdx] = slots
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Đã đặt %s tại %s (ô trang trí #%d)", spec.NameVi, TierCatalog[tierIdx].NameVi, slot+1),
	}, nil
}

func (s *GardenState) actRemoveDecor(p GardenActionPayload) (GardenActionResult, error) {
	if p.TierIndex == nil || *p.TierIndex < 0 || *p.TierIndex >= s.UnlockedTiers {
		return GardenActionResult{}, ErrInvalidPlot
	}
	if p.DecorSlot == nil || *p.DecorSlot < 0 || *p.DecorSlot >= DecorsPerTier {
		return GardenActionResult{}, ErrInvalidAction
	}
	tierIdx := *p.TierIndex
	slot := *p.DecorSlot
	slots := s.FloorDecors[tierIdx]
	if slot >= len(slots) || slots[slot] == "" {
		return GardenActionResult{}, ErrNothingReady
	}
	removed := slots[slot]
	slots[slot] = ""
	s.FloorDecors[tierIdx] = slots
	if s.DecorsBag == nil {
		s.DecorsBag = map[string]int{}
	}
	s.DecorsBag[removed]++
	spec := DecorByID[removed]
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Đã cất %s về kho", spec.NameVi),
	}, nil
}

func (s *GardenState) actBuyBooster(p GardenActionPayload) (GardenActionResult, error) {
	id := strings.TrimSpace(p.BoosterID)
	if id == "" {
		id = strings.TrimSpace(p.ItemID)
	}
	spec, ok := BoosterByID[id]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	qty := p.Quantity
	if qty <= 0 {
		qty = 1
	}
	if qty > 50 {
		qty = 50
	}
	totalGold := spec.CostGold * qty
	if s.Gold >= totalGold {
		s.Gold -= totalGold
	} else if spec.CostGems > 0 && s.Gems >= spec.CostGems*qty {
		s.Gems -= spec.CostGems * qty
	} else {
		return GardenActionResult{}, ErrInsufficientFunds
	}
	if s.BoostersBag == nil {
		s.BoostersBag = map[string]int{}
	}
	s.BoostersBag[id] += qty
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Đã mua %dx %s", qty, spec.NameVi),
	}, nil
}

func (s *GardenState) consumeOrBuyBooster(spec BoosterSpec) error {
	if s.BoostersBag == nil {
		s.BoostersBag = map[string]int{}
	}
	if s.BoostersBag[spec.ID] > 0 {
		s.BoostersBag[spec.ID]--
		return nil
	}
	if s.Gold >= spec.CostGold {
		s.Gold -= spec.CostGold
		return nil
	}
	if spec.CostGems > 0 && s.Gems >= spec.CostGems {
		s.Gems -= spec.CostGems
		return nil
	}
	return ErrInsufficientFunds
}

func (s *GardenState) actUseBooster(p GardenActionPayload, nowSec int64) (GardenActionResult, error) {
	id := strings.TrimSpace(p.BoosterID)
	if id == "" {
		id = strings.TrimSpace(p.ItemID)
	}
	spec, ok := BoosterByID[id]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if s.ActiveBuffs == nil {
		s.ActiveBuffs = &ActiveBuffsState{}
	}

	switch id {
	case "quick_dew":
		pl, err := s.validateUnlockedPlot(p.PlotIndex)
		if err != nil {
			return GardenActionResult{}, err
		}
		if pl.PlantID == "" {
			return GardenActionResult{}, ErrPlotEmpty
		}
		if pl.Progress >= ProgressMax {
			return GardenActionResult{}, ErrMaxLevelReached
		}
		if err := s.consumeOrBuyBooster(spec); err != nil {
			return GardenActionResult{}, err
		}
		pl.Watered = true
		pl.Progress += 4000
		if pl.Progress >= ProgressMax {
			pl.Progress = ProgressMax
			pl.ProgressRem = 0
			plant := PlantByID[pl.PlantID]
			pm := plotModifiers(*pl)
			pet := s.activePetBonuses()
			tierIdx := pl.PlotIndex / PlotsPerTier
			dBonus := s.decorBonusesForTier(tierIdx)
			bonusMut := pm.mutBps + pet.mutBps + TierCatalog[tierIdx].MutBps + dBonus.mutBps
			rollPlotMutation(s.GardenSeed, pl, plant, s.Weather, bonusMut, floorDiv(nowSec, WeatherCycleSec), s.ActivePetID)
		}
		return GardenActionResult{
			Success:   true,
			MessageVi: fmt.Sprintf("Dùng %s trên ô #%d (+40%% trưởng thành!)", spec.NameVi, pl.PlotIndex+1),
		}, nil

	case "golden_fertilizer":
		pl, err := s.validateUnlockedPlot(p.PlotIndex)
		if err != nil {
			return GardenActionResult{}, err
		}
		if pl.PlantID == "" {
			return GardenActionResult{}, ErrPlotEmpty
		}
		if pl.BoostFert {
			return GardenActionResult{}, ErrAlreadyClaimed
		}
		if err := s.consumeOrBuyBooster(spec); err != nil {
			return GardenActionResult{}, err
		}
		pl.BoostFert = true
		return GardenActionResult{
			Success:   true,
			MessageVi: fmt.Sprintf("Bón %s tại ô #%d (+2 sản lượng khi thu hoạch!)", spec.NameVi, pl.PlotIndex+1),
		}, nil

	case "mutation_serum":
		pl, err := s.validateUnlockedPlot(p.PlotIndex)
		if err != nil {
			return GardenActionResult{}, err
		}
		if pl.PlantID == "" {
			return GardenActionResult{}, ErrPlotEmpty
		}
		if pl.Progress >= ProgressMax {
			return GardenActionResult{}, ErrMaxLevelReached
		}
		if pl.BoostMut {
			return GardenActionResult{}, ErrAlreadyClaimed
		}
		if err := s.consumeOrBuyBooster(spec); err != nil {
			return GardenActionResult{}, err
		}
		pl.BoostMut = true
		return GardenActionResult{
			Success:   true,
			MessageVi: fmt.Sprintf("Kích hoạt %s tại ô #%d (+35%% tỷ lệ đột biến & mở khóa Lăng Kính!)", spec.NameVi, pl.PlotIndex+1),
		}, nil

	case "pest_ward_bell":
		if err := s.consumeOrBuyBooster(spec); err != nil {
			return GardenActionResult{}, err
		}
		base := nowSec
		if s.ActiveBuffs.PestWardUntilSec > base {
			base = s.ActiveBuffs.PestWardUntilSec
		}
		s.ActiveBuffs.PestWardUntilSec = base + 900
		return GardenActionResult{
			Success:   true,
			MessageVi: fmt.Sprintf("Rung %s! Toàn vườn được bảo vệ khỏi sâu hại trong 15 phút", spec.NameVi),
		}, nil

	case "rain_caller_scroll":
		if err := s.consumeOrBuyBooster(spec); err != nil {
			return GardenActionResult{}, err
		}
		s.ActiveBuffs.WeatherOverrideID = WeatherRainy
		s.ActiveBuffs.WeatherOverrideUntilSec = nowSec + 300
		s.Weather = WeatherCatalog[WeatherRainy]
		limit := s.UnlockedTiers * PlotsPerTier
		for i := 0; i < limit && i < len(s.Plots); i++ {
			if s.Plots[i].PlantID != "" && s.Plots[i].Progress < ProgressMax {
				s.Plots[i].Watered = true
			}
		}
		return GardenActionResult{
			Success:   true,
			MessageVi: "Kích hoạt Cuộn Gọi Mưa! Mưa Rào tự tưới toàn vườn trong 5 phút",
		}, nil

	case "meteor_charm":
		if err := s.consumeOrBuyBooster(spec); err != nil {
			return GardenActionResult{}, err
		}
		s.ActiveBuffs.WeatherOverrideID = WeatherMeteorShower
		s.ActiveBuffs.WeatherOverrideUntilSec = nowSec + 300
		s.Weather = WeatherCatalog[WeatherMeteorShower]
		return GardenActionResult{
			Success:   true,
			MessageVi: "Kích hoạt Bùa Mưa Sao Băng! +50% tốc độ và +14% đột biến trong 5 phút",
		}, nil

	case "lucky_clover_talisman":
		if err := s.consumeOrBuyBooster(spec); err != nil {
			return GardenActionResult{}, err
		}
		s.ActiveBuffs.LuckyEnhanceCharges++
		return GardenActionResult{
			Success:   true,
			MessageVi: "Kích hoạt Bùa Cỏ Bốn Lá! +25% tỷ lệ thành công cho lần cường hóa chậu kế tiếp",
		}, nil

	case "auto_harvester_drone":
		limit := s.UnlockedTiers * PlotsPerTier
		if limit > len(s.Plots) {
			limit = len(s.Plots)
		}
		readyCount := 0
		for i := 0; i < limit; i++ {
			pl := &s.Plots[i]
			if pl.PlantID != "" && (pl.Progress >= ProgressMax || !pl.Watered) {
				readyCount++
			}
		}
		if readyCount == 0 {
			return GardenActionResult{}, ErrNothingReady
		}
		if err := s.consumeOrBuyBooster(spec); err != nil {
			return GardenActionResult{}, err
		}
		harvested, watered, totalXP := 0, 0, 0
		for i := 0; i < limit; i++ {
			pl := &s.Plots[i]
			if pl.PlantID == "" {
				continue
			}
			if pl.Progress >= ProgressMax {
				out := s.harvestPlot(pl)
				harvested++
				totalXP += out.xpGain
			} else if !pl.Watered {
				pl.Watered = true
				s.addXP(4)
				s.bumpQuest("water_plots", 1)
				watered++
				totalXP += 4
			}
		}
		return GardenActionResult{
			Success:   true,
			XPDelta:   totalXP,
			MessageVi: fmt.Sprintf("Ong Máy hoàn tất! Thu hoạch %d cây và tưới %d chậu (+%d XP)", harvested, watered, totalXP),
		}, nil

	default:
		return GardenActionResult{}, ErrInvalidItem
	}
}

func (s *GardenState) resolveBatchIndices(p GardenActionPayload) []int {
	limit := s.UnlockedTiers * PlotsPerTier
	if limit > len(s.Plots) {
		limit = len(s.Plots)
	}
	if len(p.PlotIndices) > 0 {
		seen := make(map[int]bool, len(p.PlotIndices))
		out := make([]int, 0, len(p.PlotIndices))
		for _, idx := range p.PlotIndices {
			if idx >= 0 && idx < limit && !seen[idx] {
				seen[idx] = true
				out = append(out, idx)
			}
		}
		return out
	}
	start, end := 0, limit
	if p.TierIndex != nil && *p.TierIndex >= 0 && *p.TierIndex < s.UnlockedTiers {
		start = *p.TierIndex * PlotsPerTier
		end = start + PlotsPerTier
		if end > limit {
			end = limit
		}
	}
	out := make([]int, 0, end-start)
	for i := start; i < end; i++ {
		out = append(out, i)
	}
	return out
}

func (s *GardenState) actBatchHarvest(p GardenActionPayload) (GardenActionResult, error) {
	indices := s.resolveBatchIndices(p)
	harvested, totalXP := 0, 0
	for _, idx := range indices {
		pl := &s.Plots[idx]
		if pl.PlantID != "" && pl.Progress >= ProgressMax {
			out := s.harvestPlot(pl)
			harvested++
			totalXP += out.xpGain
		}
	}
	if harvested == 0 {
		return GardenActionResult{}, ErrNothingReady
	}
	return GardenActionResult{
		Success:   true,
		XPDelta:   totalXP,
		MessageVi: fmt.Sprintf("Thu hoạch nhanh %d cây thành công (+%d XP)!", harvested, totalXP),
	}, nil
}

func (s *GardenState) actBatchWater(p GardenActionPayload) (GardenActionResult, error) {
	indices := s.resolveBatchIndices(p)
	watered := 0
	for _, idx := range indices {
		pl := &s.Plots[idx]
		if pl.PlantID != "" && !pl.Watered && pl.Progress < ProgressMax {
			pl.Watered = true
			s.addXP(4)
			s.bumpQuest("water_plots", 1)
			watered++
		}
	}
	if watered == 0 {
		return GardenActionResult{}, ErrAlreadyWatered
	}
	return GardenActionResult{
		Success:   true,
		XPDelta:   watered * 4,
		MessageVi: fmt.Sprintf("Tưới nước nhanh %d chậu (+%d XP)!", watered, watered*4),
	}, nil
}

func (s *GardenState) actBatchPlant(p GardenActionPayload) (GardenActionResult, error) {
	plantID := strings.TrimSpace(p.PlantID)
	if plantID == "" {
		plantID = strings.TrimSpace(p.ItemID)
	}
	spec, ok := PlantByID[plantID]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	indices := s.resolveBatchIndices(p)
	planted := 0
	var lastErr error
	for _, idx := range indices {
		pl := &s.Plots[idx]
		if pl.PotID == "" || pl.PlantID != "" {
			continue
		}
		if err := s.plantPlot(pl, spec); err != nil {
			lastErr = err
			break
		}
		planted++
	}
	if planted == 0 {
		if lastErr != nil {
			return GardenActionResult{}, lastErr
		}
		return GardenActionResult{}, ErrRequirementNotMet
	}
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Gieo nhanh %dx %s thành công!", planted, spec.NameVi),
	}, nil
}

func (s *GardenState) actClaimStreak(nowSec int64) (GardenActionResult, error) {
	if s.Streak == nil {
		s.Streak = &StreakState{}
	}
	todayKey := floorDiv(nowSec, 86400)
	if s.Streak.LastClaimDayKey == todayKey {
		return GardenActionResult{}, ErrAlreadyClaimed
	}
	nextDay := 1
	if s.Streak.LastClaimDayKey == todayKey-1 && s.Streak.Day >= 1 && s.Streak.Day < 7 {
		nextDay = s.Streak.Day + 1
	}
	rew := StreakRewardCatalog[nextDay-1]
	s.Streak.Day = nextDay
	s.Streak.LastClaimDayKey = todayKey
	s.Gold += rew.RewardGold
	s.StarDust += rew.RewardDust
	s.Gems += rew.RewardGems
	if rew.BoosterID != "" && rew.BoosterQty > 0 {
		if s.BoostersBag == nil {
			s.BoostersBag = map[string]int{}
		}
		s.BoostersBag[rew.BoosterID] += rew.BoosterQty
	}
	if rew.DecorID != "" {
		if s.DecorsBag == nil {
			s.DecorsBag = map[string]int{}
		}
		s.DecorsBag[rew.DecorID]++
	}
	s.addXP(30 + nextDay*15)
	s.addMasteryPoints(40 * nextDay)
	return GardenActionResult{
		Success:   true,
		XPDelta:   30 + nextDay*15,
		MessageVi: fmt.Sprintf("Nhận thưởng điểm danh Ngày %d/7 thành công!", nextDay),
	}, nil
}

func (s *GardenState) actClaimGardenPass(p GardenActionPayload) (GardenActionResult, error) {
	if p.PassTier == nil {
		return GardenActionResult{}, ErrInvalidAction
	}
	tier := *p.PassTier
	spec, ok := GardenPassByTier[tier]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if s.GardenPass == nil {
		s.GardenPass = &GardenPassState{ClaimedTiers: map[int]bool{}}
	}
	if s.GardenPass.ClaimedTiers == nil {
		s.GardenPass.ClaimedTiers = map[int]bool{}
	}
	if s.GardenPass.ClaimedTiers[tier] {
		return GardenActionResult{}, ErrAlreadyClaimed
	}
	if s.GardenPass.Points < spec.PointsRequired {
		return GardenActionResult{}, ErrRequirementNotMet
	}
	s.GardenPass.ClaimedTiers[tier] = true
	s.Gold += spec.RewardGold
	s.StarDust += spec.RewardDust
	s.Gems += spec.RewardGems
	s.grantRewardItem(spec.RewardKind, spec.RewardItemID, spec.RewardItemQty)
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Đã nhận thưởng Vé Vườn Mây Bậc %d!", tier),
	}, nil
}

func (s *GardenState) actClaimChapterChest(p GardenActionPayload) (GardenActionResult, error) {
	cid := strings.TrimSpace(p.ChapterID)
	if cid == "" {
		cid = strings.TrimSpace(p.ChestID)
	}
	spec, ok := ChapterChestByID[cid]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if s.Campaign == nil {
		s.Campaign = &CampaignProgressState{
			StarsByStage:         map[string]int{},
			BestScoreByStage:     map[string]int{},
			ClaimedChapterChests: map[string]bool{},
		}
	}
	if s.Campaign.ClaimedChapterChests == nil {
		s.Campaign.ClaimedChapterChests = map[string]bool{}
	}
	if s.Campaign.ClaimedChapterChests[cid] {
		return GardenActionResult{}, ErrAlreadyClaimed
	}
	if s.TotalCampaignStars() < spec.StarsRequired {
		return GardenActionResult{}, ErrRequirementNotMet
	}
	s.Campaign.ClaimedChapterChests[cid] = true
	s.Gold += spec.RewardGold
	s.StarDust += spec.RewardDust
	s.Gems += spec.RewardGems
	if spec.BoosterID != "" && spec.BoosterQty > 0 {
		if s.BoostersBag == nil {
			s.BoostersBag = map[string]int{}
		}
		s.BoostersBag[spec.BoosterID] += spec.BoosterQty
	}
	s.addXP(60 + spec.Chapter*30)
	s.addMasteryPoints(100)
	return GardenActionResult{
		Success:   true,
		XPDelta:   60 + spec.Chapter*30,
		MessageVi: fmt.Sprintf("Mở Rương Chương %d (%d Sao) thành công!", spec.Chapter, spec.StarsRequired),
	}, nil
}

func (s *GardenState) achievementProgress(kind string) int {
	switch kind {
	case "plants":
		return len(s.DiscoveredPlants)
	case "hybrids":
		count := 0
		for id, ok := range s.DiscoveredPlants {
			if ok && PlantByID[id].IsHybrid {
				count++
			}
		}
		return count
	case "products":
		return len(s.DiscoveredProducts)
	case "mutations":
		return len(s.DiscoveredMutations)
	case "harvests":
		return s.Stats.TotalHarvests
	case "peak_pot":
		return s.Stats.PeakPotLevel
	case "airships":
		return s.Stats.AirshipsLaunched
	case "campaign_stars":
		return s.TotalCampaignStars()
	case "neighbors":
		return s.Stats.NeighborsHelped
	default:
		return 0
	}
}

func (s *GardenState) actClaimAchievement(p GardenActionPayload) (GardenActionResult, error) {
	aid := strings.TrimSpace(p.AchievementID)
	if aid == "" {
		aid = strings.TrimSpace(p.Milestone)
	}
	spec, ok := AchievementByID[aid]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if s.AchievementsClaimed == nil {
		s.AchievementsClaimed = map[string]bool{}
	}
	if s.AchievementsClaimed[aid] || s.ClaimedAlmanacMilestones[aid] {
		return GardenActionResult{}, ErrAlreadyClaimed
	}
	if s.achievementProgress(spec.Kind) < spec.Target {
		return GardenActionResult{}, ErrRequirementNotMet
	}
	s.AchievementsClaimed[aid] = true
	if _, isLegacy := MilestoneByID[aid]; isLegacy {
		s.ClaimedAlmanacMilestones[aid] = true
	}
	s.Gold += spec.RewardGold
	s.StarDust += spec.RewardDust
	s.Gems += spec.RewardGems
	s.addXP(spec.RewardXP)
	s.addMasteryPoints(50)
	return GardenActionResult{
		Success:   true,
		XPDelta:   spec.RewardXP,
		MessageVi: fmt.Sprintf("Hoàn thành Thành Tựu: %s!", spec.LabelVi),
	}, nil
}

func (s *GardenState) actClaimDailyChest(p GardenActionPayload) (GardenActionResult, error) {
	cid := strings.TrimSpace(p.ChestID)
	if cid == "2" || cid == "4" || cid == "6" {
		cid = "daily_" + cid
	}
	spec, ok := DailyChestByID[cid]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if s.DailyChestsClaimed == nil {
		s.DailyChestsClaimed = map[string]bool{}
	}
	if s.DailyChestsClaimed[cid] {
		return GardenActionResult{}, ErrAlreadyClaimed
	}
	completed := 0
	for _, q := range s.DailyQuests {
		if q.Claimed || q.Progress >= q.Target {
			completed++
		}
	}
	if completed < spec.RequiredCount {
		return GardenActionResult{}, ErrRequirementNotMet
	}
	s.DailyChestsClaimed[cid] = true
	s.Gold += spec.RewardGold
	s.StarDust += spec.RewardDust
	s.Gems += spec.RewardGems
	if spec.BoosterID != "" && spec.BoosterQty > 0 {
		if s.BoostersBag == nil {
			s.BoostersBag = map[string]int{}
		}
		s.BoostersBag[spec.BoosterID] += spec.BoosterQty
	}
	s.addMasteryPoints(spec.MasteryPoints)
	s.addXP(35)
	return GardenActionResult{
		Success:   true,
		XPDelta:   35,
		MessageVi: fmt.Sprintf("Mở Rương Ngày (%d/6 nhiệm vụ) thành công!", spec.RequiredCount),
	}, nil
}

func (s *GardenState) actTradeVisitor(p GardenActionPayload, nowSec int64) (GardenActionResult, error) {
	if p.OfferIndex == nil {
		return GardenActionResult{}, ErrInvalidAction
	}
	visitor, epoch := ActiveVisitorAt(s.GardenSeed, nowSec)
	idx := *p.OfferIndex
	if idx < 0 || idx >= len(visitor.Offers) {
		return GardenActionResult{}, ErrInvalidItem
	}
	if s.VisitorClaims == nil {
		s.VisitorClaims = map[string]bool{}
	}
	claimKey := strconv.FormatInt(epoch, 10) + ":" + strconv.Itoa(idx)
	if s.VisitorClaims[claimKey] {
		return GardenActionResult{}, ErrAlreadyClaimed
	}

	offer := visitor.Offers[idx]
	switch offer.CostKind {
	case "gold":
		if s.Gold < offer.CostAmount {
			return GardenActionResult{}, ErrInsufficientFunds
		}
		s.Gold -= offer.CostAmount
	case "dust":
		if s.StarDust < offer.CostAmount {
			return GardenActionResult{}, ErrInsufficientFunds
		}
		s.StarDust -= offer.CostAmount
	case "gems":
		if s.Gems < offer.CostAmount {
			return GardenActionResult{}, ErrInsufficientFunds
		}
		s.Gems -= offer.CostAmount
	default:
		return GardenActionResult{}, ErrInvalidAction
	}

	s.VisitorClaims[claimKey] = true
	// Prune stale visitor claims older than 4 epochs so map stays compact.
	for k := range s.VisitorClaims {
		parts := strings.SplitN(k, ":", 2)
		if len(parts) == 2 {
			if ep, err := strconv.ParseInt(parts[0], 10, 64); err == nil && ep < epoch-4 {
				delete(s.VisitorClaims, k)
			}
		}
	}

	switch offer.RewardKind {
	case "gems":
		s.Gems += offer.RewardQty
	case "gold":
		s.Gold += offer.RewardQty
	default:
		s.grantRewardItem(offer.RewardKind, offer.RewardID, offer.RewardQty)
	}
	if offer.BonusDust > 0 {
		s.StarDust += offer.BonusDust
	}
	s.addXP(25)
	s.addMasteryPoints(25)
	return GardenActionResult{
		Success:   true,
		XPDelta:   25,
		MessageVi: fmt.Sprintf("Giao dịch thành công với %s: %s", visitor.NameVi, offer.LabelVi),
	}, nil
}

func (s *GardenState) actCompleteCampaignStage(p GardenActionPayload) (GardenActionResult, error) {
	stageID := strings.TrimSpace(p.StageID)
	spec, ok := CampaignByID[stageID]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if p.Stars < 1 || p.Stars > 3 || p.Score < 0 || p.Score > 5_000_000 {
		return GardenActionResult{}, ErrInvalidAction
	}
	if s.Campaign == nil {
		s.Campaign = &CampaignProgressState{
			StarsByStage:         map[string]int{},
			BestScoreByStage:     map[string]int{},
			ClaimedChapterChests: map[string]bool{},
		}
	}
	if s.Campaign.StarsByStage == nil {
		s.Campaign.StarsByStage = map[string]int{}
	}
	if s.Campaign.BestScoreByStage == nil {
		s.Campaign.BestScoreByStage = map[string]int{}
	}

	// Require previous stage cleared (>= 1 star) for sequential stages 2..18.
	if spec.Index > 1 {
		prevSpec := CampaignStageCatalog[spec.Index-2]
		if s.Campaign.StarsByStage[prevSpec.ID] < 1 {
			return GardenActionResult{}, ErrRequirementNotMet
		}
	}

	prevStars := s.Campaign.StarsByStage[stageID]
	xpGain := 0
	if prevStars == 0 {
		s.Gold += spec.FirstClearGold
		s.StarDust += spec.FirstClearDust
		s.Gems += spec.FirstClearGems
		xpGain = 50 + spec.Index*15
		s.addXP(xpGain)
		s.addMasteryPoints(60 + p.Stars*30)
	} else if p.Stars > prevStars {
		xpGain = (p.Stars - prevStars) * 25
		s.addXP(xpGain)
		s.addMasteryPoints((p.Stars - prevStars) * 30)
	} else {
		xpGain = 15
		s.addXP(xpGain)
		s.addMasteryPoints(15)
	}

	if p.Stars > prevStars {
		s.Campaign.StarsByStage[stageID] = p.Stars
	}
	if p.Score > s.Campaign.BestScoreByStage[stageID] {
		s.Campaign.BestScoreByStage[stageID] = p.Score
	}

	// Award 3-star mastery reward once when first achieving 3 stars.
	if p.Stars == 3 && prevStars < 3 {
		s.grantRewardItem(spec.MasteryRewardKind, spec.MasteryRewardID, spec.MasteryRewardQty)
	}
	s.bumpQuest("campaign_stage", 1)

	return GardenActionResult{
		Success:   true,
		XPDelta:   xpGain,
		MessageVi: fmt.Sprintf("Hoàn thành ải %s (%s) đạt %d/3 Sao!", spec.ID, spec.TitleVi, p.Stars),
	}, nil
}

func (s *GardenState) grantRewardItem(kind, itemID string, qty int) {
	if kind == "" || itemID == "" || qty <= 0 {
		return
	}
	switch kind {
	case "booster":
		if s.BoostersBag == nil {
			s.BoostersBag = map[string]int{}
		}
		s.BoostersBag[itemID] += qty
	case "pot":
		if s.SparePots == nil {
			s.SparePots = map[string]int{}
		}
		s.SparePots[itemID] += qty
	case "decor":
		if s.DecorsBag == nil {
			s.DecorsBag = map[string]int{}
		}
		s.DecorsBag[itemID] += qty
	case "pet":
		if _, ok := PetByID[itemID]; ok {
			ps := s.Pets[itemID]
			if ps == nil {
				ps = &PetState{PetID: itemID}
				s.Pets[itemID] = ps
			}
			if !ps.Unlocked {
				ps.Unlocked = true
				ps.Stage = 1
			} else {
				s.Gold += 1800
			}
		}
	}
}
