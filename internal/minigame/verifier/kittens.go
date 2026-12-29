package verifier

import (
	"fmt"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/kittens"
)

const kittensMaxEloDelta = 100

// VerifyKittens validates all Exploding Kittens Studio-HD end-of-match invariants:
// exact deck conservation (classic/imploding/chaos), unique card IDs, exact single survivor,
// standings consistency, and ELO bounds.
func VerifyKittens(g *kittens.GameState, durationSec int, now time.Time) VerifiedMatchResult {
	checks := make([]VerificationCheck, 0, 7)
	violations := []string{}

	if durationSec < 0 {
		durationSec = 0
	}
	if g == nil {
		addCheck(&checks, &violations, "state_present", false, "game state is nil")
		return finalizeResult(VerifiedMatchResult{
			GameSlug:    "kittens",
			Outcome:     OutcomeLoss,
			DurationSec: durationSec,
			Checks:      checks,
			Violations:  violations,
		}, now)
	}

	// 1. Terminal phase check.
	addCheck(&checks, &violations, "phase_match_over", g.Phase == kittens.PhaseMatchOver,
		fmt.Sprintf("phase=%s", g.Phase))

	// 2. Exact card conservation & unique card IDs across DrawPile + DiscardPile + all Hands.
	expectedDeck := kittens.ExpectedDeckSize(g.Mode, len(g.Players))
	seenCards := make(map[string]bool, expectedDeck)
	duplicateID := ""
	totalCards := 0
	inspectCards := func(cards []kittens.Card) {
		for _, c := range cards {
			totalCards++
			if c.ID == "" || seenCards[c.ID] {
				if duplicateID == "" {
					duplicateID = c.ID
					if duplicateID == "" {
						duplicateID = "<empty>"
					}
				}
			}
			seenCards[c.ID] = true
		}
	}
	inspectCards(g.DrawPile)
	inspectCards(g.DiscardPile)
	if g.PendingBombCard != nil {
		inspectCards([]kittens.Card{*g.PendingBombCard})
	}
	if g.PendingBuryCard != nil {
		inspectCards([]kittens.Card{*g.PendingBuryCard})
	}
	for i := range g.Players {
		inspectCards(g.Players[i].Hand)
	}

	deckConserved := totalCards == expectedDeck && (g.TotalDeckSize == 0 || totalCards == g.TotalDeckSize)
	addCheck(&checks, &violations, "card_conservation", deckConserved,
		fmt.Sprintf("totalCards=%d expected=%d stateTotal=%d", totalCards, expectedDeck, g.TotalDeckSize))
	addCheck(&checks, &violations, "unique_card_ids", duplicateID == "",
		fmt.Sprintf("unique=%d duplicate=%q", len(seenCards), duplicateID))

	// 3. Exact single survivor consistency.
	survivors := 0
	survivorID := ""
	humanCount := 0
	playerByID := make(map[string]*kittens.PlayerState, len(g.Players))
	for i := range g.Players {
		p := &g.Players[i]
		playerByID[p.ID] = p
		if !p.IsAI {
			humanCount++
		}
		if p.Alive && !p.Eliminated {
			survivors++
			survivorID = p.ID
		}
	}
	survivorOK := survivors == 1 && survivorID != "" && survivorID == g.WinnerID
	addCheck(&checks, &violations, "survivor_count", survivorOK,
		fmt.Sprintf("survivors=%d survivorId=%s winnerId=%s", survivors, survivorID, g.WinnerID))

	// 4. Standings & ELO bounds.
	standingsOK := len(g.FinalStandings) == len(g.Players) && len(g.FinalStandings) > 0
	standingsDetail := fmt.Sprintf("standings=%d players=%d", len(g.FinalStandings), len(g.Players))
	eloOK := true
	eloDetail := "all ELO deltas within valid bounds"
	seenPlayers := make(map[string]bool, len(g.FinalStandings))
	verifiedStandings := make([]VerifiedStanding, 0, len(g.FinalStandings))

	for i, s := range g.FinalStandings {
		if s.FinalRank != i+1 || seenPlayers[s.PlayerID] {
			standingsOK = false
			standingsDetail = fmt.Sprintf("invalid rank=%d at idx=%d player=%s", s.FinalRank, i, s.PlayerID)
		}
		seenPlayers[s.PlayerID] = true
		if _, exists := playerByID[s.PlayerID]; !exists {
			standingsOK = false
			standingsDetail = fmt.Sprintf("standing player %s not in game", s.PlayerID)
		}
		if i == 0 {
			if s.PlayerID != g.WinnerID || !s.Survived {
				standingsOK = false
				standingsDetail = fmt.Sprintf("rank 1 player %s mismatch winner=%s survived=%v", s.PlayerID, g.WinnerID, s.Survived)
			}
		} else if s.Survived {
			standingsOK = false
			standingsDetail = fmt.Sprintf("rank %d player %s marked survived", s.FinalRank, s.PlayerID)
		}

		if s.IsAI && s.EloDelta != 0 {
			eloOK = false
			eloDetail = fmt.Sprintf("bot %s has non-zero eloDelta %d", s.PlayerID, s.EloDelta)
		}
		if !s.IsAI {
			if s.EloDelta < -kittensMaxEloDelta || s.EloDelta > kittensMaxEloDelta {
				eloOK = false
				eloDetail = fmt.Sprintf("player %s eloDelta %d out of bounds", s.PlayerID, s.EloDelta)
			}
			expectedAfter := s.EloBefore + s.EloDelta
			if expectedAfter < kittens.MinELO {
				expectedAfter = kittens.MinELO
			}
			if s.EloAfter != expectedAfter {
				eloOK = false
				eloDetail = fmt.Sprintf("player %s eloAfter=%d want %d", s.PlayerID, s.EloAfter, expectedAfter)
			}
		}

		pOutcome := OutcomeLoss
		if s.FinalRank == 1 {
			pOutcome = OutcomeWin
		}
		score := 0
		if s.Survived {
			score = 1000 + s.DefusesUsed*200 + s.NopesPlayed*100 + s.CombosPlayed*150
		} else {
			score = s.DefusesUsed*150 + s.NopesPlayed*75 + s.CombosPlayed*100
		}
		verifiedStandings = append(verifiedStandings, VerifiedStanding{
			PlayerID:    s.PlayerID,
			DisplayName: s.DisplayName,
			Rank:        s.FinalRank,
			Outcome:     pOutcome,
			Score:       score,
			EloDelta:    s.EloDelta,
			IsBot:       s.IsAI,
		})
	}
	addCheck(&checks, &violations, "standings_valid", standingsOK, standingsDetail)
	addCheck(&checks, &violations, "elo_bounds", eloOK, eloDetail)

	rankedEligible := true
	ineligibleReason := ""
	if humanCount == 0 {
		rankedEligible = false
		ineligibleReason = "no_human_players"
	} else if g.TurnNumber <= 0 {
		rankedEligible = false
		ineligibleReason = "zero_turns"
	}

	return finalizeResult(VerifiedMatchResult{
		GameSlug:               "kittens",
		MatchID:                g.MatchID,
		Mode:                   string(g.Mode),
		RuleMode:               string(g.Mode),
		Outcome:                resolveMatchOutcome(false, verifiedStandings),
		WinnerID:               g.WinnerID,
		WinnerTeam:             nil,
		IsDraw:                 false,
		Turns:                  g.TurnNumber,
		DurationSec:            durationSec,
		RankedEligible:         rankedEligible,
		RankedIneligibleReason: ineligibleReason,
		Checks:                 checks,
		Violations:             violations,
		Standings:              verifiedStandings,
	}, now)
}
