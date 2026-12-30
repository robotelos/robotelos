// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command notice-tone writes the test tone that the CI mixer lab installs as the notice sound: a 400 Hz sine as raw 8 kHz
// signed 16-bit little endian audio, which Asterisk reads as ".sln".
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
)

const (
	rate    = 8000
	seconds = 5 // long enough for the lab to stop or lose it while it plays
	hz      = 400
	// level is about that of the marker tones of the people in voice/mediatest.
	level = 1400
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "notice-tone:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		return errors.New("give the path of the file to write")
	}
	audio := make([]byte, 0, 2*rate*seconds)
	for i := range rate * seconds {
		sample := int16(math.Round(level * math.Sin(2*math.Pi*hz*float64(i)/rate)))
		audio = binary.LittleEndian.AppendUint16(audio, uint16(sample))
	}
	if err := os.WriteFile(args[0], audio, 0o600); err != nil {
		return fmt.Errorf("write the tone: %w", err)
	}
	return nil
}
