package minigame

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/db"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
)

func TestBauCuaLeaderboardQueryNormalize(t *testing.T) {
	q := BauCuaLeaderboardQuery{
		Filter: "REGISTERED",
		Mode:   "FESTIVAL_CHAOS",
		Sort:   "JACKPOTS_WON",
		Search: "  Tết  ",
		Limit:  500,
		Offset: -4,
	}.Normalize()
	if q.Filter != "member" || q.Mode != "festival_chaos" || q.Sort != "jackpots_won" || q.Search != "Tết" || q.Limit != MaxBauCuaLeaderboardSize || q.Offset != 0 {
		t.Fatalf("unexpected normalized BauCuaLeaderboardQuery: %+v", q)
	}
	for _, s := range []string{"elo", "wins", "best_coins", "total_profit", "triple_hits", "jackpots_won", "best_streak"} {
		if got := (BauCuaLeaderboardQuery{Sort: s}).Normalize().Sort; got != s {
			t.Errorf("sort %q normalized to %q", s, got)
		}
	}
}

func TestPostgresBauCuaMatchLeaderboardRenameAndAtomic7GameClaim(t *testing.T) {
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		dbURL = "postgres://cnc_blog:cnc_blog_pw@127.0.0.1:54329/cnc_blog?connect_timeout=2"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := db.CreateLazyPool(ctx, dbURL)
	if err != nil {
		t.Skipf("skipping live PG baucua test: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Skipf("skipping live PG baucua test (unreachable): %v", err)
	}
	tmpSchema := fmt.Sprintf("test_mg_baucua_%d", time.Now().UnixNano())
	if _, err := conn.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", tmpSchema)); err != nil {
		conn.Release()
		t.Fatalf("create schema: %v", err)
	}
	if _, err := conn.Exec(ctx, fmt.Sprintf("SET search_path TO %s, public", tmpSchema)); err != nil {
		conn.Release()
		t.Fatalf("set search_path: %v", err)
	}
	if err := db.EnsureSchema(ctx, conn); err != nil {
		conn.Release()
		t.Fatalf("EnsureSchema: %v", err)
	}
	conn.Release()

	sep := "?"
	if strings.Contains(dbURL, "?") {
		sep = "&"
	}
	scopedPool, err := db.CreateLazyPool(ctx, dbURL+sep+"search_path="+tmpSchema+",public")
	if err != nil {
		t.Fatalf("scoped pool: %v", err)
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanCancel()
		_, _ = pool.Exec(cleanCtx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", tmpSchema))
		scopedPool.Close()
	})

	guest, appErr := CreateGuestProfile(ctx, scopedPool, "Khách Lắc Bát")
	if appErr != nil {
		t.Fatalf("CreateGuestProfile: %v", appErr)
	}
	u1 := base.GenerateUUID()
	uClaim := base.GenerateUUID()
	guestID := guest.ID
	now := time.Now().UTC()
	matchID := base.GenerateUUID()

	rec := BauCuaMatchRecordInput{
		MatchID: matchID, RoomCode: "TET888", Mode: "festival_chaos", IsSolo: false, RoundsPlayed: 10,
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName, WinningCoins: 4200,
		DurationSec: 210, StartedAt: now.Add(-4 * time.Minute), FinishedAt: now,
		Players: []BauCuaMatchPlayerInput{
			{
				SeatIndex: 0, PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName, AvatarSeed: guest.AvatarSeed,
				Placement: 1, FinalCoins: 4200, StartingCoins: 1200, NetProfit: 3000, RoundsWon: 7,
				TripleHits: 2, JackpotsWon: 1, BestRoundGain: 1500, EloBefore: 1200, EloAfter: 1236, EloDelta: 36,
			},
			{
				SeatIndex: 1, PlayerType: "user", PlayerID: &u1, DisplayName: "Thành Viên Tết", Username: "tetuser",
				Placement: 2, FinalCoins: 900, StartingCoins: 1200, NetProfit: -300, RoundsWon: 3,
				EloBefore: 1200, EloAfter: 1170, EloDelta: -30,
			},
		},
	}
	if recErr := RecordCompletedBauCuaMatch(ctx, scopedPool, rec); recErr != nil {
		t.Fatalf("RecordCompletedBauCuaMatch: %v", recErr)
	}
	// Replay idempotency check
	if recErr := RecordCompletedBauCuaMatch(ctx, scopedPool, rec); recErr != nil {
		t.Fatalf("replay RecordCompletedBauCuaMatch: %v", recErr)
	}

	// Rename guest propagates atomically to minigame_baucua_leaderboard
	if _, renErr := UpdateGuestDisplayName(ctx, scopedPool, guestID, "Thần Tài Lắc Bát"); renErr != nil {
		t.Fatalf("UpdateGuestDisplayName: %v", renErr)
	}

	// Mode filter includes 0-win u1, sort=jackpots_won puts guest #1, search preserves unscoped myEntry rank!
	page, appErr := QueryBauCuaLeaderboard(ctx, scopedPool, BauCuaLeaderboardQuery{Mode: "festival_chaos", Sort: "jackpots_won"})
	if appErr != nil || page.Total != 2 || page.Entries[0].DisplayName != "Thần Tài Lắc Bát" || page.Entries[0].JackpotsWon != 1 || page.Entries[0].FestivalWins != 1 || page.Entries[0].RankTier.ID != "silver" {
		t.Fatalf("unexpected QueryBauCuaLeaderboard: (%+v, %v)", page, appErr)
	}
	meU1, appErr := QueryMyBauCuaLeaderboardEntry(ctx, scopedPool, BauCuaLeaderboardQuery{Mode: "festival_chaos", Search: "Thần Tài"}, "user", u1)
	if appErr != nil || meU1 == nil || meU1.Rank != 2 {
		t.Fatalf("expected 0-win u1 myEntry rank=2 under search, got (%+v, %v)", meU1, appErr)
	}

	// Global 7-game Hall of Fame & Profile Ranks include Bau Cua
	globalResp, appErr := QueryArcadeLeaderboard(ctx, scopedPool, ArcadeLeaderboardQuery{Game: "baucua"}, "guest", guestID.String())
	if appErr != nil || globalResp.Total != 2 || globalResp.MyEntry == nil || globalResp.MyEntry.BestGame != "baucua" {
		t.Fatalf("unexpected 7-game QueryArcadeLeaderboard: (%+v, %v)", globalResp, appErr)
	}
	ranksResp, appErr := QueryProfileRanks(ctx, scopedPool, "guest", guestID.String())
	if appErr != nil || len(ranksResp.Games) != 12 || !ranksResp.Games["baucua"].Ranked || ranksResp.Games["baucua"].Rank != 1 {
		t.Fatalf("unexpected 12-game QueryProfileRanks: (%+v, %v)", ranksResp, appErr)
	}

	// Atomic guest claim merges Bau Cua stats & history to user
	merged, appErr := ClaimGuestProfileToUser(ctx, scopedPool, guestID, uClaim, "claimed_tet", "Chủ Sới Tết", "")
	if appErr != nil || merged != 1 {
		t.Fatalf("ClaimGuestProfileToUser: merged=%d err=%v", merged, appErr)
	}
	hist, histTotal, appErr := QueryBauCuaMatchHistory(ctx, scopedPool, "user", uClaim, 10, 0)
	if appErr != nil || histTotal != 1 || len(hist) != 1 || hist[0].RoomCode != "TET888" || !hist[0].Won {
		t.Fatalf("unexpected claimed BauCua history: (%+v, total=%d, %v)", hist, histTotal, appErr)
	}
}
