package syncodec

import (
	"context"
	"sync"
	"time"
)

// Driver runs a Generator against the wall clock and writes its frames to a
// FrameWriter. The generator's timeline starts when the Driver is created.
// Methods of Driver are safe for concurrent use. The Generator must not be
// used directly once it is passed to a Driver.
type Driver struct {
	mu     sync.Mutex
	gen    Generator
	writer FrameWriter
	origin time.Time

	startOnce sync.Once
}

// NewDriver returns a Driver that runs g and writes its frames to w.
func NewDriver(g Generator, w FrameWriter) *Driver {
	return &Driver{
		gen:    g,
		writer: w,
		origin: time.Now(),
	}
}

func (d *Driver) now() time.Duration {
	return time.Since(d.origin)
}

// TargetBitrate returns the target bitrate in bit per second that applies now.
func (d *Driver) TargetBitrate() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gen.TargetBitrate(d.now())
}

// RequestedTargetBitrate returns the most recently requested target bitrate
// in bit per second, after clamping to RateRange.
func (d *Driver) RequestedTargetBitrate() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gen.RequestedTargetBitrate()
}

// RateRange returns the range [min, max] of supported target bitrates in bit
// per second.
func (d *Driver) RateRange() (min, max int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gen.RateRange()
}

// SetRateRange sets the range [min, max] of supported target bitrates in bit
// per second and re-clamps the current and requested target bitrates. It
// ignores ranges with min <= 0 or min > max.
func (d *Driver) SetRateRange(min, max int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gen.SetRateRange(d.now(), min, max)
}

// SetTargetBitrate requests a target bitrate of r bit per second.
func (d *Driver) SetTargetBitrate(r int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gen.SetTargetBitrate(d.now(), r)
}

// RequestKeyFrame requests an I-frame for the next frame.
func (d *Driver) RequestKeyFrame() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gen.RequestKeyFrame(d.now())
}

// SetFrameRate requests a frame rate of fps frames per second.
func (d *Driver) SetFrameRate(fps float64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gen.SetFrameRate(d.now(), fps)
}

// SkipFrames requests that the next n frames are skipped.
func (d *Driver) SkipFrames(n int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gen.SkipFrames(d.now(), n)
}

func (d *Driver) next(now time.Duration) Frame {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gen.Next(now)
}

// Run emits frames on an absolute timeline beginning one frame interval from
// now and blocks until ctx is done, then returns nil. Frames are written from
// the goroutine calling Run, so WriteFrame must not block for long. Canceling
// ctx does not interrupt a pending WriteFrame. Run may be called only once and
// returns ErrAlreadyStarted otherwise.
func (d *Driver) Run(ctx context.Context) error {
	first := false
	d.startOnce.Do(func() { first = true })
	if !first {
		return ErrAlreadyStarted
	}
	d.mu.Lock()
	deadline := d.now() + d.gen.FrameInterval()
	d.mu.Unlock()
	timer := time.NewTimer(deadline - d.now())
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			f := d.next(deadline)
			deadline += f.Duration
			timer.Reset(deadline - d.now())
			if !f.Skipped {
				d.writer.WriteFrame(f)
			}
		case <-ctx.Done():
			return nil
		}
	}
}
