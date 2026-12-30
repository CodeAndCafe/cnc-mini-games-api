package domino

import (
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"
)

// FullDouble6Deck builds the canonical 28-tile Double-6 domino set (0-0 through 6-6).
func FullDouble6Deck() []Tile {
	deck := make([]Tile, 0, TotalTiles)
	for a := 0; a <= MaxPip; a++ {
		for b := a; b <= MaxPip; b++ {
			deck = append(deck, Tile{
				ID: canonicalTileID(a, b),
				A:  a,
				B:  b,
			})
		}
	}
	return deck
}

func canonicalTileID(a, b int) string {
	if a > b {
		a, b = b, a
	}
	return fmt.Sprintf("%d-%d", a, b)
}

// normalizeTileID accepts "a-b" or "b-a" and returns canonical "min-max" ID.
func normalizeTileID(raw string) (string, bool) {
	parts := strings.Split(strings.TrimSpace(raw), "-")
	if len(parts) != 2 {
		return "", false
	}
	a, errA := strconv.Atoi(parts[0])
	b, errB := strconv.Atoi(parts[1])
	if errA != nil || errB != nil {
		return "", false
	}
	if a < 0 || a > MaxPip || b < 0 || b > MaxPip {
		return "", false
	}
	return canonicalTileID(a, b), true
}

func shuffleDeck(deck []Tile, rng *rand.Rand) []Tile {
	out := make([]Tile, len(deck))
	copy(out, deck)
	rng.Shuffle(len(out), func(i, j int) {
		out[i], out[j] = out[j], out[i]
	})
	return out
}

func sortTiles(tiles []Tile) {
	sort.Slice(tiles, func(i, j int) bool {
		if tiles[i].A != tiles[j].A {
			return tiles[i].A < tiles[j].A
		}
		return tiles[i].B < tiles[j].B
	})
}

func handPipTotal(hand []Tile) int {
	total := 0
	for _, t := range hand {
		total += t.PipSum()
	}
	return total
}

func lowestSingleTilePip(hand []Tile) int {
	if len(hand) == 0 {
		return 0
	}
	best := hand[0].PipSum()
	for _, t := range hand[1:] {
		if s := t.PipSum(); s < best {
			best = s
		}
	}
	return best
}

// determineStarter selects the seat holding the highest double (6-6 down to 0-0).
// If no seat holds any double, it selects the seat holding the highest tile
// by pip sum, tiebreaking by highest upper pip.
func determineStarter(hands [][]Tile) int {
	bestSeat := 0
	bestDouble := -1
	for seat, hand := range hands {
		for _, t := range hand {
			if t.IsDouble() && t.A > bestDouble {
				bestDouble = t.A
				bestSeat = seat
			}
		}
	}
	if bestDouble >= 0 {
		return bestSeat
	}

	bestSum := -1
	bestHigh := -1
	for seat, hand := range hands {
		for _, t := range hand {
			sum := t.PipSum()
			if sum > bestSum || (sum == bestSum && t.B > bestHigh) {
				bestSum = sum
				bestHigh = t.B
				bestSeat = seat
			}
		}
	}
	return bestSeat
}

func tileMatchesEnd(t Tile, end int) bool {
	return t.A == end || t.B == end
}

// legalPlaysForHand returns all legal (tileId, side) pairs for hand given the current ends.
// When the chain is empty (leftEnd < 0), every tile in hand is legal with side "right".
func legalPlaysForHand(hand []Tile, chainLen, leftEnd, rightEnd int) []LegalPlay {
	if len(hand) == 0 {
		return []LegalPlay{}
	}
	plays := make([]LegalPlay, 0, len(hand)*2)
	if chainLen == 0 {
		for _, t := range hand {
			plays = append(plays, LegalPlay{TileID: t.ID, Side: "right"})
		}
		return plays
	}
	for _, t := range hand {
		if tileMatchesEnd(t, leftEnd) {
			plays = append(plays, LegalPlay{TileID: t.ID, Side: "left"})
		}
		if tileMatchesEnd(t, rightEnd) {
			plays = append(plays, LegalPlay{TileID: t.ID, Side: "right"})
		}
	}
	return plays
}

// orientForLeft orients tile t to be prepended to the left end of the chain
// so that returned.Right == leftEnd.
func orientForLeft(t Tile, leftEnd, seat int) (ChainTile, bool) {
	if t.B == leftEnd {
		return ChainTile{
			ID:           t.ID,
			Left:         t.A,
			Right:        t.B,
			IsDouble:     t.IsDouble(),
			PlayedBySeat: seat,
		}, true
	}
	if t.A == leftEnd {
		return ChainTile{
			ID:           t.ID,
			Left:         t.B,
			Right:        t.A,
			IsDouble:     t.IsDouble(),
			PlayedBySeat: seat,
		}, true
	}
	return ChainTile{}, false
}

// orientForRight orients tile t to be appended to the right end of the chain
// so that returned.Left == rightEnd.
func orientForRight(t Tile, rightEnd, seat int) (ChainTile, bool) {
	if t.A == rightEnd {
		return ChainTile{
			ID:           t.ID,
			Left:         t.A,
			Right:        t.B,
			IsDouble:     t.IsDouble(),
			PlayedBySeat: seat,
		}, true
	}
	if t.B == rightEnd {
		return ChainTile{
			ID:           t.ID,
			Left:         t.B,
			Right:        t.A,
			IsDouble:     t.IsDouble(),
			PlayedBySeat: seat,
		}, true
	}
	return ChainTile{}, false
}

// validateChainInvariant verifies chain[i].Right == chain[i+1].Left for all adjacent tiles.
func validateChainInvariant(chain []ChainTile) bool {
	for i := 0; i+1 < len(chain); i++ {
		if chain[i].Right != chain[i+1].Left {
			return false
		}
	}
	return true
}

// resolveBlockedWinner determines the winner of a blocked round:
// 1) Lowest total pip sum wins.
// 2) Tiebreak: player holding the single tile with the lowest pip sum wins.
// 3) If still tied, returns winnerSeat = -1 and pointsAwarded = 0.
// When a unique winner exists, pointsAwarded equals the sum of all opponents' remaining pips.
func resolveBlockedWinner(hands [][]Tile) (winnerSeat int, pointsAwarded int, seatPips []int) {
	n := len(hands)
	seatPips = make([]int, n)
	minPips := -1
	for i, h := range hands {
		p := handPipTotal(h)
		seatPips[i] = p
		if minPips == -1 || p < minPips {
			minPips = p
		}
	}

	tied := make([]int, 0, n)
	for i, p := range seatPips {
		if p == minPips {
			tied = append(tied, i)
		}
	}

	winnerSeat = -1
	if len(tied) == 1 {
		winnerSeat = tied[0]
	} else if len(tied) > 1 {
		bestTilePip := -1
		bestSeats := make([]int, 0, len(tied))
		for _, seat := range tied {
			lp := lowestSingleTilePip(hands[seat])
			if bestTilePip == -1 || lp < bestTilePip {
				bestTilePip = lp
				bestSeats = bestSeats[:0]
				bestSeats = append(bestSeats, seat)
			} else if lp == bestTilePip {
				bestSeats = append(bestSeats, seat)
			}
		}
		if len(bestSeats) == 1 {
			winnerSeat = bestSeats[0]
		}
	}

	if winnerSeat >= 0 {
		for i, p := range seatPips {
			if i != winnerSeat {
				pointsAwarded += p
			}
		}
	}
	return winnerSeat, pointsAwarded, seatPips
}
