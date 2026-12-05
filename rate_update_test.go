package syncodec

import (
	"testing"
	"time"
)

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
			g, err := NewStatisticalGenerator(WithInitialTargetBitrate(tc.rate))
			if err != nil {
				t.Fatal(err)
			}
			if got := g.TargetBitrate(epoch); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
			if f := g.Next(epoch); f.TargetBitrate != tc.want {
				t.Errorf("frame TargetBitrate = %v, want %v", f.TargetBitrate, tc.want)
			}
		})
		t.Run("runtime/"+tc.name, func(t *testing.T) {
			g, err := NewStatisticalGenerator(WithInitialTargetBitrate(500_000))
			if err != nil {
				t.Fatal(err)
			}
			g.SetTargetBitrate(epoch, tc.rate)
			if got := g.RequestedTargetBitrate(); got != tc.want {
				t.Errorf("requested = %v, want %v", got, tc.want)
			}
			if got := g.TargetBitrate(epoch); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPendingBitrateAppliedAfterTau(t *testing.T) {
	g := newTestGenerator(t, WithInitialTargetBitrate(1_000_000))
	tau := g.tau

	g.SetTargetBitrate(epoch, 2_000_000)
	if got := g.TargetBitrate(epoch); got != 2_000_000 {
		t.Fatalf("first update delayed, got %v", got)
	}

	g.SetTargetBitrate(at(50*time.Millisecond), 3_000_000)
	g.SetTargetBitrate(at(60*time.Millisecond), 4_000_000)
	if got := g.TargetBitrate(at(tau - time.Nanosecond)); got != 2_000_000 {
		t.Errorf("rate changed within tau: got %v", got)
	}
	if f := g.Next(at(tau - time.Nanosecond)); f.TargetBitrate != 2_000_000 {
		t.Errorf("frame within tau has rate %v, want 2000000", f.TargetBitrate)
	}
	if got := g.TargetBitrate(at(tau)); got != 4_000_000 {
		t.Errorf("rate at t_first+tau = %v, want 4000000", got)
	}

	// A frame after t_first+tau applies the rate as of t_first+tau.
	if f := g.Next(at(tau + 10*time.Millisecond)); f.TargetBitrate != 4_000_000 {
		t.Errorf("frame after tau has rate %v, want 4000000", f.TargetBitrate)
	}
	if !g.lastTransition.Equal(at(tau)) {
		t.Errorf("last transition at %v, want %v", g.lastTransition.Sub(epoch), tau)
	}
	g.SetTargetBitrate(at(tau+20*time.Millisecond), 1_000_000)
	if got := g.TargetBitrate(at(2*tau - time.Nanosecond)); got != 4_000_000 {
		t.Errorf("rate before 2*tau = %v, want 4000000", got)
	}
	if got := g.TargetBitrate(at(2 * tau)); got != 1_000_000 {
		t.Errorf("rate at 2*tau = %v, want 1000000", got)
	}
}

func TestPendingBitrateAppliedAtRequestAfterTau(t *testing.T) {
	g := newTestGenerator(t, WithInitialTargetBitrate(1_000_000))
	g.SetTargetBitrate(epoch, 2_000_000)
	later := at(3 * g.tau)
	g.SetTargetBitrate(later, 3_000_000)
	if got := g.TargetBitrate(later); got != 3_000_000 {
		t.Fatalf("got %v, want 3000000", got)
	}
	if !g.lastTransition.Equal(later) {
		t.Errorf("last transition at %v, want %v", g.lastTransition.Sub(epoch), later.Sub(epoch))
	}
}

func TestFirstUpdateAtZeroTime(t *testing.T) {
	g := newTestGenerator(t, WithInitialTargetBitrate(1_000_000))
	g.SetTargetBitrate(time.Time{}, 2_000_000)
	if got := g.TargetBitrate(time.Time{}); got != 2_000_000 {
		t.Errorf("got %v, want 2000000", got)
	}
}

func TestRequestedTargetBitrate(t *testing.T) {
	g := newTestGenerator(t, WithInitialTargetBitrate(1_000_000))
	if got := g.RequestedTargetBitrate(); got != 1_000_000 {
		t.Fatalf("initial requested = %v, want 1000000", got)
	}
	g.SetTargetBitrate(epoch, 2_000_000)
	g.SetTargetBitrate(at(time.Millisecond), 3_000_000)
	if got := g.TargetBitrate(at(time.Millisecond)); got != 2_000_000 {
		t.Errorf("applied = %v, want 2000000", got)
	}
	if got := g.RequestedTargetBitrate(); got != 3_000_000 {
		t.Errorf("requested = %v, want 3000000", got)
	}
	if got := g.TargetBitrate(at(g.tau)); got != 3_000_000 {
		t.Errorf("applied = %v, want 3000000", got)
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
			g := newDeterministicGenerator(t, 1_000_000, 8, 13_500)
			g.SetTargetBitrate(epoch, tc.rate)
			f := g.Next(epoch)
			if f.TargetBitrate != tc.rate {
				t.Errorf("rate = %v, want %v", f.TargetBitrate, tc.rate)
			}
			if f.KeyFrame != tc.wantBurst {
				t.Errorf("burst = %v, want %v", f.KeyFrame, tc.wantBurst)
			}
			if !tc.wantBurst {
				b0 := float64(tc.rate) / 8 / float64(g.fps)
				if want := g.clampFrameSize(b0); f.Size != want {
					t.Errorf("size = %d, want steady %d", f.Size, want)
				}
			}
		})
	}
}

func TestBurstThresholdOption(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 8, 13_500, WithBurstThreshold(0.6))
	g.SetTargetBitrate(epoch, 1_500_000)
	if f := g.Next(epoch); f.KeyFrame {
		t.Error("change of 50% entered transient state with threshold 0.6")
	}
	g.SetTargetBitrate(at(g.tau), 150_000)
	if f := g.Next(at(g.tau)); !f.KeyFrame {
		t.Error("change of 90% did not enter transient state with threshold 0.6")
	}
}

func TestSmallChangeIsDamped(t *testing.T) {
	g := newTestGenerator(t, WithInitialTargetBitrate(1_000_000))
	g.SetTargetBitrate(epoch, 1_050_000)
	g.SetTargetBitrate(at(time.Millisecond), 1_000_000)
	if got := g.TargetBitrate(at(time.Millisecond)); got != 1_050_000 {
		t.Errorf("small change not subject to tau: got %v, want 1050000", got)
	}
	if got := g.TargetBitrate(at(g.tau)); got != 1_000_000 {
		t.Errorf("got %v, want 1000000", got)
	}
}

func TestUnchangedRateIsNoTransition(t *testing.T) {
	g := newTestGenerator(t, WithInitialTargetBitrate(1_000_000))
	g.SetTargetBitrate(epoch, 1_000_000)
	if g.hasTransition || g.hasPendingBitrate {
		t.Fatal("request of the current rate counted as transition")
	}
	g.SetTargetBitrate(at(time.Millisecond), 2_000_000)
	if got := g.TargetBitrate(at(time.Millisecond)); got != 2_000_000 {
		t.Errorf("got %v, want 2000000", got)
	}
}

func TestZeroReactionLatency(t *testing.T) {
	g := newTestGenerator(t, WithInitialTargetBitrate(1_000_000), WithReactionLatency(0))
	for i, r := range []int{2_000_000, 3_000_000, 500_000} {
		g.SetTargetBitrate(epoch, r)
		if got := g.TargetBitrate(epoch); got != r {
			t.Errorf("update %d: got %v, want %v", i, got, r)
		}
	}
}

func TestStatisticalCodecRateRange(t *testing.T) {
	c, err := NewStatisticalCodec(nopWriter{})
	if err != nil {
		t.Fatal(err)
	}
	lo, hi := c.RateRange()
	if lo != defaultRMin || hi != defaultRMax {
		t.Errorf("RateRange = [%v, %v], want [%v, %v]", lo, hi, defaultRMin, defaultRMax)
	}
}

func TestStatisticalCodecBitrate(t *testing.T) {
	c, err := NewStatisticalCodec(nopWriter{}, WithInitialTargetBitrate(1_000_000), WithReactionLatency(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	c.SetTargetBitrate(500_000)
	c.SetTargetBitrate(1_000_000_000)
	if got := c.GetTargetBitrate(); got != 500_000 {
		t.Errorf("applied = %v, want 500000", got)
	}
	if got := c.GetRequestedTargetBitrate(); got != defaultRMax {
		t.Errorf("requested = %v, want clamped %v", got, defaultRMax)
	}
}

func TestPendingBitrateAppliedInRealTime(t *testing.T) {
	c, err := NewStatisticalCodec(nopWriter{}, WithRateRange(defaultRMin, testRMax), WithReactionLatency(20*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	c.SetTargetBitrate(2_000_000)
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
