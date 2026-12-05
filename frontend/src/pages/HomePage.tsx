import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { SourcedPanel } from "../components/DataSource";
import { StreamBadge } from "../components/StreamBadge";
import { MarketTable } from "../components/MarketTable";
import { useAuth } from "../hooks/useAuth";
import { useReference } from "../hooks/useReference";
import { ApiError, api, errorMessage } from "../lib/api";
import { toAmount } from "../lib/decimal";
import { fillFraction, formatBalance, formatOrderLegs } from "../lib/markets";
import { useMarketStream } from "../hooks/useMarketStream";
import { usePolling } from "../hooks/usePolling";
import { formatPrice, formatQuantity } from "../lib/markets";
import { INTERVALS, toCandles } from "../lib/candles";
import { CandleChart } from "../components/CandleChart";
import type { MarketTrade, Order, WalletBalance } from "../types";

const TRADE_WINDOW = 500;

export const HomePage: React.FC = () => {
  const { user, token, logout } = useAuth();
  const { reference } = useReference();

  const [balances, setBalances] = useState<WalletBalance[]>([]);
  const [walletError, setWalletError] = useState<string>();
  const [walletLoading, setWalletLoading] = useState(false);

  const [orders, setOrders] = useState<Order[]>([]);
  const [selectedSymbol, setSelectedSymbol] = useState<string>(
    reference.markets[0]?.symbol ?? ""
  );
  const [tape, setTape] = useState<MarketTrade[]>([]);


  useEffect(() => {
    if (!token) return;
    let cancelled = false;

    (async () => {
      setWalletLoading(true);
      setWalletError(undefined);
      try {
        // Both are the caller's own state and share a failure mode, so one
        // round trip pair keeps the summary internally consistent.
        const [wallet, orderList] = await Promise.all([
          api.getWallet(token),
          api.getOrders(token)
        ]);
        if (cancelled) return;
        setBalances(wallet.balances ?? []);
        setOrders(orderList.orders ?? []);
      } catch (err) {
        if (cancelled) return;
        if (err instanceof ApiError && err.isUnauthorized) {
          logout();
          return;
        }
        setWalletError(errorMessage(err));
      } finally {
        if (!cancelled) setWalletLoading(false);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [logout, token]);

  // Candles are bucketed from executions in the browser (see lib/candles), so
  // the chart asks for as many as the API will give.
  const loadTape = useCallback(async () => {
    if (!selectedSymbol) return;
    try {
      const res = await api.getMarketTrades(selectedSymbol, TRADE_WINDOW);
      setTape(res.trades ?? []);
    } catch {
      // The panel renders its own empty state; a failed poll is not worth a
      // banner on the landing page.
    }
  }, [selectedSymbol]);

  // The chart is the same executions the tape shows, so it takes the same feed.
  // The snapshot is REST; everything after arrives pushed.
  const streamStatus = useMarketStream(selectedSymbol, {
    onTrade: (trade) =>
      setTape((prev) => (prev.some((t) => t.id === trade.id) ? prev : [trade, ...prev].slice(0, TRADE_WINDOW))),
    onResync: loadTape
  });

  usePolling(loadTape, 8000, Boolean(selectedSymbol) && streamStatus !== "live");

  const [interval, setCandleInterval] = useState<number>(INTERVALS[0].ms);
  const candles = useMemo(() => toCandles(tape, interval), [tape, interval]);
  const last = tape[0];
  const intervalLabel = INTERVALS.find((i) => i.ms === interval)?.label;

  const recentOrders = orders.slice(0, 5);

  return (
    <div className="grid">
      <SourcedPanel
        eyebrow="Account"
        title={user ? `Hello, ${user.fullname}` : "Welcome"}
        kind="live"
        endpoint="GET /users/me, GET /wallets/me"
        devNote="Identity and balances read from Postgres."
        actions={
          <>
            <Link to="/wallet">
              <button type="button" className="ghost-button">
                Wallet
              </button>
            </Link>
            <Link to="/trades/new">
              <button type="button">New Trade</button>
            </Link>
          </>
        }
      >
        <div className="muted" style={{ marginBottom: 12 }}>
          {user?.email}
        </div>

        {walletError && <div className="pill status-danger">{walletError}</div>}

        <div className="inline-actions" style={{ gap: 12 }}>
          {balances.map((balance) => (
            <div className="card" key={balance.id}>
              <div className="muted">{balance.currency} available</div>
              <strong style={{ fontSize: 20 }}>
                {formatBalance(reference, balance.available, balance.currency)}
              </strong>
              {toAmount(balance.locked) > 0n && (
                <div className="muted">
                  {formatBalance(reference, balance.locked, balance.currency)} locked
                </div>
              )}
            </div>
          ))}
          {balances.length === 0 && (
            <div className="muted">{walletLoading ? "Loading balances…" : "No balances yet."}</div>
          )}
        </div>
      </SourcedPanel>

      <SourcedPanel
        eyebrow="Market moves"
        title={selectedSymbol || "Markets"}
        kind="live"
        endpoint="GET /markets/{symbol}/trades"
        note={<>Open, high, low and close for each {intervalLabel} interval, from every trade on this market.</>}
        devNote={
          <>
            Candles are bucketed in the browser from up to {TRADE_WINDOW} executions returned by{" "}
            <code>GET /markets/{"{symbol}"}/trades</code>. There is no candle endpoint yet, so the
            interval is the viewer&apos;s choice, and an interval with no trades is left empty rather
            than given an invented price.
          </>
        }
        actions={
          <>
            <StreamBadge status={streamStatus} />
            <div className="pill">
              <span className="muted">Last </span>
              <strong>
                {last ? formatPrice(reference, selectedSymbol, last.price) : "—"}
              </strong>
            </div>
          </>
        }
      >
        <div className="chart-toolbar">
          <div className="segmented" role="group" aria-label="Candle interval">
            {INTERVALS.map((i) => (
              <button
                key={i.ms}
                type="button"
                className={i.ms === interval ? "segment segment-on" : "segment"}
                aria-pressed={i.ms === interval}
                onClick={() => setCandleInterval(i.ms)}
              >
                {i.label}
              </button>
            ))}
          </div>
          <select
            value={selectedSymbol}
            onChange={(e) => setSelectedSymbol(e.target.value)}
            style={{ width: 140 }}
            aria-label="Market"
          >
            {reference.markets.map((m) => (
              <option key={m.symbol} value={m.symbol}>
                {m.symbol}
              </option>
            ))}
          </select>
        </div>
        <CandleChart
          candles={candles}
          intervalMs={interval}
          formatPrice={(p) => formatPrice(reference, selectedSymbol, p)}
          formatVolume={(q) => formatQuantity(reference, selectedSymbol, q)}
        />
        {candles.length === 0 && (
          <div className="muted" style={{ marginTop: 8 }}>
            Nothing has traded on {selectedSymbol || "this market"} yet. Candles appear as orders cross.
          </div>
        )}
      </SourcedPanel>

      <SourcedPanel
        eyebrow="Activity"
        title="Recent orders"
        kind="live"
        endpoint="GET /orders"
        note="Your five most recent orders."
        actions={
          <Link to="/trades">
            <button type="button" className="ghost-button">
              View all
            </button>
          </Link>
        }
      >
        <table className="table">
          <thead>
            <tr>
              <th>ID</th>
              <th>Market</th>
              <th>Side</th>
              <th style={{ textAlign: "right" }}>Quantity</th>
              <th style={{ textAlign: "right" }}>Filled</th>
              <th style={{ textAlign: "right" }}>Limit price</th>
              <th>Status</th>
              <th>Placed</th>
            </tr>
          </thead>
          <tbody>
            {recentOrders.map((order) => {
              const legs = formatOrderLegs(reference, order);
              const filled = fillFraction(order);
              return (
                <tr key={order.id}>
                  <td>{order.id}</td>
                  <td>{order.market}</td>
                  <td style={{ color: order.side === "buy" ? "var(--success)" : "var(--danger)" }}>
                    {order.side}
                  </td>
                  <td style={{ textAlign: "right" }}>{legs.quantity}</td>
                  <td style={{ textAlign: "right" }} className={filled ? undefined : "muted"}>
                    {Math.round(filled * 100)}%
                  </td>
                  <td style={{ textAlign: "right" }}>{legs.price}</td>
                  <td>
                    <span className="tag">{order.status}</span>
                  </td>
                  <td className="muted">{new Date(order.created_at).toLocaleString()}</td>
                </tr>
              );
            })}
            {recentOrders.length === 0 && (
              <tr>
                <td colSpan={8} className="muted">
                  No orders yet. <Link to="/trades/new">Place one →</Link>
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </SourcedPanel>

      <MarketTable />
    </div>
  );
};
