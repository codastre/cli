//go:build unix

package staleserve

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
)

func runPS() ([]byte, error) {
	return exec.Command("ps", "-A", "-o", "pid=,uid=,etime=,args=").Output()
}

func Stop(processes []Process) (stopped int, err error) {
	var failures []error
	for _, proc := range processes {
		killErr := syscall.Kill(proc.PID, syscall.SIGTERM)
		if killErr != nil && !errors.Is(killErr, syscall.ESRCH) {
			failures = append(failures, fmt.Errorf("pid %d: %w", proc.PID, killErr))
			continue
		}
		stopped++
	}
	return stopped, errors.Join(failures...)
}
