package orderbook

import (
	"slices"
	"sort"
	"time"
)

// A matching engine order book implementation

type Side bool

const (
	Sell Side = false
	Buy  Side = true
)

type OrderID int64
type Price int64
type Shares int64

type Order struct {
	ID     OrderID
	Side   Side
	Shares Shares
	Limit  Price
}

// Trade is a single matched fill. Each order can have several
type Trade struct {
	RestingOrderID  OrderID
	IncomingOrderID OrderID
	IncomingSide    Side
	Quantity        Shares
	Price           Price

	ExecutionTime time.Time
}

// Level holds the resting orders at one price, oldest first.
type Level struct {
	Price  Price
	Orders []*Order
}

// book is one side of the order book. A level exists only while it holds an
// order, and prices lists those levels best first.
type book struct {
	levels map[Price]*Level
	prices []Price
	better func(a, b Price) bool
}

type Orderbook struct {
	bids, asks *book
	orders     map[OrderID]*Order // resting orders only
}

func NewOrderbook() *Orderbook {
	return &Orderbook{
		bids:   &book{levels: map[Price]*Level{}, better: func(a, b Price) bool { return a > b }},
		asks:   &book{levels: map[Price]*Level{}, better: func(a, b Price) bool { return a < b }},
		orders: map[OrderID]*Order{},
	}
}

func (ob *Orderbook) LimitBuy(id OrderID, shares Shares, limit Price) []Trade {
	return ob.place(&Order{ID: id, Side: Buy, Shares: shares, Limit: limit})
}

func (ob *Orderbook) LimitSell(id OrderID, shares Shares, limit Price) []Trade {
	return ob.place(&Order{ID: id, Side: Sell, Shares: shares, Limit: limit})
}

// Cancel removes a resting order and reports whether the book was holding it.
func (ob *Orderbook) Cancel(id OrderID) bool {
	order, ok := ob.orders[id]
	if ok {
		ob.remove(order)
	}
	return ok
}

// BestBuy is the highest resting bid, or -1 when there are none.
func (ob *Orderbook) BestBuy() Price { return ob.bids.best() }

// BestSell is the lowest resting ask, or -1 when there are none.
func (ob *Orderbook) BestSell() Price { return ob.asks.best() }

func (ob *Orderbook) side(s Side) *book {
	if s == Buy {
		return ob.bids
	}
	return ob.asks
}

// place matches the order against the opposite side and rests what is left.
func (ob *Orderbook) place(order *Order) []Trade {
	opposite := ob.side(!order.Side)
	var trades []Trade

	for order.Shares > 0 && len(opposite.prices) > 0 {
		price := opposite.prices[0]
		if opposite.better(order.Limit, price) {
			break // does not cross
		}

		resting := opposite.levels[price].Orders[0]
		quantity := min(order.Shares, resting.Shares)
		order.Shares -= quantity
		resting.Shares -= quantity

		trades = append(trades, Trade{
			RestingOrderID:  resting.ID,
			IncomingOrderID: order.ID,
			IncomingSide:    order.Side,
			Quantity:        quantity,
			Price:           price,
			ExecutionTime:   time.Now(),
		})

		if resting.Shares == 0 {
			ob.remove(resting)
		}
	}

	if order.Shares > 0 {
		ob.side(order.Side).add(order)
		ob.orders[order.ID] = order
	}
	return trades
}

func (ob *Orderbook) remove(order *Order) {
	side := ob.side(order.Side)
	level := side.levels[order.Limit]

	if i := slices.Index(level.Orders, order); i == 0 {
		level.Orders = level.Orders[1:] // the common case: the front order filled
	} else {
		level.Orders = slices.Delete(level.Orders, i, i+1)
	}
	if len(level.Orders) == 0 {
		delete(side.levels, order.Limit)
		i := side.index(order.Limit)
		side.prices = slices.Delete(side.prices, i, i+1)
	}
	delete(ob.orders, order.ID)
}

func (b *book) add(order *Order) {
	level, ok := b.levels[order.Limit]
	if !ok {
		level = &Level{Price: order.Limit}
		b.levels[order.Limit] = level
		b.prices = slices.Insert(b.prices, b.index(order.Limit), order.Limit)
	}
	level.Orders = append(level.Orders, order)
}

// index is where price sits, or would sit, in the best-first price list.
func (b *book) index(price Price) int {
	return sort.Search(len(b.prices), func(i int) bool { return !b.better(b.prices[i], price) })
}

func (b *book) best() Price {
	if len(b.prices) == 0 {
		return -1
	}
	return b.prices[0]
}

// DepthLevel is the live resting volume at one price.
type DepthLevel struct {
	Price  Price
	Shares Shares
	Orders int
}

// Depth reports resting volume per price, best first on each side, capped at
// limit levels a side. A limit of 0 or less returns every level.
func (ob *Orderbook) Depth(limit int) (bids, asks []DepthLevel) {
	return ob.bids.depth(limit), ob.asks.depth(limit)
}

func (b *book) depth(limit int) []DepthLevel {
	prices := b.prices
	if limit > 0 && len(prices) > limit {
		prices = prices[:limit]
	}

	out := make([]DepthLevel, 0, len(prices))
	for _, price := range prices {
		level := b.levels[price]
		var shares Shares
		for _, order := range level.Orders {
			shares += order.Shares
		}
		out = append(out, DepthLevel{Price: price, Shares: shares, Orders: len(level.Orders)})
	}
	return out
}
