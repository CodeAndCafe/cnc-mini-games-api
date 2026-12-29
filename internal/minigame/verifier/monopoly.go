package verifier

import (
	"fmt"
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
)

const (
	monopolyMaxTileIndex = 39
	monopolyBankHouses   = 32
	monopolyBankHotels   = 12
	monopolyMaxEloDelta  = 100
)

// VerifyMonopoly validates all Monopoly end-of-match invariants and produces a signed VerifiedMatchResult.
func VerifyMonopoly(g *monopoly.GameState, wireMode string, durationSec int, now time.Time) VerifiedMatchResult {
	checks := make([]VerificationCheck, 0, 10)
	violations := []string{}

	if durationSec < 0 {
		durationSec = 0
	}
	if g == nil {
		addCheck(&checks, &violations, "state_present", false, "game state is nil")
		return finalizeResult(VerifiedMatchResult{
			GameSlug:    "monopoly",
			Mode:        wireMode,
			Outcome:     OutcomeLoss,
			DurationSec: durationSec,
			Checks:      checks,
			Violations:  violations,
		}, now)
	}

	mode := wireMode
	if mode == "" {
		mode = string(g.Mode)
	}

	// 1. Match must be in terminal game_over phase.
	addCheck(&checks, &violations, "phase_game_over", g.Phase == monopoly.PhaseGameOver,
		fmt.Sprintf("phase=%s", g.Phase))

	// 2. Non-negative cash and valid tile positions 0..39 for all players.
	cashOK := true
	cashDetail := "all players have non-negative cash"
	posOK := true
	posDetail := "all players on valid tiles 0..39"
	playerByID := make(map[string]*monopoly.PlayerState, len(g.Players))
	humanCount := 0
	for i := range g.Players {
		p := &g.Players[i]
		playerByID[p.ID] = p
		if p.PlayerType != monopoly.PlayerTypeBot {
			humanCount++
		}
		if p.Cash < 0 {
			cashOK = false
			cashDetail = fmt.Sprintf("player %s has negative cash %d", p.ID, p.Cash)
		}
		if p.Position < 0 || p.Position > monopolyMaxTileIndex {
			posOK = false
			posDetail = fmt.Sprintf("player %s has invalid tile position %d", p.ID, p.Position)
		}
	}
	addCheck(&checks, &violations, "non_negative_cash", cashOK, cashDetail)
	addCheck(&checks, &violations, "valid_tile_positions", posOK, posDetail)

	// 3. Bank building caps (houses <= 32, hotels <= 12) and board+bank conservation.
	boardHouses := 0
	boardHotels := 0
	propOK := true
	propDetail := "all owned properties belong to valid non-bankrupt players on ownable tiles"
	for tid, prop := range g.Properties {
		if prop == nil {
			continue
		}
		if tid < 0 || tid > monopolyMaxTileIndex {
			propOK = false
			propDetail = fmt.Sprintf("property tile %d out of bounds", tid)
			continue
		}
		if prop.Houses < 0 || prop.Houses > 5 {
			propOK = false
			propDetail = fmt.Sprintf("property tile %d has invalid building level %d", tid, prop.Houses)
		} else if prop.Houses == 5 {
			boardHotels++
		} else {
			boardHouses += prop.Houses
		}
		if prop.OwnerID != "" {
			owner, exists := playerByID[prop.OwnerID]
			if !exists {
				propOK = false
				propDetail = fmt.Sprintf("tile %d owned by unknown player %s", tid, prop.OwnerID)
			} else if owner.Bankrupt {
				propOK = false
				propDetail = fmt.Sprintf("tile %d still owned by bankrupt player %s", tid, prop.OwnerID)
			}
		} else if prop.Houses > 0 || prop.Mortgaged {
			propOK = false
			propDetail = fmt.Sprintf("unowned tile %d has buildings=%d mortgaged=%v", tid, prop.Houses, prop.Mortgaged)
		}
	}
	bankCapOK := g.BankHouses >= 0 && g.BankHouses <= monopolyBankHouses &&
		g.BankHotels >= 0 && g.BankHotels <= monopolyBankHotels &&
		(boardHouses+g.BankHouses == monopolyBankHouses) &&
		(boardHotels+g.BankHotels == monopolyBankHotels)
	addCheck(&checks, &violations, "bank_building_caps", bankCapOK,
		fmt.Sprintf("boardHouses=%d bankHouses=%d boardHotels=%d bankHotels=%d",
			boardHouses, g.BankHouses, boardHotels, g.BankHotels))
	addCheck(&checks, &violations, "unique_property_ownership", propOK, propDetail)

	// 4. Rule mode integrity (official vs house rule separation).
	expectedRuleMode := g.Rules.RuleMode()
	ruleOK := g.RuleMode == expectedRuleMode
	addCheck(&checks, &violations, "rule_mode_integrity", ruleOK,
		fmt.Sprintf("stateRuleMode=%s computedRuleMode=%s", g.RuleMode, expectedRuleMode))

	// 5. Standings completeness, rank monotonicity, net worth accuracy, winner match, ELO bounds.
	standingsOK := len(g.FinalStandings) == len(g.Players) && len(g.FinalStandings) > 0
	standingsDetail := fmt.Sprintf("standings=%d players=%d", len(g.FinalStandings), len(g.Players))
	netWorthOK := true
	netWorthDetail := "all standing net worth values match authoritative calculation"
	eloOK := true
	eloDetail := "all ELO deltas within valid bounds"

	seenStandings := make(map[string]bool, len(g.FinalStandings))
	isQuickWin := strings.HasPrefix(g.EndReason, "vietnam_quick_win")
	prevNonBankruptNW := -1
	seenBankrupt := false

	verifiedStandings := make([]VerifiedStanding, 0, len(g.FinalStandings))
	for i, s := range g.FinalStandings {
		if s.Placement != i+1 || seenStandings[s.PlayerID] {
			standingsOK = false
			standingsDetail = fmt.Sprintf("non-monotonic or duplicate placement at idx=%d placement=%d player=%s", i, s.Placement, s.PlayerID)
		}
		seenStandings[s.PlayerID] = true

		p, exists := playerByID[s.PlayerID]
		if !exists {
			standingsOK = false
			standingsDetail = fmt.Sprintf("standing player %s not found in game players", s.PlayerID)
		} else {
			calcNW := g.CalcPlayerNetWorth(p.ID)
			if s.NetWorth != calcNW || s.FinalCash != p.Cash {
				netWorthOK = false
				netWorthDetail = fmt.Sprintf("player %s netWorth=%d (want %d) cash=%d (want %d)",
					p.ID, s.NetWorth, calcNW, s.FinalCash, p.Cash)
			}
			if !isQuickWin || i > 0 {
				if p.Bankrupt {
					seenBankrupt = true
				} else {
					if seenBankrupt {
						standingsOK = false
						standingsDetail = fmt.Sprintf("non-bankrupt player %s ranked below bankrupt player", p.ID)
					}
					if prevNonBankruptNW >= 0 && s.NetWorth > prevNonBankruptNW {
						standingsOK = false
						standingsDetail = fmt.Sprintf("non-bankrupt player %s netWorth %d exceeds higher-ranked %d", p.ID, s.NetWorth, prevNonBankruptNW)
					}
					prevNonBankruptNW = s.NetWorth
				}
			}
		}

		isBot := s.PlayerType == monopoly.PlayerTypeBot
		if isBot && s.EloDelta != 0 {
			eloOK = false
			eloDetail = fmt.Sprintf("bot %s has non-zero eloDelta %d", s.PlayerID, s.EloDelta)
		}
		if !isBot && (s.EloDelta < -monopolyMaxEloDelta || s.EloDelta > monopolyMaxEloDelta) {
			eloOK = false
			eloDetail = fmt.Sprintf("player %s eloDelta %d out of bounds", s.PlayerID, s.EloDelta)
		}

		outcome := OutcomeLoss
		if s.Placement == 1 {
			outcome = OutcomeWin
		}
		verifiedStandings = append(verifiedStandings, VerifiedStanding{
			PlayerID:    s.PlayerID,
			DisplayName: s.DisplayName,
			Rank:        s.Placement,
			Outcome:     outcome,
			Score:       s.Score,
			EloDelta:    s.EloDelta,
			IsBot:       isBot,
		})
	}

	addCheck(&checks, &violations, "standings_monotonic", standingsOK, standingsDetail)
	addCheck(&checks, &violations, "net_worth_accuracy", netWorthOK, netWorthDetail)

	winnerOK := len(g.FinalStandings) > 0 && g.WinnerID != "" && g.WinnerID == g.FinalStandings[0].PlayerID
	addCheck(&checks, &violations, "winner_matches_rank1", winnerOK,
		fmt.Sprintf("winnerId=%s rank1=%s", g.WinnerID, firstStandingID(verifiedStandings)))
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
		GameSlug:               "monopoly",
		MatchID:                g.ID,
		Mode:                   mode,
		RuleMode:               string(g.RuleMode),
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

func firstStandingID(standings []VerifiedStanding) string {
	if len(standings) == 0 {
		return ""
	}
	return standings[0].PlayerID
}
