package minigamehandler

import (
	"context"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

const (
	gunnyTurnTimeLimit = 20 * time.Second
	// gunnyTurnGrace absorbs network latency; a live client skips by itself at 20 s.
	gunnyTurnGrace = 5 * time.Second
	// gunnyArenaLoadTime covers assets loading before the first turn is visible.
	gunnyArenaLoadTime = 8 * time.Second
	// gunnyReplayOverhead covers bot think time, walk-in and boss effects around a shot.
	gunnyReplayOverhead = 3500 * time.Millisecond
)

// beginTurnLocked restarts the turn clock. Clients show shots one after another before the
// next player may act, so the visible start is tracked separately from the server start.
func (rm *gunnyRoom) beginTurnLocked(now time.Time) {
	rm.TurnStartedAt = now
	shownFrom := now
	if rm.TurnVisibleAt.After(now) {
		shownFrom = rm.TurnVisibleAt
	}
	rm.TurnVisibleAt = shownFrom.Add(gunnyReplayDuration(rm.Game.LastShotReplay))
}

func gunnyReplayDuration(replay *gunny.ShotReplay) time.Duration {
	if replay == nil {
		return 0
	}
	flightMs := 0.0
	for _, p := range replay.Projectiles {
		endMs := float64(p.DelayMs)
		if n := len(p.Points); n > 0 {
			endMs += p.Points[n-1].T * 1000
		}
		flightMs = max(flightMs, endMs)
	}
	return time.Duration(flightMs)*time.Millisecond + gunnyReplayOverhead
}

func (rm *gunnyRoom) turnExpiredLocked(now time.Time) bool {
	if rm.closed || rm.Status != "playing" || rm.Game == nil || rm.Game.Phase == gunny.PhaseGameOver {
		return false
	}
	active := rm.Game.ActiveActor()
	if active == nil || active.Kind != gunny.ActorKindPlayer || active.IsBot {
		return false
	}
	return now.After(rm.TurnVisibleAt.Add(gunnyTurnTimeLimit + gunnyTurnGrace))
}

// skipExpiredTurns ends the turn of any human who ran out of time, so one idle but still
// connected player cannot hold the whole room.
func (m *GunnyRoomManager) skipExpiredTurns(st *state.AppState, now time.Time) {
	if st == nil {
		return // a skip may finish the match, which needs the app state to be recorded
	}
	for _, rm := range m.roomIndex.snapshotList() {
		rm.mu.Lock()
		if !rm.turnExpiredLocked(now) {
			rm.mu.Unlock()
			continue
		}
		if err := rm.Game.ApplyAction(rm.Game.ActiveActorID, gunny.ActionPayload{Type: gunny.ActionSkip}); err != nil {
			rm.mu.Unlock()
			continue
		}
		rm.beginTurnLocked(now)
		rm.Version++
		rm.UpdatedAt = now
		persistCompletedGunnyMatchIfNeeded(context.Background(), st, m, rm)
		snap := rm.snapshotLocked("")
		rm.mu.Unlock()
		publishGunnyRoomUpdate(st, snap)
	}
}
