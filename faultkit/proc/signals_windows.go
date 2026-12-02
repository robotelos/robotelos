//go:build windows

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package proc

// Stop is not available on Windows.
func (w *Worker) Stop() error { return ErrUnsupported }

// Continue is not available on Windows.
func (w *Worker) Continue() error { return ErrUnsupported }
