//go:build windows

package store

import (
	"errors"
	"syscall"
)

func processAlive(pid int) bool {
	const (
		PROCESS_QUERY_LIMITED_INFORMATION               = 0x1000 // Windows PROCESS_QUERY_LIMITED_INFORMATION access right.
		errorInvalidParameter             syscall.Errno = 87
		stillActive                       uint32        = 259
	)
	handle, err := syscall.OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return !errors.Is(err, errorInvalidParameter)
	}
	defer syscall.CloseHandle(handle)
	var exitCode uint32
	if err := syscall.GetExitCodeProcess(handle, &exitCode); err != nil {
		return true
	}
	// A process that exited with code 259 reads as alive, which keeps ownership safe.
	return exitCode == stillActive
}
