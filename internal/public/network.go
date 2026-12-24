package public

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// homeBits is the part of an IPv6 address a visitor cannot change at will:
// a provider gives every home and server a network of this size.
const homeBits = 64

// network is where a request comes from, as the limits count it. Behind our
// own proxies it is the last address in X-Forwarded-For that is not one of
// them: whatever stands before it was written by the visitor.
func network(r *http.Request, proxies []netip.Prefix) string {
	own := func(a netip.Addr) bool {
		return slices.ContainsFunc(proxies, func(p netip.Prefix) bool { return p.Contains(a) })
	}
	at, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return "unknown"
	}
	from := at.Addr().Unmap()
	if own(from) {
		chain := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		for _, s := range slices.Backward(chain) {
			a, err := netip.ParseAddr(strings.TrimSpace(s))
			if err != nil {
				break
			}
			if from = a.Unmap(); !own(from) {
				break
			}
		}
	}
	if from.Is4() {
		return from.String()
	}
	return netip.PrefixFrom(from.WithZone(""), homeBits).Masked().String()
}
