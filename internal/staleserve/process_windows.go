//go:build windows

package staleserve

func runPS() ([]byte, error) { return nil, errUnsupported }

func Stop([]Process) (int, error) { return 0, errUnsupported }
