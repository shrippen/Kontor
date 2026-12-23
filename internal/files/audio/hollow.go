package audio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Hollow writes the MP4 file from without its sound to the new file to.
// What TagLib does to its tags it does to those of the whole file, and an
// audiobook of 1 GB leaves a few MB:
//
//	ftyp, moov (with the tags), mdat (sound) ─► ftyp, moov, mdat (empty)
func Hollow(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}

	const onlyMe = 0o600
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, onlyMe)
	if err != nil {
		return err
	}
	src := source{file: in, size: info.Size()}
	err = src.boxes(0, src.size, func(kind string, start, end int64) error {
		if kind == "mdat" {
			end = start
		}
		head := binary.BigEndian.AppendUint32(nil, uint32(boxHead+end-start))
		if _, err := out.Write(append(head, kind...)); err != nil {
			return err
		}
		_, err := io.Copy(out, io.NewSectionReader(in, start, end-start))
		return err
	})
	if err = errors.Join(err, out.Close()); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(from), err)
	}
	return nil
}
