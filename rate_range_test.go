package syncodec

import (
	"testing"
	"time"
)

func TestSetRateRangeReclampsTarget(t *testing.T) {
	rec := &recorder{}
	g := newDeterministicGenerator(t, 1_000_000, 2, 5_000, WithObserver(rec), WithReactionLatency(time.Hour))

	g.SetRateRange(epoch, 200_000, 600_000)
	if lo, hi := g.RateRange(); lo != 200_000 || hi != 600_000 {
		t.Errorf("RateRange = [%v, %v], want [200000, 600000]", lo, hi)
	}
	if got := g.TargetBitrate(epoch); got != 600_000 {
		t.Errorf("TargetBitrate = %v, want 600000", got)
	}
	if got := g.RequestedTargetBitrate(); got != 600_000 {
		t.Errorf("RequestedTargetBitrate = %v, want 600000", got)
	}
	f := g.Next(epoch)
	if f.TargetBitrate != 600_000 || !f.KeyFrame {
		t.Errorf("frame target=%v key=%t, want 600000 key frame", f.TargetBitrate, f.KeyFrame)
	}
	checkEvents(t, rec.events, []event{
		{epoch, "range [200000, 600000]"},
		{epoch, "rate 1000000->600000"},
		{epoch, "state transient"},
		{epoch, "frame 0 key=true"},
	})
}

func TestSetRateRangeKeepsTargetInside(t *testing.T) {
	rec := &recorder{}
	g := newDeterministicGenerator(t, 1_000_000, 2, 5_000, WithObserver(rec))

	g.SetRateRange(epoch, 500_000, 2_000_000)
	g.SetTargetBitrate(at(time.Second), 3_000_000)
	if got := g.TargetBitrate(at(time.Second)); got != 2_000_000 {
		t.Errorf("TargetBitrate = %v, want 2000000", got)
	}
	checkEvents(t, rec.events, []event{
		{epoch, "range [500000, 2000000]"},
		{at(time.Second), "rate 1000000->2000000"},
		{at(time.Second), "state transient"},
	})
}

func TestSetRateRangeReclampsPending(t *testing.T) {
	tau := 200 * time.Millisecond
	g := newDeterministicGenerator(t, 1_000_000, 2, 5_000, WithReactionLatency(tau))

	g.SetTargetBitrate(epoch, 1_050_000)
	g.SetTargetBitrate(at(10*time.Millisecond), 4_000_000)
	g.SetRateRange(at(20*time.Millisecond), 500_000, 3_000_000)
	if got := g.RequestedTargetBitrate(); got != 3_000_000 {
		t.Errorf("RequestedTargetBitrate = %v, want 3000000", got)
	}
	if got := g.TargetBitrate(at(20 * time.Millisecond)); got != 1_050_000 {
		t.Errorf("TargetBitrate before tau = %v, want 1050000", got)
	}
	if got := g.TargetBitrate(at(tau)); got != 3_000_000 {
		t.Errorf("TargetBitrate after tau = %v, want 3000000", got)
	}
}

func TestSetRateRangeAppliesDuePendingFirst(t *testing.T) {
	rec := &recorder{}
	tau := 200 * time.Millisecond
	g := newDeterministicGenerator(t, 1_000_000, 2, 5_000, WithObserver(rec), WithReactionLatency(tau))

	g.SetTargetBitrate(epoch, 1_050_000)
	g.SetTargetBitrate(at(10*time.Millisecond), 2_000_000)
	g.SetRateRange(at(300*time.Millisecond), 500_000, 1_500_000)
	checkEvents(t, rec.events, []event{
		{epoch, "rate 1000000->1050000"},
		{at(tau), "rate 1050000->2000000"},
		{at(tau), "state transient"},
		{at(300 * time.Millisecond), "range [500000, 1500000]"},
		{at(300 * time.Millisecond), "rate 2000000->1500000"},
	})
}

func TestSetRateRangeIgnoresInvalidAndUnchanged(t *testing.T) {
	gens := map[string]Generator{
		"statistical": newTestGenerator(t, WithRateRange(200_000, 2_000_000)),
		"perfect":     newTestPerfectGenerator(t, WithRateRange(200_000, 2_000_000)),
	}
	for name, g := range gens {
		t.Run(name, func(t *testing.T) {
			rec := &recorder{}
			switch g := g.(type) {
			case *StatisticalGenerator:
				g.obs = rec
			case *PerfectGenerator:
				g.obs = rec
			}
			g.SetRateRange(epoch, 0, 1_000_000)
			g.SetRateRange(epoch, -1, 1_000_000)
			g.SetRateRange(epoch, 2_000_000, 1_000_000)
			g.SetRateRange(epoch, 200_000, 2_000_000)
			if lo, hi := g.RateRange(); lo != 200_000 || hi != 2_000_000 {
				t.Errorf("RateRange = [%v, %v], want [200000, 2000000]", lo, hi)
			}
			checkEvents(t, rec.events, nil)
		})
	}
}

func TestPerfectGeneratorSetRateRange(t *testing.T) {
	rec := &recorder{}
	g := newTestPerfectGenerator(t, WithObserver(rec))

	g.SetRateRange(epoch, 2_000_000, 3_000_000)
	if got := g.TargetBitrate(epoch); got != 2_000_000 {
		t.Errorf("TargetBitrate = %v, want 2000000", got)
	}
	if f := g.Next(epoch); f.Size != 2_000_000/8/30 {
		t.Errorf("Size = %v, want %v", f.Size, 2_000_000/8/30)
	}
	checkEvents(t, rec.events, []event{
		{epoch, "range [2000000, 3000000]"},
		{epoch, "rate 1000000->2000000"},
		{epoch, "frame 0 key=false"},
	})
}

func TestDriverSetRateRange(t *testing.T) {
	d := newTestDriver(t, nopWriter{}, WithInitialTargetBitrate(1_000_000))
	d.SetRateRange(200_000, 500_000)
	if lo, hi := d.RateRange(); lo != 200_000 || hi != 500_000 {
		t.Errorf("RateRange = [%v, %v], want [200000, 500000]", lo, hi)
	}
	if got := d.TargetBitrate(); got != 500_000 {
		t.Errorf("TargetBitrate = %v, want 500000", got)
	}
}
