package playground

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// This file holds what is said, and done, about a write that did not simply
// succeed where it was made.

// mayHaveArrived reports whether a write that failed for want of a connection
// could still have reached the server: not when the connection was never made,
// or when what failed was a token request or the read before the write.
func mayHaveArrived(err error) bool {
	if _, token := tokenServer(err); token {
		return false
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return false
	}
	var u *url.Error
	if errors.As(err, &u) && u.Op == "Get" {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{"connection refused", "no such host", "network is unreachable"} {
		if strings.Contains(msg, s) {
			return false
		}
	}
	return true
}

// writeError is what a form says about a write that failed: that the server is
// away and whether the write may still have happened, or else other.
func (m Model) writeError(err error, other string) string {
	if !isConnErr(err) {
		return other
	}
	if !mayHaveArrived(err) {
		return m.failReason(err)
	}
	return m.failReason(err) + ".\n\nThe write may or may not have arrived."
}
