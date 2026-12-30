package gunny

import (
	"fmt"
	"testing"
)

func newTurnRulesGame(t *testing.T, mode GameMode, bossID BossID, pve PvEMode, squad int, seed int64) *GameState {
	t.Helper()
	players := make([]PlayerConfig, squad)
	for i := range players {
		players[i] = PlayerConfig{ID: fmt.Sprintf("p%d", i+1), DisplayName: fmt.Sprintf("P%d", i+1), WeaponID: WeaponLuudan}
	}
	g, err := NewGame(NewGameConfig{GameID: "turn-rules", Mode: mode, BossID: bossID, PvEMode: pve, Seed: seed, Players: players})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	return g
}

func bossOf(t *testing.T, g *GameState) *ActorState {
	t.Helper()
	for i := range g.Actors {
		if g.Actors[i].Kind == ActorKindBoss {
			return &g.Actors[i]
		}
	}
	t.Fatal("no boss in match")
	return nil
}

func mustAct(t *testing.T, g *GameState, act ActionPayload) {
	t.Helper()
	if err := g.ApplyAction(g.ActiveActorID, act); err != nil {
		t.Fatalf("%s by %s: %v", act.Type, g.ActiveActorID, err)
	}
}

func TestSkipCostsAFullTurn(t *testing.T) {
	g := newTurnRulesGame(t, ModeOnlinePvP, "", "", 2, 7)
	skipsInARow, last := 0, ""
	for i := 0; i < 20; i++ {
		if g.ActiveActorID == last {
			skipsInARow++
		} else {
			skipsInARow, last = 1, g.ActiveActorID
		}
		if skipsInARow > 1 {
			t.Fatalf("%s acted twice in a row by skipping", last)
		}
		mustAct(t, g, ActionPayload{Type: ActionSkip})
	}
}

func TestSkipStillPaysForUsedItems(t *testing.T) {
	delayAfterSkip := func(useItem bool) int {
		g := newTurnRulesGame(t, ModeOnlinePvP, "", "", 2, 7)
		me := g.ActiveActor()
		for i := range g.Actors {
			g.Actors[i].Delay = 0 // the opponent moves next at 0, so no delay is normalized away
		}
		if useItem {
			mustAct(t, g, ActionPayload{Type: ActionUseItem, ItemID: ItemHeal})
		}
		mustAct(t, g, ActionPayload{Type: ActionSkip})
		return me.Delay
	}
	heal, _ := GetItem(ItemHeal)
	if got := delayAfterSkip(true) - delayAfterSkip(false); got != heal.DelayCost {
		t.Fatalf("item delay kept after skip = %d, want %d", got, heal.DelayCost)
	}
}

func TestSealLastsThroughTheVictimsTurn(t *testing.T) {
	g := newTurnRulesGame(t, ModeOnlinePvP, "", "", 2, 5)
	victim := &g.Actors[0]
	if g.ActiveActorID == victim.ID {
		victim = &g.Actors[1]
	}
	victim.Status.SealedTurns = 1
	mustAct(t, g, ActionPayload{Type: ActionSkip})

	if g.ActiveActorID != victim.ID {
		t.Fatalf("active = %s, want sealed %s", g.ActiveActorID, victim.ID)
	}
	if err := g.ApplyAction(victim.ID, ActionPayload{Type: ActionUseItem, ItemID: ItemAddOne}); err != ErrItemSealed {
		t.Fatalf("item during sealed turn: err = %v, want ErrItemSealed", err)
	}
	mustAct(t, g, ActionPayload{Type: ActionSkip})
	if victim.Status.SealedTurns != 0 {
		t.Fatalf("seal must expire after the turn, left %d", victim.Status.SealedTurns)
	}
}

// Every telegraphed attack must leave each surviving player at least one turn to answer it.
func TestBossTelegraphsGiveEveryPlayerATurn(t *testing.T) {
	for _, mode := range []PvEMode{PvEModeCampaign, PvEModeNightmare} {
		for _, bossID := range OrderedBossIDs {
			for squad := 1; squad <= 4; squad++ {
				t.Run(fmt.Sprintf("%s/%s/%dp", mode, bossID, squad), func(t *testing.T) {
					t.Parallel()
					checks := 0
					for seed := int64(1); seed <= 3; seed++ {
						g := newTurnRulesGame(t, ModeBossRaid, bossID, mode, squad, seed*77)
						acted := map[string]bool{}
						pending := false
						for step := 0; step < 160 && g.Phase != PhaseGameOver; step++ {
							active := g.ActiveActor()
							if active.Kind == ActorKindPlayer {
								acted[active.ID] = true
								active.HP = active.MaxHP
								mustAct(t, g, ActionPayload{Type: ActionSkip})
								continue
							}
							if active.Kind == ActorKindBoss {
								if pending {
									checks++
									for _, pi := range livingTeamPlayers(g, 1) {
										if !acted[g.Actors[pi].ID] {
											t.Fatalf("seed %d: %s resolved a telegraph before %s had a turn", seed, active.ID, g.Actors[pi].ID)
										}
									}
								}
								acted = map[string]bool{}
								// Walk through all three phases.
								if step > 100 {
									active.HP = active.MaxHP / 4
								} else if step > 50 {
									active.HP = active.MaxHP / 2
								}
							}
							isBoss := active.Kind == ActorKindBoss
							if _, err := g.StepAI(); err != nil {
								t.Fatal(err)
							}
							if isBoss && g.Phase != PhaseGameOver {
								b := bossOf(t, g)
								pending = b.BossRageState == "charging" || hasPendingHazard(g, b.ID)
							}
						}
					}
					if checks == 0 {
						t.Fatal("scenario never produced a telegraph")
					}
				})
			}
		}
	}
}

func TestChaosMeteorWaitsForEveryPlayer(t *testing.T) {
	seen := 0
	for seed := int64(1); seed <= 30; seed++ {
		g := newTurnRulesGame(t, ModeBossRaid, BossAntQueen, PvEModeChaosMutator, 3, seed)
		waiting := map[string]bool{}
		had := false
		for step := 0; step < 80 && g.Phase != PhaseGameOver; step++ {
			delete(waiting, g.ActiveActorID)
			if g.ActiveActor().Kind == ActorKindPlayer {
				g.ActiveActor().HP = 1650
				mustAct(t, g, ActionPayload{Type: ActionSkip})
			} else if _, err := g.StepAI(); err != nil {
				t.Fatal(err)
			}
			has := hasPendingHazard(g, "chaos_mutator")
			if had && !has {
				seen++
				for _, pi := range livingTeamPlayers(g, 1) {
					if waiting[g.Actors[pi].ID] {
						t.Fatalf("seed %d: meteor fell before %s had a turn", seed, g.Actors[pi].ID)
					}
				}
			}
			if !had && has {
				for _, pi := range livingTeamPlayers(g, 1) {
					waiting[g.Actors[pi].ID] = true
				}
			}
			had = has
		}
	}
	if seen == 0 {
		t.Fatal("no chaos meteor ever landed")
	}
}

// guluFrostTurn plays Gulu King's frost shot and returns the match right after it.
func guluFrostTurn(t *testing.T, squad int, seed int64) *GameState {
	t.Helper()
	g := newTurnRulesGame(t, ModeBossRaid, BossGuluKing, PvEModeCampaign, squad, seed)
	bossOf(t, g).BossPhaseTurn = 1
	for g.ActiveActor().Kind != ActorKindBoss {
		mustAct(t, g, ActionPayload{Type: ActionSkip})
	}
	if _, err := g.StepAI(); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestGuluShatterIsAvoidableSolo(t *testing.T) {
	froze := 0
	for seed := int64(1); seed <= 20; seed++ {
		g := guluFrostTurn(t, 1, seed*31)
		for _, p := range g.LastShotReplay.Projectiles {
			for _, h := range p.Impact.Hits {
				if h.Froze {
					froze++
				}
			}
		}
		hp := g.Actors[0].HP
		for i := 0; i < 20 && bossOf(t, g).BossPhaseTurn < 3; i++ {
			if g.ActiveActor().Kind == ActorKindPlayer {
				mustAct(t, g, ActionPayload{Type: ActionSkip})
			} else if _, err := g.StepAI(); err != nil {
				t.Fatal(err)
			}
		}
		if lost := hp - g.Actors[0].HP; lost >= 900 {
			t.Fatalf("seed %d: solo player was shattered for %d", seed, lost)
		}
	}
	if froze == 0 {
		t.Fatal("frost shot never hit, scenario proves nothing")
	}
}

func TestGuluShatterStillPunishesUnrescuedTeammate(t *testing.T) {
	shattered := 0
	for seed := int64(1); seed <= 20; seed++ {
		g := guluFrostTurn(t, 2, seed*31)
		allyActed, frozen := false, false
		for i := 0; i < 20 && g.Phase != PhaseGameOver; i++ {
			active := g.ActiveActor()
			if active.Kind == ActorKindBoss {
				frozen = g.Actors[0].Status.FrozenTurns > 0 || g.Actors[1].Status.FrozenTurns > 0
				if frozen && !allyActed {
					t.Fatalf("seed %d: shatter came before the free teammate could help", seed)
				}
				_, _ = g.StepAI()
				break
			}
			allyActed = true
			mustAct(t, g, ActionPayload{Type: ActionSkip})
		}
		if frozen {
			shattered++
		}
	}
	if shattered == 0 {
		t.Fatal("shatter can never land on a squad anymore")
	}
}

func TestBossShotsPassThroughItsOwnWall(t *testing.T) {
	g := guluFrostTurn(t, 1, 31)
	if len(g.CrystalWalls) != 1 {
		t.Fatalf("walls = %d, want 1", len(g.CrystalWalls))
	}
	hp := g.CrystalWalls[0].HP
	projs, _, _ := fireBossProjectiles(g, 1, 0, 3, BallStyleBossCannon, 34, 62, 0.9, false, false)
	for _, p := range projs {
		if p.Impact.HitType == "wall" {
			t.Fatal("boss shot was blocked by its own wall")
		}
	}
	if g.CrystalWalls[0].HP != hp {
		t.Fatal("boss damaged its own wall")
	}
}

func TestStrandedBomblingsDoNotTakeTurns(t *testing.T) {
	g := newTurnRulesGame(t, ModeBossRaid, BossMathias, "", 1, 1)
	me := &g.Actors[g.findActorIndex("p1")]
	me.HP, me.MaxHP = 50000, 50000
	marches, lastX := 0, map[string]int{}
	for i := 0; i < 150 && g.Phase != PhaseGameOver; i++ {
		active := g.ActiveActor()
		if active.Kind == ActorKindPlayer {
			mustAct(t, g, ActionPayload{Type: ActionSkip})
			continue
		}
		if active.Kind == ActorKindMinion {
			lastX[active.ID] = active.X
		}
		id, minion := active.ID, active.Kind == ActorKindMinion
		if _, err := g.StepAI(); err != nil {
			t.Fatal(err)
		}
		if idx := g.findActorIndex(id); minion && idx >= 0 && g.Actors[idx].Alive {
			marches++
			if g.Actors[idx].X == lastX[id] {
				t.Fatalf("%s took a turn without moving at x=%d", id, g.Actors[idx].X)
			}
		}
	}
	if marches == 0 {
		t.Fatal("no Bombling ever marched, so the test proves nothing")
	}
}
