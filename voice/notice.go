// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import "context"

// Notice tells the people in a call that the assistant is joining. Give returns nil only when the media server reported the
// playback finished with the state "done". Any other outcome is an error, and the assistant must not join.
//
// "done" is not proof that the notice was played to its end: a media server can report it also for a playback that somebody
// with the operator's access stopped. It is no proof that a person heard the notice.
type Notice interface {
	Give(ctx context.Context, language string) error
}
