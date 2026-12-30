//go:build !linux

package npu

func readWrite(path string) bool { return false }
