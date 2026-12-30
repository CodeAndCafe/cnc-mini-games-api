package domino

// StepAI computes the next legal action for the current seat according to difficulty
// (easy: random valid; medium: high-pip & double priority; hard: pip shedding,
// end-control suit frequency, stranded-double avoidance, and opponent block tracking).
func (e *Engine) StepAI(difficulty AIDifficulty) (ActionInput, error) {
	if e.IsFinished() {
		return ActionInput{}, ErrGameAlreadyOver
	}
	diff := normalizeDifficulty(difficulty)
	seat := e.turnSeat
	actorID := ""
	if seat >= 0 && seat < len(e.seats) {
		actorID = e.seats[seat].ActorID
	}

	if e.phase == PhaseRoundEnd {
		return ActionInput{
			SeatIndex: seat,
			ActorID:   actorID,
			Type:      "next_round",
			Payload:   map[string]any{},
		}, nil
	}

	legal := legalPlaysForHand(e.hands[seat], len(e.chain), e.leftEnd, e.rightEnd)
	if len(legal) == 0 {
		if e.canDrawFor(seat) {
			return ActionInput{
				SeatIndex: seat,
				ActorID:   actorID,
				Type:      "draw",
				Payload:   map[string]any{},
			}, nil
		}
		return ActionInput{
			SeatIndex: seat,
			ActorID:   actorID,
			Type:      "pass",
			Payload:   map[string]any{},
		}, nil
	}

	var chosen LegalPlay
	switch diff {
	case AIEasy:
		chosen = legal[e.rng.Intn(len(legal))]
	case AIMedium:
		chosen = e.chooseMediumPlay(seat, legal)
	default:
		chosen = e.chooseHardPlay(seat, legal)
	}

	return ActionInput{
		SeatIndex: seat,
		ActorID:   actorID,
		Type:      "play",
		Payload: map[string]any{
			"tileId": chosen.TileID,
			"side":   chosen.Side,
		},
	}, nil
}

func (e *Engine) findHandTile(seat int, tileID string) (Tile, bool) {
	for _, t := range e.hands[seat] {
		if t.ID == tileID {
			return t, true
		}
	}
	return Tile{}, false
}

func (e *Engine) simulateEnds(t Tile, side string) (newLeft, newRight int) {
	if len(e.chain) == 0 {
		return t.A, t.B
	}
	if side == "left" {
		if ct, ok := orientForLeft(t, e.leftEnd, e.turnSeat); ok {
			return ct.Left, e.rightEnd
		}
	}
	if ct, ok := orientForRight(t, e.rightEnd, e.turnSeat); ok {
		return e.leftEnd, ct.Right
	}
	return e.leftEnd, e.rightEnd
}

func (e *Engine) chooseMediumPlay(seat int, legal []LegalPlay) LegalPlay {
	bestPlay := legal[0]
	bestScore := -1e9
	hand := e.hands[seat]

	for _, lp := range legal {
		t, ok := e.findHandTile(seat, lp.TileID)
		if !ok {
			continue
		}
		score := float64(t.PipSum()) * 3.0
		if t.IsDouble() {
			score += 14.0 + float64(t.A)
		}
		newL, newR := e.simulateEnds(t, lp.Side)
		followUps := 0
		for _, other := range hand {
			if other.ID == t.ID {
				continue
			}
			if tileMatchesEnd(other, newL) || tileMatchesEnd(other, newR) {
				followUps++
			}
		}
		score += float64(followUps) * 2.5
		// Slight tiebreak noise so medium AI varies opening choices naturally.
		score += e.rng.Float64() * 1.5
		if score > bestScore {
			bestScore = score
			bestPlay = lp
		}
	}
	return bestPlay
}

func (e *Engine) chooseHardPlay(seat int, legal []LegalPlay) LegalPlay {
	hand := e.hands[seat]
	if len(hand) == 1 {
		return legal[0]
	}

	// Count how many tiles containing each pip (0..6) are already visible
	// on the chain or in our own hand (max 7 tiles per pip in Double-6).
	knownPipCount := [MaxPip + 1]int{}
	for _, ct := range e.chain {
		knownPipCount[ct.Left]++
		if ct.Right != ct.Left {
			knownPipCount[ct.Right]++
		}
	}
	handPipCount := [MaxPip + 1]int{}
	for _, t := range hand {
		knownPipCount[t.A]++
		handPipCount[t.A]++
		if t.B != t.A {
			knownPipCount[t.B]++
			handPipCount[t.B]++
		}
	}

	nextSeat := (seat + 1) % len(e.seats)
	bestPlay := legal[0]
	bestScore := -1e9

	for _, lp := range legal {
		t, ok := e.findHandTile(seat, lp.TileID)
		if !ok {
			continue
		}
		score := float64(t.PipSum()) * 3.2

		// Unloading doubles early avoids getting stranded with a dead heavy tile.
		if t.IsDouble() {
			score += 12.0 + float64(t.A)*1.8
			if handPipCount[t.A] == 1 {
				// Stranded double (no other tile in our hand shares this pip): top priority!
				score += 11.0
			}
		}

		newL, newR := e.simulateEnds(t, lp.Side)
		remMatchesLeft := 0
		remMatchesRight := 0
		remTotalMatches := 0
		var remPips [MaxPip + 1]bool
		remPipSum := 0
		for _, other := range hand {
			if other.ID == t.ID {
				continue
			}
			remPipSum += other.PipSum()
			remPips[other.A] = true
			remPips[other.B] = true
			ml := tileMatchesEnd(other, newL)
			mr := tileMatchesEnd(other, newR)
			if ml {
				remMatchesLeft++
			}
			if mr {
				remMatchesRight++
			}
			if ml || mr {
				remTotalMatches++
			}
		}

		// Maintain control of at least one end; penalize stranding ourselves.
		if remTotalMatches == 0 {
			score -= 16.0
		} else {
			score += float64(remTotalMatches) * 3.5
			if remMatchesLeft > 0 && remMatchesRight > 0 {
				score += 5.0
			}
		}

		// Reward pip diversity in remaining hand.
		uniquePips := 0
		for p := 0; p <= MaxPip; p++ {
			if remPips[p] {
				uniquePips++
			}
		}
		score += float64(uniquePips) * 1.8

		// Penalize leaving an open double in hand whose pip is nearly exhausted.
		for _, other := range hand {
			if other.ID == t.ID || !other.IsDouble() {
				continue
			}
			if other.A != newL && other.A != newR {
				unknownForPip := 7 - knownPipCount[other.A]
				if unknownForPip <= 1 {
					score -= 7.0
				}
			}
		}

		// Target ends that opponents previously passed/drew on.
		for opp := range e.seats {
			if opp == seat {
				continue
			}
			weight := 5.0
			if opp == nextSeat {
				weight = 9.0
			}
			if newL >= 0 && e.passedPipsBySeat[opp][newL] {
				score += weight
			}
			if newR >= 0 && newR != newL && e.passedPipsBySeat[opp][newR] {
				score += weight
			}
		}

		// If both ends become equal (lock attempt) and we hold strong coverage or low pips.
		if newL == newR && newL >= 0 {
			unknown := 7 - knownPipCount[newL]
			if remMatchesLeft > 0 && unknown <= 2 {
				score += 8.0
			} else if unknown == 0 && remPipSum <= 10 {
				score += 10.0
			}
		}

		if score > bestScore {
			bestScore = score
			bestPlay = lp
		}
	}

	return bestPlay
}
