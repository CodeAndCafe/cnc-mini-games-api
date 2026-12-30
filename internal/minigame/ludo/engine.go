package ludo

import (
	"fmt"
	"strings"
)

// NewGame constructs a deterministic Vietnamese Co Ca Ngua HD match.
func NewGame(cfg NewGameConfig) (*GameState, error) {
	if len(cfg.Players) < MinPlayers || len(cfg.Players) > MaxPlayers {
		return nil, fmt.Errorf("cần từ %d đến %d người chơi", MinPlayers, MaxPlayers)
	}
	mode := cfg.Mode
	if !IsValidMode(mode) {
		mode = ModeClassicVN
	}
	theme := cfg.BoardTheme
	if !IsValidBoardTheme(theme) {
		theme = ThemeRoyalWood
	}
	seed := cfg.Seed
	if seed == 0 {
		seed = 1
	}

	defaultColors := SeatColorsForCount(len(cfg.Players))
	players := make([]PlayerState, len(cfg.Players))
	for i, pc := range cfg.Players {
		col := defaultColors[i]
		if pc.SeatColor == ColorRed || pc.SeatColor == ColorYellow || pc.SeatColor == ColorGreen || pc.SeatColor == ColorBlue {
			col = pc.SeatColor
		}
		elo := pc.CurrentELO
		if elo <= 0 {
			elo = DefaultELO
		}
		diff := pc.BotDifficulty
		if pc.IsBot && !IsValidDifficulty(diff) {
			diff = cfg.BotDifficulty
			if !IsValidDifficulty(diff) {
				diff = AIMedium
			}
		}
		var horses [HorsesCount]HorseState
		for h := 0; h < HorsesCount; h++ {
			horses[h] = HorseState{
				Index:    h,
				Location: LocationStable,
				TrackPos: -1,
				Steps:    -1,
				HomeRank: 0,
			}
		}
		players[i] = PlayerState{
			ID:            pc.ID,
			SeatIndex:     i,
			PlayerType:    pc.PlayerType,
			DisplayName:   pc.DisplayName,
			SeatColor:     col,
			StartCell:     StartCellForColor(col),
			IsBot:         pc.IsBot,
			BotDifficulty: diff,
			Horses:        horses,
			CurrentELO:    elo,
			GamesPlayed:   pc.GamesPlayed,
		}
	}

	return &GameState{
		MatchID:    cfg.MatchID,
		Mode:       mode,
		BoardTheme: theme,
		Phase:      PhaseAwaitingRoll,
		Players:    players,
		Dice:       []int{},
		DiceUsed:   []bool{},
		LegalMoves: []LegalMove{},
		LastEvents: make([]GameEvent, 0, 16),
		seed:       seed,
		rngState:   uint64(seed) ^ 0x9e3779b97f4a7c15,
	}, nil
}

func (g *GameState) nextRand() uint64 {
	x := g.rngState
	if x == 0 {
		x = 0x517cc1b727220a95
	}
	x ^= x << 13
	x ^= x >> 7
	x ^= x << 17
	g.rngState = x
	return x
}

func (g *GameState) rollDie() int {
	return int(g.nextRand()%6) + 1
}

func (g *GameState) emitEvent(ev GameEvent) {
	g.EventSeq++
	ev.Seq = g.EventSeq
	g.LastEvents = append(g.LastEvents, ev)
	if len(g.LastEvents) > MaxEventHistory {
		g.LastEvents = g.LastEvents[len(g.LastEvents)-MaxEventHistory:]
	}
}

func (g *GameState) playerIndex(id string) int {
	for i := range g.Players {
		if g.Players[i].ID == id {
			return i
		}
	}
	return -1
}

// CurrentTurnPlayer returns the player whose turn is currently active, or nil if match ended.
func (g *GameState) CurrentTurnPlayer() *PlayerState {
	if g == nil || g.Phase == PhaseMatchOver || g.CurrentTurnSeat < 0 || g.CurrentTurnSeat >= len(g.Players) {
		return nil
	}
	return &g.Players[g.CurrentTurnSeat]
}

// ApplyAction validates and applies a player's roll, move, pass, emote, or forfeit action.
func (g *GameState) ApplyAction(playerID string, act ActionPayload) error {
	if g == nil {
		return ErrInvalidAction
	}
	idx := g.playerIndex(playerID)
	if idx < 0 {
		return ErrNotYourTurn
	}
	if act.Action == ActionSendEmote {
		emote := strings.TrimSpace(act.EmoteID)
		if emote == "" || len([]rune(emote)) > 24 {
			return ErrInvalidAction
		}
		g.emoteSeq++
		g.LastEmote = &EmoteEvent{Seq: g.emoteSeq, PlayerID: playerID, EmoteID: emote}
		return nil
	}
	if g.Phase == PhaseMatchOver {
		return ErrGameAlreadyOver
	}
	if act.Action == ActionForfeit {
		return g.applyForfeit(idx)
	}
	if idx != g.CurrentTurnSeat {
		return ErrNotYourTurn
	}

	switch act.Action {
	case ActionRoll:
		return g.applyRoll()
	case ActionMove:
		return g.applyMove(act)
	case ActionPass:
		return g.applyPass()
	default:
		return ErrInvalidAction
	}
}

func (g *GameState) applyRoll() error {
	if g.Phase != PhaseAwaitingRoll {
		return ErrInvalidPhase
	}
	p := &g.Players[g.CurrentTurnSeat]
	g.TurnNumber++
	g.BonusTurnEarned = false

	var dice []int
	isDouble := false
	isBonusRoll := false
	detail := ""

	if g.Mode == ModeClassicVN {
		d1, d2 := g.rollDie(), g.rollDie()
		dice = []int{d1, d2}
		g.DiceUsed = []bool{false, false}
		if d1 == d2 {
			isDouble = true
			isBonusRoll = true
			p.DoubleRolls++
			detail = "double"
		} else if (d1 == 1 && d2 == 6) || (d1 == 6 && d2 == 1) {
			isBonusRoll = true
			detail = "one_six"
		}
	} else {
		d1 := g.rollDie()
		dice = []int{d1}
		g.DiceUsed = []bool{false}
		if d1 == 6 {
			isDouble = true
			isBonusRoll = true
			p.DoubleRolls++
			detail = "six_bonus"
		}
	}
	g.Dice = dice

	g.emitEvent(GameEvent{
		Type:       "dice_roll",
		PlayerID:   p.ID,
		SeatColor:  p.SeatColor,
		HorseIndex: -1,
		Dice:       append([]int(nil), dice...),
		Detail:     detail,
	})

	// 3 consecutive doubles (classic_vn) or 3 consecutive 6s (turbo_arcade) -> bust & lose turn!
	if isDouble {
		g.ConsecutiveDoubles++
		if g.ConsecutiveDoubles >= MaxConsecutiveDoubles {
			g.emitEvent(GameEvent{
				Type:       "no_moves",
				PlayerID:   p.ID,
				SeatColor:  p.SeatColor,
				HorseIndex: -1,
				Detail:     "triple_double_bust",
			})
			g.advanceToNextTurn()
			return nil
		}
	} else {
		g.ConsecutiveDoubles = 0
	}

	if isBonusRoll {
		g.BonusTurnEarned = true
	}

	g.Phase = PhaseAwaitingMove
	g.LegalMoves = ComputeLegalMoves(g)
	if len(g.LegalMoves) == 0 {
		g.emitEvent(GameEvent{
			Type:       "no_moves",
			PlayerID:   p.ID,
			SeatColor:  p.SeatColor,
			HorseIndex: -1,
			Detail:     "blocked",
		})
		g.finishCurrentRoll()
	}
	return nil
}

func (g *GameState) resolveLegalMove(act ActionPayload) (LegalMove, bool) {
	if act.MoveID != "" {
		for _, m := range g.LegalMoves {
			if m.ID == act.MoveID {
				return m, true
			}
		}
	}
	if act.HorseIndex != nil {
		hi := *act.HorseIndex
		for _, m := range g.LegalMoves {
			if m.HorseIndex != hi {
				continue
			}
			if act.DieIndex == nil || m.DieIndex == *act.DieIndex {
				return m, true
			}
		}
		if act.DieIndex != nil && *act.DieIndex >= 0 && *act.DieIndex < len(g.Dice) && !g.DiceUsed[*act.DieIndex] {
			wantVal := g.Dice[*act.DieIndex]
			for _, m := range g.LegalMoves {
				if m.HorseIndex == hi && m.ActionType == MoveDie && m.DieValue == wantVal {
					return m, true
				}
			}
		}
	}
	return LegalMove{}, false
}

func (g *GameState) applyMove(act ActionPayload) error {
	if g.Phase != PhaseAwaitingMove {
		return ErrInvalidPhase
	}
	mv, ok := g.resolveLegalMove(act)
	if !ok {
		return ErrInvalidMove
	}

	p := &g.Players[g.CurrentTurnSeat]
	h := &p.Horses[mv.HorseIndex]

	// 1. Mark consumed dice.
	switch mv.ActionType {
	case MoveDeploy, MoveCombined:
		for i := range g.DiceUsed {
			g.DiceUsed[i] = true
		}
	case MoveDie:
		if mv.DieIndex >= 0 && mv.DieIndex < len(g.DiceUsed) {
			g.DiceUsed[mv.DieIndex] = true
		}
	}

	// 2. Apply movement and emit animation event with full step path.
	if mv.ActionType == MoveDeploy {
		h.Location = LocationTrack
		h.Steps = 0
		h.TrackPos = p.StartCell
		h.HomeRank = 0
		h.Shielded = false
		g.emitEvent(GameEvent{
			Type:       "horse_deploy",
			PlayerID:   p.ID,
			SeatColor:  p.SeatColor,
			HorseIndex: mv.HorseIndex,
			Path:       mv.Path,
		})
	} else {
		last := mv.Path[len(mv.Path)-1]
		h.Location = last.Location
		h.TrackPos = last.TrackPos
		h.HomeRank = last.HomeRank
		if h.Location == LocationHome {
			h.Steps = (TrackLength - 1) + h.HomeRank
			h.Shielded = false
		} else {
			h.Steps += mv.DieValue
		}
		g.emitEvent(GameEvent{
			Type:       "horse_hop",
			PlayerID:   p.ID,
			SeatColor:  p.SeatColor,
			HorseIndex: mv.HorseIndex,
			Path:       mv.Path,
		})
	}

	// 3. Resolve exact landing capture ONLY on single-die or spawn-deploy moves (never pass-through, never combined).
	if (mv.ActionType == MoveDie || mv.ActionType == MoveDeploy) && h.Location == LocationTrack {
		g.resolveCaptureAtTrackCell(g.CurrentTurnSeat, mv.HorseIndex, h.TrackPos)
	}

	// 4. Resolve Turbo special tiles (Boost +3 and Lucky Mystery).
	if g.Mode == ModeTurboArcade && h.Location == LocationTrack {
		g.resolveTurboSpecialTile(g.CurrentTurnSeat, mv.HorseIndex)
	}

	// 5. Resolve Vietnamese descending crown locks (6 -> 5 -> 4 -> 3) and victory check.
	// Crowning does NOT grant a bonus turn (extra roll is strictly doubles or 1-6 in classic_vn).
	g.lockCompletedCrowns(g.CurrentTurnSeat, mv.HorseIndex)

	g.recomputePlayerScores()
	if p.HorsesFinished >= HorsesCount {
		g.finishMatchWithWinner(g.CurrentTurnSeat, "all_horses_crowned")
		return nil
	}

	// 6. If unused die remains, recompute legal moves; else conclude roll / grant bonus turn.
	if len(unusedDiceIndices(g.DiceUsed)) > 0 {
		g.LegalMoves = ComputeLegalMoves(g)
		if len(g.LegalMoves) > 0 {
			return nil
		}
	}
	g.finishCurrentRoll()
	return nil
}

func (g *GameState) resolveCaptureAtTrackCell(seatIdx, horseIdx, trackPos int) bool {
	if trackPos < 0 || trackPos >= TrackLength || IsSafeStar(trackPos) {
		return false
	}
	p := &g.Players[seatIdx]
	capturedAny := false
	for pi := range g.Players {
		if pi == seatIdx {
			continue
		}
		opp := &g.Players[pi]
		for hi := range opp.Horses {
			oh := &opp.Horses[hi]
			if oh.Location == LocationTrack && oh.TrackPos == trackPos && !oh.Shielded {
				oh.Location = LocationStable
				oh.TrackPos = -1
				oh.Steps = -1
				oh.HomeRank = 0
				oh.Shielded = false
				p.Captures++
				opp.TimesCaptured++
				g.TotalCaptures++
				capturedAny = true
				g.emitEvent(GameEvent{
					Type:         "horse_capture",
					PlayerID:     p.ID,
					SeatColor:    p.SeatColor,
					HorseIndex:   horseIdx,
					TargetPlayer: opp.ID,
					TargetSeat:   opp.SeatColor,
					TargetHorse:  hi,
					Path:         []StepCoord{{Location: LocationTrack, TrackPos: trackPos}},
				})
			}
		}
	}
	return capturedAny
}

func (g *GameState) advanceHorseBonusSteps(seatIdx, horseIdx, maxExtra int) []StepCoord {
	p := &g.Players[seatIdx]
	h := &p.Horses[horseIdx]
	// Advance up to maxExtra steps without overshooting doorway (55) or jumping over any horse.
	// Stops before own horses or shielded opponents; stops on (and captures) the first unshielded
	// opponent or Safe Star occupant without passing through.
	finalDist := 0
	for d := 1; d <= maxExtra; d++ {
		nextSteps := h.Steps + d
		if nextSteps >= TrackLength {
			break
		}
		cell := (p.StartCell + nextSteps) % TrackLength
		if hasOwnHorseOnTrack(p, cell) {
			break
		}
		opps := opponentHorsesOnTrack(g, seatIdx, cell)
		if len(opps) > 0 {
			if IsSafeStar(cell) {
				finalDist = d
				break
			}
			blocked := false
			for _, o := range opps {
				if o.shielded {
					blocked = true
					break
				}
			}
			if !blocked {
				finalDist = d
			}
			break
		}
		finalDist = d
	}
	if finalDist == 0 {
		return nil
	}
	path := make([]StepCoord, 0, finalDist)
	for s := 1; s <= finalDist; s++ {
		h.Steps++
		h.TrackPos = (p.StartCell + h.Steps) % TrackLength
		path = append(path, StepCoord{Location: LocationTrack, TrackPos: h.TrackPos})
	}
	return path
}

func (g *GameState) resolveTurboSpecialTile(seatIdx, horseIdx int) {
	p := &g.Players[seatIdx]
	h := &p.Horses[horseIdx]
	if h.Location != LocationTrack {
		return
	}
	if IsBoostTile(h.TrackPos) {
		extraPath := g.advanceHorseBonusSteps(seatIdx, horseIdx, 3)
		g.emitEvent(GameEvent{
			Type:       "tile_boost",
			PlayerID:   p.ID,
			SeatColor:  p.SeatColor,
			HorseIndex: horseIdx,
			Path:       extraPath,
			Detail:     "+3",
		})
		if len(extraPath) > 0 && h.Location == LocationTrack {
			g.resolveCaptureAtTrackCell(seatIdx, horseIdx, h.TrackPos)
		}
		return
	}
	if IsLuckyTile(h.TrackPos) {
		effects := [4]string{"bonus_turn", "shield", "boost2", "jackpot"}
		effect := effects[int(g.nextRand()%4)]
		var extraPath []StepCoord
		switch effect {
		case "bonus_turn":
			g.BonusTurnEarned = true
		case "shield":
			h.Shielded = true
		case "boost2":
			extraPath = g.advanceHorseBonusSteps(seatIdx, horseIdx, 2)
		case "jackpot":
			p.BonusScore += 300
		}
		g.emitEvent(GameEvent{
			Type:       "tile_lucky",
			PlayerID:   p.ID,
			SeatColor:  p.SeatColor,
			HorseIndex: horseIdx,
			Path:       extraPath,
			Detail:     effect,
		})
		if len(extraPath) > 0 && h.Location == LocationTrack {
			g.resolveCaptureAtTrackCell(seatIdx, horseIdx, h.TrackPos)
		}
	}
}

func (g *GameState) lockCompletedCrowns(seatIdx, movedHorse int) bool {
	p := &g.Players[seatIdx]
	lockedAny := false
	for {
		target := nextCrownRank(p)
		if target == 0 {
			break
		}
		found := false
		for i := range p.Horses {
			h := &p.Horses[i]
			if h.Location == LocationHome && !h.Locked && h.HomeRank == target {
				h.Locked = true
				p.HorsesFinished++
				lockedAny = true
				found = true
				g.emitEvent(GameEvent{
					Type:       "horse_crown",
					PlayerID:   p.ID,
					SeatColor:  p.SeatColor,
					HorseIndex: i,
					HomeRank:   target,
				})
				break
			}
		}
		if !found {
			break
		}
	}
	_ = movedHorse
	return lockedAny
}

func (g *GameState) applyPass() error {
	if g.Phase != PhaseAwaitingMove {
		return ErrInvalidPhase
	}
	if len(g.LegalMoves) > 0 {
		return ErrInvalidMove
	}
	g.finishCurrentRoll()
	return nil
}

func (g *GameState) applyForfeit(seatIdx int) error {
	p := &g.Players[seatIdx]
	p.Forfeited = true
	for i := range p.Horses {
		if p.Horses[i].Location == LocationTrack && !p.Horses[i].Locked {
			p.Horses[i].Location = LocationStable
			p.Horses[i].TrackPos = -1
			p.Horses[i].Steps = -1
			p.Horses[i].HomeRank = 0
			p.Horses[i].Shielded = false
		}
	}

	active := make([]int, 0, len(g.Players))
	hadHuman := false
	activeHumans := 0
	for i := range g.Players {
		if !g.Players[i].IsBot {
			hadHuman = true
		}
		if !g.Players[i].Forfeited {
			active = append(active, i)
			if !g.Players[i].IsBot {
				activeHumans++
			}
		}
	}
	if len(active) == 1 || (hadHuman && activeHumans == 0 && len(active) > 0) {
		g.recomputePlayerScores()
		bestSeat := active[0]
		for _, idx := range active[1:] {
			a, b := g.Players[idx], g.Players[bestSeat]
			if a.HorsesFinished != b.HorsesFinished {
				if a.HorsesFinished > b.HorsesFinished {
					bestSeat = idx
				}
				continue
			}
			if a.Captures != b.Captures {
				if a.Captures > b.Captures {
					bestSeat = idx
				}
				continue
			}
			if a.Score != b.Score {
				if a.Score > b.Score {
					bestSeat = idx
				}
				continue
			}
			if a.SeatIndex < b.SeatIndex {
				bestSeat = idx
			}
		}
		g.finishMatchWithWinner(bestSeat, "forfeit")
		return nil
	}
	if seatIdx == g.CurrentTurnSeat {
		g.advanceToNextTurn()
	} else if g.Phase == PhaseAwaitingMove {
		g.LegalMoves = ComputeLegalMoves(g)
	}
	return nil
}

func (g *GameState) finishCurrentRoll() {
	if g.TurnNumber >= MaxTurnsCap {
		g.recomputePlayerScores()
		bestSeat := 0
		for i := 1; i < len(g.Players); i++ {
			if g.Players[i].HorsesFinished > g.Players[bestSeat].HorsesFinished ||
				(g.Players[i].HorsesFinished == g.Players[bestSeat].HorsesFinished && g.Players[i].Score > g.Players[bestSeat].Score) {
				bestSeat = i
			}
		}
		g.finishMatchWithWinner(bestSeat, "turn_limit")
		return
	}
	if g.BonusTurnEarned && !g.Players[g.CurrentTurnSeat].Forfeited {
		p := &g.Players[g.CurrentTurnSeat]
		g.BonusTurnEarned = false
		g.Phase = PhaseAwaitingRoll
		g.Dice = []int{}
		g.DiceUsed = []bool{}
		g.LegalMoves = []LegalMove{}
		g.emitEvent(GameEvent{
			Type:       "bonus_turn",
			PlayerID:   p.ID,
			SeatColor:  p.SeatColor,
			HorseIndex: -1,
		})
		return
	}
	g.advanceToNextTurn()
}

func (g *GameState) advanceToNextTurn() {
	g.ConsecutiveDoubles = 0
	g.BonusTurnEarned = false
	g.Dice = []int{}
	g.DiceUsed = []bool{}
	g.LegalMoves = []LegalMove{}
	g.Phase = PhaseAwaitingRoll

	n := len(g.Players)
	for step := 1; step <= n; step++ {
		next := (g.CurrentTurnSeat + step) % n
		if !g.Players[next].Forfeited {
			g.CurrentTurnSeat = next
			return
		}
	}
}

func (g *GameState) finishMatchWithWinner(winnerSeat int, reason string) {
	w := &g.Players[winnerSeat]
	g.WinnerID = w.ID
	g.EndReason = reason
	g.Phase = PhaseMatchOver
	g.LegalMoves = []LegalMove{}
	g.recomputePlayerScores()
	g.FinalStandings = ComputeFinalStandings(g)
	g.emitEvent(GameEvent{
		Type:       "match_win",
		PlayerID:   w.ID,
		SeatColor:  w.SeatColor,
		HorseIndex: -1,
		Detail:     reason,
	})
}

// ProjectForViewer creates a zero-leak wire snapshot omitting seed and rngState.
func (g *GameState) ProjectForViewer(_ string) *ProjectedGameState {
	if g == nil {
		return nil
	}
	players := make([]PlayerState, len(g.Players))
	copy(players, g.Players)
	dice := append([]int(nil), g.Dice...)
	diceUsed := append([]bool(nil), g.DiceUsed...)
	moves := make([]LegalMove, len(g.LegalMoves))
	copy(moves, g.LegalMoves)
	events := make([]GameEvent, len(g.LastEvents))
	copy(events, g.LastEvents)

	var standings []FinalStanding
	if len(g.FinalStandings) > 0 {
		standings = make([]FinalStanding, len(g.FinalStandings))
		copy(standings, g.FinalStandings)
	}
	var lastEmote *EmoteEvent
	if g.LastEmote != nil {
		cp := *g.LastEmote
		lastEmote = &cp
	}
	turnID := ""
	if cur := g.CurrentTurnPlayer(); cur != nil {
		turnID = cur.ID
	}

	return &ProjectedGameState{
		MatchID:            g.MatchID,
		Mode:               g.Mode,
		BoardTheme:         g.BoardTheme,
		Phase:              g.Phase,
		TurnNumber:         g.TurnNumber,
		TotalCaptures:      g.TotalCaptures,
		CurrentTurnSeat:    g.CurrentTurnSeat,
		CurrentTurnID:      turnID,
		Dice:               dice,
		DiceUsed:           diceUsed,
		ConsecutiveDoubles: g.ConsecutiveDoubles,
		BonusTurnEarned:    g.BonusTurnEarned,
		Players:            players,
		LegalMoves:         moves,
		EventSeq:           g.EventSeq,
		LastEvents:         events,
		WinnerID:           g.WinnerID,
		EndReason:          g.EndReason,
		LastEmote:          lastEmote,
		FinalStandings:     standings,
	}
}
