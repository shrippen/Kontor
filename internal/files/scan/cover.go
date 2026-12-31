package scan

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // covers come as JPEG, PNG or WebP
	"io"
	"os"
	"slices"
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
// the small copy. A picture that cannot be decoded, a file over maxPicture and
// one that needs too much memory give an empty Cover; an error means the file
// could not be read and is worth another try.
func Cover(folders files.Folders, place model.Place) (model.Cover, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return model.Cover{}, err
	}

	var data []byte
	if model.IsAudio(abs) {
		if err = files.Ordinary(abs); err == nil {
			data, err = readImage(abs)
		}
		// The track was chosen for its picture; nothing back means TagLib
		// could not open it (gone, locked, network away).
		if err == nil && len(data) == 0 {
			err = errNoPicture
		}
	} else {
		data, err = readPicture(abs)
	}
	if errors.Is(err, taglib.ErrMemory) {
		return model.Cover{}, nil
	}
	if err != nil {
		return model.Cover{}, fmt.Errorf("read cover: %w", err)
	}
	return thumb(data), nil
}

// readPicture reads a picture file; one over maxPicture is empty.
func readPicture(abs string) ([]byte, error) {
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if info.Mode().IsRegular() && info.Size() > maxPicture {
		return nil, nil
	}
	return files.ReadFile(abs)
}

// readImage is the first picture of a track.
func readImage(abs string) ([]byte, error) {
	named, done, err := Named(abs)
	if err != nil {
		return nil, err
	}
	defer done()
	return taglib.ReadImage(named)
}

// AlbumCover reads the cover of an album for the catalogue. An album without
// a picture gets an empty one: it was read.
func AlbumCover(folders files.Folders, album model.Entry) (*model.Cover, error) {
	if album.Album.Cover == model.CoverNone {
		return &model.Cover{}, nil
	}
	cover, err := Cover(folders, album.Picture)
	if err != nil {
		return nil, err
	}
	return &cover, nil
}

// SmallCover is Cover for a picture nobody has looked at yet, as in the
// inbox. Of a track it takes the front cover, as an import does (Front).
// What is no ordinary file, is over 20 MB or needs too much memory gives an empty Cover; an error
// means it could not be read and is worth another try.
func SmallCover(folders files.Folders, place model.Place) (model.Cover, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return model.Cover{}, err
	}
	// Stat follows a link: a pipe or a device would be read without end.
	info, err := os.Stat(abs)
	if err != nil {
		return model.Cover{}, fmt.Errorf("read cover: %w", err)
	}
	if !info.Mode().IsRegular() || (!model.IsAudio(abs) && info.Size() > maxPicture) {
		return model.Cover{}, nil
	}

	data, err := pictureAt(folders, place, abs)
	if errors.Is(err, taglib.ErrMemory) {
		return model.Cover{}, nil
	}
	if err != nil || len(data) > maxPicture {
		return model.Cover{}, err
	}
	return thumb(data), nil
}

// pictureAt reads a picture file, or the front picture of a track.
func pictureAt(folders files.Folders, place model.Place, abs string) ([]byte, error) {
	if !model.IsAudio(abs) {
		data, err := files.ReadFile(abs)
		if err != nil {
			return nil, fmt.Errorf("read cover: %w", err)
		}
		return data, nil
	}

	pictures, err := Pictures(folders, place)
	if err == nil && len(Front(pictures)) == 0 {
		err = errNoPicture
	}
	return Front(pictures), err
}

// frontType is TagLib's name for the front cover.
const frontType = "Front Cover"

// maxPicture is the size up to which an embedded picture becomes a cover
// file: the log keeps its bytes. So does one of more than hugePixels
// (64 megapixels): it stays in its tracks.
const maxPicture = 20 << 20

// pictureExts are the extensions of the formats a cover file may have.
var pictureExts = map[string]string{"jpeg": ".jpg", "png": ".png", "webp": ".webp"}

// Picture is one picture embedded in a track.
type Picture struct {
	Data  []byte
	Front bool // the track names it the front cover
}

// Pictures reads the pictures embedded in the track at place, in the order
// of the file.
func Pictures(folders files.Folders, place model.Place) ([]Picture, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return nil, err
	}
	if err := files.Ordinary(abs); err != nil {
		return nil, fmt.Errorf("read pictures of %s: %w", place, err)
	}
	named, done, err := Named(abs)
	if err != nil {
		return nil, fmt.Errorf("read pictures of %s: %w", place, err)
	}
	defer done()
	props, err := taglib.ReadProperties(named)
	if err != nil {
		return nil, fmt.Errorf("read pictures of %s: %w", place, err)
	}

	out := make([]Picture, len(props.Images))
	for i, desc := range props.Images {
		data, err := taglib.ReadImageOptions(named, i)
		if err != nil {
			return nil, fmt.Errorf("read picture of %s: %w", place, err)
		}
		out[i] = Picture{Data: data, Front: desc.Type == frontType}
	}
	return out, nil
}

// Front is the front cover among the pictures of a track, else the first.
func Front(pictures []Picture) []byte {
	if len(pictures) == 0 {
		return nil
	}
	front := slices.IndexFunc(pictures, func(p Picture) bool { return p.Front })
	return pictures[max(front, 0)].Data
}

// PictureExt is the extension a picture gets by its content, whatever type
// it claims: "" for one over 20 MB or 64 megapixels, of another format or
// broken.
func PictureExt(data []byte) string {
	if len(data) > maxPicture || thumb(data).Thumb == nil {
		return ""
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	return pictureExts[format]
}

// Small makes the small copy of a picture; an empty one if it is broken.
func Small(data []byte) model.Cover { return thumb(data) }

// Readable says whether the file at place is a picture that can be shown.
// One of more than hugePixels is judged by its head alone: too big to
// decode is not broken.
func Readable(folders files.Folders, place model.Place) (bool, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return false, err
	}
	file, err := files.Open(abs)
	if errors.Is(err, files.ErrOdd) {
		return false, nil // no picture
	}
	if err != nil {
		return false, err
	}
	defer file.Close()

	size, _, err := image.DecodeConfig(file)
	if err != nil {
		return false, nil
	}
	if size.Width*size.Height > hugePixels {
		return true, nil
	}
	if size.Width*size.Height > bigPixels {
		bigTurn.Lock()
		defer bigTurn.Unlock()
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	_, _, err = image.Decode(file)
	return err == nil, nil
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
