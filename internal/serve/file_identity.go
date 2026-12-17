package serve

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

type fileIdentity struct {
	Device uint64
	Inode  uint64
	Birth  int64
}

func identifyFile(info os.FileInfo) (fileIdentity, bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileIdentity{}, false
	}
	return fileIdentity{uint64(stat.Dev), uint64(stat.Ino), inodeBirth(stat)}, true
}

func sourceStamp(info os.FileInfo) string {
	id, _ := identifyFile(info)
	return fmt.Sprintf("%x-%x-%x-%x-%x", id.Device, id.Inode, id.Birth, info.ModTime().UnixNano(), info.Size())
}

func probeSource(root *os.Root, name string) string {
	if !fs.ValidPath(name) {
		return ""
	}
	info, err := root.Stat(name)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return sourceStamp(info)
}
