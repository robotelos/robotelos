// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package observeingress

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

// MinSecret is the shortest secret accepted: 32 bytes, the size of the HMAC-SHA256 output.
const MinSecret = 32

// FileKeys reads the secrets of the sources from a file, as platform secrets reach a process (ADR 0005 decision 8), and reads it
// again when it changes, so that a rotated secret is used without a restart. The file is JSON:
//
//	{"sources": [{"source": "shop", "account": "acct_1", "secrets": ["...", "..."]}]}
//
// Two secrets for one pair are the old and the new one while a source rotates. A file that cannot be read or breaks the rules
// fails closed: no delivery is accepted until it is fixed.
type FileKeys struct {
	Path string

	mu      sync.Mutex
	modTime time.Time
	size    int64
	pairs   map[[2]string][][]byte
	err     error
}

type keysFile struct {
	Sources []struct {
		Source  string   `json:"source"`
		Account string   `json:"account"`
		Secrets []string `json:"secrets"`
	} `json:"sources"`
}

// Secrets implements Keys.
func (k *FileKeys) Secrets(source, account string) ([][]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	info, err := os.Stat(k.Path)
	if err != nil {
		return nil, fmt.Errorf("observeingress: the keys file: %w", err)
	}
	if k.pairs == nil && k.err == nil || !info.ModTime().Equal(k.modTime) || info.Size() != k.size {
		k.modTime, k.size = info.ModTime(), info.Size()
		k.pairs, k.err = parseKeys(k.Path)
	}
	if k.err != nil {
		return nil, k.err
	}
	return k.pairs[[2]string{source, account}], nil
}

func parseKeys(path string) (map[[2]string][][]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("observeingress: read the keys file: %w", err)
	}
	var f keysFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("observeingress: the keys file is not valid JSON: %w", err)
	}
	pairs := map[[2]string][][]byte{}
	for i, s := range f.Sources {
		if s.Source == "" || s.Account == "" || len(s.Secrets) == 0 {
			return nil, fmt.Errorf("observeingress: entry %d of the keys file needs a source, an account and a secret", i)
		}
		pair := [2]string{s.Source, s.Account}
		if _, twice := pairs[pair]; twice {
			return nil, fmt.Errorf("observeingress: the keys file names source %q and account %q twice", s.Source, s.Account)
		}
		for _, secret := range s.Secrets {
			if len(secret) < MinSecret {
				return nil, errors.New("observeingress: a secret of the keys file is shorter than 32 bytes")
			}
			pairs[pair] = append(pairs[pair], []byte(secret))
		}
	}
	return pairs, nil
}
