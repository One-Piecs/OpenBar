package v3feed

import "time"

// ValidateRawDailyCheckpoint preserves date-v1 provider timestamps and
// finality. It neither infers a daily closing boundary nor adds a factor.
func ValidateRawDailyCheckpoint(p Checkpoint, now time.Time) error {
	if p.Dataset.Period != "1d" || p.Dataset.Session != "regular" || p.Dataset.Basis != "date-v1" || p.Dataset.Adjustment != "none" || p.validate(10000) != nil || p.Interval.End > now.UnixMilli() {
		return ErrInvalid
	}
	for _, o := range p.Bars {
		if o.ReceivedAt < o.Bar.OpenAt || o.ReceivedAt > now.UnixMilli() {
			return ErrInvalid
		}
	}
	return nil
}
