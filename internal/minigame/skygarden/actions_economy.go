package skygarden

import (
	"fmt"
	"strings"
)

func (s *GardenState) actSellMarket(p GardenActionPayload) (GardenActionResult, error) {
	qty := p.Quantity
	if qty <= 0 {
		qty = 1
	}
	itemID := strings.TrimSpace(p.ItemID)
	kind := strings.ToLower(strings.TrimSpace(p.ItemKind))

	if kind == "rare_crop" || strings.Contains(itemID, ":") || p.Mutation != "" {
		plantID := itemID
		mutStr := strings.ToLower(strings.TrimSpace(p.Mutation))
		if strings.Contains(itemID, ":") {
			parts := strings.SplitN(itemID, ":", 2)
			plantID, mutStr = parts[0], parts[1]
		}
		rareKey := plantID + ":" + mutStr
		spec, ok := PlantByID[plantID]
		if !ok || s.RareCrops[rareKey] < qty {
			return GardenActionResult{}, ErrInsufficientItems
		}
		multBps := MarketPriceMultBps(s.GardenSeed, s.MarketEpoch, plantID)
		mutBps := MutationValueMultiplierBps(MutationTier(mutStr))
		unit := (spec.BaseSell * mutBps / 10000) * multBps / 10000
		if unit < 1 {
			unit = 1
		}
		s.RareCrops[rareKey] -= qty
		s.Gold += unit * qty
		return GardenActionResult{
			Success:   true,
			MessageVi: fmt.Sprintf("Bán %dx %s đột biến trên Chợ Mây (+%d Vàng)", qty, spec.NameVi, unit*qty),
		}, nil
	}

	if kind == "product" || (kind == "" && ProductByID[itemID].ID != "") {
		pr, ok := ProductByID[itemID]
		if !ok || s.Products[itemID] < qty {
			return GardenActionResult{}, ErrInsufficientItems
		}
		multBps := MarketPriceMultBps(s.GardenSeed, s.MarketEpoch, itemID)
		unit := (pr.BaseSell * multBps) / 10000
		if unit < 1 {
			unit = 1
		}
		s.Products[itemID] -= qty
		s.Gold += unit * qty
		return GardenActionResult{
			Success:   true,
			MessageVi: fmt.Sprintf("Bán %dx %s trên Chợ Mây (+%d Vàng)", qty, pr.NameVi, unit*qty),
		}, nil
	}

	spec, ok := PlantByID[itemID]
	if !ok || s.Crops[itemID] < qty {
		return GardenActionResult{}, ErrInsufficientItems
	}
	multBps := MarketPriceMultBps(s.GardenSeed, s.MarketEpoch, itemID)
	unit := (spec.BaseSell * multBps) / 10000
	if unit < 1 {
		unit = 1
	}
	s.Crops[itemID] -= qty
	s.Gold += unit * qty
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Bán %dx %s trên Chợ Mây (+%d Vàng)", qty, spec.NameVi, unit*qty),
	}, nil
}

func (s *GardenState) actUnlockPet(p GardenActionPayload) (GardenActionResult, error) {
	pid := strings.TrimSpace(p.PetID)
	spec, ok := PetByID[pid]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	ps := s.Pets[pid]
	if ps == nil {
		ps = &PetState{PetID: pid}
		s.Pets[pid] = ps
	}
	if ps.Unlocked {
		return GardenActionResult{}, ErrAlreadyClaimed
	}
	if s.Gold < spec.UnlockCost {
		return GardenActionResult{}, ErrInsufficientFunds
	}
	s.Gold -= spec.UnlockCost
	ps.Unlocked = true
	ps.Stage = 1
	s.ActivePetID = pid
	s.addXP(50)
	return GardenActionResult{
		Success:   true,
		XPDelta:   50,
		MessageVi: fmt.Sprintf("Đã nhận nuôi linh thú %s!", spec.NameVi),
	}, nil
}

func (s *GardenState) actEvolvePet(p GardenActionPayload) (GardenActionResult, error) {
	pid := strings.TrimSpace(p.PetID)
	spec, ok := PetByID[pid]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	ps := s.Pets[pid]
	if ps == nil || !ps.Unlocked {
		return GardenActionResult{}, ErrRequirementNotMet
	}
	if ps.Stage >= MaxPetStage {
		return GardenActionResult{}, ErrMaxLevelReached
	}
	cost := spec.EvolveCosts[ps.Stage-1]
	if s.Gold < cost {
		return GardenActionResult{}, ErrInsufficientFunds
	}
	s.Gold -= cost
	ps.Stage++
	s.addXP(75 * ps.Stage)
	return GardenActionResult{
		Success:   true,
		XPDelta:   75 * ps.Stage,
		MessageVi: fmt.Sprintf("%s tiến hóa lên Cấp %d!", spec.NameVi, ps.Stage),
	}, nil
}

func (s *GardenState) actEquipPet(p GardenActionPayload) (GardenActionResult, error) {
	pid := strings.TrimSpace(p.PetID)
	spec, ok := PetByID[pid]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	ps := s.Pets[pid]
	if ps == nil || !ps.Unlocked {
		return GardenActionResult{}, ErrRequirementNotMet
	}
	s.ActivePetID = pid
	return GardenActionResult{
		Success:   true,
		MessageVi: fmt.Sprintf("Đã chọn %s canh giữ Vườn Mây", spec.NameVi),
	}, nil
}

func (s *GardenState) actClaimQuest(p GardenActionPayload) (GardenActionResult, error) {
	qid := strings.TrimSpace(p.QuestID)
	for i := range s.DailyQuests {
		q := &s.DailyQuests[i]
		if q.ID != qid {
			continue
		}
		if q.Claimed {
			return GardenActionResult{}, ErrAlreadyClaimed
		}
		if q.Progress < q.Target {
			return GardenActionResult{}, ErrRequirementNotMet
		}
		q.Claimed = true
		s.Gold += q.RewardGold
		s.StarDust += q.RewardDust
		s.Gems += q.RewardGems
		s.addXP(40)
		return GardenActionResult{
			Success:   true,
			XPDelta:   40,
			MessageVi: fmt.Sprintf("Nhận thưởng nhiệm vụ: %s", q.LabelVi),
		}, nil
	}
	return GardenActionResult{}, ErrInvalidItem
}

func (s *GardenState) actClaimAlmanac(p GardenActionPayload) (GardenActionResult, error) {
	mid := strings.TrimSpace(p.Milestone)
	spec, ok := MilestoneByID[mid]
	if !ok {
		return GardenActionResult{}, ErrInvalidItem
	}
	if s.ClaimedAlmanacMilestones[mid] {
		return GardenActionResult{}, ErrAlreadyClaimed
	}
	count := 0
	switch spec.Kind {
	case "plants":
		count = len(s.DiscoveredPlants)
	case "hybrids":
		for id, ok := range s.DiscoveredPlants {
			if ok && PlantByID[id].IsHybrid {
				count++
			}
		}
	case "products":
		count = len(s.DiscoveredProducts)
	case "mutations":
		count = len(s.DiscoveredMutations)
	}
	if count < spec.Target {
		return GardenActionResult{}, ErrRequirementNotMet
	}
	s.ClaimedAlmanacMilestones[mid] = true
	s.Gold += spec.RewardGold
	s.StarDust += spec.RewardDust
	s.Gems += spec.RewardGems
	s.addXP(spec.RewardXP)
	return GardenActionResult{
		Success:   true,
		XPDelta:   spec.RewardXP,
		MessageVi: fmt.Sprintf("Hoàn thành mốc Sổ Tay: %s!", spec.LabelVi),
	}, nil
}
