//go:build !linux

package helper

import "fmt"

func (s *Server) signalProcOS(SignalParams) (any, error) {
	return nil, fmt.Errorf("%w: ending processes is supported on Linux only", ErrRefused)
}
