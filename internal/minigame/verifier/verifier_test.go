package verifier

import (
	"fmt"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/kittens"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/uno"
)

func fixedNow() time.Time {
	return time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
}

func assertDigestDeterministic(t *testing.T, res VerifiedMatchResult) {
	t.Helper()
	if len(res.Digest) != 64 {
		t.Fatalf("expected 64-char sha256 hex digest, got %q", res.Digest)
	}
	recomputed := ComputeCanonicalDigest(res)
	if recomputed != res.Digest {
		t.Fatalf("digest mismatch: got %q want %q", res.Digest, recomputed)
	}
	tampered := res
	tampered.Turns++
	if ComputeCanonicalDigest(tampered) == res.Digest {
		t.Fatal("mutated result must produce a different canonical digest")
	}
}

func buildFinishedMonopolyGame(t *testing.T, ruleMode monopoly.RuleMode) *monopoly.GameState {
	t.Helper()
	rules := monopoly.GameRulesConfig{}
	if ruleMode == monopoly.RuleHouse {
		rules.FreeParkingPot = true
	}
	g, err := monopoly.NewGame("match-mono-1", monopoly.ModeSoloAI, rules, monopoly.BotMedium, []monopoly.PlayerConfig{
		{ID: "p1", PlayerType: monopoly.PlayerTypeUser, DisplayName: "TyPhu1", TokenID: monopoly.TokenDragon, CurrentELO: 1200},
		{ID: "bot1", PlayerType: monopoly.PlayerTypeBot, DisplayName: "Bot1", TokenID: monopoly.TokenLotus, BotDifficulty: monopoly.BotMedium},
	}, 42, nil)
	if err != nil {
		t.Fatalf("NewGame monopoly: %v", err)
	}
	g.TurnNumber = 24
	g.Players[0].Cash = 18000
	g.Players[1].Cash = 0
	g.Players[1].Bankrupt = true
	g.Players[1].EliminationOrder = 1
	g.Properties[1].OwnerID = "p1"
	g.Properties[1].Houses = 2
	g.BankHouses = 30
	g.Phase = monopoly.PhaseGameOver
	g.WinnerID = "p1"
	g.EndReason = "last_survivor"
	g.FinalStandings = monopoly.ComputeFinalStandings(g)
	return g
}

func TestVerifyMonopolyValidAndTampered(t *testing.T) {
	// Valid Official Win
	g := buildFinishedMonopolyGame(t, monopoly.RuleOfficial)
	res := VerifyMonopoly(g, "solo_ai", 180, fixedNow())
	if !res.IntegrityPassed || !res.RankedEligible || res.Outcome != OutcomeWin || res.WinnerID != "p1" || res.RuleMode != "official" {
		t.Fatalf("expected valid official monopoly result, got %+v", res)
	}
	assertDigestDeterministic(t, res)

	// Valid Solo Loss (Bot wins)
	gLoss := buildFinishedMonopolyGame(t, monopoly.RuleHouse)
	gLoss.Players[0].Cash = 0
	gLoss.Players[0].Bankrupt = true
	gLoss.Players[0].EliminationOrder = 1
	gLoss.Players[1].Cash = 22000
	gLoss.Players[1].Bankrupt = false
	gLoss.Players[1].EliminationOrder = 0
	gLoss.Properties[1].OwnerID = "bot1"
	gLoss.WinnerID = "bot1"
	gLoss.FinalStandings = monopoly.ComputeFinalStandings(gLoss)
	resLoss := VerifyMonopoly(gLoss, "solo_ai", 120, fixedNow())
	if !resLoss.IntegrityPassed || resLoss.Outcome != OutcomeLoss || resLoss.WinnerID != "bot1" || resLoss.RuleMode != "house" {
		t.Fatalf("expected valid monopoly loss result, got %+v", resLoss)
	}

	// Valid completed VisitUpgrade full AI simulation (non-monopoly single-tile buildings pass verifier!)
	gVU, err := monopoly.NewGame("match-mono-vu", monopoly.ModeSoloAI, monopoly.GameRulesConfig{VisitUpgrade: true, TurnLimit: 60}, monopoly.BotHard, []monopoly.PlayerConfig{
		{ID: "p1", PlayerType: monopoly.PlayerTypeBot, DisplayName: "Bot1", TokenID: monopoly.TokenDragon, BotDifficulty: monopoly.BotHard},
		{ID: "p2", PlayerType: monopoly.PlayerTypeBot, DisplayName: "Bot2", TokenID: monopoly.TokenLotus, BotDifficulty: monopoly.BotMedium},
		{ID: "p3", PlayerType: monopoly.PlayerTypeBot, DisplayName: "Bot3", TokenID: monopoly.TokenCoffee, BotDifficulty: monopoly.BotHard},
	}, 98765, nil)
	if err != nil {
		t.Fatalf("NewGame visitUpgrade: %v", err)
	}
	for steps := 0; gVU.Phase != monopoly.PhaseGameOver && steps < 3000; steps++ {
		if _, acted, stepErr := gVU.StepAI(); stepErr != nil || !acted {
			t.Fatalf("VisitUpgrade StepAI step %d failed: acted=%v err=%v", steps, acted, stepErr)
		}
	}
	resVU := VerifyMonopoly(gVU, "solo_ai", 240, fixedNow())
	if !resVU.IntegrityPassed || resVU.RuleMode != "house" {
		t.Fatalf("expected valid VisitUpgrade verification result, got %+v", resVU)
	}
	assertDigestDeterministic(t, resVU)

	// Tampered: negative cash + exceeded bank houses + wrong net worth + invalid tile + mismatched winner
	gBad := buildFinishedMonopolyGame(t, monopoly.RuleOfficial)
	gBad.Players[0].Cash = -500
	gBad.Players[0].Position = 44
	gBad.BankHouses = 35
	gBad.WinnerID = "bot1"
	gBad.FinalStandings[0].NetWorth += 9999
	resBad := VerifyMonopoly(gBad, "solo_ai", 180, fixedNow())
	if resBad.IntegrityPassed || resBad.RankedEligible || len(resBad.Violations) < 4 {
		t.Fatalf("expected tampered monopoly to fail multiple checks, got passed=%v violations=%v", resBad.IntegrityPassed, resBad.Violations)
	}
	assertDigestDeterministic(t, resBad)
}

func buildFinishedGunnyGame(t *testing.T, mode gunny.GameMode) *gunny.GameState {
	t.Helper()
	players := []gunny.PlayerConfig{
		{ID: "p1", PlayerType: gunny.PlayerTypeUser, DisplayName: "Hero1", Team: 1, WeaponID: gunny.WeaponLuudan, AvatarID: gunny.AvatarKnight, CurrentELO: 1200},
	}
	if mode != gunny.ModeBossRaid {
		players = append(players, gunny.PlayerConfig{
			ID: "p2", PlayerType: gunny.PlayerTypeBot, DisplayName: "Bot2", Team: 2, IsBot: true, BotDifficulty: gunny.BotMedium, WeaponID: gunny.WeaponSamset, AvatarID: gunny.AvatarRanger,
		})
	}
	g, err := gunny.NewGame(gunny.NewGameConfig{
		GameID:        "match-gunny-1",
		RoomCode:      "GUN001",
		Mode:          mode,
		MapID:         gunny.MapBridge,
		BossID:        gunny.BossAntQueen,
		BotDifficulty: gunny.BotMedium,
		Seed:          99,
		Players:       players,
	})
	if err != nil {
		t.Fatalf("NewGame gunny: %v", err)
	}
	g.TurnNumber = 10
	return g
}

func TestVerifyGunnyValidWinLossDrawAndTampered(t *testing.T) {
	// 1. Valid PvP Win
	gWin := buildFinishedGunnyGame(t, gunny.ModeSoloPvP)
	gWin.Actors[1].HP = 0
	gWin.Actors[1].Alive = false
	gWin.Actors[1].KOReason = "damage"
	gWin.Phase = gunny.PhaseGameOver
	gWin.WinnerTeam = 1
	gWin.EndReason = "team_eliminated"
	gWin.FinalStandings = gunny.ComputeFinalStandings(gWin)
	gWin.WinnerID = gWin.FinalStandings[0].PlayerID
	resWin := VerifyGunny(gWin, 95, fixedNow())
	if !resWin.IntegrityPassed || resWin.Outcome != OutcomeWin || resWin.IsDraw || resWin.WinnerTeam == nil || *resWin.WinnerTeam != 1 {
		t.Fatalf("expected valid gunny win, got %+v", resWin)
	}
	assertDigestDeterministic(t, resWin)

	// 2. Valid Mutual-KO Draw (winnerTeam == nil, isDraw == true, outcome == "draw")
	gDraw := buildFinishedGunnyGame(t, gunny.ModeOnlinePvP)
	gDraw.Actors[0].HP = 0
	gDraw.Actors[0].Alive = false
	gDraw.Actors[0].KOReason = "damage"
	gDraw.Actors[1].HP = 0
	gDraw.Actors[1].Alive = false
	gDraw.Actors[1].KOReason = "abyss"
	gDraw.Actors[1].Y = gunny.AbyssY
	gDraw.Phase = gunny.PhaseGameOver
	gDraw.WinnerTeam = 0
	gDraw.EndReason = "double_ko"
	gDraw.WinnerID = ""
	gDraw.FinalStandings = gunny.ComputeFinalStandings(gDraw)
	resDraw := VerifyGunny(gDraw, 110, fixedNow())
	if !resDraw.IntegrityPassed || !resDraw.IsDraw || resDraw.Outcome != OutcomeDraw || resDraw.WinnerTeam != nil || resDraw.WinnerID != "" {
		t.Fatalf("expected valid gunny draw, got %+v", resDraw)
	}
	for _, st := range resDraw.Standings {
		if st.Outcome != OutcomeDraw {
			t.Fatalf("expected all draw standings to have outcome=draw, got %+v", st)
		}
	}
	assertDigestDeterministic(t, resDraw)

	// 3. Valid Boss Raid Loss (Raid Wiped)
	gBossLoss := buildFinishedGunnyGame(t, gunny.ModeBossRaid)
	gBossLoss.Actors[0].HP = 0
	gBossLoss.Actors[0].Alive = false
	gBossLoss.Actors[0].KOReason = "damage"
	gBossLoss.Phase = gunny.PhaseGameOver
	gBossLoss.WinnerTeam = 2
	gBossLoss.EndReason = "raid_wiped"
	gBossLoss.WinnerID = ""
	gBossLoss.FinalStandings = gunny.ComputeFinalStandings(gBossLoss)
	resBossLoss := VerifyGunny(gBossLoss, 140, fixedNow())
	if !resBossLoss.IntegrityPassed || resBossLoss.Outcome != OutcomeLoss || resBossLoss.WinnerTeam == nil || *resBossLoss.WinnerTeam != 2 {
		t.Fatalf("expected valid gunny boss loss, got %+v", resBossLoss)
	}

	// 4. Tampered: HP exceeds MaxHP, alive actor with 0 HP, abyss KO above AbyssY, fake double_ko claiming team 1
	gBad := buildFinishedGunnyGame(t, gunny.ModeSoloPvP)
	gBad.Actors[0].HP = gBad.Actors[0].MaxHP + 500
	gBad.Actors[1].HP = 0
	gBad.Actors[1].Alive = false
	gBad.Actors[1].KOReason = "abyss"
	gBad.Actors[1].Y = 300 // invalid abyss Y!
	gBad.Phase = gunny.PhaseGameOver
	gBad.WinnerTeam = 1
	gBad.EndReason = "double_ko"
	gBad.FinalStandings = gunny.ComputeFinalStandings(gBad)
	gBad.WinnerID = "p1"
	resBad := VerifyGunny(gBad, 90, fixedNow())
	if resBad.IntegrityPassed || resBad.RankedEligible || len(resBad.Violations) < 3 {
		t.Fatalf("expected tampered gunny state to fail, got passed=%v violations=%v", resBad.IntegrityPassed, resBad.Violations)
	}

	// 5. Valid 4P FFA Win by Team 3 + Timed Raid Expiry + Boss Rush Clear
	gFFA, err := gunny.NewGame(gunny.NewGameConfig{
		GameID: "gunny-ffa-4p", RoomCode: "FFA004", Mode: gunny.ModeOnlinePvP, PvPFormat: gunny.PvPFormatFFA,
		MapID: gunny.MapIcePeak, Seed: 55,
		Players: []gunny.PlayerConfig{
			{ID: "p1", PlayerType: gunny.PlayerTypeUser, DisplayName: "P1", Team: 1, WeaponID: gunny.WeaponLuudan, AvatarID: gunny.AvatarKnight, CurrentELO: 1200},
			{ID: "p2", PlayerType: gunny.PlayerTypeBot, DisplayName: "P2", Team: 2, IsBot: true, WeaponID: gunny.WeaponSamset, AvatarID: gunny.AvatarMage},
			{ID: "p3", PlayerType: gunny.PlayerTypeUser, DisplayName: "P3", Team: 3, WeaponID: gunny.WeaponPhao, AvatarID: gunny.AvatarRanger, CurrentELO: 1200},
			{ID: "p4", PlayerType: gunny.PlayerTypeBot, DisplayName: "P4", Team: 4, IsBot: true, WeaponID: gunny.WeaponRonglua, AvatarID: gunny.AvatarCyber},
		},
	})
	if err != nil {
		t.Fatalf("4P FFA NewGame: %v", err)
	}
	for _, idx := range []int{0, 1, 3} {
		gFFA.Actors[idx].HP = 0
		gFFA.Actors[idx].Alive = false
		gFFA.Actors[idx].KOReason = "damage"
	}
	gFFA.TurnNumber = 14
	gFFA.Phase = gunny.PhaseGameOver
	gFFA.WinnerTeam = 3
	gFFA.EndReason = "team_eliminated"
	gFFA.FinalStandings = gunny.ComputeFinalStandings(gFFA)
	gFFA.WinnerID = gFFA.FinalStandings[0].PlayerID
	resFFA := VerifyGunny(gFFA, 120, fixedNow())
	if !resFFA.IntegrityPassed || resFFA.WinnerTeam == nil || *resFFA.WinnerTeam != 3 || resFFA.RuleMode != "ffa" {
		t.Fatalf("expected valid 4P FFA team 3 win, got %+v", resFFA)
	}

	// 6. Boss Rush Wave 2 wipe must attribute WinnerID to living Wave-2 boss (boss_gulu_king), NOT dead Wave-1 boss!
	gRushWipe, err := gunny.NewGame(gunny.NewGameConfig{
		GameID: "gunny-rush-wipe", RoomCode: "RW0002", Mode: gunny.ModeBossRaid, PvEMode: gunny.PvEModeBossRush,
		BossRushCount: 3, Seed: 77,
		Players: []gunny.PlayerConfig{
			{ID: "p1", PlayerType: gunny.PlayerTypeUser, DisplayName: "P1", Team: 1, WeaponID: gunny.WeaponLuudan, AvatarID: gunny.AvatarKnight, CurrentELO: 1200},
		},
	})
	if err != nil {
		t.Fatalf("BossRush NewGame: %v", err)
	}
	// Kill wave 1 ant_queen -> spawns wave 2 gulu_king
	gRushWipe.Actors[1].HP = 0
	gRushWipe.Actors[1].Alive = false
	if !gunny.HandleBossRushWaveAdvance(gRushWipe) {
		t.Fatal("expected BossRush wave 2 advance")
	}
	// Wipe player on wave 2 -> VerifyGunny must pick boss_gulu_king!
	gRushWipe.Actors[0].HP = 0
	gRushWipe.Actors[0].Alive = false
	gRushWipe.Actors[0].KOReason = "damage"
	gRushWipe.TurnNumber = 12
	gRushWipe.Phase = gunny.PhaseGameOver
	gRushWipe.WinnerTeam = 2
	gRushWipe.EndReason = "raid_wiped"
	gRushWipe.WinnerID = ""
	gRushWipe.FinalStandings = gunny.ComputeFinalStandings(gRushWipe)
	resRushWipe := VerifyGunny(gRushWipe, 90, fixedNow())
	if !resRushWipe.IntegrityPassed || resRushWipe.WinnerID != "boss_gulu_king" {
		t.Fatalf("expected Boss Rush wave 2 wipe winnerId=boss_gulu_king, got %+v", resRushWipe)
	}
}

func buildFinishedUnoGame(t *testing.T, mode uno.Mode) *uno.GameState {
	t.Helper()
	g, err := uno.NewGame(uno.NewGameConfig{
		MatchID:  "match-uno-1",
		RoomCode: "UNO001",
		Rules:    uno.DefaultRulesForMode(mode),
		Seed:     123,
		Players: []uno.PlayerConfig{
			{ID: "p1", PlayerType: uno.PlayerTypeUser, DisplayName: "Uno1", AvatarID: uno.AvatarFox, CurrentELO: 1200},
			{ID: "bot1", PlayerType: uno.PlayerTypeBot, DisplayName: "Bot1", AvatarID: uno.AvatarShiba, IsAI: true, AIDifficulty: uno.AIMedium},
		},
	})
	if err != nil {
		t.Fatalf("NewGame uno: %v", err)
	}
	// Move p1's hand to discard pile cleanly so conservation holds and p1 wins.
	g.DiscardPile = append(g.DiscardPile, g.Players[0].Hand...)
	g.Players[0].Hand = nil
	pts := uno.HandPoints(g.Players[1].Hand)
	g.Players[0].RoundPoints = pts
	g.Players[0].Score = pts
	g.RoundWinnerID = "p1"
	g.MatchWinnerID = "p1"
	g.RoundEndReason = "empty_hand"
	g.TurnNumber = 18
	g.Phase = uno.PhaseMatchOver
	g.FinalStandings = uno.ComputeFinalStandings(g)
	return g
}

func TestVerifyUnoValidAndTampered(t *testing.T) {
	// Classic 108 & No Mercy 168 valid wins
	for _, mode := range []uno.Mode{uno.ModeClassic, uno.ModeNoMercy} {
		g := buildFinishedUnoGame(t, mode)
		res := VerifyUno(g, 85, fixedNow())
		if !res.IntegrityPassed || !res.RankedEligible || res.Outcome != OutcomeWin || res.WinnerID != "p1" {
			t.Fatalf("mode %s expected valid uno result, got %+v", mode, res)
		}
		assertDigestDeterministic(t, res)
	}

	// Tampered: drop a card (breaks 108 conservation), inflate RoundPoints, mismatch MatchWinnerID
	gBad := buildFinishedUnoGame(t, uno.ModeClassic)
	gBad.DrawPile = gBad.DrawPile[1:]
	gBad.Players[0].RoundPoints += 500
	gBad.MatchWinnerID = "bot1"
	resBad := VerifyUno(gBad, 85, fixedNow())
	if resBad.IntegrityPassed || resBad.RankedEligible || len(resBad.Violations) < 3 {
		t.Fatalf("expected tampered uno to fail >=3 checks, got passed=%v violations=%v", resBad.IntegrityPassed, resBad.Violations)
	}
}

func buildFinishedKittensGame(t *testing.T, mode kittens.Mode) *kittens.GameState {
	t.Helper()
	g, err := kittens.NewGame(kittens.NewGameConfig{
		MatchID:  "match-kit-1",
		RoomCode: "KIT001",
		Mode:     mode,
		Seed:     777,
		Players: []kittens.PlayerConfig{
			{ID: "p1", PlayerType: kittens.PlayerTypeUser, DisplayName: "CatHero", AvatarID: kittens.AvatarBomber, CurrentELO: 1200},
			{ID: "bot1", PlayerType: kittens.PlayerTypeBot, DisplayName: "CatBot", AvatarID: kittens.AvatarNinja, IsAI: true, AIDifficulty: kittens.AIMedium},
		},
	})
	if err != nil {
		t.Fatalf("NewGame kittens: %v", err)
	}
	// Eliminate bot1 conserving all cards into DiscardPile.
	g.DiscardPile = append(g.DiscardPile, g.Players[1].Hand...)
	g.Players[1].Hand = nil
	g.Players[1].Alive = false
	g.Players[1].Eliminated = true
	g.Players[1].EliminatedOrder = 1
	g.Players[1].EliminatedBy = "exploding_kitten"
	g.WinnerID = "p1"
	g.TurnNumber = 14
	g.Phase = kittens.PhaseMatchOver
	g.FinalStandings = kittens.ComputeFinalStandings(g)
	return g
}

func TestVerifyKittensValidAndTampered(t *testing.T) {
	for _, mode := range []kittens.Mode{kittens.ModeClassic, kittens.ModeImploding, kittens.ModeChaos} {
		g := buildFinishedKittensGame(t, mode)
		res := VerifyKittens(g, 130, fixedNow())
		if !res.IntegrityPassed || !res.RankedEligible || res.Outcome != OutcomeWin || res.WinnerID != "p1" {
			t.Fatalf("mode %s expected valid kittens result, got %+v", mode, res)
		}
		assertDigestDeterministic(t, res)

		// Also verify 10-player Party Pack (2x deck) end-of-match verification across all 3 modes!
		pls10 := make([]kittens.PlayerConfig, 10)
		pls10[0] = kittens.PlayerConfig{ID: "p1", PlayerType: kittens.PlayerTypeUser, DisplayName: "PartyHero", AvatarID: kittens.AvatarKing, CurrentELO: 1200}
		for i := 1; i < 10; i++ {
			pls10[i] = kittens.PlayerConfig{
				ID: fmt.Sprintf("bot%d", i), PlayerType: kittens.PlayerTypeBot, DisplayName: fmt.Sprintf("Bot%d", i),
				AvatarID: kittens.OrderedAvatarIDs[i%len(kittens.OrderedAvatarIDs)], IsAI: true, AIDifficulty: kittens.AIMedium,
			}
		}
		g10, err := kittens.NewGame(kittens.NewGameConfig{
			MatchID: fmt.Sprintf("match-kit10-%s", mode), RoomCode: "KIT010", Mode: mode, Seed: 1010, Players: pls10,
		})
		if err != nil {
			t.Fatalf("NewGame 10P %s: %v", mode, err)
		}
		for i := 1; i < 10; i++ {
			g10.DiscardPile = append(g10.DiscardPile, g10.Players[i].Hand...)
			g10.Players[i].Hand = nil
			g10.Players[i].Alive = false
			g10.Players[i].Eliminated = true
			g10.Players[i].EliminatedOrder = i
			g10.Players[i].EliminatedBy = "exploding_kitten"
		}
		g10.WinnerID = "p1"
		g10.TurnNumber = 48
		g10.Phase = kittens.PhaseMatchOver
		g10.FinalStandings = kittens.ComputeFinalStandings(g10)
		res10 := VerifyKittens(g10, 260, fixedNow())
		if !res10.IntegrityPassed || !res10.RankedEligible || len(res10.Standings) != 10 {
			t.Fatalf("10P Party Pack %s verification failed: passed=%v violations=%v", mode, res10.IntegrityPassed, res10.Violations)
		}
	}

	// Tampered: duplicate card ID, card count broken, 2 living survivors!
	gBad := buildFinishedKittensGame(t, kittens.ModeClassic)
	gBad.DrawPile = append(gBad.DrawPile, gBad.Players[0].Hand[0]) // duplicate + count+1
	gBad.Players[1].Alive = true
	gBad.Players[1].Eliminated = false
	resBad := VerifyKittens(gBad, 130, fixedNow())
	if resBad.IntegrityPassed || resBad.RankedEligible || len(resBad.Violations) < 3 {
		t.Fatalf("expected tampered kittens to fail >=3 checks, got passed=%v violations=%v", resBad.IntegrityPassed, resBad.Violations)
	}
}

func TestVerifyBomberMatchAndRunValidAndTampered(t *testing.T) {
	// 1. Valid PvP / AI Battle match win
	g, err := bomber.NewGame(bomber.NewGameConfig{
		MatchID: "match-bm-1",
		Mode:    bomber.ModeAIBattle,
		MapID:   bomber.MapPortalLab,
		Seed:    42,
		Players: []bomber.PlayerConfig{
			{ID: "p1", SeatIndex: 0, PlayerType: bomber.PlayerTypeUser, DisplayName: "BomberHero", CharacterID: bomber.CharClassic, CurrentELO: 1200},
			{ID: "bot1", SeatIndex: 1, PlayerType: bomber.PlayerTypeBot, DisplayName: "BomberBot", CharacterID: bomber.CharNinja, IsBot: true, BotDifficulty: bomber.AIMedium},
		},
	})
	if err != nil {
		t.Fatalf("NewGame bomber: %v", err)
	}
	g.Tick = 240
	g.Players[1].Alive = false
	g.Players[1].EliminatedOrder = 1
	g.Players[1].EliminatedBy = "p1"
	g.Players[0].Kills = 1
	g.Players[0].Score = 2600
	g.WinnerID = "p1"
	g.EndReason = "last_survivor"
	g.Phase = bomber.PhaseMatchOver
	g.FinalStandings = bomber.ComputeFinalStandings(g)

	res := VerifyBomberMatch(g, 20, fixedNow())
	if !res.IntegrityPassed || !res.RankedEligible || res.GameSlug != "bomber" || res.Outcome != OutcomeWin || res.WinnerID != "p1" {
		t.Fatalf("expected valid bomber match result, got %+v", res)
	}
	assertDigestDeterministic(t, res)

	// Tampered bomber match: negative score + bot non-zero ELO delta + wrong winner
	gBad := *g
	gBad.FinalStandings = append([]bomber.FinalStanding(nil), g.FinalStandings...)
	gBad.FinalStandings[0].Score = -50
	gBad.FinalStandings[1].EloDelta = 25
	gBad.WinnerID = "bot1"
	resBad := VerifyBomberMatch(&gBad, 20, fixedNow())
	if resBad.IntegrityPassed || resBad.RankedEligible || len(resBad.Violations) < 3 {
		t.Fatalf("expected tampered bomber match to fail >=3 checks, got %+v", resBad)
	}

	// 2. Valid Campaign run
	score, before, after, delta := bomber.ComputeRunScoreAndELO(bomber.RunScoreInput{
		Mode:              bomber.ModeCampaign,
		Stage:             5,
		Victory:           true,
		StageCleared:      5,
		MonstersKilled:    9,
		CratesBroken:      16,
		PowerupsCollected: 4,
		BossKilled:        true,
		EasterEggsFound:   2,
		ComboMax:          3,
		DurationSec:       65,
		CurrentELO:        1200,
		MatchesPlayed:     2,
	})
	runRes := VerifyBomberRun(BomberRunVerifyInput{
		MatchID:           "run-bm-1",
		PlayerID:          "p1",
		DisplayName:       "BomberHero",
		Mode:              bomber.ModeCampaign,
		Stage:             5,
		Victory:           true,
		StageCleared:      5,
		MonstersKilled:    9,
		CratesBroken:      16,
		PowerupsCollected: 4,
		BossKilled:        true,
		EasterEggsFound:   2,
		ComboMax:          3,
		DurationSec:       65,
		RunTokenValid:     true,
		Score:             score,
		EloBefore:         before,
		EloAfter:          after,
		EloDelta:          delta,
		MatchesPlayed:     2,
	}, fixedNow())
	if !runRes.IntegrityPassed || !runRes.RankedEligible || runRes.Outcome != OutcomeWin || runRes.GameSlug != "bomber" {
		t.Fatalf("expected valid bomber run result, got %+v", runRes)
	}
	assertDigestDeterministic(t, runRes)

	// Tampered run: invalid token + impossible counts + boss on non-boss stage 1 + forged score
	badRun := VerifyBomberRun(BomberRunVerifyInput{
		MatchID:        "run-bm-bad",
		PlayerID:       "p1",
		DisplayName:    "Cheater",
		Mode:           bomber.ModeCampaign,
		Stage:          1,
		Victory:        true,
		StageCleared:   1,
		MonstersKilled: 999,
		BossKilled:     true,
		DurationSec:    0,
		RunTokenValid:  false,
		Score:          999999,
		EloBefore:      1200,
		EloAfter:       1300,
		EloDelta:       100,
	}, fixedNow())
	if badRun.IntegrityPassed || badRun.RankedEligible || len(badRun.Violations) < 4 {
		t.Fatalf("expected tampered bomber run to fail >=4 checks, got %+v", badRun)
	}
}

func TestVerifyLudoMatchValidAndTampered(t *testing.T) {
	g, err := ludo.NewGame(ludo.NewGameConfig{
		MatchID: "match-ludo-1", Mode: ludo.ModeClassicVN, BoardTheme: ludo.ThemeRoyalWood, Seed: 77,
		Players: []ludo.PlayerConfig{
			{ID: "p1", SeatIndex: 0, PlayerType: ludo.PlayerTypeUser, DisplayName: "LudoHero", CurrentELO: 1200},
			{ID: "bot1", SeatIndex: 1, PlayerType: ludo.PlayerTypeBot, DisplayName: "LudoBot", IsBot: true, BotDifficulty: ludo.AIMedium},
		},
	})
	if err != nil {
		t.Fatalf("NewGame ludo: %v", err)
	}
	g.TurnNumber = 42
	g.Players[0].Horses[0] = ludo.HorseState{Index: 0, Location: ludo.LocationHome, TrackPos: -1, Steps: 61, HomeRank: 6, Locked: true}
	g.Players[0].Horses[1] = ludo.HorseState{Index: 1, Location: ludo.LocationHome, TrackPos: -1, Steps: 60, HomeRank: 5, Locked: true}
	g.Players[0].Horses[2] = ludo.HorseState{Index: 2, Location: ludo.LocationHome, TrackPos: -1, Steps: 59, HomeRank: 4, Locked: true}
	g.Players[0].Horses[3] = ludo.HorseState{Index: 3, Location: ludo.LocationHome, TrackPos: -1, Steps: 58, HomeRank: 3, Locked: true}
	g.Players[0].HorsesFinished = 4
	g.Players[0].Captures = 3
	g.WinnerID = "p1"
	g.EndReason = "all_horses_crowned"
	g.Phase = ludo.PhaseMatchOver
	g.FinalStandings = ludo.ComputeFinalStandings(g)

	res := VerifyLudoMatch(g, 190, fixedNow())
	if !res.IntegrityPassed || !res.RankedEligible || res.GameSlug != "ludo" || res.Outcome != OutcomeWin || res.WinnerID != "p1" {
		t.Fatalf("expected valid ludo result, got %+v", res)
	}
	assertDigestDeterministic(t, res)

	// Tampered: duplicate homeRank + bot non-zero ELO delta + wrong winner
	gBad := *g
	gBad.FinalStandings = append([]ludo.FinalStanding(nil), g.FinalStandings...)
	gBad.Players = append([]ludo.PlayerState(nil), g.Players...)
	gBad.Players[0].Horses[3].HomeRank = 6 // duplicate homeRank
	gBad.FinalStandings[1].EloDelta = 40
	gBad.WinnerID = "bot1"
	resBad := VerifyLudoMatch(&gBad, 190, fixedNow())
	if resBad.IntegrityPassed || resBad.RankedEligible || len(resBad.Violations) < 3 {
		t.Fatalf("expected tampered ludo match to fail >=3 checks, got %+v", resBad)
	}
}

func TestVerifyBauCuaMatchAndSoloValidAndTampered(t *testing.T) {
	g, err := baucua.NewGame("match-bc-1", baucua.ModeClassicTet, 99, []baucua.PlayerConfig{
		{ID: "p1", SeatIndex: 0, PlayerType: baucua.PlayerTypeUser, DisplayName: "TetHero", CurrentELO: 1200},
		{ID: "bot1", SeatIndex: 1, PlayerType: baucua.PlayerTypeBot, DisplayName: "Chú Tư Lắc Bát", IsBot: true, BotDifficulty: baucua.AIMedium},
	})
	if err != nil {
		t.Fatalf("NewGame baucua: %v", err)
	}
	for r := 1; r <= g.TotalRounds; r++ {
		_ = g.ApplyAction("p1", baucua.ActionPayload{Type: baucua.ActionBet, Face: baucua.FaceBau, Amount: 100})
		_ = g.ApplyAction("p1", baucua.ActionPayload{Type: baucua.ActionShakeReveal})
		if g.Phase == baucua.PhaseReveal {
			_ = g.ApplyAction("p1", baucua.ActionPayload{Type: baucua.ActionNextRound})
		}
	}
	res := VerifyBauCuaMatch(g, 145, fixedNow())
	if !res.IntegrityPassed || !res.RankedEligible || res.GameSlug != "baucua" || res.Turns != 8 {
		t.Fatalf("expected valid baucua result, got %+v", res)
	}
	assertDigestDeterministic(t, res)

	// Tampered online match: bot non-zero ELO delta & negative coins
	gBad := *g
	gBad.Players = append([]baucua.PlayerState(nil), g.Players...)
	gBad.FinalStandings = append([]baucua.FinalStanding(nil), g.FinalStandings...)
	gBad.Players[0].Coins = -50
	for i := range gBad.FinalStandings {
		if gBad.FinalStandings[i].IsBot {
			gBad.FinalStandings[i].EloDelta = 25
		}
	}
	resBad := VerifyBauCuaMatch(&gBad, 145, fixedNow())
	if resBad.IntegrityPassed || resBad.RankedEligible || len(resBad.Violations) < 2 {
		t.Fatalf("expected tampered baucua match to fail >=2 checks, got %+v", resBad)
	}

	// Valid solo verification
	soloOK := VerifyBauCuaSoloMatch(BauCuaSoloVerifyInput{
		MatchID: "solo-bc-1", PlayerID: "p1", DisplayName: "TetHero",
		Mode: baucua.ModeFestivalChaos, PlayerCount: 4, RoundsPlayed: 10, DurationSec: 120,
		Placement: 1, FinalCoins: 4200, RescuesUsed: 0, RoundsWon: 6, TripleHits: 1, JackpotsWon: 1,
		EloBefore: 1200, EloAfter: 1222, EloDelta: 22,
	}, fixedNow())
	if !soloOK.IntegrityPassed || !soloOK.RankedEligible || soloOK.Outcome != OutcomeWin {
		t.Fatalf("expected valid solo baucua result, got %+v", soloOK)
	}

	// Forged solo verification: impossible coins + jackpot in classic_tet + invalid rounds
	soloBad := VerifyBauCuaSoloMatch(BauCuaSoloVerifyInput{
		MatchID: "solo-bc-bad", PlayerID: "p1", DisplayName: "Cheater",
		Mode: baucua.ModeClassicTet, PlayerCount: 4, RoundsPlayed: 3, DurationSec: 0,
		Placement: 1, FinalCoins: 9999999, RoundsWon: 12, TripleHits: 9, JackpotsWon: 2,
		EloBefore: 1200, EloAfter: 1350, EloDelta: 150,
	}, fixedNow())
	if soloBad.IntegrityPassed || soloBad.RankedEligible || len(soloBad.Violations) < 3 {
		t.Fatalf("expected forged solo baucua record to fail >=3 checks, got %+v", soloBad)
	}
}
