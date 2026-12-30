package bomber

import (
	"fmt"
	"strings"
)

// NewGame constructs a deterministic 15x11 Dat Boom Dai Chien HD match.
func NewGame(cfg NewGameConfig) (*GameState, error) {
	if len(cfg.Players) < MinPlayers || len(cfg.Players) > MaxPlayers {
		return nil, fmt.Errorf("cần từ %d đến %d người chơi", MinPlayers, MaxPlayers)
	}
	mapID := cfg.MapID
	if !IsValidMapID(mapID) {
		mapID = MapCafePlaza
	}
	mode := cfg.Mode
	if mode == "" {
		mode = ModeAIBattle
	}
	seed := cfg.Seed
	if seed == 0 {
		seed = 1
	}

	g := &GameState{
		MatchID:        cfg.MatchID,
		Mode:           mode,
		MapID:          mapID,
		Phase:          PhasePlaying,
		Cols:           GridCols,
		Rows:           GridRows,
		Players:        make([]PlayerState, len(cfg.Players)),
		Bombs:          make([]BombState, 0, 12),
		Explosions:     make([]ExplosionCell, 0, 32),
		PowerUps:       make([]PowerUpItem, 0, 16),
		Events:         make([]GameEvent, 0, 16),
		seed:           seed,
		rngState:       uint64(seed) ^ 0x517cc1b727220a95,
		crushOrder:     SpiralCrushOrder(),
		hiddenPowerUps: make(map[Coord]PowerUpKind, 24),
	}

	buildArenaMap(g)

	for i, pc := range cfg.Players {
		sp := spawnPoints[i%len(spawnPoints)]
		charID := pc.CharacterID
		if !IsValidCharacterID(charID) {
			charID = AllCharacters[i%len(AllCharacters)]
		}
		elo := pc.CurrentELO
		if elo <= 0 {
			elo = DefaultELO
		}
		diff := pc.BotDifficulty
		if pc.IsBot && !IsValidDifficulty(diff) {
			diff = cfg.BotDifficulty
			if !IsValidDifficulty(diff) {
				diff = AIMedium
			}
		}
		g.Players[i] = PlayerState{
			ID:            pc.ID,
			SeatIndex:     i,
			PlayerType:    pc.PlayerType,
			DisplayName:   pc.DisplayName,
			CharacterID:   charID,
			IsBot:         pc.IsBot,
			BotDifficulty: diff,
			X:             sp.X,
			Y:             sp.Y,
			Facing:        DirDown,
			Alive:         true,
			MaxBombs:      1,
			FlameRange:    2,
			Speed:         1,
			CurrentELO:    elo,
			GamesPlayed:   pc.GamesPlayed,
		}
	}
	return g, nil
}

func (g *GameState) playerIndex(id string) int {
	for i := range g.Players {
		if g.Players[i].ID == id {
			return i
		}
	}
	return -1
}

func (g *GameState) bombIndexAt(x, y int) int {
	for i := range g.Bombs {
		if g.Bombs[i].X == x && g.Bombs[i].Y == y {
			return i
		}
	}
	return -1
}

func (g *GameState) activeBombsByOwner(ownerID string) int {
	count := 0
	for i := range g.Bombs {
		if g.Bombs[i].OwnerID == ownerID {
			count++
		}
	}
	return count
}

func (g *GameState) addEvent(evType, actorID, target, detail string) {
	g.Events = append(g.Events, GameEvent{
		Tick:    g.Tick,
		Type:    evType,
		ActorID: actorID,
		Target:  target,
		Detail:  detail,
	})
	if len(g.Events) > 40 {
		g.Events = g.Events[len(g.Events)-40:]
	}
}

func (g *GameState) portalDestination(x, y int) (Coord, bool) {
	if g.portalA == nil || g.portalB == nil {
		return Coord{}, false
	}
	if x == g.portalA.X && y == g.portalA.Y {
		return *g.portalB, true
	}
	if x == g.portalB.X && y == g.portalB.Y {
		return *g.portalA, true
	}
	return Coord{}, false
}

// ApplyAction validates and applies a single player input to the authoritative GameState.
func (g *GameState) ApplyAction(playerID string, act ActionPayload) error {
	if g == nil {
		return ErrInvalidAction
	}
	if act.Action == ActionEmote {
		emote := strings.TrimSpace(act.EmoteID)
		if emote == "" || len([]rune(emote)) > 24 {
			return ErrInvalidAction
		}
		g.emoteSeq++
		g.LastEmote = &EmoteEvent{Seq: g.emoteSeq, PlayerID: playerID, EmoteID: emote}
		return nil
	}
	if g.Phase != PhasePlaying {
		return ErrGameAlreadyOver
	}
	idx := g.playerIndex(playerID)
	if idx < 0 {
		return ErrPlayerNotFound
	}
	p := &g.Players[idx]
	if !p.Alive {
		return ErrPlayerDead
	}
	if p.FreezeTicks > 0 && act.Action != ActionForfeit {
		return ErrInvalidAction
	}

	switch act.Action {
	case ActionMove:
		return g.applyMove(idx, act.Direction)
	case ActionPlaceBomb:
		return g.applyPlaceBomb(idx)
	case ActionDetonate:
		return g.applyRemoteDetonate(idx)
	case ActionKick:
		dir := act.Direction
		if !IsValidDirection(dir) {
			dir = p.Facing
		}
		return g.applyKick(idx, dir)
	case ActionThrow:
		dir := act.Direction
		if !IsValidDirection(dir) {
			dir = p.Facing
		}
		return g.applyThrow(idx, dir)
	case ActionForfeit:
		g.eliminatePlayer(idx, "forfeit")
		g.checkMatchCompletion()
		return nil
	default:
		return ErrInvalidAction
	}
}

func (g *GameState) applyMove(idx int, dir Direction) error {
	if !IsValidDirection(dir) {
		return ErrInvalidAction
	}
	p := &g.Players[idx]
	p.Facing = dir
	dx, dy := dirDelta(dir)
	nx, ny := p.X+dx, p.Y+dy
	if !inBounds(nx, ny) {
		return nil
	}
	if isSolidTile(g.Grid[ny][nx]) {
		return nil
	}

	// Walking into an adjacent bomb triggers kick if the player has kick ability.
	if bi := g.bombIndexAt(nx, ny); bi >= 0 {
		if p.CanKick {
			g.Bombs[bi].SlideDir = dir
			g.addEvent("bomb_kicked", p.ID, "", string(dir))
		}
		return nil
	}

	// Leaving a cracked floor turns it into molten lava behind the player.
	if g.Grid[p.Y][p.X] == TileCracked {
		g.Grid[p.Y][p.X] = TileLava
	}

	p.X = nx
	p.Y = ny
	g.onPlayerEnteredCell(idx, dir)
	g.checkMatchCompletion()
	return nil
}

func (g *GameState) onPlayerEnteredCell(idx int, moveDir Direction) {
	p := &g.Players[idx]
	if !p.Alive {
		return
	}

	// 1. Collect visible power-up on tile.
	for i := 0; i < len(g.PowerUps); i++ {
		item := g.PowerUps[i]
		if item.X == p.X && item.Y == p.Y {
			g.applyPowerUp(idx, item.Kind)
			g.PowerUps = append(g.PowerUps[:i], g.PowerUps[i+1:]...)
			break
		}
	}

	// 2. Pass/receive Skull curse on contact with another alive player.
	for j := range g.Players {
		if j == idx || !g.Players[j].Alive {
			continue
		}
		if g.Players[j].X == p.X && g.Players[j].Y == p.Y {
			if p.SkullTicks > 0 && g.Players[j].SkullTicks == 0 {
				g.Players[j].SkullTicks = p.SkullTicks
				p.SkullTicks = 0
				g.addEvent("skull_passed", p.ID, g.Players[j].ID, "skull")
			} else if g.Players[j].SkullTicks > 0 && p.SkullTicks == 0 {
				p.SkullTicks = g.Players[j].SkullTicks
				g.Players[j].SkullTicks = 0
				g.addEvent("skull_passed", g.Players[j].ID, p.ID, "skull")
			}
		}
	}

	// 3. Portal teleportation with arrival cooldown.
	if p.PortalCooldown == 0 {
		if dst, ok := g.portalDestination(p.X, p.Y); ok && !isSolidTile(g.Grid[dst.Y][dst.X]) {
			p.X = dst.X
			p.Y = dst.Y
			p.PortalCooldown = PortalCooldownTicks
			g.addEvent("portal_warp", p.ID, "", fmt.Sprintf("%d,%d", dst.X, dst.Y))
		}
	}

	// 4. Ice slide momentum.
	if g.Grid[p.Y][p.X] == TileIce {
		p.SlideDir = moveDir
	} else {
		p.SlideDir = DirNone
	}

	// 5. Hazard check (lava or active flame cell).
	if g.Grid[p.Y][p.X] == TileLava {
		g.damagePlayer(idx, "lava", false)
		return
	}
	for _, ex := range g.Explosions {
		if ex.X == p.X && ex.Y == p.Y {
			g.damagePlayer(idx, ex.OwnerID, ex.IceBomb)
			return
		}
	}
}

func (g *GameState) applyPowerUp(idx int, kind PowerUpKind) {
	p := &g.Players[idx]
	p.PowerupsCollected++
	p.Score += 150
	switch kind {
	case PowerBomb:
		if p.MaxBombs < 6 {
			p.MaxBombs++
		}
	case PowerFlame:
		if p.FlameRange < 7 {
			p.FlameRange++
		}
	case PowerSpeed:
		if p.Speed < 4 {
			p.Speed++
		}
	case PowerShield:
		p.HasShield = true
	case PowerKick:
		p.CanKick = true
	case PowerThrow:
		p.CanThrow = true
	case PowerRemote:
		p.HasRemote = true
	case PowerPierce:
		p.HasPierce = true
	case PowerIceBomb:
		p.HasIceBomb = true
	case PowerStar:
		p.StarTicks = StarInvulnTicks
	case PowerSkull:
		p.SkullTicks = SkullCurseTicks
	}
	g.addEvent("powerup", p.ID, "", string(kind))
}

func (g *GameState) applyPlaceBomb(idx int) error {
	p := &g.Players[idx]
	if g.activeBombsByOwner(p.ID) >= p.MaxBombs {
		return ErrBombLimit
	}
	if g.bombIndexAt(p.X, p.Y) >= 0 {
		return ErrCellOccupied
	}
	g.nextBombID++
	fuse := DefaultBombFuseTicks
	if p.HasRemote {
		fuse = RemoteFailsafeTicks
	}
	if p.SkullTicks > 0 {
		// Cursed skull causes rapid unstable fuse.
		fuse = DefaultBombFuseTicks / 2
	}
	b := BombState{
		ID:        g.nextBombID,
		OwnerID:   p.ID,
		X:         p.X,
		Y:         p.Y,
		Range:     p.FlameRange,
		FuseTicks: fuse,
		Remote:    p.HasRemote,
		Pierce:    p.HasPierce,
		IceBomb:   p.HasIceBomb,
	}
	g.Bombs = append(g.Bombs, b)
	g.addEvent("bomb_placed", p.ID, "", fmt.Sprintf("%d,%d", b.X, b.Y))
	return nil
}

func (g *GameState) applyRemoteDetonate(idx int) error {
	p := &g.Players[idx]
	if !p.HasRemote {
		return ErrNoAbility
	}
	for i := range g.Bombs {
		if g.Bombs[i].OwnerID == p.ID && g.Bombs[i].Remote {
			g.detonateBombAtIndex(i)
			g.checkMatchCompletion()
			return nil
		}
	}
	return nil
}

func (g *GameState) applyKick(idx int, dir Direction) error {
	p := &g.Players[idx]
	if !p.CanKick || !IsValidDirection(dir) {
		return ErrNoAbility
	}
	dx, dy := dirDelta(dir)
	bi := g.bombIndexAt(p.X+dx, p.Y+dy)
	if bi < 0 {
		return nil
	}
	g.Bombs[bi].SlideDir = dir
	g.addEvent("bomb_kicked", p.ID, "", string(dir))
	return nil
}

func (g *GameState) applyThrow(idx int, dir Direction) error {
	p := &g.Players[idx]
	if !p.CanThrow || !IsValidDirection(dir) {
		return ErrNoAbility
	}
	dx, dy := dirDelta(dir)
	bi := g.bombIndexAt(p.X, p.Y)
	if bi < 0 {
		bi = g.bombIndexAt(p.X+dx, p.Y+dy)
	}
	if bi < 0 {
		return nil
	}
	// Arc bomb 3 tiles forward over walls/crates, stopping strictly inside the inner playfield.
	// If no walkable unoccupied cell is found along the ray, keep the bomb at its original cell.
	origX, origY := g.Bombs[bi].X, g.Bombs[bi].Y
	tx, ty := p.X+dx*3, p.Y+dy*3
	if tx < 1 {
		tx = 1
	} else if tx > GridCols-2 {
		tx = GridCols - 2
	}
	if ty < 1 {
		ty = 1
	} else if ty > GridRows-2 {
		ty = GridRows - 2
	}
	landed := false
	for steps := 0; steps < GridCols; steps++ {
		if tx < 1 || tx > GridCols-2 || ty < 1 || ty > GridRows-2 {
			break
		}
		if !isSolidTile(g.Grid[ty][tx]) && g.bombIndexAt(tx, ty) < 0 {
			landed = true
			break
		}
		tx += dx
		ty += dy
	}
	if !landed {
		tx, ty = origX, origY
	}
	g.Bombs[bi].X = tx
	g.Bombs[bi].Y = ty
	g.Bombs[bi].SlideDir = DirNone
	g.addEvent("bomb_thrown", p.ID, "", fmt.Sprintf("%d,%d", tx, ty))
	return nil
}

// ProjectForViewer builds a zero-leak snapshot suitable for REST and SSE transport.
// Server PRNG seed and hiddenPowerUps under unbroken crates are strictly omitted.
func (g *GameState) ProjectForViewer(_ string) *ProjectedGameState {
	if g == nil {
		return nil
	}
	grid := make([][]TileType, GridRows)
	for y := 0; y < GridRows; y++ {
		row := make([]TileType, GridCols)
		copy(row, g.Grid[y][:])
		grid[y] = row
	}
	players := make([]PlayerState, len(g.Players))
	copy(players, g.Players)
	bombs := make([]BombState, len(g.Bombs))
	copy(bombs, g.Bombs)
	explosions := make([]ExplosionCell, len(g.Explosions))
	copy(explosions, g.Explosions)
	powerUps := make([]PowerUpItem, len(g.PowerUps))
	copy(powerUps, g.PowerUps)
	events := make([]GameEvent, len(g.Events))
	copy(events, g.Events)

	var standings []FinalStanding
	if len(g.FinalStandings) > 0 {
		standings = make([]FinalStanding, len(g.FinalStandings))
		copy(standings, g.FinalStandings)
	}
	var lastEmote *EmoteEvent
	if g.LastEmote != nil {
		cp := *g.LastEmote
		lastEmote = &cp
	}

	return &ProjectedGameState{
		MatchID:           g.MatchID,
		Mode:              g.Mode,
		MapID:             g.MapID,
		Phase:             g.Phase,
		Tick:              g.Tick,
		Cols:              g.Cols,
		Rows:              g.Rows,
		Grid:              grid,
		Players:           players,
		Bombs:             bombs,
		Explosions:        explosions,
		PowerUps:          powerUps,
		SuddenDeathActive: g.SuddenDeathActive,
		SuddenDeathCursor: g.SuddenDeathCursor,
		WinnerID:          g.WinnerID,
		IsDraw:            g.IsDraw,
		EndReason:         g.EndReason,
		ComboMax:          g.ComboMax,
		LastEmote:         lastEmote,
		Events:            events,
		FinalStandings:    standings,
	}
}
