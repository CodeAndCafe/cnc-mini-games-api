package verifier

import (
	"fmt"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/uno"
)

const unoMaxEloDelta = 100

// VerifyUno validates all UNO Studio-HD end-of-match invariants:
// exact card conservation (108 classic/party, 168 no_mercy), unique card IDs,
// valid winner hand count, exact round points calculation, rank-1 match winner, and ELO bounds.
func VerifyUno(g *uno.GameState, durationSec int, now time.Time) VerifiedMatchResult {
	checks := make([]VerificationCheck, 0, 8)
	violations := []string{}

	if durationSec < 0 {
		durationSec = 0
	}
	if g == nil {
		addCheck(&checks, &violations, "state_present", false, "game state is nil")
		return finalizeResult(VerifiedMatchResult{
			GameSlug:    "uno",
			Outcome:     OutcomeLoss,
			DurationSec: durationSec,
			Checks:      checks,
			Violations:  violations,
		}, now)
	}

	// 1. Terminal phase check.
	addCheck(&checks, &violations, "phase_match_over", g.Phase == uno.PhaseMatchOver,
		fmt.Sprintf("phase=%s", g.Phase))

	// 2. Exact card conservation (108 classic/party, 168 no_mercy) & unique card IDs.
	expectedDeck := uno.DeckSize(g.Rules.Mode)
	seenCards := make(map[string]bool, expectedDeck)
	duplicateID := ""
	totalCards := 0
	inspectCards := func(cards []uno.Card) {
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
	for i := range g.Players {
		inspectCards(g.Players[i].Hand)
	}

	addCheck(&checks, &violations, "card_conservation", totalCards == expectedDeck,
		fmt.Sprintf("totalCards=%d expected=%d mode=%s", totalCards, expectedDeck, g.Rules.Mode))
	addCheck(&checks, &violations, "unique_card_ids", duplicateID == "",
		fmt.Sprintf("unique=%d duplicate=%q", len(seenCards), duplicateID))

	// 3. Valid round winner hand count & exact roundPointsAwarded verification.
	playerByID := make(map[string]*uno.PlayerState, len(g.Players))
	humanCount := 0
	activeCount := 0
	for i := range g.Players {
		p := &g.Players[i]
		playerByID[p.ID] = p
		if !p.IsAI {
			humanCount++
		}
		if !p.Eliminated {
			activeCount++
		}
	}

	roundWinnerID := g.RoundWinnerID
	if roundWinnerID == "" {
		roundWinnerID = g.MatchWinnerID
	}
	rw, hasRW := playerByID[roundWinnerID]
	winnerHandOK := false
	winnerHandDetail := "missing round winner"
	roundPtsOK := false
	roundPtsDetail := "missing round winner"
	if hasRW {
		switch g.RoundEndReason {
		case "mercy_last_standing":
			winnerHandOK = !rw.Eliminated && activeCount == 1
			winnerHandDetail = fmt.Sprintf("reason=mercy_last_standing eliminated=%v activeCount=%d", rw.Eliminated, activeCount)
		case "stalemate":
			winnerHandOK = !rw.Eliminated
			winnerHandDetail = fmt.Sprintf("reason=stalemate handLen=%d", len(rw.Hand))
		default:
			winnerHandOK = len(rw.Hand) == 0
			winnerHandDetail = fmt.Sprintf("reason=%s winnerHandLen=%d", g.RoundEndReason, len(rw.Hand))
		}

		expectedPts := 0
		for i := range g.Players {
			if g.Players[i].ID == rw.ID {
				continue
			}
			expectedPts += uno.HandPoints(g.Players[i].Hand)
		}
		if g.RoundEndReason == "mercy_last_standing" {
			expectedPts += uno.LastStandingBonus
		}
		roundPtsOK = rw.RoundPoints == expectedPts && rw.Score >= rw.RoundPoints
		roundPtsDetail = fmt.Sprintf("roundPointsAwarded=%d expected=%d totalScore=%d", rw.RoundPoints, expectedPts, rw.Score)
	}
	addCheck(&checks, &violations, "valid_winner_hand_count", winnerHandOK, winnerHandDetail)
	addCheck(&checks, &violations, "round_points_accuracy", roundPtsOK, roundPtsDetail)

	// 4. Standings, matchWinnerId == rank #1, and ELO bounds.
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
		if s.IsAI && s.EloDelta != 0 {
			eloOK = false
			eloDetail = fmt.Sprintf("bot %s has non-zero eloDelta %d", s.PlayerID, s.EloDelta)
		}
		if !s.IsAI {
			if s.EloDelta < -unoMaxEloDelta || s.EloDelta > unoMaxEloDelta {
				eloOK = false
				eloDetail = fmt.Sprintf("player %s eloDelta %d out of bounds", s.PlayerID, s.EloDelta)
			}
			expectedAfter := s.EloBefore + s.EloDelta
			if expectedAfter < uno.MinELO {
				expectedAfter = uno.MinELO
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
		verifiedStandings = append(verifiedStandings, VerifiedStanding{
			PlayerID:    s.PlayerID,
			DisplayName: s.DisplayName,
			Rank:        s.FinalRank,
			Outcome:     pOutcome,
			Score:       s.FinalScore,
			EloDelta:    s.EloDelta,
			IsBot:       s.IsAI,
		})
	}
	addCheck(&checks, &violations, "standings_valid", standingsOK, standingsDetail)

	winnerOK := len(g.FinalStandings) > 0 && g.MatchWinnerID != "" && g.MatchWinnerID == g.FinalStandings[0].PlayerID
	addCheck(&checks, &violations, "match_winner_matches_rank1", winnerOK,
		fmt.Sprintf("matchWinnerId=%s rank1=%s", g.MatchWinnerID, firstStandingID(verifiedStandings)))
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
		GameSlug:               "uno",
		MatchID:                g.MatchID,
		Mode:                   string(g.Rules.Mode),
		RuleMode:               string(g.Rules.Mode),
		Outcome:                resolveMatchOutcome(false, verifiedStandings),
		WinnerID:               g.MatchWinnerID,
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
