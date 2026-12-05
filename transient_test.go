package syncodec

import (
	"math"
	"testing"
)

type zeroNoise struct{}

func (zeroNoise) noise() float64 { return 0 }

func newDeterministicCodec(t *testing.T, rate, burstCount, burstSize int) *StatisticalCodec {
	t.Helper()
	c, err := NewStatisticalEncoder(nil, WithInitialTargetBitrate(rate))
	if err != nil {
		t.Fatal(err)
	}
	c.burstFrameCount = burstCount
	c.burstFrameSize = burstSize
	c.frameSizeNoiser = zeroNoise{}
	c.frameDurationNoiser = zeroNoise{}
	return c
}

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
			c := newDeterministicCodec(t, tc.rate, tc.burstCount, tc.burstSize)
			c.remainingBurstFrames = c.burstFrameCount

			b0 := float64(tc.rate) / 8.0 / float64(c.fps)
			if float64(tc.burstSize) > float64(tc.burstCount)*b0 {
				t.Fatalf("test case requires K_B <= K_d*B0")
			}
			wantRest := int(math.Round((float64(tc.burstCount)*b0 - float64(tc.burstSize)) / float64(tc.burstCount-1)))

			total := 0
			for i := 0; i < tc.burstCount; i++ {
				f := c.nextFrame()
				total += len(f.Content)
				if i == 0 && len(f.Content) != tc.burstSize {
					t.Errorf("frame 0: got %d bytes, want K_B=%d", len(f.Content), tc.burstSize)
				}
				if i > 0 && len(f.Content) != wantRest {
					t.Errorf("frame %d: got %d bytes, want %d", i, len(f.Content), wantRest)
				}
			}
			if c.remainingBurstFrames != 0 {
				t.Errorf("remainingBurstFrames = %d after burst, want 0", c.remainingBurstFrames)
			}
			mean := float64(total) / float64(tc.burstCount)
			if math.Abs(mean-b0) > 1 {
				t.Errorf("mean transient frame size %.2f, want B0=%.2f", mean, b0)
			}

			steady := tc.rate / (8 * c.fps)
			for i := 0; i < 5; i++ {
				f := c.nextFrame()
				if len(f.Content) != steady {
					t.Errorf("steady frame %d: got %d bytes, want %d", i, len(f.Content), steady)
				}
			}
		})
	}
}

func TestTransientSingleFrameBurst(t *testing.T) {
	c := newDeterministicCodec(t, 1_000_000, 1, 13_500)
	c.remainingBurstFrames = c.burstFrameCount

	if f := c.nextFrame(); len(f.Content) != 13_500 {
		t.Fatalf("got %d bytes, want K_B=13500", len(f.Content))
	}
	if c.remainingBurstFrames != 0 {
		t.Fatalf("remainingBurstFrames = %d, want 0", c.remainingBurstFrames)
	}
	steady := 1_000_000 / (8 * c.fps)
	if f := c.nextFrame(); len(f.Content) != steady {
		t.Fatalf("got %d bytes, want steady %d", len(f.Content), steady)
	}
}

func TestTransientFrameSizeFloor(t *testing.T) {
	// K_B exceeds K_d*B0, so reduced frames fall back to the 1 byte floor.
	c := newDeterministicCodec(t, 150_000, 8, 13_500)
	c.remainingBurstFrames = c.burstFrameCount

	c.nextFrame()
	for i := 1; i < 8; i++ {
		if f := c.nextFrame(); len(f.Content) != 1 {
			t.Errorf("frame %d: got %d bytes, want 1", i, len(f.Content))
		}
	}
}
