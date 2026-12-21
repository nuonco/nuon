// Package registryclient picks the HTTP client used for OCI registry requests.
package registryclient

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"

	"oras.land/oras-go/v2/registry/remote/retry"

	"github.com/nuonco/nuon/pkg/publicnet"
)

// publicOnly dials only public addresses. The dial runs for every connection,
// so it also covers redirects and the token realm a registry names in its
// WWW-Authenticate header. Proxy environment variables are ignored: a proxy
// would make the connection on our behalf and skip that check.
var publicOnly = newClient(publicnet.DialContext(newDialer()))

var managed sync.Map

func newDialer() *net.Dialer {
	return &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
}

func newClient(dial func(ctx context.Context, network, address string) (net.Conn, error)) *http.Client {
	return &http.Client{
		Transport: retry.NewTransport(&http.Transport{
			DialContext:           dial,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
		}),
	}
}

// For returns the client registry requests made under ctx should use. Registry
// hosts on the control plane come from app config, so a context marked with
// publicnet.WithPublicOnly gets a client that refuses loopback, private,
// link-local and metadata addresses. The runner reaches private registries in
// the customer's network and keeps the default client.
func For(ctx context.Context) *http.Client {
	if publicnet.PublicOnly(ctx) {
		return publicOnly
	}
	return retry.DefaultClient
}

type managedHostKey struct{}

// WithManagedHost sets host, the control plane's own plain-HTTP registry, as the
// one private address ForManaged may dial under ctx.
func WithManagedHost(ctx context.Context, host string) context.Context {
	if host == "" {
		return ctx
	}
	return context.WithValue(ctx, managedHostKey{}, plainHTTPAddress(host))
}

// ForManaged is For with one exception: host may be at a private address if it
// is the host set with WithManagedHost. Every other host, including redirects,
// must still be public.
func ForManaged(ctx context.Context, host string) *http.Client {
	if !publicnet.PublicOnly(ctx) {
		return retry.DefaultClient
	}
	allowed, _ := ctx.Value(managedHostKey{}).(string)
	if allowed == "" || plainHTTPAddress(host) != allowed {
		return publicOnly
	}
	if client, ok := managed.Load(allowed); ok {
		return client.(*http.Client)
	}

	direct, public := newDialer(), publicnet.DialContext(newDialer())
	client, _ := managed.LoadOrStore(allowed, newClient(func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == allowed {
			return direct.DialContext(ctx, network, address)
		}
		return public(ctx, network, address)
	}))
	return client.(*http.Client)
}

func plainHTTPAddress(host string) string {
	if _, _, err := net.SplitHostPort(host); err == nil {
		return host
	}
	return net.JoinHostPort(host, "80")
}
