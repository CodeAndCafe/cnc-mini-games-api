package minigamehandler

import (
	"fmt"
	"strings"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/boardgame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/chess"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/domino"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/weiqi"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/xiangqi"
)

func boardGameTitleVi(slug boardgame.GameSlug) string {
	switch slug {
	case boardgame.GameChess:
		return "Cờ Vua"
	case boardgame.GameXiangqi:
		return "Cờ Tướng"
	case boardgame.GameDomino:
		return "Cờ Domino"
	case boardgame.GameGo:
		return "Cờ Vây"
	default:
		return "Cờ Bàn"
	}
}

func boardNotFoundMsg(slug boardgame.GameSlug) string {
	return fmt.Sprintf("Không tìm thấy phòng chơi %s", boardGameTitleVi(slug))
}

func boardSeatSide(slug boardgame.GameSlug, seatIdx int) string {
	switch slug {
	case boardgame.GameChess:
		if seatIdx == 0 {
			return "white"
		}
		return "black"
	case boardgame.GameXiangqi:
		if seatIdx == 0 {
			return "red"
		}
		return "black"
	case boardgame.GameGo:
		if seatIdx == 0 {
			return "black"
		}
		return "white"
	case boardgame.GameDomino:
		return fmt.Sprintf("p%d", seatIdx)
	default:
		return fmt.Sprintf("p%d", seatIdx)
	}
}

func boardMaxPlayersBounds(slug boardgame.GameSlug) (int, int) {
	if slug == boardgame.GameDomino {
		return 2, 4
	}
	return 2, 2
}

func normalizeBoardConfig(slug boardgame.GameSlug, cfg boardgame.MatchConfig) boardgame.MatchConfig {
	def := boardgame.DefaultConfig(slug)
	cfg.AIDifficulty = boardgame.ParseDifficulty(string(cfg.AIDifficulty), def.AIDifficulty)

	minP, maxP := boardMaxPlayersBounds(slug)
	if cfg.MaxPlayers < minP {
		cfg.MaxPlayers = def.MaxPlayers
	}
	if cfg.MaxPlayers > maxP {
		cfg.MaxPlayers = maxP
	}

	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	theme := strings.ToLower(strings.TrimSpace(cfg.BoardTheme))

	switch slug {
	case boardgame.GameChess:
		switch mode {
		case "blitz":
			cfg.Mode = "blitz"
			if cfg.TimeControlSec == 0 {
				cfg.TimeControlSec, cfg.IncrementSec = 180, 2
			}
		case "classical":
			cfg.Mode = "classical"
			if cfg.TimeControlSec == 0 {
				cfg.TimeControlSec, cfg.IncrementSec = 900, 10
			}
		case "unlimited":
			cfg.Mode = "unlimited"
			cfg.TimeControlSec, cfg.IncrementSec = 0, 0
		default:
			cfg.Mode = "rapid"
			if cfg.TimeControlSec == 0 {
				cfg.TimeControlSec, cfg.IncrementSec = 600, 5
			}
		}
		switch theme {
		case "royal_walnut", "emerald_salon":
			cfg.BoardTheme = theme
		default:
			cfg.BoardTheme = "obsidian_marble"
		}

	case boardgame.GameXiangqi:
		switch mode {
		case "blitz":
			cfg.Mode = "blitz"
			if cfg.TimeControlSec == 0 {
				cfg.TimeControlSec, cfg.IncrementSec = 300, 3
			}
		case "classical":
			cfg.Mode = "classical"
			if cfg.TimeControlSec == 0 {
				cfg.TimeControlSec, cfg.IncrementSec = 900, 10
			}
		case "unlimited":
			cfg.Mode = "unlimited"
			cfg.TimeControlSec, cfg.IncrementSec = 0, 0
		default:
			cfg.Mode = "rapid"
			if cfg.TimeControlSec == 0 {
				cfg.TimeControlSec, cfg.IncrementSec = 600, 5
			}
		}
		switch theme {
		case "obsidian_jade", "alabaster_gold":
			cfg.BoardTheme = theme
		default:
			cfg.BoardTheme = "imperial_rosewood"
		}

	case boardgame.GameDomino:
		dm := strings.ToLower(strings.TrimSpace(cfg.DominoMode))
		if dm == "" {
			dm = mode
		}
		if dm == "block" {
			cfg.DominoMode = "block"
			cfg.Mode = "block"
		} else {
			cfg.DominoMode = "draw"
			cfg.Mode = "draw"
		}
		switch cfg.TargetScore {
		case 1, 50, 100:
		default:
			cfg.TargetScore = 100
		}
		switch theme {
		case "obsidian_velvet", "ivory_walnut":
			cfg.BoardTheme = theme
		default:
			cfg.BoardTheme = "monte_carlo_emerald"
		}
		cfg.TimeControlSec, cfg.IncrementSec = 0, 0

	case boardgame.GameGo:
		if cfg.BoardSize == 0 {
			switch mode {
			case "go_13", "13", "13x13":
				cfg.BoardSize = 13
			case "go_19", "19", "19x19":
				cfg.BoardSize = 19
			default:
				cfg.BoardSize = 9
			}
		}
		switch cfg.BoardSize {
		case 13:
			cfg.Mode = "go_13"
			if cfg.Komi <= 0 {
				cfg.Komi = 6.5
			}
		case 19:
			cfg.Mode = "go_19"
			if cfg.Komi <= 0 {
				cfg.Komi = 7.5
			}
		default:
			cfg.BoardSize = 9
			cfg.Mode = "go_9"
			if cfg.Komi <= 0 {
				cfg.Komi = 6.5
			}
		}
		if cfg.TimeControlSec < 0 {
			cfg.TimeControlSec = 600
		}
		switch theme {
		case "obsidian_zen", "celadon_mist":
			cfg.BoardTheme = theme
		default:
			cfg.BoardTheme = "kyoto_hinoki"
		}
	}

	return cfg
}

type dominoEngineAdapter struct {
	eng *domino.Engine
}

func (a *dominoEngineAdapter) Slug() boardgame.GameSlug { return boardgame.GameDomino }
func (a *dominoEngineAdapter) CurrentTurnSeat() int     { return a.eng.CurrentTurnSeat() }
func (a *dominoEngineAdapter) IsFinished() bool         { return a.eng.IsFinished() }
func (a *dominoEngineAdapter) Outcome() boardgame.MatchOutcome {
	o := a.eng.Outcome()
	return boardgame.MatchOutcome{
		Finished:    o.Finished,
		WinnerSeat:  o.WinnerSeat,
		WinnerSide:  o.WinnerSide,
		Reason:      o.Reason,
		Scores:      append([]int(nil), o.Scores...),
		SummaryText: o.SummaryText,
	}
}
func (a *dominoEngineAdapter) ApplyAction(in boardgame.ActionInput) error {
	return a.eng.ApplyAction(domino.ActionInput{
		SeatIndex: in.SeatIndex,
		ActorID:   in.ActorID,
		Type:      in.Type,
		Payload:   in.Payload,
	})
}
func (a *dominoEngineAdapter) StepAI(diff boardgame.AIDifficulty) (boardgame.ActionInput, error) {
	act, err := a.eng.StepAI(domino.AIDifficulty(diff))
	if err != nil {
		return boardgame.ActionInput{}, err
	}
	if err := a.eng.ApplyAction(act); err != nil {
		return boardgame.ActionInput{}, err
	}
	return boardgame.ActionInput{
		SeatIndex: act.SeatIndex,
		ActorID:   act.ActorID,
		Type:      act.Type,
		Payload:   act.Payload,
	}, nil
}
func (a *dominoEngineAdapter) ForceResign(seat int) error     { return a.eng.ForceResign(seat) }
func (a *dominoEngineAdapter) ForceTimeout(seat int) error    { return a.eng.ForceTimeout(seat) }
func (a *dominoEngineAdapter) SnapshotForViewer(seat int) any { return a.eng.SnapshotForViewer(seat) }
func (a *dominoEngineAdapter) TickClock(elapsedMs int64) int  { return a.eng.TickClock(elapsedMs) }
func (a *dominoEngineAdapter) SeatTimeLeftMs(seat int) int64  { return a.eng.SeatTimeLeftMs(seat) }

type weiqiEngineAdapter struct {
	eng *weiqi.Engine
}

func (a *weiqiEngineAdapter) Slug() boardgame.GameSlug { return boardgame.GameGo }
func (a *weiqiEngineAdapter) CurrentTurnSeat() int     { return a.eng.CurrentTurnSeat() }
func (a *weiqiEngineAdapter) IsFinished() bool         { return a.eng.IsFinished() }
func (a *weiqiEngineAdapter) Outcome() boardgame.MatchOutcome {
	o := a.eng.Outcome()
	return boardgame.MatchOutcome{
		Finished:    o.Finished,
		WinnerSeat:  o.WinnerSeat,
		WinnerSide:  o.WinnerSide,
		Reason:      o.Reason,
		Scores:      append([]int(nil), o.Scores...),
		SummaryText: o.SummaryText,
	}
}
func (a *weiqiEngineAdapter) ApplyAction(in boardgame.ActionInput) error {
	return a.eng.ApplyAction(weiqi.ActionInput{
		SeatIndex: in.SeatIndex,
		ActorID:   in.ActorID,
		Type:      in.Type,
		Payload:   in.Payload,
	})
}
func (a *weiqiEngineAdapter) StepAI(diff boardgame.AIDifficulty) (boardgame.ActionInput, error) {
	act, err := a.eng.StepAI(weiqi.AIDifficulty(diff))
	if err != nil {
		return boardgame.ActionInput{}, err
	}
	if err := a.eng.ApplyAction(act); err != nil {
		return boardgame.ActionInput{}, err
	}
	return boardgame.ActionInput{
		SeatIndex: act.SeatIndex,
		ActorID:   act.ActorID,
		Type:      act.Type,
		Payload:   act.Payload,
	}, nil
}
func (a *weiqiEngineAdapter) ForceResign(seat int) error     { return a.eng.ForceResign(seat) }
func (a *weiqiEngineAdapter) ForceTimeout(seat int) error    { return a.eng.ForceTimeout(seat) }
func (a *weiqiEngineAdapter) SnapshotForViewer(seat int) any { return a.eng.SnapshotForViewer(seat) }
func (a *weiqiEngineAdapter) TickClock(elapsedMs int64) int  { return a.eng.TickClock(elapsedMs) }
func (a *weiqiEngineAdapter) SeatTimeLeftMs(seat int) int64  { return a.eng.SeatTimeLeftMs(seat) }

func newBoardEngine(slug boardgame.GameSlug, seats []boardgame.SeatConfig, cfg boardgame.MatchConfig, seed int64) (boardgame.Engine, error) {
	norm := normalizeBoardConfig(slug, cfg)
	switch slug {
	case boardgame.GameChess:
		return chess.NewEngine(seats, norm, seed), nil
	case boardgame.GameXiangqi:
		return xiangqi.NewEngine(seats, norm, seed), nil
	case boardgame.GameDomino:
		dSeats := make([]domino.SeatConfig, len(seats))
		for i, s := range seats {
			dSeats[i] = domino.SeatConfig{
				SeatIndex:   s.SeatIndex,
				ActorID:     s.ActorID,
				DisplayName: s.DisplayName,
				IsBot:       s.IsBot,
				SeatSide:    s.SeatSide,
			}
		}
		dCfg := domino.Config{
			Mode:           norm.Mode,
			BoardTheme:     norm.BoardTheme,
			AIDifficulty:   domino.AIDifficulty(norm.AIDifficulty),
			MaxPlayers:     norm.MaxPlayers,
			TimeControlSec: norm.TimeControlSec,
			IncrementSec:   norm.IncrementSec,
			TargetScore:    norm.TargetScore,
			DominoMode:     norm.DominoMode,
			Seed:           seed,
		}
		return &dominoEngineAdapter{eng: domino.NewEngineWithSeed(dCfg, dSeats, seed)}, nil
	case boardgame.GameGo:
		wSeats := make([]weiqi.SeatConfig, len(seats))
		for i, s := range seats {
			wSeats[i] = weiqi.SeatConfig{
				SeatIndex:   s.SeatIndex,
				ActorID:     s.ActorID,
				DisplayName: s.DisplayName,
				IsBot:       s.IsBot,
				SeatSide:    s.SeatSide,
			}
		}
		wCfg := weiqi.Config{
			Mode:           norm.Mode,
			BoardTheme:     norm.BoardTheme,
			AIDifficulty:   weiqi.AIDifficulty(norm.AIDifficulty),
			MaxPlayers:     norm.MaxPlayers,
			TimeControlSec: norm.TimeControlSec,
			IncrementSec:   norm.IncrementSec,
			BoardSize:      norm.BoardSize,
			Komi:           norm.Komi,
			Seed:           seed,
		}
		return &weiqiEngineAdapter{eng: weiqi.NewEngineWithSeed(wCfg, wSeats, seed)}, nil
	default:
		return nil, fmt.Errorf("trò chơi không được hỗ trợ: %s", slug)
	}
}
