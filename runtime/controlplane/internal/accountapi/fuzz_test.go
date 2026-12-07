// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accountapi

import (
	"testing"

	"buf.build/go/protovalidate"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// FuzzUpdatePersonalAccountRequest: protovalidate must never panic on arbitrary
// optional profile fields. Field rules are pinned by constraints_test.go.
func FuzzDeletePersonalAccountRequest(f *testing.F) {
	f.Add("alex@example.test")
	v, err := protovalidate.New()
	if err != nil {
		f.Fatalf("create validator: %v", err)
	}
	f.Fuzz(func(_ *testing.T, confirm string) {
		request := &controlplanev1.DeletePersonalAccountRequest{ConfirmEmail: confirm}
		_ = v.Validate(request)
	})
}

func FuzzUpdatePersonalAccountRequest(f *testing.F) {
	f.Add("x", "Alex", "x", "https://cdn.example.test/a.png")
	f.Add("", "", "x", "p")
	v, err := protovalidate.New()
	if err != nil {
		f.Fatalf("create validator: %v", err)
	}
	f.Fuzz(func(_ *testing.T, setName, name, setPicture, picture string) {
		request := &controlplanev1.UpdatePersonalAccountRequest{}
		if setName != "" {
			request.Name = &name
		}
		if setPicture != "" {
			request.PictureUrl = &picture
		}
		if request.Name == nil && request.PictureUrl == nil {
			return
		}
		_ = v.Validate(request)
	})
}
