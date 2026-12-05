package syncodec

import "time"

// frameInterval returns the frame interval 1/fps, truncated to nanoseconds.
func frameInterval(fps float64) time.Duration {
	return time.Duration(float64(time.Second) / fps)
}

// validFPS reports whether fps is a frame rate with a frame interval of at
// least one nanosecond.
func validFPS(fps float64) bool {
	return fps > 0 && fps <= float64(time.Second)
}
