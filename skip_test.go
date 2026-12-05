package syncodec

import (
	"strings"
	"testing"
	"time"
)

func TestStatisticalSkipFrames(t *testing.T) {
	g := newDeterministicGenerator(t, 1_200_000, 8, 13_500)
	g.SkipFrames(epoch, 2)
	g.SkipFrames(epoch, 1)
	g.SkipFrames(epoch, 0)
	g.SkipFrames(epoch, -5)
	now := epoch
	for i := uint64(0); i < 3; i++ {
		f := g.Next(now)
		if !f.Skipped || f.Size != 0 || f.KeyFrame || f.Seq != i || f.Timestamp != now || f.Duration != g.FrameInterval() {
			t.Fatalf("frame %d: got %v, want skipped frame", i, f)
		}
		now += f.Duration
	}
	f := g.Next(now)
	if f.Skipped || f.Seq != 3 || f.Size != 1_200_000/8/30 {
		t.Errorf("got %v, want steady frame 3", f)
	}
}

func TestStatisticalSkipFramesDefersKeyFrame(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 8, 13_500)
	g.RequestKeyFrame(epoch)
	g.SkipFrames(epoch, 1)
	if f := g.Next(epoch); !f.Skipped || f.KeyFrame {
		t.Fatalf("got %v, want skipped frame", f)
	}
	if f := g.Next(epoch); !f.KeyFrame || f.Size != 13_500 {
		t.Errorf("got %v, want K_B key frame", f)
	}
}

func TestStatisticalSkipFramesDefersBurst(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 4, 13_500)
	g.SkipFrames(epoch, 2)
	g.SetTargetBitrate(epoch, 2_000_000)
	for i := 0; i < 2; i++ {
		if f := g.Next(epoch); !f.Skipped || f.TargetBitrate != 2_000_000 {
			t.Fatalf("frame %d: got %v, want skipped frame at 2000000 bps", i, f)
		}
	}
	if g.remainingBurstFrames != 4 {
		t.Errorf("remainingBurstFrames = %d, want 4", g.remainingBurstFrames)
	}
	if f := g.Next(epoch); !f.KeyFrame || f.Size != 13_500 {
		t.Errorf("got %v, want K_B key frame", f)
	}
}

func TestPerfectSkipFramesDropsBudget(t *testing.T) {
	g := newTestPerfectGenerator(t, WithFramesPerSecond(30), WithInitialTargetBitrate(1_000_000))
	total := 0
	now := epoch
	for i := 0; i < 30; i++ {
		if i == 10 {
			g.SkipFrames(now, 3)
		}
		f := g.Next(now)
		if f.Seq != uint64(i) || f.Timestamp != now || f.Duration != g.FrameInterval() {
			t.Fatalf("frame %d: unexpected %v", i, f)
		}
		if skipped := i >= 10 && i < 13; f.Skipped != skipped || (skipped && f.Size != 0) {
			t.Fatalf("frame %d: got %v, want skipped=%t", i, f, skipped)
		}
		total += f.Size
		now += f.Duration
	}
	if want := 27 * 1_000_000 / 8 / 30; total != want {
		t.Errorf("total = %d bytes, want %d", total, want)
	}
}

type skipObserver struct {
	NopObserver
	skipped int
}

func (o *skipObserver) OnFrame(f Frame) {
	if f.Skipped {
		o.skipped++
	}
}

func TestSkipFramesObserved(t *testing.T) {
	o := &skipObserver{}
	g := newTestGenerator(t, WithObserver(o))
	g.SkipFrames(epoch, 2)
	for i := 0; i < 5; i++ {
		g.Next(epoch)
	}
	if o.skipped != 2 {
		t.Errorf("observed %d skipped frames, want 2", o.skipped)
	}
}

func TestDriverSkipFrames(t *testing.T) {
	cases := map[string]func(w FrameWriter) *Driver{
		"statistical": func(w FrameWriter) *Driver {
			return newTestDriver(t, w, WithFramesPerSecond(200))
		},
		"perfect": func(w FrameWriter) *Driver {
			return newTestPerfectDriver(t, w, WithFramesPerSecond(200))
		},
	}
	for name, newDriver := range cases {
		t.Run(name, func(t *testing.T) {
			w := make(chanWriter, 1024)
			d := newDriver(w)
			stop := runDriver(t, d)
			defer stop()
			timeout := time.After(time.Second)
			var prev Frame
			select {
			case prev = <-w:
			case <-timeout:
				t.Fatal("no frame")
			}
			d.SkipFrames(5)
			for {
				select {
				case f := <-w:
					if f.Skipped || f.Size == 0 {
						t.Fatalf("driver wrote skipped frame %v", f)
					}
					if f.Seq == prev.Seq+6 {
						return
					}
					prev = f
				case <-timeout:
					t.Fatal("no gap of 5 skipped frames")
				}
			}
		})
	}
}

func TestFrameStringSkipped(t *testing.T) {
	if s := (Frame{Skipped: true}).String(); !strings.Contains(s, "skipped") {
		t.Errorf("String() = %q, missing skipped", s)
	}
	if s := (Frame{Size: 1}).String(); strings.Contains(s, "skipped") {
		t.Errorf("String() = %q, unexpected skipped", s)
	}
}
