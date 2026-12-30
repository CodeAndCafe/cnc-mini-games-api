package bomber

import (
	"encoding/json"
	"strings"
	"testing"
)

func testTwoPlayers() []PlayerConfig {
	return []PlayerConfig{
		{ID: "p1", SeatIndex: 0, PlayerType: PlayerTypeUser, DisplayName: "BomberOne", CharacterID: CharClassic, CurrentELO: 1200},
		{ID: "p2", SeatIndex: 1, PlayerType: PlayerTypeBot, DisplayName: "BotTwo", CharacterID: CharCyber, IsBot: true, BotDifficulty: AIMedium, CurrentELO: 1180},
	}
}

func TestAllSevenMapsDeterministicAndSpawnSafe(t *testing.T) {
	maps := []MapID{
		MapCafePlaza, MapIceCavern, MapConveyorFactory,
		MapPortalLab, MapLavaForge, MapNeonCyber, MapServer404,
	}
	for _, m := range maps {
		g1, err := NewGame(NewGameConfig{MatchID: "m1", Mode: ModeAIBattle, MapID: m, Seed: 12345, Players: testTwoPlayers()})
		if err != nil {
			t.Fatalf("NewGame(%s): %v", m, err)
		}
		g2, err := NewGame(NewGameConfig{MatchID: "m1", Mode: ModeAIBattle, MapID: m, Seed: 12345, Players: testTwoPlayers()})
		if err != nil {
			t.Fatalf("NewGame(%s) #2: %v", m, err)
		}
		if g1.Grid != g2.Grid {
			t.Fatalf("map %s not deterministic for identical seed", m)
		}
		for _, p := range g1.Players {
			if isSolidTile(g1.Grid[p.Y][p.X]) {
				t.Fatalf("map %s spawned player %s on solid tile %s", m, p.ID, g1.Grid[p.Y][p.X])
			}
		}
	}
}

func TestProjectionOmitsSeedAndHiddenPowerUps(t *testing.T) {
	g, err := NewGame(NewGameConfig{MatchID: "sec-1", Mode: ModeOnlinePvP, MapID: MapCafePlaza, Seed: 987654321, Players: testTwoPlayers()})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.hiddenPowerUps) == 0 {
		t.Fatal("expected hidden power-ups under crates")
	}
	proj := g.ProjectForViewer("p1")
	raw, err := json.Marshal(proj)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "987654321") || strings.Contains(text, "hiddenPowerUps") || strings.Contains(text, "rngState") {
		t.Fatalf("projection leaked internal state: %s", text)
	}
	if len(proj.PowerUps) != 0 {
		t.Fatalf("expected 0 visible powerups before breaking crates, got %d", len(proj.PowerUps))
	}
}

func TestBarrel3x3ChainAndCrackedLavaAndKickPortal(t *testing.T) {
	g, err := NewGame(NewGameConfig{MatchID: "mech-1", Mode: ModeOnlinePvP, MapID: MapPortalLab, Seed: 77, Players: testTwoPlayers()})
	if err != nil {
		t.Fatal(err)
	}
	// Clear center row y=5 for deterministic test of portal + kick + barrel + cracked floor.
	for x := 1; x < GridCols-1; x++ {
		g.Grid[5][x] = TileEmpty
	}
	pa := Coord{X: 3, Y: 5}
	pb := Coord{X: 11, Y: 5}
	g.Grid[pa.Y][pa.X] = TilePortalA
	g.Grid[pb.Y][pb.X] = TilePortalB
	g.portalA = &pa
	g.portalB = &pb

	// 1. Kicked bomb teleports through Portal A -> Portal B!
	g.Players[0].X = 1
	g.Players[0].Y = 5
	g.Players[0].CanKick = true
	g.Players[0].MaxBombs = 2
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionMove, Direction: DirRight}); err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionPlaceBomb}); err != nil {
		t.Fatal(err)
	}
	// Move back left, then kick bomb right into Portal A (3,5).
	_ = g.ApplyAction("p1", ActionPayload{Action: ActionMove, Direction: DirLeft})
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionKick, Direction: DirRight}); err != nil {
		t.Fatal(err)
	}
	g.StepTick() // bomb moves (2,5) -> (3,5) -> warps to (11,5)!
	if len(g.Bombs) != 1 || g.Bombs[0].X != 11 || g.Bombs[0].Y != 5 {
		t.Fatalf("expected kicked bomb to teleport to (11,5), got %+v", g.Bombs)
	}

	// 2. Player walking into Portal A teleports to Portal B.
	g.Players[0].X = 2
	g.Players[0].Y = 5
	g.Bombs = nil
	_ = g.ApplyAction("p1", ActionPayload{Action: ActionMove, Direction: DirRight})
	if g.Players[0].X != 11 || g.Players[0].Y != 5 {
		t.Fatalf("expected player to teleport to (11,5), got (%d,%d)", g.Players[0].X, g.Players[0].Y)
	}

	// 3. Chain detonation + 3x3 barrel blast + cracked -> lava.
	g.Grid[5][6] = TileBarrel
	g.Grid[5][7] = TileCracked
	g.Players[0].X = 1
	g.Players[0].Y = 1
	g.Players[0].HasRemote = true
	g.Bombs = []BombState{
		{ID: 10, OwnerID: "p1", X: 5, Y: 5, Range: 2, FuseTicks: 50, Remote: true},
	}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionDetonate}); err != nil {
		t.Fatal(err)
	}
	if g.Grid[5][6] != TileEmpty {
		t.Fatalf("expected barrel at (6,5) destroyed, got %s", g.Grid[5][6])
	}
	if g.Grid[5][7] != TileLava {
		t.Fatalf("expected cracked tile at (7,5) turned into lava by barrel 3x3 blast, got %s", g.Grid[5][7])
	}
	if g.ComboMax < 2 {
		t.Fatalf("expected chain combo >= 2 from bomb+barrel, got %d", g.ComboMax)
	}
}

func TestBotSafetyAndSuddenDeathCompletion(t *testing.T) {
	g, err := NewGame(NewGameConfig{
		MatchID: "bot-sd-1",
		Mode:    ModeAIBattle,
		MapID:   MapNeonCyber,
		Seed:    555,
		Players: []PlayerConfig{
			{ID: "b1", SeatIndex: 0, PlayerType: PlayerTypeBot, DisplayName: "B1", CharacterID: CharNinja, IsBot: true, BotDifficulty: AIHard},
			{ID: "b2", SeatIndex: 1, PlayerType: PlayerTypeBot, DisplayName: "B2", CharacterID: CharGlitch, IsBot: true, BotDifficulty: AIMedium},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for step := 0; step < MaxMatchTicks+20 && g.Phase == PhasePlaying; step++ {
		if step%3 == 0 {
			StepAllBots(g)
		}
		g.StepTick()
	}
	if g.Phase != PhaseMatchOver {
		t.Fatalf("expected match to finish cleanly by sudden death/time limit, tick=%d", g.Tick)
	}
	if len(g.FinalStandings) != 2 {
		t.Fatalf("expected 2 standings, got %d", len(g.FinalStandings))
	}
}

func TestRunScoringAndLogisticELO(t *testing.T) {
	score, before, after, delta := ComputeRunScoreAndELO(RunScoreInput{
		Mode:              ModeCampaign,
		Stage:             5,
		Victory:           true,
		StageCleared:      5,
		MonstersKilled:    10,
		CratesBroken:      18,
		PowerupsCollected: 6,
		BossKilled:        true,
		EasterEggsFound:   2,
		ComboMax:          4,
		DurationSec:       85,
		CurrentELO:        1200,
		MatchesPlayed:     3,
	})
	if score < 8000 || before != 1200 || delta <= 0 || delta > MaxRunEloGain || after != before+delta {
		t.Fatalf("unexpected run score/ELO: score=%d before=%d after=%d delta=%d", score, before, after, delta)
	}
}

func TestThrowNeverLandsInsideBorderWallOrSolidTile(t *testing.T) {
	g, err := NewGame(NewGameConfig{MatchID: "throw-1", Mode: ModeOnlinePvP, MapID: MapCafePlaza, Seed: 11, Players: testTwoPlayers()})
	if err != nil {
		t.Fatal(err)
	}
	// Place P1 near right border with all cells right of P1 blocked by crates.
	g.Players[0].X = GridCols - 4
	g.Players[0].Y = 1
	g.Players[0].CanThrow = true
	g.Grid[1][GridCols-4] = TileEmpty
	g.Grid[1][GridCols-3] = TileCrate
	g.Grid[1][GridCols-2] = TileCrate

	g.Bombs = []BombState{{ID: 1, OwnerID: "p1", X: GridCols - 4, Y: 1, Range: 2, FuseTicks: 30}}
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionThrow, Direction: DirRight}); err != nil {
		t.Fatalf("ActionThrow: %v", err)
	}
	b := g.Bombs[0]
	if b.X <= 0 || b.X >= GridCols-1 || b.Y <= 0 || b.Y >= GridRows-1 {
		t.Fatalf("thrown bomb landed inside outer border wall at (%d,%d)", b.X, b.Y)
	}
	if isSolidTile(g.Grid[b.Y][b.X]) {
		t.Fatalf("thrown bomb landed inside solid tile %s at (%d,%d)", g.Grid[b.Y][b.X], b.X, b.Y)
	}
	if b.X != GridCols-4 || b.Y != 1 {
		t.Fatalf("expected unlandable throw to keep bomb at original (%d,1), got (%d,%d)", GridCols-4, b.X, b.Y)
	}

	// Open cell at (GridCols-2, 1): throw should land cleanly on (GridCols-2, 1).
	g.Grid[1][GridCols-2] = TileEmpty
	if err := g.ApplyAction("p1", ActionPayload{Action: ActionThrow, Direction: DirRight}); err != nil {
		t.Fatalf("ActionThrow open cell: %v", err)
	}
	if g.Bombs[0].X != GridCols-2 || g.Bombs[0].Y != 1 {
		t.Fatalf("expected thrown bomb to land at (%d,1), got (%d,%d)", GridCols-2, g.Bombs[0].X, g.Bombs[0].Y)
	}
}
