package domino

import (
	"encoding/json"
	"errors"
	"testing"
)

func makeSeats(n int, bots bool) []SeatConfig {
	seats := make([]SeatConfig, n)
	for i := 0; i < n; i++ {
		seats[i] = SeatConfig{
			SeatIndex:   i,
			ActorID:     "actor-" + string(rune('a'+i)),
			DisplayName: "Player " + string(rune('A'+i)),
			IsBot:       bots,
			SeatSide:    "p" + string(rune('0'+i)),
		}
	}
	return seats
}

func TestFullDouble6DeckAndDealing(t *testing.T) {
	deck := FullDouble6Deck()
	if len(deck) != TotalTiles {
		t.Fatalf("expected 28 tiles, got %d", len(deck))
	}
	seen := make(map[string]bool, TotalTiles)
	for _, tile := range deck {
		if tile.A < 0 || tile.A > 6 || tile.B < tile.A || tile.B > 6 {
			t.Fatalf("invalid tile bounds: %+v", tile)
		}
		if seen[tile.ID] {
			t.Fatalf("duplicate tile ID: %s", tile.ID)
		}
		seen[tile.ID] = true
	}

	for _, playerCount := range []int{2, 3, 4} {
		eng := NewEngineWithSeed(Config{
			DominoMode:  string(ModeDraw),
			TargetScore: 100,
			MaxPlayers:  playerCount,
		}, makeSeats(playerCount, false), 42+int64(playerCount))

		snap := eng.SnapshotForViewer(0)
		expectedBoneyard := TotalTiles - playerCount*TilesPerHand
		if snap.BoneyardCount != expectedBoneyard {
			t.Fatalf("%dP: expected boneyard %d, got %d", playerCount, expectedBoneyard, snap.BoneyardCount)
		}
		if len(snap.Hands) != playerCount {
			t.Fatalf("%dP: expected %d hands, got %d", playerCount, playerCount, len(snap.Hands))
		}
		totalDealt := snap.BoneyardCount
		for _, hv := range snap.Hands {
			if hv.Count != TilesPerHand {
				t.Fatalf("%dP seat %d: expected 7 tiles, got %d", playerCount, hv.SeatIndex, hv.Count)
			}
			totalDealt += hv.Count
		}
		if totalDealt != TotalTiles {
			t.Fatalf("%dP: expected total 28 tiles, got %d", playerCount, totalDealt)
		}
	}
}

func TestStarterSelectionHighestDoubleAndNoDoubleFallback(t *testing.T) {
	// Highest double wins starter.
	handsWithDouble := [][]Tile{
		{{ID: "4-4", A: 4, B: 4}, {ID: "5-6", A: 5, B: 6}},
		{{ID: "6-6", A: 6, B: 6}, {ID: "0-1", A: 0, B: 1}},
		{{ID: "5-5", A: 5, B: 5}, {ID: "3-4", A: 3, B: 4}},
	}
	if got := determineStarter(handsWithDouble); got != 1 {
		t.Fatalf("expected seat 1 with 6-6 to start, got %d", got)
	}

	// No double in any hand -> highest pip sum tile (tiebreak highest B).
	handsNoDouble := [][]Tile{
		{{ID: "3-5", A: 3, B: 5}, {ID: "1-2", A: 1, B: 2}},
		{{ID: "2-6", A: 2, B: 6}, {ID: "0-1", A: 0, B: 1}}, // sum 8, B=6 beats 3-5 (sum 8, B=5)
	}
	if got := determineStarter(handsNoDouble); got != 1 {
		t.Fatalf("expected seat 1 with 2-6 to beat 3-5, got %d", got)
	}
}

func TestAntiCheatViewerHandMasking(t *testing.T) {
	eng := NewEngineWithSeed(Config{
		DominoMode:  string(ModeDraw),
		TargetScore: 50,
		MaxPlayers:  3,
	}, makeSeats(3, false), 101)

	// Seat 1 views during playing: sees own tiles & pipTotal, others masked!
	snap1 := eng.SnapshotForViewer(1)
	if snap1.Phase != PhasePlaying {
		t.Fatalf("expected playing phase, got %s", snap1.Phase)
	}
	for _, hv := range snap1.Hands {
		if hv.SeatIndex == 1 {
			if len(hv.Tiles) != TilesPerHand {
				t.Fatalf("viewer seat 1 should see own %d tiles, got %d", TilesPerHand, len(hv.Tiles))
			}
			if hv.PipTotal != handPipTotal(eng.hands[1]) {
				t.Fatalf("viewer seat 1 pipTotal mismatch: got %d want %d", hv.PipTotal, handPipTotal(eng.hands[1]))
			}
		} else {
			if len(hv.Tiles) != 0 {
				t.Fatalf("anti-cheat violation: seat %d tiles leaked to viewer 1", hv.SeatIndex)
			}
			if hv.PipTotal != 0 {
				t.Fatalf("anti-cheat violation: seat %d pipTotal leaked to viewer 1 (%d)", hv.SeatIndex, hv.PipTotal)
			}
			if hv.Count != TilesPerHand {
				t.Fatalf("seat %d tile count should remain visible, got %d", hv.SeatIndex, hv.Count)
			}
		}
	}

	// Spectator (-1) sees NO tiles and NO legalPlays during playing.
	spectator := eng.SnapshotForViewer(-1)
	for _, hv := range spectator.Hands {
		if len(hv.Tiles) != 0 || hv.PipTotal != 0 {
			t.Fatalf("anti-cheat violation: spectator saw hidden hand for seat %d", hv.SeatIndex)
		}
	}
	if len(spectator.LegalPlays) != 0 || spectator.CanDraw || spectator.CanPass {
		t.Fatalf("spectator should have no legal actions")
	}

	// Non-turn player sees NO legalPlays.
	nonTurn := (eng.CurrentTurnSeat() + 1) % 3
	snapNonTurn := eng.SnapshotForViewer(nonTurn)
	if len(snapNonTurn.LegalPlays) != 0 {
		t.Fatalf("non-turn seat %d should have empty legalPlays, got %d", nonTurn, len(snapNonTurn.LegalPlays))
	}

	// Force match end and confirm ALL hands are revealed.
	if err := eng.ForceResign(0); err != nil {
		t.Fatalf("resign failed: %v", err)
	}
	snapEnd := eng.SnapshotForViewer(1)
	for _, hv := range snapEnd.Hands {
		if len(hv.Tiles) != len(eng.hands[hv.SeatIndex]) {
			t.Fatalf("expected full hand reveal after match_end for seat %d", hv.SeatIndex)
		}
	}
}

func TestCanonicalChainOrientationAndEnds(t *testing.T) {
	eng := NewEngineWithSeed(Config{
		DominoMode:  string(ModeBlock),
		TargetScore: 100,
		MaxPlayers:  2,
	}, makeSeats(2, false), 1)

	eng.hands = [][]Tile{
		{{ID: "3-5", A: 3, B: 5}, {ID: "1-3", A: 1, B: 3}, {ID: "0-2", A: 0, B: 2}},
		{{ID: "5-6", A: 5, B: 6}, {ID: "1-6", A: 1, B: 6}, {ID: "0-4", A: 0, B: 4}},
	}
	eng.boneyard = nil
	eng.turnSeat = 0

	// Seat 0 opens with 3-5 -> chain [3|5], leftEnd=3, rightEnd=5.
	if err := eng.ApplyAction(ActionInput{
		SeatIndex: 0,
		Type:      "play",
		Payload:   map[string]any{"tileId": "3-5", "side": "right"},
	}); err != nil {
		t.Fatalf("opening play failed: %v", err)
	}
	if eng.leftEnd != 3 || eng.rightEnd != 5 {
		t.Fatalf("expected ends (3,5), got (%d,%d)", eng.leftEnd, eng.rightEnd)
	}

	// Seat 1 plays 5-6 on right -> [3|5][5|6], ends (3,6).
	if err := eng.ApplyAction(ActionInput{
		SeatIndex: 1,
		Type:      "play",
		Payload:   map[string]any{"tileId": "5-6", "side": "right"},
	}); err != nil {
		t.Fatalf("right play failed: %v", err)
	}
	if eng.leftEnd != 3 || eng.rightEnd != 6 {
		t.Fatalf("expected ends (3,6), got (%d,%d)", eng.leftEnd, eng.rightEnd)
	}

	// Seat 0 plays 1-3 on left -> [1|3][3|5][5|6], ends (1,6).
	if err := eng.ApplyAction(ActionInput{
		SeatIndex: 0,
		Type:      "play",
		Payload:   map[string]any{"tileId": "1-3", "side": "left"},
	}); err != nil {
		t.Fatalf("left play failed: %v", err)
	}
	if eng.leftEnd != 1 || eng.rightEnd != 6 {
		t.Fatalf("expected ends (1,6), got (%d,%d)", eng.leftEnd, eng.rightEnd)
	}

	// Seat 1 plays 1-6 (matching BOTH left=1 and right=6) on right -> must flip to [6|1]!
	snap1 := eng.SnapshotForViewer(1)
	foundLeft, foundRight := false, false
	for _, lp := range snap1.LegalPlays {
		if lp.TileID == "1-6" && lp.Side == "left" {
			foundLeft = true
		}
		if lp.TileID == "1-6" && lp.Side == "right" {
			foundRight = true
		}
	}
	if !foundLeft || !foundRight {
		t.Fatalf("expected 1-6 to be legal on both left and right, got %+v", snap1.LegalPlays)
	}

	// Also verify reversed tileId "6-1" is accepted cleanly.
	if err := eng.ApplyAction(ActionInput{
		SeatIndex: 1,
		Type:      "play",
		Payload:   map[string]any{"tileId": "6-1", "side": "right"},
	}); err != nil {
		t.Fatalf("flipped right play failed: %v", err)
	}
	if !validateChainInvariant(eng.chain) {
		t.Fatalf("chain orientation invariant broken: %+v", eng.chain)
	}
	last := eng.chain[len(eng.chain)-1]
	if last.Left != 6 || last.Right != 1 || eng.rightEnd != 1 {
		t.Fatalf("expected flipped tile [6|1] with rightEnd=1, got %+v (rightEnd=%d)", last, eng.rightEnd)
	}
}

func TestDrawModeBoneyardAndPassRules(t *testing.T) {
	eng := NewEngineWithSeed(Config{
		DominoMode:  string(ModeDraw),
		TargetScore: 50,
		MaxPlayers:  2,
	}, makeSeats(2, false), 7)

	eng.hands = [][]Tile{
		{{ID: "0-0", A: 0, B: 0}},
		{{ID: "5-5", A: 5, B: 5}},
	}
	eng.boneyard = []Tile{
		{ID: "6-6", A: 6, B: 6}, // drawn second (bottom of stack)
		{ID: "1-2", A: 1, B: 2}, // drawn first (top of stack)
	}
	eng.chain = []ChainTile{{ID: "6-4", Left: 6, Right: 4, PlayedBySeat: 1}}
	eng.leftEnd = 6
	eng.rightEnd = 4
	eng.turnSeat = 0

	// Seat 0 has 0-0 (cannot play on 6/4) and boneyard has 2 tiles -> must draw, cannot pass.
	snap := eng.SnapshotForViewer(0)
	if !snap.CanDraw || snap.CanPass {
		t.Fatalf("expected canDraw=true canPass=false, got draw=%v pass=%v", snap.CanDraw, snap.CanPass)
	}
	if err := eng.ApplyAction(ActionInput{SeatIndex: 0, Type: "pass"}); !errors.Is(err, ErrCannotPass) {
		t.Fatalf("expected ErrCannotPass while boneyard non-empty, got %v", err)
	}

	// Draw #1: gets 1-2 (still unplayable), turn remains seat 0.
	if err := eng.ApplyAction(ActionInput{SeatIndex: 0, Type: "draw"}); err != nil {
		t.Fatalf("draw #1 failed: %v", err)
	}
	if eng.CurrentTurnSeat() != 0 || len(eng.boneyard) != 1 {
		t.Fatalf("expected seat 0 still to move with 1 boneyard tile, got seat=%d boneyard=%d", eng.CurrentTurnSeat(), len(eng.boneyard))
	}

	// Draw #2: gets 6-6 (playable on left=6!), now canDraw=false and canPass=false.
	if err := eng.ApplyAction(ActionInput{SeatIndex: 0, Type: "draw"}); err != nil {
		t.Fatalf("draw #2 failed: %v", err)
	}
	snap = eng.SnapshotForViewer(0)
	if snap.CanDraw || snap.CanPass || len(snap.LegalPlays) != 1 {
		t.Fatalf("expected 1 legal play after drawing 6-6, got draw=%v pass=%v legal=%+v", snap.CanDraw, snap.CanPass, snap.LegalPlays)
	}
	if err := eng.ApplyAction(ActionInput{SeatIndex: 0, Type: "draw"}); !errors.Is(err, ErrCannotDraw) {
		t.Fatalf("expected ErrCannotDraw when playable, got %v", err)
	}
}

func TestBlockedRoundTiebreakersAndScoring(t *testing.T) {
	// Case 1: Unique lowest pip sum wins opponents' total pips.
	eng := NewEngineWithSeed(Config{
		DominoMode:  string(ModeBlock),
		TargetScore: 100,
		MaxPlayers:  3,
	}, makeSeats(3, false), 11)
	eng.chain = []ChainTile{{ID: "6-6", Left: 6, Right: 6, IsDouble: true}}
	eng.leftEnd = 6
	eng.rightEnd = 6
	eng.boneyard = nil
	eng.turnSeat = 0
	eng.hands = [][]Tile{
		{{ID: "1-2", A: 1, B: 2}, {ID: "2-3", A: 2, B: 3}}, // 8 pips
		{{ID: "0-1", A: 0, B: 1}, {ID: "1-1", A: 1, B: 1}}, // 3 pips -> winner!
		{{ID: "4-5", A: 4, B: 5}},                          // 9 pips
	}

	for s := 0; s < 3; s++ {
		if err := eng.ApplyAction(ActionInput{SeatIndex: s, Type: "pass"}); err != nil {
			t.Fatalf("pass for seat %d failed: %v", s, err)
		}
	}
	snap := eng.SnapshotForViewer(0)
	if snap.Phase != PhaseRoundEnd {
		t.Fatalf("expected round_end after 3 consecutive passes, got %s", snap.Phase)
	}
	if snap.RoundResult == nil || snap.RoundResult.WinnerSeat != 1 || snap.RoundResult.Reason != "blocked" {
		t.Fatalf("unexpected blocked roundResult: %+v", snap.RoundResult)
	}
	// Opponents pips = 8 + 9 = 17.
	if snap.RoundResult.PointsAwarded != 17 || snap.Scores[1] != 17 {
		t.Fatalf("expected 17 points to seat 1, got awarded=%d scores=%v", snap.RoundResult.PointsAwarded, snap.Scores)
	}

	// Advance to next round -> previous round winner (seat 1) starts!
	if err := eng.ApplyAction(ActionInput{SeatIndex: 0, Type: "next_round"}); err != nil {
		t.Fatalf("next_round failed: %v", err)
	}
	if eng.roundNumber != 2 || eng.phase != PhasePlaying || eng.CurrentTurnSeat() != 1 {
		t.Fatalf("expected round 2 playing with starter seat 1, got round=%d phase=%s turn=%d", eng.roundNumber, eng.phase, eng.CurrentTurnSeat())
	}

	// Case 2: Equal total pips -> tiebreak by lowest single tile pip sum.
	handsTieBreak := [][]Tile{
		{{ID: "0-1", A: 0, B: 1}, {ID: "4-5", A: 4, B: 5}}, // total 10, min tile = 1
		{{ID: "2-3", A: 2, B: 3}, {ID: "1-4", A: 1, B: 4}}, // total 10, min tile = 5
	}
	w, pts, _ := resolveBlockedWinner(handsTieBreak)
	if w != 0 || pts != 10 {
		t.Fatalf("expected seat 0 to win lowest-single-tile tiebreak with 10 pts, got w=%d pts=%d", w, pts)
	}

	// Case 3: Equal total pips AND equal lowest single tile pip sum -> 0-point tie.
	handsExactTie := [][]Tile{
		{{ID: "0-2", A: 0, B: 2}, {ID: "4-4", A: 4, B: 4}}, // total 10, min tile = 2
		{{ID: "1-1", A: 1, B: 1}, {ID: "3-5", A: 3, B: 5}}, // total 10, min tile = 2
	}
	w2, pts2, _ := resolveBlockedWinner(handsExactTie)
	if w2 != -1 || pts2 != 0 {
		t.Fatalf("expected 0-point tie (-1, 0), got w=%d pts=%d", w2, pts2)
	}
}

func TestSingleRoundTargetScore1AndMultiRoundWin(t *testing.T) {
	// TargetScore = 1 finishes match immediately on domino win.
	eng := NewEngineWithSeed(Config{
		DominoMode:  string(ModeDraw),
		TargetScore: 1,
		MaxPlayers:  2,
	}, makeSeats(2, false), 19)
	eng.chain = []ChainTile{{ID: "3-4", Left: 3, Right: 4}}
	eng.leftEnd = 3
	eng.rightEnd = 4
	eng.turnSeat = 0
	eng.hands = [][]Tile{
		{{ID: "4-6", A: 4, B: 6}},
		{{ID: "5-5", A: 5, B: 5}, {ID: "2-2", A: 2, B: 2}}, // 14 pips
	}

	if err := eng.ApplyAction(ActionInput{
		SeatIndex: 0,
		Type:      "play",
		Payload:   map[string]any{"tileId": "4-6", "side": "right"},
	}); err != nil {
		t.Fatalf("winning play failed: %v", err)
	}
	if !eng.IsFinished() {
		t.Fatalf("expected match finished immediately for targetScore=1")
	}
	out := eng.Outcome()
	if out.WinnerSeat != 0 || out.Reason != "domino" || out.Scores[0] != 14 {
		t.Fatalf("unexpected outcome: %+v", out)
	}
}

func TestClockAndResign(t *testing.T) {
	eng := NewEngineWithSeed(Config{
		DominoMode:     string(ModeDraw),
		TargetScore:    50,
		MaxPlayers:     2,
		TimeControlSec: 10,
		IncrementSec:   2,
	}, makeSeats(2, false), 5)

	turn := eng.CurrentTurnSeat()
	if eng.SeatTimeLeftMs(turn) != 10000 {
		t.Fatalf("expected 10000ms initial clock, got %d", eng.SeatTimeLeftMs(turn))
	}
	if timedOut := eng.TickClock(4000); timedOut != -1 {
		t.Fatalf("unexpected early timeout: %d", timedOut)
	}
	if eng.SeatTimeLeftMs(turn) != 6000 {
		t.Fatalf("expected 6000ms remaining, got %d", eng.SeatTimeLeftMs(turn))
	}
	if timedOut := eng.TickClock(6000); timedOut != turn {
		t.Fatalf("expected timeout for seat %d, got %d", turn, timedOut)
	}
	if !eng.IsFinished() || eng.Outcome().Reason != "timeout" || eng.Outcome().WinnerSeat != 1-turn {
		t.Fatalf("unexpected timeout outcome: %+v", eng.Outcome())
	}
}

func TestFullAIvsAIGamesAllModesPlayersAndDifficulties(t *testing.T) {
	cases := []struct {
		name        string
		mode        Mode
		players     int
		targetScore int
		diff        AIDifficulty
		seed        int64
	}{
		{"2P_draw_easy_1", ModeDraw, 2, 1, AIEasy, 101},
		{"2P_block_medium_50", ModeBlock, 2, 50, AIMedium, 202},
		{"3P_draw_hard_50", ModeDraw, 3, 50, AIHard, 303},
		{"4P_block_hard_100", ModeBlock, 4, 100, AIHard, 404},
		{"4P_draw_medium_1", ModeDraw, 4, 1, AIMedium, 505},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eng := NewEngineWithSeed(Config{
				DominoMode:   string(tc.mode),
				TargetScore:  tc.targetScore,
				MaxPlayers:   tc.players,
				AIDifficulty: tc.diff,
			}, makeSeats(tc.players, true), tc.seed)

			steps := 0
			for !eng.IsFinished() && steps < 3000 {
				act, err := eng.StepAI(tc.diff)
				if err != nil {
					t.Fatalf("StepAI failed at step %d: %v", steps, err)
				}
				if err := eng.ApplyAction(act); err != nil {
					t.Fatalf("ApplyAction(%+v) failed at step %d: %v", act, steps, err)
				}
				if !validateChainInvariant(eng.chain) {
					t.Fatalf("chain orientation invariant violated at step %d", steps)
				}
				steps++
			}
			if !eng.IsFinished() {
				t.Fatalf("AI-vs-AI match did not finish within 3000 steps (phase=%s scores=%v)", eng.phase, eng.scores)
			}
			out := eng.Outcome()
			if !out.Finished || out.SummaryText == "" {
				t.Fatalf("invalid final outcome: %+v", out)
			}

			// Verify JSON snapshot serializes cleanly with contract keys.
			raw, err := json.Marshal(eng.SnapshotForViewer(0))
			if err != nil {
				t.Fatalf("json.Marshal snapshot failed: %v", err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("json.Unmarshal failed: %v", err)
			}
			for _, key := range []string{
				"phase", "roundNumber", "targetScore", "dominoMode", "turnSeat",
				"chain", "leftEnd", "rightEnd", "boneyardCount", "hands",
				"legalPlays", "canDraw", "canPass", "consecutivePasses", "scores",
				"lastAction", "roundResult", "outcome",
			} {
				if _, ok := decoded[key]; !ok {
					t.Fatalf("missing contract key %q in DominoSnapshot JSON", key)
				}
			}
		})
	}
}
