package syncodec

import "testing"

func newTestPerfectCodec(t *testing.T, w FrameWriter, opts ...PerfectCodecOption) *PerfectCodec {
	t.Helper()
	c, err := NewPerfectCodec(w, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPerfectCodecInvalidOptions(t *testing.T) {
	cases := []struct {
		name string
		opts []PerfectCodecOption
	}{
		{"zero initial rate", []PerfectCodecOption{WithPerfectInitialTargetBitrate(0)}},
		{"negative initial rate", []PerfectCodecOption{WithPerfectInitialTargetBitrate(-1)}},
		{"zero fps", []PerfectCodecOption{WithPerfectFramesPerSecond(0)}},
		{"negative fps", []PerfectCodecOption{WithPerfectFramesPerSecond(-30)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewPerfectCodec(nopWriter{}, tc.opts...); err == nil {
				t.Error("expected error")
			}
		})
	}
}
