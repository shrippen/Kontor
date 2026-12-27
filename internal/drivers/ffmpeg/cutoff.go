package ffmpeg

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"slices"
	"time"

	"kontor/internal/model"
)

// Where the sound of a file stops (Z-10): a lossy encoder cuts off the highs,
// and a lossless copy of its output keeps that edge.
//
//	5 parts ─► FFT of each block that is not silent ─► mean power per frequency
//
// Below the edge counts the middle frequency of the band, not the mean: one
// narrow tone, as the whistle of a television, then lifts nothing.
//
//	power
//	  ────────┐  below (500 Hz)
//	          │ Drop
//	          └──────── above (500 Hz) … Rest: the loudest band up to the end
//	          Hz
const (
	cutoffParts = 5
	cutoffPart  = 4 * time.Second
	cutoffBlock = 4096 // samples, a power of 2: 11 Hz apart at 44.1 kHz
	floatBytes  = 4

	// quietBlock is the mean square of a block at -60 dBFS: silence.
	quietBlock = 1e-6
	// leastBlocks are about 2 s of sound at 44.1 kHz.
	leastBlocks = 20

	lowestEdge = 10000 // Hz; no encoder cuts below
	edgeBand   = 500   // Hz, the width of a band
	edgeGap    = 250   // Hz to each side of the edge, the slope of the filter
	noPower    = 1e-20 // stands for no sound at all, -200 dB
)

// ErrPartial means a part of a file could not be decoded though ffmpeg runs:
// the measure counts if the file is still there as it was.
var ErrPartial = errors.New("ffmpeg could not decode a part of the file")

// Cutoff measures where the sound of a file of this rate and length stops in
// the highs. All 0: too little sound.
func (c *Client) Cutoff(ctx context.Context, file string, rate int, length time.Duration) (model.Cutoff, error) {
	power := make([]float64, cutoffBlock/2)
	blocks, partial := 0, false
	starts, part := partsOf(length)
	for _, start := range starts {
		data, err := c.mono(ctx, file, start, part, rate, "-c:a", "pcm_f32le", "-f", "f32le")
		if errors.Is(err, errDecode) {
			partial = true
			continue
		}
		if err != nil {
			return model.Cutoff{}, err
		}
		blocks += addSpectra(power, data)
	}

	var found model.Cutoff
	if blocks >= leastBlocks {
		found = edgeOf(power, float64(rate)/cutoffBlock)
	}
	if !partial && found.Hz != 0 {
		return found, nil
	}
	// Nothing to tell may as well be an ffmpeg that does not work.
	if err := c.decodes(ctx); err != nil {
		return model.Cutoff{}, err
	}
	if partial {
		return found, ErrPartial
	}
	return found, nil
}

// decodes has ffmpeg decode a moment of silence of its own, the way it is
// asked to decode a file. Not at the rate of the file: a damaged head may name
// one that fills the memory.
func (c *Client) decodes(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, c.program, "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "anullsrc",
		"-t", "0.1", "-ac", "1", "-c:a", "pcm_f32le", "-f", "f32le", "-")
	cmd.WaitDelay = stopWait
	out, err := cmd.Output()
	err = failure(ctx, err)
	if errors.Is(err, errDecode) || err == nil && len(out) == 0 {
		return fmt.Errorf("%w: it decodes nothing", ErrMissing)
	}
	return err
}

// partsOf spreads the parts over a file; a short one is read as a whole.
func partsOf(length time.Duration) ([]time.Duration, time.Duration) {
	if length <= cutoffParts*cutoffPart {
		return []time.Duration{0}, cutoffParts * cutoffPart
	}
	out := make([]time.Duration, cutoffParts)
	for i := range out {
		out[i] = max(0, length*time.Duration(i+1)/(cutoffParts+1)-cutoffPart/2)
	}
	return out, cutoffPart
}

// addSpectra adds the power of each block that is not silent, and counts them.
func addSpectra(power []float64, data []byte) (blocks int) {
	frame := make([]complex128, cutoffBlock)
	samples := make([]float64, cutoffBlock)
	for at := 0; at+floatBytes*cutoffBlock <= len(data); at += floatBytes * cutoffBlock {
		square := 0.0
		for i := range samples {
			samples[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(data[at+floatBytes*i:])))
			square += samples[i] * samples[i]
		}
		// NaN, which a float file may hold, is no sound either.
		if !(square/cutoffBlock >= quietBlock) || math.IsInf(square, 0) {
			continue
		}

		// Blackman-Harris: what leaks from loud frequencies stays 90 dB below.
		for i, v := range samples {
			x := 2 * math.Pi * float64(i) / cutoffBlock
			window := 0.35875 - 0.48829*math.Cos(x) + 0.14128*math.Cos(2*x) - 0.01168*math.Cos(3*x)
			frame[i] = complex(v*window, 0)
		}
		transform(frame)
		for i := range power {
			re, im := real(frame[i]), imag(frame[i])
			power[i] += re*re + im*im
		}
		blocks++
	}
	return blocks
}

// edgeOf finds the steepest fall of the spectrum; perBin is Hz.
func edgeOf(power []float64, perBin float64) model.Cutoff {
	// At absurd rates a band is less than one frequency wide, and at tiny ones
	// none reaches lowestEdge: nothing to tell.
	if perBin > edgeBand || perBin*float64(len(power)) <= lowestEdge {
		return model.Cutoff{}
	}

	sums := make([]float64, len(power)+1)
	for i, v := range power {
		sums[i+1] = sums[i] + v
	}
	band, gap := int(edgeBand/perBin), int(edgeGap/perBin)
	level := func(from int) float64 { return (sums[from+band]-sums[from])/float64(band) + noPower }
	sorted := make([]float64, band)
	middle := func(from int) float64 {
		copy(sorted, power[from:from+band])
		slices.Sort(sorted)
		return sorted[band/2] + noPower
	}
	decibel := func(a, b float64) float64 { return 10 * math.Log10(a/b) }

	edge, drop := 0, 0.0
	for at := int(lowestEdge / perBin); at+gap+band <= len(power); at++ {
		if fall := decibel(middle(at-gap-band), level(at+gap)); fall > drop {
			edge, drop = at, fall
		}
	}
	if edge == 0 {
		return model.Cutoff{}
	}

	loudest := 0.0
	for from := edge + gap; from+band <= len(power); from++ {
		loudest = max(loudest, level(from))
	}
	return model.Cutoff{Hz: int(math.Round(float64(edge) * perBin)), Drop: drop, Rest: decibel(loudest, middle(edge-gap-band))}
}
