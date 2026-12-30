package skygarden

import (
	"fmt"
	"math"
	"sort"
)

// RoomPhase identifies the lifecycle state of a competitive or co-op Sky Garden match.
type RoomPhase string

const (
	RoomPhasePlaying  RoomPhase = "playing"
	RoomPhaseFinished RoomPhase = "finished"
)

// RoomPlayerConfig initializes one seat in a Sky Garden online/solo room match.
type RoomPlayerConfig struct {
	ID            string
	SeatIndex     int
	PlayerType    PlayerType
	DisplayName   string
	Username      string
	AvatarURL     string
	AvatarSeed    string
	IsBot         bool
	BotDifficulty AIDifficulty
	CurrentELO    int
}

// RoomPlayerState holds one participant's match state and personal match GardenState.
type RoomPlayerState struct {
	ID            string       `json:"id"`
	SeatIndex     int          `json:"seatIndex"`
	PlayerType    PlayerType   `json:"playerType"`
	DisplayName   string       `json:"displayName"`
	Username      string       `json:"username,omitempty"`
	AvatarURL     string       `json:"avatarUrl,omitempty"`
	AvatarSeed    string       `json:"avatarSeed,omitempty"`
	IsBot         bool         `json:"isBot"`
	BotDifficulty AIDifficulty `json:"botDifficulty,omitempty"`
	EloBefore     int          `json:"eloBefore"`
	Garden        *GardenState `json:"garden"`
}

// RoomEvent records a structured event feed entry inside a multiplayer Sky Garden match.
type RoomEvent struct {
	Seq       int64  `json:"seq"`
	Type      string `json:"type"`
	ActorID   string `json:"actorId,omitempty"`
	MessageVi string `json:"messageVi"`
	Timestamp int64  `json:"timestamp"`
}

// FinalStanding is the authoritative end-of-match ranking row for one Sky Garden room player.
type FinalStanding struct {
	PlayerID         string     `json:"playerId"`
	PlayerType       PlayerType `json:"playerType"`
	DisplayName      string     `json:"displayName"`
	SeatIndex        int        `json:"seatIndex"`
	IsBot            bool       `json:"isBot"`
	Placement        int        `json:"placement"`
	ProsperityScore  int        `json:"prosperityScore"`
	Gold             int        `json:"gold"`
	Level            int        `json:"level"`
	TotalHarvests    int        `json:"totalHarvests"`
	RareHarvests     int        `json:"rareHarvests"`
	HybridsBred      int        `json:"hybridsBred"`
	ProductsCrafted  int        `json:"productsCrafted"`
	AirshipsLaunched int        `json:"airshipsLaunched"`
	EloBefore        int        `json:"eloBefore"`
	EloAfter         int        `json:"eloAfter"`
	EloDelta         int        `json:"eloDelta"`
}

// RoomGameState holds the complete authoritative state of a Harvest Festival,
// Co-op Beanstalk, or online Zen Garden room match.
type RoomGameState struct {
	MatchID          string            `json:"matchId"`
	Mode             Mode              `json:"mode"`
	Phase            RoomPhase         `json:"phase"`
	StartedAtSec     int64             `json:"startedAtSec"`
	EndsAtSec        int64             `json:"endsAtSec"`
	LastTickSec      int64             `json:"lastTickSec"`
	MatchDurationSec int               `json:"matchDurationSec"`
	CoopGoalScore    int               `json:"coopGoalScore,omitempty"`
	CoopTotalScore   int               `json:"coopTotalScore,omitempty"`
	CoopCleared      bool              `json:"coopCleared,omitempty"`
	Players          []RoomPlayerState `json:"players"`
	WinnerID         string            `json:"winnerId,omitempty"`
	EndReason        string            `json:"endReason,omitempty"`
	FinalStandings   []FinalStanding   `json:"finalStandings,omitempty"`
	Events           []RoomEvent       `json:"events"`
	EventSeq         int64             `json:"eventSeq"`
}

// NewRoomGame initializes a server-authoritative Sky Garden match for 2-4 players.
func NewRoomGame(matchID string, mode Mode, players []RoomPlayerConfig, durationSec int, nowSec int64) (*RoomGameState, error) {
	if !IsValidMode(mode) {
		mode = ModeHarvestFestival
	}
	if len(players) < MinRoomPlayers || len(players) > MaxRoomPlayers {
		return nil, fmt.Errorf("số người chơi phải từ %d đến %d", MinRoomPlayers, MaxRoomPlayers)
	}
	if durationSec <= 0 {
		durationSec = DefaultMatchSec
	}

	seats := make([]RoomPlayerState, len(players))
	for i, cfg := range players {
		elo := cfg.CurrentELO
		if elo <= 0 {
			elo = DefaultELO
		}
		seed := SeedFromString(fmt.Sprintf("%s:%s:%d", matchID, cfg.ID, i))
		g := NewGarden(cfg.ID, cfg.DisplayName, mode, seed, nowSec)
		seats[i] = RoomPlayerState{
			ID:            cfg.ID,
			SeatIndex:     i,
			PlayerType:    cfg.PlayerType,
			DisplayName:   cfg.DisplayName,
			Username:      cfg.Username,
			AvatarURL:     cfg.AvatarURL,
			AvatarSeed:    cfg.AvatarSeed,
			IsBot:         cfg.IsBot,
			BotDifficulty: cfg.BotDifficulty,
			EloBefore:     elo,
			Garden:        g,
		}
	}

	goal := 0
	if mode == ModeCoopBeanstalk {
		goal = CoopGoalScore * len(players) / 2
	}

	rg := &RoomGameState{
		MatchID:          matchID,
		Mode:             mode,
		Phase:            RoomPhasePlaying,
		StartedAtSec:     nowSec,
		EndsAtSec:        nowSec + int64(durationSec),
		LastTickSec:      nowSec,
		MatchDurationSec: durationSec,
		CoopGoalScore:    goal,
		Players:          seats,
		Events:           []RoomEvent{},
	}
	rg.recomputeCoopTotal()
	rg.appendEvent("match_started", "", fmt.Sprintf("Ván Vườn Mây (%s) đã bắt đầu!", mode), nowSec)
	return rg, nil
}

func (rg *RoomGameState) appendEvent(typ, actorID, msg string, ts int64) {
	rg.EventSeq++
	rg.Events = append(rg.Events, RoomEvent{
		Seq:       rg.EventSeq,
		Type:      typ,
		ActorID:   actorID,
		MessageVi: msg,
		Timestamp: ts,
	})
	if len(rg.Events) > MaxRoomEvents {
		rg.Events = rg.Events[len(rg.Events)-MaxRoomEvents:]
	}
}

func (rg *RoomGameState) findSeat(playerID string) *RoomPlayerState {
	for i := range rg.Players {
		if rg.Players[i].ID == playerID {
			return &rg.Players[i]
		}
	}
	return nil
}

func (rg *RoomGameState) recomputeCoopTotal() {
	if rg.Mode != ModeCoopBeanstalk {
		return
	}
	total := 0
	for i := range rg.Players {
		if rg.Players[i].Garden != nil {
			total += rg.Players[i].Garden.ProsperityScore
		}
	}
	rg.CoopTotalScore = total
}

// Tick advances all room gardens to nowSec, runs lightweight AI bot steps, and finishes the match on timer or Co-op goal.
func (rg *RoomGameState) Tick(nowSec int64) bool {
	if rg == nil || rg.Phase == RoomPhaseFinished {
		return false
	}
	if nowSec < rg.LastTickSec {
		nowSec = rg.LastTickSec
	}
	effectiveNow := nowSec
	if rg.Mode != ModeZenGarden && effectiveNow > rg.EndsAtSec {
		effectiveNow = rg.EndsAtSec
	}

	for i := range rg.Players {
		AdvanceGarden(rg.Players[i].Garden, rg.Players[i].Garden.LastTickSec, effectiveNow)
	}
	rg.stepBots(effectiveNow)
	rg.LastTickSec = effectiveNow
	rg.recomputeCoopTotal()

	if rg.Mode == ModeCoopBeanstalk && rg.CoopGoalScore > 0 && rg.CoopTotalScore >= rg.CoopGoalScore {
		rg.CoopCleared = true
		rg.Finish("coop_goal_reached", effectiveNow)
		return true
	}
	if rg.Mode != ModeZenGarden && nowSec >= rg.EndsAtSec {
		rg.Finish("time_up", effectiveNow)
		return true
	}
	return false
}

// ApplyRoomAction applies a player's GardenActionPayload (or "finish_match" / "visit_interact") inside the room.
func (rg *RoomGameState) ApplyRoomAction(actorID string, payload GardenActionPayload, nowSec int64) (GardenActionResult, error) {
	if rg == nil || rg.Phase == RoomPhaseFinished {
		return GardenActionResult{}, ErrMatchFinished
	}
	rg.Tick(nowSec)
	if rg.Phase == RoomPhaseFinished {
		return GardenActionResult{}, ErrMatchFinished
	}
	seat := rg.findSeat(actorID)
	if seat == nil || seat.Garden == nil {
		return GardenActionResult{}, ErrInvalidAction
	}

	if payload.Type == "finish_match" {
		rg.Finish("player_finished", nowSec)
		return GardenActionResult{ActionType: "finish_match", Success: true, MessageVi: "Đã kết thúc phiên Vườn Mây"}, nil
	}

	res, err := ApplyAction(seat.Garden, payload, nowSec)
	if err != nil {
		return GardenActionResult{}, err
	}
	rg.appendEvent(res.ActionType, actorID, fmt.Sprintf("%s: %s", seat.DisplayName, res.MessageVi), nowSec)
	rg.recomputeCoopTotal()
	if rg.Mode == ModeCoopBeanstalk && rg.CoopGoalScore > 0 && rg.CoopTotalScore >= rg.CoopGoalScore {
		rg.CoopCleared = true
		rg.Finish("coop_goal_reached", nowSec)
	}
	return res, nil
}

func (rg *RoomGameState) stepBots(nowSec int64) {
	for i := range rg.Players {
		seat := &rg.Players[i]
		if !seat.IsBot || seat.Garden == nil {
			continue
		}
		g := seat.Garden
		budget := 2
		if seat.BotDifficulty == AIHard {
			budget = 4
		} else if seat.BotDifficulty == AIEasy {
			budget = 1
		}
		for step := 0; step < budget; step++ {
			if !botActOnce(g, nowSec) {
				break
			}
		}
	}
}

func botActOnce(g *GardenState, nowSec int64) bool {
	unlocked := g.UnlockedTiers * PlotsPerTier
	// 1. Harvest ripe plots.
	for i := 0; i < unlocked; i++ {
		if g.Plots[i].PlantID != "" && g.Plots[i].Progress >= ProgressMax {
			idx := i
			if _, err := ApplyAction(g, GardenActionPayload{Type: "harvest", PlotIndex: &idx}, nowSec); err == nil {
				return true
			}
		}
	}
	// 2. Clear pests.
	for i := 0; i < unlocked; i++ {
		if g.Plots[i].Pest != PestNone {
			idx := i
			if _, err := ApplyAction(g, GardenActionPayload{Type: "clear_pest", PlotIndex: &idx}, nowSec); err == nil {
				return true
			}
		}
	}
	// 3. Fulfill any ready airship crate.
	for i, c := range g.Airship.Crates {
		if c.Fulfilled {
			continue
		}
		have := g.Crops[c.ItemID]
		if c.ItemKind == "product" {
			have = g.Products[c.ItemID]
		}
		if have >= c.Quantity {
			ci := i
			if _, err := ApplyAction(g, GardenActionPayload{Type: "fulfill_airship", CrateIndex: &ci}, nowSec); err == nil {
				return true
			}
		}
	}
	// 4. Plant empty potted slots.
	for i := 0; i < unlocked; i++ {
		if g.Plots[i].PotID != "" && g.Plots[i].PlantID == "" {
			idx := i
			plantID := "sunflower"
			if g.Seeds["sun_rose"] > 0 {
				plantID = "sun_rose"
			} else if g.Seeds["dew_fern"] > 0 {
				plantID = "dew_fern"
			}
			if _, err := ApplyAction(g, GardenActionPayload{Type: "plant", PlotIndex: &idx, PlantID: plantID}, nowSec); err == nil {
				return true
			}
		}
	}
	// 5. Water unwatered planted slots.
	for i := 0; i < unlocked; i++ {
		if g.Plots[i].PlantID != "" && !g.Plots[i].Watered && g.Plots[i].Progress < ProgressMax {
			idx := i
			if _, err := ApplyAction(g, GardenActionPayload{Type: "water", PlotIndex: &idx}, nowSec); err == nil {
				return true
			}
		}
	}
	// 6. Sell excess crops for gold.
	for id, cnt := range g.Crops {
		if cnt >= 4 {
			if _, err := ApplyAction(g, GardenActionPayload{Type: "sell_market", ItemID: id, ItemKind: "crop", Quantity: cnt - 2}, nowSec); err == nil {
				return true
			}
		}
	}
	return false
}

// Finish finalizes the room match, computes deterministic standings and pairwise ELO deltas.
func (rg *RoomGameState) Finish(reason string, nowSec int64) {
	if rg == nil || rg.Phase == RoomPhaseFinished {
		return
	}
	rg.Phase = RoomPhaseFinished
	rg.EndReason = reason
	rg.recomputeCoopTotal()

	rows := make([]FinalStanding, len(rg.Players))
	for i, seat := range rg.Players {
		g := seat.Garden
		rows[i] = FinalStanding{
			PlayerID:         seat.ID,
			PlayerType:       seat.PlayerType,
			DisplayName:      seat.DisplayName,
			SeatIndex:        seat.SeatIndex,
			IsBot:            seat.IsBot,
			ProsperityScore:  g.ProsperityScore,
			Gold:             g.Gold,
			Level:            g.Level,
			TotalHarvests:    g.Stats.TotalHarvests,
			RareHarvests:     g.Stats.RareHarvests,
			HybridsBred:      g.Stats.HybridsBred,
			ProductsCrafted:  g.Stats.ProductsCrafted,
			AirshipsLaunched: g.Stats.AirshipsLaunched,
			EloBefore:        seat.EloBefore,
			EloAfter:         seat.EloBefore,
		}
	}

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].ProsperityScore != rows[j].ProsperityScore {
			return rows[i].ProsperityScore > rows[j].ProsperityScore
		}
		if rows[i].Gold != rows[j].Gold {
			return rows[i].Gold > rows[j].Gold
		}
		if rows[i].TotalHarvests != rows[j].TotalHarvests {
			return rows[i].TotalHarvests > rows[j].TotalHarvests
		}
		return rows[i].SeatIndex < rows[j].SeatIndex
	})

	for i := range rows {
		rows[i].Placement = i + 1
	}

	// Pairwise multi-player ELO deltas for human seats (bots always 0).
	n := len(rows)
	for i := range rows {
		if rows[i].IsBot {
			rows[i].EloDelta = 0
			rows[i].EloAfter = rows[i].EloBefore
			continue
		}
		if rg.Mode == ModeCoopBeanstalk {
			delta := -8
			if rg.CoopCleared {
				delta = 18
			}
			rows[i].EloDelta = delta
			rows[i].EloAfter = clampELO(rows[i].EloBefore + delta)
			continue
		}
		var deltaSum float64
		for j := range rows {
			if i == j {
				continue
			}
			expected := 1.0 / (1.0 + math.Pow(10.0, float64(rows[j].EloBefore-rows[i].EloBefore)/400.0))
			actual := 0.5
			if rows[i].Placement < rows[j].Placement {
				actual = 1.0
			} else if rows[i].Placement > rows[j].Placement {
				actual = 0.0
			}
			deltaSum += actual - expected
		}
		delta := int(math.Round(28.0 * deltaSum / float64(n-1)))
		if delta > MaxEloDelta {
			delta = MaxEloDelta
		}
		if delta < -MaxEloDelta {
			delta = -MaxEloDelta
		}
		rows[i].EloDelta = delta
		rows[i].EloAfter = clampELO(rows[i].EloBefore + delta)
	}

	rg.FinalStandings = rows
	if len(rows) > 0 {
		rg.WinnerID = rows[0].PlayerID
		rg.appendEvent("match_finished", rows[0].PlayerID, fmt.Sprintf("%s giành chiến thắng với %d điểm Thịnh Vượng!", rows[0].DisplayName, rows[0].ProsperityScore), nowSec)
	}
}

// ComputeSoloELODelta computes deterministic bounded solo ELO updates.
func ComputeSoloELODelta(mode Mode, prosperityScore int, won bool, eloBefore int) (eloAfter, eloDelta int) {
	if eloBefore <= 0 {
		eloBefore = DefaultELO
	}
	target := 1200
	switch mode {
	case ModeHarvestFestival:
		target = 1300
	case ModeCoopBeanstalk:
		target = 1350
	}
	expected := 1.0 / (1.0 + math.Pow(10.0, float64(target-eloBefore)/400.0))
	actual := 0.25
	if won || prosperityScore >= 1500 {
		actual = 1.0
	} else if prosperityScore >= 900 {
		actual = 0.65
	}
	delta := int(math.Round(24.0 * (actual - expected)))
	if delta > MaxEloDelta {
		delta = MaxEloDelta
	}
	if delta < -MaxEloDelta {
		delta = -MaxEloDelta
	}
	after := clampELO(eloBefore + delta)
	return after, after - eloBefore
}

func clampELO(v int) int {
	if v < MinELO {
		return MinELO
	}
	return v
}

// Clone returns a deep copy of RoomGameState safe for JSON projection.
func (rg *RoomGameState) Clone() *RoomGameState {
	if rg == nil {
		return nil
	}
	cp := *rg
	cp.Players = make([]RoomPlayerState, len(rg.Players))
	for i, p := range rg.Players {
		pc := p
		pc.Garden = p.Garden.Clone()
		cp.Players[i] = pc
	}
	if len(rg.FinalStandings) > 0 {
		cp.FinalStandings = make([]FinalStanding, len(rg.FinalStandings))
		copy(cp.FinalStandings, rg.FinalStandings)
	}
	if len(rg.Events) > 0 {
		cp.Events = make([]RoomEvent, len(rg.Events))
		copy(cp.Events, rg.Events)
	}
	return &cp
}
