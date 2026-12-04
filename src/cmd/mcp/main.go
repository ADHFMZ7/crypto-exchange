// Command mcp serves the exchange to an AI agent over MCP on stdio, trading for
// the account in EXCHANGE_EMAIL / EXCHANGE_PASSWORD.
//
//	go build -o bin/exchange-mcp ./cmd/mcp
//	claude mcp add paper-exchange --env EXCHANGE_EMAIL=... --env EXCHANGE_PASSWORD=... -- ./bin/exchange-mcp
//
// Stdout is the protocol, so everything else goes to stderr.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"strings"

	"github.com/ADHFMZ7/crypto-exchange/internal/agentmcp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	log.SetOutput(os.Stderr)

	api := flag.String("api", envOr("EXCHANGE_API", "http://localhost:8080"), "base URL of the exchange API")
	markets := flag.String("markets", os.Getenv("AGENT_MARKETS"), "comma-separated markets the agent may trade; empty means all")
	maxNotional := flag.String("max-order-notional", os.Getenv("AGENT_MAX_ORDER_NOTIONAL"), "most one order may be worth, in quote currency; empty means no cap")
	flag.Parse()

	email, password := os.Getenv("EXCHANGE_EMAIL"), os.Getenv("EXCHANGE_PASSWORD")
	if email == "" || password == "" {
		log.Fatal("set EXCHANGE_EMAIL and EXCHANGE_PASSWORD to the account the agent trades for")
	}

	policy := agentmcp.Policy{MaxOrderNotional: *maxNotional}
	if *markets != "" {
		policy.Markets = strings.Split(*markets, ",")
	}

	ctx := context.Background()
	exchange := agentmcp.NewExchange(*api, email, password)
	if err := exchange.Login(ctx); err != nil {
		log.Fatal(err)
	}
	server, err := agentmcp.New(ctx, exchange, policy)
	if err != nil {
		log.Fatal(err)
	}
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
