package syncodec

import (
	"context"
	"testing"
	"time"
)

// newTestDriver returns a driver of a statistical generator with rate range
// [defaultRMin, testRMax].
func newTestDriver(t *testing.T, w FrameWriter, opts ...StatisticalCodecOption) *Driver {
	t.Helper()
	opts = append([]StatisticalCodecOption{WithRateRange(defaultRMin, testRMax)}, opts...)
	g, err := NewStatisticalGenerator(opts...)
	if err != nil {
		t.Fatal(err)
	}
	return NewDriver(g, w)
}

// newTestPerfectDriver returns a driver of a perfect generator.
func newTestPerfectDriver(t *testing.T, w FrameWriter, opts ...PerfectCodecOption) *Driver {
	t.Helper()
	return NewDriver(newTestPerfectGenerator(t, opts...), w)
}

// runDriver runs d in a new goroutine and returns a function that stops it
// and checks that Run returned nil.
func runDriver(t *testing.T, d *Driver) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	errs := make(chan error, 1)
	go func() { errs <- d.Run(ctx) }()
	return func() {
		t.Helper()
		cancel()
		select {
		case err := <-errs:
			if err != nil {
				t.Errorf("Run returned %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("Run did not return after cancel")
		}
	}
}

func TestDriverAccessors(t *testing.T) {
	d := newTestDriver(t, nopWriter{}, WithRateRange(500_000, 2_000_000), WithInitialTargetBitrate(1_000_000), WithReactionLatency(time.Hour))
	if lo, hi := d.RateRange(); lo != 500_000 || hi != 2_000_000 {
		t.Errorf("RateRange = [%v, %v], want [500000, 2000000]", lo, hi)
	}
	d.SetTargetBitrate(600_000)
	d.SetTargetBitrate(10_000_000)
	if got := d.TargetBitrate(); got != 600_000 {
		t.Errorf("applied = %v, want 600000", got)
	}
	if got := d.RequestedTargetBitrate(); got != 2_000_000 {
		t.Errorf("requested = %v, want clamped 2000000", got)
	}
}
