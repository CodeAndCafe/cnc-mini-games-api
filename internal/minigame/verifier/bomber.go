package verifier

import (
	"fmt"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/bomber"
)

// BomberRunVerifyInput holds server-side metrics for verifying a solo Campaign/Survival run.
type BomberRunVerifyInput struct {
	MatchID           string
	PlayerID          string
	DisplayName       string
	Mode              bomber.GameMode
	Stage             int
	Victory           bool
	StageCleared      int
	MonstersKilled    int
	CratesBroken      int
	PowerupsCollected int
	BossKilled        bool
	EasterEggsFound   int
	ComboMax          int
	DurationSec       int
	RunTokenValid     bool
	Score             int
	EloBefore         int
	EloAfter          int
	EloDelta          int
	MatchesPlayed     int
}

// VerifyBomberMatch validates all Dat Boom Dai Chien HD PvP / AI Battle end-of-match invariants.
func VerifyBomberMatch(g *bomber.GameState, durationSec int, now time.Time) VerifiedMatchResult {
	checks := make([]VerificationCheck, 0, 7)
	violations := []string{}

	if durationSec < 0 {
		durationSec = 0
	}
	if g == nil {
		addCheck(&checks, &violations, "state_present", false, "game state is nil")
		return finalizeResult(VerifiedMatchResult{
			GameSlug:    "bomber",
			Outcome:     OutcomeLoss,
			DurationSec: durationSec,
			Checks:      checks,
			Violations:  violations,
		}, now)
	}

	// 1. Terminal phase check.
	addCheck(&checks, &violations, "phase_match_over", g.Phase == bomber.PhaseMatchOver,
		fmt.Sprintf("phase=%s", g.Phase))

	// 2. Survivor & draw consistency.
	survivors := 0
	survivorID := ""
	humanCount := 0
	playerByID := make(map[string]*bomber.PlayerState, len(g.Players))
	for i := range g.Players {
		p := &g.Players[i]
		playerByID[p.ID] = p
		if !p.IsBot {
			humanCount++
		}
		if p.Alive {
			survivors++
			survivorID = p.ID
		}
	}
	survivorOK := false
	if g.IsDraw {
		survivorOK = g.WinnerID == "" && (survivors == 0 || g.EndReason == "time_limit")
	} else {
		survivorOK = g.WinnerID != "" && ((survivors == 1 && survivorID == g.WinnerID) || (g.EndReason == "time_limit" && survivors >= 1))
	}
	addCheck(&checks, &violations, "survivor_consistency", survivorOK,
		fmt.Sprintf("survivors=%d isDraw=%v winnerId=%s reason=%s", survivors, g.IsDraw, g.WinnerID, g.EndReason))

	// 3. Standings, scores, and ELO bounds.
	standingsOK := len(g.FinalStandings) == len(g.Players) && len(g.FinalStandings) >= bomber.MinPlayers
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
		if s.Score < 0 {
			scoresOK = false
			scoresDetail = fmt.Sprintf("player %s negative score %d", s.PlayerID, s.Score)
		}
		if s.IsBot && s.EloDelta != 0 {
			eloOK = false
			eloDetail = fmt.Sprintf("bot %s has non-zero eloDelta %d", s.PlayerID, s.EloDelta)
		}
		if !s.IsBot {
			if s.EloDelta < -bomber.MaxEloDelta || s.EloDelta > bomber.MaxEloDelta {
				eloOK = false
				eloDetail = fmt.Sprintf("player %s eloDelta %d out of bounds", s.PlayerID, s.EloDelta)
			}
			expectedAfter := s.EloBefore + s.EloDelta
			if expectedAfter < bomber.MinELO {
				expectedAfter = bomber.MinELO
			}
			if s.EloAfter != expectedAfter {
				eloOK = false
				eloDetail = fmt.Sprintf("player %s eloAfter=%d want %d", s.PlayerID, s.EloAfter, expectedAfter)
			}
		}

		pOutcome := OutcomeLoss
		if g.IsDraw {
			pOutcome = OutcomeDraw
		} else if s.PlayerID == g.WinnerID {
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
		GameSlug:               "bomber",
		MatchID:                g.MatchID,
		Mode:                   string(g.Mode),
		RuleMode:               string(g.MapID),
		Outcome:                resolveMatchOutcome(g.IsDraw, verifiedStandings),
		WinnerID:               g.WinnerID,
		WinnerTeam:             nil,
		IsDraw:                 g.IsDraw,
		Turns:                  g.Tick,
		DurationSec:            durationSec,
		RankedEligible:         rankedEligible,
		RankedIneligibleReason: ineligibleReason,
		Checks:                 checks,
		Violations:             violations,
		Standings:              verifiedStandings,
	}, now)
}

// VerifyBomberRun validates a solo Campaign or Survival run completed via single-use server run token.
func VerifyBomberRun(in BomberRunVerifyInput, now time.Time) VerifiedMatchResult {
	checks := make([]VerificationCheck, 0, 7)
	violations := []string{}

	if in.DurationSec < 0 {
		in.DurationSec = 0
	}

	// 1. Single-use server run token validity.
	addCheck(&checks, &violations, "run_token_valid", in.RunTokenValid,
		fmt.Sprintf("valid=%v", in.RunTokenValid))

	// 2. Stage & mode bounds (defeat cannot claim stageCleared > 0).
	modeOK := in.Mode == bomber.ModeCampaign || in.Mode == bomber.ModeSurvival
	clearedOK := (!in.Victory && in.StageCleared == 0) ||
		(in.Victory && (in.Mode != bomber.ModeCampaign || in.StageCleared == in.Stage))
	stageOK := in.Stage >= 1 && in.Stage <= bomber.MaxCampaignStage &&
		in.StageCleared >= 0 && in.StageCleared <= bomber.MaxCampaignStage &&
		clearedOK
	addCheck(&checks, &violations, "stage_bounds", modeOK && stageOK,
		fmt.Sprintf("mode=%s stage=%d cleared=%d victory=%v", in.Mode, in.Stage, in.StageCleared, in.Victory))

	// 3. Stage-bounded count plausibility.
	maxMonsters := 60
	maxCrates := 120
	maxPowerups := 40
	if in.Mode == bomber.ModeSurvival {
		maxMonsters = 500
		maxCrates = 600
		maxPowerups = 200
	}
	bossAllowed := in.Mode == bomber.ModeSurvival || in.Stage == 5 || in.Stage == 10 || in.Stage == 11
	countsOK := in.MonstersKilled >= 0 && in.MonstersKilled <= maxMonsters &&
		in.CratesBroken >= 0 && in.CratesBroken <= maxCrates &&
		in.PowerupsCollected >= 0 && in.PowerupsCollected <= maxPowerups &&
		in.EasterEggsFound >= 0 && in.EasterEggsFound <= 12 &&
		in.ComboMax >= 0 && in.ComboMax <= 50 &&
		(!in.BossKilled || bossAllowed)
	addCheck(&checks, &violations, "counts_plausible", countsOK,
		fmt.Sprintf("monsters=%d crates=%d powerups=%d eggs=%d boss=%v",
			in.MonstersKilled, in.CratesBroken, in.PowerupsCollected, in.EasterEggsFound, in.BossKilled))

	// 4. Server duration plausibility (campaign victory or boss kill requires >= 2s elapsed; max 2h).
	minDuration := 0
	if (in.Victory && in.Mode == bomber.ModeCampaign) || in.BossKilled {
		minDuration = 2
	}
	durOK := in.DurationSec >= minDuration && in.DurationSec <= 7200
	addCheck(&checks, &violations, "duration_plausible", durOK,
		fmt.Sprintf("durationSec=%d min=%d", in.DurationSec, minDuration))

	// 5. Authoritative score and logistic-capped ELO match formula.
	wantScore, _, wantAfter, wantDelta := bomber.ComputeRunScoreAndELO(bomber.RunScoreInput{
		Mode:              in.Mode,
		Stage:             in.Stage,
		Victory:           in.Victory,
		StageCleared:      in.StageCleared,
		MonstersKilled:    in.MonstersKilled,
		CratesBroken:      in.CratesBroken,
		PowerupsCollected: in.PowerupsCollected,
		BossKilled:        in.BossKilled,
		EasterEggsFound:   in.EasterEggsFound,
		ComboMax:          in.ComboMax,
		DurationSec:       in.DurationSec,
		CurrentELO:        in.EloBefore,
		MatchesPlayed:     in.MatchesPlayed,
	})
	scoreOK := in.Score == wantScore && in.Score >= 0
	addCheck(&checks, &violations, "score_formula", scoreOK,
		fmt.Sprintf("score=%d want=%d", in.Score, wantScore))

	eloOK := in.EloDelta == wantDelta &&
		in.EloAfter == wantAfter &&
		in.EloDelta >= -bomber.MaxRunEloLoss &&
		in.EloDelta <= bomber.MaxRunEloGain
	addCheck(&checks, &violations, "elo_bounds", eloOK,
		fmt.Sprintf("eloDelta=%d want=%d after=%d", in.EloDelta, wantDelta, in.EloAfter))

	outcome := OutcomeLoss
	winnerID := ""
	rank := 2
	if in.Victory {
		outcome = OutcomeWin
		winnerID = in.PlayerID
		rank = 1
	}

	standings := []VerifiedStanding{{
		PlayerID:    in.PlayerID,
		DisplayName: in.DisplayName,
		Rank:        rank,
		Outcome:     outcome,
		Score:       in.Score,
		EloDelta:    in.EloDelta,
		IsBot:       false,
	}}

	return finalizeResult(VerifiedMatchResult{
		GameSlug:       "bomber",
		MatchID:        in.MatchID,
		Mode:           string(in.Mode),
		RuleMode:       fmt.Sprintf("stage_%d", in.Stage),
		Outcome:        outcome,
		WinnerID:       winnerID,
		WinnerTeam:     nil,
		IsDraw:         false,
		Turns:          in.Stage,
		DurationSec:    in.DurationSec,
		RankedEligible: true,
		Checks:         checks,
		Violations:     violations,
		Standings:      standings,
	}, now)
}
