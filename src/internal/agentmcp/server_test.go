package agentmcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeExchange answers just enough of the HTTP API, and records the orders it
// is sent so a test can check exactly what reached it.
type fakeExchange struct {
	mu       sync.Mutex
	placed   []map[string]any
	logins   int
	expireOn int // fail this many authenticated calls with 401 first
	refuse   string
}

func (f *fakeExchange) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	write := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	if r.URL.Path == "/auth/login" {
		f.logins++
		write(200, map[string]string{"token": "t"})
		return
	}
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer") && f.expireOn > 0 {
		f.expireOn--
		write(401, map[string]string{"error": "token expired"})
		return
	}
	switch {
	case r.URL.Path == "/currencies":
		write(200, []map[string]any{{"code": "USD", "exponent": 2}, {"code": "BTC", "exponent": 8}, {"code": "ETH", "exponent": 8}})
	case r.URL.Path == "/markets":
		write(200, []map[string]any{{"symbol": "BTC-USD", "base": "BTC", "quote": "USD"}, {"symbol": "ETH-USD", "base": "ETH", "quote": "USD"}})
	case r.URL.Path == "/wallets/me":
		write(200, map[string]any{"balances": []map[string]any{{"currency": "USD", "available": 123456, "locked": 50}}})
	case r.URL.Path == "/orderbook/BTC-USD":
		write(200, map[string]any{"market": "BTC-USD",
			"bids": []map[string]any{{"price": 5_999_000, "quantity": 1_500_000, "orders": 1}},
			"asks": []map[string]any{}})
	case r.URL.Path == "/orders" && r.Method == http.MethodPost:
		if f.refuse != "" {
			write(422, map[string]string{"error": f.refuse})
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		f.placed = append(f.placed, body)
		write(202, map[string]any{"order_id": len(f.placed)})
	default:
		write(404, map[string]string{"error": "not found"})
	}
}

func connect(t *testing.T, fake *fakeExchange, policy Policy) *mcp.ClientSession {
	t.Helper()
	api := httptest.NewServer(fake)
	t.Cleanup(api.Close)

	ctx := context.Background()
	exchange := NewExchange(api.URL, "agent@test", "pw")
	if err := exchange.Login(ctx); err != nil {
		t.Fatal(err)
	}
	server, err := New(ctx, exchange, policy)
	if err != nil {
		t.Fatal(err)
	}
	clientT, serverT := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, serverT, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func call(t *testing.T, s *mcp.ClientSession, tool string, args map[string]any) (map[string]any, bool, string) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error %v", tool, err)
	}
	text := ""
	if len(res.Content) > 0 {
		text = res.Content[0].(*mcp.TextContent).Text
	}
	var out map[string]any
	if raw, err := json.Marshal(res.StructuredContent); err == nil {
		json.Unmarshal(raw, &out)
	}
	return out, res.IsError, text
}

func TestEveryToolIsListed(t *testing.T) {
	res, err := connect(t, &fakeExchange{}, Policy{}).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	want := "list_markets get_orderbook get_recent_trades get_balances place_limit_order cancel_order list_orders list_fills"
	for _, name := range strings.Fields(want) {
		if !strings.Contains(" "+strings.Join(names, " ")+" ", " "+name+" ") {
			t.Errorf("tool %q not listed; got %v", name, names)
		}
	}
	for _, tool := range res.Tools {
		if strings.Contains(tool.Name, "deposit") || strings.Contains(tool.Name, "withdraw") {
			t.Errorf("an agent must not be able to move money in or out, but %q is listed", tool.Name)
		}
	}
}

func TestAnOrderReachesTheExchangeInExactMinorUnits(t *testing.T) {
	fake := &fakeExchange{}
	s := connect(t, fake, Policy{})
	out, isErr, text := call(t, s, "place_limit_order", map[string]any{
		"market": "btc-usd", "side": "buy", "quantity": "0.015", "price": "60000.50",
	})
	if isErr {
		t.Fatalf("refused: %s", text)
	}
	if len(fake.placed) != 1 {
		t.Fatalf("%d orders reached the exchange, want 1", len(fake.placed))
	}
	got := fake.placed[0]
	if got["market"] != "BTC-USD" || got["side"] != "buy" || got["quantity"] != float64(1_500_000) || got["price"] != float64(6_000_050) {
		t.Errorf("exchange received %v", got)
	}
	// 0.015 × 60,000.50 = 900.0075, rounded up to the cent like the lock.
	if out["notional"] != "900.01" || out["order_id"] != float64(1) {
		t.Errorf("tool answered %v", out)
	}
}

func TestPolicyRefusalsNeverReachTheExchange(t *testing.T) {
	fake := &fakeExchange{}
	s := connect(t, fake, Policy{Markets: []string{"BTC-USD"}, MaxOrderNotional: "1000"})

	cases := []map[string]any{
		{"market": "ETH-USD", "side": "buy", "quantity": "0.1", "price": "100"},       // market not allowed
		{"market": "BTC-USD", "side": "buy", "quantity": "0.02", "price": "60000"},    // $1,200 > $1,000
		{"market": "BTC-USD", "side": "sell", "quantity": "1", "price": "60000"},      // sells are capped too
		{"market": "BTC-USD", "side": "buy", "quantity": "0.000000001", "price": "1"}, // finer than a satoshi
		{"market": "BTC-USD", "side": "short", "quantity": "0.01", "price": "60000"},
	}
	for _, args := range cases {
		if _, isErr, text := call(t, s, "place_limit_order", args); !isErr {
			t.Errorf("%v accepted (%s), want refused", args, text)
		}
	}
	if len(fake.placed) != 0 {
		t.Errorf("%d refused orders reached the exchange", len(fake.placed))
	}

	// Exactly at the cap is allowed.
	if _, isErr, text := call(t, s, "place_limit_order", map[string]any{
		"market": "BTC-USD", "side": "buy", "quantity": "0.01", "price": "100000",
	}); isErr {
		t.Errorf("an order at the cap was refused: %s", text)
	}
}

func TestTheExchangesRefusalIsShownToTheAgent(t *testing.T) {
	s := connect(t, &fakeExchange{refuse: "insufficient funds"}, Policy{})
	_, isErr, text := call(t, s, "place_limit_order", map[string]any{
		"market": "BTC-USD", "side": "buy", "quantity": "1", "price": "60000",
	})
	if !isErr || !strings.Contains(text, "422") || !strings.Contains(text, "insufficient funds") {
		t.Errorf("got isError=%v %q, want the 422 and its reason", isErr, text)
	}
}

func TestAmountsComeBackAsDecimals(t *testing.T) {
	s := connect(t, &fakeExchange{}, Policy{})
	balances, _, _ := call(t, s, "get_balances", nil)
	usd := balances["balances"].([]any)[0].(map[string]any)
	if usd["available"] != "1234.56" || usd["locked"] != "0.50" {
		t.Errorf("balances = %v", usd)
	}
	book, _, _ := call(t, s, "get_orderbook", map[string]any{"market": "BTC-USD"})
	bid := book["bids"].([]any)[0].(map[string]any)
	if bid["price"] != "59990.00" || bid["quantity"] != "0.01500000" {
		t.Errorf("bid = %v", bid)
	}
}

func TestAnExpiredTokenIsRenewedWithoutTheAgentNoticing(t *testing.T) {
	fake := &fakeExchange{}
	s := connect(t, fake, Policy{})
	fake.mu.Lock()
	fake.expireOn, fake.logins = 1, 0
	fake.mu.Unlock()
	if _, isErr, text := call(t, s, "get_balances", nil); isErr {
		t.Fatalf("refused: %s", text)
	}
	if fake.logins != 1 {
		t.Errorf("logged in %d times, want 1", fake.logins)
	}
}

func TestAPolicyNamingAnUnlistedMarketIsRefusedAtStartup(t *testing.T) {
	api := httptest.NewServer(&fakeExchange{})
	defer api.Close()
	exchange := NewExchange(api.URL, "a", "b")
	if _, err := New(context.Background(), exchange, Policy{Markets: []string{"DOGE-USD"}}); err == nil {
		t.Error("started with a policy for a market that does not exist")
	}
}
