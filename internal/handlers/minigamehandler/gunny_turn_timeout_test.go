package minigamehandler

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/gunny"
)

func newPlayingGunnyRoom(t *testing.T) (*gunnyRoom, func(now time.Time)) {
	t.Helper()
	st := newTestState(t)
	mux := newTestMux(st)
	_, jwt := signUserJWT(t, st, "gunny_idle")
	rec := doJSON(t, mux, http.MethodPost, "/api/minigames/gunny/rooms", map[string]any{
		"mode": "solo_pvp", "mapId": "bridge", "weaponId": "luudan", "avatarId": "knight",
	}, map[string]string{"Authorization": "Bearer " + jwt})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create room = %d %s", rec.Code, rec.Body.String())
	}
	var created gunnyRoomEnvelopeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	mgr := gunnyManagerForState(st)
	rm := mgr.getRoom(created.Room.ID)
	if rm == nil || rm.Status != "playing" {
		t.Fatalf("room is not playing: %+v", created.Room)
	}
	return rm, func(now time.Time) { mgr.skipExpiredTurns(st, now) }
}

func activateGunnyActor(t *testing.T, rm *gunnyRoom, bot bool) {
	t.Helper()
	for i := range rm.Game.Actors {
		if rm.Game.Actors[i].Kind == gunny.ActorKindPlayer && rm.Game.Actors[i].IsBot == bot {
			rm.Game.ActiveActorID = rm.Game.Actors[i].ID
			return
		}
	}
	t.Fatalf("no actor with bot=%v", bot)
}

func TestGunnyIdleHumanTurnIsSkippedByServer(t *testing.T) {
	rm, sweep := newPlayingGunnyRoom(t)
	activateGunnyActor(t, rm, false)
	idle, version := rm.Game.ActiveActorID, rm.Version

	deadline := rm.TurnVisibleAt.Add(gunnyTurnTimeLimit + gunnyTurnGrace)
	sweep(deadline)
	if rm.Version != version || rm.Game.ActiveActorID != idle {
		t.Fatal("turn was skipped before its deadline")
	}

	late := deadline.Add(time.Second)
	sweep(late)
	if rm.Game.ActiveActorID == idle {
		t.Fatal("idle player still holds the turn after the deadline")
	}
	if rm.Version != version+1 || !rm.TurnStartedAt.Equal(late) {
		t.Fatalf("room not refreshed: version %d -> %d, turnStartedAt %v", version, rm.Version, rm.TurnStartedAt)
	}
}

func TestGunnyTurnTimeoutLeavesBotsAndFinishedMatchesAlone(t *testing.T) {
	rm, sweep := newPlayingGunnyRoom(t)
	version := rm.Version
	late := rm.TurnVisibleAt.Add(time.Hour)

	activateGunnyActor(t, rm, true)
	sweep(late)
	if rm.Version != version {
		t.Fatal("bot turn must not be timed out")
	}

	activateGunnyActor(t, rm, false)
	rm.Game.Phase = gunny.PhaseGameOver
	sweep(late)
	if rm.Version != version {
		t.Fatal("finished match must not be touched")
	}
}

// Replays play one after another on the client, so quick bot turns must not eat into the
// time the next human sees on the clock.
func TestGunnyTurnClockAccountsForQueuedReplays(t *testing.T) {
	rm, _ := newPlayingGunnyRoom(t)
	now := time.Now().UTC()
	rm.TurnVisibleAt = now
	rm.Game.LastShotReplay = &gunny.ShotReplay{Projectiles: []gunny.ProjectileReplay{
		{DelayMs: 500, Points: []gunny.TrajectoryPoint{{T: 0}, {T: 4}}},
	}}
	one := 4500*time.Millisecond + gunnyReplayOverhead

	rm.beginTurnLocked(now)
	rm.beginTurnLocked(now.Add(time.Second))
	if got := rm.TurnVisibleAt.Sub(now); got != 2*one {
		t.Fatalf("two queued replays shift the clock by %v, want %v", got, 2*one)
	}
	if !rm.TurnStartedAt.Equal(now.Add(time.Second)) {
		t.Fatal("reported turn start must stay the server time")
	}
}
