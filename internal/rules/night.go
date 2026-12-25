package rules

import (
	"fmt"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// The night shift is off until a person switches it on, and what it may do in one night stands in
// the rules file, like the period of a grooming.

const (
	// MostNightItems is more than a person wants to review over a coffee.
	MostNightItems = 3

	DefaultNightMinutes = 60
	leastNightMinutes   = 10
	mostNightMinutes    = 240
)

// CheckNight says what is wrong with the limits of a night, or "". No items is off.
func CheckNight(items, minutes int) string {
	switch {
	case items < 0 || items > MostNightItems:
		return fmt.Sprintf("a night has %d items, and it is 1 to %d", items, MostNightItems)
	case minutes < leastNightMinutes || minutes > mostNightMinutes:
		return fmt.Sprintf("a night has %d minutes, and it is %d to %d", minutes, leastNightMinutes, mostNightMinutes)
	}
	return ""
}

// SetNight records the limits of a night in the rules file of a repository and returns the rules
// as they are then. No items switches the night shift off and leaves the minutes as they are.
func SetNight(root string, items, minutes int) (*Rules, *api.Error) {
	if items > 0 {
		if why := CheckNight(items, minutes); why != "" {
			return nil, api.Errorf(api.CodeUsage, "%s", why)
		}
	}
	byHand := fmt.Sprintf("put items = %d under [night] in it", items)
	says := func(r *Rules) bool {
		return r.NightItems == items && (items == 0 || int(r.NightTime.Minutes()) == minutes)
	}
	return record(root, "the night shift", byHand, says, func(text string) string {
		if items > 0 {
			text = setKey(text, "night", "minutes", fmt.Sprint(minutes))
		}
		return setKey(text, "night", "items", fmt.Sprint(items))
	}, says)
}
