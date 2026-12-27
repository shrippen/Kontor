package ffmpeg

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testRate = 44100

// spectrumOf is the power per frequency of a level in dB over Hz.
func spectrumOf(rate int, level func(hz float64) float64) ([]float64, float64) {
	perBin := float64(rate) / cutoffBlock
	out := make([]float64, cutoffBlock/2)
	for i := range out {
		out[i] = math.Pow(10, level(float64(i)*perBin)/10)
	}
	return out, perBin
}

// old falls off gently, down to the noise of 16 bit.
func old(hz float64) float64 { return max(-hz/1000*7, -125) }

// cut is what an encoder leaves: nothing above 17 kHz.
func cut(hz float64) float64 {
	if hz > 17000 {
		return -125
	}
	return -40
}

// A narrow tone, the whistle of a television or the pilot of FM radio, is no
// edge.
func TestEdgeOfTone(t *testing.T) {
	for _, tone := range []float64{15625, 15734, 19000} {
		power, perBin := spectrumOf(testRate, old)
		at := int(math.Round(tone / perBin))
		for i := at - 2; i <= at+2; i++ {
			power[i] += 1e-5 // -50 dB, far above the recording there
		}
		if got := edgeOf(power, perBin); got.Drop >= 30 && got.Rest <= -30 {
			t.Errorf("tone of %.0f Hz: %+v", tone, got)
		}
	}
}

func TestEdgeOf(t *testing.T) {
	for _, rate := range []int{testRate, 96000, 192000} {
		power, perBin := spectrumOf(rate, cut)
		if got := edgeOf(power, perBin); math.Abs(float64(got.Hz)-17000) > 600 || got.Drop < 60 || got.Rest > -60 {
			t.Errorf("%d Hz: %+v", rate, got)
		}
	}
}

// pcm is one second of noise as ffmpeg writes it.
func pcm(sample func(i int) float32) (out []byte) {
	for i := range testRate {
		out = binary.LittleEndian.AppendUint32(out, math.Float32bits(sample(i)))
	}
	return out
}

func TestAddSpectra(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1))
	const whole = testRate / cutoffBlock
	for name, c := range map[string]struct {
		sample func(i int) float32
		want   int
	}{
		"noise":   {func(int) float32 { return r.Float32() - 0.5 }, whole},
		"silence": {func(int) float32 { return 0 }, 0},
		"NaN":     {func(int) float32 { return float32(math.NaN()) }, 0},
		"endless": {func(int) float32 { return float32(math.Inf(1)) }, 0},
		"one NaN": {func(i int) float32 {
			if i == 0 {
				return float32(math.NaN())
			}
			return r.Float32() - 0.5
		}, whole - 1},
	} {
		power := make([]float64, cutoffBlock/2)
		if got := addSpectra(power, pcm(c.sample)); got != c.want {
			t.Errorf("%s: %d blocks, want %d", name, got, c.want)
		}
		for _, v := range power {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Errorf("%s: power %v", name, v)
				break
			}
		}
	}
}

// ffmpeg that cannot run says nothing about a file.
func TestCutoffBroken(t *testing.T) {
	file := t.TempDir() + "/x.flac"
	if err := os.WriteFile(file, []byte("fLaC"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := fake(t, "exit 127").Cutoff(context.Background(), file, testRate, time.Minute); !errors.Is(err, ErrMissing) {
		t.Errorf("%+v %v", got, err)
	}
}

// At absurd rates no band is as wide as one frequency, and at tiny ones none
// reaches high enough: nothing to tell, and no panic.
func TestEdgeOfAbsurdRates(t *testing.T) {
	for _, rate := range []int{0, 1, 8000, 2048001, 2822400, 11289600} {
		power, perBin := spectrumOf(rate, func(float64) float64 { return -40 })
		if got := edgeOf(power, perBin); got.Hz != 0 {
			t.Errorf("%d Hz: %+v", rate, got)
		}
	}
}

// Silence at the rate a damaged head names would fill the memory.
func TestCutoffSilenceRate(t *testing.T) {
	log := t.TempDir() + "/asked"
	c := fake(t, `case "$*" in *anullsrc*) echo "$*" > '`+log+`'; printf x;; *) exit 1;; esac`)
	if _, err := c.Cutoff(context.Background(), "x.wav", math.MaxInt32, time.Minute); !errors.Is(err, ErrPartial) {
		t.Fatal(err)
	}
	asked, err := os.ReadFile(log)
	if err != nil || strings.Contains(string(asked), strconv.Itoa(math.MaxInt32)) {
		t.Errorf("%s %v", asked, err)
	}
}
