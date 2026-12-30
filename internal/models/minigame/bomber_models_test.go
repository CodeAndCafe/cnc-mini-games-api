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

func TestBomberLeaderboardQueryNormalizeAndSignature(t *testing.T) {
	q := BomberLeaderboardQuery{
		Filter: "REGISTERED",
		Mode:   "CAMPAIGN",
		Sort:   "EGGS",
		Search: "  bom_%pro\\1  ",
		Limit:  999,
		Offset: -5,
	}.Normalize()
	if q.Filter != "member" || q.Mode != "campaign" || q.Sort != "easter_eggs_total" || q.Limit != MaxBomberLeaderboardSize || q.Offset != 0 {
		t.Fatalf("unexpected normalized bomber query: %+v", q)
	}
	if q.Search != `bom_%pro\1` {
		t.Fatalf("unexpected normalized search: %q", q.Search)
	}
	if sig := q.CacheSignature(); !strings.Contains(sig, "member|campaign|easter_eggs_total|") {
		t.Fatalf("unexpected cache signature: %q", sig)
	}
}

func TestPostgresBomberMatchLeaderboardRenameAndAtomic5GameClaim(t *testing.T) {
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		dbURL = "postgres://cnc_blog:cnc_blog_pw@127.0.0.1:54329/cnc_blog?connect_timeout=2"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := db.CreateLazyPool(ctx, dbURL)
	if err != nil {
		t.Skipf("skipping live PG bomber test: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Skipf("skipping live PG bomber test (unreachable): %v", err)
	}
	var one int
	if err := conn.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil {
		conn.Release()
		t.Skipf("skipping live PG bomber test (ping failed): %v", err)
	}

	tmpSchema := fmt.Sprintf("test_minigame_bomber_%d", time.Now().UnixNano())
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
	guest, appErr := CreateGuestProfile(ctx, scopedPool, "Khách Đặt Bom")
	if appErr != nil {
		t.Fatalf("CreateGuestProfile: %v", appErr)
	}
	guestID := guest.ID
	now := time.Now().UTC()

	// Seed 1 match in all 5 games to prove atomic 5-game claim (merged == 5).
	if recErr := RecordCompletedMatch(ctx, scopedPool, MatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "MN0001", Mode: "solo_ai", RuleMode: "official",
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		TotalTurns: 20, DurationSeconds: 150, CreatedAt: now.Add(-15 * time.Minute), FinishedAt: now.Add(-13 * time.Minute),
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
		TotalTurns: 12, DurationSeconds: 120, CreatedAt: now.Add(-12 * time.Minute), FinishedAt: now.Add(-10 * time.Minute),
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
		WinningScore: 180, DurationSec: 160, StartedAt: now.Add(-9 * time.Minute), FinishedAt: now.Add(-7 * time.Minute),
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
		DurationSec: 210, StartedAt: now.Add(-6 * time.Minute), FinishedAt: now.Add(-4 * time.Minute),
		Players: []KittensMatchPlayerInput{{
			SeatIndex: 0, PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName,
			AvatarSeed: guest.AvatarSeed, AvatarID: "defuser", FinalRank: 1, Survived: true,
			DefusesUsed: 2, NopesPlayed: 3, CombosPlayed: 2, CardsDrawn: 11,
			EloBefore: 1200, EloAfter: 1236, EloDelta: 36,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedKittensMatch: %v", recErr)
	}

	bMatchID := base.GenerateUUID()
	if recErr := RecordCompletedBomberMatch(ctx, scopedPool, BomberMatchRecordInput{
		MatchID: bMatchID, RoomCode: "BM0001", Mode: "campaign", MapID: "lava_forge", StageReached: 5,
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		DurationSec: 95, StartedAt: now.Add(-3 * time.Minute), FinishedAt: now.Add(-1 * time.Minute),
		Players: []BomberMatchPlayerInput{{
			SeatIndex: 0, PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName,
			AvatarSeed: guest.AvatarSeed, CharacterID: "cyber", Placement: 1, Score: 6400,
			Kills: 0, MonstersKilled: 8, CratesBroken: 14, PowerupsCollected: 5,
			StageCleared: 5, BossKilled: true, EasterEggsFound: 2,
			EloBefore: 1200, EloAfter: 1222, EloDelta: 22,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedBomberMatch: %v", recErr)
	}

	// Rename guest syncs Bomber leaderboard row.
	if _, renErr := UpdateGuestDisplayName(ctx, scopedPool, guestID, "Khách Vua Bom"); renErr != nil {
		t.Fatalf("UpdateGuestDisplayName: %v", renErr)
	}
	page, qErr := QueryBomberLeaderboard(ctx, scopedPool, BomberLeaderboardQuery{Search: "Vua Bom"})
	if qErr != nil || page.Total != 1 || len(page.Entries) != 1 || page.Entries[0].DisplayName != "Khách Vua Bom" {
		t.Fatalf("bomber leaderboard after rename = (%+v, %v)", page, qErr)
	}

	// Atomic 5-game claim into registered user.
	merged, claimErr := ClaimGuestProfileToUser(ctx, scopedPool, guestID, userID, "bomber_pro", "Bomber Pro", "https://cdn.example/b.webp")
	if claimErr != nil {
		t.Fatalf("ClaimGuestProfileToUser: %v", claimErr)
	}
	if merged != 5 {
		t.Fatalf("merged = %d, want 5", merged)
	}

	myEntry, meErr := QueryMyBomberLeaderboardEntry(ctx, scopedPool, BomberLeaderboardQuery{Filter: "member"}, "user", userID)
	if meErr != nil || myEntry == nil || myEntry.CampaignBestStage != 5 || myEntry.BossKills != 1 || myEntry.EasterEggsTotal != 2 {
		t.Fatalf("unexpected claimed bomber entry: %+v err=%v", myEntry, meErr)
	}
	hist, total, hErr := QueryBomberMatchHistory(ctx, scopedPool, "user", userID, 10, 0)
	if hErr != nil || total != 1 || len(hist) != 1 || hist[0].MatchID != bMatchID.String() {
		t.Fatalf("unexpected claimed bomber history: total=%d len=%d err=%v", total, len(hist), hErr)
	}
}
