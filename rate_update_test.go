package syncodec

import (
	"testing"
	"time"
)

type nopWriter struct{}

func (nopWriter) WriteFrame(Frame) {}

const testRMax = 10_000_000

// newTestCodec returns a codec with rate range [defaultRMin, testRMax].
func newTestCodec(t *testing.T, opts ...StatisticalCodecOption) *StatisticalCodec {
	t.Helper()
	opts = append([]StatisticalCodecOption{WithRateRange(defaultRMin, testRMax)}, opts...)
	c, err := NewStatisticalEncoder(nopWriter{}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestBitrateClamping(t *testing.T) {
	cases := []struct {
		name string
		rate int
		want int
	}{
		{"below", 10_000, defaultRMin},
		{"min", defaultRMin, defaultRMin},
		{"inside", 1_000_000, 1_000_000},
		{"max", defaultRMax, defaultRMax},
		{"above", 1_000_000_000, defaultRMax},
	}
	for _, tc := range cases {
		t.Run("initial/"+tc.name, func(t *testing.T) {
			c, err := NewStatisticalEncoder(nopWriter{}, WithInitialTargetBitrate(tc.rate))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.GetTargetBitrate(); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
		t.Run("runtime/"+tc.name, func(t *testing.T) {
			c, err := NewStatisticalEncoder(nopWriter{}, WithInitialTargetBitrate(500_000))
			if err != nil {
				t.Fatal(err)
			}
			c.SetTargetBitrate(tc.rate)
			c.applyPendingBitrate(time.Now())
			if got := c.GetTargetBitrate(); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPendingBitrateAppliedAfterTau(t *testing.T) {
	c := newTestCodec(t)
	start := time.Now()

	c.SetTargetBitrate(2_000_000)
	if wait := c.applyPendingBitrate(start); wait != 0 {
		t.Fatalf("first update delayed by %v", wait)
	}
	if got := c.GetTargetBitrate(); got != 2_000_000 {
		t.Fatalf("got %v, want 2000000", got)
	}

	c.SetTargetBitrate(3_000_000)
	c.SetTargetBitrate(4_000_000)
	wait := c.applyPendingBitrate(start.Add(50 * time.Millisecond))
	if want := c.tau - 50*time.Millisecond; wait != want {
		t.Errorf("wait = %v, want %v", wait, want)
	}
	if got := c.GetTargetBitrate(); got != 2_000_000 {
		t.Errorf("rate changed within tau: got %v", got)
	}

	c.applyPendingBitrate(start.Add(c.tau))
	if got := c.GetTargetBitrate(); got != 4_000_000 {
		t.Errorf("got %v, want 4000000", got)
	}
	if !c.lastTargetBitrateUpdate.Equal(start.Add(c.tau)) {
		t.Errorf("lastTargetBitrateUpdate = %v, want %v", c.lastTargetBitrateUpdate, start.Add(c.tau))
	}
	if c.hasPendingBitrate {
		t.Error("pending bitrate not cleared")
	}
}

func TestPendingBitrateAppliedByLoop(t *testing.T) {
	c := newTestCodec(t)
	c.tau = 20 * time.Millisecond
	go c.Start()
	defer c.Close()

	c.SetTargetBitrate(2_000_000)
	time.Sleep(5 * time.Millisecond)
	c.SetTargetBitrate(3_000_000)
	c.SetTargetBitrate(4_000_000)

	deadline := time.Now().Add(time.Second)
	for c.GetTargetBitrate() != 4_000_000 {
		if time.Now().After(deadline) {
			t.Fatalf("pending rate not applied, got %v", c.GetTargetBitrate())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestBurstThreshold(t *testing.T) {
	cases := []struct {
		name      string
		rate      int
		wantBurst bool
	}{
		{"small increase", 1_050_000, false},
		{"small decrease", 950_000, false},
		{"at threshold", 1_100_000, false},
		{"large increase", 1_500_000, true},
		{"large decrease", 500_000, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestCodec(t, WithInitialTargetBitrate(1_000_000))
			c.SetTargetBitrate(tc.rate)
			c.applyPendingBitrate(time.Now())
			if got := c.GetTargetBitrate(); got != tc.rate {
				t.Errorf("rate = %v, want %v", got, tc.rate)
			}
			if burst := c.remainingBurstFrames > 0; burst != tc.wantBurst {
				t.Errorf("burst = %v, want %v", burst, tc.wantBurst)
			}
		})
	}
}

func TestSmallChangeIsDamped(t *testing.T) {
	c := newTestCodec(t, WithInitialTargetBitrate(1_000_000))
	now := time.Now()
	c.SetTargetBitrate(1_050_000)
	c.applyPendingBitrate(now)
	c.SetTargetBitrate(1_000_000)
	if wait := c.applyPendingBitrate(now.Add(time.Millisecond)); wait == 0 {
		t.Error("small change not subject to tau")
	}
	if got := c.GetTargetBitrate(); got != 1_050_000 {
		t.Errorf("got %v, want 1050000", got)
	}
}

func TestWithBurstThresholdNegative(t *testing.T) {
	if _, err := NewStatisticalEncoder(nopWriter{}, WithBurstThreshold(-1)); err == nil {
		t.Error("expected error")
	}
}
