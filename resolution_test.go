package syncodec

import (
	"slices"
	"testing"
	"time"
)

func TestNewLadderInvalid(t *testing.T) {
	cases := []struct {
		name  string
		rungs []Rung
	}{
		{"empty", nil},
		{"zero width", []Rung{{0, Resolution{0, 180}}}},
		{"negative height", []Rung{{0, Resolution{320, -1}}}},
		{"duplicate min bitrate", []Rung{{0, Resolution180p}, {0, Resolution360p}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewLadder(tc.rungs...); err == nil {
				t.Error("expected error")
			}
		})
	}
}

func TestLadderResolution(t *testing.T) {
	rungs := []Rung{{1_000_000, Resolution720p}, {500_000, Resolution360p}}
	l, err := NewLadder(rungs...)
	if err != nil {
		t.Fatal(err)
	}
	rungs[0].Resolution = Resolution1080p
	if got := l.Rungs(); !slices.Equal(got, []Rung{{500_000, Resolution360p}, {1_000_000, Resolution720p}}) {
		t.Errorf("Rungs = %v, want sorted copy of the input", got)
	}
	for bps, want := range map[int]Resolution{
		0:          Resolution360p,
		499_999:    Resolution360p,
		500_000:    Resolution360p,
		999_999:    Resolution360p,
		1_000_000:  Resolution720p,
		10_000_000: Resolution720p,
	} {
		if got := l.Resolution(bps); got != want {
			t.Errorf("Resolution(%d) = %v, want %v", bps, got, want)
		}
	}
}

func TestDefaultLadder(t *testing.T) {
	l := DefaultLadder()
	for bps, want := range map[int]Resolution{
		150_000:   Resolution180p,
		300_000:   Resolution360p,
		800_000:   Resolution540p,
		1_000_000: Resolution720p,
		3_000_000: Resolution1080p,
	} {
		if got := l.Resolution(bps); got != want {
			t.Errorf("Resolution(%d) = %v, want %v", bps, got, want)
		}
	}
}

func TestResolutionString(t *testing.T) {
	if got := Resolution720p.String(); got != "1280x720" {
		t.Errorf("String() = %q, want 1280x720", got)
	}
	if got := Resolution720p.Pixels(); got != 1280*720 {
		t.Errorf("Pixels() = %d, want %d", got, 1280*720)
	}
}

func TestFixedResolutionByDefault(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 2, 5_000)
	g.SetTargetBitrate(epoch, 200_000)
	g.SetTargetBitrate(at(time.Second), 3_000_000)
	for i := range 4 {
		if f := g.Next(at(time.Second + time.Duration(i)*time.Millisecond)); f.Resolution != Resolution720p {
			t.Errorf("frame %d: Resolution = %v, want 720p", i, f.Resolution)
		}
	}
	p := newTestPerfectGenerator(t, WithResolution(Resolution360p))
	if f := p.Next(epoch); f.Resolution != Resolution360p {
		t.Errorf("perfect: Resolution = %v, want 360p", f.Resolution)
	}
}

func TestResolutionChangeStartsTransient(t *testing.T) {
	rec := &recorder{}
	g := newDeterministicGenerator(t, 990_000, 2, 5_000, WithObserver(rec), WithResolutionLadder(DefaultLadder()))
	t0 := g.FrameInterval()

	if f := g.Next(epoch); f.Resolution != Resolution540p || f.KeyFrame {
		t.Errorf("frame 0: Resolution = %v key=%t, want 540p and no key frame", f.Resolution, f.KeyFrame)
	}
	g.SetTargetBitrate(at(t0), 1_000_000)
	f := g.Next(at(t0))
	if f.Resolution != Resolution720p || !f.KeyFrame || f.Size != 5_000 {
		t.Errorf("frame 1: Resolution = %v key=%t size=%d, want 720p key frame of 5000 bytes", f.Resolution, f.KeyFrame, f.Size)
	}
	checkEvents(t, rec.events[1:4], []event{
		{at(t0), "rate 990000->1000000"},
		{at(t0), "state transient"},
		{at(t0), "frame 1 key=true"},
	})
}

func TestRateChangeWithinRungKeepsResolution(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 2, 5_000, WithResolutionLadder(DefaultLadder()))
	g.SetTargetBitrate(epoch, 1_050_000)
	if f := g.Next(epoch); f.Resolution != Resolution720p || f.KeyFrame {
		t.Errorf("Resolution = %v key=%t, want 720p and no key frame", f.Resolution, f.KeyFrame)
	}
	g.SetTargetBitrate(at(time.Second), 2_000_000)
	if f := g.Next(at(time.Second)); f.Resolution != Resolution720p || !f.KeyFrame {
		t.Errorf("Resolution = %v key=%t, want 720p key frame", f.Resolution, f.KeyFrame)
	}
}

func TestSetRateRangeSwitchesResolution(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 2, 5_000, WithResolutionLadder(DefaultLadder()), WithBurstThreshold(10))
	g.SetRateRange(epoch, 150_000, 300_000)
	if f := g.Next(epoch); f.Resolution != Resolution360p || !f.KeyFrame {
		t.Errorf("Resolution = %v key=%t, want 360p key frame", f.Resolution, f.KeyFrame)
	}
}

func TestScaleBurstFrameSize(t *testing.T) {
	cases := []struct {
		name  string
		scale bool
		want  int
	}{
		{"fixed", false, 13_500},
		{"scaled", true, 13_500 / 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newDeterministicGenerator(t, 1_000_000, 8, 13_500,
				WithResolutionLadder(DefaultLadder()), WithScaleBurstFrameSize(tc.scale))
			g.SetTargetBitrate(epoch, 400_000)
			f := g.Next(epoch)
			if f.Resolution != Resolution360p || !f.KeyFrame || f.Size != tc.want {
				t.Errorf("Resolution = %v key=%t size=%d, want 360p key frame of %d bytes", f.Resolution, f.KeyFrame, f.Size, tc.want)
			}
		})
	}
}

func TestPerfectGeneratorResolutionLadder(t *testing.T) {
	g := newTestPerfectGenerator(t, WithResolutionLadder(DefaultLadder()))
	if f := g.Next(epoch); f.Resolution != Resolution720p {
		t.Errorf("Resolution = %v, want 720p", f.Resolution)
	}
	g.SetTargetBitrate(epoch, 200_000)
	if f := g.Next(epoch); f.Resolution != Resolution180p || f.KeyFrame {
		t.Errorf("Resolution = %v key=%t, want 180p and no key frame", f.Resolution, f.KeyFrame)
	}
}
