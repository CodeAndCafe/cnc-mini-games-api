package gunny

import (
	"testing"
)

func TestGunnyReplayClearAndPowTripleGuard(t *testing.T) {
	g, err := NewGame(NewGameConfig{
		GameID:        "gunny-replay-guard",
		RoomCode:      "GRP001",
		Mode:          ModeSoloPvP,
		MapID:         MapBridge,
		BotDifficulty: BotMedium,
		Seed:          42,
		Players: []PlayerConfig{
			{ID: "p1", PlayerType: PlayerTypeUser, DisplayName: "Hero", Team: 1, WeaponID: WeaponLuudan, AvatarID: AvatarKnight},
			{ID: "p2", PlayerType: PlayerTypeBot, DisplayName: "Bot", Team: 2, IsBot: true, BotDifficulty: BotMedium, WeaponID: WeaponSamset, AvatarID: AvatarRanger},
		},
	})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	g.ActiveActorID = "p1"
	g.Actors[0].Dander = 200
	g.Actors[0].Energy = 240
	g.Actors[0].ItemCharges[ItemTriple] = 1
	g.Actors[0].ItemCharges[ItemHeal] = 1

	// 1. Move clears LastShotReplay
	g.LastShotReplay = &ShotReplay{Seq: 1, ShooterID: "p1"}
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionMove, Direction: 1, Steps: 1}); err != nil {
		t.Fatalf("ActionMove: %v", err)
	}
	if g.LastShotReplay != nil {
		t.Fatalf("expected LastShotReplay cleared on ActionMove, got %+v", g.LastShotReplay)
	}

	// 2. UseItem clears LastShotReplay
	g.LastShotReplay = &ShotReplay{Seq: 2, ShooterID: "p1"}
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionUseItem, ItemID: ItemTriple}); err != nil {
		t.Fatalf("ActionUseItem triple: %v", err)
	}
	if g.LastShotReplay != nil {
		t.Fatalf("expected LastShotReplay cleared on ActionUseItem, got %+v", g.LastShotReplay)
	}

	// 3. TogglePow rejected after ItemTriple without destroying BallCount == 3
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionTogglePow}); err == nil {
		t.Fatal("expected TogglePow to fail after ItemTriple")
	}
	if g.TurnMods.BallCount != 3 {
		t.Fatalf("expected BallCount preserved at 3, got %d", g.TurnMods.BallCount)
	}

	// 4. TogglePow succeeds on clean turn mods and clears LastShotReplay
	g.TurnMods = DefaultTurnModifiers()
	g.LastShotReplay = &ShotReplay{Seq: 3, ShooterID: "p1"}
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionTogglePow}); err != nil {
		t.Fatalf("ActionTogglePow: %v", err)
	}
	if g.LastShotReplay != nil {
		t.Fatalf("expected LastShotReplay cleared on ActionTogglePow, got %+v", g.LastShotReplay)
	}

	// 5. Skip clears LastShotReplay
	g.LastShotReplay = &ShotReplay{Seq: 4, ShooterID: "p1"}
	if err := g.ApplyAction("p1", ActionPayload{Type: ActionSkip}); err != nil {
		t.Fatalf("ActionSkip: %v", err)
	}
	if g.LastShotReplay != nil {
		t.Fatalf("expected LastShotReplay cleared on ActionSkip, got %+v", g.LastShotReplay)
	}
}

func TestGunnyBomblingMarchAndDetonationHitsReplay(t *testing.T) {
	g, err := NewGame(NewGameConfig{
		GameID:   "gunny-bombling-replay",
		RoomCode: "GBM001",
		Mode:     ModeBossRaid,
		MapID:    MapVolcano,
		BossID:   BossMathias,
		Seed:     77,
		Players: []PlayerConfig{
			{ID: "p1", PlayerType: PlayerTypeUser, DisplayName: "Hero1", Team: 1, WeaponID: WeaponLuudan, AvatarID: AvatarKnight},
		},
	})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	// Spawn a bombling far away from p1 so it marches without detonating first.
	bx := g.Actors[0].X + 420
	facing := -1
	if bx >= WorldWidth-60 {
		bx = g.Actors[0].X - 420
		facing = 1
	}
	by, ok := g.Terrain.FindSurfaceNear(bx, g.Actors[0].Y)
	if !ok {
		by = g.Actors[0].Y
	}
	bombling := ActorState{
		ID:          "bombling-1",
		Kind:        ActorKindMinion,
		MinionKind:  "bombling",
		PlayerType:  PlayerTypeBot,
		DisplayName: "Bom Cam Tu",
		Team:        2,
		IsBot:       true,
		HP:          280,
		MaxHP:       280,
		Alive:       true,
		X:           bx,
		Y:           by,
		Facing:      facing,
		Delay:       0,
		ItemCharges: map[ItemID]int{},
	}
	g.Actors = append(g.Actors, bombling)
	minionIdx := len(g.Actors) - 1
	g.ActiveActorID = "bombling-1"
	g.LastShotReplay = nil

	ExecuteMinionTurn(g, minionIdx)
	if g.LastShotReplay == nil || len(g.LastShotReplay.BossEvents) == 0 || g.LastShotReplay.BossEvents[0].Kind != "bombling_march" {
		t.Fatalf("expected bombling_march BossEvent on LastShotReplay, got %+v", g.LastShotReplay)
	}

	// Now move bombling right next to p1 so it detonates and emits a projectile impact with dug crater / sorted hits.
	g.Actors[minionIdx].X = g.Actors[0].X + 20
	g.Actors[minionIdx].Y = g.Actors[0].Y
	ExecuteMinionTurn(g, minionIdx)
	if g.LastShotReplay == nil || len(g.LastShotReplay.Projectiles) == 0 || g.LastShotReplay.Projectiles[0].Impact.HitType != "bombling" {
		t.Fatalf("expected bombling detonation projectile impact on LastShotReplay, got %+v", g.LastShotReplay)
	}
}
