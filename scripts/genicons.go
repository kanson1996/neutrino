//go:build ignore

package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func main() {
	draw(192, "web/src/icons/icon-192.png")
	draw(512, "web/src/icons/icon-512.png")
}

func draw(size int, path string) {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	bg := color.RGBA{11, 15, 16, 255}
	accent := color.RGBA{61, 220, 191, 255}
	dim := color.RGBA{31, 143, 124, 255}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	cx, cy := float64(size)/2, float64(size)/2
	ringR := float64(size) * 0.293
	ringW := float64(size) * 0.035
	dotR := float64(size) * 0.066
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			d := math.Hypot(dx, dy)
			if math.Abs(d-ringR) <= ringW/2 {
				img.SetRGBA(x, y, accent)
			}
			if d <= dotR {
				img.SetRGBA(x, y, accent)
			}
			if (math.Abs(dx) <= float64(size)*0.006 && math.Abs(dy) > float64(size)*0.36 && math.Abs(dy) < float64(size)*0.42) ||
				(math.Abs(dy) <= float64(size)*0.006 && math.Abs(dx) > float64(size)*0.36 && math.Abs(dx) < float64(size)*0.42) {
				img.SetRGBA(x, y, dim)
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
}
