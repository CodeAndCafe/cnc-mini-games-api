package minigame

import "testing"

func TestSkyGardenLeaderboardQueryNormalizeAndCacheSignature(t *testing.T) {
	q := (SkyGardenLeaderboardQuery{
		Filter: "registered",
		Mode:   "festival",
		Sort:   "prosperity",
		Search: "  Mây Trắng  ",
		Limit:  500,
		Offset: -5,
	}).Normalize()

	if q.Filter != "member" || q.Mode != "harvest_festival" || q.Sort != "best_prosperity" || q.Search != "Mây Trắng" || q.Limit != MaxSkyGardenLeaderboardSize || q.Offset != 0 {
		t.Fatalf("unexpected normalized SkyGardenLeaderboardQuery: %+v", q)
	}
	if sig := q.CacheSignature(); sig == "" {
		t.Fatal("expected non-empty CacheSignature")
	}

	def := (SkyGardenLeaderboardQuery{}).Normalize()
	if def.Filter != "all" || def.Mode != "all" || def.Sort != "elo" || def.Limit != DefaultSkyGardenLeaderboardSize {
		t.Fatalf("unexpected default SkyGardenLeaderboardQuery: %+v", def)
	}
}
