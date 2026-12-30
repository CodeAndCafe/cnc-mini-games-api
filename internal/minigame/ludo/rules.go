package ludo

import "fmt"

// nextCrownRank returns the highest descending crown rank (6 -> 5 -> 4 -> 3)
// not yet locked by player p, or 0 if all 4 horses are locked.
func nextCrownRank(p *PlayerState) int {
	for rank := HomeSteps; rank >= 3; rank-- {
		occupied := false
		for i := range p.Horses {
			if p.Horses[i].Location == LocationHome && p.Horses[i].Locked && p.Horses[i].HomeRank == rank {
				occupied = true
				break
			}
		}
		if !occupied {
			return rank
		}
	}
	return 0
}

func hasOwnHorseOnTrack(p *PlayerState, trackPos int) bool {
	for i := range p.Horses {
		if p.Horses[i].Location == LocationTrack && p.Horses[i].TrackPos == trackPos {
			return true
		}
	}
	return false
}

func hasAnyHorseOnTrack(g *GameState, trackPos int) bool {
	for pi := range g.Players {
		for hi := range g.Players[pi].Horses {
			h := g.Players[pi].Horses[hi]
			if h.Location == LocationTrack && h.TrackPos == trackPos {
				return true
			}
		}
	}
	return false
}

func hasOwnHorseInHome(p *PlayerState, rank int) bool {
	for i := range p.Horses {
		if p.Horses[i].Location == LocationHome && p.Horses[i].HomeRank == rank {
			return true
		}
	}
	return false
}

type occupantInfo struct {
	playerIdx int
	horseIdx  int
	shielded  bool
}

func opponentHorsesOnTrack(g *GameState, mySeat int, trackPos int) []occupantInfo {
	var out []occupantInfo
	for pi := range g.Players {
		if pi == mySeat {
			continue
		}
		for hi := range g.Players[pi].Horses {
			h := g.Players[pi].Horses[hi]
			if h.Location == LocationTrack && h.TrackPos == trackPos {
				out = append(out, occupantInfo{
					playerIdx: pi,
					horseIdx:  hi,
					shielded:  h.Shielded,
				})
			}
		}
	}
	return out
}

func isClassicDeployRoll(dice []int) bool {
	if len(dice) != 2 {
		return false
	}
	d1, d2 := dice[0], dice[1]
	return d1 == d2 || (d1 == 1 && d2 == 6) || (d1 == 6 && d2 == 1)
}

func isTurboDeployRoll(dice []int) bool {
	if len(dice) != 1 {
		return false
	}
	return dice[0] == 1 || dice[0] == 6
}

func unusedDiceIndices(used []bool) []int {
	out := make([]int, 0, len(used))
	for i, u := range used {
		if !u {
			out = append(out, i)
		}
	}
	return out
}

// ComputeLegalMoves enumerates every legal move for the current turn player given Dice & DiceUsed.
func ComputeLegalMoves(g *GameState) []LegalMove {
	if g == nil || g.Phase != PhaseAwaitingMove || g.CurrentTurnSeat < 0 || g.CurrentTurnSeat >= len(g.Players) {
		return []LegalMove{}
	}
	p := &g.Players[g.CurrentTurnSeat]
	unused := unusedDiceIndices(g.DiceUsed)
	if len(unused) == 0 {
		return []LegalMove{}
	}

	moves := make([]LegalMove, 0, 12)

	// 1. Stable deployment moves (consumes full roll pair in classic_vn, single die in turbo_arcade).
	canDeploy := false
	deployVal := 0
	if g.Mode == ModeClassicVN && len(unused) == 2 && isClassicDeployRoll(g.Dice) {
		canDeploy = true
		deployVal = g.Dice[0] + g.Dice[1]
	} else if g.Mode == ModeTurboArcade && len(unused) == 1 && isTurboDeployRoll(g.Dice) {
		canDeploy = true
		deployVal = g.Dice[0]
	}
	if canDeploy {
		startCell := p.StartCell
		if !hasOwnHorseOnTrack(p, startCell) {
			opps := opponentHorsesOnTrack(g, g.CurrentTurnSeat, startCell)
			blockedByShield := false
			for _, o := range opps {
				if o.shielded {
					blockedByShield = true
					break
				}
			}
			if !blockedByShield {
				var capTargets []CaptureTarget
				if !IsSafeStar(startCell) {
					for _, o := range opps {
						if !o.shielded {
							capTargets = append(capTargets, CaptureTarget{
								TrackPos:   startCell,
								SeatColor:  g.Players[o.playerIdx].SeatColor,
								HorseIndex: o.horseIdx,
							})
						}
					}
				}
				willCap := len(capTargets) > 0
				var capSeat SeatColor
				capHorse := 0
				if willCap {
					capSeat = capTargets[0].SeatColor
					capHorse = capTargets[0].HorseIndex
				}
				for hi := range p.Horses {
					if p.Horses[hi].Location != LocationStable {
						continue
					}
					targetsCopy := append([]CaptureTarget(nil), capTargets...)
					moves = append(moves, LegalMove{
						ID:             fmt.Sprintf("deploy-h%d", hi),
						ActionType:     MoveDeploy,
						HorseIndex:     hi,
						DieIndex:       -1,
						DieValue:       deployVal,
						Path:           []StepCoord{{Location: LocationTrack, TrackPos: startCell, HomeRank: 0}},
						WillCapture:    willCap,
						CaptureSeat:    capSeat,
						CaptureHorse:   capHorse,
						CaptureTargets: targetsCopy,
						WillBoost:      g.Mode == ModeTurboArcade && IsBoostTile(startCell),
						WillLucky:      g.Mode == ModeTurboArcade && IsLuckyTile(startCell),
						TargetTrack:    startCell,
					})
				}
			}
		}
	}

	// 2. Single-die moves (deduplicate identical unused die values so UI never shows duplicate moves).
	seenDieVal := make(map[int]bool, 2)
	for _, di := range unused {
		val := g.Dice[di]
		if seenDieVal[val] {
			continue
		}
		seenDieVal[val] = true
		for hi := range p.Horses {
			if m, ok := buildStepMove(g, g.CurrentTurnSeat, hi, MoveDie, di, val); ok {
				moves = append(moves, m)
			}
		}
	}

	// 3. Combined-dice moves in classic_vn when both dice are still unused (outer track <= 55, non-capturing only).
	if g.Mode == ModeClassicVN && len(unused) == 2 {
		sum := g.Dice[0] + g.Dice[1]
		for hi := range p.Horses {
			if m, ok := buildStepMove(g, g.CurrentTurnSeat, hi, MoveCombined, -1, sum); ok {
				moves = append(moves, m)
			}
		}
	}

	return moves
}

func buildStepMove(
	g *GameState,
	seatIdx, horseIdx int,
	actType MoveActionType,
	dieIdx, dist int,
) (LegalMove, bool) {
	if dist <= 0 {
		return LegalMove{}, false
	}
	p := &g.Players[seatIdx]
	h := p.Horses[horseIdx]
	if h.Location == LocationStable || h.Locked {
		return LegalMove{}, false
	}

	doorwaySteps := TrackLength - 1 // 55 (HomeEntryCellForColor)
	if h.Location == LocationHome {
		return buildHomeClimbMove(p, horseIdx, actType, dieIdx, dist)
	}
	if h.Steps == doorwaySteps {
		return buildDoorwayEntryMove(p, horseIdx, actType, dieIdx, dist)
	}
	return buildOuterTrackMove(g, seatIdx, horseIdx, actType, dieIdx, dist, doorwaySteps)
}

// buildOuterTrackMove advances a horse along the 56-cell outer track up to doorwaySteps (55).
// Enforces:
// - Mandatory doorway stop: cannot overshoot 55 into home stairs from Steps < 55.
// - Strict outer-track blocking (can ngua): no horse (friendly or opponent) on intermediate cells 1..dist-1.
// - Exact single-die capture ONLY on MoveDie landing cell (MoveCombined NEVER captures).
func buildOuterTrackMove(
	g *GameState,
	seatIdx, horseIdx int,
	actType MoveActionType,
	dieIdx, dist, doorwaySteps int,
) (LegalMove, bool) {
	p := &g.Players[seatIdx]
	h := p.Horses[horseIdx]
	if h.Steps < 0 || h.Steps+dist > doorwaySteps {
		return LegalMove{}, false
	}

	path := make([]StepCoord, 0, dist)
	var captureTargets []CaptureTarget
	targetTrack := -1

	for s := 1; s <= dist; s++ {
		cell := (p.StartCell + h.Steps + s) % TrackLength
		isFinal := s == dist
		if !isFinal {
			// Strict blocking: cannot jump over ANY horse (friendly or opponent) on outer track.
			if hasAnyHorseOnTrack(g, cell) {
				return LegalMove{}, false
			}
		} else {
			// Final landing cell: never stack own horses.
			if hasOwnHorseOnTrack(p, cell) {
				return LegalMove{}, false
			}
			opps := opponentHorsesOnTrack(g, seatIdx, cell)
			if len(opps) > 0 && !IsSafeStar(cell) {
				// Combined d1+d2 moves NEVER capture; player must use a single matching die.
				if actType == MoveCombined {
					return LegalMove{}, false
				}
				for _, o := range opps {
					if o.shielded {
						return LegalMove{}, false
					}
				}
				for _, o := range opps {
					captureTargets = append(captureTargets, CaptureTarget{
						TrackPos:   cell,
						SeatColor:  g.Players[o.playerIdx].SeatColor,
						HorseIndex: o.horseIdx,
					})
				}
			}
			targetTrack = cell
		}
		path = append(path, StepCoord{Location: LocationTrack, TrackPos: cell, HomeRank: 0})
	}

	willCap := len(captureTargets) > 0
	var capSeat SeatColor
	capHorse := 0
	if willCap {
		capSeat = captureTargets[0].SeatColor
		capHorse = captureTargets[0].HorseIndex
	}

	moveID := fmt.Sprintf("%s-h%d-d%d", actType, horseIdx, dieIdx)
	if actType == MoveCombined {
		moveID = fmt.Sprintf("combined-h%d", horseIdx)
	}

	return LegalMove{
		ID:             moveID,
		ActionType:     actType,
		HorseIndex:     horseIdx,
		DieIndex:       dieIdx,
		DieValue:       dist,
		Path:           path,
		WillCapture:    willCap,
		CaptureSeat:    capSeat,
		CaptureHorse:   capHorse,
		CaptureTargets: captureTargets,
		WillBoost:      g.Mode == ModeTurboArcade && targetTrack >= 0 && IsBoostTile(targetTrack),
		WillLucky:      g.Mode == ModeTurboArcade && targetTrack >= 0 && IsLuckyTile(targetTrack),
		TargetTrack:    targetTrack,
		TargetHomeRank: 0,
	}, true
}

// buildDoorwayEntryMove enters the home stairs directly to rank d (1..6) from the doorway (Steps == 55)
// using a single die d, provided every stair 1..d is clear of own horses.
func buildDoorwayEntryMove(
	p *PlayerState,
	horseIdx int,
	actType MoveActionType,
	dieIdx, dieVal int,
) (LegalMove, bool) {
	if actType != MoveDie || dieVal < 1 || dieVal > HomeSteps {
		return LegalMove{}, false
	}
	path := make([]StepCoord, 0, dieVal)
	for rank := 1; rank <= dieVal; rank++ {
		if hasOwnHorseInHome(p, rank) {
			return LegalMove{}, false
		}
		path = append(path, StepCoord{Location: LocationHome, TrackPos: -1, HomeRank: rank})
	}
	return LegalMove{
		ID:             fmt.Sprintf("%s-h%d-d%d", actType, horseIdx, dieIdx),
		ActionType:     actType,
		HorseIndex:     horseIdx,
		DieIndex:       dieIdx,
		DieValue:       dieVal,
		Path:           path,
		WillCrown:      dieVal == nextCrownRank(p),
		TargetTrack:    -1,
		TargetHomeRank: dieVal,
	}, true
}

// buildHomeClimbMove climbs strictly one rung (k -> k+1) inside the home stairs,
// requiring a single die whose face value equals the target rung k+1.
func buildHomeClimbMove(
	p *PlayerState,
	horseIdx int,
	actType MoveActionType,
	dieIdx, dieVal int,
) (LegalMove, bool) {
	if actType != MoveDie {
		return LegalMove{}, false
	}
	h := p.Horses[horseIdx]
	nextRank := h.HomeRank + 1
	if h.HomeRank < 1 || nextRank > HomeSteps || dieVal != nextRank {
		return LegalMove{}, false
	}
	if hasOwnHorseInHome(p, nextRank) {
		return LegalMove{}, false
	}
	return LegalMove{
		ID:             fmt.Sprintf("%s-h%d-d%d", actType, horseIdx, dieIdx),
		ActionType:     actType,
		HorseIndex:     horseIdx,
		DieIndex:       dieIdx,
		DieValue:       dieVal,
		Path:           []StepCoord{{Location: LocationHome, TrackPos: -1, HomeRank: nextRank}},
		WillCrown:      nextRank == nextCrownRank(p),
		TargetTrack:    -1,
		TargetHomeRank: nextRank,
	}, true
}
