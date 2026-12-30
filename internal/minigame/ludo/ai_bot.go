package ludo

// DecideBotAction picks the next authoritative roll or strategic move for the active bot turn.
func DecideBotAction(g *GameState) (ActionPayload, bool) {
	if g == nil || g.Phase == PhaseMatchOver {
		return ActionPayload{}, false
	}
	cur := g.CurrentTurnPlayer()
	if cur == nil || !cur.IsBot {
		return ActionPayload{}, false
	}
	if g.Phase == PhaseAwaitingRoll {
		return ActionPayload{Action: ActionRoll}, true
	}
	if len(g.LegalMoves) == 0 {
		return ActionPayload{Action: ActionPass}, true
	}

	best := g.LegalMoves[0]
	bestScore := scoreBotMove(g, cur, best)
	for _, mv := range g.LegalMoves[1:] {
		sc := scoreBotMove(g, cur, mv)
		if sc > bestScore {
			bestScore = sc
			best = mv
		}
	}
	return ActionPayload{Action: ActionMove, MoveID: best.ID}, true
}

// isThreatenedOnTrack returns true if an opponent horse is within exact single-die capture
// range (1..6 steps behind) without overshooting its own doorway or being blocked in between.
func isThreatenedOnTrack(g *GameState, seatIdx, trackPos int) bool {
	if trackPos < 0 || IsSafeStar(trackPos) {
		return false
	}
	doorwaySteps := TrackLength - 1
	for pi := range g.Players {
		if pi == seatIdx {
			continue
		}
		opp := &g.Players[pi]
		for _, oh := range opp.Horses {
			if oh.Location != LocationTrack || oh.Steps < 0 {
				continue
			}
			dist := (trackPos - oh.TrackPos + TrackLength) % TrackLength
			if dist < 1 || dist > 6 || oh.Steps+dist > doorwaySteps {
				continue
			}
			blocked := false
			for s := 1; s < dist; s++ {
				if hasAnyHorseOnTrack(g, (oh.TrackPos+s)%TrackLength) {
					blocked = true
					break
				}
			}
			if !blocked {
				return true
			}
		}
	}
	return false
}

func scoreBotMove(g *GameState, p *PlayerState, mv LegalMove) int {
	h := p.Horses[mv.HorseIndex]
	score := 0

	// 1. Highest priority: lock a descending crown (6 -> 5 -> 4 -> 3).
	if mv.WillCrown {
		score += 10000
	}

	// 2. Exact single-die capture (or deploy capture on StartCell).
	if mv.WillCapture {
		perCap := 4800
		switch p.BotDifficulty {
		case AIEasy:
			perCap = 2200
		case AIHard:
			perCap = 6500
		}
		score += perCap
	}

	// 3. Home stair climbing vs doorway entry:
	// - Climbing an already-inside horse k -> k+1 requires an exact single die and is high priority.
	// - From doorway (Steps == 55), strongly prefer high open ranks near nextCrownRank instead of
	//   entering rank 1/2 when better moves exist.
	if mv.TargetHomeRank > 0 {
		if h.Location == LocationHome {
			score += 4200 + mv.TargetHomeRank*350
		} else {
			crown := nextCrownRank(p)
			if mv.TargetHomeRank >= crown-1 {
				score += 3400 + mv.TargetHomeRank*300
			} else {
				score += 900 + mv.TargetHomeRank*250
			}
		}
	}

	// 4. Landing exactly on doorway (HomeEntryCell, Steps == 55) unlocks direct home entry.
	doorwayCell := HomeEntryCellForColor(p.SeatColor)
	if mv.TargetTrack == doorwayCell && h.Location == LocationTrack && h.Steps < TrackLength-1 {
		score += 3500
	}

	// 5. Deploy horse from stable to increase tactical options.
	if mv.ActionType == MoveDeploy {
		score += 3600
	}

	// 6. Turbo boost & lucky tiles.
	if mv.WillBoost {
		score += 1100
	}
	if mv.WillLucky {
		score += 950
	}

	// 7. Safety evaluation (medium/hard): escape single-die danger and prefer safe stars.
	if p.BotDifficulty != AIEasy {
		if h.Location == LocationTrack && isThreatenedOnTrack(g, p.SeatIndex, h.TrackPos) {
			score += 1200
		}
		if mv.TargetTrack >= 0 {
			if IsSafeStar(mv.TargetTrack) {
				score += 900
			} else if isThreatenedOnTrack(g, p.SeatIndex, mv.TargetTrack) {
				if p.BotDifficulty == AIHard {
					score -= 1100
				} else {
					score -= 600
				}
			}
		}
	}

	// 8. Advance furthest horse along the outer circuit.
	if h.Location == LocationTrack && h.Steps >= 0 {
		score += h.Steps * 18
		score += mv.DieValue * 45
	}
	return score
}
