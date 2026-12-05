package syncodec

import (
	"math"
	"testing"
	"time"
)

func TestTransientFrameSequence(t *testing.T) {
	cases := []struct {
		name       string
		rate       int
		burstCount int
		burstSize  int
	}{
		{"defaults", 1_000_000, 8, 13_500},
		{"short burst", 2_000_000, 3, 10_000},
		{"two frames", 1_000_000, 2, 5_000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newDeterministicGenerator(t, tc.rate/2, tc.burstCount, tc.burstSize)
			t0 := g.FrameInterval()

			b0 := float64(tc.rate) / 8.0 / float64(g.cfg.FPS)
			if float64(tc.burstSize) > float64(tc.burstCount)*b0 {
				t.Fatalf("test case requires K_B <= K_d*B0")
			}
			wantRest := int(math.Round((float64(tc.burstCount)*b0 - float64(tc.burstSize)) / float64(tc.burstCount-1)))

			g.SetTargetBitrate(epoch, tc.rate)
			total := 0
			for i := 0; i < tc.burstCount; i++ {
				f := g.Next(at(time.Duration(i) * t0))
				total += f.Size
				if f.KeyFrame != (i == 0) {
					t.Errorf("frame %d: KeyFrame = %t", i, f.KeyFrame)
				}
				if i == 0 && f.Size != tc.burstSize {
					t.Errorf("frame 0: got %d bytes, want K_B=%d", f.Size, tc.burstSize)
				}
				if i > 0 && f.Size != wantRest {
					t.Errorf("frame %d: got %d bytes, want %d", i, f.Size, wantRest)
				}
			}
			if g.remainingBurstFrames != 0 {
				t.Errorf("remainingBurstFrames = %d after burst, want 0", g.remainingBurstFrames)
			}
			burstRate := float64(total) * 8 / (float64(tc.burstCount) * t0.Seconds())
			if math.Abs(burstRate-float64(tc.rate))/float64(tc.rate) > 0.001 {
				t.Errorf("mean rate over burst %.0f bps, want R_v=%d", burstRate, tc.rate)
			}

			steady := int(math.Round(b0))
			for i := 0; i < 5; i++ {
				f := g.Next(at(time.Duration(tc.burstCount+i) * t0))
				if f.Size != steady || f.KeyFrame {
					t.Errorf("steady frame %d: got %d bytes key=%t, want %d", i, f.Size, f.KeyFrame, steady)
				}
			}
		})
	}
}

func TestTransientSingleFrameBurst(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 1, 13_500)
	g.RequestKeyFrame(epoch)

	if f := g.Next(epoch); f.Size != 13_500 || !f.KeyFrame {
		t.Fatalf("got %d bytes key=%t, want K_B=13500 key frame", f.Size, f.KeyFrame)
	}
	if g.remainingBurstFrames != 0 {
		t.Fatalf("remainingBurstFrames = %d, want 0", g.remainingBurstFrames)
	}
	steady := int(math.Round(1_000_000 / 8.0 / float64(g.cfg.FPS)))
	if f := g.Next(at(g.FrameInterval())); f.Size != steady {
		t.Fatalf("got %d bytes, want steady %d", f.Size, steady)
	}
}

func TestTransientFrameSizeFloor(t *testing.T) {
	// K_B exceeds K_d*B0, so reduced frames fall back to fs_min.
	g := newDeterministicGenerator(t, 150_000, 8, 13_500)
	g.RequestKeyFrame(epoch)

	g.Next(epoch)
	for i := 1; i < 8; i++ {
		if f := g.Next(epoch); f.Size != defaultFrameSizeMin {
			t.Errorf("frame %d: got %d bytes, want %d", i, f.Size, defaultFrameSizeMin)
		}
	}
}

func TestTransientNoSizeNoise(t *testing.T) {
	g := newTestGenerator(t, WithInitialTargetBitrate(1_000_000), WithScaleB(1))
	g.RequestKeyFrame(epoch)
	b0 := 1_000_000 / 8.0 / float64(g.cfg.FPS)
	want := int(math.Round((8*b0 - defaultBurstFrameSize) / 7))
	if f := g.Next(epoch); f.Size != defaultBurstFrameSize {
		t.Errorf("frame 0: got %d bytes, want K_B=%d", f.Size, defaultBurstFrameSize)
	}
	for i := 1; i < 8; i++ {
		if f := g.Next(epoch); f.Size != want {
			t.Errorf("frame %d: got %d bytes, want %d", i, f.Size, want)
		}
	}
}
