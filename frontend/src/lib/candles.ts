import type { MarketTrade } from "../types";

/**
 * Candles are bucketed here, from the same executions the tape shows. There is
 * no candle endpoint yet, so the interval is the viewer's choice and is always
 * shown next to the chart. Prices stay integer minor units throughout.
 */
export type Candle = {
  /** Bucket start, ms since epoch. */
  start: number;
  open: number;
  high: number;
  low: number;
  close: number;
  /** Base minor units traded in the bucket. */
  volume: number;
  trades: number;
};

export const INTERVALS = [
  { label: "1m", ms: 60_000 },
  { label: "5m", ms: 5 * 60_000 },
  { label: "15m", ms: 15 * 60_000 },
  { label: "1h", ms: 60 * 60_000 }
] as const;

/**
 * Groups trades into fixed buckets of `intervalMs`, oldest first. Only buckets
 * that had a trade are returned: a minute nobody traded in has no open or
 * close, and drawing one would invent a price.
 */
export function toCandles(trades: MarketTrade[], intervalMs: number): Candle[] {
  const ordered = trades
    .map((t) => ({ t: Date.parse(t.executed_at), id: t.id, price: t.price, quantity: t.quantity }))
    .filter((t) => Number.isFinite(t.t))
    .sort((a, b) => a.t - b.t || a.id - b.id);

  const candles: Candle[] = [];
  for (const trade of ordered) {
    const start = Math.floor(trade.t / intervalMs) * intervalMs;
    const last = candles[candles.length - 1];
    if (last && last.start === start) {
      last.high = Math.max(last.high, trade.price);
      last.low = Math.min(last.low, trade.price);
      last.close = trade.price;
      last.volume += trade.quantity;
      last.trades += 1;
    } else {
      candles.push({
        start,
        open: trade.price,
        high: trade.price,
        low: trade.price,
        close: trade.price,
        volume: trade.quantity,
        trades: 1
      });
    }
  }
  return candles;
}
