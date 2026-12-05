package syncodec_test

import (
	"fmt"
	"time"

	"github.com/mengelbart/syncodec"
)

func ExampleStatisticalGenerator() {
	g, err := syncodec.NewStatisticalGenerator(
		syncodec.WithInitialTargetBitrate(1_000_000),
		syncodec.WithFramesPerSecond(25),
		syncodec.WithBurstFrames(4),
		syncodec.WithScaleB(0),
		syncodec.WithScaleT(0),
	)
	if err != nil {
		panic(err)
	}
	start := time.Unix(0, 0)
	now := start
	for i := 0; i < 6; i++ {
		if i == 1 {
			g.SetTargetBitrate(now, 1_500_000)
		}
		f := g.Next(now)
		fmt.Printf("t=%v size=%d key=%t rate=%d\n", now.Sub(start), f.Size, f.KeyFrame, f.TargetBitrate)
		now = now.Add(f.Duration)
	}
	// Output:
	// t=0s size=5000 key=false rate=1000000
	// t=40ms size=13500 key=true rate=1500000
	// t=80ms size=5500 key=false rate=1500000
	// t=120ms size=5500 key=false rate=1500000
	// t=160ms size=5500 key=false rate=1500000
	// t=200ms size=7500 key=false rate=1500000
}
