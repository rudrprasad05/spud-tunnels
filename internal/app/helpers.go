package app

import (
	"github.com/spud/spudshell/internal/auth"
	"github.com/spud/spudshell/internal/node"
)

func newSessions(n *node.Node) *auth.Sessions { return auth.NewSessions(n.DB) }
func newLimiter(n *node.Node) *auth.Limiter   { return auth.NewLimiter(n.DB) }
