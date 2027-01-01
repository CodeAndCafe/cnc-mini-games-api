package minigamehandler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/models/base"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
)

func TestArcadeLeaderboardAndProfileRanksHandlers(t *testing.T) {
	st := newTestState(t)
	mux := newTestMux(st)
	now := time.Now().UTC()

	// Seed two registered users and one signed guest across all 6 mini-games in memory.
	user1ID, user1Token := signUserJWT(t, st, "alice")
	user2ID := base.GenerateUUID()
	guest := managerForState(st).createMemGuest("Khách Cao Thủ")
	guestID := guest.ID
	guestToken := st.CookieSigner.Sign(guestID.String())

	// 1. Monopoly: user1 wins online_pvp (official), guest loses solo_ai (official)
	managerForState(st).recordMemMatch(mgmodel.MatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "MN01", Mode: "online_pvp", RuleMode: "official",
		WinnerPlayerType: "user", WinnerPlayerID: &user1ID, WinnerName: "Alice Pro", TotalTurns: 30,
		CreatedAt: now.Add(-10 * time.Minute), FinishedAt: now.Add(-5 * time.Minute),
		Players: []mgmodel.MatchPlayerInput{
			{PlayerType: "user", PlayerID: &user1ID, DisplayName: "Alice Pro", Username: "alice", Placement: 1, NetWorth: 50000, Score: 80000, EloDelta: 120},
			{PlayerType: "user", PlayerID: &user2ID, DisplayName: "Bob Rival", Username: "bob", Placement: 2, NetWorth: 12000, Score: 20000, EloDelta: -30},
		},
	})
	managerForState(st).recordMemMatch(mgmodel.MatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "MN02", Mode: "solo_ai", RuleMode: "official",
		WinnerPlayerType: "bot", WinnerName: "Bot", TotalTurns: 25,
		CreatedAt: now.Add(-8 * time.Minute), FinishedAt: now.Add(-4 * time.Minute),
		Players: []mgmodel.MatchPlayerInput{
			{PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName, Placement: 2, NetWorth: 9000, Score: 15000, EloDelta: -25},
		},
	})

	// 2. Gunny II: user1 wins boss_rush (4 kills), guest wins pvp_4p_ffa (2 kills)
	gunnyManagerForState(st).recordMemGunnyMatch(mgmodel.GunnyMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "GN01", Mode: "boss_raid", PvEMode: "boss_rush", MapID: "gulu", BossID: "sky_dragon",
		WinnerPlayerType: "user", WinnerPlayerID: &user1ID, WinnerName: "Alice Pro",
		CreatedAt: now.Add(-6 * time.Minute), FinishedAt: now.Add(-3 * time.Minute),
		Players: []mgmodel.GunnyMatchPlayerInput{
			{PlayerType: "user", PlayerID: &user1ID, DisplayName: "Alice Pro", Username: "alice", Placement: 1, Kills: 4, DamageDealt: 8500, BossKilled: true, Score: 21000, EloDelta: 140},
		},
	})
	gunnyManagerForState(st).recordMemGunnyMatch(mgmodel.GunnyMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "GN02", Mode: "online_pvp", PvPFormat: "ffa", MapID: "forest",
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		CreatedAt: now.Add(-5 * time.Minute), FinishedAt: now.Add(-2 * time.Minute),
		Players: []mgmodel.GunnyMatchPlayerInput{
			{PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName, Placement: 1, Kills: 2, DamageDealt: 4200, Score: 11000, EloDelta: 80},
		},
	})

	// 3. UNO: user1 wins no_mercy (2 mercy KOs), user2 loses no_mercy (0 wins - MUST still appear in mode=no_mercy!)
	unoManagerForState(st).recordMemUnoMatch(mgmodel.UnoMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "UN01", Mode: "no_mercy", Status: "finished",
		WinnerPlayerType: "user", WinnerPlayerID: &user1ID, WinnerName: "Alice Pro",
		StartedAt: now.Add(-4 * time.Minute), FinishedAt: now.Add(-2 * time.Minute),
		Players: []mgmodel.UnoMatchPlayerInput{
			{SeatIndex: 0, PlayerType: "user", PlayerID: &user1ID, DisplayName: "Alice Pro", Username: "alice", FinalRank: 1, FinalScore: 400, MercyKOs: 2, EloBefore: 1200, EloAfter: 1260, EloDelta: 60},
			{SeatIndex: 1, PlayerType: "user", PlayerID: &user2ID, DisplayName: "Bob Rival", Username: "bob", FinalRank: 2, FinalScore: 0, MercyEliminated: true, EloBefore: 1200, EloAfter: 1170, EloDelta: -30},
		},
	})

	// 4. Kittens: user2 plays chaos (0 wins, 3 combos), guest wins chaos (1 combo)
	kittensManagerForState(st).recordMemKittensMatch(mgmodel.KittensMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "KT01", Mode: "chaos", Status: "finished",
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		StartedAt: now.Add(-4 * time.Minute), FinishedAt: now.Add(-1 * time.Minute),
		Players: []mgmodel.KittensMatchPlayerInput{
			{SeatIndex: 0, PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName, FinalRank: 1, Survived: true, CombosPlayed: 1, EloBefore: 1200, EloAfter: 1240, EloDelta: 40},
			{SeatIndex: 1, PlayerType: "user", PlayerID: &user2ID, DisplayName: "Bob Rival", Username: "bob", FinalRank: 2, Survived: false, CombosPlayed: 3, EloBefore: 1200, EloAfter: 1180, EloDelta: -20},
		},
	})

	// 5. Bomber: user1 plays ai_battle, guest plays online_pvp
	bomberManagerForState(st).recordMemBomberMatch(mgmodel.BomberMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "BM01", Mode: "ai_battle", MapID: "cafe_plaza",
		WinnerPlayerType: "user", WinnerPlayerID: &user1ID, WinnerName: "Alice Pro",
		StartedAt: now.Add(-3 * time.Minute), FinishedAt: now.Add(-1 * time.Minute),
		Players: []mgmodel.BomberMatchPlayerInput{
			{SeatIndex: 0, PlayerType: "user", PlayerID: &user1ID, DisplayName: "Alice Pro", Username: "alice", Placement: 1, Score: 5000, Kills: 3, EloBefore: 1200, EloAfter: 1240, EloDelta: 40},
		},
	})
	bomberManagerForState(st).recordMemBomberMatch(mgmodel.BomberMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "BM02", Mode: "online_pvp", MapID: "cafe_plaza",
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		StartedAt: now.Add(-2 * time.Minute), FinishedAt: now,
		Players: []mgmodel.BomberMatchPlayerInput{
			{SeatIndex: 0, PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName, Placement: 1, Score: 6000, Kills: 4, EloBefore: 1200, EloAfter: 1255, EloDelta: 55},
		},
	})

	// 6. Ludo: guest wins turbo_arcade
	ludoManagerForState(st).recordMemLudoMatch(mgmodel.LudoMatchRecordInput{
		MatchID: base.GenerateUUID(), RoomCode: "LD01", Mode: "turbo_arcade", BoardTheme: "royal_wood",
		WinnerPlayerType: "guest", WinnerPlayerID: &guestID, WinnerName: guest.DisplayName,
		StartedAt: now.Add(-2 * time.Minute), FinishedAt: now,
		Players: []mgmodel.LudoMatchPlayerInput{
			{SeatIndex: 0, PlayerType: "guest", PlayerID: &guestID, DisplayName: guest.DisplayName, Placement: 1, HorsesFinished: 4, Captures: 2, Score: 600, EloBefore: 1200, EloAfter: 1250, EloDelta: 50},
		},
	})

	// --- Verify Monopoly v2 (filter=member alias, mode=online_pvp, search preserving unscoped myEntry rank, rankTier) ---
	{
		req := httptest.NewRequest(http.MethodGet, "/api/minigames/monopoly/leaderboard?filter=member&mode=online_pvp&search=Bob", nil)
		req.Header.Set("Authorization", "Bearer "+user1Token)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("monopoly leaderboard status = %d body=%s", rr.Code, rr.Body.String())
		}
		var body mgmodel.LeaderboardResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode monopoly leaderboard: %v", err)
		}
		if body.Total != 1 || len(body.Entries) != 1 || body.Entries[0].PlayerID != user2ID.String() {
			t.Fatalf("unexpected monopoly filtered entries: %+v", body)
		}
		if body.MyEntry == nil || body.MyEntry.Rank != 1 || body.MyEntry.RankTier.ID != "gold" || body.MyEntry.PeakElo != 1320 || body.MyEntry.BestStreak != 1 {
			t.Fatalf("unexpected monopoly myEntry: %+v", body.MyEntry)
		}
	}

	// --- Verify Gunny v2 (mode=boss_rush vs mode=pvp_4p_ffa, sort=total_kills, search, rankTier) ---
	{
		req := httptest.NewRequest(http.MethodGet, "/api/minigames/gunny/leaderboard?mode=boss_rush&sort=total_kills", nil)
		req.Header.Set("Authorization", "Bearer "+user1Token)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("gunny leaderboard status = %d", rr.Code)
		}
		var body mgmodel.GunnyLeaderboardResponse
		_ = json.Unmarshal(rr.Body.Bytes(), &body)
		if body.Total != 1 || body.Entries[0].BossRushClears != 1 || body.Entries[0].TotalKills != 4 || body.Entries[0].RankTier.ID != "gold" {
			t.Fatalf("unexpected gunny boss_rush response: %+v", body)
		}

		reqFFA := httptest.NewRequest(http.MethodGet, "/api/minigames/gunny/leaderboard?mode=pvp_4p_ffa", nil)
		reqFFA.Header.Set("Authorization", "Bearer "+user1Token)
		rrFFA := httptest.NewRecorder()
		mux.ServeHTTP(rrFFA, reqFFA)
		var bodyFFA mgmodel.GunnyLeaderboardResponse
		_ = json.Unmarshal(rrFFA.Body.Bytes(), &bodyFFA)
		if bodyFFA.Total != 1 || bodyFFA.Entries[0].PlayerID != guestID.String() || bodyFFA.Entries[0].PvPWins != 1 {
			t.Fatalf("unexpected gunny pvp_4p_ffa response: %+v", bodyFFA)
		}
	}

	// --- Verify UNO 0-win player in mode=no_mercy + sort=mercy_kos ---
	{
		req := httptest.NewRequest(http.MethodGet, "/api/minigames/uno/leaderboard?mode=no_mercy&sort=mercy_kos", nil)
		req.Header.Set("Authorization", "Bearer "+user1Token)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		var body mgmodel.UnoLeaderboardResponse
		_ = json.Unmarshal(rr.Body.Bytes(), &body)
		if body.Total != 2 || body.Entries[0].MercyKOs != 2 || body.Entries[0].RankTier.ID != "silver" {
			t.Fatalf("unexpected uno no_mercy response: %+v", body)
		}
	}

	// --- Verify Kittens 0-win player in mode=chaos + sort=combos_played ---
	{
		req := httptest.NewRequest(http.MethodGet, "/api/minigames/kittens/leaderboard?mode=chaos&sort=combos_played", nil)
		req.Header.Set("Authorization", "Bearer "+user1Token)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		var body mgmodel.KittensLeaderboardResponse
		_ = json.Unmarshal(rr.Body.Bytes(), &body)
		if body.Total != 2 || body.Entries[0].PlayerID != user2ID.String() || body.Entries[0].CombosPlayed != 3 || body.Entries[0].RankTier.ID != "silver" {
			t.Fatalf("unexpected kittens chaos combos response: %+v", body)
		}
	}

	// --- Verify Bomber mode=online_pvp & mode=ai_battle + myEntry search-rank preservation ---
	{
		req := httptest.NewRequest(http.MethodGet, "/api/minigames/bomber/leaderboard?mode=online_pvp", nil)
		req.Header.Set("Authorization", "Bearer "+user1Token)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		var body mgmodel.BomberLeaderboardResponse
		_ = json.Unmarshal(rr.Body.Bytes(), &body)
		if body.Total != 1 || body.Entries[0].PlayerID != guestID.String() || body.Entries[0].RankTier.ID != "silver" {
			t.Fatalf("unexpected bomber online_pvp response: %+v", body)
		}

		// Searching for Guest while signed in as user1 must still return user1's unscoped rank #2!
		reqSearch := httptest.NewRequest(http.MethodGet, "/api/minigames/bomber/leaderboard?search=Cao", nil)
		reqSearch.Header.Set("Authorization", "Bearer "+user1Token)
		rrSearch := httptest.NewRecorder()
		mux.ServeHTTP(rrSearch, reqSearch)
		var bodySearch mgmodel.BomberLeaderboardResponse
		_ = json.Unmarshal(rrSearch.Body.Bytes(), &bodySearch)
		if bodySearch.Total != 1 || bodySearch.MyEntry == nil || bodySearch.MyEntry.PlayerID != user1ID.String() || bodySearch.MyEntry.Rank != 2 {
			t.Fatalf("expected unscoped bomber myEntry rank=2 during search, got %+v", bodySearch)
		}
	}

	// --- Verify Ludo classicVnWins / turboArcadeWins + rankTier ---
	{
		req := httptest.NewRequest(http.MethodGet, "/api/minigames/ludo/leaderboard?mode=turbo_arcade", nil)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		var body mgmodel.LudoLeaderboardResponse
		_ = json.Unmarshal(rr.Body.Bytes(), &body)
		if body.Total != 1 || body.Entries[0].TurboArcadeWins != 1 || body.Entries[0].ClassicVNWins != 0 || body.Entries[0].RankTier.ID != "silver" {
			t.Fatalf("unexpected ludo response: %+v", body)
		}
	}

	// --- Verify Global Hall of Fame GET /api/minigames/leaderboard ---
	{
		req := httptest.NewRequest(http.MethodGet, "/api/minigames/leaderboard?filter=all&sort=arcade_power&limit=10", nil)
		req.Header.Set("Authorization", "Bearer "+user1Token)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("global leaderboard status = %d body=%s", rr.Code, rr.Body.String())
		}
		var body mgmodel.ArcadeLeaderboardResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode global leaderboard: %v", err)
		}
		if body.Total != 3 || len(body.Entries) != 3 {
			t.Fatalf("expected 3 arcade players, got total=%d entries=%d", body.Total, len(body.Entries))
		}
		if body.MyEntry == nil || body.MyEntry.PlayerID != user1ID.String() || body.MyEntry.GamesPlayedCount != 4 || body.MyEntry.RankTier.ID == "" {
			t.Fatalf("unexpected global myEntry: %+v", body.MyEntry)
		}
		// Check game filter + member filter (accepting registered alias; requires member auth for restricted game uno)
		reqGame := httptest.NewRequest(http.MethodGet, "/api/minigames/leaderboard?filter=registered&game=uno", nil)
		reqGame.Header.Set("Authorization", "Bearer "+user1Token)
		rrGame := httptest.NewRecorder()
		mux.ServeHTTP(rrGame, reqGame)
		var bodyGame mgmodel.ArcadeLeaderboardResponse
		_ = json.Unmarshal(rrGame.Body.Bytes(), &bodyGame)
		if bodyGame.Filter != "member" || bodyGame.Game != "uno" || bodyGame.Total != 2 {
			t.Fatalf("unexpected game-filtered global response: %+v", bodyGame)
		}
	}

	// --- Verify GET /api/minigames/profile/ranks (anonymous/guest scoped to 5 public games; registered JWT gets all 12) ---
	{
		// 1) Anonymous: overall=nil, only 5 public games exposed (ranked=false, rank=0; totalArcadePlayers=1 from public ludo)
		rrAnon := httptest.NewRecorder()
		mux.ServeHTTP(rrAnon, httptest.NewRequest(http.MethodGet, "/api/minigames/profile/ranks", nil))
		if rrAnon.Code != http.StatusOK {
			t.Fatalf("anon profile ranks status = %d", rrAnon.Code)
		}
		var anon mgmodel.ProfileRanksResponse
		_ = json.Unmarshal(rrAnon.Body.Bytes(), &anon)
		if anon.Overall != nil || anon.TotalArcadePlayers != 1 || len(anon.Games) != len(mgmodel.PublicArcadeGames) {
			t.Fatalf("unexpected anon profile ranks: %+v", anon)
		}
		for _, g := range mgmodel.PublicArcadeGames {
			if anon.Games[g].Ranked || anon.Games[g].Rank != 0 {
				t.Fatalf("expected unranked rank=0 for anon public game %s, got %+v", g, anon.Games[g])
			}
		}

		// 2) Guest via X-Minigame-Guest-Token header (sees only 5 public games; ranked in ludo)
		reqGuestHdr := httptest.NewRequest(http.MethodGet, "/api/minigames/profile/ranks", nil)
		reqGuestHdr.Header.Set("X-Minigame-Guest-Token", guestToken)
		rrGuestHdr := httptest.NewRecorder()
		mux.ServeHTTP(rrGuestHdr, reqGuestHdr)
		var gResp mgmodel.ProfileRanksResponse
		_ = json.Unmarshal(rrGuestHdr.Body.Bytes(), &gResp)
		if gResp.Overall == nil || gResp.Overall.PlayerID != guestID.String() || gResp.Overall.GamesPlayedCount != 1 || len(gResp.Games) != len(mgmodel.PublicArcadeGames) {
			t.Fatalf("unexpected guest header profile ranks: %+v", gResp)
		}
		if _, leaked := gResp.Games["uno"]; leaked {
			t.Fatalf("guest profile ranks leaked restricted game uno: %+v", gResp.Games)
		}
		if !gResp.Games["ludo"].Ranked || gResp.Games["ludo"].Rank != 1 || gResp.Games["ludo"].TotalPlayers != 1 {
			t.Fatalf("expected guest ludo rank=1/1, got %+v", gResp.Games["ludo"])
		}

		// 3) Guest via ?guestToken= query param
		rrGuestQ := httptest.NewRecorder()
		mux.ServeHTTP(rrGuestQ, httptest.NewRequest(http.MethodGet, "/api/minigames/profile/ranks?guestToken="+url.QueryEscape(guestToken), nil))
		var gQResp mgmodel.ProfileRanksResponse
		_ = json.Unmarshal(rrGuestQ.Body.Bytes(), &gQResp)
		if gQResp.Overall == nil || gQResp.Overall.PlayerID != guestID.String() || len(gQResp.Games) != len(mgmodel.PublicArcadeGames) {
			t.Fatalf("expected guest query param profile ranks, got %+v", gQResp)
		}

		// 4) Registered user via Bearer JWT (gets full 12 games)
		reqUser := httptest.NewRequest(http.MethodGet, "/api/minigames/profile/ranks", nil)
		reqUser.Header.Set("Authorization", "Bearer "+user1Token)
		rrUser := httptest.NewRecorder()
		mux.ServeHTTP(rrUser, reqUser)
		var uResp mgmodel.ProfileRanksResponse
		_ = json.Unmarshal(rrUser.Body.Bytes(), &uResp)
		if uResp.Overall == nil || uResp.Overall.PlayerID != user1ID.String() || len(uResp.Games) != 12 || uResp.Games["gunny"].Rank != 1 || uResp.Games["kittens"].Rank != 0 {
			t.Fatalf("unexpected user profile ranks: %+v", uResp)
		}
	}

	// --- Verify in-memory guest claim preserves higher guest PeakElo across UNO & Kittens ---
	{
		gClaim := managerForState(st).createMemGuest("Peak Guest")
		gClaimID := gClaim.ID
		uTargetID := base.GenerateUUID()
		unoManagerForState(st).recordMemUnoMatch(mgmodel.UnoMatchRecordInput{
			MatchID: uuid.New(), RoomCode: "UP1", Mode: "classic", Status: "finished",
			StartedAt: now, FinishedAt: now,
			Players: []mgmodel.UnoMatchPlayerInput{
				{PlayerType: "guest", PlayerID: &gClaimID, DisplayName: "Peak Guest", FinalRank: 1, EloBefore: 1200, EloAfter: 1650, EloDelta: 450},
				{PlayerType: "user", PlayerID: &uTargetID, DisplayName: "Target User", FinalRank: 2, EloBefore: 1200, EloAfter: 1210, EloDelta: 10},
			},
		})
		// Drop guest ELO back down to 1300 so PeakElo (1650) > EloRating (1300).
		unoManagerForState(st).recordMemUnoMatch(mgmodel.UnoMatchRecordInput{
			MatchID: uuid.New(), RoomCode: "UP2", Mode: "classic", Status: "finished",
			StartedAt: now, FinishedAt: now,
			Players: []mgmodel.UnoMatchPlayerInput{
				{PlayerType: "guest", PlayerID: &gClaimID, DisplayName: "Peak Guest", FinalRank: 2, EloBefore: 1650, EloAfter: 1300, EloDelta: -350},
			},
		})
		unoManagerForState(st).claimMemUnoGuestToUser(gClaimID, CallerIdentity{
			PlayerType: "user", PlayerID: uTargetID, DisplayName: "Target User", Username: "target",
		})
		resp := unoManagerForState(st).queryMemUnoLeaderboard(mgmodel.UnoLeaderboardQuery{}, &CallerIdentity{PlayerType: "user", PlayerID: uTargetID})
		if resp.MyEntry == nil || resp.MyEntry.PeakElo != 1650 {
			t.Fatalf("expected claimed UNO user PeakElo=1650 preserved from guest, got %+v", resp.MyEntry)
		}
	}
}
