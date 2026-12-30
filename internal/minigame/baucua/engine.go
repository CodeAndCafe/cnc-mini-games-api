package baucua

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// NewGame constructs an initialized deterministic Bau Cua GameState for 2..8 players.
func NewGame(matchID string, mode Mode, seed int64, configs []PlayerConfig) (*GameState, error) {
	if len(configs) < MinPlayers || len(configs) > MaxPlayers {
		return nil, fmt.Errorf("số người chơi Bầu Cua phải từ %d đến %d", MinPlayers, MaxPlayers)
	}
	normMode := ParseMode(string(mode))
	spec := SpecForMode(normMode)
	if seed == 0 {
		seed = time.Now().UnixNano()
	}

	g := &GameState{
		MatchID:     matchID,
		Mode:        normMode,
		Spec:        spec,
		Phase:       PhaseBetting,
		Round:       1,
		TotalRounds: spec.TotalRounds,
		JackpotPot:  spec.StartPot,
		DealerSeat:  -1,
		Players:     make([]PlayerState, len(configs)),
		RollHistory: []RoundRecord{},
		Seed:        seed,
		rngState:    initSplitMix64(uint64(seed)),
	}

	botIdx := 0
	for i, cfg := range configs {
		elo := cfg.CurrentELO
		if elo <= 0 {
			if cfg.IsBot {
				elo = botVirtualELO(cfg.BotDifficulty)
			} else {
				elo = DefaultELO
			}
		}
		style := cfg.BotStyle
		if cfg.IsBot && style == "" {
			style = BotStyles[botIdx%len(BotStyles)]
			botIdx++
		}
		charms := map[CharmType]int{}
		if spec.Charms {
			for _, c := range AllCharms {
				charms[c] = 1
			}
		}
		g.Players[i] = PlayerState{
			ID:            cfg.ID,
			SeatIndex:     i,
			PlayerType:    cfg.PlayerType,
			DisplayName:   cfg.DisplayName,
			Username:      cfg.Username,
			AvatarURL:     cfg.AvatarURL,
			AvatarSeed:    cfg.AvatarSeed,
			IsBot:         cfg.IsBot,
			BotDifficulty: cfg.BotDifficulty,
			BotStyle:      style,
			CurrentELO:    elo,
			Coins:         spec.StartingCoins,
			StartingCoins: spec.StartingCoins,
			Bets:          map[Face]int{},
			CharmsLeft:    charms,
		}
	}

	g.setupRound(1)
	return g, nil
}

func initSplitMix64(seed uint64) uint64 {
	if seed == 0 {
		seed = 0x9e3779b97f4a7c15
	}
	return seed
}

func (g *GameState) nextUint64() uint64 {
	g.rngState += 0x9e3779b97f4a7c15
	z := g.rngState
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (g *GameState) nextIntn(n int) int {
	if n <= 1 {
		return 0
	}
	return int(g.nextUint64() % uint64(n))
}

// EventForRound returns the locked special round event for (mode, round, totalRounds).
func EventForRound(mode Mode, round, totalRounds int) RoundEvent {
	if mode != ModeFestivalChaos {
		return EventNone
	}
	if round == totalRounds {
		return EventSuperFinale
	}
	switch round {
	case 3, 9:
		return EventRedEnvelopeRain
	case 6:
		return EventGoldenDie
	default:
		return EventNone
	}
}

// RedEnvelopeBonusForRound returns the bonus coins for red_envelope_rain rounds.
func RedEnvelopeBonusForRound(round int) int {
	if round == 9 {
		return 200
	}
	if round == 3 {
		return 150
	}
	return 0
}

// MaxBetForModeRound returns the round betting cap (doubled on super_finale).
func MaxBetForModeRound(spec ModeSpec, event RoundEvent) int {
	if event == EventSuperFinale {
		return spec.MaxBetPerRound * 2
	}
	return spec.MaxBetPerRound
}

func (g *GameState) setupRound(round int) {
	g.Round = round
	g.Phase = PhaseBetting
	g.Event = EventForRound(g.Mode, round, g.TotalRounds)
	g.MaxBetForRound = MaxBetForModeRound(g.Spec, g.Event)
	if g.Spec.RotatingDealer && len(g.Players) > 0 {
		g.DealerSeat = (round - 1) % len(g.Players)
	} else {
		g.DealerSeat = -1
	}
	if g.Spec.LuckyMascot {
		g.LuckyMascot = CanonicalFaces[g.nextIntn(len(CanonicalFaces))]
	} else {
		g.LuckyMascot = ""
	}
	for i := range g.Players {
		g.Players[i].Bets = map[Face]int{}
		g.Players[i].Locked = false
		g.Players[i].ActiveCharm = CharmNone
		g.Players[i].CharmFace = ""
	}
}

func (g *GameState) playerIndexByID(actorID string) int {
	for i := range g.Players {
		if g.Players[i].ID == actorID {
			return i
		}
	}
	return -1
}

// PlayerTotalBet returns the sum of stakes placed by p in the current round.
func PlayerTotalBet(p *PlayerState) int {
	total := 0
	for _, v := range p.Bets {
		if v > 0 {
			total += v
		}
	}
	return total
}

// ApplyAction validates and executes one player action on g.
func (g *GameState) ApplyAction(actorID string, action ActionPayload) error {
	idx := g.playerIndexByID(actorID)
	if idx < 0 {
		return ErrNotSeated
	}
	act := ActionType(strings.ToLower(strings.TrimSpace(string(action.Type))))
	if act == ActionSendEmote {
		emote := strings.TrimSpace(action.EmoteID)
		if emote == "" || len([]rune(emote)) > 24 {
			return ErrInvalidAction
		}
		g.emoteSeq++
		g.LastEmote = &EmoteEvent{
			Seq:         g.emoteSeq,
			ActorID:     g.Players[idx].ID,
			DisplayName: g.Players[idx].DisplayName,
			EmoteID:     emote,
			TimestampMs: time.Now().UTC().UnixMilli(),
		}
		return nil
	}

	if g.Phase == PhaseMatchOver {
		return ErrGameAlreadyOver
	}

	switch act {
	case ActionBet:
		return g.applyBet(idx, action.Face, action.Amount)
	case ActionClearBets:
		return g.applyClearBets(idx)
	case ActionRepeatBets:
		return g.applyRepeatBets(idx)
	case ActionUseCharm:
		return g.applyUseCharm(idx, action.Charm, action.Face)
	case ActionLockBets:
		return g.applyLockBets(idx)
	case ActionShakeReveal:
		return g.applyShakeReveal()
	case ActionNextRound:
		return g.applyNextRound()
	default:
		return ErrInvalidAction
	}
}

func (g *GameState) applyBet(idx int, rawFace Face, amount int) error {
	if g.Phase != PhaseBetting {
		return ErrInvalidPhase
	}
	if idx == g.DealerSeat {
		return ErrDealerCannotBet
	}
	p := &g.Players[idx]
	if p.Locked {
		return ErrAlreadyLocked
	}
	face, ok := ParseFace(string(rawFace))
	if !ok {
		return ErrInvalidBet
	}
	if amount <= 0 {
		return ErrInvalidBet
	}
	curTotal := PlayerTotalBet(p)
	capForPlayer := g.MaxBetForRound
	if p.Coins < capForPlayer {
		capForPlayer = p.Coins
	}
	if curTotal+amount > capForPlayer {
		return ErrInvalidBet
	}
	if p.Bets == nil {
		p.Bets = map[Face]int{}
	}
	p.Bets[face] += amount
	return nil
}

func (g *GameState) applyClearBets(idx int) error {
	if g.Phase != PhaseBetting {
		return ErrInvalidPhase
	}
	if idx == g.DealerSeat {
		return ErrDealerCannotBet
	}
	p := &g.Players[idx]
	if p.Locked {
		return ErrAlreadyLocked
	}
	p.Bets = map[Face]int{}
	return nil
}

func (g *GameState) applyRepeatBets(idx int) error {
	if g.Phase != PhaseBetting {
		return ErrInvalidPhase
	}
	if idx == g.DealerSeat {
		return ErrDealerCannotBet
	}
	p := &g.Players[idx]
	if p.Locked {
		return ErrAlreadyLocked
	}
	if len(p.LastRoundBets) == 0 {
		return ErrInvalidBet
	}
	capForPlayer := g.MaxBetForRound
	if p.Coins < capForPlayer {
		capForPlayer = p.Coins
	}
	nextBets := map[Face]int{}
	remaining := capForPlayer
	for _, f := range CanonicalFaces {
		prev := p.LastRoundBets[f]
		if prev <= 0 || remaining <= 0 {
			continue
		}
		put := prev
		if put > remaining {
			put = remaining
		}
		if put > 0 {
			nextBets[f] = put
			remaining -= put
		}
	}
	if len(nextBets) == 0 {
		return ErrInvalidBet
	}
	p.Bets = nextBets
	return nil
}

func (g *GameState) applyUseCharm(idx int, rawCharm CharmType, rawFace Face) error {
	if g.Phase != PhaseBetting {
		return ErrInvalidPhase
	}
	if !g.Spec.Charms {
		return ErrCharmDisabled
	}
	if idx == g.DealerSeat {
		return ErrDealerCannotBet
	}
	p := &g.Players[idx]
	if p.Locked {
		return ErrAlreadyLocked
	}
	charm := CharmType(strings.ToLower(strings.TrimSpace(string(rawCharm))))
	if charm == CharmNone {
		p.ActiveCharm = CharmNone
		p.CharmFace = ""
		return nil
	}
	if !IsValidCharm(charm) {
		return ErrInvalidAction
	}
	if p.CharmsLeft[charm] <= 0 {
		return ErrCharmExhausted
	}
	var chosenFace Face
	if charm == CharmLuckyCharm {
		f, ok := ParseFace(string(rawFace))
		if !ok {
			return ErrInvalidBet
		}
		chosenFace = f
	}
	p.ActiveCharm = charm
	p.CharmFace = chosenFace
	return nil
}

func (g *GameState) applyLockBets(idx int) error {
	if g.Phase != PhaseBetting {
		return ErrInvalidPhase
	}
	g.Players[idx].Locked = true
	return nil
}

// AllHumansLocked reports whether every human player in the room has locked their round bets.
func (g *GameState) AllHumansLocked() bool {
	for i := range g.Players {
		if !g.Players[i].IsBot && !g.Players[i].Locked {
			return false
		}
	}
	return true
}

func (g *GameState) applyShakeReveal() error {
	if g.Phase != PhaseBetting {
		return ErrInvalidPhase
	}
	g.ApplyBotDecisions()
	dice := [3]Face{
		CanonicalFaces[g.nextIntn(len(CanonicalFaces))],
		CanonicalFaces[g.nextIntn(len(CanonicalFaces))],
		CanonicalFaces[g.nextIntn(len(CanonicalFaces))],
	}
	g.SettleRoundWithDice(dice)
	return nil
}

// SettleRoundWithDice executes the locked deterministic Bau Cua settlement formula for dice.
// Exported so unit tests and cross-platform parity tests can verify exact dice outcomes.
func (g *GameState) SettleRoundWithDice(dice [3]Face) {
	isTriple := dice[0] == dice[1] && dice[1] == dice[2]
	hits := make(map[Face]int, 6)
	for _, d := range dice {
		hits[d]++
	}
	if g.Event == EventGoldenDie {
		hits[dice[2]]++
	}

	potBefore := g.JackpotPot
	settlements := make([]PlayerRoundSettlement, len(g.Players))
	tableLostTotal := 0
	tableBaseProfits := 0
	tripleStakeTotal := 0

	for i := range g.Players {
		p := &g.Players[i]
		p.Locked = true
		if i == g.DealerSeat {
			settlements[i] = PlayerRoundSettlement{
				PlayerID:    p.ID,
				DisplayName: p.DisplayName,
				IsDealer:    true,
				CoinsAfter:  p.Coins,
				StreakAfter: p.RoundStreak,
			}
			continue
		}

		// Snapshot bets for repeat_bets in next round.
		if len(p.Bets) > 0 {
			cp := make(map[Face]int, len(p.Bets))
			for f, amt := range p.Bets {
				if amt > 0 {
					cp[f] = amt
				}
			}
			if len(cp) > 0 {
				p.LastRoundBets = cp
			}
		}

		// Determine highest-staked winning face for double_kim_bai (tie-break: CanonicalFaces order).
		highestWinFace := Face("")
		highestWinStake := 0
		for _, f := range CanonicalFaces {
			s := p.Bets[f]
			if s > 0 && hits[f] > 0 && s > highestWinStake {
				highestWinStake = s
				highestWinFace = f
			}
		}

		totalBet := 0
		returned := 0
		lostTotal := 0
		totalPositiveProfit := 0
		wonAnyFace := false
		hitTriple := false

		for _, f := range CanonicalFaces {
			s := p.Bets[f]
			if s <= 0 {
				continue
			}
			totalBet += s
			h := hits[f]
			if h > 0 {
				baseProfit := s * h
				tableBaseProfits += baseProfit
				profit := baseProfit
				if isTriple && f == dice[0] {
					profit += s * 2
					hitTriple = true
					tripleStakeTotal += s
				}
				if g.LuckyMascot == f {
					profit += s
				}
				if p.ActiveCharm == CharmLuckyCharm && p.CharmFace == f {
					profit += s
				}
				if p.ActiveCharm == CharmDoubleKimBai && f == highestWinFace {
					profit *= 2
				}
				if g.Event == EventSuperFinale {
					profit *= 2
				}
				totalPositiveProfit += profit
				returned += s + profit
				wonAnyFace = true
			} else {
				lostTotal += s
			}
		}
		tableLostTotal += lostTotal

		shieldRefund := 0
		if p.ActiveCharm == CharmLuckyShield && lostTotal > 0 {
			shieldRefund = lostTotal / 2
			returned += shieldRefund
		}

		// Hot streak bonus computed on positive round delta (pre-streak).
		streakBonus := 0
		preStreakNet := returned - totalBet
		if preStreakNet > 0 {
			p.RoundStreak++
			if p.RoundStreak > p.BestStreak {
				p.BestStreak = p.RoundStreak
			}
			p.RoundsWon++
			switch {
			case p.RoundStreak >= 4:
				streakBonus = (totalPositiveProfit * 35) / 100
			case p.RoundStreak == 3:
				streakBonus = (totalPositiveProfit * 20) / 100
			case p.RoundStreak == 2:
				streakBonus = (totalPositiveProfit * 10) / 100
			}
			returned += streakBonus
		} else if totalBet > 0 {
			p.RoundStreak = 0
		}

		redEnvBonus := 0
		if g.Event == EventRedEnvelopeRain && wonAnyFace {
			redEnvBonus = RedEnvelopeBonusForRound(g.Round)
			returned += redEnvBonus
		}

		if hitTriple {
			p.TripleHits++
		}

		charmUsed := p.ActiveCharm
		if charmUsed != CharmNone && p.CharmsLeft[charmUsed] > 0 {
			p.CharmsLeft[charmUsed]--
		}

		netDelta := returned - totalBet
		p.Coins += netDelta
		if p.Coins < 0 {
			p.Coins = 0
		}
		p.LastRoundNet = netDelta
		if netDelta > p.BestRoundGain {
			p.BestRoundGain = netDelta
		}

		settlements[i] = PlayerRoundSettlement{
			PlayerID:         p.ID,
			DisplayName:      p.DisplayName,
			IsDealer:         false,
			TotalBet:         totalBet,
			Returned:         returned,
			NetDelta:         netDelta,
			CoinsAfter:       p.Coins,
			CharmUsed:        charmUsed,
			StreakBonus:      streakBonus,
			RedEnvelopeBonus: redEnvBonus,
			ShieldRefund:     shieldRefund,
			TripleHit:        hitTriple,
			StreakAfter:      p.RoundStreak,
		}
	}

	// Progressive Jackpot (festival_chaos).
	jackpotTriggered := false
	if g.Spec.Jackpot {
		if tableLostTotal > 0 {
			rawAdd := int(math.Round(float64(tableLostTotal)*0.10/10.0)) * 10
			if rawAdd < 20 {
				rawAdd = 20
			}
			g.JackpotPot += rawAdd
		}
		if isTriple && tripleStakeTotal > 0 {
			jackpotTriggered = true
			potToSplit := g.JackpotPot
			distributed := 0
			topWinnerIdx := -1
			topWinnerStake := -1
			for i := range g.Players {
				if i == g.DealerSeat {
					continue
				}
				st := g.Players[i].Bets[dice[0]]
				if st <= 0 {
					continue
				}
				share := (potToSplit * st) / tripleStakeTotal
				if st > topWinnerStake {
					topWinnerStake = st
					topWinnerIdx = i
				}
				g.Players[i].Coins += share
				g.Players[i].JackpotsWon++
				g.Players[i].LastRoundNet += share
				if g.Players[i].LastRoundNet > g.Players[i].BestRoundGain {
					g.Players[i].BestRoundGain = g.Players[i].LastRoundNet
				}
				settlements[i].JackpotShare = share
				settlements[i].Returned += share
				settlements[i].NetDelta += share
				settlements[i].CoinsAfter = g.Players[i].Coins
				distributed += share
			}
			if rem := potToSplit - distributed; rem > 0 && topWinnerIdx >= 0 {
				g.Players[topWinnerIdx].Coins += rem
				g.Players[topWinnerIdx].LastRoundNet += rem
				if g.Players[topWinnerIdx].LastRoundNet > g.Players[topWinnerIdx].BestRoundGain {
					g.Players[topWinnerIdx].BestRoundGain = g.Players[topWinnerIdx].LastRoundNet
				}
				settlements[topWinnerIdx].JackpotShare += rem
				settlements[topWinnerIdx].Returned += rem
				settlements[topWinnerIdx].NetDelta += rem
				settlements[topWinnerIdx].CoinsAfter = g.Players[topWinnerIdx].Coins
			}
			g.JackpotPot = g.Spec.StartPot
		}
	}

	// Rotating Dealer settlement (dealer_duel).
	if g.Spec.RotatingDealer && g.DealerSeat >= 0 && g.DealerSeat < len(g.Players) {
		dealer := &g.Players[g.DealerSeat]
		dealerDelta := tableLostTotal - tableBaseProfits
		if dealerDelta > 0 {
			dealerDelta += 100
			dealer.DealerWins++
			dealer.RoundsWon++
			dealer.RoundStreak++
			if dealer.RoundStreak > dealer.BestStreak {
				dealer.BestStreak = dealer.RoundStreak
			}
		} else if dealerDelta < 0 {
			dealer.RoundStreak = 0
		}
		dealer.Coins += dealerDelta
		if dealer.Coins < 0 {
			dealer.Coins = 0
		}
		dealer.LastRoundNet = dealerDelta
		if dealerDelta > dealer.BestRoundGain {
			dealer.BestRoundGain = dealerDelta
		}
		settlements[g.DealerSeat].NetDelta = dealerDelta
		settlements[g.DealerSeat].Returned = dealerDelta
		settlements[g.DealerSeat].CoinsAfter = dealer.Coins
		settlements[g.DealerSeat].StreakAfter = dealer.RoundStreak
	}

	g.CurrentDice = dice
	g.HasRolled = true
	rec := RoundRecord{
		Round:            g.Round,
		Dice:             dice,
		IsTriple:         isTriple,
		LuckyMascot:      g.LuckyMascot,
		Event:            g.Event,
		DealerSeat:       g.DealerSeat,
		JackpotPotBefore: potBefore,
		JackpotPotAfter:  g.JackpotPot,
		JackpotTriggered: jackpotTriggered,
		Settlements:      settlements,
	}
	g.LastRound = &rec
	g.RollHistory = append(g.RollHistory, rec)
	if len(g.RollHistory) > MaxHistory {
		g.RollHistory = g.RollHistory[len(g.RollHistory)-MaxHistory:]
	}

	if g.Round >= g.TotalRounds {
		g.Phase = PhaseMatchOver
		g.FinalStandings = ComputeFinalStandings(g)
		if len(g.FinalStandings) > 0 {
			g.WinnerID = g.FinalStandings[0].PlayerID
		}
		return
	}
	g.Phase = PhaseReveal
}

func (g *GameState) applyNextRound() error {
	if g.Phase != PhaseReveal {
		return ErrInvalidPhase
	}
	// Rescue Stipend ("Phat Loc Cuu Tro") before advancing to next round so nobody soft-locks.
	for i := range g.Players {
		if g.Players[i].Coins < RescueMin {
			g.Players[i].Coins += RescueAmount
			g.Players[i].RescuesUsed++
		}
	}
	g.setupRound(g.Round + 1)
	return nil
}
