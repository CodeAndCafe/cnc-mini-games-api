package verifier

import (
	"fmt"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/baucua"
)

// VerifyBauCuaMatch validates all end-of-match invariants for a server-simulated Bau Cua 3D match:
// terminal phase, round count, non-negative coins, standings tie-break order, and ELO bounds.
func VerifyBauCuaMatch(g *baucua.GameState, durationSec int, now time.Time) VerifiedMatchResult {
	checks := make([]VerificationCheck, 0, 7)
	violations := []string{}

	if durationSec < 0 {
		durationSec = 0
	}
	if g == nil {
		addCheck(&checks, &violations, "state_present", false, "game state is nil")
		return finalizeResult(VerifiedMatchResult{
			GameSlug:    "baucua",
			Outcome:     OutcomeLoss,
			DurationSec: durationSec,
			Checks:      checks,
			Violations:  violations,
		}, now)
	}

	addCheck(&checks, &violations, "phase_match_over", g.Phase == baucua.PhaseMatchOver,
		fmt.Sprintf("phase=%s", g.Phase))
	addCheck(&checks, &violations, "rounds_completed", g.Round == g.TotalRounds && g.TotalRounds == g.Spec.TotalRounds,
		fmt.Sprintf("round=%d total=%d spec=%d", g.Round, g.TotalRounds, g.Spec.TotalRounds))

	coinsOK := true
	coinsDetail := "all player coin balances and rescue counts valid"
	humanCount := 0
	playerByID := make(map[string]*baucua.PlayerState, len(g.Players))
	for i := range g.Players {
		p := &g.Players[i]
		playerByID[p.ID] = p
		if !p.IsBot {
			humanCount++
		}
		if p.Coins < 0 || p.RescuesUsed < 0 || p.RescuesUsed > g.TotalRounds {
			coinsOK = false
			coinsDetail = fmt.Sprintf("player %s invalid coins=%d rescues=%d", p.ID, p.Coins, p.RescuesUsed)
		}
	}
	addCheck(&checks, &violations, "coins_invariants", coinsOK, coinsDetail)

	standingsOK := len(g.FinalStandings) == len(g.Players) && len(g.FinalStandings) >= baucua.MinPlayers
	standingsDetail := fmt.Sprintf("standings=%d players=%d", len(g.FinalStandings), len(g.Players))
	eloOK := true
	eloDetail := "all ELO deltas within valid bounds"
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
		if s.IsBot && s.EloDelta != 0 {
			eloOK = false
			eloDetail = fmt.Sprintf("bot %s has non-zero eloDelta %d", s.PlayerID, s.EloDelta)
		}
		if !s.IsBot {
			if s.EloDelta < -baucua.MaxEloDelta || s.EloDelta > baucua.MaxEloDelta {
				eloOK = false
				eloDetail = fmt.Sprintf("player %s eloDelta %d out of bounds", s.PlayerID, s.EloDelta)
			}
			expectedAfter := s.EloBefore + s.EloDelta
			if expectedAfter < baucua.MinELO {
				expectedAfter = baucua.MinELO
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
			Score:       s.FinalCoins,
			EloDelta:    s.EloDelta,
			IsBot:       s.IsBot,
		})
	}

	addCheck(&checks, &violations, "standings_valid", standingsOK, standingsDetail)
	addCheck(&checks, &violations, "elo_bounds", eloOK, eloDetail)

	rankedEligible := true
	ineligibleReason := ""
	if humanCount == 0 {
		rankedEligible = false
		ineligibleReason = "no_human_players"
	}

	return finalizeResult(VerifiedMatchResult{
		GameSlug:               "baucua",
		MatchID:                g.MatchID,
		Mode:                   string(g.Mode),
		RuleMode:               string(g.Mode),
		Outcome:                resolveMatchOutcome(false, verifiedStandings),
		WinnerID:               g.WinnerID,
		WinnerTeam:             nil,
		IsDraw:                 false,
		Turns:                  g.Round,
		DurationSec:            durationSec,
		RankedEligible:         rankedEligible,
		RankedIneligibleReason: ineligibleReason,
		Checks:                 checks,
		Violations:             violations,
		Standings:              verifiedStandings,
	}, now)
}

// BauCuaSoloVerifyInput carries client-submitted solo match metrics for plausibility verification.
type BauCuaSoloVerifyInput struct {
	MatchID      string
	PlayerID     string
	DisplayName  string
	Mode         baucua.Mode
	PlayerCount  int
	RoundsPlayed int
	DurationSec  int
	Placement    int
	FinalCoins   int
	RescuesUsed  int
	RoundsWon    int
	TripleHits   int
	JackpotsWon  int
	DealerWins   int
	EloBefore    int
	EloAfter     int
	EloDelta     int
}

// VerifyBauCuaSoloMatch validates plausibility bounds for a solo-vs-AI Bau Cua record submission.
func VerifyBauCuaSoloMatch(in BauCuaSoloVerifyInput, now time.Time) VerifiedMatchResult {
	checks := make([]VerificationCheck, 0, 7)
	violations := []string{}
	spec := baucua.SpecForMode(in.Mode)

	addCheck(&checks, &violations, "mode_valid", baucua.IsValidMode(in.Mode),
		fmt.Sprintf("mode=%s", in.Mode))
	addCheck(&checks, &violations, "player_count_valid", in.PlayerCount >= baucua.MinPlayers && in.PlayerCount <= baucua.MaxPlayers,
		fmt.Sprintf("players=%d", in.PlayerCount))
	addCheck(&checks, &violations, "rounds_completed", in.RoundsPlayed == spec.TotalRounds,
		fmt.Sprintf("rounds=%d want=%d", in.RoundsPlayed, spec.TotalRounds))
	addCheck(&checks, &violations, "placement_valid", in.Placement >= 1 && in.Placement <= in.PlayerCount,
		fmt.Sprintf("placement=%d/%d", in.Placement, in.PlayerCount))

	// Upper bound on coins prevents forged billion-coin submissions while generously accommodating max Tam Bao + Jackpot + Super Finale streaks.
	maxPlausibleCoins := spec.StartingCoins + spec.MaxBetPerRound*spec.TotalRounds*20 + 20000
	metricsOK := in.FinalCoins >= 0 && in.FinalCoins <= maxPlausibleCoins &&
		in.RescuesUsed >= 0 && in.RescuesUsed <= spec.TotalRounds &&
		in.RoundsWon >= 0 && in.RoundsWon <= spec.TotalRounds &&
		in.TripleHits >= 0 && in.TripleHits <= spec.TotalRounds &&
		in.JackpotsWon >= 0 && in.JackpotsWon <= spec.TotalRounds &&
		in.DealerWins >= 0 && in.DealerWins <= spec.TotalRounds &&
		(spec.Jackpot || in.JackpotsWon == 0) &&
		(spec.RotatingDealer || in.DealerWins == 0)
	addCheck(&checks, &violations, "metrics_plausible", metricsOK,
		fmt.Sprintf("coins=%d max=%d won=%d triples=%d jackpots=%d dealerWins=%d",
			in.FinalCoins, maxPlausibleCoins, in.RoundsWon, in.TripleHits, in.JackpotsWon, in.DealerWins))

	durOK := in.DurationSec >= 0 && in.DurationSec <= 7200
	addCheck(&checks, &violations, "duration_plausible", durOK,
		fmt.Sprintf("durationSec=%d", in.DurationSec))

	eloOK := in.EloDelta >= -baucua.MaxEloDelta && in.EloDelta <= baucua.MaxEloDelta && in.EloAfter >= baucua.MinELO
	addCheck(&checks, &violations, "elo_bounds", eloOK,
		fmt.Sprintf("elo=%d->%d (%+d)", in.EloBefore, in.EloAfter, in.EloDelta))

	outcome := OutcomeLoss
	winnerID := ""
	if in.Placement == 1 {
		outcome = OutcomeWin
		winnerID = in.PlayerID
	}

	rankedEligible := true
	ineligibleReason := ""
	if in.DurationSec < 3 {
		rankedEligible = false
		ineligibleReason = "duration_too_short"
	}

	standings := []VerifiedStanding{{
		PlayerID:    in.PlayerID,
		DisplayName: in.DisplayName,
		Rank:        in.Placement,
		Outcome:     outcome,
		Score:       in.FinalCoins,
		EloDelta:    in.EloDelta,
		IsBot:       false,
	}}

	return finalizeResult(VerifiedMatchResult{
		GameSlug:               "baucua",
		MatchID:                in.MatchID,
		Mode:                   string(in.Mode),
		RuleMode:               string(in.Mode),
		Outcome:                outcome,
		WinnerID:               winnerID,
		WinnerTeam:             nil,
		IsDraw:                 false,
		Turns:                  in.RoundsPlayed,
		DurationSec:            in.DurationSec,
		RankedEligible:         rankedEligible,
		RankedIneligibleReason: ineligibleReason,
		Checks:                 checks,
		Violations:             violations,
		Standings:              standings,
	}, now)
}
