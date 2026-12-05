package syncodec

import (
	"testing"
	"time"
)

func TestFrameInterval(t *testing.T) {
	for _, fps := range []int{30, 60} {
		c, err := NewStatisticalEncoder(nil, WithFramesPerSecond(fps))
		if err != nil {
			t.Fatal(err)
		}
		want := time.Second / time.Duration(fps)
		if got := c.frameInterval(); got != want {
			t.Errorf("fps=%d: frameInterval() = %v, want %v", fps, got, want)
		}

		c.frameDurationNoiser = zeroNoise{}
		if got := c.nextFrame().Duration; got != want {
			t.Errorf("fps=%d: nextFrame().Duration = %v, want %v", fps, got, want)
		}
	}
}
