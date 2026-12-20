//go:build pdr_local

package localtestserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/philanton/pdr-test/internal/auth/localmail"
)

// Open creates only a private loopback listener and its bound handler. It never
// starts a server or registers anything with the public router. The caller owns
// Listener.Close, http.Server.Serve and shutdown in the runtime ticket.
func Open(ctx context.Context, options Options) (*Endpoint, error) {
	if !options.Enabled {
		return nil, ErrDisabled
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if options.Mailbox == nil {
		return nil, fmt.Errorf("local mailbox: supply the delivered-code mailbox")
	}
	host, _, err := net.SplitHostPort(options.Address)
	if err != nil {
		return nil, fmt.Errorf("local listener: supply a numeric loopback host and port")
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.IsLoopback() || ip.Zone() != "" {
		return nil, fmt.Errorf("local listener: only a numeric loopback address is allowed")
	}
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", options.Address)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		_ = listener.Close()
		return nil, err
	}
	bound := listener.Addr().(*net.TCPAddr)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_local/email-code", func(w http.ResponseWriter, r *http.Request) {
		values, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(values["email"]) != 1 {
			respond(w, 400, map[string]string{"message": "Supply one test recipient."})
			return
		}
		email := strings.ToLower(strings.TrimSpace(values.Get("email")))
		address, err := mail.ParseAddress(email)
		if err != nil || address.Address != email || address.Name != "" {
			respond(w, 400, map[string]string{"message": "Supply an email address without a display name."})
			return
		}
		delivery, err := options.Mailbox.Latest(r.Context(), email)
		if errors.Is(err, localmail.ErrNotFound) {
			respond(w, 404, map[string]string{"message": "No unexpired delivery."})
			return
		}
		if err != nil {
			respond(w, 503, map[string]string{"message": "Mailbox unavailable."})
			return
		}
		respond(w, 200, struct {
			Email       string    `json:"email"`
			ChallengeID string    `json:"challenge_id"`
			Code        string    `json:"code"`
			ExpiresAt   time.Time `json:"expires_at"`
		}{delivery.Email, delivery.ChallengeID, delivery.Code(), delivery.ExpiresAt.UTC()})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 404, map[string]string{"message": "Not found."})
	})
	private := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		peerHost, _, err := net.SplitHostPort(r.RemoteAddr)
		peer, parseErr := netip.ParseAddr(peerHost)
		local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
		// Check the actual socket, not proxy-supplied Host/forwarding headers.
		// Mounting this handler on another (even loopback) listener fails closed.
		if err != nil || parseErr != nil || !peer.IsLoopback() || !ok || local.Port != bound.Port || !local.IP.Equal(bound.IP) || r.Header.Get("Origin") != "" {
			respond(w, 403, map[string]string{"message": "Private local listener only."})
			return
		}
		mux.ServeHTTP(w, r)
	})
	return &Endpoint{Listener: listener, Handler: private}, nil
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
