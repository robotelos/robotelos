// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol_test

import (
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

// The smallest headers that net/http recognises for each type.
var (
	jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0}
	png  = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	webp = []byte("RIFF\x24\x00\x00\x00WEBPVP8 ")
)

func TestOnlyAPhotoWhoseBytesSayWhatItClaimsIsAccepted(t *testing.T) {
	for _, tc := range []struct {
		name string
		part protocol.Part
		ok   bool
	}{
		{"jpeg", protocol.Part{Raw: jpeg, MediaType: "image/jpeg"}, true},
		{"png, upper case type", protocol.Part{Raw: png, MediaType: "IMAGE/PNG"}, true},
		{"jpeg with a parameter", protocol.Part{Raw: jpeg, MediaType: "image/jpeg; q=0.9"}, true},
		{"image/jpg is no type", protocol.Part{Raw: jpeg, MediaType: "image/jpg"}, false},
		{"webp", protocol.Part{Raw: webp, MediaType: "image/webp"}, true},
		{"png bytes claimed as jpeg", protocol.Part{Raw: png, MediaType: "image/jpeg"}, false},
		{"text claimed as jpeg", protocol.Part{Raw: []byte("hello, not a picture"), MediaType: "image/jpeg"}, false},
		{"gif", protocol.Part{Raw: []byte("GIF89a......"), MediaType: "image/gif"}, false},
		{"svg", protocol.Part{Raw: []byte("<svg></svg>"), MediaType: "image/svg+xml"}, false},
		{"an image by link", protocol.Part{URL: "https://example.com/a.jpg", MediaType: "image/jpeg"}, false},
		{"raw bytes of another type", protocol.Part{Raw: []byte("%PDF-1.7"), MediaType: "application/pdf"}, true},
		{"text", protocol.TextPart("hi"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := protocol.CheckPhoto(tc.part)
			if (err == nil) != tc.ok {
				t.Fatalf("CheckPhoto = %v, want ok=%v", err, tc.ok)
			}
		})
	}
	if !protocol.HasPhoto([]protocol.Part{protocol.TextPart("label"), {Raw: jpeg, MediaType: "image/jpeg"}}) {
		t.Fatal("a message with a photo part has no photo")
	}
	if protocol.HasPhoto([]protocol.Part{protocol.TextPart("label"), {Raw: []byte("%PDF"), MediaType: "application/pdf"}}) {
		t.Fatal("a document is taken for a photo")
	}
}
