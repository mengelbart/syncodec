package syncodec

import (
	"errors"
	"fmt"
	"time"
)

// ErrAlreadyStarted is returned by Start if the codec was started before.
var ErrAlreadyStarted = errors.New("codec already started")

type Frame struct {
	Content []byte

	// Duration is the interval from this frame to the next one. Codecs
	// schedule frames on an absolute timeline, so the next frame is emitted
	// Duration after this frame was due. For StatisticalCodec it includes
	// the frame interval noise.
	Duration time.Duration
}

func (f Frame) String() string {
	return fmt.Sprintf("FRAME: \n\tDURATION: %v\n\tSIZE: %v\n", f.Duration, len(f.Content))
}

type Codec interface {
	GetTargetBitrate() int
	SetTargetBitrate(int)

	// Start runs the encoder loop and blocks until Close is called. Frames
	// are written from the goroutine calling Start, so WriteFrame must not
	// block for long. Close does not interrupt a pending WriteFrame. Start
	// may be called only once and returns ErrAlreadyStarted otherwise.
	Start() error

	// Close stops the encoder loop. It is safe to call Close multiple times.
	Close() error
}

type FrameWriter interface {
	WriteFrame(Frame)
}
