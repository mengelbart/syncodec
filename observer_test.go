package syncodec

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

type event struct {
	at   time.Duration
	desc string
}

type recorder struct {
	events []event
}

func (r *recorder) OnFrame(f Frame) {
	r.events = append(r.events, event{f.Timestamp, fmt.Sprintf("frame %d key=%t", f.Seq, f.KeyFrame)})
}

func (r *recorder) OnRateApplied(at time.Duration, from, to int) {
	r.events = append(r.events, event{at, fmt.Sprintf("rate %d->%d", from, to)})
}

func (r *recorder) OnStateChange(at time.Duration, s State) {
	r.events = append(r.events, event{at, "state " + s.String()})
}

func (r *recorder) OnRateRangeChanged(at time.Duration, min, max int) {
	r.events = append(r.events, event{at, fmt.Sprintf("range [%d, %d]", min, max)})
}

func checkEvents(t *testing.T, got, want []event) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("events:\ngot  %v\nwant %v", got, want)
	}
}

func TestObserverRateStepWithTransient(t *testing.T) {
	rec := &recorder{}
	g := newDeterministicGenerator(t, 500_000, 3, 5_000, WithObserver(rec))
	t0 := g.FrameInterval()

	g.SetTargetBitrate(epoch, 1_000_000)
	for i := range 4 {
		g.Next(at(time.Duration(i) * t0))
	}
	checkEvents(t, rec.events, []event{
		{epoch, "rate 500000->1000000"},
		{epoch, "state transient"},
		{epoch, "frame 0 key=true"},
		{at(t0), "frame 1 key=false"},
		{at(2 * t0), "frame 2 key=false"},
		{at(2 * t0), "state steady"},
		{at(3 * t0), "frame 3 key=false"},
	})
}

func TestObserverSmallRateChange(t *testing.T) {
	rec := &recorder{}
	g := newDeterministicGenerator(t, 1_000_000, 3, 5_000, WithObserver(rec))

	g.SetTargetBitrate(epoch, 1_050_000)
	g.SetTargetBitrate(at(time.Second), 1_050_000)
	g.Next(at(time.Second))
	checkEvents(t, rec.events, []event{
		{epoch, "rate 1000000->1050000"},
		{at(time.Second), "frame 0 key=false"},
	})
}

func TestObserverDampedRateAppliedAtDueTime(t *testing.T) {
	rec := &recorder{}
	tau := 200 * time.Millisecond
	g := newDeterministicGenerator(t, 1_000_000, 1, 5_000, WithObserver(rec), WithReactionLatency(tau))

	g.SetTargetBitrate(epoch, 1_050_000)
	g.SetTargetBitrate(at(10*time.Millisecond), 1_100_000)
	g.Next(at(300 * time.Millisecond))
	checkEvents(t, rec.events, []event{
		{epoch, "rate 1000000->1050000"},
		{at(tau), "rate 1050000->1100000"},
		{at(300 * time.Millisecond), "frame 0 key=false"},
	})
}

func TestObserverKeyFrameRequest(t *testing.T) {
	rec := &recorder{}
	g := newDeterministicGenerator(t, 1_000_000, 2, 5_000, WithObserver(rec))
	t0 := g.FrameInterval()

	g.RequestKeyFrame(epoch)
	g.Next(at(t0))
	g.Next(at(2 * t0))
	checkEvents(t, rec.events, []event{
		{at(t0), "state transient"},
		{at(t0), "frame 0 key=true"},
		{at(2 * t0), "frame 1 key=false"},
		{at(2 * t0), "state steady"},
	})
}

func TestObserverBurstRestartDuringTransient(t *testing.T) {
	rec := &recorder{}
	g := newDeterministicGenerator(t, 1_000_000, 2, 5_000, WithObserver(rec))
	t0 := g.FrameInterval()

	g.RequestKeyFrame(epoch)
	g.Next(epoch)
	g.RequestKeyFrame(epoch)
	g.Next(at(t0))
	g.Next(at(2 * t0))
	checkEvents(t, rec.events, []event{
		{epoch, "state transient"},
		{epoch, "frame 0 key=true"},
		{at(t0), "frame 1 key=true"},
		{at(2 * t0), "frame 2 key=false"},
		{at(2 * t0), "state steady"},
	})
}

func TestObserverSingleFrameBurst(t *testing.T) {
	rec := &recorder{}
	g := newDeterministicGenerator(t, 1_000_000, 1, 5_000, WithObserver(rec))

	g.RequestKeyFrame(epoch)
	g.Next(epoch)
	checkEvents(t, rec.events, []event{
		{epoch, "state transient"},
		{epoch, "frame 0 key=true"},
		{epoch, "state steady"},
	})
}

func TestObserverEventTimesNonDecreasing(t *testing.T) {
	rec := &recorder{}
	g := newTestGenerator(t, WithObserver(rec))
	rnd := rand.New(rand.NewPCG(1, 2))
	rMin, rMax := g.RateRange()

	now := epoch
	for range 2_000 {
		switch rnd.IntN(10) {
		case 0:
			g.SetTargetBitrate(now, rMin+rnd.IntN(rMax-rMin))
		case 1:
			g.RequestKeyFrame(now)
		}
		f := g.Next(now)
		now += f.Duration
	}
	var transient bool
	for i, e := range rec.events {
		if i > 0 && e.at < rec.events[i-1].at {
			t.Fatalf("event %d %v before previous event %v", i, e, rec.events[i-1])
		}
		switch e.desc {
		case "state transient", "state steady":
			if (e.desc == "state transient") == transient {
				t.Fatalf("event %d %v repeats the current state", i, e)
			}
			transient = !transient
		}
	}
}

func TestObserverPerfectGenerator(t *testing.T) {
	rec := &recorder{}
	g, err := NewPerfectGenerator(WithObserver(rec))
	if err != nil {
		t.Fatal(err)
	}
	t0 := g.FrameInterval()

	g.SetTargetBitrate(epoch, 500_000)
	g.SetTargetBitrate(epoch, 500_000)
	g.RequestKeyFrame(epoch)
	g.Next(epoch)
	g.Next(at(t0))
	checkEvents(t, rec.events, []event{
		{epoch, "rate 1000000->500000"},
		{epoch, "frame 0 key=false"},
		{at(t0), "frame 1 key=false"},
	})
}

func TestStateString(t *testing.T) {
	for s, want := range map[State]string{StateSteady: "steady", StateTransient: "transient", 7: "State(7)"} {
		if got := s.String(); got != want {
			t.Errorf("State(%d).String() = %q, want %q", int(s), got, want)
		}
	}
}
