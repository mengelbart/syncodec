package syncodec

import (
	"math"
	"time"
)

// addSkips returns pending plus n, saturating at math.MaxInt. It ignores a
// non-positive n.
func addSkips(pending, n int) int {
	if n <= 0 {
		return pending
	}
	if n > math.MaxInt-pending {
		return math.MaxInt
	}
	return pending + n
}

// skippedFrame returns a skipped frame.
func skippedFrame(seq uint64, now time.Duration, rate int, d time.Duration, res Resolution) Frame {
	return Frame{
		Seq:           seq,
		Timestamp:     now,
		TargetBitrate: rate,
		Duration:      d,
		Resolution:    res,
		Skipped:       true,
	}
}
