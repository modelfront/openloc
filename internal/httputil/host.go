package httputil

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// HostOrigin is BASE_URL's scheme and port on host. Empty when there is no
// host or BASE_URL does not parse.
func HostOrigin(baseURL, host string) string {
	if host == "" {
		return ""
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	h := strings.ToLower(host)
	if port := u.Port(); port != "" {
		h = net.JoinHostPort(h, port)
	}
	return u.Scheme + "://" + h
}

// RequestHost is the request's host without the port, lowercased.
func RequestHost(r *http.Request) string {
	h := r.Host
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(h)
}
