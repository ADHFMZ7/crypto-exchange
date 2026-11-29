package orderbook

import (
	"testing"
)

// Matching tests for the incoming-BUY path. orderbook_test.go covers an
// incoming sell walking the bid side.

// restingOrders returns the orders at a price level, oldest first.
func restingOrders(t *testing.T, ob *Orderbook, price Price, side Side) []*Order {
	t.Helper()

	level, ok := ob.side(side).levels[price]
	if !ok {
		t.Fatalf("no live level at price %d", price)
	}
	return level.Orders
}

func assertShares(t *testing.T, order *Order, want Shares) {
	t.Helper()
	if order.Shares != want {
		t.Fatalf("order %d has %d shares, want %d", order.ID, order.Shares, want)
	}
}

func TestIncomingBuyCrossesBestAsk(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 100, 2400)
	ob.LimitBuy(2, 100, 2500)

	assertBestAsk(t, ob, -1)
	assertBestBid(t, ob, -1)
}

func TestIncomingBuyMatchesAtTheExactAskPrice(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 100, 2400)
	ob.LimitBuy(2, 100, 2400) // limit == best ask still crosses

	assertBestAsk(t, ob, -1)
	assertBestBid(t, ob, -1)
}

func TestIncomingBuyPartialMatchLeavesAskResting(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 100, 2400)
	ob.LimitBuy(2, 40, 2500)

	assertBestAsk(t, ob, 2400)
	assertBestBid(t, ob, -1) // the buy was fully filled, so nothing rests

	resting := restingOrders(t, ob, 2400, Sell)
	if len(resting) != 1 {
		t.Fatalf("%d orders resting at 2400, want 1", len(resting))
	}
	assertShares(t, resting[0], 60)
}

func TestIncomingBuyRestsAfterPartialMatch(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 30, 2400)
	ob.LimitBuy(2, 100, 2500)

	// The ask was consumed entirely; the unfilled remainder becomes a bid.
	assertBestAsk(t, ob, -1)
	assertBestBid(t, ob, 2500)

	resting := restingOrders(t, ob, 2500, Buy)
	if len(resting) != 1 {
		t.Fatalf("%d orders resting at 2500, want 1", len(resting))
	}
	assertShares(t, resting[0], 70)
}

func TestNonCrossingBuyRestsWithoutMatching(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 100, 2500)
	ob.LimitBuy(2, 100, 2400) // below the ask: no trade

	assertBestAsk(t, ob, 2500)
	assertBestBid(t, ob, 2400)

	assertShares(t, restingOrders(t, ob, 2500, Sell)[0], 100)
	assertShares(t, restingOrders(t, ob, 2400, Buy)[0], 100)
}

func TestBuyWalksMultipleAskLevels(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 50, 2400)
	ob.LimitSell(2, 50, 2500)
	ob.LimitBuy(3, 80, 2600)

	// 50 from the 2400 level, 30 from the 2500 level.
	assertBestAsk(t, ob, 2500)
	assertBestBid(t, ob, -1)

	resting := restingOrders(t, ob, 2500, Sell)
	if len(resting) != 1 {
		t.Fatalf("%d orders resting at 2500, want 1", len(resting))
	}
	assertShares(t, resting[0], 20)
}

// A buy takes the cheapest ask first regardless of the order the asks arrived.
func TestBuyTakesCheapestAskFirst(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 50, 2500) // arrives first, worse price
	ob.LimitSell(2, 50, 2400) // arrives second, better price
	ob.LimitBuy(3, 50, 2600)

	assertBestAsk(t, ob, 2500)

	resting := restingOrders(t, ob, 2500, Sell)
	if len(resting) != 1 || resting[0].ID != 1 {
		t.Fatalf("order 1 should be untouched at 2500; got %+v", resting)
	}
	assertShares(t, resting[0], 50)
}

// Within one price level the earlier order fills first.
func TestFIFOWithinAnAskLevel(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 50, 2400)
	ob.LimitSell(2, 50, 2400)
	ob.LimitBuy(3, 60, 2500)

	resting := restingOrders(t, ob, 2400, Sell)
	if len(resting) != 1 {
		t.Fatalf("%d orders resting at 2400, want 1", len(resting))
	}
	if resting[0].ID != 2 {
		t.Fatalf("order %d survived, want order 2 (order 1 arrived first)", resting[0].ID)
	}
	assertShares(t, resting[0], 40)
}

func TestCancelledAskDoesNotMatch(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 100, 2400)
	ob.Cancel(1)

	ob.LimitBuy(2, 50, 2500)

	// The cancelled ask neither trades nor blocks: the buy rests instead.
	assertBestAsk(t, ob, -1)
	assertBestBid(t, ob, 2500)
	assertShares(t, restingOrders(t, ob, 2500, Buy)[0], 50)
}

func TestCancelIsIgnoredForUnknownOrders(t *testing.T) {
	ob := newTestBook()

	if ob.Cancel(999) {
		t.Fatal("cancelled an order that never existed")
	}

	// Fully filled on arrival, so it never rested.
	ob.LimitSell(1, 100, 2400)
	ob.LimitBuy(2, 100, 2500)
	if ob.Cancel(2) {
		t.Fatal("cancelled an order that never rested")
	}

	assertBestAsk(t, ob, -1)
	assertBestBid(t, ob, -1)
}

func TestCancelIsIdempotent(t *testing.T) {
	ob := newTestBook()

	ob.LimitBuy(1, 100, 2500)
	ob.Cancel(1)
	ob.Cancel(1)

	ob.LimitSell(2, 100, 2400)

	// Both cancels collapse to one: the sell finds nothing to trade with.
	assertBestBid(t, ob, -1)
	assertBestAsk(t, ob, 2400)
	assertShares(t, restingOrders(t, ob, 2400, Sell)[0], 100)
}

// Cancel takes the order off the book at once, and its level with it once empty.
func TestCancelRemovesTheOrderAndItsEmptyLevel(t *testing.T) {
	ob := newTestBook()

	ob.LimitBuy(1, 100, 2500)
	ob.LimitBuy(2, 100, 2400)
	if !ob.Cancel(1) {
		t.Fatal("Cancel reported a resting order as unknown")
	}

	assertBestBid(t, ob, 2400)
	if _, live := ob.bids.levels[2500]; live {
		t.Fatal("emptied level is still on the book")
	}
}

// Emptying a price level removes it. Trading at that price again rebuilds it.
func TestPriceLevelCanBeRecreatedAfterBeingEmptied(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 50, 2400)
	ob.LimitBuy(2, 50, 2500) // consumes the level entirely

	assertBestAsk(t, ob, -1)
	if _, live := ob.asks.levels[2400]; live {
		t.Fatal("emptied level is still in the price index")
	}

	ob.LimitSell(3, 70, 2400) // same price, new level

	assertBestAsk(t, ob, 2400)
	resting := restingOrders(t, ob, 2400, Sell)
	if len(resting) != 1 || resting[0].ID != 3 {
		t.Fatalf("recreated level holds %+v, want just order 3", resting)
	}
	assertShares(t, resting[0], 70)

	// And it still matches through the rebuilt level.
	ob.LimitBuy(4, 70, 2400)
	assertBestAsk(t, ob, -1)
	assertBestBid(t, ob, -1)
}

func TestEmptyBookHasNoBestPrices(t *testing.T) {
	ob := newTestBook()

	assertBestBid(t, ob, -1)
	assertBestAsk(t, ob, -1)
}

// The engine is currency-blind and does not validate prices — that is the
// service's job. What it must not do is panic on input it was handed, because
// it runs in a worker goroutine.
func TestNonPositiveLimitOnAnEmptyBookDoesNotPanic(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 100, -5)
	assertBestAsk(t, ob, -5)

	ob.LimitSell(2, 100, 0)
	assertBestAsk(t, ob, -5) // still the lowest ask

	ob2 := newTestBook()
	ob2.LimitBuy(1, 100, -5)
	assertBestBid(t, ob2, -5)
}

// A sell into a book with only asks, and a buy into a book with only bids.
func TestMatchingAgainstAnEmptySideIsANoOp(t *testing.T) {
	ob := newTestBook()

	ob.LimitSell(1, 100, 2400)
	trades := ob.LimitSell(2, 50, 2300) // nothing on the bid side to hit
	if len(trades) != 0 {
		t.Fatalf("got %d trades against an empty bid side", len(trades))
	}
	assertBestBid(t, ob, -1)

	ob2 := newTestBook()
	ob2.LimitBuy(1, 100, 2400)
	trades = ob2.LimitBuy(2, 50, 2500) // nothing on the ask side to lift
	if len(trades) != 0 {
		t.Fatalf("got %d trades against an empty ask side", len(trades))
	}
	assertBestAsk(t, ob2, -1)
}

// A full round trip, to catch state that only corrupts after the book has
// been worked from both sides.
func TestBookSurvivesAlternatingSides(t *testing.T) {
	ob := newTestBook()

	ob.LimitBuy(1, 100, 2400)
	ob.LimitSell(2, 100, 2600)
	assertBestBid(t, ob, 2400)
	assertBestAsk(t, ob, 2600)

	ob.LimitSell(3, 60, 2400)  // hits the resting bid
	ob.LimitBuy(4, 60, 2600)   // hits the resting ask
	assertBestBid(t, ob, 2400) // 40 left
	assertBestAsk(t, ob, 2600) // 40 left

	assertShares(t, restingOrders(t, ob, 2400, Buy)[0], 40)
	assertShares(t, restingOrders(t, ob, 2600, Sell)[0], 40)

	ob.LimitSell(5, 40, 2400)
	ob.LimitBuy(6, 40, 2600)

	assertBestBid(t, ob, -1)
	assertBestAsk(t, ob, -1)
}
