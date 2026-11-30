#!/usr/bin/env python3
"""
Keep a house market maker quoting around Coinbase's live price.

Without an outside price, the exchange's prices are whatever the last
participants made them, so a profit or loss measured on it means nothing. This
runs one account that rests a ladder of bids and asks around Coinbase's mid on
every market both venues list, and moves the ladder when the real price moves.
Anyone trading here then trades at roughly the real market price, and a large
order walks the ladder and pays for it.

It is an ordinary API client: no backend changes and no special privileges.
Quotes go through POST /orders like anyone else's, so the ledger and every
invariant treat them like any other order.

What it deliberately does not do is mirror Coinbase's order book. That would be
hundreds of order writes a second, and fills here never consume liquidity there,
so the mirror would stop being a book.

Safety, which matters more than the strategy:

  - stale price   no fresh Coinbase price for --stale-after seconds pulls every
                  quote on that market. A frozen quote while the real price
                  moves is free money for whoever trades against it.
  - startup       cancels anything the account left resting, e.g. after a crash.
  - shutdown      Ctrl-C or SIGTERM cancels every quote before exiting.
  - funding       an order refused for insufficient funds is topped up with a
                  paper deposit and retried once.

Amounts are integer minor units, as everywhere else. Coinbase's decimal strings
are converted exactly with Decimal and the exponents from GET /currencies, and
a market whose Coinbase price increment our quote currency cannot represent is
refused at startup rather than rounded.

Usage:

    python3 scripts/market_maker.py
    python3 scripts/market_maker.py --markets BTC-USD --levels 3 --notional 500
"""

import argparse
import json
import os
import signal
import time
import urllib.error
import urllib.request
from decimal import Decimal, InvalidOperation

COINBASE = "https://api.coinbase.com/api/v3/brokerage/market"
USER_AGENT = "paper-exchange-market-maker"
OPEN = ("open", "partially_filled")


class ApiError(Exception):
    def __init__(self, status, detail):
        super().__init__(f"HTTP {status}: {detail}")
        self.status = status
        self.detail = detail


class Unreachable(Exception):
    pass


def http_json(method, url, token=None, body=None, timeout=10):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(url, data=data, method=method)
    req.add_header("User-Agent", USER_AGENT)
    if body is not None:
        req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as res:
            raw = res.read().decode().strip()
            return json.loads(raw) if raw else None
    except urllib.error.HTTPError as err:
        raise ApiError(err.code, err.read().decode().strip()) from None
    except (urllib.error.URLError, TimeoutError, ConnectionError) as err:
        raise Unreachable(f"{url}: {err}") from None


# ── pure arithmetic: everything here is integer minor units ──────────────────


def to_minor(text, exponent):
    """Exact decimal string → minor units. Refuses anything finer than a minor unit."""
    try:
        value = Decimal(text).scaleb(exponent)
    except InvalidOperation:
        raise ValueError(f"not a decimal: {text!r}") from None
    if value != value.to_integral_value():
        raise ValueError(f"{text} is finer than 10^-{exponent}")
    return int(value)


def fmt(minor, exponent):
    sign = "-" if minor < 0 else ""
    whole, frac = divmod(abs(minor), 10 ** exponent)
    return f"{sign}{whole}.{frac:0{exponent}d}" if exponent else f"{sign}{whole}"


def mid_price(bid, ask):
    if not 0 < bid <= ask:
        raise ValueError(f"not a market: bid {bid}, ask {ask}")
    return (bid + ask) // 2


def round_down(price, tick):
    return price // tick * tick


def round_up(price, tick):
    return -(-price // tick) * tick


def ladder(mid, levels, first_bps, step_bps, tick=1):
    """
    {(side, level): price} around mid. Bids round down and asks round up, so with
    first_bps > 0 every bid is below mid and every ask above it: the ladder can
    never cross itself.
    """
    if first_bps <= 0:
        raise ValueError("first_bps must be positive")
    quotes = {}
    for level in range(levels):
        bps = first_bps + level * step_bps
        bid = round_down(mid * (10_000 - bps) // 10_000, tick)
        ask = round_up(-(-mid * (10_000 + bps) // 10_000), tick)
        if bid > 0:
            quotes[("buy", level)] = bid
        quotes[("sell", level)] = ask
    return quotes


def quantity_for(notional, price, base_exp):
    """Base minor units worth `notional` quote minor units at `price` per whole base."""
    return max(notional * 10 ** base_exp // price, 1)


def moved(old, new, threshold_bps):
    return abs(new - old) * 10_000 >= threshold_bps * old


# ── the two venues ───────────────────────────────────────────────────────────


class Coinbase:
    def product(self, symbol):
        return http_json("GET", f"{COINBASE}/products/{symbol}", timeout=5)

    def best(self, symbol):
        """(best_bid, best_ask) as Coinbase's decimal strings."""
        book = http_json("GET", f"{COINBASE}/products/{symbol}/ticker?limit=1", timeout=5)
        if not book.get("best_bid") or not book.get("best_ask"):
            raise ApiError(0, f"{symbol}: no best bid/ask in ticker")
        return book["best_bid"], book["best_ask"]


class Exchange:
    """Our API, as the house account. Re-logs in once when the token expires."""

    def __init__(self, base, email, password):
        self.base = base.rstrip("/")
        self.email = email
        self.password = password
        self.token = None

    def call(self, method, path, body=None, auth=True):
        try:
            return http_json(method, self.base + path, self.token if auth else None, body)
        except ApiError as err:
            if not (auth and err.status == 401):
                raise
            self.login()
            return http_json(method, self.base + path, self.token, body)

    def login(self):
        body = {"email": self.email, "password": self.password}
        try:
            self.token = http_json("POST", self.base + "/auth/login", body=body)["token"]
        except ApiError as err:
            if err.status != 401:
                raise
            http_json("POST", self.base + "/users",
                      body={**body, "fullname": "House Market Maker"})
            self.token = http_json("POST", self.base + "/auth/login", body=body)["token"]

    def currencies(self):
        return {c["code"]: c["exponent"] for c in self.call("GET", "/currencies", auth=False)}

    def markets(self):
        return self.call("GET", "/markets", auth=False)

    def deposit(self, currency, minor):
        self.call("PATCH", "/wallets/me", {"currency": currency, "amount": minor})

    def place(self, market, side, quantity, price):
        ack = self.call("POST", "/orders", {
            "market": market, "side": side, "quantity": quantity, "price": price,
        })
        return ack["order_id"]

    def cancel(self, order_id):
        try:
            self.call("DELETE", f"/orders/{order_id}")
        except ApiError as err:
            # Already filled or cancelled: the quote is gone either way.
            if err.status not in (404, 409):
                raise

    def orders(self):
        return self.call("GET", "/orders?limit=500")["orders"]

    def fills(self, limit=200):
        return self.call("GET", f"/trades?limit={limit}")["trades"]


# ── one market's quotes ──────────────────────────────────────────────────────


class Maker:
    def __init__(self, exchange, source, market, exponents, args, clock=time.monotonic, log=print):
        self.exchange = exchange
        self.source = source
        self.symbol = market["symbol"]
        self.base, self.quote = market["base"], market["quote"]
        self.base_exp = exponents[self.base]
        self.quote_exp = exponents[self.quote]
        self.args = args
        self.clock = clock
        self.log = log
        self.notional = args.notional * 10 ** self.quote_exp
        self.anchor = None          # the mid the resting ladder was built from
        self.quotes = {}            # (side, level) -> {"id", "price", "left"}
        self.last_fresh = clock()

    def reference(self):
        bid, ask = self.source.best(self.symbol)
        return mid_price(to_minor(bid, self.quote_exp), to_minor(ask, self.quote_exp))

    def step(self):
        try:
            mid = self.reference()
        except (ApiError, Unreachable, ValueError, KeyError) as err:
            if self.quotes and self.clock() - self.last_fresh > self.args.stale_after:
                self.log(f"{self.symbol}: price stale ({err}); pulling quotes")
                self.pull()
            return
        self.last_fresh = self.clock()

        if self.anchor is None or moved(self.anchor, mid, self.args.requote_bps):
            self.requote(mid)
        else:
            self.refill()

    def requote(self, mid):
        self.pull()
        self.anchor = mid
        for key in self.targets():
            self.post(key)
        prices = self.targets()
        self.log(f"{self.symbol}: mid {fmt(mid, self.quote_exp)}, quoting "
                 f"{fmt(min(prices.values()), self.quote_exp)} … {fmt(max(prices.values()), self.quote_exp)}")

    def refill(self):
        for key in self.targets():
            if key not in self.quotes:
                self.post(key)

    def targets(self):
        a = self.args
        return ladder(self.anchor, a.levels, a.first_bps, a.step_bps)

    def post(self, key):
        side, _ = key
        price = self.targets()[key]
        quantity = quantity_for(self.notional, price, self.base_exp)
        try:
            order_id = self.exchange.place(self.symbol, side, quantity, price)
        except ApiError as err:
            if err.status != 422:
                raise
            self.top_up(side, quantity, price)
            order_id = self.exchange.place(self.symbol, side, quantity, price)
        self.quotes[key] = {"id": order_id, "price": price, "left": quantity}

    def top_up(self, side, quantity, price):
        # Enough for a whole side of the ladder twice over, so this is rare.
        if side == "buy":
            currency, amount = self.quote, self.notional * self.args.levels * 2
        else:
            currency, amount = self.base, quantity * self.args.levels * 2
        exponent = self.quote_exp if side == "buy" else self.base_exp
        self.log(f"{self.symbol}: depositing {fmt(amount, exponent)} {currency}")
        self.exchange.deposit(currency, amount)

    def filled(self, order_id, quantity):
        for key, quote in list(self.quotes.items()):
            if quote["id"] == order_id:
                quote["left"] -= quantity
                if quote["left"] <= 0:
                    del self.quotes[key]
                return

    def pull(self):
        # Cancels queue behind nothing but earlier requests on the same market's
        # worker, so a replacement ladder posted after this cannot meet these.
        for quote in self.quotes.values():
            self.exchange.cancel(quote["id"])
        self.quotes.clear()
        self.anchor = None


# ── wiring ───────────────────────────────────────────────────────────────────


def tradable(source, market, exponents):
    """None if Coinbase prices this market in steps our quote currency can hold, else why not."""
    try:
        product = source.product(market["symbol"])
    except (ApiError, Unreachable) as err:
        return f"not available on Coinbase ({err})"
    if product.get("status") != "online" or product.get("trading_disabled"):
        return f"Coinbase status {product.get('status')!r}"
    increment = product.get("price_increment") or product.get("quote_increment")
    try:
        to_minor(increment, exponents[market["quote"]])
    except (ValueError, TypeError):
        return f"Coinbase price increment {increment} is finer than a {market['quote']} minor unit"
    return None


def stop(*_):
    raise KeyboardInterrupt


def main():
    parser = argparse.ArgumentParser(
        description=__doc__.split("\n\n")[0],
        formatter_class=argparse.ArgumentDefaultsHelpFormatter,
    )
    parser.add_argument("--api", default="http://localhost:8080", help="base URL of the API")
    parser.add_argument("--markets", default="all", help="comma-separated symbols, or all")
    parser.add_argument("--levels", type=int, default=5, help="quotes per side")
    parser.add_argument("--first-bps", type=int, default=10, help="distance of the best quote from mid")
    parser.add_argument("--step-bps", type=int, default=10, help="distance between levels")
    parser.add_argument("--requote-bps", type=int, default=5, help="mid move that rebuilds the ladder")
    parser.add_argument("--notional", type=int, default=1_000, help="whole quote units per quote")
    parser.add_argument("--interval", type=float, default=1.0, help="seconds between price checks")
    parser.add_argument("--stale-after", type=float, default=10.0, help="seconds without a price before pulling quotes")
    parser.add_argument("--email", default="market-maker@house.local", help="house account")
    args = parser.parse_args()
    password = os.environ.get("MAKER_PASSWORD", "house-market-maker")

    exchange = Exchange(args.api, args.email, password)
    source = Coinbase()
    try:
        exchange.login()
        exponents = exchange.currencies()
        listed = exchange.markets()
    except Unreachable as err:
        raise SystemExit(f"Cannot reach the API ({err}). Start it with: cd src && go run ./cmd/main.go")

    wanted = None if args.markets == "all" else set(args.markets.split(","))
    makers = []
    for market in listed:
        if wanted is not None and market["symbol"] not in wanted:
            continue
        reason = tradable(source, market, exponents)
        if reason:
            print(f"{market['symbol']}: skipped, {reason}")
            continue
        makers.append(Maker(exchange, source, market, exponents, args))
    if not makers:
        raise SystemExit("no market to make")

    leftovers = [o for o in exchange.orders() if o["status"] in OPEN]
    for order in leftovers:
        exchange.cancel(order["id"])
    if leftovers:
        print(f"cancelled {len(leftovers)} order(s) left resting by an earlier run")

    by_symbol = {m.symbol: m for m in makers}
    last_fill = max((f["id"] for f in exchange.fills()), default=0)

    signal.signal(signal.SIGTERM, stop)
    print(f"quoting {', '.join(by_symbol)} as {args.email}; Ctrl-C to stop")
    try:
        while True:
            started = time.monotonic()
            try:
                fresh = [f for f in exchange.fills() if f["id"] > last_fill]
                for fill in fresh:
                    maker = by_symbol.get(fill["market"])
                    if maker:
                        maker.filled(fill["order_id"], fill["quantity"])
                last_fill = max([last_fill] + [f["id"] for f in fresh])
                for maker in makers:
                    maker.step()
            except (ApiError, Unreachable) as err:
                # One failed call should not end the run; the next pass retries.
                print(f"exchange error: {err}")
            time.sleep(max(0.0, args.interval - (time.monotonic() - started)))
    except KeyboardInterrupt:
        pass
    finally:
        for maker in makers:
            try:
                maker.pull()
            except (ApiError, Unreachable) as err:
                print(f"{maker.symbol}: could not pull quotes ({err}); the next run cancels them")
        print("stopped")


if __name__ == "__main__":
    main()
