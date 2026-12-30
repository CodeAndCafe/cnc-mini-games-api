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

func TestComputeRankTierBoundaries(t *testing.T) {
	cases := []struct {
		elo     int
		id      string
		labelVi string
		minElo  int
		nextElo *int
		pct     int
	}{
		{-50, "bronze", "Đồng", 0, intPtr(1150), 0},
		{0, "bronze", "Đồng", 0, intPtr(1150), 0},
		{575, "bronze", "Đồng", 0, intPtr(1150), 50},
		{1149, "bronze", "Đồng", 0, intPtr(1150), 99},
		{1150, "silver", "Bạc", 1150, intPtr(1300), 0},
		{1200, "silver", "Bạc", 1150, intPtr(1300), 33},
		{1299, "silver", "Bạc", 1150, intPtr(1300), 99},
		{1300, "gold", "Vàng", 1300, intPtr(1450), 0},
		{1375, "gold", "Vàng", 1300, intPtr(1450), 50},
		{1449, "gold", "Vàng", 1300, intPtr(1450), 99},
		{1450, "platinum", "Bạch Kim", 1450, intPtr(1600), 0},
		{1599, "platinum", "Bạch Kim", 1450, intPtr(1600), 99},
		{1600, "diamond", "Kim Cương", 1600, intPtr(1800), 0},
		{1700, "diamond", "Kim Cương", 1600, intPtr(1800), 50},
		{1799, "diamond", "Kim Cương", 1600, intPtr(1800), 99},
		{1800, "master", "Cao Thủ", 1800, intPtr(2000), 0},
		{1900, "master", "Cao Thủ", 1800, intPtr(2000), 50},
		{1999, "master", "Cao Thủ", 1800, intPtr(2000), 99},
		{2000, "challenger", "Thách Đấu", 2000, nil, 100},
		{2650, "challenger", "Thách Đấu", 2000, nil, 100},
	}

	for _, tc := range cases {
		got := ComputeRankTier(tc.elo)
		if got.ID != tc.id || got.LabelVi != tc.labelVi || got.MinElo != tc.minElo || got.ProgressPct != tc.pct {
			t.Errorf("ComputeRankTier(%d) = %+v, want id=%s label=%s min=%d pct=%d",
				tc.elo, got, tc.id, tc.labelVi, tc.minElo, tc.pct)
		}
		if tc.nextElo == nil && got.NextTierElo != nil {
			t.Errorf("ComputeRankTier(%d).NextTierElo = %d, want nil", tc.elo, *got.NextTierElo)
		}
		if tc.nextElo != nil && (got.NextTierElo == nil || *got.NextTierElo != *tc.nextElo) {
			t.Errorf("ComputeRankTier(%d).NextTierElo = %v, want %d", tc.elo, got.NextTierElo, *tc.nextElo)
		}
	}
}

func TestComputeArcadePowerAndAllQueryNormalizers(t *testing.T) {
	// Single game 1200 ELO, 0 wins -> 1200 + 0 + 0 = 1200
	if got := ComputeArcadePower(1200, 1200, 1, 0); got != 1200 {
		t.Fatalf("ComputeArcadePower(1200,1200,1,0) = %d, want 1200", got)
	}
	// 3 games, avg 1300, best 1400, 20 wins -> round(845+490)=1335 + 90 + 40 = 1465
	if got := ComputeArcadePower(1300, 1400, 3, 20); got != 1465 {
		t.Fatalf("ComputeArcadePower(1300,1400,3,20) = %d, want 1465", got)
	}
	// Win bonus caps at 150 (100 wins -> min(150, 200) = 150); 6 games -> +225 diversity
	if got := ComputeArcadePower(1500, 1700, 6, 100); got != 1570+225+150 {
		t.Fatalf("ComputeArcadePower(1500,1700,6,100) = %d, want %d", got, 1570+225+150)
	}

	// Verify all 6 per-game query normalizers accept both filter=member and filter=registered, plus v2 modes/sorts.
	mq := LeaderboardQuery{Filter: "member", Mode: "online_pvp", Sort: "best_streak", Search: "  Hieu  "}.Normalize()
	if mq.Filter != "registered" || mq.Mode != "online_pvp" || mq.Sort != "best_streak" || mq.Search != "Hieu" {
		t.Fatalf("unexpected Monopoly query normalize: %+v", mq)
	}
	gq := GunnyLeaderboardQuery{Filter: "registered", Mode: "boss_rush", Sort: "total_kills", Search: "Ga"}.Normalize()
	if gq.Filter != "member" || gq.Mode != "boss_rush" || gq.Sort != "total_kills" || gq.Search != "Ga" {
		t.Fatalf("unexpected Gunny query normalize: %+v", gq)
	}
	for _, gm := range []string{"solo_pvp", "online_pvp", "boss_raid", "boss_rush", "nightmare", "chaos_mutator", "timed_raid", "pvp_2v2", "pvp_4p_ffa"} {
		if got := (GunnyLeaderboardQuery{Mode: gm}).Normalize().Mode; got != gm {
			t.Errorf("Gunny mode %q normalized to %q", gm, got)
		}
	}
	uq := UnoLeaderboardQuery{Filter: "registered", Sort: "mercy_kos"}.Normalize()
	if uq.Filter != "member" || uq.Sort != "mercy_kos" {
		t.Fatalf("unexpected UNO query normalize: %+v", uq)
	}
	kq := KittensLeaderboardQuery{Filter: "registered", Sort: "combos_played"}.Normalize()
	if kq.Filter != "member" || kq.Sort != "combos_played" {
		t.Fatalf("unexpected Kittens query normalize: %+v", kq)
	}
	aq := ArcadeLeaderboardQuery{
		Filter: "registered",
		Sort:   "total_wins",
		Game:   "bomber",
		Search: strings.Repeat("A", 60),
		Limit:  200,
		Offset: -3,
	}.Normalize()
	if aq.Filter != "member" || aq.Sort != "total_wins" || aq.Game != "bomber" || len([]rune(aq.Search)) != MaxArcadeSearchRunes || aq.Limit != MaxArcadeLeaderboardSize || aq.Offset != 0 {
		t.Fatalf("unexpected Arcade query normalize: %+v", aq)
	}
}

func TestAggregateArcadeLeaderboardAndProfileRanks(t *testing.T) {
	now := time.Now().UTC()
	rows := []ArcadeGameRow{
		// Alice (user): plays 3 games -> Monopoly 1400, Gunny 1500, UNO 1300
		{Game: "monopoly", PlayerType: "user", PlayerID: "u-alice", DisplayName: "Alice Old", Username: "alice", Elo: 1400, PeakElo: 1460, Matches: 10, Wins: 7, Losses: 3, BestStreak: 4, TieBreakScore: 50000, LastPlayedAt: now.Add(-3 * time.Hour)},
		{Game: "gunny", PlayerType: "user", PlayerID: "u-alice", DisplayName: "Alice Latest", Username: "alice", AvatarURL: "https://cdn.example/a.png", Elo: 1500, PeakElo: 1540, Matches: 8, Wins: 6, Losses: 2, BestStreak: 3, TieBreakScore: 18000, LastPlayedAt: now.Add(-1 * time.Hour)},
		{Game: "uno", PlayerType: "user", PlayerID: "u-alice", DisplayName: "Alice Mid", Username: "alice", Elo: 1300, PeakElo: 1320, Matches: 5, Wins: 2, Losses: 3, BestStreak: 1, TieBreakScore: 220, LastPlayedAt: now.Add(-2 * time.Hour)},
		// Bob (guest): plays 1 game -> Gunny 1620
		{Game: "gunny", PlayerType: "guest", PlayerID: "g-bob", DisplayName: "Bob Sniper", AvatarSeed: "bobseed", Elo: 1620, PeakElo: 1650, Matches: 12, Wins: 10, Losses: 2, BestStreak: 5, TieBreakScore: 24000, LastPlayedAt: now.Add(-30 * time.Minute)},
		// Minh (user): plays 1 game -> Ludo 1120
		{Game: "ludo", PlayerType: "user", PlayerID: "u-minh", DisplayName: "Minh Ludo", Username: "minh", Elo: 1120, PeakElo: 1200, Matches: 4, Wins: 1, Losses: 3, BestStreak: 1, TieBreakScore: 1, LastPlayedAt: now.Add(-10 * time.Minute)},
	}

	// Default sort (arcade_power):
	// Bob: avg=1620, best=1620, K=1, wins=10 -> 1620 + 0 + 20 = 1640 (diamond)
	// Alice: avg=1400, best=1500, K=3, wins=15 -> round(910+525)=1435 + 90 + 30 = 1555 (platinum)
	// Minh: avg=1120, best=1120, K=1, wins=1 -> 1120 + 0 + 2 = 1122 (bronze)
	resp := AggregateArcadeLeaderboard(rows, ArcadeLeaderboardQuery{}, "user", "u-minh")
	if resp.Total != 3 || len(resp.Entries) != 3 {
		t.Fatalf("unexpected total/entries: total=%d len=%d", resp.Total, len(resp.Entries))
	}
	if resp.Entries[0].PlayerID != "g-bob" || resp.Entries[0].ArcadePower != 1640 || resp.Entries[0].RankTier.ID != "diamond" {
		t.Fatalf("unexpected rank #1: %+v", resp.Entries[0])
	}
	alice := resp.Entries[1]
	if alice.PlayerID != "u-alice" || alice.DisplayName != "Alice Latest" || alice.ArcadePower != 1555 || alice.AvgElo != 1400 || alice.BestElo != 1500 || alice.PeakElo != 1540 || alice.GamesPlayedCount != 3 || alice.BestGame != "gunny" || alice.RankTier.ID != "platinum" {
		t.Fatalf("unexpected rank #2 Alice: %+v", alice)
	}
	if len(alice.Games) != 3 || alice.Games["gunny"].RankTier.ID != "platinum" || alice.Games["uno"].RankTier.ID != "gold" {
		t.Fatalf("unexpected Alice per-game snapshots: %+v", alice.Games)
	}
	if resp.MyEntry == nil || resp.MyEntry.PlayerID != "u-minh" || resp.MyEntry.Rank != 3 || resp.MyEntry.RankTier.ID != "bronze" {
		t.Fatalf("unexpected myEntry: %+v", resp.MyEntry)
	}

	// Search preserves unscoped myEntry rank!
	searchResp := AggregateArcadeLeaderboard(rows, ArcadeLeaderboardQuery{Search: "Bob"}, "user", "u-minh")
	if searchResp.Total != 1 || len(searchResp.Entries) != 1 || searchResp.Entries[0].PlayerID != "g-bob" {
		t.Fatalf("unexpected search results: %+v", searchResp)
	}
	if searchResp.MyEntry == nil || searchResp.MyEntry.Rank != 3 {
		t.Fatalf("expected unscoped myEntry rank=3 during search, got %+v", searchResp.MyEntry)
	}

	// Game filter + sort=games_played
	gameResp := AggregateArcadeLeaderboard(rows, ArcadeLeaderboardQuery{Game: "gunny", Sort: "games_played"}, "user", "u-alice")
	if gameResp.Total != 2 || gameResp.Entries[0].PlayerID != "u-alice" || gameResp.Entries[1].PlayerID != "g-bob" {
		t.Fatalf("unexpected game+games_played response: %+v", gameResp)
	}

	// ProfileRanks: Alice is ranked in monopoly (#1/1), gunny (#2/2), uno (#1/1), and unranked (rank=0) in kittens/bomber/ludo.
	profile := BuildProfileRanks(rows, "user", "u-alice")
	if profile.TotalArcadePlayers != 3 || profile.Overall == nil || profile.Overall.Rank != 2 {
		t.Fatalf("unexpected profile overall: total=%d overall=%+v", profile.TotalArcadePlayers, profile.Overall)
	}
	if len(profile.Games) != 12 {
		t.Fatalf("expected all 12 games in profile ranks, got %d", len(profile.Games))
	}
	for _, bg := range []string{"chess", "xiangqi", "domino", "go"} {
		if b := profile.Games[bg]; b.Ranked || b.Rank != 0 || b.Elo != 1200 {
			t.Fatalf("expected unranked %s rank=0, got %+v", bg, b)
		}
	}
	if sg := profile.Games["skygarden"]; sg.Ranked || sg.Rank != 0 || sg.Elo != 1200 {
		t.Fatalf("expected unranked skygarden rank=0, got %+v", sg)
	}
	if bc := profile.Games["baucua"]; bc.Ranked || bc.Rank != 0 || bc.Elo != 1200 {
		t.Fatalf("expected unranked baucua rank=0, got %+v", bc)
	}
	if g := profile.Games["gunny"]; !g.Ranked || g.Rank != 2 || g.TotalPlayers != 2 || g.Elo != 1500 || g.RankTier.ID != "platinum" {
		t.Fatalf("unexpected Alice gunny summary: %+v", g)
	}
	if l := profile.Games["ludo"]; l.Ranked || l.Rank != 0 || l.TotalPlayers != 1 || l.Elo != 1200 || l.RankTier.ID != "silver" {
		t.Fatalf("expected unranked ludo rank=0, got %+v", l)
	}
}

func TestPostgresLeaderboardV2AndGlobalHallOfFameIntegration(t *testing.T) {
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		dbURL = "postgres://cnc_blog:cnc_blog_pw@127.0.0.1:54329/cnc_blog?connect_timeout=2"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := db.CreateLazyPool(ctx, dbURL)
	if err != nil {
		t.Skipf("skipping live PG leaderboard v2 test: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Skipf("skipping live PG leaderboard v2 test (unreachable): %v", err)
	}
	tmpSchema := fmt.Sprintf("test_mg_lbv2_%d", time.Now().UnixNano())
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

	now := time.Now().UTC()
	u1 := base.GenerateUUID()
	u2 := base.GenerateUUID()

	// 1. Gunny v2 boss_rush victory for u1 (with kills & pvp/pve metadata).
	if recErr := RecordCompletedGunnyMatch(ctx, scopedPool, GunnyMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "GNRUSH", Mode: "boss_raid", PvEMode: "boss_rush",
		MapID: "gulu", BossID: "sky_dragon", WinnerPlayerType: "user", WinnerPlayerID: &u1, WinnerName: "Alpha Gunner",
		TotalTurns: 18, DurationSeconds: 210, CreatedAt: now.Add(-4 * time.Minute), FinishedAt: now,
		Players: []GunnyMatchPlayerInput{{
			PlayerType: "user", PlayerID: &u1, DisplayName: "Alpha Gunner", Username: "alpha",
			Team: 1, WeaponID: "luudan", AvatarID: "knight", Placement: 1,
			DamageDealt: 9500, Kills: 4, PitKOs: 2, BestHit: 880, BossKilled: true, Score: 24000, EloDelta: 45,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedGunnyMatch: %v", recErr)
	}

	gPage, appErr := QueryGunnyLeaderboard(ctx, scopedPool, GunnyLeaderboardQuery{Mode: "boss_rush", Sort: "total_kills", Search: "Alpha"})
	if appErr != nil || gPage.Total != 1 || gPage.Entries[0].TotalKills != 4 || gPage.Entries[0].BossRushClears != 1 || gPage.Entries[0].PeakElo != 1245 || gPage.Entries[0].RankTier.ID != "silver" {
		t.Fatalf("unexpected Gunny v2 leaderboard: (%+v, %v)", gPage, appErr)
	}

	// 2. UNO no_mercy loss for u2 -> MUST still appear in mode=no_mercy and see myEntry!
	if recErr := RecordCompletedUnoMatch(ctx, scopedPool, UnoMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "UNOMRC", Mode: "no_mercy", Status: "finished",
		RoundsPlayed: 1, TurnsPlayed: 22, WinnerPlayerType: "user", WinnerPlayerID: &u1, WinnerName: "Alpha Gunner",
		WinningScore: 310, DurationSec: 120, StartedAt: now.Add(-2 * time.Minute), FinishedAt: now,
		Players: []UnoMatchPlayerInput{
			{SeatIndex: 0, PlayerType: "user", PlayerID: &u1, DisplayName: "Alpha Gunner", Username: "alpha", FinalRank: 1, FinalScore: 310, MercyKOs: 2, EloBefore: 1200, EloAfter: 1230, EloDelta: 30},
			{SeatIndex: 1, PlayerType: "user", PlayerID: &u2, DisplayName: "Beta Runner", Username: "beta", FinalRank: 2, FinalScore: 0, MercyEliminated: true, EloBefore: 1200, EloAfter: 1170, EloDelta: -30},
		},
	}); recErr != nil {
		t.Fatalf("RecordCompletedUnoMatch: %v", recErr)
	}
	unoPage, appErr := QueryUnoLeaderboard(ctx, scopedPool, UnoLeaderboardQuery{Mode: "no_mercy", Sort: "mercy_kos"})
	if appErr != nil || unoPage.Total != 2 {
		t.Fatalf("expected 2 players (including 0-win u2) in UNO mode=no_mercy, got (%+v, %v)", unoPage, appErr)
	}
	u2Me, appErr := QueryMyUnoLeaderboardEntry(ctx, scopedPool, UnoLeaderboardQuery{Mode: "no_mercy", Search: "Alpha"}, "user", u2)
	if appErr != nil || u2Me == nil || u2Me.Rank != 2 {
		t.Fatalf("expected 0-win u2 myEntry rank=2 in UNO no_mercy during search, got (%+v, %v)", u2Me, appErr)
	}

	// 3. Bomber online_pvp vs ai_battle mode filter separation!
	if recErr := RecordCompletedBomberMatch(ctx, scopedPool, BomberMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "BMPAI1", Mode: "ai_battle", MapID: "cafe_plaza", StageReached: 1,
		WinnerPlayerType: "user", WinnerPlayerID: &u1, WinnerName: "Alpha Gunner", DurationSec: 90,
		StartedAt: now.Add(-2 * time.Minute), FinishedAt: now,
		Players: []BomberMatchPlayerInput{{
			SeatIndex: 0, PlayerType: "user", PlayerID: &u1, DisplayName: "Alpha Gunner", Username: "alpha",
			Placement: 1, Score: 4500, Kills: 3, EloBefore: 1200, EloAfter: 1225, EloDelta: 25,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedBomberMatch ai_battle: %v", recErr)
	}
	if recErr := RecordCompletedBomberMatch(ctx, scopedPool, BomberMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "BMPVP1", Mode: "online_pvp", MapID: "cafe_plaza", StageReached: 1,
		WinnerPlayerType: "user", WinnerPlayerID: &u2, WinnerName: "Beta Runner", DurationSec: 95,
		StartedAt: now.Add(-1 * time.Minute), FinishedAt: now,
		Players: []BomberMatchPlayerInput{{
			SeatIndex: 0, PlayerType: "user", PlayerID: &u2, DisplayName: "Beta Runner", Username: "beta",
			Placement: 1, Score: 5200, Kills: 2, EloBefore: 1200, EloAfter: 1230, EloDelta: 30,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedBomberMatch online_pvp: %v", recErr)
	}
	pvpPage, appErr := QueryBomberLeaderboard(ctx, scopedPool, BomberLeaderboardQuery{Mode: "online_pvp"})
	if appErr != nil || pvpPage.Total != 1 || pvpPage.Entries[0].PlayerID != u2.String() {
		t.Fatalf("expected only u2 in Bomber mode=online_pvp, got (%+v, %v)", pvpPage, appErr)
	}
	aiPage, appErr := QueryBomberLeaderboard(ctx, scopedPool, BomberLeaderboardQuery{Mode: "ai_battle"})
	if appErr != nil || aiPage.Total != 1 || aiPage.Entries[0].PlayerID != u1.String() {
		t.Fatalf("expected only u1 in Bomber mode=ai_battle, got (%+v, %v)", aiPage, appErr)
	}

	// 4. Ludo mode wins populated!
	if recErr := RecordCompletedLudoMatch(ctx, scopedPool, LudoMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "LDTRB1", Mode: "turbo_arcade", BoardTheme: "royal_wood",
		WinnerPlayerType: "user", WinnerPlayerID: &u2, WinnerName: "Beta Runner", TotalTurns: 40, TotalCaptures: 3, DurationSec: 160,
		StartedAt: now.Add(-3 * time.Minute), FinishedAt: now,
		Players: []LudoMatchPlayerInput{{
			SeatIndex: 0, PlayerType: "user", PlayerID: &u2, DisplayName: "Beta Runner", Username: "beta",
			Placement: 1, HorsesFinished: 4, Captures: 3, Score: 600, EloBefore: 1200, EloAfter: 1235, EloDelta: 35,
		}},
	}); recErr != nil {
		t.Fatalf("RecordCompletedLudoMatch: %v", recErr)
	}
	lPage, appErr := QueryLudoLeaderboard(ctx, scopedPool, LudoLeaderboardQuery{Mode: "turbo_arcade"})
	if appErr != nil || lPage.Total != 1 || lPage.Entries[0].TurboArcadeWins != 1 || lPage.Entries[0].ClassicVNWins != 0 {
		t.Fatalf("unexpected Ludo mode wins: (%+v, %v)", lPage, appErr)
	}

	// 5. Global Hall of Fame & Profile Ranks from PostgreSQL!
	globalResp, appErr := QueryArcadeLeaderboard(ctx, scopedPool, ArcadeLeaderboardQuery{}, "user", u1.String())
	if appErr != nil || globalResp.Total != 2 || globalResp.MyEntry == nil || globalResp.MyEntry.GamesPlayedCount != 3 {
		t.Fatalf("unexpected PG QueryArcadeLeaderboard: (%+v, %v)", globalResp, appErr)
	}
	ranksResp, appErr := QueryProfileRanks(ctx, scopedPool, "user", u1.String())
	if appErr != nil || ranksResp.TotalArcadePlayers != 2 || ranksResp.Overall == nil || ranksResp.Games["gunny"].Rank != 1 || ranksResp.Games["ludo"].Ranked || ranksResp.Games["ludo"].Rank != 0 {
		t.Fatalf("unexpected PG QueryProfileRanks: (%+v, %v)", ranksResp, appErr)
	}
}
