// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"sort"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

type taskplannerWatch = taskplanner.Watch

func sortStrings(s []string) { sort.Strings(s) }

const watchMissSkip = taskplanner.WatchMissSkip
