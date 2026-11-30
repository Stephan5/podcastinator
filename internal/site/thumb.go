package site

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"

	"golang.org/x/image/draw"
)

const (
	// ThumbFile is each feed's thumbnail, next to its image.jpg.
	ThumbFile = "thumb.jpg"
	// ThumbSize is the thumbnail's width and height: twice the largest size
	// the page shows cover art at, so it's sharp on high-density screens.
	ThumbSize    = 400
	thumbQuality = 80
)

// Thumbnail crops cover art to its centre square and scales it down to
// ThumbSize, never up.
func Thumbnail(jpegData []byte) ([]byte, error) {
	src, err := jpeg.Decode(bytes.NewReader(jpegData))
	if err != nil {
		return nil, fmt.Errorf("decode cover art: %w", err)
	}

	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(0, 0, side, side).Add(image.Pt(
		b.Min.X+(b.Dx()-side)/2,
		b.Min.Y+(b.Dy()-side)/2,
	))
	size := min(side, ThumbSize)

	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: thumbQuality}); err != nil {
		return nil, fmt.Errorf("encode thumbnail: %w", err)
	}
	return buf.Bytes(), nil
}
