// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"errors"
	"regexp"
)

// credentialPattern matches well-known token formats, private keys, bearer headers and passwords in URLs.
// It is a safety net against pasted logs, not a full secret scanner.
var credentialPattern = regexp.MustCompile(
	`\bgh[pousr]_[A-Za-z0-9]{36}` +
		`|\bgithub_pat_[A-Za-z0-9_]{36}` +
		`|\b(?:AKIA|ASIA)[A-Z0-9]{16}\b` +
		`|-----BEGIN [A-Z ]*PRIVATE KEY-----` +
		`|\bsk-[A-Za-z0-9_-]{32}` +
		`|(?i:\bbearer) +[A-Za-z0-9._~+/-]{24}` +
		`|://[^/\s:@"]+:[^/\s:@"]{9,}@`)

// refuseCredentials keeps a credential out of the public plan comment. The error does not repeat the text.
func refuseCredentials(text string) error {
	if credentialPattern.MatchString(text) {
		return errors.New("the plan change contains text that looks like a credential; the plan comment is public, so remove it and revoke the credential if it is real")
	}
	return nil
}
