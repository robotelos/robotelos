// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build xphone_spike

package xphonespike

import (
	"errors"
	"fmt"
	"math"
)

const (
	sampleRate  = 8000
	frameLength = 160 // 20 ms of 8 kHz audio
	// toneAmplitude is the peak of a marker tone. A marker frame then measures about this level.
	toneAmplitude = 6000
	// presentLevel is the level from which a frame holds a marker; absentLevel is the level a frame without it
	// stays under. Every marker is a multiple of 50 Hz, so it has whole periods in a 20 ms frame and the other
	// markers measure close to zero in it.
	presentLevel = 1500
	absentLevel  = 600
	// markerRun is how many frames in a row must hold a marker: 200 ms, so a click is never a marker.
	markerRun = 10
)

// ErrMarkerMissing is the failure when the expected marker never held for a run of frames.
var ErrMarkerMissing = errors.New("marker missing")

// ErrWrongMarker is the failure when a marker that must be absent was heard.
var ErrWrongMarker = errors.New("wrong marker heard")

// Tone returns one 20 ms frame of a marker tone. The phase starts at zero in every frame; with whole periods per
// frame that is a continuous tone.
func Tone(hz int) []int16 {
	frame := make([]int16, frameLength)
	for i := range frame {
		frame[i] = int16(toneAmplitude * math.Sin(2*math.Pi*float64(hz*i)/sampleRate))
	}
	return frame
}

// Level is the amplitude of one frequency in a frame, by the Goertzel algorithm.
func Level(frame []int16, hz int) float64 {
	w := 2 * math.Pi * float64(hz) / sampleRate
	coefficient := 2 * math.Cos(w)
	var s1, s2 float64
	for _, sample := range frame {
		s0 := float64(sample) + coefficient*s1 - s2
		s2, s1 = s1, s0
	}
	power := s1*s1 + s2*s2 - coefficient*s1*s2
	return 2 * math.Sqrt(math.Max(power, 0)) / float64(len(frame))
}

// MarkerReport is what one run of frames held.
type MarkerReport struct {
	Frames  int         // frames looked at
	LongRun map[int]int // per marker the longest run of frames that held it
}

// Analyze measures each marker in frames of 160 samples. A frame holds a marker when the marker is at least at
// presentLevel; a frame of another length is skipped.
func Analyze(frames [][]int16, markers []int) MarkerReport {
	report := MarkerReport{LongRun: map[int]int{}}
	run := map[int]int{}
	for _, frame := range frames {
		if len(frame) != frameLength {
			continue
		}
		report.Frames++
		for _, hz := range markers {
			if Level(frame, hz) >= presentLevel {
				run[hz]++
				report.LongRun[hz] = max(report.LongRun[hz], run[hz])
			} else {
				run[hz] = 0
			}
		}
	}
	return report
}

// CheckMarker passes when present held for markerRun frames in a row and no absent marker held for even three
// frames in a row. It fails with ErrMarkerMissing or ErrWrongMarker.
func CheckMarker(frames [][]int16, present int, absent []int) error {
	report := Analyze(frames, append([]int{present}, absent...))
	for _, hz := range absent {
		if report.LongRun[hz] >= 3 {
			return fmt.Errorf("%w: %d Hz for %d frames (expected %d Hz) in %d frames", ErrWrongMarker, hz, report.LongRun[hz], present, report.Frames)
		}
	}
	if report.LongRun[present] < markerRun {
		return fmt.Errorf("%w: %d Hz held for at most %d of %d frames, needs %d", ErrMarkerMissing, present, report.LongRun[present], report.Frames, markerRun)
	}
	return nil
}
