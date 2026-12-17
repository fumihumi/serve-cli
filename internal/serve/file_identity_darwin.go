package serve

import "syscall"

func inodeBirth(stat *syscall.Stat_t) int64 {
	return stat.Birthtimespec.Nano()
}
