package skygarden

import (
	"fmt"
	"slices"
	"strings"
)

func (s *GardenState) hasActionID(actionID string) bool {
	if actionID == "" {
		return false
	}
	return slices.Contains(s.AppliedActionIDs, actionID)
}

func (s *GardenState) recordActionID(actionID string) {
	if actionID == "" {
		return
	}
	s.AppliedActionIDs = append(s.AppliedActionIDs, actionID)
	if len(s.AppliedActionIDs) > MaxActionLog {
		s.AppliedActionIDs = s.AppliedActionIDs[len(s.AppliedActionIDs)-MaxActionLog:]
	}
}

func (s *GardenState) addXP(delta int) {
	if delta <= 0 {
		return
	}
	s.XP += delta
	for {
		need := XPForNextLevel(s.Level)
		if s.XP < need {
			s.NextLevelXP = need
			break
		}
		s.XP -= need
		s.Level++
		s.Gold += 80 + s.Level*35
		s.StarDust += 4 + s.Level/2
		s.Gems += 2
		s.NextLevelXP = XPForNextLevel(s.Level)
	}
}

func (s *GardenState) bumpQuest(id string, delta int) {
	if delta <= 0 {
		return
	}
	for i := range s.DailyQuests {
		if s.DailyQuests[i].ID == id && !s.DailyQuests[i].Claimed {
			s.DailyQuests[i].Progress += delta
			if s.DailyQuests[i].Progress > s.DailyQuests[i].Target {
				s.DailyQuests[i].Progress = s.DailyQuests[i].Target
			}
			return
		}
	}
}

func (s *GardenState) validateUnlockedPlot(plotIdx *int) (*PlotState, error) {
	if plotIdx == nil {
		return nil, ErrInvalidPlot
	}
	idx := *plotIdx
	if idx < 0 || idx >= len(s.Plots) || idx >= TotalPlots || idx >= s.UnlockedTiers*PlotsPerTier {
		return nil, ErrInvalidPlot
	}
	return &s.Plots[idx], nil
}

// ApplyAction catches the garden up to nowSec and executes one idempotent player action.
func ApplyAction(s *GardenState, payload GardenActionPayload, nowSec int64) (GardenActionResult, error) {
	if s == nil {
		return GardenActionResult{}, ErrInvalidAction
	}
	if nowSec < s.LastTickSec {
		nowSec = s.LastTickSec
	}
	AdvanceGarden(s, s.LastTickSec, nowSec)

	actID := strings.TrimSpace(payload.ActionID)
	if s.hasActionID(actID) {
		return GardenActionResult{
			Deduplicated: true,
			ActionType:   payload.Type,
			MessageVi:    "Hành động đã được xử lý trước đó",
			Success:      true,
		}, nil
	}

	goldBefore, dustBefore, gemsBefore := s.Gold, s.StarDust, s.Gems
	actType := strings.ToLower(strings.TrimSpace(payload.Type))
	var (
		res GardenActionResult
		err error
	)

	switch actType {
	case "unlock_tier":
		res, err = s.actUnlockTier(payload)
	case "place_pot":
		res, err = s.actPlacePot(payload)
	case "buy_item":
		res, err = s.actBuyItem(payload)
	case "plant":
		res, err = s.actPlant(payload)
	case "water":
		res, err = s.actWater(payload)
	case "clear_pest":
		res, err = s.actClearPest(payload)
	case "harvest":
		res, err = s.actHarvest(payload)
	case "enhance_pot":
		res, err = s.actEnhancePot(payload)
	case "inlay_gem":
		res, err = s.actInlayGem(payload)
	case "start_hybrid":
		res, err = s.actStartHybrid(payload)
	case "collect_hybrid":
		res, err = s.actCollectHybrid()
	case "buy_machine":
		res, err = s.actBuyMachine(payload)
	case "start_craft":
		res, err = s.actStartCraft(payload)
	case "collect_craft":
		res, err = s.actCollectCraft(payload)
	case "fulfill_airship":
		res, err = s.actFulfillAirship(payload)
	case "sell_market":
		res, err = s.actSellMarket(payload)
	case "unlock_pet":
		res, err = s.actUnlockPet(payload)
	case "evolve_pet":
		res, err = s.actEvolvePet(payload)
	case "equip_pet":
		res, err = s.actEquipPet(payload)
	case "claim_quest":
		res, err = s.actClaimQuest(payload)
	case "claim_almanac":
		res, err = s.actClaimAlmanac(payload)

	// New v2.0 Actions
	case "buy_decor":
		res, err = s.actBuyDecor(payload)
	case "place_decor":
		res, err = s.actPlaceDecor(payload)
	case "remove_decor":
		res, err = s.actRemoveDecor(payload)
	case "buy_booster":
		res, err = s.actBuyBooster(payload)
	case "use_booster":
		res, err = s.actUseBooster(payload, nowSec)
	case "batch_harvest":
		res, err = s.actBatchHarvest(payload)
	case "batch_water":
		res, err = s.actBatchWater(payload)
	case "batch_plant":
		res, err = s.actBatchPlant(payload)
	case "claim_streak":
		res, err = s.actClaimStreak(nowSec)
	case "claim_garden_pass":
		res, err = s.actClaimGardenPass(payload)
	case "claim_chapter_chest":
		res, err = s.actClaimChapterChest(payload)
	case "claim_achievement":
		res, err = s.actClaimAchievement(payload)
	case "claim_daily_chest":
		res, err = s.actClaimDailyChest(payload)
	case "trade_visitor":
		res, err = s.actTradeVisitor(payload, nowSec)
	case "complete_campaign_stage":
		res, err = s.actCompleteCampaignStage(payload)

	default:
		return GardenActionResult{}, ErrInvalidAction
	}

	if err != nil {
		return GardenActionResult{}, err
	}

	s.ActionSeq++
	s.recordActionID(actID)
	s.enforceInvariants()
	s.ProsperityScore = ComputeProsperityScore(s)

	res.ActionType = actType
	res.GoldDelta = s.Gold - goldBefore
	res.DustDelta = s.StarDust - dustBefore
	res.GemsDelta = s.Gems - gemsBefore
	if res.GoldDelta > 0 {
		s.Stats.TotalGoldEarned += res.GoldDelta
	}
	return res, nil
}

func (s *GardenState) actUnlockTier(p GardenActionPayload) (GardenActionResult, error) {
	if s.UnlockedTiers >= NumTiers {
		return GardenActionResult{}, ErrMaxLevelReached
	}
	target := s.UnlockedTiers
	if p.TierIndex != nil && *p.TierIndex != target {
		return GardenActionResult{}, ErrRequirementNotMet
	}
	spec := TierCatalog[target]
	cost := spec.UnlockGold
	if s.Level >= spec.UnlockLevel || (spec.UnlockStars > 0 && s.TotalCampaignStars() >= spec.UnlockStars) {
		cost = 0
	} else if s.Gold < cost {
		return GardenActionResult{}, ErrInsufficientFunds
	}
	s.Gold -= cost
	s.UnlockedTiers++
	s.addXP(40 + target*20)
	return GardenActionResult{
		Success:   true,
		XPDelta:   40 + target*20,
		MessageVi: fmt.Sprintf("Mở khóa thành công %s!", spec.NameVi),
	}, nil
}

func (s *GardenState) actPlacePot(p GardenActionPayload) (GardenActionResult, error) {
	pl, err := s.validateUnlockedPlot(p.PlotIndex)
	if err != nil {
		return GardenActionResult{}, err
	}
	potID := strings.TrimSpace(p.PotID)
	if potID == "" {
		potID = strings.TrimSpace(p.ItemID)
	}
	spec, ok := PotByID[potID]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if pl.PlantID != "" {
		return GardenActionResult{}, ErrPlotOccupied
	}
	if s.SparePots[potID] <= 0 {
		if s.Gold < spec.Cost {
			return GardenActionResult{}, ErrInsufficientFunds
		}
		s.Gold -= spec.Cost
	} else {
		s.SparePots[potID]--
	}
	// Return replaced pot to spare bag if plot already held a different pot.
	if pl.PotID != "" {
		s.SparePots[pl.PotID]++
	}
	pl.PotID = potID
	pl.PotLevel = 0
	pl.PotPityBps = 0
	pl.GemID = ""
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Đã đặt %s tại ô #%d", spec.NameVi, pl.PlotIndex+1),
	}, nil
}

func (s *GardenState) actBuyItem(p GardenActionPayload) (GardenActionResult, error) {
	qty := p.Quantity
	if qty <= 0 {
		qty = 1
	}
	if qty > 99 {
		qty = 99
	}
	itemID := strings.TrimSpace(p.ItemID)
	kind := strings.ToLower(strings.TrimSpace(p.ItemKind))

	if kind == "decor" || (kind == "" && DecorByID[itemID].ID != "") {
		return s.actBuyDecor(GardenActionPayload{DecorID: itemID, Quantity: qty})
	}
	if kind == "booster" || (kind == "" && BoosterByID[itemID].ID != "") {
		return s.actBuyBooster(GardenActionPayload{BoosterID: itemID, Quantity: qty})
	}
	if kind == "pot" || (kind == "" && PotByID[itemID].ID != "") {
		spec, ok := PotByID[itemID]
		if !ok {
			return GardenActionResult{}, ErrInvalidItem
		}
		total := spec.Cost * qty
		if s.Gold < total {
			return GardenActionResult{}, ErrInsufficientFunds
		}
		s.Gold -= total
		s.SparePots[itemID] += qty
		return GardenActionResult{
			Success:   true,
			MessageVi: fmt.Sprintf("Đã mua %dx %s", qty, spec.NameVi),
		}, nil
	}
	if kind == "gem" || (kind == "" && GemByID[itemID].ID != "") {
		spec, ok := GemByID[itemID]
		if !ok {
			return GardenActionResult{}, ErrInvalidItem
		}
		totalGold := spec.CostGold * qty
		if s.Gold >= totalGold {
			s.Gold -= totalGold
		} else if s.Gems >= spec.CostGems*qty {
			s.Gems -= spec.CostGems * qty
		} else {
			return GardenActionResult{}, ErrInsufficientFunds
		}
		s.GemsBag[itemID] += qty
		return GardenActionResult{
			Success:   true,
			MessageVi: fmt.Sprintf("Đã mua %dx %s", qty, spec.NameVi),
		}, nil
	}

	// Default: seed purchase
	spec, ok := PlantByID[itemID]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if spec.IsHybrid {
		if !s.DiscoveredPlants[itemID] {
			return GardenActionResult{}, ErrRequirementNotMet
		}
	} else if spec.Tier >= s.UnlockedTiers {
		return GardenActionResult{}, ErrRequirementNotMet
	}
	total := spec.SeedCost * qty
	if s.Gold < total {
		return GardenActionResult{}, ErrInsufficientFunds
	}
	s.Gold -= total
	s.Seeds[itemID] += qty
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Đã mua %dx hạt %s", qty, spec.NameVi),
	}, nil
}

func (s *GardenState) plantPlot(pl *PlotState, spec PlantSpec) error {
	if pl.PotID == "" {
		return ErrPotRequired
	}
	if pl.PlantID != "" {
		return ErrPlotOccupied
	}
	if s.Seeds[spec.ID] <= 0 {
		// Allow direct gold auto-buy for unlocked base seeds (or discovered hybrids).
		if spec.IsHybrid && !s.DiscoveredPlants[spec.ID] {
			return ErrInsufficientItems
		}
		if !spec.IsHybrid && spec.Tier >= s.UnlockedTiers {
			return ErrRequirementNotMet
		}
		if s.Gold < spec.SeedCost {
			return ErrInsufficientFunds
		}
		s.Gold -= spec.SeedCost
	} else {
		s.Seeds[spec.ID]--
	}

	tierIdx := pl.PlotIndex / PlotsPerTier
	if tierIdx >= NumTiers {
		tierIdx = NumTiers - 1
	}
	isStormOrRain := s.Weather.ID == WeatherRainy || s.Weather.ID == WeatherAuroraStorm
	autoWater := s.Weather.AutoWater || (isStormOrRain && (TierCatalog[tierIdx].AutoWaterOnStorm || pl.PotID == "thunder_gold"))

	s.PlantCounter++
	pl.PlantID = spec.ID
	pl.PlantSeq = s.PlantCounter
	pl.Progress = 0
	pl.ProgressRem = 0
	pl.Watered = autoWater
	pl.Mutation = MutationNone
	pl.Pest = PestNone
	pl.StealLocked = false
	pl.StolenCount = 0
	pl.BoostFert = false
	pl.BoostMut = false
	s.DiscoveredPlants[spec.ID] = true
	return nil
}

func (s *GardenState) actPlant(p GardenActionPayload) (GardenActionResult, error) {
	pl, err := s.validateUnlockedPlot(p.PlotIndex)
	if err != nil {
		return GardenActionResult{}, err
	}
	plantID := strings.TrimSpace(p.PlantID)
	if plantID == "" {
		plantID = strings.TrimSpace(p.ItemID)
	}
	spec, ok := PlantByID[plantID]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if err := s.plantPlot(pl, spec); err != nil {
		return GardenActionResult{}, err
	}
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Đã gieo %s tại ô #%d", spec.NameVi, pl.PlotIndex+1),
	}, nil
}

func (s *GardenState) actWater(p GardenActionPayload) (GardenActionResult, error) {
	pl, err := s.validateUnlockedPlot(p.PlotIndex)
	if err != nil {
		return GardenActionResult{}, err
	}
	if pl.PlantID == "" {
		return GardenActionResult{}, ErrPlotEmpty
	}
	if pl.Watered {
		return GardenActionResult{}, ErrAlreadyWatered
	}
	pl.Watered = true
	s.addXP(4)
	s.bumpQuest("water_plots", 1)
	return GardenActionResult{
		Success:   true,
		XPDelta:   4,
		MessageVi: fmt.Sprintf("Đã tưới nước cho ô #%d (+20%% tốc độ lớn)", pl.PlotIndex+1),
	}, nil
}

func (s *GardenState) actClearPest(p GardenActionPayload) (GardenActionResult, error) {
	pl, err := s.validateUnlockedPlot(p.PlotIndex)
	if err != nil {
		return GardenActionResult{}, err
	}
	if pl.Pest == PestNone {
		return GardenActionResult{}, ErrNoPestOnPlot
	}
	pet := s.activePetBonuses()
	rewardGold := 25
	if pl.Pest == PestCrow {
		rewardGold = 40
	}
	if pet.pestRewardBps > 0 {
		rewardGold = (rewardGold * (10000 + pet.pestRewardBps)) / 10000
	}
	pl.Pest = PestNone
	s.Gold += rewardGold
	s.StarDust += 2
	s.addXP(12)
	s.Stats.PestsCleared++
	s.bumpQuest("help_or_pest", 1)
	return GardenActionResult{
		Success:   true,
		XPDelta:   12,
		MessageVi: fmt.Sprintf("Đã dọn sâu hại ô #%d (+%d Vàng, +2 Bụi Sao)", pl.PlotIndex+1, rewardGold),
	}, nil
}

type harvestOutcome struct {
	spec   PlantSpec
	yield  int
	xpGain int
	mut    MutationTier
}

func (s *GardenState) harvestPlot(pl *PlotState) harvestOutcome {
	spec := PlantByID[pl.PlantID]
	pm := plotModifiers(*pl)
	pet := s.activePetBonuses()
	tierIdx := pl.PlotIndex / PlotsPerTier
	if tierIdx >= NumTiers {
		tierIdx = NumTiers - 1
	}
	tSpec := TierCatalog[tierIdx]
	dBonus := s.decorBonusesForTier(tierIdx)

	// Base yield is 2 crops (minus 1 if stolen, guaranteeing >= 1 crop so owner is never soft-locked).
	yield := 2 - pl.StolenCount
	if yield < 1 {
		yield = 1
	}
	if pl.BoostFert {
		yield += 2
	}
	if pl.PotID == "galaxy_throne" && pl.PotLevel >= MaxPotLevel {
		yield++
	}
	s.Crops[spec.ID] += yield
	s.DiscoveredPlants[spec.ID] = true

	totalGoldBonusBps := pm.goldBonusBps + tSpec.GoldBonusBps + dBonus.goldBonusBps + pet.goldBonusBps
	bonusGold := (spec.BaseSell * totalGoldBonusBps) / 10000
	dustGain := 1 + tSpec.BonusDustHarvest + dBonus.bonusDustHarvest
	masteryGain := 10
	if pl.Mutation != MutationNone {
		rareKey := spec.ID + ":" + string(pl.Mutation)
		s.RareCrops[rareKey]++
		s.DiscoveredMutations[string(pl.Mutation)] = true
		s.Stats.RareHarvests++
		if pl.Mutation == MutationPrism {
			dustGain = 5 + tSpec.BonusDustHarvest + dBonus.bonusDustHarvest
		} else {
			dustGain = 3 + tSpec.BonusDustHarvest + dBonus.bonusDustHarvest
		}
		masteryGain += 15
		bonusGold += (spec.BaseSell * (MutationValueMultiplierBps(pl.Mutation) - 10000)) / 20000
	}
	s.StarDust += dustGain
	if bonusGold > 0 {
		s.Gold += bonusGold
	}

	totalXPBps := s.Weather.XPBonusBps + pm.xpBonusBps + tSpec.XPBonusBps + dBonus.xpBonusBps + pet.xpBonusBps
	xpGain := (spec.XP * (10000 + totalXPBps)) / 10000
	if xpGain < 1 {
		xpGain = 1
	}
	s.addXP(xpGain)
	s.addMasteryPoints(masteryGain)
	s.Stats.TotalHarvests++
	s.bumpQuest("harvest_crops", 1)

	mut := pl.Mutation
	pl.PlantID = ""
	pl.Progress = 0
	pl.ProgressRem = 0
	pl.Watered = false
	pl.Mutation = MutationNone
	pl.Pest = PestNone
	pl.StealLocked = false
	pl.StolenCount = 0
	pl.BoostFert = false
	pl.BoostMut = false

	return harvestOutcome{spec: spec, yield: yield, xpGain: xpGain, mut: mut}
}

func (s *GardenState) actHarvest(p GardenActionPayload) (GardenActionResult, error) {
	pl, err := s.validateUnlockedPlot(p.PlotIndex)
	if err != nil {
		return GardenActionResult{}, err
	}
	if pl.PlantID == "" {
		return GardenActionResult{}, ErrPlotEmpty
	}
	if pl.Progress < ProgressMax {
		return GardenActionResult{}, ErrNotRipe
	}
	out := s.harvestPlot(pl)
	msg := fmt.Sprintf("Thu hoạch %dx %s (+%d XP)", out.yield, out.spec.NameVi, out.xpGain)
	if out.mut != MutationNone {
		msg = fmt.Sprintf("Thu hoạch đột biến %s %s (+%d XP)", out.mut, out.spec.NameVi, out.xpGain)
	}
	return GardenActionResult{
		Success:   true,
		XPDelta:   out.xpGain,
		MessageVi: msg,
	}, nil
}

func (s *GardenState) actEnhancePot(p GardenActionPayload) (GardenActionResult, error) {
	pl, err := s.validateUnlockedPlot(p.PlotIndex)
	if err != nil {
		return GardenActionResult{}, err
	}
	if pl.PotID == "" {
		return GardenActionResult{}, ErrPotRequired
	}
	if pl.PotLevel >= MaxPotLevel {
		return GardenActionResult{}, ErrMaxLevelReached
	}
	potSpec := PotByID[pl.PotID]
	goldCost, dustCost := EnhancePotCost(potSpec.Tier, pl.PotLevel)
	if s.Gold < goldCost || s.StarDust < dustCost {
		return GardenActionResult{}, ErrInsufficientFunds
	}
	s.Gold -= goldCost
	s.StarDust -= dustCost

	chance := EnhanceSuccessBps(pl.PotLevel, pl.PotPityBps)
	if s.ActiveBuffs != nil && s.ActiveBuffs.LuckyEnhanceCharges > 0 {
		s.ActiveBuffs.LuckyEnhanceCharges--
		chance += 2500
		if chance > 10000 {
			chance = 10000
		}
	}

	salt := uint32(pl.PlotIndex+1)*7919 ^ uint32(s.ActionSeq+1)*104729 ^ uint32(pl.PotLevel+1)*31
	roll := int(SkyHash32(s.GardenSeed^0x3b2a, salt) % 10000)
	if roll < chance {
		pl.PotLevel++
		pl.PotPityBps = 0
		if pl.PotLevel > s.Stats.PeakPotLevel {
			s.Stats.PeakPotLevel = pl.PotLevel
		}
		s.addXP(20 + pl.PotLevel*5)
		return GardenActionResult{
			Success:   true,
			XPDelta:   20 + pl.PotLevel*5,
			MessageVi: fmt.Sprintf("Cường hóa %s lên +%d thành công!", potSpec.NameVi, pl.PotLevel),
		}, nil
	}
	// On failure: level NEVER drops, pity increases +2000 bps.
	pl.PotPityBps += 2000
	if pl.PotPityBps > 10000 {
		pl.PotPityBps = 10000
	}
	return GardenActionResult{
		Success:   false,
		MessageVi: fmt.Sprintf("Cường hóa %s chưa thành công (giữ nguyên +%d, tích lũy bảo hiểm +20%%)", potSpec.NameVi, pl.PotLevel),
	}, nil
}

func (s *GardenState) actInlayGem(p GardenActionPayload) (GardenActionResult, error) {
	pl, err := s.validateUnlockedPlot(p.PlotIndex)
	if err != nil {
		return GardenActionResult{}, err
	}
	if pl.PotID == "" {
		return GardenActionResult{}, ErrPotRequired
	}
	gemID := strings.TrimSpace(p.GemID)
	if gemID == "" {
		gemID = strings.TrimSpace(p.ItemID)
	}
	spec, ok := GemByID[gemID]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if s.GemsBag[gemID] <= 0 {
		if s.Gold >= spec.CostGold {
			s.Gold -= spec.CostGold
		} else if s.Gems >= spec.CostGems {
			s.Gems -= spec.CostGems
		} else {
			return GardenActionResult{}, ErrInsufficientFunds
		}
	} else {
		s.GemsBag[gemID]--
	}
	if pl.GemID != "" {
		s.GemsBag[pl.GemID]++
	}
	pl.GemID = gemID
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Đã khảm %s vào chậu ô #%d", spec.NameVi, pl.PlotIndex+1),
	}, nil
}

func (s *GardenState) actStartHybrid(p GardenActionPayload) (GardenActionResult, error) {
	if s.HybridBench.ActiveHybridID != "" || s.HybridBench.ReadyHybridID != "" {
		return GardenActionResult{}, ErrMachineBusy
	}
	a, b := strings.TrimSpace(p.ParentA), strings.TrimSpace(p.ParentB)
	hybrid, ok := HybridRecipeByAB[a+"+"+b]
	if !ok {
		return GardenActionResult{}, ErrInvalidHybridPair
	}
	if s.Crops[a] < 1 || s.Crops[b] < 1 || (a == b && s.Crops[a] < 2) {
		return GardenActionResult{}, ErrInsufficientItems
	}
	s.Crops[a]--
	s.Crops[b]--
	s.HybridBench = HybridBenchState{
		ActiveHybridID: hybrid.ID,
		ParentA:        a,
		ParentB:        b,
		RemainingSec:   HybridCraftSec,
	}
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Bắt đầu lai tạo giống bí mật %s (%ds)", hybrid.NameVi, HybridCraftSec),
	}, nil
}

func (s *GardenState) actCollectHybrid() (GardenActionResult, error) {
	hid := s.HybridBench.ReadyHybridID
	if hid == "" {
		return GardenActionResult{}, ErrNothingReady
	}
	spec := PlantByID[hid]
	s.HybridBench = HybridBenchState{}
	s.Seeds[hid] += 2
	s.DiscoveredPlants[hid] = true
	s.Stats.HybridsBred++
	s.StarDust += 6
	s.addXP(spec.XP)
	s.addMasteryPoints(45)
	return GardenActionResult{
		Success:   true,
		XPDelta:   spec.XP,
		MessageVi: fmt.Sprintf("Lai tạo thành công! Nhận 2 hạt %s và mở khóa Sổ Tay", spec.NameVi),
	}, nil
}

func (s *GardenState) actBuyMachine(p GardenActionPayload) (GardenActionResult, error) {
	mid := strings.TrimSpace(p.MachineID)
	if mid == "" {
		mid = strings.TrimSpace(p.ItemID)
	}
	spec, ok := MachineByID[mid]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	ms := s.Machines[mid]
	if ms == nil {
		ms = &MachineState{MachineID: mid}
		s.Machines[mid] = ms
	}
	if ms.Owned {
		return GardenActionResult{}, ErrAlreadyClaimed
	}
	if s.Gold < spec.Cost {
		return GardenActionResult{}, ErrInsufficientFunds
	}
	s.Gold -= spec.Cost
	ms.Owned = true
	s.addXP(35)
	return GardenActionResult{
		Success:   true,
		XPDelta:   35,
		MessageVi: fmt.Sprintf("Đã mở khóa %s!", spec.NameVi),
	}, nil
}

func (s *GardenState) actStartCraft(p GardenActionPayload) (GardenActionResult, error) {
	rid := strings.TrimSpace(p.RecipeID)
	if rid == "" {
		rid = strings.TrimSpace(p.ItemID)
	}
	pr, ok := ProductByID[rid]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	ms := s.Machines[pr.MachineID]
	if ms == nil || !ms.Owned {
		return GardenActionResult{}, ErrMachineNotOwned
	}
	if ms.ActiveRecipeID != "" || ms.ReadyOutputID != "" {
		return GardenActionResult{}, ErrMachineBusy
	}
	for cropID, need := range pr.Ingredients {
		if s.Crops[cropID] < need {
			return GardenActionResult{}, ErrInsufficientItems
		}
	}
	for cropID, need := range pr.Ingredients {
		s.Crops[cropID] -= need
	}
	ms.ActiveRecipeID = pr.ID
	ms.RemainingSec = int64(pr.CraftSec)
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Đang chế biến %s (%ds)", pr.NameVi, pr.CraftSec),
	}, nil
}

func (s *GardenState) actCollectCraft(p GardenActionPayload) (GardenActionResult, error) {
	mid := strings.TrimSpace(p.MachineID)
	if mid == "" {
		mid = strings.TrimSpace(p.ItemID)
	}
	ms := s.Machines[mid]
	if ms == nil || !ms.Owned {
		return GardenActionResult{}, ErrMachineNotOwned
	}
	if ms.ReadyOutputID == "" {
		return GardenActionResult{}, ErrNothingReady
	}
	pr := ProductByID[ms.ReadyOutputID]
	ms.ReadyOutputID = ""
	s.Products[pr.ID]++
	s.DiscoveredProducts[pr.ID] = true
	s.Stats.ProductsCrafted++
	s.StarDust += 2
	s.addXP(pr.XP)
	s.addMasteryPoints(20)
	s.bumpQuest("craft_products", 1)
	return GardenActionResult{
		Success:   true,
		XPDelta:   pr.XP,
		MessageVi: fmt.Sprintf("Đã nhận thành phẩm %s (+%d XP)", pr.NameVi, pr.XP),
	}, nil
}

func (s *GardenState) actFulfillAirship(p GardenActionPayload) (GardenActionResult, error) {
	if p.CrateIndex == nil || *p.CrateIndex < 0 || *p.CrateIndex >= len(s.Airship.Crates) {
		return GardenActionResult{}, ErrInvalidAction
	}
	crate := &s.Airship.Crates[*p.CrateIndex]
	if crate.Fulfilled {
		return GardenActionResult{}, ErrAlreadyClaimed
	}
	if crate.ItemKind == "product" {
		if s.Products[crate.ItemID] < crate.Quantity {
			return GardenActionResult{}, ErrInsufficientItems
		}
		s.Products[crate.ItemID] -= crate.Quantity
	} else {
		if s.Crops[crate.ItemID] < crate.Quantity {
			return GardenActionResult{}, ErrInsufficientItems
		}
		s.Crops[crate.ItemID] -= crate.Quantity
	}

	pet := s.activePetBonuses()
	airshipBonusBps := pet.airshipBonusBps + s.globalAirshipDecorBonus()
	goldReward := (crate.RewardGold * (10000 + airshipBonusBps)) / 10000
	crate.Fulfilled = true
	s.Gold += goldReward
	s.StarDust += crate.RewardDust
	s.addXP(crate.RewardXP)
	s.addMasteryPoints(15)
	s.bumpQuest("airship_crates", 1)

	allDone := true
	for _, c := range s.Airship.Crates {
		if !c.Fulfilled {
			allDone = false
			break
		}
	}
	xpTotal := crate.RewardXP
	msg := fmt.Sprintf("Đã chất kiện hàng #%d lên Khinh Khí Cầu (+%d Vàng)", crate.CrateIndex+1, goldReward)
	if allDone {
		grandGold := (s.Airship.GrandRewardGold * (10000 + airshipBonusBps)) / 10000
		grandDust := s.Airship.GrandRewardDust
		grandGems := s.Airship.GrandRewardGems
		s.Gold += grandGold
		s.StarDust += grandDust
		s.Gems += grandGems
		s.addXP(s.Airship.GrandRewardXP)
		s.addMasteryPoints(60)
		xpTotal += s.Airship.GrandRewardXP
		s.Stats.AirshipsLaunched++
		nextSeq := s.Airship.OrderSeq + 1
		s.Airship = generateAirshipOrder(s.GardenSeed, nextSeq, s.UnlockedTiers, s.Machines)
		msg = fmt.Sprintf("Khinh Khí Cầu cất cánh! Nhận Rương Lớn +%d Vàng, +%d Bụi Sao, +%d Ngọc", grandGold, grandDust, grandGems)
	}
	return GardenActionResult{
		Success:   true,
		XPDelta:   xpTotal,
		MessageVi: msg,
	}, nil
}
