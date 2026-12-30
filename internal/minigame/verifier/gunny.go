package verifier

import (
	"fmt"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
)

const gunnyMaxEloDelta = 100

// VerifyGunny validates all Gunny II HD end-of-match invariants (HP bounds, alive/dead & Pit-KO
// consistency, true mutual-KO draws, standings, Boss Raid integrity) and returns a signed VerifiedMatchResult.
func VerifyGunny(g *gunny.GameState, durationSec int, now time.Time) VerifiedMatchResult {
	checks := make([]VerificationCheck, 0, 8)
	violations := []string{}

	if durationSec < 0 {
		durationSec = 0
	}
	if g == nil {
		addCheck(&checks, &violations, "state_present", false, "game state is nil")
		return finalizeResult(VerifiedMatchResult{
			GameSlug:    "gunny",
			Outcome:     OutcomeLoss,
			DurationSec: durationSec,
			Checks:      checks,
			Violations:  violations,
		}, now)
	}

	// 1. Terminal phase check.
	addCheck(&checks, &violations, "phase_game_over", g.Phase == gunny.PhaseGameOver,
		fmt.Sprintf("phase=%s", g.Phase))

	// 2. HP bounds & Alive/Dead/Pit-KO consistency across all actors.
	hpOK := true
	hpDetail := "all actors within [0, maxHp]"
	aliveOK := true
	aliveDetail := "alive/dead/pit-ko flags consistent"
	teamAlive := make(map[int]int, 4)
	bossAlive := false
	hasBoss := false
	playerActors := make(map[string]*gunny.ActorState)
	humanCount := 0

	for i := range g.Actors {
		a := &g.Actors[i]
		if a.MaxHP <= 0 || a.HP < 0 || a.HP > a.MaxHP {
			hpOK = false
			hpDetail = fmt.Sprintf("actor %s hp=%d maxHp=%d out of bounds", a.ID, a.HP, a.MaxHP)
		}
		if a.Alive {
			if a.HP <= 0 || a.KOReason != "" {
				aliveOK = false
				aliveDetail = fmt.Sprintf("living actor %s has hp=%d koReason=%q", a.ID, a.HP, a.KOReason)
			}
			if a.Kind == gunny.ActorKindBoss {
				bossAlive = true
			}
			if a.Team >= 1 && a.Team <= 4 {
				teamAlive[a.Team]++
			}
		} else {
			if a.HP != 0 {
				aliveOK = false
				aliveDetail = fmt.Sprintf("dead actor %s has non-zero hp=%d", a.ID, a.HP)
			}
			if a.KOReason == "abyss" && a.Y < gunny.AbyssY {
				aliveOK = false
				aliveDetail = fmt.Sprintf("actor %s has abyss KO at y=%d (< %d)", a.ID, a.Y, gunny.AbyssY)
			}
		}
		if a.Kind == gunny.ActorKindBoss {
			hasBoss = true
		}
		if a.Kind == gunny.ActorKindPlayer {
			playerActors[a.ID] = a
			if !a.IsBot {
				humanCount++
			}
		}
	}
	addCheck(&checks, &violations, "hp_bounds", hpOK, hpDetail)
	addCheck(&checks, &violations, "alive_ko_consistency", aliveOK, aliveDetail)

	// 3. Draw vs Winner team consistency (teams 1..4 supported for 2v2 and 3P/4P FFA).
	isDraw := g.WinnerTeam == 0
	var winnerTeamPtr *int
	if g.WinnerTeam >= 1 && g.WinnerTeam <= 4 {
		wt := g.WinnerTeam
		winnerTeamPtr = &wt
	}

	aliveTeamCount := 0
	soleAliveTeam := 0
	for tm, cnt := range teamAlive {
		if cnt > 0 {
			aliveTeamCount++
			soleAliveTeam = tm
		}
	}

	outcomeConsistent := true
	outcomeDetail := fmt.Sprintf("winnerTeam=%d endReason=%s aliveTeams=%d",
		g.WinnerTeam, g.EndReason, aliveTeamCount)
	if g.WinnerTeam < 0 || g.WinnerTeam > 4 {
		outcomeConsistent = false
		outcomeDetail = fmt.Sprintf("invalid winnerTeam=%d", g.WinnerTeam)
	} else if g.Mode == gunny.ModeBossRaid {
		t1Alive := teamAlive[1]
		if !hasBoss {
			outcomeConsistent = false
			outcomeDetail = "boss_raid match missing boss actor"
		} else if isDraw {
			if bossAlive || t1Alive > 0 {
				outcomeConsistent = false
				outcomeDetail = "boss_raid draw with living boss or player"
			}
		} else if g.WinnerTeam == 1 && bossAlive {
			outcomeConsistent = false
			outcomeDetail = "team 1 won boss_raid while boss is still alive"
		} else if g.WinnerTeam == 2 && t1Alive > 0 && (g.EndReason == "raid_wiped" || g.EndReason == "timed_raid_expired") {
			outcomeConsistent = false
			outcomeDetail = "raid wipe with living team 1 players"
		}
	} else {
		if isDraw {
			if aliveTeamCount == 1 {
				outcomeConsistent = false
				outcomeDetail = fmt.Sprintf("declared draw while team %d uniquely survived", soleAliveTeam)
			}
		} else if g.EndReason == "double_ko" {
			outcomeConsistent = false
			outcomeDetail = fmt.Sprintf("double_ko must set winnerTeam=0 (draw), got %d", g.WinnerTeam)
		} else if g.EndReason == "team_eliminated" {
			if aliveTeamCount != 1 || soleAliveTeam != g.WinnerTeam {
				outcomeConsistent = false
				outcomeDetail = fmt.Sprintf("team_eliminated winner=%d mismatch soleAliveTeam=%d (aliveTeams=%d)",
					g.WinnerTeam, soleAliveTeam, aliveTeamCount)
			}
		}
	}
	addCheck(&checks, &violations, "outcome_consistency", outcomeConsistent, outcomeDetail)

	// 4. Standings & ELO bounds.
	standingsOK := len(g.FinalStandings) == len(playerActors) && len(g.FinalStandings) > 0
	standingsDetail := fmt.Sprintf("standings=%d playerActors=%d", len(g.FinalStandings), len(playerActors))
	eloOK := true
	eloDetail := "all ELO deltas within valid bounds"
	seen := make(map[string]bool, len(g.FinalStandings))
	verifiedStandings := make([]VerifiedStanding, 0, len(g.FinalStandings))

	for i, s := range g.FinalStandings {
		if seen[s.PlayerID] {
			standingsOK = false
			standingsDetail = fmt.Sprintf("duplicate standing for player %s", s.PlayerID)
		}
		seen[s.PlayerID] = true
		if _, exists := playerActors[s.PlayerID]; !exists {
			standingsOK = false
			standingsDetail = fmt.Sprintf("standing player %s missing from actors", s.PlayerID)
		}
		if s.Score < 0 || s.DamageDealt < 0 || s.Kills < 0 || s.PitKOs < 0 {
			standingsOK = false
			standingsDetail = fmt.Sprintf("negative stat on standing %s", s.PlayerID)
		}
		if i > 0 && s.Placement < g.FinalStandings[i-1].Placement {
			standingsOK = false
			standingsDetail = fmt.Sprintf("non-monotonic placement at idx=%d", i)
		}
		if s.IsBot && s.EloDelta != 0 {
			eloOK = false
			eloDetail = fmt.Sprintf("bot %s has non-zero eloDelta %d", s.PlayerID, s.EloDelta)
		}
		if !s.IsBot && (s.EloDelta < -gunnyMaxEloDelta || s.EloDelta > gunnyMaxEloDelta) {
			eloOK = false
			eloDetail = fmt.Sprintf("player %s eloDelta %d out of bounds", s.PlayerID, s.EloDelta)
		}

		pOutcome := OutcomeLoss
		if isDraw {
			pOutcome = OutcomeDraw
		} else if s.Team == g.WinnerTeam {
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
	addCheck(&checks, &violations, "elo_bounds", eloOK, eloDetail)

	winnerID := g.WinnerID
	if isDraw {
		winnerID = ""
		addCheck(&checks, &violations, "draw_winner_empty", g.WinnerID == "",
			fmt.Sprintf("winnerId=%q", g.WinnerID))
	} else if g.Mode == gunny.ModeBossRaid && g.WinnerTeam == 2 {
		// Boss victory: prefer the currently living boss (critical for Boss Rush Wave 2-5),
		// falling back to the last spawned boss actor.
		winnerID = ""
		lastBossID := ""
		for i := range g.Actors {
			if g.Actors[i].Kind == gunny.ActorKindBoss {
				lastBossID = g.Actors[i].ID
				if g.Actors[i].Alive {
					winnerID = g.Actors[i].ID
				}
			}
		}
		if winnerID == "" {
			winnerID = lastBossID
		}
		addCheck(&checks, &violations, "winner_consistent", winnerID != "", fmt.Sprintf("bossWinner=%s", winnerID))
	} else {
		winnerOK := len(g.FinalStandings) > 0 && g.WinnerID == g.FinalStandings[0].PlayerID && g.FinalStandings[0].Team == g.WinnerTeam
		addCheck(&checks, &violations, "winner_consistent", winnerOK,
			fmt.Sprintf("winnerId=%s rank1=%s", g.WinnerID, firstStandingID(verifiedStandings)))
	}

	ruleMode := "pvp"
	if g.Mode == gunny.ModeBossRaid {
		ruleMode = "boss_raid"
		if g.PvEMode != "" && g.PvEMode != gunny.PvEModeCampaign {
			ruleMode = string(g.PvEMode)
		}
	} else if g.PvPFormat == gunny.PvPFormatFFA {
		ruleMode = "ffa"
	}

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
		GameSlug:               "gunny",
		MatchID:                g.ID,
		Mode:                   string(g.Mode),
		RuleMode:               ruleMode,
		Outcome:                resolveMatchOutcome(isDraw, verifiedStandings),
		WinnerID:               winnerID,
		WinnerTeam:             winnerTeamPtr,
		IsDraw:                 isDraw,
		Turns:                  g.TurnNumber,
		DurationSec:            durationSec,
		RankedEligible:         rankedEligible,
		RankedIneligibleReason: ineligibleReason,
		Checks:                 checks,
		Violations:             violations,
		Standings:              verifiedStandings,
	}, now)
}
