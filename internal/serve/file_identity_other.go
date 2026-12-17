//go:build !darwin

package serve

import "syscall"

func inodeBirth(_ *syscall.Stat_t) int64 { return 0 }
