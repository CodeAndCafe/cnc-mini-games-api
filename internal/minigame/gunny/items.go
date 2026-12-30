package gunny

import (
	"fmt"
	"math"
)

// ApplyUseItem validates and executes one of the 16 battle items on the active actor.
func ApplyUseItem(g *GameState, actor *ActorState, itemID ItemID) error {
	spec, ok := GetItem(itemID)
	if !ok {
		return ErrInvalidAction
	}
	if actor.Status.SealedTurns > 0 {
		return ErrItemSealed
	}
	if actor.Energy < spec.EnergyCost {
		return ErrInsufficientEnergy
	}

	// Utility cooldown / charge checks
	if itemID == ItemFly {
		if actor.FlyCooldown > 0 {
			return ErrItemOnCooldown
		}
		if g.TurnMods.IsFly {
			return ErrInvalidAction
		}
	} else if spec.InitialCharges > 0 {
		rem := actor.ItemCharges[itemID]
		if rem <= 0 {
			return ErrItemNoCharges
		}
	}

	// Prevent invalid combo stacking
	switch itemID {
	case ItemAddTwo, ItemAddOne:
		if g.TurnMods.IsFly || g.TurnMods.IsFrost {
			return ErrInvalidAction
		}
		if g.TurnMods.ShootCount+spec.AddShoots > 5 {
			return ErrInvalidAction
		}
	case ItemTriple:
		if g.TurnMods.IsFly || g.TurnMods.IsFrost || g.TurnMods.IsPow || g.TurnMods.BallCount >= 3 {
			return ErrInvalidAction
		}
	case ItemFrost:
		if g.TurnMods.IsFrost {
			return ErrInvalidAction
		}
	case ItemGuide:
		if g.TurnMods.ControlBall || g.TurnMods.IsFly {
			return ErrInvalidAction
		}
	case ItemPierce:
		if g.TurnMods.IgnoreArmor || g.TurnMods.IsFly || g.TurnMods.IsFrost {
			return ErrInvalidAction
		}
	}

	// Deduct energy, charges, and accumulate delay
	g.LastShotReplay = nil
	g.StatusTicks = nil
	actor.Energy -= spec.EnergyCost
	g.TurnMods.ItemDelayAdded += spec.DelayCost
	g.TurnMods.UsedItems = append(g.TurnMods.UsedItems, itemID)
	if spec.InitialCharges > 0 {
		actor.ItemCharges[itemID] = actor.ItemCharges[itemID] - 1
	}

	switch itemID {
	case ItemAddTwo, ItemAddOne:
		g.TurnMods.ShootCount += spec.AddShoots
		g.TurnMods.ShootMinus *= spec.ShootMinusMult
	case ItemTriple:
		g.TurnMods.BallCount = 3
		g.TurnMods.DamagePlus *= spec.DamagePlusMult
	case ItemDmg50, ItemDmg40, ItemDmg30, ItemDmg20, ItemDmg10:
		g.TurnMods.DamagePlus += spec.DamagePlusAdd
	case ItemFly:
		g.TurnMods.IsFly = true
		g.TurnMods.IsFrost = false
		g.TurnMods.IsPow = false
		g.TurnMods.ShootCount = 1
		g.TurnMods.BallCount = 1
		actor.FlyCooldown = spec.CooldownTurns
		g.pushEvent("item", actor.ID,
			fmt.Sprintf("%s kích hoạt Máy Bay Giấy!", actor.DisplayName),
			fmt.Sprintf("%s armed Paper Airplane Fly!", actor.DisplayName))
	case ItemFrost:
		g.TurnMods.IsFrost = true
		g.TurnMods.IsFly = false
		g.TurnMods.IsPow = false
		g.TurnMods.ShootCount = 1
		g.TurnMods.BallCount = 1
		g.pushEvent("item", actor.ID,
			fmt.Sprintf("%s nạp Đạn Băng!", actor.DisplayName),
			fmt.Sprintf("%s loaded Frost Bomb!", actor.DisplayName))
	case ItemHeal:
		applyHealItem(g, actor)
	case ItemHide:
		actor.Status.StealthTurns = 2
		g.pushEvent("item", actor.ID,
			fmt.Sprintf("%s kích hoạt Tàng Hình (2 lượt)!", actor.DisplayName),
			fmt.Sprintf("%s activated Stealth (2 turns)!", actor.DisplayName))
	case ItemGuide:
		g.TurnMods.ControlBall = true
		g.TurnMods.ShootMinus *= spec.ShootMinusMult
		g.pushEvent("item", actor.ID,
			fmt.Sprintf("%s kích hoạt Dẫn Đường tự tìm mục tiêu!", actor.DisplayName),
			fmt.Sprintf("%s activated Homing Guide!", actor.DisplayName))
	case ItemPierce:
		g.TurnMods.IgnoreArmor = true
		g.pushEvent("item", actor.ID,
			fmt.Sprintf("%s kích hoạt Xuyên Giáp!", actor.DisplayName),
			fmt.Sprintf("%s activated Armor Pierce!", actor.DisplayName))
	case ItemNoHole:
		actor.Status.NoHoleTurns = 2
		g.pushEvent("item", actor.ID,
			fmt.Sprintf("%s kích hoạt khiên Miễn Hố (2 lượt)!", actor.DisplayName),
			fmt.Sprintf("%s activated No-Hole Shield (2 turns)!", actor.DisplayName))
	case ItemVane:
		g.WindTenths = -g.WindTenths
		g.NextWindTenths = -g.NextWindTenths
		g.pushEvent("item", actor.ID,
			fmt.Sprintf("%s dùng Đổi Gió -> Gió đảo chiều thành %.1f!", actor.DisplayName, float64(g.WindTenths)/10.0),
			fmt.Sprintf("%s used Wind Vane -> Wind flipped to %.1f!", actor.DisplayName, float64(g.WindTenths)/10.0))
	}

	return nil
}

func applyHealItem(g *GameState, actor *ActorState) {
	// Heal +380 HP self when solo, or +280 HP self & ALL living teammates within 260px!
	nearbyAllies := make([]int, 0, 3)
	for i := range g.Actors {
		a := &g.Actors[i]
		if !a.Alive || a.ID == actor.ID || a.Team != actor.Team || a.Kind != ActorKindPlayer {
			continue
		}
		if math.Hypot(float64(a.X-actor.X), float64(a.Y-actor.Y)) <= 260.0 {
			nearbyAllies = append(nearbyAllies, i)
		}
	}
	if len(nearbyAllies) > 0 {
		actor.HP = minInt(actor.MaxHP, actor.HP+280)
		for _, idx := range nearbyAllies {
			ally := &g.Actors[idx]
			ally.HP = minInt(ally.MaxHP, ally.HP+280)
		}
		if len(nearbyAllies) == 1 {
			allyName := g.Actors[nearbyAllies[0]].DisplayName
			g.pushEvent("item", actor.ID,
				fmt.Sprintf("%s dùng Thiên Sứ Hồi Máu (+280 HP cho bản thân và %s)!", actor.DisplayName, allyName),
				fmt.Sprintf("%s used Angel Heal (+280 HP to self and %s)!", actor.DisplayName, allyName))
			return
		}
		g.pushEvent("item", actor.ID,
			fmt.Sprintf("%s dùng Thiên Sứ Hồi Máu (+280 HP cho bản thân và %d đồng đội)!", actor.DisplayName, len(nearbyAllies)),
			fmt.Sprintf("%s used Angel Heal (+280 HP to self and %d allies)!", actor.DisplayName, len(nearbyAllies)))
		return
	}
	actor.HP = minInt(actor.MaxHP, actor.HP+380)
	g.pushEvent("item", actor.ID,
		fmt.Sprintf("%s dùng Thiên Sứ Hồi Máu (+380 HP)!", actor.DisplayName),
		fmt.Sprintf("%s used Angel Heal (+380 HP)!", actor.DisplayName))
}

// ApplyTogglePow arms or disarms POW super mode when Dander >= 200.
// Rejects arming POW if incompatible shot modifiers (Triple, Fly, Frost) were already armed this turn.
func ApplyTogglePow(g *GameState, actor *ActorState) error {
	if g.TurnMods.IsPow {
		g.TurnMods.IsPow = false
		g.LastShotReplay = nil
		g.StatusTicks = nil
		return nil
	}
	if actor.Dander < MaxDander {
		return ErrInsufficientDander
	}
	if g.TurnMods.BallCount > 1 || g.TurnMods.IsFly || g.TurnMods.IsFrost {
		return ErrInvalidAction
	}
	g.LastShotReplay = nil
	g.StatusTicks = nil
	g.TurnMods.IsPow = true
	w := GetWeapon(actor.WeaponID)
	g.pushEvent("item", actor.ID,
		fmt.Sprintf("%s bùng nổ Nộ POW: %s!", actor.DisplayName, w.PowNameVi),
		fmt.Sprintf("%s armed POW super: %s!", actor.DisplayName, w.PowNameEn))
	return nil
}
