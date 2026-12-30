package bomber

var spawnPoints = [4]Coord{
	{X: 1, Y: 1},
	{X: GridCols - 2, Y: GridRows - 2},
	{X: GridCols - 2, Y: 1},
	{X: 1, Y: GridRows - 2},
}

func isSpawnSafeZone(x, y int) bool {
	for _, sp := range spawnPoints {
		dx := x - sp.X
		if dx < 0 {
			dx = -dx
		}
		dy := y - sp.Y
		if dy < 0 {
			dy = -dy
		}
		if dx+dy <= 1 {
			return true
		}
	}
	return false
}

// SpiralCrushOrder returns the outer-to-inner clockwise coordinate sequence used by
// Sudden Death shrinking walls, excluding the permanent outer border wall.
func SpiralCrushOrder() []Coord {
	top, bottom := 1, GridRows-2
	left, right := 1, GridCols-2
	order := make([]Coord, 0, (GridCols-2)*(GridRows-2))
	for top <= bottom && left <= right {
		for x := left; x <= right; x++ {
			order = append(order, Coord{X: x, Y: top})
		}
		top++
		for y := top; y <= bottom; y++ {
			order = append(order, Coord{X: right, Y: y})
		}
		right--
		if top <= bottom {
			for x := right; x >= left; x-- {
				order = append(order, Coord{X: x, Y: bottom})
			}
			bottom--
		}
		if left <= right {
			for y := bottom; y >= top; y-- {
				order = append(order, Coord{X: left, Y: y})
			}
			left++
		}
	}
	return order
}

func (g *GameState) nextRand() uint64 {
	x := g.rngState
	if x == 0 {
		x = 0x9e3779b97f4a7c15
	}
	x ^= x << 13
	x ^= x >> 7
	x ^= x << 17
	g.rngState = x
	return x
}

func (g *GameState) randInt(n int) int {
	if n <= 1 {
		return 0
	}
	return int(g.nextRand() % uint64(n))
}

func buildArenaMap(g *GameState) {
	// 1. Border walls and classic Bomberman pillar grid.
	for y := 0; y < GridRows; y++ {
		for x := 0; x < GridCols; x++ {
			if x == 0 || y == 0 || x == GridCols-1 || y == GridRows-1 {
				g.Grid[y][x] = TileWall
			} else if x%2 == 0 && y%2 == 0 {
				g.Grid[y][x] = TileWall
			} else {
				g.Grid[y][x] = TileEmpty
			}
		}
	}

	// 2. Apply map-specific terrain features while keeping spawn pockets strictly clear.
	switch g.MapID {
	case MapCafePlaza:
		// Classic cafe courtyard with strategic explosive oil barrels near center lanes.
		for _, c := range []Coord{{5, 3}, {9, 3}, {7, 5}, {5, 7}, {9, 7}} {
			g.Grid[c.Y][c.X] = TileBarrel
		}
	case MapIceCavern:
		// Wide central ice skating lanes for fast glides and sliding bombs.
		for y := 2; y <= GridRows-3; y++ {
			for x := 3; x <= GridCols-4; x++ {
				if g.Grid[y][x] == TileEmpty && !isSpawnSafeZone(x, y) {
					g.Grid[y][x] = TileIce
				}
			}
		}
		g.Grid[5][7] = TileBarrel
	case MapConveyorFactory:
		// Rotating conveyor loop around the central factory floor.
		for x := 4; x <= 10; x++ {
			if g.Grid[3][x] == TileEmpty {
				g.Grid[3][x] = TileConveyorR
			}
			if g.Grid[7][x] == TileEmpty {
				g.Grid[7][x] = TileConveyorL
			}
		}
		for y := 4; y <= 6; y++ {
			if g.Grid[y][11] == TileEmpty {
				g.Grid[y][11] = TileConveyorD
			}
			if g.Grid[y][3] == TileEmpty {
				g.Grid[y][3] = TileConveyorU
			}
		}
		g.Grid[5][7] = TileBarrel
	case MapPortalLab:
		// Paired teleporter portals linking opposite quadrants.
		pa := Coord{X: 3, Y: 5}
		pb := Coord{X: 11, Y: 5}
		g.Grid[pa.Y][pa.X] = TilePortalA
		g.Grid[pb.Y][pb.X] = TilePortalB
		g.portalA = &pa
		g.portalB = &pb
		for _, c := range []Coord{{7, 3}, {7, 7}} {
			g.Grid[c.Y][c.X] = TileBarrel
		}
	case MapLavaForge:
		// Cracked basalt bridges over molten lava edges near the forge center.
		for _, c := range []Coord{{5, 5}, {6, 5}, {8, 5}, {9, 5}, {7, 3}, {7, 7}} {
			g.Grid[c.Y][c.X] = TileCracked
		}
		g.Grid[5][7] = TileBarrel
	case MapNeonCyber:
		// Hybrid arena: portals + ice + conveyors + barrels.
		pa := Coord{X: 3, Y: 3}
		pb := Coord{X: 11, Y: 7}
		g.Grid[pa.Y][pa.X] = TilePortalA
		g.Grid[pb.Y][pb.X] = TilePortalB
		g.portalA = &pa
		g.portalB = &pb
		for x := 5; x <= 9; x++ {
			if g.Grid[5][x] == TileEmpty {
				g.Grid[5][x] = TileIce
			}
		}
		g.Grid[3][7] = TileConveyorD
		g.Grid[7][7] = TileConveyorU
		g.Grid[5][7] = TileBarrel
	case MapServer404:
		// Secret Server 404 arena combining portals, cracked floor, and volatile barrels.
		pa := Coord{X: 3, Y: 7}
		pb := Coord{X: 11, Y: 3}
		g.Grid[pa.Y][pa.X] = TilePortalA
		g.Grid[pb.Y][pb.X] = TilePortalB
		g.portalA = &pa
		g.portalB = &pb
		for _, c := range []Coord{{5, 5}, {9, 5}, {7, 3}, {7, 7}} {
			g.Grid[c.Y][c.X] = TileCracked
		}
		g.Grid[5][7] = TileBarrel
		g.Grid[1][7] = TileBarrel
		g.Grid[9][7] = TileBarrel
	}

	// 3. Populate destructible crates deterministically outside spawn pockets & special tiles.
	crateCoords := make([]Coord, 0, 64)
	for y := 1; y < GridRows-1; y++ {
		for x := 1; x < GridCols-1; x++ {
			if g.Grid[y][x] != TileEmpty || isSpawnSafeZone(x, y) {
				continue
			}
			// ~55% crate density so lanes remain open and tactical.
			if g.randInt(100) < 55 {
				g.Grid[y][x] = TileCrate
				crateCoords = append(crateCoords, Coord{X: x, Y: y})
			}
		}
	}

	// 4. Hide power-ups under a deterministic subset of crates (server-internal only).
	powerPool := []PowerUpKind{
		PowerBomb, PowerBomb, PowerBomb,
		PowerFlame, PowerFlame, PowerFlame,
		PowerSpeed, PowerSpeed,
		PowerShield, PowerKick, PowerThrow,
		PowerRemote, PowerPierce, PowerIceBomb,
		PowerStar, PowerSkull,
	}
	// Deterministic Fisher-Yates shuffle over crate coordinates.
	for i := len(crateCoords) - 1; i > 0; i-- {
		j := g.randInt(i + 1)
		crateCoords[i], crateCoords[j] = crateCoords[j], crateCoords[i]
	}
	maxHidden := len(crateCoords) / 3
	if maxHidden > len(powerPool) {
		maxHidden = len(powerPool)
	}
	for i := 0; i < maxHidden; i++ {
		kind := powerPool[g.randInt(len(powerPool))]
		g.hiddenPowerUps[crateCoords[i]] = kind
	}
}

func inBounds(x, y int) bool {
	return x >= 0 && x < GridCols && y >= 0 && y < GridRows
}

func isSolidTile(t TileType) bool {
	switch t {
	case TileWall, TileCrate, TileBarrel, TileCrush:
		return true
	default:
		return false
	}
}

func conveyorDir(t TileType) Direction {
	switch t {
	case TileConveyorU:
		return DirUp
	case TileConveyorD:
		return DirDown
	case TileConveyorL:
		return DirLeft
	case TileConveyorR:
		return DirRight
	default:
		return DirNone
	}
}
