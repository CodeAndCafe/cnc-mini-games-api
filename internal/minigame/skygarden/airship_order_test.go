package skygarden

import "testing"

// An airship must never ask for goods the player cannot grow yet: hybrids need the
// breeding bench, and locked tiers have no plots or seeds.
func TestAirshipOnlyAsksForGrowableGoods(t *testing.T) {
	machines := map[string]*MachineState{}
	for _, m := range MachineCatalog {
		machines[m.ID] = &MachineState{MachineID: m.ID, Owned: true}
	}
	for tiers := 1; tiers <= 10; tiers++ {
		for seq := 1; seq <= 200; seq++ {
			order := generateAirshipOrder(uint32(tiers*7919), seq, tiers, machines)
			for _, c := range order.Crates {
				ids := []string{c.ItemID}
				if c.ItemKind == "product" {
					ids = ids[:0]
					for id := range ProductByID[c.ItemID].Ingredients {
						ids = append(ids, id)
					}
				}
				for _, id := range ids {
					if p := PlantByID[id]; p.IsHybrid || p.Tier >= tiers {
						t.Fatalf("tiers=%d seq=%d: crate asks for %s, which needs %s", tiers, seq, c.ItemID, id)
					}
				}
			}
		}
	}
}
