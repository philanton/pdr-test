// Package localtestserver defines the separate private local-delivery listener.
// The ordinary build cannot enable it. Runtime owns serving and shutdown.
package localtestserver

import (
	"context"
	"errors"
	"net"
	"net/http"

	"github.com/philanton/pdr-test/internal/auth"
)

var ErrDisabled = errors.New("private test delivery requires the pdr_local build tag and explicit local-mode opt-in")

type mailbox interface {
	Latest(context.Context, string) (auth.Delivery, error)
}
type Options struct {
	Enabled bool
	Address string // Explicit numeric loopback address, e.g. 127.0.0.1:0.
	Mailbox mailbox
}
type Endpoint struct {
	Listener net.Listener
	Handler  http.Handler
}
