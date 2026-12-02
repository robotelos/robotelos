// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accounts

import (
	"errors"
	"strings"
	"testing"
)

func TestValidatePictureURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		url     string
		wantErr error
	}{
		{name: "empty", url: "", wantErr: nil},
		{name: "https", url: "https://cdn.example.test/a.png", wantErr: nil},
		{name: "http", url: "http://cdn.example.test/a.png", wantErr: ErrInvalidPictureURL},
		{name: "data", url: "data:image/png;base64,abc", wantErr: ErrInvalidPictureURL},
		{name: "too long", url: "https://example.test/" + strings.Repeat("a", 1000), wantErr: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validatePictureURL(tc.url)
			if tc.name == "too long" {
				if err == nil {
					t.Fatal("expected length error")
				}
				return
			}
			switch {
			case tc.wantErr == nil && err != nil:
				t.Fatalf("validatePictureURL() = %v, want nil", err)
			case tc.wantErr != nil && !errors.Is(err, tc.wantErr):
				t.Fatalf("validatePictureURL() = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
