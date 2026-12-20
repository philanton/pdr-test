//go:build !pdr_local

package localtestserver

import "context"

// Open cannot expose delivery in a normal build, regardless of runtime options.
func Open(ctx context.Context, options Options) (*Endpoint, error) { return nil, ErrDisabled }
