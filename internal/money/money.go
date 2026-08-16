package money

import (
	"fmt"
	"math"
	"strings"
)

type Money struct {
	Minor    int64
	Currency string
}

var zeroDecimal = map[string]bool{
	"BIF": true, "CLP": true, "DJF": true, "GNF": true, "ISK": true,
	"JPY": true, "KMF": true, "KRW": true, "PYG": true, "RWF": true,
	"UGX": true, "UYI": true, "VND": true, "VUV": true, "XAF": true,
	"XOF": true, "XPF": true,
}

func Exponent(code string) int {
	if zeroDecimal[strings.ToUpper(code)] {
		return 0
	}
	return 2
}

func FromFloat(v float64, code string) Money {
	scale := math.Pow(10, float64(Exponent(code)))
	return Money{Minor: int64(math.Round(v * scale)), Currency: strings.ToUpper(code)}
}

func New(minor int64, code string) Money {
	return Money{Minor: minor, Currency: strings.ToUpper(code)}
}

func (m Money) Abs() Money {
	if m.Minor < 0 {
		return Money{Minor: -m.Minor, Currency: m.Currency}
	}
	return m
}

func (m Money) Sub(o Money) Money {
	return Money{Minor: m.Minor - o.Minor, Currency: m.Currency}
}

func (m Money) Add(o Money) Money {
	return Money{Minor: m.Minor + o.Minor, Currency: m.Currency}
}

func (m Money) IsZero() bool { return m.Minor == 0 }

func (m Money) Float() float64 {
	return float64(m.Minor) / math.Pow(10, float64(Exponent(m.Currency)))
}

func (m Money) String() string {
	exp := Exponent(m.Currency)
	neg := m.Minor < 0
	n := m.Minor
	if neg {
		n = -n
	}
	var body string
	if exp == 0 {
		body = group(fmt.Sprintf("%d", n))
	} else {
		div := int64(math.Pow(10, float64(exp)))
		body = fmt.Sprintf("%s.%0*d", group(fmt.Sprintf("%d", n/div)), exp, n%div)
	}
	sign := ""
	if neg {
		sign = "-"
	}
	if m.Currency == "" {
		return sign + body
	}
	return sign + body + " " + m.Currency
}

func group(s string) string {
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	lead := len(s) % 3
	if lead > 0 {
		b.WriteString(s[:lead])
	}
	for i := lead; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
