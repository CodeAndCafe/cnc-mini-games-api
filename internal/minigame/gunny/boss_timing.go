package gunny

// scheduleBossNextTurn adds the Boss's own delay and, while an attack that players are meant
// to answer is pending, holds the Boss back until every living player has had a turn.
func scheduleBossNextTurn(g *GameState, spec BossSpec, boss *ActorState) {
	next := effectiveBossDelay(g, spec, boss)
	if guluShatterPending(boss) {
		next = maxInt(next, shatterRescueWindow(g)+1)
	}
	if boss.BossRageState == "charging" || hasPendingHazard(g, boss.ID) {
		next = maxInt(next, playerResponseWindow(g)+1)
	}
	boss.Delay += next
}

func hasPendingHazard(g *GameState, ownerID string) bool {
	for i := range g.HazardZones {
		if g.HazardZones[i].OwnerID == ownerID {
			return true
		}
	}
	return false
}

func frozenSkipDelay(a *ActorState) int {
	return CalcBaseDelay(a.Agility, a.Attack) + 300
}

// playerResponseWindow returns the delay by which every living player has reached a turn
// they can act in. Turns lost to Freeze do not count as a chance to respond.
func playerResponseWindow(g *GameState) int {
	window := 0
	for _, pi := range livingTeamPlayers(g, 1) {
		p := &g.Actors[pi]
		window = maxInt(window, p.Delay+p.Status.FrozenTurns*frozenSkipDelay(p))
	}
	return window
}

func guluShatterPending(boss *ActorState) bool {
	return boss.BossID == BossGuluKing && boss.BossPhaseTurn%4 == 2
}

// shatterRescueWindow returns the delay by which every player able to break the ice has acted.
// With nobody free to help, it covers the single frozen turn so the ice melts before Shatter.
func shatterRescueWindow(g *GameState) int {
	players := livingTeamPlayers(g, 1)
	anyoneFree := hasUnfrozenPlayer(g, players)
	window := 0
	for _, pi := range players {
		p := &g.Actors[pi]
		if anyoneFree && p.Status.FrozenTurns > 0 {
			continue
		}
		window = maxInt(window, p.Delay)
	}
	return window
}

func hasUnfrozenPlayer(g *GameState, players []int) bool {
	for _, pi := range players {
		if g.Actors[pi].Alive && g.Actors[pi].Status.FrozenTurns == 0 {
			return true
		}
	}
	return false
}

// softenFreezeWithoutRescuer limits Freeze to 1 turn when no teammate is free to break it.
func softenFreezeWithoutRescuer(g *GameState, players []int) bool {
	if hasUnfrozenPlayer(g, players) {
		return false
	}
	for _, pi := range players {
		p := &g.Actors[pi]
		p.Status.FrozenTurns = minInt(p.Status.FrozenTurns, 1)
	}
	return true
}

// consumeTurnEndDebuffs expires debuffs that must last through the victim's own turn.
func consumeTurnEndDebuffs(a *ActorState) {
	if a.Status.SealedTurns > 0 {
		a.Status.SealedTurns--
	}
}

// chaosMeteorAwaitsPlayers reports whether a living player has not had a turn since the
// environmental meteor was telegraphed.
func chaosMeteorAwaitsPlayers(g *GameState) bool {
	for _, pi := range livingTeamPlayers(g, 1) {
		if g.MeteorAwaiting[g.Actors[pi].ID] {
			return true
		}
	}
	return false
}
