package syncodec

import (
	"sync"
	"time"
)

var _ Codec = (*PerfectCodec)(nil)

type PerfectCodec struct {
	writer FrameWriter

	targetBitrateLock sync.Mutex
	targetBitrateBps  int
	fps               int

	startOnce sync.Once
	done      chan struct{}
	closeOnce sync.Once
}

func NewPerfectCodec(writer FrameWriter, targetBitrateBps int) *PerfectCodec {
	return &PerfectCodec{
		writer:           writer,
		targetBitrateBps: targetBitrateBps,
		fps:              30,
		done:             make(chan struct{}),
	}
}

// GetTargetBitrate returns the current target bitrate in bit per second.
func (c *PerfectCodec) GetTargetBitrate() int {
	c.targetBitrateLock.Lock()
	defer c.targetBitrateLock.Unlock()
	return c.targetBitrateBps
}

// SetTargetBitrate sets the target bitrate to r bits per second.
func (c *PerfectCodec) SetTargetBitrate(r int) {
	c.targetBitrateLock.Lock()
	defer c.targetBitrateLock.Unlock()
	c.targetBitrateBps = r
}

// Start runs the encoder loop and blocks until Close is called. See
// Codec.Start.
func (c *PerfectCodec) Start() error {
	first := false
	c.startOnce.Do(func() { first = true })
	if !first {
		return ErrAlreadyStarted
	}
	frameInterval := time.Second / time.Duration(c.fps)
	nextDeadline := time.Now().Add(frameInterval)
	timer := time.NewTimer(time.Until(nextDeadline))
	defer timer.Stop()
	var seq uint64
	for {
		select {
		case <-timer.C:
			rate := c.GetTargetBitrate()
			f := Frame{
				Seq:           seq,
				Timestamp:     nextDeadline,
				Size:          rate / (8 * c.fps),
				TargetBitrate: rate,
				Duration:      frameInterval,
			}
			seq++
			nextDeadline = nextDeadline.Add(frameInterval)
			timer.Reset(time.Until(nextDeadline))
			c.writer.WriteFrame(f)
		case <-c.done:
			return nil
		}
	}
}

// Close stops the encoder loop. It is safe to call multiple times.
func (c *PerfectCodec) Close() error {
	c.closeOnce.Do(func() { close(c.done) })
	return nil
}
