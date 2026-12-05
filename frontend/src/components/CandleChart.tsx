import React, { useEffect, useMemo, useRef, useState } from "react";
import type { Candle } from "../lib/candles";

type CandleChartProps = {
  candles: Candle[];
  intervalMs: number;
  /** How many buckets the window spans, ending at the current one. */
  slots?: number;
  height?: number;
  formatPrice: (minor: number) => string;
  formatVolume: (minor: number) => string;
};

const GUTTER = 76; // right-hand price axis
const TIME_AXIS = 22;
const VOLUME_SHARE = 0.18;

/**
 * Drawn in real pixels (measured, not a stretched viewBox) so wicks stay one
 * pixel wide and bodies keep square edges at any width.
 */
export const CandleChart: React.FC<CandleChartProps> = ({
  candles,
  intervalMs,
  slots = 48,
  height = 300,
  formatPrice,
  formatVolume
}) => {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [hover, setHover] = useState<number>();
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width));
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  // The window slides with the clock even when nothing trades.
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 5_000);
    return () => window.clearInterval(id);
  }, []);

  const layout = useMemo(() => {
    const last = Math.floor(now / intervalMs) * intervalMs;
    const first = last - (slots - 1) * intervalMs;
    const visible = candles.filter((c) => c.start >= first && c.start <= last);

    const plotWidth = Math.max(width - GUTTER, 0);
    const slotWidth = plotWidth / slots;
    const bodyWidth = Math.max(Math.min(slotWidth * 0.66, 14), 1);
    const priceHeight = (height - TIME_AXIS) * (1 - VOLUME_SHARE) - 8;
    const volumeTop = priceHeight + 8;
    const volumeHeight = height - TIME_AXIS - volumeTop;

    let low = Math.min(...visible.map((c) => c.low));
    let high = Math.max(...visible.map((c) => c.high));
    const pad = (high - low || high * 0.002 || 1) * 0.12;
    low -= pad;
    high += pad;
    const y = (price: number) => priceHeight - ((price - low) / (high - low)) * priceHeight;
    const x = (start: number) => ((start - first) / intervalMs + 0.5) * slotWidth;
    const maxVolume = Math.max(...visible.map((c) => c.volume), 1);

    const ticks = Array.from({ length: 5 }, (_, i) => low + ((high - low) * (i + 0.5)) / 5);
    const timeEvery = Math.ceil(slots / Math.max(Math.floor(plotWidth / 90), 1));
    const times = Array.from({ length: slots }, (_, i) => first + i * intervalMs).filter(
      (_, i) => (slots - 1 - i) % timeEvery === 0
    );

    return { first, visible, plotWidth, slotWidth, bodyWidth, priceHeight, volumeTop, volumeHeight, y, x, maxVolume, ticks, times };
  }, [candles, height, intervalMs, now, slots, width]);

  const hovered = hover === undefined ? undefined : layout.visible.find((c) => c.start === hover);
  const latest = layout.visible[layout.visible.length - 1];
  const shown = hovered ?? latest;

  const onMove = (e: React.MouseEvent<SVGSVGElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const slot = Math.floor((e.clientX - rect.left) / layout.slotWidth);
    setHover(slot >= 0 && slot < slots ? layout.first + slot * intervalMs : undefined);
  };

  const timeLabel = (t: number) =>
    new Date(t).toLocaleTimeString([], intervalMs >= 3_600_000
      ? { month: "short", day: "numeric", hour: "2-digit" }
      : { hour: "2-digit", minute: "2-digit" });

  return (
    <div className="candle-chart" ref={box}>
      <div className="candle-legend">
        {shown && (
          <>
            <span className="muted">{timeLabel(shown.start)}</span>
            <span><span className="muted">O</span> {formatPrice(shown.open)}</span>
            <span><span className="muted">H</span> {formatPrice(shown.high)}</span>
            <span><span className="muted">L</span> {formatPrice(shown.low)}</span>
            <span className={shown.close >= shown.open ? "status-success" : "status-danger"}>
              <span className="muted">C</span> {formatPrice(shown.close)}
            </span>
            <span><span className="muted">Vol</span> {formatVolume(shown.volume)}</span>
          </>
        )}
      </div>
      <div style={{ height }}>
        {width > 0 && (
          <svg width={width} height={height} onMouseMove={onMove} onMouseLeave={() => setHover(undefined)}>
            {layout.visible.length > 0 &&
              layout.ticks.map((p) => (
                <g key={p}>
                  <line className="candle-grid" x1={0} x2={layout.plotWidth} y1={layout.y(p)} y2={layout.y(p)} />
                  <text className="candle-axis" x={layout.plotWidth + 8} y={layout.y(p) + 4}>
                    {formatPrice(Math.round(p))}
                  </text>
                </g>
              ))}

            {layout.times.map((t) => (
              <text
                key={t}
                className="candle-axis"
                x={layout.x(t)}
                y={height - 6}
                textAnchor="middle"
              >
                {timeLabel(t)}
              </text>
            ))}

            {hover !== undefined && (
              <rect
                className="candle-hover"
                x={layout.x(hover) - layout.slotWidth / 2}
                width={layout.slotWidth}
                y={0}
                height={height - TIME_AXIS}
              />
            )}

            {layout.visible.map((c) => {
              const up = c.close >= c.open;
              const cx = Math.round(layout.x(c.start)) + 0.5;
              const top = layout.y(Math.max(c.open, c.close));
              const bottom = layout.y(Math.min(c.open, c.close));
              const volume = (c.volume / layout.maxVolume) * layout.volumeHeight;
              return (
                <g key={c.start} className={up ? "candle-up" : "candle-down"}>
                  <line x1={cx} x2={cx} y1={layout.y(c.high)} y2={layout.y(c.low)} />
                  <rect
                    x={cx - layout.bodyWidth / 2}
                    width={layout.bodyWidth}
                    y={top}
                    height={Math.max(bottom - top, 1)}
                  />
                  <rect
                    className="candle-volume"
                    x={cx - layout.bodyWidth / 2}
                    width={layout.bodyWidth}
                    y={layout.volumeTop + layout.volumeHeight - volume}
                    height={Math.max(volume, 1)}
                  />
                </g>
              );
            })}

            {latest && (
              <g className={latest.close >= latest.open ? "candle-up" : "candle-down"}>
                <line
                  className="candle-last-line"
                  x1={0}
                  x2={layout.plotWidth}
                  y1={layout.y(latest.close)}
                  y2={layout.y(latest.close)}
                />
                <rect
                  className="candle-last-tag"
                  x={layout.plotWidth + 2}
                  y={layout.y(latest.close) - 9}
                  width={GUTTER - 4}
                  height={18}
                  rx={3}
                />
                <text className="candle-last-text" x={layout.plotWidth + 8} y={layout.y(latest.close) + 4}>
                  {formatPrice(latest.close)}
                </text>
              </g>
            )}
          </svg>
        )}
      </div>
    </div>
  );
};
