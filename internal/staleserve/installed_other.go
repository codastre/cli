//go:build !darwin && !linux

package staleserve

import "time"

func InstalledAt(string) (time.Time, error) { return time.Time{}, errUnsupported }
