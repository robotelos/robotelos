// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strings"
)

// The media types of a photo a person may share in a message (ADR 0057 decision 1). The bytes travel in Part.Raw, within the message
// limit; a client scales a larger photo down.
const (
	MediaJPEG = "image/jpeg"
	MediaPNG  = "image/png"
	MediaWebP = "image/webp"
)

// IsPhoto reports whether the part is a photo: raw bytes with an image media type. Whether it is a photo Robotelos accepts is CheckPhoto.
func (p Part) IsPhoto() bool {
	return len(p.Raw) > 0 && strings.HasPrefix(PhotoType(p), "image/")
}

// PhotoType is the media type of a part without its parameters, in lower case; the raw media type when it cannot be parsed.
func PhotoType(p Part) string {
	t, _, err := mime.ParseMediaType(p.MediaType)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(p.MediaType))
	}
	return t
}

// CheckPhoto refuses a part that claims an image media type and is not a JPEG, PNG or WebP image whose bytes say what it claims. A part
// that claims no image type is not checked. An image named by a URL is refused: nothing in Robotelos fetches it, so it could not be read.
// Parameters of the media type are ignored; "image/jpg", which is no registered type, is refused like any other.
func CheckPhoto(p Part) error {
	claimed := PhotoType(p)
	if !strings.HasPrefix(claimed, "image/") {
		return nil
	}
	if len(p.Raw) == 0 {
		return errors.New("an image is sent as raw bytes, not by link")
	}
	switch claimed {
	case MediaJPEG, MediaPNG, MediaWebP:
	default:
		return fmt.Errorf("an image is a JPEG, PNG or WebP picture, not %s", claimed)
	}
	if sniffed := http.DetectContentType(p.Raw); sniffed != claimed {
		return fmt.Errorf("the bytes of the image are not %s", claimed)
	}
	return nil
}

// HasPhoto reports whether any part of a message is a photo.
func HasPhoto(parts []Part) bool {
	for _, p := range parts {
		if p.IsPhoto() {
			return true
		}
	}
	return false
}
