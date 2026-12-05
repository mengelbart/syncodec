package syncodec

import (
	"strings"
	"testing"
	"time"
)

func TestStatisticalCodecFrameMetadata(t *testing.T) {
	const burstCount = 4
	g := newDeterministicGenerator(t, 1_000_000, burstCount, 13_500)

	for i := uint64(0); i < 3; i++ {
		now := at(time.Duration(i) * g.FrameInterval())
		f := g.Next(now)
		if !f.Timestamp.Equal(now) {
			t.Errorf("frame %d: Timestamp = %v, want %v", i, f.Timestamp, now)
		}
		if f.Duration != g.FrameInterval() {
			t.Errorf("frame %d: Duration = %v, want %v", i, f.Duration, g.FrameInterval())
		}
		if f.Seq != i {
			t.Errorf("frame %d: Seq = %d", i, f.Seq)
		}
		if f.KeyFrame {
			t.Errorf("frame %d: unexpected key frame", i)
		}
		if f.TargetBitrate != 1_000_000 {
			t.Errorf("frame %d: TargetBitrate = %d, want 1000000", i, f.TargetBitrate)
		}
	}

	g.SetTargetBitrate(at(100*time.Millisecond), 2_000_000)
	for i := 0; i < burstCount+2; i++ {
		f := g.Next(at(100 * time.Millisecond))
		if want := uint64(3 + i); f.Seq != want {
			t.Errorf("frame %d: Seq = %d, want %d", i, f.Seq, want)
		}
		if want := i == 0; f.KeyFrame != want {
			t.Errorf("frame %d: KeyFrame = %t, want %t", i, f.KeyFrame, want)
		}
		if f.KeyFrame && f.Size != 13_500 {
			t.Errorf("key frame Size = %d, want 13500", f.Size)
		}
		if f.TargetBitrate != 2_000_000 {
			t.Errorf("frame %d: TargetBitrate = %d, want 2000000", i, f.TargetBitrate)
		}
	}
}

type chanWriter chan Frame

func (w chanWriter) WriteFrame(f Frame) {
	select {
	case w <- f:
	default:
	}
}

func collectFrames(t *testing.T, c Codec, w chanWriter, n int) []Frame {
	t.Helper()
	start := time.Now()
	go c.Start()
	defer c.Close()
	frames := make([]Frame, 0, n)
	for len(frames) < n {
		select {
		case f := <-w:
			frames = append(frames, f)
		case <-time.After(time.Second):
			t.Fatalf("received %d of %d frames", len(frames), n)
		}
	}
	if frames[0].Timestamp.Before(start) {
		t.Errorf("first Timestamp %v before Start at %v", frames[0].Timestamp, start)
	}
	return frames
}

func checkTimeline(t *testing.T, frames []Frame, rate int) {
	t.Helper()
	for i, f := range frames {
		if f.Seq != uint64(i) {
			t.Errorf("frame %d: Seq = %d", i, f.Seq)
		}
		if f.TargetBitrate != rate {
			t.Errorf("frame %d: TargetBitrate = %d, want %d", i, f.TargetBitrate, rate)
		}
		if f.Size <= 0 {
			t.Errorf("frame %d: Size = %d", i, f.Size)
		}
		if i > 0 {
			prev := frames[i-1]
			if want := prev.Timestamp.Add(prev.Duration); !f.Timestamp.Equal(want) {
				t.Errorf("frame %d: Timestamp = %v, want %v", i, f.Timestamp, want)
			}
		}
	}
}

func TestStatisticalCodecFrameTimeline(t *testing.T) {
	w := make(chanWriter, 64)
	c, err := NewStatisticalCodec(w, WithFramesPerSecond(200), WithInitialTargetBitrate(1_000_000))
	if err != nil {
		t.Fatal(err)
	}
	checkTimeline(t, collectFrames(t, c, w, 20), 1_000_000)
}

func TestPerfectCodecFrameTimeline(t *testing.T) {
	w := make(chanWriter, 64)
	c := newTestPerfectCodec(t, w, WithPerfectFramesPerSecond(200))
	frames := collectFrames(t, c, w, 20)
	checkTimeline(t, frames, 1_000_000)
	for i, f := range frames {
		if f.Size != 1_000_000/(8*200) {
			t.Errorf("frame %d: Size = %d, want %d", i, f.Size, 1_000_000/(8*200))
		}
		if f.KeyFrame {
			t.Errorf("frame %d: unexpected key frame", i)
		}
	}
}

func TestFrameStringSingleLine(t *testing.T) {
	f := Frame{Seq: 7, Timestamp: time.Unix(0, 0), Size: 1200, KeyFrame: true, TargetBitrate: 1_000_000, Duration: 33 * time.Millisecond}
	s := f.String()
	if strings.Contains(s, "\n") {
		t.Fatalf("String() contains newline: %q", s)
	}
	for _, want := range []string{"seq=7", "size=1200", "key=true", "target=1000000bps", "duration=33ms"} {
		if !strings.Contains(s, want) {
			t.Errorf("String() = %q, missing %q", s, want)
		}
	}
}
