package minigame

// RankTier describes one player's canonical 7-tier ELO rank badge and progress
// toward the next tier, shared 1:1 across API, Web, and Mobile.
type RankTier struct {
	ID          string `json:"id"`
	LabelVi     string `json:"labelVi"`
	MinElo      int    `json:"minElo"`
	NextTierElo *int   `json:"nextTierElo"`
	ProgressPct int    `json:"progressPct"`
}

func intPtr(v int) *int {
	return &v
}

func clampProgressPct(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

// ComputeRankTier maps an ELO or Arcade Power rating onto the canonical 7-tier Vietnamese rank scale:
//   - bronze (< 1150): Đồng
//   - silver (1150..1299): Bạc
//   - gold (1300..1449): Vàng
//   - platinum (1450..1599): Bạch Kim
//   - diamond (1600..1799): Kim Cương
//   - master (1800..1999): Cao Thủ
//   - challenger (>= 2000): Thách Đấu
func ComputeRankTier(elo int) RankTier {
	switch {
	case elo >= 2000:
		return RankTier{
			ID:          "challenger",
			LabelVi:     "Thách Đấu",
			MinElo:      2000,
			NextTierElo: nil,
			ProgressPct: 100,
		}
	case elo >= 1800:
		return RankTier{
			ID:          "master",
			LabelVi:     "Cao Thủ",
			MinElo:      1800,
			NextTierElo: intPtr(2000),
			ProgressPct: clampProgressPct(((elo-1800)*100)/200, 0, 99),
		}
	case elo >= 1600:
		return RankTier{
			ID:          "diamond",
			LabelVi:     "Kim Cương",
			MinElo:      1600,
			NextTierElo: intPtr(1800),
			ProgressPct: clampProgressPct(((elo-1600)*100)/200, 0, 99),
		}
	case elo >= 1450:
		return RankTier{
			ID:          "platinum",
			LabelVi:     "Bạch Kim",
			MinElo:      1450,
			NextTierElo: intPtr(1600),
			ProgressPct: clampProgressPct(((elo-1450)*100)/150, 0, 99),
		}
	case elo >= 1300:
		return RankTier{
			ID:          "gold",
			LabelVi:     "Vàng",
			MinElo:      1300,
			NextTierElo: intPtr(1450),
			ProgressPct: clampProgressPct(((elo-1300)*100)/150, 0, 99),
		}
	case elo >= 1150:
		return RankTier{
			ID:          "silver",
			LabelVi:     "Bạc",
			MinElo:      1150,
			NextTierElo: intPtr(1300),
			ProgressPct: clampProgressPct(((elo-1150)*100)/150, 0, 99),
		}
	default:
		pct := 0
		if elo > 0 {
			pct = clampProgressPct((elo*100)/1150, 0, 99)
		}
		return RankTier{
			ID:          "bronze",
			LabelVi:     "Đồng",
			MinElo:      0,
			NextTierElo: intPtr(1150),
			ProgressPct: pct,
		}
	}
}
