// Package verifier implements the standardized, deterministic server-side game result
// verification engine shared across all 4 CNC Mini Games (Monopoly, Gunny II, UNO, Exploding Kittens).
package verifier

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

const (
	SchemaVersion            = 1
	VerificationSourceServer = "server_verified"

	OutcomeWin  = "win"
	OutcomeLoss = "loss"
	OutcomeDraw = "draw"
)

// VerificationCheck records a single deterministic invariant check.
type VerificationCheck struct {
	Code   string `json:"code"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

// VerifiedStanding represents one verified player placement row inside VerifiedMatchResult.
type VerifiedStanding struct {
	PlayerID    string `json:"playerId"`
	DisplayName string `json:"displayName"`
	Rank        int    `json:"rank"`
	Outcome     string `json:"outcome"` // "win" | "loss" | "draw"
	Score       int    `json:"score"`
	EloDelta    int    `json:"eloDelta"`
	IsBot       bool   `json:"isBot"`
}

// VerifiedMatchResult is the canonical, server-verified result envelope attached to every
// completed room snapshot and persisted alongside match records.
type VerifiedMatchResult struct {
	SchemaVersion          int                 `json:"schemaVersion"`
	GameSlug               string              `json:"gameSlug"`
	MatchID                string              `json:"matchId"`
	Mode                   string              `json:"mode"`
	RuleMode               string              `json:"ruleMode"`
	Outcome                string              `json:"outcome"` // "win" | "loss" | "draw"
	WinnerID               string              `json:"winnerId"`
	WinnerTeam             *int                `json:"winnerTeam"`
	IsDraw                 bool                `json:"isDraw"`
	Turns                  int                 `json:"turns"`
	DurationSec            int                 `json:"durationSec"`
	RankedEligible         bool                `json:"rankedEligible"`
	RankedIneligibleReason string              `json:"rankedIneligibleReason,omitempty"`
	IntegrityPassed        bool                `json:"integrityPassed"`
	VerificationSource     string              `json:"verificationSource"`
	Digest                 string              `json:"digest"`
	VerifiedAt             string              `json:"verifiedAt"`
	Checks                 []VerificationCheck `json:"checks"`
	Violations             []string            `json:"violations"`
	Standings              []VerifiedStanding  `json:"standings"`
}

type canonicalDigestPayload struct {
	SchemaVersion          int                 `json:"schemaVersion"`
	GameSlug               string              `json:"gameSlug"`
	MatchID                string              `json:"matchId"`
	Mode                   string              `json:"mode"`
	RuleMode               string              `json:"ruleMode"`
	Outcome                string              `json:"outcome"`
	WinnerID               string              `json:"winnerId"`
	WinnerTeam             *int                `json:"winnerTeam"`
	IsDraw                 bool                `json:"isDraw"`
	Turns                  int                 `json:"turns"`
	DurationSec            int                 `json:"durationSec"`
	RankedEligible         bool                `json:"rankedEligible"`
	RankedIneligibleReason string              `json:"rankedIneligibleReason,omitempty"`
	IntegrityPassed        bool                `json:"integrityPassed"`
	VerificationSource     string              `json:"verificationSource"`
	Checks                 []VerificationCheck `json:"checks"`
	Violations             []string            `json:"violations"`
	Standings              []VerifiedStanding  `json:"standings"`
}

// ComputeCanonicalDigest returns the deterministic lowercase SHA-256 hex digest over
// all canonical match verification fields (excluding Digest and VerifiedAt).
func ComputeCanonicalDigest(r VerifiedMatchResult) string {
	checks := r.Checks
	if checks == nil {
		checks = []VerificationCheck{}
	}
	violations := r.Violations
	if violations == nil {
		violations = []string{}
	}
	standings := r.Standings
	if standings == nil {
		standings = []VerifiedStanding{}
	}
	payload := canonicalDigestPayload{
		SchemaVersion:          r.SchemaVersion,
		GameSlug:               r.GameSlug,
		MatchID:                r.MatchID,
		Mode:                   r.Mode,
		RuleMode:               r.RuleMode,
		Outcome:                r.Outcome,
		WinnerID:               r.WinnerID,
		WinnerTeam:             r.WinnerTeam,
		IsDraw:                 r.IsDraw,
		Turns:                  r.Turns,
		DurationSec:            r.DurationSec,
		RankedEligible:         r.RankedEligible,
		RankedIneligibleReason: r.RankedIneligibleReason,
		IntegrityPassed:        r.IntegrityPassed,
		VerificationSource:     r.VerificationSource,
		Checks:                 checks,
		Violations:             violations,
		Standings:              standings,
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func addCheck(checks *[]VerificationCheck, violations *[]string, code string, passed bool, detail string) {
	*checks = append(*checks, VerificationCheck{
		Code:   code,
		Passed: passed,
		Detail: detail,
	})
	if !passed {
		*violations = append(*violations, code+": "+detail)
	}
}

func finalizeResult(r VerifiedMatchResult, now time.Time) VerifiedMatchResult {
	if r.SchemaVersion == 0 {
		r.SchemaVersion = SchemaVersion
	}
	if r.VerificationSource == "" {
		r.VerificationSource = VerificationSourceServer
	}
	if r.Checks == nil {
		r.Checks = []VerificationCheck{}
	}
	if r.Violations == nil {
		r.Violations = []string{}
	}
	if r.Standings == nil {
		r.Standings = []VerifiedStanding{}
	}
	r.IntegrityPassed = len(r.Violations) == 0
	if !r.IntegrityPassed {
		r.RankedEligible = false
		if r.RankedIneligibleReason == "" {
			r.RankedIneligibleReason = "integrity_check_failed"
		}
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	r.VerifiedAt = now.UTC().Format(time.RFC3339)
	r.Digest = ComputeCanonicalDigest(r)
	return r
}

func resolveMatchOutcome(isDraw bool, standings []VerifiedStanding) string {
	if isDraw {
		return OutcomeDraw
	}
	hasHuman := false
	humanWon := false
	for _, s := range standings {
		if !s.IsBot {
			hasHuman = true
			if s.Outcome == OutcomeWin {
				humanWon = true
			}
		}
	}
	if hasHuman && !humanWon {
		return OutcomeLoss
	}
	return OutcomeWin
}
