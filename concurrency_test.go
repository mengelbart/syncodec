package syncodec

import (
	"sync"
	"testing"
	"time"
)

type sizeWriter struct{}

func (sizeWriter) WriteFrame(f Frame) { _ = f.Size }

func testConcurrentBitrateUpdates(t *testing.T, d *Driver) {
	t.Helper()
	stop := runDriver(t, d)

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			deadline := time.Now().Add(100 * time.Millisecond)
			for r := 0; time.Now().Before(deadline); r++ {
				d.SetTargetBitrate(500_000 + (i*1000+r%1000)*1000)
				_ = d.TargetBitrate()
				_ = d.RequestedTargetBitrate()
				_, _ = d.RateRange()
				if r%50 == 0 {
					d.RequestKeyFrame()
					d.SetFrameRate(30)
				}
				time.Sleep(100 * time.Microsecond)
			}
		}(i)
	}
	wg.Wait()
	stop()
}

func TestStatisticalDriverConcurrentUpdates(t *testing.T) {
	testConcurrentBitrateUpdates(t, newTestDriver(t, sizeWriter{}, WithFramesPerSecond(200), WithReactionLatency(time.Millisecond)))
}

func TestPerfectDriverConcurrentUpdates(t *testing.T) {
	testConcurrentBitrateUpdates(t, newTestPerfectDriver(t, sizeWriter{}, WithPerfectFramesPerSecond(200)))
}
