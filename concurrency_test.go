package syncodec

import (
	"sync"
	"testing"
	"time"
)

type sizeWriter struct{}

func (sizeWriter) WriteFrame(f Frame) { _ = f.Size }

func testConcurrentBitrateUpdates(t *testing.T, c Codec) {
	t.Helper()
	stopped := make(chan struct{})
	go func() {
		c.Start()
		close(stopped)
	}()

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			deadline := time.Now().Add(100 * time.Millisecond)
			for r := 0; time.Now().Before(deadline); r++ {
				c.SetTargetBitrate(500_000 + (i*1000+r%1000)*1000)
				_ = c.GetTargetBitrate()
				_ = c.GetRequestedTargetBitrate()
				if r%50 == 0 {
					c.RequestKeyFrame()
				}
				time.Sleep(100 * time.Microsecond)
			}
		}(i)
	}
	wg.Wait()

	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Start did not return after Close")
	}
}

func TestStatisticalCodecConcurrentSetTargetBitrate(t *testing.T) {
	c, err := NewStatisticalCodec(sizeWriter{}, WithFramesPerSecond(200), WithReactionLatency(time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	testConcurrentBitrateUpdates(t, c)
}

func TestPerfectCodecConcurrentSetTargetBitrate(t *testing.T) {
	c := newTestPerfectCodec(t, sizeWriter{}, WithPerfectFramesPerSecond(200))
	testConcurrentBitrateUpdates(t, c)
}
