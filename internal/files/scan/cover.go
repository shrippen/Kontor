package scan

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // covers come as JPEG, PNG or WebP
	"os"
	"sync"

	"go.senan.xyz/taglib"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"kontor/internal/files"
	"kontor/internal/model"
)

// thumbSide is the side of a small cover in pixels: sharp on a wall of
// covers on a screen with twice the pixels.
const thumbSide = 240

// thumbQuality keeps a small cover near 10 KB.
const thumbQuality = 75

// Cover reads the picture at place, a picture file or a track, and makes
// the small copy. A picture that cannot be decoded gives an empty Cover; an
// error means the file could not be read and is worth another try.
func Cover(folders files.Folders, place model.Place) (model.Cover, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return model.Cover{}, err
	}

	var data []byte
	if isAudio(abs) {
		data, err = taglib.ReadImage(abs)
		// The track was chosen for its picture; nothing back means TagLib
		// could not open it (gone, locked, network away).
		if err == nil && len(data) == 0 {
			err = errNoPicture
		}
	} else {
		data, err = os.ReadFile(abs)
	}
	if err != nil {
		return model.Cover{}, fmt.Errorf("read cover: %w", err)
	}
	return thumb(data), nil
}

// bigPixels is where a picture counts as big: 4000 × 4000.
const bigPixels = 4000 * 4000

// hugePixels is where a picture is not decoded at all: 64 MP. More is no
// cover but a mistake, and would take gigabytes.
const hugePixels = 8000 * 8000

// bigTurn lets one big picture be decoded at a time.
var bigTurn sync.Mutex

// errNoPicture means a track gave no picture although it has one.
var errNoPicture = errors.New("no picture read from the track")

// thumb cuts the middle square out of a picture and makes it small.
func thumb(data []byte) model.Cover {
	// A 8000 px cover takes half a GB once decoded; with a reader per core
	// several at once would run out of memory, so big ones take turns.
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width*size.Height > hugePixels {
		return model.Cover{}
	}
	if size.Width*size.Height > bigPixels {
		bigTurn.Lock()
		defer bigTurn.Unlock()
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return model.Cover{}
	}

	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	middle := image.Rect(0, 0, side, side).Add(b.Min).Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	small := image.NewRGBA(image.Rect(0, 0, thumbSide, thumbSide))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), img, middle, draw.Src, nil)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, small, &jpeg.Options{Quality: thumbQuality}); err != nil {
		return model.Cover{}
	}
	return model.Cover{Color: mainColor(small), Thumb: out.Bytes()}
}

// mainColor is the colour most of a picture has: pixels fall into 4096
// boxes of similar colour, and the fullest box gives its mean.
func mainColor(img *image.RGBA) string {
	type box struct{ n, r, g, b int }
	var boxes [4096]box

	for i := 0; i < len(img.Pix); i += 4 {
		r, g, b := int(img.Pix[i]), int(img.Pix[i+1]), int(img.Pix[i+2])
		at := &boxes[r>>4<<8|g>>4<<4|b>>4]
		at.n++
		at.r, at.g, at.b = at.r+r, at.g+g, at.b+b
	}

	best := box{}
	for _, at := range boxes {
		if at.n > best.n {
			best = at
		}
	}
	return fmt.Sprintf("#%02x%02x%02x", best.r/best.n, best.g/best.n, best.b/best.n)
}
