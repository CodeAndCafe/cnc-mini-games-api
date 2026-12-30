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

func TestLudoLeaderboardQueryNormalizeAndSignature(t *testing.T) {
	q := LudoLeaderboardQuery{
		Filter: "REGISTERED",
		Mode:   "TURBO",
		Sort:   "CAPTURES",
		Search: "  ngua_%vip\\1  ",
		Limit:  999,
		Offset: -5,
	}.Normalize()
	if q.Filter != "member" || q.Mode != "turbo_arcade" || q.Sort != "total_captures" || q.Limit != MaxLudoLeaderboardSize || q.Offset != 0 {
		t.Fatalf("unexpected normalized ludo query: %+v", q)
	}
	if q.Search != `ngua_%vip\1` {
		t.Fatalf("unexpected normalized search: %q", q.Search)
	}
	if sig := q.CacheSignature(); !strings.Contains(sig, "member|turbo_arcade|total_captures|") {
		t.Fatalf("unexpected cache signature: %q", sig)
	}

	whereAll, argsAll := ludoLeaderboardWhereClause(LudoLeaderboardQuery{Mode: "all"}.Normalize())
	if strings.Contains(whereAll, "m.mode") || len(argsAll) != 0 {
		t.Fatalf("mode=all should not add EXISTS mode filter: where=%q args=%v", whereAll, argsAll)
	}
	whereTurbo, argsTurbo := ludoLeaderboardWhereClause(LudoLeaderboardQuery{Mode: "turbo_arcade", Search: "vip"}.Normalize())
	if !strings.Contains(whereTurbo, "m.mode = $1") || !strings.Contains(whereTurbo, "ILIKE $2") || len(argsTurbo) != 2 || argsTurbo[0] != "turbo_arcade" {
		t.Fatalf("mode=turbo_arcade where mismatch: where=%q args=%v", whereTurbo, argsTurbo)
	}
}

func TestPostgresLudoMatchLeaderboardRenameAndAtomic6GameClaim(t *testing.T) {
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		dbURL = "postgres://cnc_blog:cnc_blog_pw@127.0.0.1:54329/cnc_blog?connect_timeout=2"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := db.CreateLazyPool(ctx, dbURL)
	if err != nil {
		t.Skipf("skipping live PG ludo test: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Skipf("skipping live PG ludo test (unreachable): %v", err)
	}
	var one int
	if err := conn.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil {
		conn.Release()
		t.Skipf("skipping live PG ludo test (ping failed): %v", err)
	}

	tmpSchema := fmt.Sprintf("test_minigame_ludo_%d", time.Now().UnixNano())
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

	userID := base.GenerateUUID()
	guest, appErr := CreateGuestProfile(ctx, scopedPool, "Khách Cá Ngựa")
	if appErr != nil {
		t.Fatalf("CreateGuestProfile: %v", appErr)
	}
	guestID := guest.ID
	now := time.Now().UTC()

	// Seed 1 match across ALL 6 minigames to prove atomic 6-game claim (merged == 6).
	if recErr := RecordCompletedMatch(ctx, scopedPool, MatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "MN0001", Mode: "solo_ai", RuleMode: "official",
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		TotalTurns: 20, DurationSeconds: 150, CreatedAt: now.Add(-18 * time.Minute), FinishedAt: now.Add(-16 * time.Minute),
		Players: []MatchPlayerInput{{
			PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName,
			TokenID: "dragon", Placement: 1, Score: 45000, EloDelta: 18,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedMatch: %v", recErr)
	}

	if recErr := RecordCompletedGunnyMatch(ctx, scopedPool, GunnyMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "GN0001", Mode: "solo_pvp", MapID: "bridge",
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		TotalTurns: 12, DurationSeconds: 120, CreatedAt: now.Add(-15 * time.Minute), FinishedAt: now.Add(-13 * time.Minute),
		Players: []GunnyMatchPlayerInput{{
			PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName,
			Team: 1, WeaponID: "luudan", AvatarID: "knight", Placement: 1, Score: 9000, EloDelta: 22,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedGunnyMatch: %v", recErr)
	}

	if recErr := RecordCompletedUnoMatch(ctx, scopedPool, UnoMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "UN0001", Mode: "classic", Status: "finished",
		RoundsPlayed: 1, TurnsPlayed: 28, WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		WinningScore: 180, DurationSec: 160, StartedAt: now.Add(-12 * time.Minute), FinishedAt: now.Add(-10 * time.Minute),
		Players: []UnoMatchPlayerInput{{
			SeatIndex: 0, PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName,
			AvatarID: "fox", FinalRank: 1, FinalScore: 180, BestRoundScore: 180, EloBefore: 1200, EloAfter: 1220, EloDelta: 20,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedUnoMatch: %v", recErr)
	}

	if recErr := RecordCompletedKittensMatch(ctx, scopedPool, KittensMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "KT0001", Mode: "chaos", Status: "finished",
		TurnsPlayed: 31, NopesPlayed: 5, DefusesUsed: 3,
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		DurationSec: 210, StartedAt: now.Add(-9 * time.Minute), FinishedAt: now.Add(-7 * time.Minute),
		Players: []KittensMatchPlayerInput{{
			SeatIndex: 0, PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName,
			AvatarSeed: guest.AvatarSeed, AvatarID: "defuser", FinalRank: 1, Survived: true,
			DefusesUsed: 2, NopesPlayed: 3, CombosPlayed: 2, CardsDrawn: 11,
			EloBefore: 1200, EloAfter: 1236, EloDelta: 36,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedKittensMatch: %v", recErr)
	}

	if recErr := RecordCompletedBomberMatch(ctx, scopedPool, BomberMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "BM0001", Mode: "campaign", MapID: "lava_forge", StageReached: 5,
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		DurationSec: 95, StartedAt: now.Add(-6 * time.Minute), FinishedAt: now.Add(-4 * time.Minute),
		Players: []BomberMatchPlayerInput{{
			SeatIndex: 0, PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName,
			AvatarSeed: guest.AvatarSeed, CharacterID: "cyber", Placement: 1, Score: 6400,
			MonstersKilled: 8, CratesBroken: 14, PowerupsCollected: 5, StageCleared: 5, BossKilled: true,
			EloBefore: 1200, EloAfter: 1222, EloDelta: 22,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedBomberMatch: %v", recErr)
	}

	lMatchID := base.GenerateUUID()
	if recErr := RecordCompletedLudoMatch(ctx, scopedPool, LudoMatchRecordInput{
		MatchID: lMatchID, RoomCode: "LD0001", Mode: "classic_vn", BoardTheme: "royal_wood",
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		TotalTurns: 44, TotalCaptures: 5, DurationSec: 240,
		StartedAt: now.Add(-3 * time.Minute), FinishedAt: now.Add(-1 * time.Minute),
		Players: []LudoMatchPlayerInput{{
			SeatIndex: 0, PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName,
			AvatarSeed: guest.AvatarSeed, SeatColor: "red", Placement: 1, HorsesFinished: 4,
			Captures: 3, TimesCaptured: 1, DoubleRolls: 4, Score: 4250,
			EloBefore: 1200, EloAfter: 1228, EloDelta: 28,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedLudoMatch: %v", recErr)
	}

	if _, renErr := UpdateGuestDisplayName(ctx, scopedPool, guestID, "Khách Vua Cá Ngựa"); renErr != nil {
		t.Fatalf("UpdateGuestDisplayName: %v", renErr)
	}
	page, qErr := QueryLudoLeaderboard(ctx, scopedPool, LudoLeaderboardQuery{Search: "Vua Cá Ngựa"})
	if qErr != nil || page.Total != 1 || len(page.Entries) != 1 || page.Entries[0].DisplayName != "Khách Vua Cá Ngựa" {
		t.Fatalf("ludo leaderboard after rename = (%+v, %v)", page, qErr)
	}

	merged, claimErr := ClaimGuestProfileToUser(ctx, scopedPool, guestID, userID, "ludo_pro", "Ludo Pro", "https://cdn.example/l.webp")
	if claimErr != nil {
		t.Fatalf("ClaimGuestProfileToUser: %v", claimErr)
	}
	if merged != 6 {
		t.Fatalf("merged = %d, want 6", merged)
	}

	myEntry, meErr := QueryMyLudoLeaderboardEntry(ctx, scopedPool, LudoLeaderboardQuery{Filter: "member", Mode: "classic_vn"}, "user", userID)
	if meErr != nil || myEntry == nil || myEntry.TotalCaptures != 3 || myEntry.TotalHorsesFinished != 4 {
		t.Fatalf("unexpected claimed ludo entry: %+v err=%v", myEntry, meErr)
	}
	turboPage, tpErr := QueryLudoLeaderboard(ctx, scopedPool, LudoLeaderboardQuery{Mode: "turbo_arcade"})
	if tpErr != nil || turboPage.Total != 0 {
		t.Fatalf("expected 0 turbo_arcade entries for classic_vn-only player, got %+v err=%v", turboPage, tpErr)
	}
	myTurboEntry, mtErr := QueryMyLudoLeaderboardEntry(ctx, scopedPool, LudoLeaderboardQuery{Mode: "turbo_arcade"}, "user", userID)
	if mtErr != nil || myTurboEntry != nil {
		t.Fatalf("expected nil myEntry for turbo_arcade when player only played classic_vn, got %+v err=%v", myTurboEntry, mtErr)
	}
	hist, total, hErr := QueryLudoMatchHistory(ctx, scopedPool, "user", userID, 10, 0)
	if hErr != nil || total != 1 || len(hist) != 1 || hist[0].MatchID != lMatchID.String() {
		t.Fatalf("unexpected claimed ludo history: total=%d len=%d err=%v", total, len(hist), hErr)
	}
}
