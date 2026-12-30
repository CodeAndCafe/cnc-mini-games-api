package bomber

import "fmt"

// StepTick advances the authoritative simulation by 1 tick (1/12s).
// Returns true ONLY when visible match state changed (so idle rooms do not spam SSE).
func (g *GameState) StepTick() bool {
	if g == nil || g.Phase != PhasePlaying {
		return false
	}
	g.Tick++
	changed := false

	// 1. Decay active explosions.
	if len(g.Explosions) > 0 {
		nextExp := g.Explosions[:0]
		for _, ex := range g.Explosions {
			ex.TTL--
			if ex.TTL > 0 {
				nextExp = append(nextExp, ex)
			}
		}
		g.Explosions = nextExp
		changed = true
	}

	// 2. Tick player status timers, ice gliding, and conveyor belts.
	for i := range g.Players {
		p := &g.Players[i]
		if !p.Alive {
			continue
		}
		if p.FreezeTicks > 0 {
			p.FreezeTicks--
			changed = true
		}
		if p.StarTicks > 0 {
			p.StarTicks--
			changed = true
		}
		if p.SkullTicks > 0 {
			p.SkullTicks--
			changed = true
		}
		if p.PortalCooldown > 0 {
			p.PortalCooldown--
		}
		if p.MoveCooldown > 0 {
			p.MoveCooldown--
		}
		if p.FreezeTicks == 0 {
			if p.SlideDir != DirNone && g.Grid[p.Y][p.X] == TileIce {
				if g.stepPlayerSlideOrConveyor(i, p.SlideDir) {
					changed = true
				}
			} else if cDir := conveyorDir(g.Grid[p.Y][p.X]); cDir != DirNone && g.Tick%3 == 0 {
				if g.stepPlayerSlideOrConveyor(i, cDir) {
					changed = true
				}
			}
		}
	}

	// 3. Advance sliding/conveyor bombs (including Portal warp for kicked bombs) and fuses.
	if len(g.Bombs) > 0 {
		changed = true
		for i := range g.Bombs {
			b := &g.Bombs[i]
			if b.PortalCool > 0 {
				b.PortalCool--
			}
			moveDir := b.SlideDir
			if moveDir == DirNone {
				if cDir := conveyorDir(g.Grid[b.Y][b.X]); cDir != DirNone && g.Tick%3 == 0 {
					moveDir = cDir
				}
			}
			if moveDir != DirNone {
				g.advanceBombMotion(i, moveDir)
			}
			b.FuseTicks--
		}
		// Detonate any bomb whose fuse reached 0 (supporting full chain reactions).
		for {
			detIdx := -1
			for i := range g.Bombs {
				if g.Bombs[i].FuseTicks <= 0 {
					detIdx = i
					break
				}
			}
			if detIdx < 0 {
				break
			}
			g.detonateBombAtIndex(detIdx)
		}
	}

	// 4. Apply active explosion/lava hazards to all alive players.
	for i := range g.Players {
		p := &g.Players[i]
		if !p.Alive {
			continue
		}
		if g.Grid[p.Y][p.X] == TileLava {
			g.damagePlayer(i, "lava", false)
			changed = true
			continue
		}
		for _, ex := range g.Explosions {
			if ex.X == p.X && ex.Y == p.Y {
				g.damagePlayer(i, ex.OwnerID, ex.IceBomb)
				changed = true
				break
			}
		}
	}

	// 5. Sudden Death shrinking crush walls.
	if g.Tick >= SuddenDeathStartTick {
		if !g.SuddenDeathActive {
			g.SuddenDeathActive = true
			g.addEvent("sudden_death", "", "", "crush_walls_started")
			changed = true
		}
		if (g.Tick-SuddenDeathStartTick)%SuddenDeathStepTicks == 0 && g.SuddenDeathCursor < len(g.crushOrder) {
			c := g.crushOrder[g.SuddenDeathCursor]
			g.SuddenDeathCursor++
			g.applyCrushTile(c)
			changed = true
		}
	}

	// 6. Check win/draw/timeout completion.
	if g.checkMatchCompletion() {
		changed = true
	}
	return changed
}

func (g *GameState) stepPlayerSlideOrConveyor(idx int, dir Direction) bool {
	p := &g.Players[idx]
	dx, dy := dirDelta(dir)
	nx, ny := p.X+dx, p.Y+dy
	if !inBounds(nx, ny) || isSolidTile(g.Grid[ny][nx]) || g.bombIndexAt(nx, ny) >= 0 {
		p.SlideDir = DirNone
		return false
	}
	if g.Grid[p.Y][p.X] == TileCracked {
		g.Grid[p.Y][p.X] = TileLava
	}
	p.X = nx
	p.Y = ny
	g.onPlayerEnteredCell(idx, dir)
	return true
}

func (g *GameState) advanceBombMotion(bi int, dir Direction) {
	b := &g.Bombs[bi]
	dx, dy := dirDelta(dir)
	nx, ny := b.X+dx, b.Y+dy
	if !inBounds(nx, ny) || isSolidTile(g.Grid[ny][nx]) || g.bombIndexAt(nx, ny) >= 0 {
		b.SlideDir = DirNone
		return
	}
	// Stop kicked bomb if an alive player blocks the target tile.
	for i := range g.Players {
		if g.Players[i].Alive && g.Players[i].X == nx && g.Players[i].Y == ny {
			b.SlideDir = DirNone
			return
		}
	}
	b.X = nx
	b.Y = ny

	// Paired portals teleport kicked/sliding bombs too while preserving slide direction!
	if b.PortalCool == 0 {
		if dst, ok := g.portalDestination(b.X, b.Y); ok && !isSolidTile(g.Grid[dst.Y][dst.X]) && g.bombIndexAt(dst.X, dst.Y) < 0 {
			b.X = dst.X
			b.Y = dst.Y
			b.PortalCool = PortalCooldownTicks
			g.addEvent("bomb_portal_warp", b.OwnerID, "", fmt.Sprintf("%d,%d", dst.X, dst.Y))
		}
	}

	// Sliding bomb hitting lava detonates immediately.
	if g.Grid[b.Y][b.X] == TileLava {
		b.FuseTicks = 0
	}
}

type blastTask struct {
	x, y    int
	ownerID string
	rng     int
	pierce  bool
	iceBomb bool
	barrel  bool
}

func (g *GameState) detonateBombAtIndex(idx int) {
	if idx < 0 || idx >= len(g.Bombs) {
		return
	}
	first := g.Bombs[idx]
	g.Bombs = append(g.Bombs[:idx], g.Bombs[idx+1:]...)

	queue := []blastTask{{
		x:       first.X,
		y:       first.Y,
		ownerID: first.OwnerID,
		rng:     first.Range,
		pierce:  first.Pierce,
		iceBomb: first.IceBomb,
		barrel:  false,
	}}
	chainCount := 0
	freshRevealed := make(map[Coord]bool, 8)

	for len(queue) > 0 {
		task := queue[0]
		queue = queue[1:]
		chainCount++

		if task.barrel {
			// Explosive oil barrel blasts a full 3x3 square!
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					cx, cy := task.x+dx, task.y+dy
					if !inBounds(cx, cy) || g.Grid[cy][cx] == TileWall || g.Grid[cy][cx] == TileCrush {
						continue
					}
					g.resolveBlastCell(cx, cy, task, &queue, freshRevealed)
				}
			}
			continue
		}

		// Center cell of standard/pierce/ice bomb.
		g.resolveBlastCell(task.x, task.y, task, &queue, freshRevealed)

		// Cross rays in all 4 cardinal directions.
		for _, dir := range []Direction{DirUp, DirDown, DirLeft, DirRight} {
			dx, dy := dirDelta(dir)
			for step := 1; step <= task.rng; step++ {
				cx, cy := task.x+dx*step, task.y+dy*step
				if !inBounds(cx, cy) {
					break
				}
				tile := g.Grid[cy][cx]
				if tile == TileWall || tile == TileCrush {
					break
				}
				stopped := g.resolveBlastCell(cx, cy, task, &queue, freshRevealed)
				if stopped && !task.pierce {
					break
				}
			}
		}
	}

	if chainCount > g.ComboMax {
		g.ComboMax = chainCount
	}
	if chainCount >= 2 {
		if oi := g.playerIndex(first.OwnerID); oi >= 0 {
			g.Players[oi].Score += (chainCount - 1) * 200
		}
		g.addEvent("chain_blast", first.OwnerID, "", fmt.Sprintf("x%d", chainCount))
	}
}

func (g *GameState) resolveBlastCell(
	x, y int,
	task blastTask,
	queue *[]blastTask,
	freshRevealed map[Coord]bool,
) bool {
	tile := g.Grid[y][x]
	stopped := false

	switch tile {
	case TileCrate:
		g.Grid[y][x] = TileEmpty
		stopped = true
		if oi := g.playerIndex(task.ownerID); oi >= 0 {
			g.Players[oi].CratesBroken++
			g.Players[oi].Score += 100
		}
		c := Coord{X: x, Y: y}
		if kind, hasHidden := g.hiddenPowerUps[c]; hasHidden {
			delete(g.hiddenPowerUps, c)
			g.nextPowerUpID++
			g.PowerUps = append(g.PowerUps, PowerUpItem{ID: g.nextPowerUpID, X: x, Y: y, Kind: kind})
			freshRevealed[c] = true
		}
	case TileBarrel:
		g.Grid[y][x] = TileEmpty
		stopped = true
		*queue = append(*queue, blastTask{
			x:       x,
			y:       y,
			ownerID: task.ownerID,
			barrel:  true,
		})
		g.addEvent("barrel_blast", task.ownerID, "", fmt.Sprintf("%d,%d", x, y))
	case TileCracked:
		g.Grid[y][x] = TileLava
	}

	// Destroy pre-existing exposed power-ups (but never one revealed by this very blast!).
	if !freshRevealed[Coord{X: x, Y: y}] {
		for i := 0; i < len(g.PowerUps); i++ {
			if g.PowerUps[i].X == x && g.PowerUps[i].Y == y {
				g.PowerUps = append(g.PowerUps[:i], g.PowerUps[i+1:]...)
				break
			}
		}
	}

	// Chain-detonate any other bomb sitting on this blast cell.
	if bi := g.bombIndexAt(x, y); bi >= 0 {
		chained := g.Bombs[bi]
		g.Bombs = append(g.Bombs[:bi], g.Bombs[bi+1:]...)
		*queue = append(*queue, blastTask{
			x:       chained.X,
			y:       chained.Y,
			ownerID: chained.OwnerID,
			rng:     chained.Range,
			pierce:  chained.Pierce,
			iceBomb: chained.IceBomb,
		})
	}

	g.Explosions = append(g.Explosions, ExplosionCell{
		X:       x,
		Y:       y,
		OwnerID: task.ownerID,
		TTL:     ExplosionDuration,
		IceBomb: task.iceBomb,
		FromBrl: task.barrel,
	})
	return stopped
}

func (g *GameState) damagePlayer(idx int, attackerID string, isIceBomb bool) {
	p := &g.Players[idx]
	if !p.Alive || p.StarTicks > 0 {
		return
	}
	if isIceBomb && attackerID != p.ID {
		p.FreezeTicks = IceFreezeTicks
		g.addEvent("player_frozen", attackerID, p.ID, "ice_bomb")
		return
	}
	if p.HasShield {
		p.HasShield = false
		p.StarTicks = 12 // 1s brief shield break grace
		g.addEvent("shield_block", p.ID, attackerID, "shield")
		return
	}
	g.eliminatePlayer(idx, attackerID)
}

func (g *GameState) eliminatePlayer(idx int, attackerID string) {
	p := &g.Players[idx]
	if !p.Alive {
		return
	}
	p.Alive = false
	g.elimCounter++
	p.EliminatedOrder = g.elimCounter
	p.EliminatedBy = attackerID
	if attackerID != "" && attackerID != p.ID && attackerID != "lava" && attackerID != "crush" && attackerID != "forfeit" {
		if ai := g.playerIndex(attackerID); ai >= 0 {
			g.Players[ai].Kills++
			g.Players[ai].Score += 1000
		}
	}
	g.addEvent("player_eliminated", attackerID, p.ID, p.DisplayName)
}

func (g *GameState) applyCrushTile(c Coord) {
	g.Grid[c.Y][c.X] = TileCrush
	delete(g.hiddenPowerUps, c)
	for i := 0; i < len(g.Bombs); i++ {
		if g.Bombs[i].X == c.X && g.Bombs[i].Y == c.Y {
			g.Bombs = append(g.Bombs[:i], g.Bombs[i+1:]...)
			break
		}
	}
	for i := 0; i < len(g.PowerUps); i++ {
		if g.PowerUps[i].X == c.X && g.PowerUps[i].Y == c.Y {
			g.PowerUps = append(g.PowerUps[:i], g.PowerUps[i+1:]...)
			break
		}
	}
	for i := range g.Players {
		if g.Players[i].Alive && g.Players[i].X == c.X && g.Players[i].Y == c.Y {
			g.eliminatePlayer(i, "crush")
		}
	}
}

func (g *GameState) checkMatchCompletion() bool {
	if g.Phase == PhaseMatchOver {
		return false
	}
	alive := make([]int, 0, len(g.Players))
	for i := range g.Players {
		if g.Players[i].Alive {
			alive = append(alive, i)
		}
	}
	if len(alive) == 1 {
		winner := &g.Players[alive[0]]
		winner.Score += 1500
		g.WinnerID = winner.ID
		g.IsDraw = false
		g.EndReason = "last_survivor"
		g.Phase = PhaseMatchOver
		g.FinalStandings = ComputeFinalStandings(g)
		return true
	}
	if len(alive) == 0 {
		g.WinnerID = ""
		g.IsDraw = true
		g.EndReason = "simultaneous_ko"
		g.Phase = PhaseMatchOver
		g.FinalStandings = ComputeFinalStandings(g)
		return true
	}
	if g.Tick >= MaxMatchTicks {
		g.EndReason = "time_limit"
		// Highest score among survivors wins; tie -> draw.
		bestIdx := alive[0]
		tied := false
		for _, idx := range alive[1:] {
			if g.Players[idx].Score > g.Players[bestIdx].Score {
				bestIdx = idx
				tied = false
			} else if g.Players[idx].Score == g.Players[bestIdx].Score {
				tied = true
			}
		}
		if tied {
			g.WinnerID = ""
			g.IsDraw = true
		} else {
			g.WinnerID = g.Players[bestIdx].ID
			g.IsDraw = false
		}
		g.Phase = PhaseMatchOver
		g.FinalStandings = ComputeFinalStandings(g)
		return true
	}
	return false
}
