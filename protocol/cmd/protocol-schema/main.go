// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command protocol-schema writes the JSON Schema of the RoboCoP version 1 wire
// types, generated from the Go types in package protocol.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/robotelos/robotelos/protocol/schema"
)

func main() {
	out := flag.String("out", "protocol/schema/robotelos-protocol-v1.schema.json", "file to write")
	flag.Parse()
	b, err := schema.Generate()
	if err != nil {
		fmt.Fprintln(os.Stderr, "protocol-schema:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "protocol-schema:", err)
		os.Exit(1)
	}
	fmt.Println("wrote", *out)
}
