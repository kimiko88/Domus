// Command domus-wake-enroll builds a local wake-word template model
// from recordings of the phrase. Record at least 3 repeats in the room
// and with the microphone/speaker that will listen, e.g.:
//
//	arecord -D default -f S16_LE -r 16000 -c 1 -d 2 take1.wav
//	domus-wake-enroll -name ehi_domus -out /etc/domus/ehi_domus.json take1.wav take2.wav take3.wav
//
// Inputs are WAV (PCM16 mono) or raw PCM16 little-endian files.
// Nothing is uploaded: enrollment is entirely local.
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"os"

	"github.com/domus-hub/domus/internal/plugins/wake"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "domus-wake-enroll:", err)
		os.Exit(1)
	}
}

func run() error {
	name := flag.String("name", "", "wake phrase name (required)")
	out := flag.String("out", "", "output model file (required)")
	threshold := flag.Float64("threshold", 0, "detection threshold in (0,1); 0 = default")
	rate := flag.Int("rate", 16000, "sample rate of raw PCM inputs (WAV rate is read from the file)")
	flag.Parse()
	if *name == "" || *out == "" || flag.NArg() == 0 {
		flag.Usage()
		return fmt.Errorf("-name, -out and at least one recording are required (3+ recommended)")
	}
	if flag.NArg() < 3 {
		fmt.Fprintln(os.Stderr, "warning: fewer than 3 enrollment recordings; accuracy will suffer")
	}
	var utterances [][]int16
	for _, path := range flag.Args() {
		samples, fileRate, err := readRecording(path, *rate)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if fileRate != *rate {
			return fmt.Errorf("%s: sample rate %d does not match -rate %d", path, fileRate, *rate)
		}
		utterances = append(utterances, samples)
	}
	model, err := wake.Enroll(*name, *rate, *threshold, utterances)
	if err != nil {
		return err
	}
	if err := wake.SaveModelFile(*out, model); err != nil {
		return err
	}
	fmt.Printf("enrolled %q from %d recording(s) at %d Hz, threshold %.2f -> %s\n",
		model.Name(), len(utterances), *rate, model.Threshold(), *out)
	return nil
}

func readRecording(path string, rawRate int) ([]int16, int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	if len(raw) > 16<<20 {
		return nil, 0, fmt.Errorf("recording exceeds 16 MiB")
	}
	if len(raw) >= 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WAVE" {
		return parseWAV(raw)
	}
	if len(raw)%2 != 0 {
		return nil, 0, fmt.Errorf("raw PCM16 file has odd length")
	}
	return pcm16(raw), rawRate, nil
}

func pcm16(raw []byte) []int16 {
	samples := make([]int16, len(raw)/2)
	for i := range samples {
		samples[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
	}
	return samples
}

// parseWAV accepts only uncompressed PCM16 mono, the format arecord
// produces with -f S16_LE -c 1. Anything else is rejected rather than
// silently mis-decoded.
func parseWAV(raw []byte) ([]int16, int, error) {
	var rate int
	var data []byte
	for offset := 12; offset+8 <= len(raw); {
		chunkID := string(raw[offset : offset+4])
		chunkSize := int(binary.LittleEndian.Uint32(raw[offset+4:]))
		offset += 8
		if chunkSize < 0 || offset+chunkSize > len(raw) {
			return nil, 0, fmt.Errorf("truncated WAV chunk %q", chunkID)
		}
		chunk := raw[offset : offset+chunkSize]
		switch chunkID {
		case "fmt ":
			if len(chunk) < 16 {
				return nil, 0, fmt.Errorf("short WAV fmt chunk")
			}
			format := binary.LittleEndian.Uint16(chunk[0:])
			channels := binary.LittleEndian.Uint16(chunk[2:])
			rate = int(binary.LittleEndian.Uint32(chunk[4:]))
			bits := binary.LittleEndian.Uint16(chunk[14:])
			if format != 1 || channels != 1 || bits != 16 {
				return nil, 0, fmt.Errorf("WAV must be PCM16 mono (format=%d channels=%d bits=%d)", format, channels, bits)
			}
		case "data":
			data = chunk
		}
		offset += chunkSize
		if chunkSize%2 == 1 {
			offset++ // chunks are word-aligned
		}
	}
	if rate == 0 || len(data) == 0 || len(data)%2 != 0 {
		return nil, 0, fmt.Errorf("WAV missing fmt/data chunk or odd data length")
	}
	return pcm16(data), rate, nil
}
