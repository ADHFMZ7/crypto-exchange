package orderbook

import (
	"fmt"
	"testing"
)

/*
Benchmarks for the matching engine on its own — no HTTP, no Postgres, no
settlement.

The figure scripts/market_sim.py reports is an end-to-end one: it includes a
Python client, a JSON round trip, two Postgres statements and a channel send.
Nothing there tells you what the engine costs, so nothing there tells you
whether the engine is worth optimising. These do.

Book shape matters as much as book size, so every benchmark states both. A
thousand orders at one price and a thousand orders at a thousand prices are
different data structures wearing the same name: the first is one Level, the
second is a thousand Levels and a sorted list of a thousand prices.
*/

const (
	// A mid to fan prices out from. Arbitrary, but fixed — level count is what
	// the benchmarks vary, and a price that drifts between runs would vary it
	// by accident.
	benchMid = 50_000

	// Distinct prices per side. Real books cluster near the touch; this spreads
	// evenly, which is the harder case for anything that walks levels.
	benchLevels = 200

	// How many iterations run against one book before it is rebuilt.
	//
	// Every resting insert deepens the book, so a benchmark that never rebuilds
	// measures insertion into an ever-deeper book and reports a number that
	// depends on -benchtime. Rebuilding bounds the depth so the result means
	// the same thing at any duration.
	benchRebuild = 20_000
)

// seedBook builds a book carrying depth resting orders per side, and returns
// the next unused order id.
//
// The two sides cannot cross by construction, so every order rests.
func seedBook(depth int) (*Orderbook, OrderID) {
	ob := NewOrderbook()

	var id OrderID
	for i := 0; i < depth; i++ {
		id++
		ob.LimitBuy(id, 100, Price(benchMid-1-i%benchLevels))

		id++
		ob.LimitSell(id, 100, Price(benchMid+1+i%benchLevels))
	}

	return ob, id + 1
}

// BenchmarkRestingInsert measures an order that cannot match: the cost of
// joining the book and nothing else.
//
// This is the common case. Most orders a book receives rest.
func BenchmarkRestingInsert(b *testing.B) {
	for _, depth := range []int{100, 10_000} {
		b.Run(fmt.Sprintf("depth=%d", depth), func(b *testing.B) {
			ob, next := seedBook(depth)

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				if i > 0 && i%benchRebuild == 0 {
					b.StopTimer()
					ob, next = seedBook(depth)
					b.StartTimer()
				}

				// Below every resting ask, so nothing matches.
				ob.LimitBuy(next, 100, Price(benchMid-1-i%benchLevels))
				next++
			}
		})
	}
}

// BenchmarkCrossOneLevel measures an order that crosses and fills completely
// against a single resting order at the touch.
//
// Incoming size equals resting size, so each iteration produces exactly one
// Trade and consumes exactly one resting order — the cheapest possible match,
// which makes this a floor on the matching path rather than a typical case.
func BenchmarkCrossOneLevel(b *testing.B) {
	for _, depth := range []int{100, 10_000} {
		b.Run(fmt.Sprintf("depth=%d", depth), func(b *testing.B) {
			ob, next := seedBook(depth)

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				// Rebuild before the asks run out, not merely periodically: an
				// exhausted book would quietly turn this into the resting
				// benchmark above.
				if i > 0 && i%depth == 0 {
					b.StopTimer()
					ob, next = seedBook(depth)
					b.StartTimer()
				}

				ob.LimitBuy(next, 100, Price(benchMid+benchLevels))
				next++
			}
		})
	}
}

// BenchmarkCancel measures a cancellation.
//
// Cancel is a map lookup plus removal from one level, so this is expected to
// scale with orders per level rather than book size.
func BenchmarkCancel(b *testing.B) {
	for _, depth := range []int{100, 10_000} {
		b.Run(fmt.Sprintf("depth=%d", depth), func(b *testing.B) {
			ob, _ := seedBook(depth)
			live := OrderID(depth * 2)

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				// Cycles, so after one pass every cancel misses the lookup.
				ob.Cancel(OrderID(i)%live + 1)
			}
		})
	}
}

// BenchmarkDepth measures the snapshot published on every book change.
//
// Depth(10) walks only the ten best levels per side, so this is expected to
// scale with orders per level rather than with the whole book. It runs on the
// matching worker's own goroutine.
func BenchmarkDepth(b *testing.B) {
	for _, depth := range []int{100, 1_000, 10_000} {
		b.Run(fmt.Sprintf("depth=%d", depth), func(b *testing.B) {
			ob, _ := seedBook(depth)

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				bids, asks := ob.Depth(10)
				if len(bids) == 0 && len(asks) == 0 {
					b.Fatal("empty snapshot from a seeded book")
				}
			}
		})
	}
}
