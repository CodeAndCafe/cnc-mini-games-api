package gunny

import "math"

// MapSpec defines one of the 5 iconic Gunny II arenas (Section 3.3),
// with 4 validated Team 1 spawns, 4 Team 2 spawns, and 4 spread FFA spawns.
type MapSpec struct {
	ID            MapID   `json:"id"`
	NameVi        string  `json:"nameVi"`
	NameEn        string  `json:"nameEn"`
	Weight        float64 `json:"weight"`
	DragIndex     float64 `json:"dragIndex"`
	WindMinTenths int     `json:"windMinTenths"`
	WindMaxTenths int     `json:"windMaxTenths"`
	WindStepMax   int     `json:"windStepMax"`
	Team1SpawnsX  []int   `json:"team1SpawnsX"`
	Team1SpawnsY  []int   `json:"team1SpawnsY"`
	Team2SpawnsX  []int   `json:"team2SpawnsX"`
	Team2SpawnsY  []int   `json:"team2SpawnsY"`
	FfaSpawnsX    []int   `json:"ffaSpawnsX"`
	FfaSpawnsY    []int   `json:"ffaSpawnsY"`
	BossSpawnX    int     `json:"bossSpawnX"`
	BossSpawnY    int     `json:"bossSpawnY"`
	DefaultBossID BossID  `json:"defaultBossId,omitempty"`
}

var mapCatalog = map[MapID]MapSpec{
	MapBridge: {
		ID: MapBridge, NameVi: "Cầu Treo Gà Rừng", NameEn: "Jungle Suspension Bridge",
		Weight: MapWeight, DragIndex: MapDrag, WindMinTenths: -35, WindMaxTenths: 35, WindStepMax: 10,
		Team1SpawnsX: []int{150, 260, 360, 500}, Team1SpawnsY: []int{475, 475, 495, 535},
		Team2SpawnsX: []int{1450, 1340, 1240, 1100}, Team2SpawnsY: []int{475, 475, 495, 535},
		FfaSpawnsX: []int{190, 580, 1020, 1410}, FfaSpawnsY: []int{475, 525, 525, 475},
		BossSpawnX: 1430, BossSpawnY: 470,
		DefaultBossID: BossSkyDragon,
	},
	MapGulu: {
		ID: MapGulu, NameVi: "Vương Quốc Gà", NameEn: "Gulu Chicken Kingdom",
		Weight: MapWeight, DragIndex: MapDrag, WindMinTenths: -32, WindMaxTenths: 32, WindStepMax: 10,
		Team1SpawnsX: []int{150, 270, 390, 500}, Team1SpawnsY: []int{530, 530, 530, 530},
		Team2SpawnsX: []int{1440, 1320, 1180, 960}, Team2SpawnsY: []int{485, 485, 485, 485},
		FfaSpawnsX: []int{170, 500, 880, 1380}, FfaSpawnsY: []int{530, 530, 480, 485},
		BossSpawnX: 1280, BossSpawnY: 460,
		DefaultBossID: BossGuluKing,
	},
	MapAntCave: {
		ID: MapAntCave, NameVi: "Hang Kiến Cổ Đại", NameEn: "Ancient Ant Cave",
		Weight: MapWeight, DragIndex: MapDrag, WindMinTenths: -25, WindMaxTenths: 25, WindStepMax: 9,
		Team1SpawnsX: []int{145, 265, 420, 540}, Team1SpawnsY: []int{550, 550, 445, 445},
		Team2SpawnsX: []int{1440, 1310, 1150, 840}, Team2SpawnsY: []int{485, 485, 490, 430},
		FfaSpawnsX: []int{180, 460, 830, 1360}, FfaSpawnsY: []int{550, 445, 430, 485},
		BossSpawnX: 1310, BossSpawnY: 440,
		DefaultBossID: BossAntQueen,
	},
	MapIcePeak: {
		ID: MapIcePeak, NameVi: "Băng Đảo Tuyết Sơn", NameEn: "Frost Peak Citadel",
		Weight: MapWeight, DragIndex: MapDrag, WindMinTenths: -40, WindMaxTenths: 40, WindStepMax: 13,
		Team1SpawnsX: []int{150, 270, 410, 670}, Team1SpawnsY: []int{500, 500, 480, 455},
		Team2SpawnsX: []int{1450, 1330, 1190, 930}, Team2SpawnsY: []int{500, 500, 480, 455},
		FfaSpawnsX: []int{180, 535, 1065, 1420}, FfaSpawnsY: []int{500, 515, 515, 500},
		BossSpawnX: 1410, BossSpawnY: 460,
		DefaultBossID: BossFrostEmpress,
	},
	MapVolcano: {
		ID: MapVolcano, NameVi: "Pháo Đài Hắc Ám", NameEn: "Dark Magma Fortress",
		Weight: MapWeight, DragIndex: MapDrag, WindMinTenths: -38, WindMaxTenths: 38, WindStepMax: 11,
		Team1SpawnsX: []int{140, 255, 375, 485}, Team1SpawnsY: []int{515, 515, 515, 520},
		Team2SpawnsX: []int{1440, 1320, 1170, 810}, Team2SpawnsY: []int{495, 495, 495, 475},
		FfaSpawnsX: []int{180, 580, 810, 1360}, FfaSpawnsY: []int{515, 535, 475, 495},
		BossSpawnX: 1280, BossSpawnY: 470,
		DefaultBossID: BossMathias,
	},
}

// OrderedMapIDs lists all 5 arenas in stable order.
var OrderedMapIDs = []MapID{MapBridge, MapGulu, MapAntCave, MapIcePeak, MapVolcano}

func IsValidMapID(id MapID) bool {
	_, ok := mapCatalog[id]
	return ok
}

func GetMapSpec(id MapID) MapSpec {
	if m, ok := mapCatalog[id]; ok {
		return m
	}
	return mapCatalog[MapBridge]
}

// GenerateMapTerrain deterministically constructs the dual-layer (fore + bedrock) 1-bit terrain
// matching the Web/Mobile client terrain generator bit-for-bit.
func GenerateMapTerrain(mapID MapID) *TerrainMask {
	t := NewTerrainMask()
	switch mapID {
	case MapGulu:
		buildGuluCastleTerrain(t)
	case MapAntCave:
		buildAntCaveTerrain(t)
	case MapIcePeak:
		buildIcePeakTerrain(t)
	case MapVolcano:
		buildVolcanoTerrain(t)
	default:
		buildBridgeTerrain(t)
	}
	return t
}

func buildBridgeTerrain(t *TerrainMask) {
	// Left cliff: diggable top terrace + outer bedrock anchor
	t.FillCurveBand(40, 410, false,
		func(x float64) float64 {
			extra := 0.0
			if x > 330 {
				extra = (x - 330) * 0.45
			}
			return 475 + math.Sin(x*0.015)*14 + extra
		},
		func(x float64) float64 {
			return 700 - math.Max(0, (x-240)*0.72)
		},
	)
	t.FillRectBedrock(40, 620, 210, 720)

	// Right cliff: mirror of left cliff
	t.FillCurveBand(1190, 1560, false,
		func(x float64) float64 {
			extra := 0.0
			if x < 1270 {
				extra = (1270 - x) * 0.45
			}
			return 475 + math.Sin((1600-x)*0.015)*14 + extra
		},
		func(x float64) float64 {
			return 700 - math.Max(0, (1360-x)*0.72)
		},
	)
	t.FillRectBedrock(1390, 620, 1560, 720)

	// Iconic thin 72px suspended catenary bridge (100% diggable for Pit-KOs!)
	t.FillCurveBand(365, 1235, false,
		func(x float64) float64 {
			norm := (x - 800) / 435.0
			return 546 - (1-norm*norm)*28 + math.Sin(x*0.03)*3
		},
		func(x float64) float64 {
			norm := (x - 800) / 435.0
			return 618 - (1-norm*norm)*28
		},
	)

	// Small decorative central arch stone island above bridge
	t.FillCurveBand(715, 885, false,
		func(x float64) float64 { return 480 + math.Abs(x-800)*0.42 },
		func(float64) float64 { return 552 },
	)
}

func buildGuluCastleTerrain(t *TerrainMask) {
	// Left royal courtyard
	t.FillCurveBand(50, 545, false,
		func(x float64) float64 { return 538 + math.Sin(x*0.014)*12 },
		func(x float64) float64 { return 790 - math.Max(0, (x-420)*1.1) },
	)
	t.FillRectBedrock(60, 690, 390, 790)

	// Thin moat bridge
	t.FillCurveBand(525, 725, false,
		func(x float64) float64 { return 552 + math.Sin(x*0.02)*4 },
		func(float64) float64 { return 622 },
	)

	// Central stone citadel arch terrace
	t.FillCurveBand(705, 1060, false,
		func(x float64) float64 { return 486 + math.Cos((x-880)*0.015)*14 },
		func(float64) float64 { return 730 },
	)
	t.CarveEllipseFore(882, 710, 118, 96)

	// Right elevated throne for Boss Gulu King
	t.FillCurveBand(1040, 1550, false,
		func(x float64) float64 { return 488 + math.Sin(x*0.012)*10 },
		func(float64) float64 { return 810 },
	)
	t.FillRectBedrock(1080, 640, 1540, 810)
}

func buildAntCaveTerrain(t *TerrainMask) {
	// Left lower chamber ledge
	t.FillCurveBand(45, 565, false,
		func(x float64) float64 { return 555 + math.Sin(x*0.018)*14 },
		func(x float64) float64 { return 780 - math.Max(0, (x-460)*1.2) },
	)
	t.FillRectBedrock(55, 690, 340, 780)

	// Mid-left elevated amber shelf
	t.FillCurveBand(310, 625, false,
		func(x float64) float64 { return 448 + math.Sin(x*0.025)*8 },
		func(float64) float64 { return 508 },
	)

	// Central amber chasm bridge (thin 82px diggable)
	t.FillCurveBand(545, 910, false,
		func(x float64) float64 { return 586 + math.Sin(x*0.02)*10 },
		func(float64) float64 { return 668 },
	)

	// Upper central stalactite island
	t.FillCurveBand(685, 965, false,
		func(x float64) float64 { return 430 + math.Abs(x-825)*0.14 },
		func(float64) float64 { return 488 },
	)

	// Ant Queen brood chamber (right side with bedrock base)
	t.FillCurveBand(890, 1555, false,
		func(x float64) float64 {
			if x < 1120 {
				return 568 - (x-890)*0.35
			}
			return 488 + math.Sin(x*0.014)*10
		},
		func(float64) float64 { return 805 },
	)
	t.FillRectBedrock(1110, 615, 1550, 805)
}

func buildIcePeakTerrain(t *TerrainMask) {
	// Left alpine snow spire
	t.FillCurveBand(45, 510, false,
		func(x float64) float64 {
			sub := 0.0
			if x > 370 {
				sub = (x - 370) * 0.28
			}
			return 502 + math.Sin(x*0.018)*16 - sub
		},
		func(x float64) float64 { return 720 - math.Max(0, (x-310)*0.95) },
	)
	t.FillRectBedrock(55, 635, 250, 725)

	// Right alpine snow spire
	t.FillCurveBand(1090, 1555, false,
		func(x float64) float64 {
			sub := 0.0
			if x < 1230 {
				sub = (1230 - x) * 0.28
			}
			return 502 + math.Sin((1600-x)*0.018)*16 - sub
		},
		func(x float64) float64 { return 720 - math.Max(0, (1290-x)*0.95) },
	)
	t.FillRectBedrock(1350, 635, 1545, 725)

	// Floating crystalline central glacier island
	t.FillCurveBand(585, 1015, false,
		func(x float64) float64 { return 456 + math.Cos((x-800)*0.015)*14 },
		func(x float64) float64 { return 552 - math.Abs(x-800)*0.12 },
	)

	// Twin thin icy bridges linking peaks to glacier
	t.FillCurveBand(475, 610, false,
		func(float64) float64 { return 520 },
		func(float64) float64 { return 578 },
	)
	t.FillCurveBand(990, 1125, false,
		func(float64) float64 { return 520 },
		func(float64) float64 { return 578 },
	)
}

func buildVolcanoTerrain(t *TerrainMask) {
	// Left obsidian bastion
	t.FillCurveBand(45, 515, false,
		func(x float64) float64 { return 522 + math.Sin(x*0.016)*14 },
		func(x float64) float64 { return 770 - math.Max(0, (x-360)*1.05) },
	)
	t.FillRectBedrock(55, 650, 315, 770)

	// Left narrow basalt bridge over magma pit
	t.FillCurveBand(495, 745, false,
		func(x float64) float64 { return 544 + math.Sin(x*0.025)*6 },
		func(float64) float64 { return 618 },
	)

	// Central volcanic obsidian spire
	t.FillCurveBand(725, 895, false,
		func(x float64) float64 { return 478 + math.Abs(x-810)*0.24 },
		func(float64) float64 { return 680 },
	)
	t.FillRectBedrock(775, 595, 845, 680)

	// Right basalt bridge
	t.FillCurveBand(875, 1090, false,
		func(x float64) float64 { return 538 + math.Sin(x*0.025)*6 },
		func(float64) float64 { return 612 },
	)

	// Mathias's Dark Magma Throne (bedrock core under boss)
	t.FillCurveBand(1070, 1555, false,
		func(x float64) float64 { return 498 + math.Sin(x*0.014)*12 },
		func(float64) float64 { return 810 },
	)
	t.FillRectBedrock(1095, 625, 1545, 810)
}
