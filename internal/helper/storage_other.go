//go:build !linux

package helper

import "fmt"

type storageState struct{}

func (s *Server) storageOp(Request) (any, error) {
	return nil, fmt.Errorf("%w: the storage map is supported on Linux only", ErrRefused)
}
