package verifier

import (
	"fmt"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/ludo"
)

// VerifyLudoMatch validates all Vietnamese Co Ca Ngua HD (ludo) end-of-match invariants:
// terminal phase, horse geometry & crown rank integrity, standings, scores, and ELO bounds.
func VerifyLudoMatch(g *ludo.GameState, durationSec int, now time.Time) VerifiedMatchResult {
	checks := make([]VerificationCheck, 0, 7)
	violations := []string{}

	if durationSec < 0 {
		durationSec = 0
	}
	if g == nil {
		addCheck(&checks, &violations, "state_present", false, "game state is nil")
		return finalizeResult(VerifiedMatchResult{
			GameSlug:    "ludo",
			Outcome:     OutcomeLoss,
			DurationSec: durationSec,
			Checks:      checks,
			Violations:  violations,
		}, now)
	}

	// 1. Terminal phase check.
	addCheck(&checks, &violations, "phase_match_over", g.Phase == ludo.PhaseMatchOver,
		fmt.Sprintf("phase=%s", g.Phase))

	// 2. Horse invariants & crown descending ranks (6 -> 5 -> 4 -> 3).
	horsesOK := true
	horsesDetail := "all horse coordinates and crown ranks valid"
	humanCount := 0
	playerByID := make(map[string]*ludo.PlayerState, len(g.Players))
	for i := range g.Players {
		p := &g.Players[i]
		playerByID[p.ID] = p
		if !p.IsBot {
			humanCount++
		}
		ownTrack := make(map[int]bool, ludo.HorsesCount)
		ownHome := make(map[int]bool, ludo.HorsesCount)
		lockedCount := 0
		for _, h := range p.Horses {
			switch h.Location {
			case ludo.LocationStable:
				if h.Locked || h.TrackPos != -1 || h.HomeRank != 0 {
					horsesOK = false
					horsesDetail = fmt.Sprintf("player %s horse %d invalid stable state", p.ID, h.Index)
				}
			case ludo.LocationTrack:
				if h.Locked || h.TrackPos < 0 || h.TrackPos >= ludo.TrackLength || ownTrack[h.TrackPos] {
					horsesOK = false
					horsesDetail = fmt.Sprintf("player %s horse %d invalid/duplicate track %d", p.ID, h.Index, h.TrackPos)
				}
				ownTrack[h.TrackPos] = true
			case ludo.LocationHome:
				if h.HomeRank < 1 || h.HomeRank > ludo.HomeSteps || ownHome[h.HomeRank] {
					horsesOK = false
					horsesDetail = fmt.Sprintf("player %s horse %d invalid/duplicate homeRank %d", p.ID, h.Index, h.HomeRank)
				}
				ownHome[h.HomeRank] = true
				if h.Locked {
					if h.HomeRank < 3 || h.HomeRank > 6 {
						horsesOK = false
						horsesDetail = fmt.Sprintf("player %s horse %d locked at invalid rank %d", p.ID, h.Index, h.HomeRank)
					}
					lockedCount++
				}
			default:
				horsesOK = false
				horsesDetail = fmt.Sprintf("player %s horse %d unknown location %q", p.ID, h.Index, h.Location)
			}
		}
		if lockedCount != p.HorsesFinished {
			horsesOK = false
			horsesDetail = fmt.Sprintf("player %s locked=%d != horsesFinished=%d", p.ID, lockedCount, p.HorsesFinished)
		}
		for reqRank := ludo.HomeSteps; reqRank > ludo.HomeSteps-lockedCount; reqRank-- {
			foundLocked := false
			for _, h := range p.Horses {
				if h.Location == ludo.LocationHome && h.Locked && h.HomeRank == reqRank {
					foundLocked = true
					break
				}
			}
			if !foundLocked {
				horsesOK = false
				horsesDetail = fmt.Sprintf("player %s missing descending crown rank %d", p.ID, reqRank)
			}
		}
	}
	addCheck(&checks, &violations, "horse_invariants", horsesOK, horsesDetail)

	// 3. Winner validity.
	winner, hasWinner := playerByID[g.WinnerID]
	winnerOK := hasWinner && g.WinnerID != ""
	if winnerOK && g.EndReason == "all_horses_crowned" {
		winnerOK = winner.HorsesFinished == ludo.HorsesCount
	}
	addCheck(&checks, &violations, "winner_valid", winnerOK,
		fmt.Sprintf("winnerId=%s reason=%s", g.WinnerID, g.EndReason))

	// 4. Standings, scores, and ELO bounds.
	standingsOK := len(g.FinalStandings) == len(g.Players) && len(g.FinalStandings) >= ludo.MinPlayers
	standingsDetail := fmt.Sprintf("standings=%d players=%d", len(g.FinalStandings), len(g.Players))
	eloOK := true
	eloDetail := "all ELO deltas within valid bounds"
	scoresOK := true
	scoresDetail := "all player scores non-negative"
	seen := make(map[string]bool, len(g.FinalStandings))
	verifiedStandings := make([]VerifiedStanding, 0, len(g.FinalStandings))

	for i, s := range g.FinalStandings {
		if s.Placement != i+1 || seen[s.PlayerID] {
			standingsOK = false
			standingsDetail = fmt.Sprintf("invalid placement=%d at idx=%d player=%s", s.Placement, i, s.PlayerID)
		}
		seen[s.PlayerID] = true
		if _, exists := playerByID[s.PlayerID]; !exists {
			standingsOK = false
			standingsDetail = fmt.Sprintf("standing player %s missing from game", s.PlayerID)
		}
		if i == 0 && s.PlayerID != g.WinnerID {
			standingsOK = false
			standingsDetail = fmt.Sprintf("rank 1 player %s mismatch winner %s", s.PlayerID, g.WinnerID)
		}
		if s.Score < 0 {
			scoresOK = false
			scoresDetail = fmt.Sprintf("player %s negative score %d", s.PlayerID, s.Score)
		}
		if s.IsBot && s.EloDelta != 0 {
			eloOK = false
			eloDetail = fmt.Sprintf("bot %s has non-zero eloDelta %d", s.PlayerID, s.EloDelta)
		}
		if !s.IsBot {
			if s.EloDelta < -ludo.MaxEloDelta || s.EloDelta > ludo.MaxEloDelta {
				eloOK = false
				eloDetail = fmt.Sprintf("player %s eloDelta %d out of bounds", s.PlayerID, s.EloDelta)
			}
			expectedAfter := s.EloBefore + s.EloDelta
			if expectedAfter < ludo.MinELO {
				expectedAfter = ludo.MinELO
			}
			if s.EloAfter != expectedAfter {
				eloOK = false
				eloDetail = fmt.Sprintf("player %s eloAfter=%d want %d", s.PlayerID, s.EloAfter, expectedAfter)
			}
		}

		pOutcome := OutcomeLoss
		if s.PlayerID == g.WinnerID {
			pOutcome = OutcomeWin
		}
		verifiedStandings = append(verifiedStandings, VerifiedStanding{
			PlayerID:    s.PlayerID,
			DisplayName: s.DisplayName,
			Rank:        s.Placement,
			Outcome:     pOutcome,
			Score:       s.Score,
			EloDelta:    s.EloDelta,
			IsBot:       s.IsBot,
		})
	}

	addCheck(&checks, &violations, "standings_valid", standingsOK, standingsDetail)
	addCheck(&checks, &violations, "scores_non_negative", scoresOK, scoresDetail)
	addCheck(&checks, &violations, "elo_bounds", eloOK, eloDetail)

	rankedEligible := true
	ineligibleReason := ""
	if humanCount == 0 {
		rankedEligible = false
		ineligibleReason = "no_human_players"
	}

	return finalizeResult(VerifiedMatchResult{
		GameSlug:               "ludo",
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
