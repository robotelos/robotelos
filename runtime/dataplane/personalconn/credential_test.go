// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package personalconn

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A credential is printed as part of whatever holds it, also from an unexported field, where fmt does not ask for String.
func TestACredentialNeverPrintsItsToken(t *testing.T) {
	c := Credential{ConnectionID: "c1", token: func() string { return "MARKER" }}
	if c.Token() != "MARKER" || (Credential{}).Token() != "" {
		t.Fatal("Token does not return the token")
	}
	holder := struct{ cred Credential }{c}
	encoded, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{c.String(), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c), fmt.Sprintf("%+v", holder), fmt.Sprintf("%#v", &holder), c.LogValue().String(), string(encoded)} {
		if strings.Contains(s, "MARKER") {
			t.Errorf("the token is in %q", s)
		}
	}
}
