package verifier

import (
	"fmt"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/skygarden"
)

// VerifySkyGardenMatch validates all end-of-match invariants for a server-simulated Sky Garden room match.
func VerifySkyGardenMatch(rg *skygarden.RoomGameState, durationSec int, now time.Time) VerifiedMatchResult {
	checks := make([]VerificationCheck, 0, 7)
	violations := []string{}

	if durationSec < 0 {
		durationSec = 0
	}
	if rg == nil {
		addCheck(&checks, &violations, "state_present", false, "room game state is nil")
		return finalizeResult(VerifiedMatchResult{
			GameSlug:    skygarden.GameSlug,
			Outcome:     OutcomeLoss,
			DurationSec: durationSec,
			Checks:      checks,
			Violations:  violations,
		}, now)
	}

	addCheck(&checks, &violations, "phase_finished", rg.Phase == skygarden.RoomPhaseFinished,
		fmt.Sprintf("phase=%s", rg.Phase))

	gardensOK := true
	gardensDetail := "all player gardens satisfy resource, pot, and tier invariants"
	humanCount := 0
	playerByID := make(map[string]*skygarden.RoomPlayerState, len(rg.Players))
	for i := range rg.Players {
		p := &rg.Players[i]
		playerByID[p.ID] = p
		if !p.IsBot {
			humanCount++
		}
		g := p.Garden
		if g == nil || g.Gold < 0 || g.StarDust < 0 || g.Gems < 0 || g.Level < 1 || g.UnlockedTiers < 1 || g.UnlockedTiers > skygarden.NumTiers || len(g.Plots) != skygarden.TotalPlots {
			gardensOK = false
			gardensDetail = fmt.Sprintf("player %s invalid garden state", p.ID)
			break
		}
		for _, pl := range g.Plots {
			if pl.PotLevel < 0 || pl.PotLevel > skygarden.MaxPotLevel || pl.Progress < 0 || pl.Progress > skygarden.ProgressMax {
				gardensOK = false
				gardensDetail = fmt.Sprintf("player %s plot %d invalid level=%d prog=%d", p.ID, pl.PlotIndex, pl.PotLevel, pl.Progress)
				break
			}
		}
	}
	addCheck(&checks, &violations, "garden_invariants", gardensOK, gardensDetail)

	standingsOK := len(rg.FinalStandings) == len(rg.Players) && len(rg.FinalStandings) >= skygarden.MinRoomPlayers
	standingsDetail := fmt.Sprintf("standings=%d players=%d", len(rg.FinalStandings), len(rg.Players))
	eloOK := true
	eloDetail := "all ELO deltas within valid bounds"
	seen := make(map[string]bool, len(rg.FinalStandings))
	verifiedStandings := make([]VerifiedStanding, 0, len(rg.FinalStandings))

	for i, s := range rg.FinalStandings {
		if s.Placement != i+1 || seen[s.PlayerID] {
			standingsOK = false
			standingsDetail = fmt.Sprintf("invalid placement=%d at idx=%d player=%s", s.Placement, i, s.PlayerID)
		}
		seen[s.PlayerID] = true
		if _, exists := playerByID[s.PlayerID]; !exists {
			standingsOK = false
			standingsDetail = fmt.Sprintf("standing player %s missing from room", s.PlayerID)
		}
		if i == 0 && s.PlayerID != rg.WinnerID {
			standingsOK = false
			standingsDetail = fmt.Sprintf("rank 1 player %s mismatch winner %s", s.PlayerID, rg.WinnerID)
		}
		if s.IsBot && s.EloDelta != 0 {
			eloOK = false
			eloDetail = fmt.Sprintf("bot %s has non-zero eloDelta %d", s.PlayerID, s.EloDelta)
		}
		if !s.IsBot {
			if s.EloDelta < -skygarden.MaxEloDelta || s.EloDelta > skygarden.MaxEloDelta {
				eloOK = false
				eloDetail = fmt.Sprintf("player %s eloDelta %d out of bounds", s.PlayerID, s.EloDelta)
			}
			expectedAfter := s.EloBefore + s.EloDelta
			if expectedAfter < skygarden.MinELO {
				expectedAfter = skygarden.MinELO
			}
			if s.EloAfter != expectedAfter {
				eloOK = false
				eloDetail = fmt.Sprintf("player %s eloAfter=%d want %d", s.PlayerID, s.EloAfter, expectedAfter)
			}
		}

		pOutcome := OutcomeLoss
		if s.PlayerID == rg.WinnerID || (rg.Mode == skygarden.ModeCoopBeanstalk && rg.CoopCleared) {
			pOutcome = OutcomeWin
		}
		verifiedStandings = append(verifiedStandings, VerifiedStanding{
			PlayerID:    s.PlayerID,
			DisplayName: s.DisplayName,
			Rank:        s.Placement,
			Outcome:     pOutcome,
			Score:       s.ProsperityScore,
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
		GameSlug:               skygarden.GameSlug,
		MatchID:                rg.MatchID,
		Mode:                   string(rg.Mode),
		RuleMode:               string(rg.Mode),
		Outcome:                resolveMatchOutcome(false, verifiedStandings),
		WinnerID:               rg.WinnerID,
		WinnerTeam:             nil,
		IsDraw:                 false,
		Turns:                  len(rg.Events),
		DurationSec:            durationSec,
		RankedEligible:         rankedEligible,
		RankedIneligibleReason: ineligibleReason,
		Checks:                 checks,
		Violations:             violations,
		Standings:              verifiedStandings,
	}, now)
}

// SkyGardenSoloVerifyInput carries solo or persistent session metrics for plausibility verification.
type SkyGardenSoloVerifyInput struct {
	MatchID          string
	PlayerID         string
	DisplayName      string
	Mode             skygarden.Mode
	DurationSec      int
	ProsperityScore  int
	Gold             int
	Level            int
	TotalHarvests    int
	RareHarvests     int
	HybridsBred      int
	ProductsCrafted  int
	AirshipsLaunched int
	PeakPotLevel     int
	Won              bool
	EloBefore        int
	EloAfter         int
	EloDelta         int
}

// VerifySkyGardenSolo validates plausibility bounds for a solo or persistent Sky Garden submission.
func VerifySkyGardenSolo(in SkyGardenSoloVerifyInput, now time.Time) VerifiedMatchResult {
	checks := make([]VerificationCheck, 0, 6)
	violations := []string{}

	addCheck(&checks, &violations, "mode_valid", skygarden.IsValidMode(in.Mode),
		fmt.Sprintf("mode=%s", in.Mode))

	metricsOK := in.ProsperityScore >= 0 && in.ProsperityScore <= 8_000_000 &&
		in.Gold >= 0 && in.Gold <= 80_000_000 &&
		in.Level >= 1 && in.Level <= 300 &&
		in.TotalHarvests >= 0 && in.TotalHarvests <= 250_000 &&
		in.RareHarvests >= 0 && in.RareHarvests <= in.TotalHarvests &&
		in.HybridsBred >= 0 && in.HybridsBred <= 100_000 &&
		in.ProductsCrafted >= 0 && in.ProductsCrafted <= 250_000 &&
		in.AirshipsLaunched >= 0 && in.AirshipsLaunched <= 100_000 &&
		in.PeakPotLevel >= 0 && in.PeakPotLevel <= skygarden.MaxPotLevel
	addCheck(&checks, &violations, "metrics_plausible", metricsOK,
		fmt.Sprintf("score=%d gold=%d lvl=%d harvests=%d rare=%d pot=%d",
			in.ProsperityScore, in.Gold, in.Level, in.TotalHarvests, in.RareHarvests, in.PeakPotLevel))

	durOK := in.DurationSec >= 0 && in.DurationSec <= 86400
	addCheck(&checks, &violations, "duration_plausible", durOK, fmt.Sprintf("durationSec=%d", in.DurationSec))

	eloOK := in.EloDelta >= -skygarden.MaxEloDelta && in.EloDelta <= skygarden.MaxEloDelta && in.EloAfter >= skygarden.MinELO
	addCheck(&checks, &violations, "elo_bounds", eloOK, fmt.Sprintf("elo=%d->%d (%+d)", in.EloBefore, in.EloAfter, in.EloDelta))

	outcome := OutcomeLoss
	winnerID := ""
	placement := 2
	if in.Won {
		outcome = OutcomeWin
		winnerID = in.PlayerID
		placement = 1
	}

	rankedEligible := true
	ineligibleReason := ""
	if in.DurationSec < 3 && in.Mode != skygarden.ModeZenGarden {
		rankedEligible = false
		ineligibleReason = "duration_too_short"
	}

	standings := []VerifiedStanding{{
		PlayerID:    in.PlayerID,
		DisplayName: in.DisplayName,
		Rank:        placement,
		Outcome:     outcome,
		Score:       in.ProsperityScore,
		EloDelta:    in.EloDelta,
		IsBot:       false,
	}}

	return finalizeResult(VerifiedMatchResult{
		GameSlug:               skygarden.GameSlug,
		MatchID:                in.MatchID,
		Mode:                   string(in.Mode),
		RuleMode:               string(in.Mode),
		Outcome:                outcome,
		WinnerID:               winnerID,
		WinnerTeam:             nil,
		IsDraw:                 false,
		Turns:                  in.TotalHarvests,
		DurationSec:            in.DurationSec,
		RankedEligible:         rankedEligible,
		RankedIneligibleReason: ineligibleReason,
		Checks:                 checks,
		Violations:             violations,
		Standings:              standings,
	}, now)
}
