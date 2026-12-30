//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

// Our server is killed and started again while the phone rings. Nobody judges yet what the core makes of that.
func placeRestartCall(g *runningGroup) {
	g.run("call-as-restarted-while-ringing", func(c caseRun) error {
		first, err := live.startServer(c.ctx, serverHost)
		if err != nil {
			return err
		}
		defer first.kill()
		running, err := live.startCall(c.ctx, c.id, live.subscribers["originating"], live.subscribers["bypass"], answersLate)
		if err != nil {
			return err
		}
		defer running.kill()
		// The caller must have the 180 too. Then the first process has done its part, and no answer is on its way.
		err = waitUntil("the phone did not ring", 10*time.Second, func() (bool, error) {
			placed, err := running.soFar()
			return placed.ringing(), err
		})
		if err != nil {
			placed, _ := running.soFar() // it says what the phones received until now
			return fmt.Errorf("%w (%v)", err, placed)
		}
		second, seen, err := first.restart(c.ctx)
		if err != nil {
			return err
		}
		defer second.kill()

		// The phone answers 8 seconds after its 180. A call that fails then is no error here, because nobody judges it.
		phonesFailed := running.end()
		placed, err := running.soFar()
		if err != nil {
			return errors.Join(err, phonesFailed)
		}
		if seen.second, err = settledCounters(c.ctx, readCounters); err != nil {
			return err
		}
		evidence := "The first process:\n" + describeCounters(nil, seen.first) + "The second process:\n" + describeCounters(nil, seen.second)
		if err := errors.Join(second.stop(), os.WriteFile(live.file(c.id+"-counters.txt"), []byte(evidence), 0o644)); err != nil {
			return err
		}
		if err := seen.whileRinging(placed); err != nil {
			return errors.Join(err, phonesFailed)
		}
		c.log("OPEN, neither passed nor failed: %s", seen.outcome(placed))
		if phonesFailed != nil {
			c.log("The phones did not play their parts to the end: %v", phonesFailed)
		}
		return nil
	})
}

// restart kills the server and starts it again. The caller ends the new one.
func (s *server) restart(ctx context.Context) (*server, restart, error) {
	seen := restart{firstPID: s.cmd.Process.Pid}
	var err error
	if seen.first, err = settledCounters(ctx, readCounters); err != nil {
		return nil, seen, err
	}
	seen.killed = time.Now()
	s.kill()
	second, err := live.startServer(ctx, serverHost)
	if err != nil {
		return nil, seen, err
	}
	seen.ready, seen.secondPID = time.Now(), second.cmd.Process.Pid
	return second, seen, nil
}
