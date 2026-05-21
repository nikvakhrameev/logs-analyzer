package types

import "fmt"

type DurationTime string

const (
	Duration1m  DurationTime = "1m"
	Duration5m  DurationTime = "5m"
	Duration15m DurationTime = "15m"
	Duration30m DurationTime = "30m"
	Duration1h  DurationTime = "1h"
	Duration3h  DurationTime = "3h"
	Duration6h  DurationTime = "6h"
	Duration12h DurationTime = "12h"
	Duration24h DurationTime = "24h"
	Duration2d  DurationTime = "2d"
	Duration5d  DurationTime = "5d"
	Duration7d  DurationTime = "7d"
	Duration30d DurationTime = "30d"
	Duration60d DurationTime = "60d"
	Duration90d DurationTime = "90d"
)

var validDurations = map[DurationTime]struct{}{
	Duration1m: {}, Duration5m: {}, Duration15m: {}, Duration30m: {},
	Duration1h: {}, Duration3h: {}, Duration6h: {}, Duration12h: {},
	Duration24h: {}, Duration2d: {}, Duration5d: {}, Duration7d: {},
	Duration30d: {}, Duration60d: {}, Duration90d: {},
}

func (d DurationTime) Validate() error {
	if d == "" {
		return fmt.Errorf("duration is required")
	}
	if _, ok := validDurations[d]; !ok {
		return fmt.Errorf("duration %q is invalid (expected one of: 1m, 5m, 15m, 30m, 1h, 3h, 6h, 12h, 24h, 2d, 5d, 7d, 30d, 60d, 90d)", d)
	}
	return nil
}
