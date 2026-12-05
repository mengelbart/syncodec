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

	done chan struct{}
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

func (c *PerfectCodec) Start() {
	frameInterval := time.Second / time.Duration(c.fps)
	ticker := time.NewTicker(frameInterval)
	for {
		select {
		case <-ticker.C:
			c.writer.WriteFrame(Frame{
				Content:  make([]byte, c.GetTargetBitrate()/(8*c.fps)),
				Duration: frameInterval,
			})
		case <-c.done:
			return
		}
	}
}

func (c *PerfectCodec) Close() error {
	close(c.done)
	return nil
}
