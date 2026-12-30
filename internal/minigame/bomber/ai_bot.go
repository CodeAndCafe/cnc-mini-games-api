package bomber

// ComputeDangerMap marks every cell currently unsafe or threatened by active bombs/barrels/lava.
func ComputeDangerMap(g *GameState) [GridRows][GridCols]bool {
	var danger [GridRows][GridCols]bool
	if g == nil {
		return danger
	}
	for y := 0; y < GridRows; y++ {
		for x := 0; x < GridCols; x++ {
			if g.Grid[y][x] == TileLava || g.Grid[y][x] == TileCrush {
				danger[y][x] = true
			}
		}
	}
	for _, ex := range g.Explosions {
		if inBounds(ex.X, ex.Y) {
			danger[ex.Y][ex.X] = true
		}
	}
	for _, b := range g.Bombs {
		markBombDanger(g, &danger, b.X, b.Y, b.Range, b.Pierce)
	}
	return danger
}

func markBombDanger(g *GameState, danger *[GridRows][GridCols]bool, bx, by, rng int, pierce bool) {
	if !inBounds(bx, by) {
		return
	}
	danger[by][bx] = true
	for _, dir := range []Direction{DirUp, DirDown, DirLeft, DirRight} {
		dx, dy := dirDelta(dir)
		for step := 1; step <= rng; step++ {
			cx, cy := bx+dx*step, by+dy*step
			if !inBounds(cx, cy) {
				break
			}
			t := g.Grid[cy][cx]
			if t == TileWall || t == TileCrush {
				break
			}
			danger[cy][cx] = true
			if t == TileBarrel {
				for oy := -1; oy <= 1; oy++ {
					for ox := -1; ox <= 1; ox++ {
						if inBounds(cx+ox, cy+oy) {
							danger[cy+oy][cx+ox] = true
						}
					}
				}
				if !pierce {
					break
				}
			}
			if t == TileCrate && !pierce {
				break
			}
		}
	}
}

func (g *GameState) isWalkableForBot(x, y int) bool {
	if !inBounds(x, y) {
		return false
	}
	t := g.Grid[y][x]
	if isSolidTile(t) || t == TileLava {
		return false
	}
	return g.bombIndexAt(x, y) < 0
}

type bfsNode struct {
	x, y     int
	firstDir Direction
	dist     int
}

func findSafeEscapeStep(g *GameState, danger [GridRows][GridCols]bool, sx, sy int) (Direction, bool) {
	var visited [GridRows][GridCols]bool
	visited[sy][sx] = true
	queue := make([]bfsNode, 0, 32)
	for _, dir := range []Direction{DirUp, DirDown, DirLeft, DirRight} {
		dx, dy := dirDelta(dir)
		nx, ny := sx+dx, sy+dy
		if !g.isWalkableForBot(nx, ny) {
			continue
		}
		visited[ny][nx] = true
		queue = append(queue, bfsNode{x: nx, y: ny, firstDir: dir, dist: 1})
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if !danger[cur.y][cur.x] {
			return cur.firstDir, true
		}
		if cur.dist >= 6 {
			continue
		}
		for _, dir := range []Direction{DirUp, DirDown, DirLeft, DirRight} {
			dx, dy := dirDelta(dir)
			nx, ny := cur.x+dx, cur.y+dy
			if !inBounds(nx, ny) || visited[ny][nx] || !g.isWalkableForBot(nx, ny) {
				continue
			}
			visited[ny][nx] = true
			queue = append(queue, bfsNode{x: nx, y: ny, firstDir: cur.firstDir, dist: cur.dist + 1})
		}
	}
	return DirNone, false
}

func hasEscapeAfterBomb(g *GameState, danger [GridRows][GridCols]bool, bx, by, rng int, pierce bool) bool {
	simDanger := danger
	markBombDanger(g, &simDanger, bx, by, rng, pierce)
	_, ok := findSafeEscapeStep(g, simDanger, bx, by)
	return ok
}

// DecideBotAction chooses a danger-aware action for a bot player using BFS escape routing.
func DecideBotAction(g *GameState, botID string) (ActionPayload, bool) {
	if g == nil || g.Phase != PhasePlaying {
		return ActionPayload{}, false
	}
	idx := g.playerIndex(botID)
	if idx < 0 {
		return ActionPayload{}, false
	}
	p := &g.Players[idx]
	if !p.Alive || p.FreezeTicks > 0 {
		return ActionPayload{}, false
	}

	danger := ComputeDangerMap(g)

	// 1. Escape danger immediately.
	if danger[p.Y][p.X] {
		if dir, ok := findSafeEscapeStep(g, danger, p.X, p.Y); ok {
			return ActionPayload{Action: ActionMove, Direction: dir}, true
		}
		// Fallback: step onto any walkable neighbor if cornered.
		for _, dir := range []Direction{DirUp, DirDown, DirLeft, DirRight} {
			dx, dy := dirDelta(dir)
			if g.isWalkableForBot(p.X+dx, p.Y+dy) {
				return ActionPayload{Action: ActionMove, Direction: dir}, true
			}
		}
		return ActionPayload{}, false
	}

	// 2. Detonate remote bomb safely if an opponent is inside its blast radius and we are safe.
	if p.HasRemote {
		for _, b := range g.Bombs {
			if b.OwnerID != p.ID || !b.Remote {
				continue
			}
			var ownBlast [GridRows][GridCols]bool
			markBombDanger(g, &ownBlast, b.X, b.Y, b.Range, b.Pierce)
			if ownBlast[p.Y][p.X] {
				continue
			}
			for j := range g.Players {
				if j != idx && g.Players[j].Alive && ownBlast[g.Players[j].Y][g.Players[j].X] {
					return ActionPayload{Action: ActionDetonate}, true
				}
			}
		}
	}

	// 3. Collect adjacent safe power-ups (skip skull).
	for _, dir := range []Direction{DirUp, DirDown, DirLeft, DirRight} {
		dx, dy := dirDelta(dir)
		nx, ny := p.X+dx, p.Y+dy
		if !g.isWalkableForBot(nx, ny) || danger[ny][nx] {
			continue
		}
		for _, item := range g.PowerUps {
			if item.X == nx && item.Y == ny && item.Kind != PowerSkull {
				return ActionPayload{Action: ActionMove, Direction: dir}, true
			}
		}
	}

	// 4. Plant bomb when adjacent to a crate/barrel or opponent within flame range AND escape exists.
	canPlant := g.activeBombsByOwner(p.ID) < p.MaxBombs && g.bombIndexAt(p.X, p.Y) < 0
	if canPlant && hasTargetInBlast(g, idx) {
		plantChance := 65
		if p.BotDifficulty == AIEasy {
			plantChance = 35
		} else if p.BotDifficulty == AIHard {
			plantChance = 90
		}
		if g.randInt(100) < plantChance && hasEscapeAfterBomb(g, danger, p.X, p.Y, p.FlameRange, p.HasPierce) {
			return ActionPayload{Action: ActionPlaceBomb}, true
		}
	}

	// 5. Move safely toward nearest opponent or crate.
	if dir, ok := findSafeAdvanceStep(g, danger, idx); ok {
		return ActionPayload{Action: ActionMove, Direction: dir}, true
	}
	return ActionPayload{}, false
}

func hasTargetInBlast(g *GameState, idx int) bool {
	p := &g.Players[idx]
	for _, dir := range []Direction{DirUp, DirDown, DirLeft, DirRight} {
		dx, dy := dirDelta(dir)
		for step := 1; step <= p.FlameRange; step++ {
			cx, cy := p.X+dx*step, p.Y+dy*step
			if !inBounds(cx, cy) {
				break
			}
			t := g.Grid[cy][cx]
			if t == TileWall || t == TileCrush {
				break
			}
			if t == TileCrate || t == TileBarrel {
				return true
			}
			for j := range g.Players {
				if j != idx && g.Players[j].Alive && g.Players[j].X == cx && g.Players[j].Y == cy {
					return true
				}
			}
		}
	}
	return false
}

func findSafeAdvanceStep(g *GameState, danger [GridRows][GridCols]bool, idx int) (Direction, bool) {
	p := &g.Players[idx]
	var visited [GridRows][GridCols]bool
	visited[p.Y][p.X] = true

	dirs := []Direction{DirUp, DirDown, DirLeft, DirRight}
	start := g.randInt(4)
	queue := make([]bfsNode, 0, 48)
	var fallbackDir Direction

	for k := 0; k < 4; k++ {
		dir := dirs[(start+k)%4]
		dx, dy := dirDelta(dir)
		nx, ny := p.X+dx, p.Y+dy
		if !g.isWalkableForBot(nx, ny) || danger[ny][nx] {
			continue
		}
		if fallbackDir == DirNone {
			fallbackDir = dir
		}
		visited[ny][nx] = true
		queue = append(queue, bfsNode{x: nx, y: ny, firstDir: dir, dist: 1})
	}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		// Check if adjacent to an enemy or destructible crate/barrel.
		for _, dir := range dirs {
			dx, dy := dirDelta(dir)
			ax, ay := cur.x+dx, cur.y+dy
			if !inBounds(ax, ay) {
				continue
			}
			if g.Grid[ay][ax] == TileCrate || g.Grid[ay][ax] == TileBarrel {
				return cur.firstDir, true
			}
			for j := range g.Players {
				if j != idx && g.Players[j].Alive && g.Players[j].X == ax && g.Players[j].Y == ay {
					return cur.firstDir, true
				}
			}
		}
		if cur.dist >= 10 {
			continue
		}
		for _, dir := range dirs {
			dx, dy := dirDelta(dir)
			nx, ny := cur.x+dx, cur.y+dy
			if !inBounds(nx, ny) || visited[ny][nx] || !g.isWalkableForBot(nx, ny) || danger[ny][nx] {
				continue
			}
			visited[ny][nx] = true
			queue = append(queue, bfsNode{x: nx, y: ny, firstDir: cur.firstDir, dist: cur.dist + 1})
		}
	}
	if fallbackDir != DirNone {
		return fallbackDir, true
	}
	return DirNone, false
}

// StepAllBots executes one AI decision for each alive bot in the match.
func StepAllBots(g *GameState) bool {
	if g == nil || g.Phase != PhasePlaying {
		return false
	}
	acted := false
	for i := range g.Players {
		if !g.Players[i].IsBot || !g.Players[i].Alive {
			continue
		}
		if act, ok := DecideBotAction(g, g.Players[i].ID); ok {
			if g.ApplyAction(g.Players[i].ID, act) == nil {
				acted = true
			}
		}
	}
	return acted
}
