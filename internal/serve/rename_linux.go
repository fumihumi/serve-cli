package serve

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameExclusive(parent *os.File, from string, target *os.File, to string) error {
	return unix.Renameat2(int(parent.Fd()), from, int(target.Fd()), to, unix.RENAME_NOREPLACE)
}
