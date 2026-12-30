package verifier

import (
	"testing"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/skygarden"
)

func TestVerifySkyGardenMatchAndSoloValidAndTampered(t *testing.T) {
	nowSec := int64(1_760_000_000)
	rg, err := skygarden.NewRoomGame("match-sg-1", skygarden.ModeHarvestFestival, []skygarden.RoomPlayerConfig{
		{ID: "u1", SeatIndex: 0, PlayerType: skygarden.PlayerTypeUser, DisplayName: "Mây Xanh", CurrentELO: 1200},
		{ID: "bot1", SeatIndex: 1, PlayerType: skygarden.PlayerTypeBot, DisplayName: "Bot Mây", IsBot: true, BotDifficulty: skygarden.AIMedium, CurrentELO: 1200},
	}, 180, nowSec)
	if err != nil {
		t.Fatalf("NewRoomGame: %v", err)
	}
	rg.Tick(nowSec + 185)

	res := VerifySkyGardenMatch(rg, 180, fixedNow())
	if !res.IntegrityPassed || !res.RankedEligible || res.GameSlug != "skygarden" {
		t.Fatalf("expected valid SkyGarden match result, got %+v", res)
	}
	assertDigestDeterministic(t, res)

	// Tampered room: negative gold + out-of-bounds ELO delta
	rg.Players[0].Garden.Gold = -50
	rg.FinalStandings[0].EloDelta = 999
	badRes := VerifySkyGardenMatch(rg, 180, fixedNow())
	if badRes.IntegrityPassed || len(badRes.Violations) < 2 {
		t.Fatalf("expected tampered SkyGarden match to fail, got %+v", badRes)
	}

	// Valid Solo submission
	soloOK := VerifySkyGardenSolo(SkyGardenSoloVerifyInput{
		MatchID:         "solo-sg-1",
		PlayerID:        "u1",
		DisplayName:     "Mây Xanh",
		Mode:            skygarden.ModeZenGarden,
		DurationSec:     120,
		ProsperityScore: 1850,
		Gold:            1400,
		Level:           3,
		TotalHarvests:   18,
		RareHarvests:    2,
		PeakPotLevel:    3,
		Won:             true,
		EloBefore:       1200,
		EloAfter:        1212,
		EloDelta:        12,
	}, fixedNow())
	if !soloOK.IntegrityPassed || soloOK.Outcome != OutcomeWin {
		t.Fatalf("expected valid SkyGarden solo result, got %+v", soloOK)
	}
	assertDigestDeterministic(t, soloOK)

	// Tampered Solo submission (impossible rare > total & potLevel > 10)
	soloBad := VerifySkyGardenSolo(SkyGardenSoloVerifyInput{
		MatchID:         "solo-sg-bad",
		PlayerID:        "u1",
		DisplayName:     "Hacker",
		Mode:            skygarden.ModeHarvestFestival,
		DurationSec:     10,
		ProsperityScore: 9999999,
		TotalHarvests:   5,
		RareHarvests:    9,
		PeakPotLevel:    15,
		EloBefore:       1200,
		EloAfter:        1200,
		EloDelta:        0,
	}, fixedNow())
	if soloBad.IntegrityPassed {
		t.Fatalf("expected tampered SkyGarden solo to fail, got %+v", soloBad)
	}
}
