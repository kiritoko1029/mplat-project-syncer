package main

import (
	"bytes"
	_ "embed"
	"image/png"

	"github.com/vivaui/viva/app"
)

//go:embed assets/mplat-sync-icon.png
var embeddedIcon []byte

func loadStatusIcon() app.StatusIcon {
	imageData, err := png.Decode(bytes.NewReader(embeddedIcon))
	if err != nil {
		return app.StatusIcon{Size: 1, RGBA: []byte{40, 112, 230, 255}}
	}
	const size = 32
	pixels := make([]byte, size*size*4)
	bounds := imageData.Bounds()
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			sourceX := bounds.Min.X + x*bounds.Dx()/size
			sourceY := bounds.Min.Y + y*bounds.Dy()/size
			r, g, b, a := imageData.At(sourceX, sourceY).RGBA()
			index := (y*size + x) * 4
			pixels[index] = byte(r >> 8)
			pixels[index+1] = byte(g >> 8)
			pixels[index+2] = byte(b >> 8)
			pixels[index+3] = byte(a >> 8)
		}
	}
	return app.StatusIcon{Size: size, RGBA: pixels}
}
