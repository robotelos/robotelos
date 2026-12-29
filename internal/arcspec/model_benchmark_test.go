// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"path/filepath"
	"testing"
)

func BenchmarkValidateModel(b *testing.B) {
	model, err := LoadModel(filepath.Join("..", "..", "architecture", "arc"))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if err := model.Validate(); err != nil {
			b.Fatal(err)
		}
	}
}
