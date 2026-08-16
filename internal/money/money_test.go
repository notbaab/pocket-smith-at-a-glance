package money

import "testing"

func TestFromFloat(t *testing.T) {
	cases := []struct {
		name  string
		v     float64
		code  string
		minor int64
	}{
		{"nzd basic", 1234.56, "NZD", 123456},
		{"round half away from zero negative", -1234.565, "NZD", -123457},
		{"jpy zero decimal", 1234, "JPY", 1234},
		{"float noise does not leak", 0.1 + 0.2, "NZD", 30},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := FromFloat(c.v, c.code).Minor
			if got != c.minor {
				t.Errorf("FromFloat(%v, %q).Minor = %d, want %d", c.v, c.code, got, c.minor)
			}
		})
	}
}

func TestString(t *testing.T) {
	cases := []struct {
		name string
		m    Money
		want string
	}{
		{"basic", New(123456, "NZD"), "1,234.56 NZD"},
		{"negative small", New(-50, "NZD"), "-0.50 NZD"},
		{"jpy grouping", New(1234567, "JPY"), "1,234,567 JPY"},
		{"zero", New(0, "NZD"), "0.00 NZD"},
		{"large", New(1000000000, "NZD"), "10,000,000.00 NZD"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.m.String()
			if got != c.want {
				t.Errorf("String() = %q, want %q", got, c.want)
			}
		})
	}
}
