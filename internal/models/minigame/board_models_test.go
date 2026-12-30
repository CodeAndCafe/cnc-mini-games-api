package minigame

import "testing"

func TestBoardLeaderboardQueryNormalizeAndCacheSignature(t *testing.T) {
	q := (BoardLeaderboardQuery{
		Game:   "CHESS",
		Filter: "registered",
		Mode:   "RAPID",
		Sort:   "streak",
		Search: "  Kỳ Thủ  ",
		Limit:  999,
		Offset: -4,
	}).Normalize()

	if q.Game != "chess" || q.Filter != "member" || q.Mode != "rapid" || q.Sort != "best_streak" || q.Search != "Kỳ Thủ" || q.Limit != MaxBoardLeaderboardSize || q.Offset != 0 {
		t.Fatalf("unexpected normalized BoardLeaderboardQuery: %+v", q)
	}
	if sig := q.CacheSignature(); sig == "" {
		t.Fatal("expected non-empty CacheSignature")
	}

	for _, slug := range []string{"chess", "xiangqi", "domino", "go"} {
		aq := (ArcadeLeaderboardQuery{Game: slug}).Normalize()
		if aq.Game != slug {
			t.Fatalf("ArcadeLeaderboardQuery.Normalize(%q) = %q, want %q", slug, aq.Game, slug)
		}
	}
}
