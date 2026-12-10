//go:build linux

package helper

import "syscall"

func peerCred(fd int) (uint32, error) {
	uc, err := syscall.GetsockoptUcred(fd, syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	if err != nil {
		return 0, err
	}
	return uc.Uid, nil
}
