package ffmpeg

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"os/exec"
	"slices"
	"strconv"
	"time"
)

// The tempo (E-17) is what three parts of a track agree on, like the checks
// of BPM-Tagger, whose way this follows without its code:
//
//	part ─► spectral flux: how much louder each frequency gets, 86 times a second
//	     ─► autocorrelation: after how long the pattern repeats
//	     ─► the BPM whose 1, 2, 3 and 4 beats repeat best, near 120 preferred
//
// Measured on 200 tracks with a BPM tag: the parts agree on 117; 102 of
// these match the tag, 113 with half or double time.
const (
	tempoRate   = 11025 // Hz
	tempoWindow = 1024  // samples, a power of 2
	tempoHop    = 128
	tempoParts  = 3
	tempoPart   = 45 * time.Second
	// tempoShort is the shortest track with parts that differ enough.
	tempoShort = tempoPart * 3 / 2

	slowest, fastest = 60.0, 200.0 // BPM
	tempoStep        = 0.1
	middleTempo      = 120.0
	tempoSpread      = 0.8 // octaves around it, one standard deviation
	beats            = 4   // of a pattern
	// tempoClose is how far the parts may differ, as a share.
	tempoClose = 0.02

	fluxGain    = 100.0 // brings out quiet sounds before the logarithm
	fluxAround  = 43    // frames to each side, half a second, for the mean
	bytesSample = 2
)

// Tempo tells the BPM of a file of this length; 0 when its parts do not
// agree, or it is too short or cannot be decoded.
func (c *Client) Tempo(ctx context.Context, file string, length time.Duration) (float64, error) {
	if length < tempoShort {
		return 0, nil
	}
	found := make([]float64, 0, tempoParts)
	for i := range tempoParts {
		start := length*time.Duration(i+1)/(tempoParts+1) - tempoPart/2
		sound, err := c.decode(ctx, file, max(0, min(start, length-tempoPart)))
		if err != nil {
			return 0, err
		}
		found = append(found, tempoOf(flux(sound)))
	}

	slices.Sort(found)
	middle := found[tempoParts/2]
	if found[0] == 0 || middle-found[0] > tempoClose*middle || found[tempoParts-1]-middle > tempoClose*middle {
		return 0, nil
	}
	return middle, nil
}

// decode returns one part as mono samples; none when ffmpeg cannot.
func (c *Client) decode(ctx context.Context, file string, start time.Duration) ([]float64, error) {
	cmd := exec.CommandContext(ctx, c.program, "-nostdin", "-loglevel", "error", "-protocol_whitelist", "file",
		"-ss", seconds(start), "-t", seconds(tempoPart), "-i", "file:"+file,
		"-map", "0:a:0", "-ac", "1", "-ar", strconv.Itoa(tempoRate), "-f", "s16le", "-")
	cmd.WaitDelay = stopWait
	var out bytes.Buffer
	cmd.Stdout = &out

	if err := failure(ctx, cmd.Run()); errors.Is(err, errDecode) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	samples := make([]float64, out.Len()/bytesSample)
	for i := range samples {
		samples[i] = float64(int16(binary.LittleEndian.Uint16(out.Bytes()[bytesSample*i:]))) / math.MaxInt16
	}
	return samples, nil
}

func seconds(d time.Duration) string { return fmt.Sprintf("%.3f", d.Seconds()) }

// flux is how much louder the sound gets at each hop, over all frequencies,
// above what is usual around it: high where a note or a drum starts.
func flux(sound []float64) []float64 {
	var out []float64
	last := make([]float64, tempoWindow/2)
	frame := make([]complex128, tempoWindow)
	for at := 0; at+tempoWindow <= len(sound); at += tempoHop {
		for i := range frame {
			hann := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/tempoWindow)
			frame[i] = complex(sound[at+i]*hann, 0)
		}
		transform(frame)

		sum := 0.0
		for i := range last {
			loud := math.Log1p(fluxGain * cmplx.Abs(frame[i]))
			sum += max(0, loud-last[i])
			last[i] = loud
		}
		out = append(out, sum)
	}
	if len(out) > 0 {
		out[0] = 0 // nothing came before it
	}
	return aboveMean(out)
}

// aboveMean keeps what exceeds the mean around each value.
func aboveMean(values []float64) []float64 {
	sums := make([]float64, len(values)+1)
	for i, v := range values {
		sums[i+1] = sums[i] + v
	}
	out := make([]float64, len(values))
	for i, v := range values {
		from, to := max(0, i-fluxAround), min(len(values), i+fluxAround+1)
		out[i] = max(0, v-(sums[to]-sums[from])/float64(to-from))
	}
	return out
}

// tempoOf is the BPM a pattern of starts repeats in; 0 without one.
func tempoOf(starts []float64) float64 {
	const perMinute = 60.0 * tempoRate / tempoHop
	longest := int(math.Ceil(perMinute / slowest * beats))
	if len(starts) < 2*longest {
		return 0
	}
	same := repeats(starts, longest)
	if same[0] <= 0 {
		return 0 // silence
	}

	best, most := 0.0, 0.0
	for bpm := slowest; bpm <= fastest; bpm += tempoStep {
		sum := 0.0
		for beat := 1; beat <= beats; beat++ {
			sum += between(same, perMinute/bpm*float64(beat))
		}
		off := math.Log2(bpm/middleTempo) / tempoSpread
		if sum *= math.Exp(-off * off / 2); sum > most {
			best, most = bpm, sum
		}
	}
	return best
}

// repeats is the autocorrelation up to longest.
func repeats(values []float64, longest int) []float64 {
	mean := 0.0
	for _, v := range values {
		mean += v / float64(len(values))
	}
	out := make([]float64, longest+1)
	for lag := range out {
		for i := range len(values) - lag {
			out[lag] += (values[i] - mean) * (values[i+lag] - mean)
		}
		out[lag] /= float64(len(values) - lag)
	}
	return out
}

// between reads a value between two places of the list.
func between(values []float64, at float64) float64 {
	i := int(at)
	if i+1 >= len(values) {
		return 0
	}
	part := at - float64(i)
	return values[i]*(1-part) + values[i+1]*part
}

// transform is the fast Fourier transform in place; the length is a power
// of 2.
func transform(a []complex128) {
	for i, j := 1, 0; i < len(a); i++ {
		bit := len(a) >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for size := 2; size <= len(a); size *= 2 {
		turn := cmplx.Rect(1, -2*math.Pi/float64(size))
		for start := 0; start < len(a); start += size {
			w := complex(1, 0)
			for k := start; k < start+size/2; k++ {
				even, odd := a[k], a[k+size/2]*w
				a[k], a[k+size/2] = even+odd, even-odd
				w *= turn
			}
		}
	}
}
