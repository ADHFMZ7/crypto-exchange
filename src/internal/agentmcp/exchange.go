package agentmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ADHFMZ7/crypto-exchange/internal/models"
)

// Exchange is the HTTP API, called as the one account the agent trades for.
// The agent never sees the credentials or the token: it only gets the tools.
type Exchange struct {
	Base     string
	Email    string
	Password string
	HTTP     *http.Client

	mu    sync.Mutex
	token string
}

// APIError is a refusal from the exchange, kept whole so the agent sees why.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("exchange answered %d: %s", e.Status, e.Message)
}

func NewExchange(base, email, password string) *Exchange {
	return &Exchange{
		Base:     strings.TrimRight(base, "/"),
		Email:    email,
		Password: password,
		HTTP:     &http.Client{Timeout: 10 * time.Second},
	}
}

func (x *Exchange) do(ctx context.Context, method, path string, auth bool, body, out any) error {
	err := x.once(ctx, method, path, auth, body, out)
	if apiErr, ok := err.(*APIError); ok && auth && apiErr.Status == http.StatusUnauthorized {
		// Tokens expire; the agent should not have to know.
		if err := x.Login(ctx); err != nil {
			return err
		}
		return x.once(ctx, method, path, auth, body, out)
	}
	return err
}

func (x *Exchange) once(ctx context.Context, method, path string, auth bool, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, x.Base+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth {
		x.mu.Lock()
		req.Header.Set("Authorization", "Bearer "+x.token)
		x.mu.Unlock()
	}

	res, err := x.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach the exchange: %w", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))

	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		msg := strings.TrimSpace(string(raw))
		if json.Unmarshal(raw, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		return &APIError{Status: res.StatusCode, Message: msg}
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (x *Exchange) Login(ctx context.Context) error {
	var res struct {
		Token string `json:"token"`
	}
	body := map[string]string{"email": x.Email, "password": x.Password}
	if err := x.once(ctx, http.MethodPost, "/auth/login", false, body, &res); err != nil {
		return fmt.Errorf("login: %w", err)
	}
	x.mu.Lock()
	x.token = res.Token
	x.mu.Unlock()
	return nil
}

type apiCurrency struct {
	Code     string `json:"code"`
	Exponent int    `json:"exponent"`
}

type apiMarket struct {
	Symbol string `json:"symbol"`
	Base   string `json:"base"`
	Quote  string `json:"quote"`
}

func (x *Exchange) Currencies(ctx context.Context) ([]apiCurrency, error) {
	var out []apiCurrency
	return out, x.do(ctx, http.MethodGet, "/currencies", false, nil, &out)
}

func (x *Exchange) Markets(ctx context.Context) ([]apiMarket, error) {
	var out []apiMarket
	return out, x.do(ctx, http.MethodGet, "/markets", false, nil, &out)
}

func (x *Exchange) Orderbook(ctx context.Context, symbol string, levels int) (models.Orderbook, error) {
	var out models.Orderbook
	return out, x.do(ctx, http.MethodGet, fmt.Sprintf("/orderbook/%s?limit=%d", symbol, levels), false, nil, &out)
}

func (x *Exchange) MarketTrades(ctx context.Context, symbol string, limit int) ([]models.MarketTrade, error) {
	var out models.MarketTrades
	return out.Trades, x.do(ctx, http.MethodGet, fmt.Sprintf("/markets/%s/trades?limit=%d", symbol, limit), false, nil, &out)
}

func (x *Exchange) Wallet(ctx context.Context) (models.Wallet, error) {
	var out models.Wallet
	return out, x.do(ctx, http.MethodGet, "/wallets/me", true, nil, &out)
}

func (x *Exchange) Orders(ctx context.Context, limit int) ([]models.Order, error) {
	var out models.Orders
	return out.Orders, x.do(ctx, http.MethodGet, fmt.Sprintf("/orders?limit=%d", limit), true, nil, &out)
}

func (x *Exchange) Fills(ctx context.Context, limit int) ([]models.Fill, error) {
	var out models.Fills
	return out.Trades, x.do(ctx, http.MethodGet, fmt.Sprintf("/trades?limit=%d", limit), true, nil, &out)
}

func (x *Exchange) Place(ctx context.Context, symbol, side string, quantity, price int64) (int64, error) {
	var out struct {
		OrderID int64 `json:"order_id"`
	}
	body := map[string]any{"market": symbol, "side": side, "quantity": quantity, "price": price}
	return out.OrderID, x.do(ctx, http.MethodPost, "/orders", true, body, &out)
}

func (x *Exchange) Cancel(ctx context.Context, orderID int64) error {
	return x.do(ctx, http.MethodDelete, fmt.Sprintf("/orders/%d", orderID), true, nil, nil)
}
