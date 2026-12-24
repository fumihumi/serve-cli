//go:build !darwin && !linux

package serve

import "os"

func renameExclusive(*os.File, string, *os.File, string) error {
	return os.ErrInvalid
}
