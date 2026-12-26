package library_test

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/repos"
	"kontor/internal/services/library"
)

// The whole library for the comparison: every twentieth title is there twice,
// the lengths are those of songs.
const (
	benchTitles = 150_000
	benchTwice  = 20
	benchItems  = 221 // of a print of 30 s
	perAlbum    = 12
)

// fill writes the files and their prints into the database.
func fill(b *testing.B, d *sql.DB) {
	b.Helper()
	ctx, r := context.Background(), rand.New(rand.NewPCG(5, 6))
	conn, err := d.Conn(ctx)
	if err != nil {
		b.Fatal(err)
	}
	defer conn.Close()
	must := func(query string, args ...any) {
		if _, err := conn.ExecContext(ctx, query, args...); err != nil {
			b.Fatal(err)
		}
	}
	must("PRAGMA foreign_keys = off")
	must("BEGIN")

	var data []byte
	length, value := 0, uint32(0)
	for i := range benchTitles {
		if i%benchTwice == 1 {
			// The same sound in another file, a little longer.
			length += 2000
			for at := 0; at < len(data); at += 4 * 5 {
				data[at] ^= 1
			}
		} else {
			length, value = int(max(30, 220+60*r.NormFloat64())*1000), r.Uint32()
			data = data[:0]
			for range benchItems {
				for range 3 {
					value ^= 1 << r.IntN(32)
				}
				data = binary.LittleEndian.AppendUint32(data, value)
			}
		}
		folder, name := fmt.Sprintf("Some Artist %d/Some Album %d", i/120, i/perAlbum), fmt.Sprintf("%02d - A Title.flac", i%perAlbum)
		must("INSERT INTO files (folder, name, size, changed) VALUES (?, ?, 1, 1)", folder, name)
		must("INSERT INTO tracks (folder, name, disc, track, title, artist, length_ms, codec, bitrate, sample_rate, bit_depth, pictures, lyrics, problem) VALUES (?, ?, 1, 1, '', '', 1, '', 1, 1, 1, 0, 0, '')", folder, name)
		must("INSERT INTO prints (folder, name, size, changed, length_ms, items) VALUES (?, ?, 1, 1, ?, ?)", folder, name, length, data)
	}
	must("COMMIT")
}

// memory reads a line of /proc/self/status in MB, 0 where there is none.
func memory(name string) float64 {
	status, _ := os.ReadFile("/proc/self/status")
	for line := range strings.Lines(string(status)) {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == name+":" {
			kb, _ := strconv.Atoi(fields[1])
			return float64(kb) / 1024
		}
	}
	return 0
}

// FindDoubles on a database of 150,000 titles: its time, the peak of the
// process while it runs, and the size of the database and of its daily copy.
//
//	go test ./internal/services/library -run '^$' -bench FindDoubles -benchtime 1x
func BenchmarkFindDoubles(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "kontor.db")
	d, err := db.Open(path)
	if err != nil {
		b.Fatal(err)
	}
	fill(b, d)
	if err := db.Backup(d, filepath.Join(dir, "backups"), time.Now()); err != nil {
		b.Fatal(err)
	}
	if err := d.Close(); err != nil {
		b.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		b.Fatal(err)
	}
	copies, err := filepath.Glob(filepath.Join(dir, "backups", "*"))
	if err != nil || len(copies) != 1 {
		b.Fatal(copies, err)
	}
	copied, err := os.Stat(copies[0])
	if err != nil {
		b.Fatal(err)
	}

	if d, err = db.Open(path); err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), nil, nil)
	debug.FreeOSMemory()
	// Start the peak anew (Linux).
	_ = os.WriteFile("/proc/self/clear_refs", []byte("5"), 0o600)
	before := memory("VmRSS")

	groups := 0
	for b.Loop() {
		if groups, err = lib.FindDoubles(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(before, "MB-before")
	b.ReportMetric(memory("VmHWM"), "MB-peak")
	b.ReportMetric(float64(info.Size())/(1<<20), "MB-db")
	b.ReportMetric(float64(copied.Size())/(1<<20), "MB-copy")
	if want := benchTitles / benchTwice; groups < want*95/100 || groups > want {
		b.Fatalf("found %d of %d groups", groups, want)
	}
}
