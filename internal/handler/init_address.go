package handler

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"
	// maxHost is the length of the longest name in the domain name system.
	maxHost = 253
)

// The reasons to ask for the address again. None of them repeats the address: it can be a token in the wrong place.
var (
	errNoAddress       = errors.New("this is not the address of a website")
	errAddressQuery    = errors.New("leave out what follows the \"?\" or the \"#\"")
	errAddressUserInfo = errors.New("leave out the user name and the password, which would end up in the config file")
)

// normalAddress returns the address of Firefly III in the text that the user has copied from the browser.
func normalAddress(text string) (string, error) {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, "://") {
		text = schemeHTTPS + "://" + text
	}
	u, err := url.Parse(text)
	switch {
	case err != nil, u.Scheme != schemeHTTP && u.Scheme != schemeHTTPS, u.Hostname() == "", len(u.Hostname()) > maxHost:
		return "", errNoAddress
	case u.User != nil:
		return "", errAddressUserInfo
	case strings.ContainsAny(text, "?#"):
		return "", errAddressQuery
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	host := u.Host
	if !strings.Contains(host, "%") { // which begins the zone of an IPv6 address, a name with small and capital letters
		host = strings.ToLower(host)
	}

	return (&url.URL{Scheme: u.Scheme, Host: host}).String() + path, nil
}

// isUnencrypted tells whether others in the network could read what is sent to address.
func isUnencrypted(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != schemeHTTP {
		return false
	}
	ip := net.ParseIP(u.Hostname())

	return u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback())
}
