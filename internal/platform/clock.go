package platform

import "time"

// Clock is the only source of "now" for domain code (ADR-0007): evaluation
// freezes it with RADAR_SNAPSHOT so open tenders and time windows are
// computed as of the snapshot date.
type Clock interface {
	Now() time.Time
}

// NewClock returns a clock fixed at *snapshot, or the wall clock when snapshot
// is nil. The snapshot is copied, so later changes to it do not move the clock.
func NewClock(snapshot *time.Time) Clock {
	if snapshot == nil {
		return wallClock{}
	}
	return fixedClock{at: *snapshot}
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }

type fixedClock struct{ at time.Time }

func (c fixedClock) Now() time.Time { return c.at }
