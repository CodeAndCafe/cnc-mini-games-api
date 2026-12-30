package domino

import (
	"fmt"
	"math/rand"
	"strings"
	"time"
)

type Engine struct {
	cfg               Config
	mode              Mode
	targetScore       int
	seats             []SeatConfig
	rng               *rand.Rand
	phase             Phase
	roundNumber       int
	turnSeat          int
	lastRoundWinner   int
	hands             [][]Tile
	boneyard          []Tile
	chain             []ChainTile
	leftEnd           int
	rightEnd          int
	consecutivePasses int
	scores            []int
	lastAction        *LastAction
	roundResult       *RoundResult
	outcome           *MatchOutcome
	timeLeftMs        []int64
	passedPipsBySeat  [][MaxPip + 1]bool
}

func NewEngine(cfg Config, seats []SeatConfig) *Engine {
	seed := cfg.Seed
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	return NewEngineWithSeed(cfg, seats, seed)
}

func NewEngineWithSeed(cfg Config, seats []SeatConfig, seed int64) *Engine {
	normalizedSeats := normalizeSeats(seats, cfg.MaxPlayers)
	n := len(normalizedSeats)
	mode := normalizeMode(cfg)
	target := normalizeTargetScore(cfg.TargetScore)
	cfg.DominoMode = string(mode)
	cfg.Mode = string(mode)
	cfg.TargetScore = target
	cfg.MaxPlayers = n
	cfg.AIDifficulty = normalizeDifficulty(cfg.AIDifficulty)
	if !IsValidTheme(cfg.BoardTheme) {
		cfg.BoardTheme = ThemeMonteCarloEmerald
	}

	e := &Engine{
		cfg:              cfg,
		mode:             mode,
		targetScore:      target,
		seats:            normalizedSeats,
		rng:              rand.New(rand.NewSource(seed)),
		roundNumber:      1,
		lastRoundWinner:  -1,
		scores:           make([]int, n),
		passedPipsBySeat: make([][MaxPip + 1]bool, n),
	}
	if cfg.TimeControlSec > 0 {
		e.timeLeftMs = make([]int64, n)
		baseMs := int64(cfg.TimeControlSec) * 1000
		for i := range e.timeLeftMs {
			e.timeLeftMs[i] = baseMs
		}
	}
	e.dealRound(true)
	return e
}

func normalizeSeats(seats []SeatConfig, maxPlayers int) []SeatConfig {
	n := len(seats)
	if n < MinPlayers {
		if maxPlayers >= MinPlayers && maxPlayers <= MaxPlayers {
			n = maxPlayers
		} else {
			n = MinPlayers
		}
	}
	if n > MaxPlayers {
		n = MaxPlayers
	}
	out := make([]SeatConfig, n)
	for i := 0; i < n; i++ {
		if i < len(seats) {
			out[i] = seats[i]
		}
		out[i].SeatIndex = i
		if out[i].ActorID == "" {
			out[i].ActorID = fmt.Sprintf("seat-%d", i)
		}
		if out[i].DisplayName == "" {
			out[i].DisplayName = fmt.Sprintf("Người chơi %d", i+1)
		}
		if out[i].SeatSide == "" {
			out[i].SeatSide = fmt.Sprintf("p%d", i)
		}
	}
	return out
}

func (e *Engine) dealRound(firstRound bool) {
	deck := shuffleDeck(FullDouble6Deck(), e.rng)
	n := len(e.seats)
	e.hands = make([][]Tile, n)
	idx := 0
	for seat := 0; seat < n; seat++ {
		hand := make([]Tile, TilesPerHand)
		copy(hand, deck[idx:idx+TilesPerHand])
		sortTiles(hand)
		e.hands[seat] = hand
		idx += TilesPerHand
	}
	rem := len(deck) - idx
	e.boneyard = make([]Tile, rem)
	copy(e.boneyard, deck[idx:])

	e.chain = make([]ChainTile, 0, TotalTiles)
	e.leftEnd = -1
	e.rightEnd = -1
	e.consecutivePasses = 0
	e.roundResult = nil
	e.lastAction = nil
	e.phase = PhasePlaying
	e.passedPipsBySeat = make([][MaxPip + 1]bool, n)

	if firstRound || e.lastRoundWinner < 0 || e.lastRoundWinner >= n {
		e.turnSeat = determineStarter(e.hands)
	} else {
		e.turnSeat = e.lastRoundWinner
	}
}

func (e *Engine) Slug() string {
	return GameSlug
}

func (e *Engine) CurrentTurnSeat() int {
	return e.turnSeat
}

func (e *Engine) IsFinished() bool {
	return e.phase == PhaseMatchEnd && e.outcome != nil && e.outcome.Finished
}

func (e *Engine) Outcome() MatchOutcome {
	if e.outcome == nil {
		return MatchOutcome{
			Finished:   false,
			WinnerSeat: -1,
			Scores:     cloneInts(e.scores),
		}
	}
	cp := *e.outcome
	cp.Scores = cloneInts(e.outcome.Scores)
	return cp
}

func (e *Engine) SeatTimeLeftMs(seatIndex int) int64 {
	if seatIndex < 0 || seatIndex >= len(e.timeLeftMs) {
		return 0
	}
	return e.timeLeftMs[seatIndex]
}

func (e *Engine) TickClock(elapsedMs int64) int {
	if e.phase != PhasePlaying || len(e.timeLeftMs) == 0 || elapsedMs <= 0 {
		return -1
	}
	seat := e.turnSeat
	if seat < 0 || seat >= len(e.timeLeftMs) {
		return -1
	}
	e.timeLeftMs[seat] -= elapsedMs
	if e.timeLeftMs[seat] <= 0 {
		e.timeLeftMs[seat] = 0
		_ = e.ForceTimeout(seat)
		return seat
	}
	return -1
}

func (e *Engine) ApplyAction(in ActionInput) error {
	if e.IsFinished() {
		return ErrGameAlreadyOver
	}
	if in.SeatIndex < 0 || in.SeatIndex >= len(e.seats) {
		return ErrInvalidSeat
	}

	switch strings.TrimSpace(strings.ToLower(in.Type)) {
	case "play":
		return e.applyPlay(in)
	case "draw":
		return e.applyDraw(in)
	case "pass":
		return e.applyPass(in)
	case "next_round":
		return e.applyNextRound(in)
	case "resign":
		return e.ForceResign(in.SeatIndex)
	case "claim_timeout":
		return e.applyClaimTimeout(in)
	default:
		return ErrInvalidAction
	}
}

func (e *Engine) applyPlay(in ActionInput) error {
	if e.phase != PhasePlaying {
		return ErrInvalidPhase
	}
	if in.SeatIndex != e.turnSeat {
		return ErrNotYourTurn
	}
	rawTileID, _ := stringPayload(in.Payload, "tileId")
	normID, ok := normalizeTileID(rawTileID)
	if !ok {
		return ErrInvalidMove
	}
	side, _ := stringPayload(in.Payload, "side")
	side = strings.TrimSpace(strings.ToLower(side))
	if len(e.chain) > 0 && side != "left" && side != "right" {
		return ErrInvalidSide
	}
	if len(e.chain) == 0 && side == "" {
		side = "right"
	}
	if len(e.chain) == 0 && side != "left" && side != "right" {
		return ErrInvalidSide
	}

	hand := e.hands[in.SeatIndex]
	tileIdx := -1
	for i, t := range hand {
		if t.ID == normID {
			tileIdx = i
			break
		}
	}
	if tileIdx < 0 {
		return ErrTileNotInHand
	}
	tile := hand[tileIdx]

	var placed ChainTile
	if len(e.chain) == 0 {
		placed = ChainTile{
			ID:           tile.ID,
			Left:         tile.A,
			Right:        tile.B,
			IsDouble:     tile.IsDouble(),
			PlayedBySeat: in.SeatIndex,
		}
		e.chain = append(e.chain, placed)
		e.leftEnd = placed.Left
		e.rightEnd = placed.Right
	} else if side == "left" {
		ct, matched := orientForLeft(tile, e.leftEnd, in.SeatIndex)
		if !matched {
			return ErrInvalidMove
		}
		placed = ct
		e.chain = append([]ChainTile{placed}, e.chain...)
		e.leftEnd = placed.Left
	} else {
		ct, matched := orientForRight(tile, e.rightEnd, in.SeatIndex)
		if !matched {
			return ErrInvalidMove
		}
		placed = ct
		e.chain = append(e.chain, placed)
		e.rightEnd = placed.Right
	}

	e.hands[in.SeatIndex] = append(hand[:tileIdx], hand[tileIdx+1:]...)
	e.consecutivePasses = 0
	e.applyIncrement(in.SeatIndex)

	e.lastAction = &LastAction{
		SeatIndex: in.SeatIndex,
		Type:      "play",
		TileID:    tile.ID,
		Side:      side,
		Message:   fmt.Sprintf("%s đánh quân [%d|%d]", e.seatName(in.SeatIndex), tile.A, tile.B),
	}

	if len(e.hands[in.SeatIndex]) == 0 {
		seatPips := e.allSeatPips()
		points := 0
		for i, p := range seatPips {
			if i != in.SeatIndex {
				points += p
			}
		}
		e.finishRound(in.SeatIndex, "domino", points, seatPips)
		return nil
	}

	e.turnSeat = (e.turnSeat + 1) % len(e.seats)
	return nil
}

func (e *Engine) applyDraw(in ActionInput) error {
	if e.phase != PhasePlaying {
		return ErrInvalidPhase
	}
	if in.SeatIndex != e.turnSeat {
		return ErrNotYourTurn
	}
	if !e.canDrawFor(in.SeatIndex) {
		return ErrCannotDraw
	}

	drawn := e.boneyard[len(e.boneyard)-1]
	e.boneyard = e.boneyard[:len(e.boneyard)-1]
	e.hands[in.SeatIndex] = append(e.hands[in.SeatIndex], drawn)
	sortTiles(e.hands[in.SeatIndex])

	if e.leftEnd >= 0 {
		e.passedPipsBySeat[in.SeatIndex][e.leftEnd] = true
	}
	if e.rightEnd >= 0 {
		e.passedPipsBySeat[in.SeatIndex][e.rightEnd] = true
	}

	e.lastAction = &LastAction{
		SeatIndex: in.SeatIndex,
		Type:      "draw",
		Message:   fmt.Sprintf("%s rút 1 quân từ kho (còn %d)", e.seatName(in.SeatIndex), len(e.boneyard)),
	}
	return nil
}

func (e *Engine) applyPass(in ActionInput) error {
	if e.phase != PhasePlaying {
		return ErrInvalidPhase
	}
	if in.SeatIndex != e.turnSeat {
		return ErrNotYourTurn
	}
	if !e.canPassFor(in.SeatIndex) {
		return ErrCannotPass
	}

	if e.leftEnd >= 0 {
		e.passedPipsBySeat[in.SeatIndex][e.leftEnd] = true
	}
	if e.rightEnd >= 0 {
		e.passedPipsBySeat[in.SeatIndex][e.rightEnd] = true
	}

	e.consecutivePasses++
	e.applyIncrement(in.SeatIndex)
	e.lastAction = &LastAction{
		SeatIndex: in.SeatIndex,
		Type:      "pass",
		Message:   fmt.Sprintf("%s bỏ lượt", e.seatName(in.SeatIndex)),
	}

	if e.consecutivePasses >= len(e.seats) {
		winnerSeat, points, seatPips := resolveBlockedWinner(e.hands)
		e.finishRound(winnerSeat, "blocked", points, seatPips)
		return nil
	}

	e.turnSeat = (e.turnSeat + 1) % len(e.seats)
	return nil
}

func (e *Engine) applyNextRound(in ActionInput) error {
	if e.phase != PhaseRoundEnd {
		return ErrInvalidPhase
	}
	e.roundNumber++
	e.dealRound(false)
	e.lastAction = &LastAction{
		SeatIndex: in.SeatIndex,
		Type:      "next_round",
		Message:   fmt.Sprintf("Bắt đầu ván %d", e.roundNumber),
	}
	return nil
}

func (e *Engine) applyClaimTimeout(in ActionInput) error {
	if e.phase != PhasePlaying || len(e.timeLeftMs) == 0 {
		return ErrNotTimedOut
	}
	for i, ms := range e.timeLeftMs {
		if i != in.SeatIndex && ms <= 0 {
			return e.ForceTimeout(i)
		}
	}
	return ErrNotTimedOut
}

func (e *Engine) ForceResign(seatIndex int) error {
	return e.forceEndByForfeit(seatIndex, "resign")
}

func (e *Engine) ForceTimeout(seatIndex int) error {
	return e.forceEndByForfeit(seatIndex, "timeout")
}

func (e *Engine) forceEndByForfeit(forfeitSeat int, reason string) error {
	if e.IsFinished() {
		return ErrGameAlreadyOver
	}
	if forfeitSeat < 0 || forfeitSeat >= len(e.seats) {
		return ErrInvalidSeat
	}

	seatPips := e.allSeatPips()
	winnerSeat := e.bestRemainingSeat(forfeitSeat, seatPips)
	e.roundResult = &RoundResult{
		WinnerSeat:    winnerSeat,
		Reason:        reason,
		PointsAwarded: 0,
		SeatPips:      seatPips,
	}
	e.phase = PhaseMatchEnd
	e.lastRoundWinner = winnerSeat

	actionMsg := fmt.Sprintf("%s xin thua trận", e.seatName(forfeitSeat))
	summary := fmt.Sprintf("%s thắng vì %s xin thua", e.seatName(winnerSeat), e.seatName(forfeitSeat))
	if reason == "timeout" {
		actionMsg = fmt.Sprintf("%s đã hết giờ", e.seatName(forfeitSeat))
		summary = fmt.Sprintf("%s thắng vì %s hết giờ", e.seatName(winnerSeat), e.seatName(forfeitSeat))
	}
	e.lastAction = &LastAction{
		SeatIndex: forfeitSeat,
		Type:      reason,
		Message:   actionMsg,
	}
	e.outcome = &MatchOutcome{
		Finished:    true,
		WinnerSeat:  winnerSeat,
		WinnerSide:  e.seats[winnerSeat].SeatSide,
		Reason:      reason,
		Scores:      cloneInts(e.scores),
		SummaryText: summary,
	}
	return nil
}

func (e *Engine) bestRemainingSeat(excluded int, seatPips []int) int {
	best := -1
	for i := range e.seats {
		if i == excluded {
			continue
		}
		if best == -1 {
			best = i
			continue
		}
		if e.scores[i] != e.scores[best] {
			if e.scores[i] > e.scores[best] {
				best = i
			}
			continue
		}
		if seatPips[i] < seatPips[best] {
			best = i
		}
	}
	if best == -1 {
		return 0
	}
	return best
}

func (e *Engine) finishRound(winnerSeat int, reason string, points int, seatPips []int) {
	if winnerSeat >= 0 {
		e.scores[winnerSeat] += points
	}
	e.lastRoundWinner = winnerSeat
	e.roundResult = &RoundResult{
		WinnerSeat:    winnerSeat,
		Reason:        reason,
		PointsAwarded: points,
		SeatPips:      seatPips,
	}

	matchDone := false
	if e.targetScore <= 1 {
		matchDone = true
	} else if winnerSeat >= 0 && e.scores[winnerSeat] >= e.targetScore {
		matchDone = true
	}

	if matchDone {
		e.phase = PhaseMatchEnd
		winnerSide := "draw"
		summary := "Ván bài tắc nghẽn và hòa điểm tuyệt đối"
		if winnerSeat >= 0 {
			winnerSide = e.seats[winnerSeat].SeatSide
			if reason == "domino" {
				summary = fmt.Sprintf("%s hết bài và thắng chung cuộc (%d điểm)", e.seatName(winnerSeat), e.scores[winnerSeat])
			} else {
				summary = fmt.Sprintf("%s thắng ván tắc nghẽn và vô địch (%d điểm)", e.seatName(winnerSeat), e.scores[winnerSeat])
			}
		}
		e.outcome = &MatchOutcome{
			Finished:    true,
			WinnerSeat:  winnerSeat,
			WinnerSide:  winnerSide,
			Reason:      reason,
			Scores:      cloneInts(e.scores),
			SummaryText: summary,
		}
		return
	}

	e.phase = PhaseRoundEnd
	if winnerSeat >= 0 {
		e.turnSeat = winnerSeat
	}
}

func (e *Engine) canDrawFor(seat int) bool {
	if e.phase != PhasePlaying || seat != e.turnSeat {
		return false
	}
	if e.mode != ModeDraw || len(e.boneyard) == 0 {
		return false
	}
	return len(legalPlaysForHand(e.hands[seat], len(e.chain), e.leftEnd, e.rightEnd)) == 0
}

func (e *Engine) canPassFor(seat int) bool {
	if e.phase != PhasePlaying || seat != e.turnSeat {
		return false
	}
	if len(legalPlaysForHand(e.hands[seat], len(e.chain), e.leftEnd, e.rightEnd)) > 0 {
		return false
	}
	if e.mode == ModeDraw && len(e.boneyard) > 0 {
		return false
	}
	return true
}

func (e *Engine) applyIncrement(seat int) {
	if len(e.timeLeftMs) == 0 || e.cfg.IncrementSec <= 0 {
		return
	}
	if seat >= 0 && seat < len(e.timeLeftMs) {
		e.timeLeftMs[seat] += int64(e.cfg.IncrementSec) * 1000
	}
}

func (e *Engine) allSeatPips() []int {
	pips := make([]int, len(e.hands))
	for i, h := range e.hands {
		pips[i] = handPipTotal(h)
	}
	return pips
}

func (e *Engine) seatName(seat int) string {
	if seat >= 0 && seat < len(e.seats) {
		return e.seats[seat].DisplayName
	}
	return fmt.Sprintf("Người chơi %d", seat+1)
}

// SnapshotForViewer builds the canonical DominoSnapshot for viewerSeat.
// During "playing", tiles and exact pipTotal of other seats are hidden for anti-cheat.
// At "round_end" and "match_end", all seats reveal their tiles and pip totals.
func (e *Engine) SnapshotForViewer(viewerSeat int) Snapshot {
	revealAll := e.phase != PhasePlaying
	hands := make([]HandView, len(e.hands))
	for i, h := range e.hands {
		hv := HandView{
			SeatIndex: i,
			Count:     len(h),
		}
		if revealAll || i == viewerSeat {
			hv.PipTotal = handPipTotal(h)
			tilesCopy := make([]Tile, len(h))
			copy(tilesCopy, h)
			hv.Tiles = tilesCopy
		}
		hands[i] = hv
	}

	legal := []LegalPlay{}
	canDraw := false
	canPass := false
	if e.phase == PhasePlaying && viewerSeat == e.turnSeat && viewerSeat >= 0 && viewerSeat < len(e.hands) {
		legal = legalPlaysForHand(e.hands[viewerSeat], len(e.chain), e.leftEnd, e.rightEnd)
		canDraw = e.canDrawFor(viewerSeat)
		canPass = e.canPassFor(viewerSeat)
	}

	chainCopy := make([]ChainTile, len(e.chain))
	copy(chainCopy, e.chain)

	var lastActionCopy *LastAction
	if e.lastAction != nil {
		cp := *e.lastAction
		lastActionCopy = &cp
	}

	var roundResCopy *RoundResult
	if e.roundResult != nil {
		cp := *e.roundResult
		cp.SeatPips = cloneInts(e.roundResult.SeatPips)
		roundResCopy = &cp
	}

	var outcomeCopy *MatchOutcome
	if e.outcome != nil {
		cp := *e.outcome
		cp.Scores = cloneInts(e.outcome.Scores)
		outcomeCopy = &cp
	}

	var timeCopy []int64
	if len(e.timeLeftMs) > 0 {
		timeCopy = make([]int64, len(e.timeLeftMs))
		copy(timeCopy, e.timeLeftMs)
	}

	return Snapshot{
		Phase:             e.phase,
		RoundNumber:       e.roundNumber,
		TargetScore:       e.targetScore,
		DominoMode:        e.mode,
		TurnSeat:          e.turnSeat,
		Chain:             chainCopy,
		LeftEnd:           e.leftEnd,
		RightEnd:          e.rightEnd,
		BoneyardCount:     len(e.boneyard),
		Hands:             hands,
		LegalPlays:        legal,
		CanDraw:           canDraw,
		CanPass:           canPass,
		ConsecutivePasses: e.consecutivePasses,
		Scores:            cloneInts(e.scores),
		LastAction:        lastActionCopy,
		RoundResult:       roundResCopy,
		TimeLeftMs:        timeCopy,
		Outcome:           outcomeCopy,
	}
}

func stringPayload(payload map[string]any, key string) (string, bool) {
	if payload == nil {
		return "", false
	}
	v, ok := payload[key]
	if !ok || v == nil {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func cloneInts(src []int) []int {
	if src == nil {
		return []int{}
	}
	out := make([]int, len(src))
	copy(out, src)
	return out
}
