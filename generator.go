package syncodec

import "time"

// Generator is a clock-agnostic synthetic video encoder model. The caller
// supplies the current time to every call as an offset from an arbitrary
// origin, so a Generator can be driven by a discrete event simulator or run in
// real time by a Driver.
//
// Calls must be made with non-decreasing now. A Generator is not safe for
// concurrent use.
type Generator interface {
	// Next returns the frame due at now, stamped with now. The caller
	// schedules the following frame at now plus the frame's Duration.
	Next(now time.Duration) Frame

	// SetTargetBitrate requests a target bitrate of r bit per second at now.
	SetTargetBitrate(now time.Duration, r int)

	// RequestKeyFrame requests an I-frame for the next frame.
	RequestKeyFrame(now time.Duration)

	// SetFrameRate requests a frame rate of fps frames per second at now.
	SetFrameRate(now time.Duration, fps float64)

	// SkipFrames requests that the next n frames returned by Next are
	// skipped. Requests add up.
	SkipFrames(now time.Duration, n int)

	// TargetBitrate returns the target bitrate in bit per second that
	// applies at now.
	TargetBitrate(now time.Duration) int

	// RequestedTargetBitrate returns the most recently requested target
	// bitrate in bit per second, after clamping to RateRange.
	RequestedTargetBitrate() int

	// RateRange returns the range [min, max] of supported target bitrates
	// in bit per second.
	RateRange() (min, max int)

	// SetRateRange sets the range [min, max] of supported target bitrates
	// in bit per second at now and re-clamps the current and requested
	// target bitrates. It ignores ranges with min <= 0 or min > max.
	SetRateRange(now time.Duration, min, max int)

	// FrameInterval returns the nominal frame interval 1/FPS.
	FrameInterval() time.Duration
}
