//go:build !darwin && !linux

package serve

import "os"

func renameExclusive(*os.File, string, string) error {
	return os.ErrInvalid
}
