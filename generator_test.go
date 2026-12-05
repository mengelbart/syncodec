package syncodec_test

import (
	"context"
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
	var now time.Duration
	for i := 0; i < 6; i++ {
		if i == 1 {
			g.SetTargetBitrate(now, 1_500_000)
		}
		f := g.Next(now)
		fmt.Printf("t=%v size=%d key=%t rate=%d\n", now, f.Size, f.KeyFrame, f.TargetBitrate)
		now += f.Duration
	}
	// Output:
	// t=0s size=5000 key=false rate=1000000
	// t=40ms size=13500 key=true rate=1500000
	// t=80ms size=5500 key=false rate=1500000
	// t=120ms size=5500 key=false rate=1500000
	// t=160ms size=5500 key=false rate=1500000
	// t=200ms size=7500 key=false rate=1500000
}

type printer struct{}

func (printer) WriteFrame(f syncodec.Frame) { fmt.Println(f) }

func ExampleDriver() {
	g, err := syncodec.NewStatisticalGenerator(syncodec.WithInitialTargetBitrate(1_000_000))
	if err != nil {
		panic(err)
	}
	d := syncodec.NewDriver(g, printer{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() {
		time.Sleep(time.Second)
		d.SetTargetBitrate(500_000)
	}()
	if err := d.Run(ctx); err != nil {
		panic(err)
	}
}
