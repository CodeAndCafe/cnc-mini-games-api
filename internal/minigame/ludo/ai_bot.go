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

func isThreatenedOnTrack(g *GameState, seatIdx, trackPos int) bool {
	if trackPos < 0 || IsSafeStar(trackPos) {
		return false
	}
	for pi := range g.Players {
		if pi == seatIdx {
			continue
		}
		for _, oh := range g.Players[pi].Horses {
			if oh.Location != LocationTrack {
				continue
			}
			dist := (trackPos - oh.TrackPos + TrackLength) % TrackLength
			if dist >= 1 && dist <= 12 {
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
	// 2. Capture opponent horse(s) along sweep path or landing cell (multi-kick scales linearly!).
	captureCount := len(mv.CaptureTargets)
	if captureCount == 0 && mv.WillCapture {
		captureCount = 1
	}
	if captureCount > 0 {
		perCap := 4800
		switch p.BotDifficulty {
		case AIEasy:
			perCap = 2200
		case AIHard:
			perCap = 6500
		}
		score += perCap * captureCount
	}
	// 3. Deploy horse from stable to increase tactical options.
	if mv.ActionType == MoveDeploy {
		score += 3600
	}
	// 4. Climb into safe home stairs.
	if mv.TargetHomeRank > 0 {
		score += 2400 + mv.TargetHomeRank*180
	}
	// 5. Turbo boost & lucky tiles.
	if mv.WillBoost {
		score += 1100
	}
	if mv.WillLucky {
		score += 950
	}
	// 6. Safety evaluation (medium/hard): escape danger and prefer safe stars.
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
	// 7. Advance furthest horse along the circuit and prefer combined high-distance steps.
	if h.Steps >= 0 {
		score += h.Steps * 18
	}
	score += mv.DieValue * 45
	return score
}
