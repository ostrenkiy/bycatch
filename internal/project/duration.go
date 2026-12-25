package project

import (
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// ParseDuration reads a duration in Go syntax ("90m", "1h30m", "36h") and also accepts
// "d" for days ("3d", "1d12h"). People think about claims and digests in days, and Go's
// own parser stops at hours.
func ParseDuration(s string) (time.Duration, error) {
	bad := func(why string) error {
		return api.Errorf(api.CodeUsage, "%q is not a duration: %s", s, why).
			Hint("write a number and a unit, such as 30m, 8h, 36h or 3d")
	}
	text := strings.TrimSpace(s)
	if text == "" {
		return 0, bad("it is empty")
	}
	negative := false
	if text[0] == '-' || text[0] == '+' {
		negative = text[0] == '-'
		text = text[1:]
	}
	if text == "" {
		return 0, bad("it has no number")
	}

	var total time.Duration
	for text != "" {
		// One segment is a number followed by a unit: split where the digits end and
		// again where the next number starts.
		n := 0
		for n < len(text) && (text[n] == '.' || (text[n] >= '0' && text[n] <= '9')) {
			n++
		}
		if n == 0 {
			return 0, bad("a number is missing before " + strconv.Quote(text))
		}
		u := n
		for u < len(text) && text[u] != '.' && (text[u] < '0' || text[u] > '9') {
			u++
		}
		number, unit := text[:n], text[n:u]
		text = text[u:]

		value, err := strconv.ParseFloat(number, 64)
		if err != nil {
			return 0, bad(strconv.Quote(number) + " is not a number")
		}
		var part time.Duration
		switch unit {
		case "":
			return 0, bad("the unit is missing after " + number)
		case "d":
			if value > float64(maxDuration/(24*time.Hour)) {
				return 0, bad("it is too long")
			}
			part = time.Duration(value * float64(24*time.Hour))
		default:
			if !goUnits[unit] {
				return 0, bad("the unit " + strconv.Quote(unit) + " is not one of s, m, h, d")
			}
			d, err := time.ParseDuration(number + unit)
			if err != nil {
				return 0, bad("it is too long")
			}
			part = d
		}
		if total > maxDuration-part {
			return 0, bad("it is too long")
		}
		total += part
	}
	if negative {
		total = -total
	}
	return total, nil
}

const maxDuration = time.Duration(1<<63 - 1)

// goUnits are the units time.ParseDuration knows.
var goUnits = map[string]bool{"ns": true, "us": true, "µs": true, "μs": true, "ms": true, "s": true, "m": true, "h": true}
