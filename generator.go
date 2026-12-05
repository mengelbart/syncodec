package syncodec

import (
	"sync"
	"time"
)

// Generator is a clock-agnostic synthetic video encoder model. The caller
// supplies the current time to every call, so a Generator can be driven by a
// discrete event simulator or wrapped by a real time driver such as
// StatisticalCodec or PerfectCodec.
//
// Calls must be made with non-decreasing now. A Generator is not safe for
// concurrent use.
type Generator interface {
	// Next returns the frame due at now, stamped with now. The caller
	// schedules the following frame at now plus the frame's Duration.
	Next(now time.Time) Frame

	// SetTargetBitrate requests a target bitrate of r bit per second at now.
	SetTargetBitrate(now time.Time, r int)

	// RequestKeyFrame requests an I-frame for the next frame.
	RequestKeyFrame()

	// TargetBitrate returns the target bitrate in bit per second that
	// applies at now.
	TargetBitrate(now time.Time) int

	// RequestedTargetBitrate returns the most recently requested target
	// bitrate in bit per second, after clamping to RateRange.
	RequestedTargetBitrate() int

	// RateRange returns the range [min, max] of supported target bitrates
	// in bit per second.
	RateRange() (min, max int)

	// FrameInterval returns the nominal frame interval 1/FPS.
	FrameInterval() time.Duration
}

// realtimeDriver runs a Generator against the wall clock and writes its
// frames to a FrameWriter.
type realtimeDriver struct {
	mu     sync.Mutex
	gen    Generator
	writer FrameWriter

	startOnce sync.Once
	done      chan struct{}
	closeOnce sync.Once
}

func newRealtimeDriver(gen Generator, w FrameWriter) *realtimeDriver {
	return &realtimeDriver{
		gen:    gen,
		writer: w,
		done:   make(chan struct{}),
	}
}

func (d *realtimeDriver) targetBitrate() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gen.TargetBitrate(time.Now())
}

func (d *realtimeDriver) requestedTargetBitrate() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gen.RequestedTargetBitrate()
}

func (d *realtimeDriver) rateRange() (min, max int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gen.RateRange()
}

func (d *realtimeDriver) setTargetBitrate(r int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gen.SetTargetBitrate(time.Now(), r)
}

func (d *realtimeDriver) requestKeyFrame() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gen.RequestKeyFrame()
}

func (d *realtimeDriver) next(now time.Time) Frame {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gen.Next(now)
}

// start emits frames on an absolute timeline beginning one frame interval
// from now until close is called.
func (d *realtimeDriver) start() error {
	first := false
	d.startOnce.Do(func() { first = true })
	if !first {
		return ErrAlreadyStarted
	}
	d.mu.Lock()
	deadline := time.Now().Add(d.gen.FrameInterval())
	d.mu.Unlock()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			f := d.next(deadline)
			deadline = deadline.Add(f.Duration)
			timer.Reset(time.Until(deadline))
			d.writer.WriteFrame(f)
		case <-d.done:
			return nil
		}
	}
}

func (d *realtimeDriver) close() error {
	d.closeOnce.Do(func() { close(d.done) })
	return nil
}
