"""Run with: python3 -m unittest discover scripts"""

import types
import unittest

from market_maker import (
    ApiError, Maker, Unreachable, fmt, ladder, mid_price, moved, quantity_for, to_minor,
)


class Arithmetic(unittest.TestCase):
    def test_to_minor_is_exact(self):
        self.assertEqual(to_minor("60043.56", 2), 6_004_356)
        self.assertEqual(to_minor("0.00000001", 8), 1)
        self.assertEqual(to_minor("71.7", 2), 7_170)

    def test_to_minor_refuses_what_a_minor_unit_cannot_hold(self):
        with self.assertRaises(ValueError):
            to_minor("0.001", 2)
        with self.assertRaises(ValueError):
            to_minor("", 2)

    def test_fmt(self):
        self.assertEqual(fmt(6_004_356, 2), "60043.56")
        self.assertEqual(fmt(5, 8), "0.00000005")

    def test_mid_rounds_down_and_refuses_a_crossed_book(self):
        self.assertEqual(mid_price(100, 101), 100)
        self.assertEqual(mid_price(100, 102), 101)
        with self.assertRaises(ValueError):
            mid_price(102, 101)
        with self.assertRaises(ValueError):
            mid_price(0, 1)

    def test_ladder_never_crosses_mid(self):
        for mid in (1, 7, 101, 7_179, 6_004_356):
            quotes = ladder(mid, levels=5, first_bps=1, step_bps=1)
            for (side, _), price in quotes.items():
                if side == "buy":
                    self.assertLess(price, mid)
                    self.assertGreater(price, 0)
                else:
                    self.assertGreater(price, mid)

    def test_ladder_prices(self):
        # $60,000.00 mid, 10 bps apart: bids 59,940.00 / 59,880.00, asks 60,060.00 / 60,120.00.
        self.assertEqual(ladder(6_000_000, levels=2, first_bps=10, step_bps=10), {
            ("buy", 0): 5_994_000, ("sell", 0): 6_006_000,
            ("buy", 1): 5_988_000, ("sell", 1): 6_012_000,
        })

    def test_ladder_rounds_away_from_mid_onto_the_tick(self):
        quotes = ladder(1_001, levels=1, first_bps=10, step_bps=0, tick=5)
        self.assertEqual(quotes, {("buy", 0): 995, ("sell", 0): 1_005})

    def test_ladder_drops_bids_that_would_be_free(self):
        self.assertEqual(ladder(1, levels=1, first_bps=10, step_bps=0), {("sell", 0): 2})

    def test_quantity_for(self):
        # $1,000 at $60,000 a coin is 1/60 BTC, rounded down to the satoshi.
        self.assertEqual(quantity_for(100_000, 6_000_000, 8), 1_666_666)
        # A cent at $10,000,000 a coin is under a satoshi; never quote zero.
        self.assertEqual(quantity_for(1, 1_000_000_000, 8), 1)

    def test_moved(self):
        self.assertFalse(moved(10_000, 10_004, 5))
        self.assertTrue(moved(10_000, 10_005, 5))
        self.assertTrue(moved(10_000, 9_995, 5))


class FakeExchange:
    def __init__(self):
        self.next_id = 0
        self.resting = {}
        self.cancelled = []
        self.deposits = []
        self.refuse_once = False

    def place(self, market, side, quantity, price):
        if self.refuse_once:
            self.refuse_once = False
            raise ApiError(422, "insufficient funds")
        self.next_id += 1
        self.resting[self.next_id] = (side, quantity, price)
        return self.next_id

    def cancel(self, order_id):
        self.cancelled.append(order_id)
        self.resting.pop(order_id, None)

    def deposit(self, currency, minor):
        self.deposits.append((currency, minor))


class FakeSource:
    def __init__(self, bid, ask):
        self.quote = (bid, ask)

    def best(self, symbol):
        if self.quote is None:
            raise Unreachable("down")
        return self.quote


class MakerLoop(unittest.TestCase):
    def setUp(self):
        self.now = 0.0
        self.exchange = FakeExchange()
        self.source = FakeSource("60000.00", "60000.02")
        args = types.SimpleNamespace(levels=2, first_bps=10, step_bps=10, requote_bps=5,
                                     notional=1_000, stale_after=10.0)
        self.maker = Maker(self.exchange, self.source,
                           {"symbol": "BTC-USD", "base": "BTC", "quote": "USD"},
                           {"BTC": 8, "USD": 2}, args,
                           clock=lambda: self.now, log=lambda *_: None)

    def test_first_step_rests_the_whole_ladder(self):
        self.maker.step()
        self.assertEqual(len(self.exchange.resting), 4)
        self.assertEqual(self.maker.anchor, 6_000_001)

    def test_a_small_move_leaves_the_ladder_alone(self):
        self.maker.step()
        self.source.quote = ("60010.00", "60010.02")  # under 5 bps
        self.maker.step()
        self.assertEqual(self.exchange.cancelled, [])

    def test_a_large_move_replaces_the_ladder(self):
        self.maker.step()
        first = set(self.exchange.resting)
        self.source.quote = ("60100.00", "60100.02")
        self.maker.step()
        self.assertEqual(set(self.exchange.cancelled), first)
        self.assertEqual(len(self.exchange.resting), 4)
        self.assertEqual(self.maker.anchor, 6_010_001)

    def test_a_filled_quote_is_replaced_at_the_same_price(self):
        self.maker.step()
        key = ("sell", 0)
        quote = self.maker.quotes[key]
        self.maker.filled(quote["id"], quote["left"] - 1)
        self.maker.step()
        self.assertEqual(self.maker.quotes[key]["id"], quote["id"])  # partial: still resting
        self.maker.filled(quote["id"], 1)
        self.maker.step()
        self.assertNotEqual(self.maker.quotes[key]["id"], quote["id"])
        self.assertEqual(self.maker.quotes[key]["price"], quote["price"])

    def test_a_stale_price_pulls_every_quote(self):
        self.maker.step()
        self.source.quote = None
        self.now = 5.0
        self.maker.step()
        self.assertEqual(len(self.exchange.resting), 4)  # a short outage is tolerated
        self.now = 11.0
        self.maker.step()
        self.assertEqual(self.exchange.resting, {})
        self.assertIsNone(self.maker.anchor)

    def test_insufficient_funds_tops_up_and_retries(self):
        self.exchange.refuse_once = True
        self.maker.step()
        self.assertEqual(len(self.exchange.resting), 4)
        self.assertEqual(self.exchange.deposits, [("USD", 100_000 * 2 * 2)])


if __name__ == "__main__":
    unittest.main()
