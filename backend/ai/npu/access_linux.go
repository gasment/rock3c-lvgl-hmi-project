package npu

import "golang.org/x/sys/unix"

func readWrite(path string) bool {
	return unix.Access(path, unix.R_OK|unix.W_OK) == nil
}
