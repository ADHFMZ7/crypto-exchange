package agentmcp

import "testing"

func TestToMinorIsExact(t *testing.T) {
	cases := []struct {
		text     string
		exponent int
		want     int64
	}{
		{"60000.50", 2, 6_000_050},
		{"60000.5", 2, 6_000_050},
		{"60000", 2, 6_000_000},
		{"0.015", 8, 1_500_000},
		{".5", 2, 50},
		{"0.00000001", 8, 1},
		{"1.230", 2, 123}, // trailing zeros past the exponent are not precision
	}
	for _, tc := range cases {
		got, err := toMinor(tc.text, tc.exponent)
		if err != nil || got != tc.want {
			t.Errorf("toMinor(%q, %d) = %d, %v; want %d", tc.text, tc.exponent, got, err, tc.want)
		}
	}
}

func TestToMinorRefusesWhatItCannotHoldExactly(t *testing.T) {
	for _, text := range []string{"0.001", "", "abc", "-1", "1e3", "0", "0.00", "1.2.3", "99999999999999999999"} {
		if got, err := toMinor(text, 2); err == nil {
			t.Errorf("toMinor(%q, 2) = %d, want an error", text, got)
		}
	}
}

func TestToDecimal(t *testing.T) {
	cases := []struct {
		minor    int64
		exponent int
		want     string
	}{
		{6_000_050, 2, "60000.50"},
		{1, 8, "0.00000001"},
		{0, 2, "0.00"},
		{-150, 2, "-1.50"},
		{7, 0, "7"},
	}
	for _, tc := range cases {
		if got := toDecimal(tc.minor, tc.exponent); got != tc.want {
			t.Errorf("toDecimal(%d, %d) = %q, want %q", tc.minor, tc.exponent, got, tc.want)
		}
	}
}
