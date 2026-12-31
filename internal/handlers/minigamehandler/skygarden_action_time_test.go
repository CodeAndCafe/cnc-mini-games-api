package minigamehandler

import "testing"

func TestSkyGardenActionTime(t *testing.T) {
	const now = int64(1_760_000_000)
	for name, tc := range map[string]struct{ at, want int64 }{
		"no time sent":     {0, now},
		"negative":         {-5, now},
		"clock ahead":      {now + 900, now},
		"made offline":     {now - 3600, now - 3600},
		"older than limit": {now - 30*24*3600, now - maxSkyGardenReplaySec},
	} {
		if got := skyGardenActionTime(tc.at, now); got != tc.want {
			t.Errorf("%s: got %d, want %d", name, got, tc.want)
		}
	}
}
