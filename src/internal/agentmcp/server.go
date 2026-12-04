// Package agentmcp exposes the exchange to an AI agent as MCP tools, trading for
// one account under a policy the agent cannot change.
//
// It is a client of the HTTP API, like the frontend or the market maker, so
// every order it places is checked, locked and settled exactly as a person's
// would be. The agent gets tools, never the account's credentials: it cannot
// deposit, withdraw, or trade past the policy, because no tool lets it.
package agentmcp

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/ADHFMZ7/crypto-exchange/internal/market"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Policy bounds what the agent may do. It is enforced here, before a request
// reaches the exchange, and the agent has no tool that changes it.
type Policy struct {
	// Markets the agent may trade. Empty means every listed market.
	Markets []string
	// MaxOrderNotional caps one order's value, in each market's quote currency,
	// as a decimal string ("1000" is $1,000 on a USD market). Empty means no cap.
	MaxOrderNotional string
}

type Server struct {
	exchange *Exchange
	policy   Policy
	markets  map[string]market.Market
	allowed  map[string]bool
}

// New reads the listing from the exchange and returns the MCP server.
func New(ctx context.Context, exchange *Exchange, policy Policy) (*mcp.Server, error) {
	currencies, err := exchange.Currencies(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := exchange.Markets(ctx)
	if err != nil {
		return nil, err
	}
	byCode := map[string]market.Currency{}
	for _, c := range currencies {
		byCode[c.Code] = market.Currency{Code: c.Code, Exponent: c.Exponent}
	}

	s := &Server{exchange: exchange, policy: policy, markets: map[string]market.Market{}, allowed: map[string]bool{}}
	for _, m := range listed {
		s.markets[m.Symbol] = market.Market{Symbol: m.Symbol, Base: byCode[m.Base], Quote: byCode[m.Quote]}
	}
	for _, symbol := range policy.Markets {
		if _, ok := s.markets[symbol]; !ok {
			return nil, fmt.Errorf("policy names %q, which the exchange does not list", symbol)
		}
		s.allowed[symbol] = true
	}
	if policy.MaxOrderNotional != "" {
		for _, m := range s.markets {
			if _, err := toMinor(policy.MaxOrderNotional, m.Quote.Exponent); err != nil {
				return nil, fmt.Errorf("max order notional: %w", err)
			}
		}
	}
	return s.mcpServer(), nil
}

func (s *Server) mcpServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "paper-exchange", Version: "0.1.0"}, &mcp.ServerOptions{
		Instructions: s.instructions(),
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_markets",
		Description: "List the markets on this paper exchange, with each currency's decimal places and whether the agent's policy lets it trade there.",
	}, s.listMarkets)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_orderbook",
		Description: "Resting bids and asks for one market, best price first. Use it before placing an order to see what an order at a given price would meet.",
	}, s.getOrderbook)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_recent_trades",
		Description: "The market's most recent executions, newest first, with which side was the aggressor.",
	}, s.getRecentTrades)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_balances",
		Description: "The account's balances per currency: available to spend, and locked by resting orders.",
	}, s.getBalances)
	mcp.AddTool(server, &mcp.Tool{
		Name: "place_limit_order",
		Description: "Place a good-till-cancelled limit order. A buy fills at the price or lower, a sell at the price or higher; " +
			"whatever does not fill immediately rests on the book. Funds are locked until the order fills or is cancelled. " +
			"Accepted means queued for matching: check list_orders or list_fills for the outcome.",
	}, s.placeLimitOrder)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "cancel_order",
		Description: "Cancel a resting order and release its locked funds. Queued, not immediate: an order can still fill before the cancel lands.",
	}, s.cancelOrder)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_orders",
		Description: "The account's orders, newest first, with how much of each has filled.",
	}, s.listOrders)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_fills",
		Description: "The account's executions, newest first: which order filled, how much, at what price, and whether it took liquidity.",
	}, s.listFills)
	return server
}

func (s *Server) instructions() string {
	var b strings.Builder
	b.WriteString("Tools for trading one account on a paper cryptocurrency exchange. The money is not real. ")
	b.WriteString("Amounts are decimal strings in whole units: quantity in the base currency (\"0.015\" BTC), price in quote currency per one whole base unit (\"60000.50\"). ")
	b.WriteString("Orders are limit orders only.")
	if len(s.policy.Markets) > 0 {
		b.WriteString(" You may trade only: " + strings.Join(s.policy.Markets, ", ") + ".")
	}
	if s.policy.MaxOrderNotional != "" {
		b.WriteString(" No single order may be worth more than " + s.policy.MaxOrderNotional + " in the quote currency.")
	}
	return b.String()
}

// ── market data ─────────────────────────────────────────────────────────────

type MarketInfo struct {
	Symbol        string `json:"symbol"`
	Base          string `json:"base"`
	Quote         string `json:"quote"`
	BaseDecimals  int    `json:"base_decimals" jsonschema:"most decimal places a quantity may have"`
	QuoteDecimals int    `json:"quote_decimals" jsonschema:"most decimal places a price may have"`
	Tradable      bool   `json:"tradable" jsonschema:"whether the agent's policy allows orders here"`
}

type MarketsOut struct {
	Markets []MarketInfo `json:"markets"`
}

func (s *Server) listMarkets(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, MarketsOut, error) {
	var out MarketsOut
	for _, m := range s.markets {
		out.Markets = append(out.Markets, MarketInfo{
			Symbol: m.Symbol, Base: m.Base.Code, Quote: m.Quote.Code,
			BaseDecimals: m.Base.Exponent, QuoteDecimals: m.Quote.Exponent,
			Tradable: s.mayTrade(m.Symbol),
		})
	}
	sort.Slice(out.Markets, func(i, j int) bool { return out.Markets[i].Symbol < out.Markets[j].Symbol })
	return nil, out, nil
}

type BookIn struct {
	Market string `json:"market" jsonschema:"market symbol, e.g. BTC-USD"`
	Levels int    `json:"levels,omitempty" jsonschema:"price levels per side, default 10"`
}

type Level struct {
	Price    string `json:"price"`
	Quantity string `json:"quantity"`
	Orders   int    `json:"orders"`
}

type BookOut struct {
	Market string  `json:"market"`
	Bids   []Level `json:"bids"`
	Asks   []Level `json:"asks"`
}

func (s *Server) getOrderbook(ctx context.Context, _ *mcp.CallToolRequest, in BookIn) (*mcp.CallToolResult, BookOut, error) {
	m, err := s.market(in.Market)
	if err != nil {
		return nil, BookOut{}, err
	}
	book, err := s.exchange.Orderbook(ctx, m.Symbol, orDefault(in.Levels, 10))
	if err != nil {
		return nil, BookOut{}, err
	}
	out := BookOut{Market: m.Symbol, Bids: []Level{}, Asks: []Level{}}
	for _, l := range book.Bids {
		out.Bids = append(out.Bids, Level{toDecimal(l.Price, m.Quote.Exponent), toDecimal(l.Quantity, m.Base.Exponent), l.Orders})
	}
	for _, l := range book.Asks {
		out.Asks = append(out.Asks, Level{toDecimal(l.Price, m.Quote.Exponent), toDecimal(l.Quantity, m.Base.Exponent), l.Orders})
	}
	return nil, out, nil
}

type TradesIn struct {
	Market string `json:"market" jsonschema:"market symbol, e.g. BTC-USD"`
	Limit  int    `json:"limit,omitempty" jsonschema:"how many, default 20"`
}

type Trade struct {
	Price      string `json:"price"`
	Quantity   string `json:"quantity"`
	TakerSide  string `json:"taker_side"`
	ExecutedAt string `json:"executed_at"`
}

type TradesOut struct {
	Trades []Trade `json:"trades"`
}

func (s *Server) getRecentTrades(ctx context.Context, _ *mcp.CallToolRequest, in TradesIn) (*mcp.CallToolResult, TradesOut, error) {
	m, err := s.market(in.Market)
	if err != nil {
		return nil, TradesOut{}, err
	}
	trades, err := s.exchange.MarketTrades(ctx, m.Symbol, orDefault(in.Limit, 20))
	if err != nil {
		return nil, TradesOut{}, err
	}
	out := TradesOut{Trades: []Trade{}}
	for _, t := range trades {
		out.Trades = append(out.Trades, Trade{
			toDecimal(t.Price, m.Quote.Exponent), toDecimal(t.Quantity, m.Base.Exponent),
			t.TakerSide, t.ExecutedAt.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
	return nil, out, nil
}

// ── account ─────────────────────────────────────────────────────────────────

type Balance struct {
	Currency  string `json:"currency"`
	Available string `json:"available"`
	Locked    string `json:"locked"`
}

type BalancesOut struct {
	Balances []Balance `json:"balances"`
}

func (s *Server) getBalances(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, BalancesOut, error) {
	wallet, err := s.exchange.Wallet(ctx)
	if err != nil {
		return nil, BalancesOut{}, err
	}
	out := BalancesOut{Balances: []Balance{}}
	for _, b := range wallet.Balances {
		exp, ok := s.exponent(b.Currency)
		if !ok {
			continue
		}
		out.Balances = append(out.Balances, Balance{b.Currency, toDecimal(b.Available, exp), toDecimal(b.Locked, exp)})
	}
	return nil, out, nil
}

type OrderIn struct {
	Market   string `json:"market" jsonschema:"market symbol, e.g. BTC-USD"`
	Side     string `json:"side" jsonschema:"buy or sell"`
	Quantity string `json:"quantity" jsonschema:"amount of the base currency, as a decimal string, e.g. 0.015"`
	Price    string `json:"price" jsonschema:"limit price in quote currency per one whole base unit, e.g. 60000.50"`
}

type OrderOut struct {
	OrderID  int64  `json:"order_id"`
	Market   string `json:"market"`
	Side     string `json:"side"`
	Quantity string `json:"quantity"`
	Price    string `json:"price"`
	Notional string `json:"notional" jsonschema:"quantity times price, in the quote currency"`
	Status   string `json:"status"`
}

var errPolicy = errors.New("refused by the agent's trading policy")

func (s *Server) placeLimitOrder(ctx context.Context, _ *mcp.CallToolRequest, in OrderIn) (*mcp.CallToolResult, OrderOut, error) {
	m, err := s.market(in.Market)
	if err != nil {
		return nil, OrderOut{}, err
	}
	if !s.mayTrade(m.Symbol) {
		return nil, OrderOut{}, fmt.Errorf("%w: %s is not a market it may trade", errPolicy, m.Symbol)
	}
	if in.Side != "buy" && in.Side != "sell" {
		return nil, OrderOut{}, errors.New(`side must be "buy" or "sell"`)
	}
	quantity, err := toMinor(in.Quantity, m.Base.Exponent)
	if err != nil {
		return nil, OrderOut{}, fmt.Errorf("quantity: %w", err)
	}
	price, err := toMinor(in.Price, m.Quote.Exponent)
	if err != nil {
		return nil, OrderOut{}, fmt.Errorf("price: %w", err)
	}
	// What the order is worth in the quote currency, rounded up like the lock.
	_, notional, err := m.Spends("buy", quantity, price)
	if err != nil {
		return nil, OrderOut{}, err
	}
	if s.policy.MaxOrderNotional != "" {
		limit, _ := toMinor(s.policy.MaxOrderNotional, m.Quote.Exponent) // validated in New
		if notional > limit {
			return nil, OrderOut{}, fmt.Errorf("%w: order is worth %s %s, over the %s %s limit per order",
				errPolicy, toDecimal(notional, m.Quote.Exponent), m.Quote.Code, s.policy.MaxOrderNotional, m.Quote.Code)
		}
	}

	id, err := s.exchange.Place(ctx, m.Symbol, in.Side, quantity, price)
	if err != nil {
		return nil, OrderOut{}, err
	}
	return nil, OrderOut{
		OrderID: id, Market: m.Symbol, Side: in.Side,
		Quantity: toDecimal(quantity, m.Base.Exponent), Price: toDecimal(price, m.Quote.Exponent),
		Notional: toDecimal(notional, m.Quote.Exponent), Status: "accepted",
	}, nil
}

type CancelIn struct {
	OrderID int64 `json:"order_id" jsonschema:"the id place_limit_order or list_orders returned"`
}

type CancelOut struct {
	OrderID int64  `json:"order_id"`
	Status  string `json:"status"`
}

func (s *Server) cancelOrder(ctx context.Context, _ *mcp.CallToolRequest, in CancelIn) (*mcp.CallToolResult, CancelOut, error) {
	if err := s.exchange.Cancel(ctx, in.OrderID); err != nil {
		return nil, CancelOut{}, err
	}
	return nil, CancelOut{OrderID: in.OrderID, Status: "cancel queued"}, nil
}

type ListIn struct {
	Limit int `json:"limit,omitempty" jsonschema:"how many, newest first, default 50"`
}

type Order struct {
	OrderID   int64  `json:"order_id"`
	Market    string `json:"market"`
	Side      string `json:"side"`
	Quantity  string `json:"quantity"`
	Filled    string `json:"filled"`
	Price     string `json:"price"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
}

type OrdersOut struct {
	Orders []Order `json:"orders"`
}

func (s *Server) listOrders(ctx context.Context, _ *mcp.CallToolRequest, in ListIn) (*mcp.CallToolResult, OrdersOut, error) {
	orders, err := s.exchange.Orders(ctx, orDefault(in.Limit, 50))
	if err != nil {
		return nil, OrdersOut{}, err
	}
	out := OrdersOut{Orders: []Order{}}
	for _, o := range orders {
		m, ok := s.markets[o.Market]
		if !ok {
			continue
		}
		out.Orders = append(out.Orders, Order{
			o.ID, o.Market, o.Side,
			toDecimal(o.Quantity, m.Base.Exponent), toDecimal(o.FilledQuantity, m.Base.Exponent),
			toDecimal(o.PriceEach, m.Quote.Exponent), o.Status, o.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
	return nil, out, nil
}

type Fill struct {
	OrderID    int64  `json:"order_id"`
	Market     string `json:"market"`
	Side       string `json:"side"`
	Quantity   string `json:"quantity"`
	Price      string `json:"price"`
	Taker      bool   `json:"taker"`
	ExecutedAt string `json:"executed_at"`
}

type FillsOut struct {
	Fills []Fill `json:"fills"`
}

func (s *Server) listFills(ctx context.Context, _ *mcp.CallToolRequest, in ListIn) (*mcp.CallToolResult, FillsOut, error) {
	fills, err := s.exchange.Fills(ctx, orDefault(in.Limit, 50))
	if err != nil {
		return nil, FillsOut{}, err
	}
	out := FillsOut{Fills: []Fill{}}
	for _, f := range fills {
		m, ok := s.markets[f.Market]
		if !ok {
			continue
		}
		out.Fills = append(out.Fills, Fill{
			f.OrderID, f.Market, f.Side,
			toDecimal(f.Quantity, m.Base.Exponent), toDecimal(f.Price, m.Quote.Exponent),
			f.Taker, f.ExecutedAt.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
	return nil, out, nil
}

// ── helpers ─────────────────────────────────────────────────────────────────

func (s *Server) market(symbol string) (market.Market, error) {
	m, ok := s.markets[strings.ToUpper(strings.TrimSpace(symbol))]
	if !ok {
		return market.Market{}, fmt.Errorf("unknown market %q; list_markets shows what is listed", symbol)
	}
	return m, nil
}

func (s *Server) mayTrade(symbol string) bool {
	return len(s.allowed) == 0 || s.allowed[symbol]
}

func (s *Server) exponent(code string) (int, bool) {
	for _, m := range s.markets {
		if m.Base.Code == code {
			return m.Base.Exponent, true
		}
		if m.Quote.Code == code {
			return m.Quote.Exponent, true
		}
	}
	return 0, false
}

func orDefault(n, fallback int) int {
	if n <= 0 {
		return fallback
	}
	return n
}
