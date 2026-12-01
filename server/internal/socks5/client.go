// Package socks5 is a small SOCKS5 client (RFC 1928, with RFC 1929
// username/password authentication) split into its protocol steps.
//
// golang.org/x/net/proxy.SOCKS5 does the same work in one opaque call: it
// cannot time the greeting and the CONNECT separately, and it flattens the
// proxy's reply code into a string. Both matter here. The `socks5` check
// reports each step's duration and names the step that failed with its reply
// code, and the tunnel hop has to tell "the proxy refused to forward" (a
// tunnel failure) from "the proxy tried and the target refused" (the target
// being down) — exactly the distinction the SSH tunnel draws on its channel
// rejection reasons.
//
// Hostnames are sent to the proxy unresolved (ATYP domain name): the proxy
// resolves them on its side, which is the point of reaching a private network
// through it.
package socks5

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
)

// Protocol constants (RFC 1928 / RFC 1929).
const (
	version5         = 0x05
	authVersion      = 0x01
	methodNoAuth     = 0x00
	methodUserPass   = 0x02
	methodNoneUsable = 0xFF
	cmdConnect       = 0x01
	atypIPv4         = 0x01
	atypDomain       = 0x03
	atypIPv6         = 0x04
	maxFieldLen      = 255
	ipv4Len          = 4
	ipv6Len          = 16
	portLen          = 2
)

// DefaultPort is the IANA port of a SOCKS proxy.
const DefaultPort = 1080

// Errors returned by the greeting / authentication step.
var (
	// ErrBadVersion means the peer did not answer as a SOCKS5 server.
	ErrBadVersion = errors.New("socks5: the server did not answer as a SOCKS5 proxy")
	// ErrNoAcceptableMethod means the proxy accepted none of the offered
	// authentication methods (typically: it wants a username and none is set).
	ErrNoAcceptableMethod = errors.New("socks5: the proxy accepts none of the offered authentication methods")
	// ErrAuthFailed means the proxy rejected the username/password.
	ErrAuthFailed = errors.New("socks5: authentication failed")
	// ErrCredentialTooLong means a username or password exceeds 255 bytes.
	ErrCredentialTooLong = errors.New("socks5: username and password must be at most 255 bytes")
	// ErrBadReply means the proxy's CONNECT reply is malformed.
	ErrBadReply = errors.New("socks5: malformed CONNECT reply")
	// ErrBadAddress means the CONNECT target is not a valid host:port.
	ErrBadAddress = errors.New("socks5: invalid target address")
)

// ReplyCode is the REP field of a CONNECT reply.
type ReplyCode byte

// Reply codes (RFC 1928 §6).
const (
	ReplySucceeded               ReplyCode = 0x00
	ReplyGeneralFailure          ReplyCode = 0x01
	ReplyNotAllowed              ReplyCode = 0x02
	ReplyNetworkUnreachable      ReplyCode = 0x03
	ReplyHostUnreachable         ReplyCode = 0x04
	ReplyConnectionRefused       ReplyCode = 0x05
	ReplyTTLExpired              ReplyCode = 0x06
	ReplyCommandNotSupported     ReplyCode = 0x07
	ReplyAddressTypeNotSupported ReplyCode = 0x08
)

// String renders the RFC's name of the code.
func (c ReplyCode) String() string {
	switch c {
	case ReplySucceeded:
		return "succeeded"
	case ReplyGeneralFailure:
		return "general SOCKS server failure"
	case ReplyNotAllowed:
		return "connection not allowed by ruleset"
	case ReplyNetworkUnreachable:
		return "network unreachable"
	case ReplyHostUnreachable:
		return "host unreachable"
	case ReplyConnectionRefused:
		return "connection refused"
	case ReplyTTLExpired:
		return "TTL expired"
	case ReplyCommandNotSupported:
		return "command not supported"
	case ReplyAddressTypeNotSupported:
		return "address type not supported"
	default:
		return "unknown reply"
	}
}

// TargetFailure reports whether the proxy tried to reach the target and the
// TARGET failed (unreachable, refused, TTL expired). Any other code means the
// proxy itself would not forward: a tunnel failure.
func (c ReplyCode) TargetFailure() bool {
	return c == ReplyNetworkUnreachable || c == ReplyHostUnreachable ||
		c == ReplyConnectionRefused || c == ReplyTTLExpired
}

// ReplyError is a CONNECT the proxy answered with a non-success code.
type ReplyError struct {
	Code ReplyCode
}

func (e *ReplyError) Error() string {
	return fmt.Sprintf("socks5: CONNECT failed: %s (reply code %d)", e.Code, byte(e.Code))
}

// Negotiate runs the method selection and, when the proxy picks it, the
// username/password sub-negotiation. With an empty username only "no
// authentication" is offered.
func Negotiate(conn io.ReadWriter, username, password string) error {
	if len(username) > maxFieldLen || len(password) > maxFieldLen {
		return ErrCredentialTooLong
	}

	methods := []byte{methodNoAuth}
	if username != "" {
		methods = []byte{methodNoAuth, methodUserPass}
	}

	greeting := append([]byte{version5, byte(len(methods))}, methods...)
	if _, err := conn.Write(greeting); err != nil {
		return fmt.Errorf("socks5: write greeting: %w", err)
	}

	reply := make([]byte, 2)
	if _, err := io.ReadFull(conn, reply); err != nil {
		return fmt.Errorf("socks5: read greeting reply: %w", err)
	}

	if reply[0] != version5 {
		return ErrBadVersion
	}

	switch reply[1] {
	case methodNoAuth:
		return nil
	case methodUserPass:
		if username == "" {
			return ErrNoAcceptableMethod
		}

		return authenticate(conn, username, password)
	default:
		return ErrNoAcceptableMethod
	}
}

func authenticate(conn io.ReadWriter, username, password string) error {
	req := make([]byte, 0, 3+len(username)+len(password))
	req = append(req, authVersion, byte(len(username)))
	req = append(req, username...)
	req = append(req, byte(len(password)))
	req = append(req, password...)

	if _, err := conn.Write(req); err != nil {
		return fmt.Errorf("socks5: write credentials: %w", err)
	}

	reply := make([]byte, 2)
	if _, err := io.ReadFull(conn, reply); err != nil {
		return fmt.Errorf("socks5: read authentication reply: %w", err)
	}

	if reply[1] != 0x00 {
		return ErrAuthFailed
	}

	return nil
}

// Connect asks the proxy to open a TCP connection to addr ("host:port"). A
// hostname is sent unresolved; the proxy resolves it. A non-success reply is a
// *ReplyError.
func Connect(conn io.ReadWriter, addr string) error {
	req, err := connectRequest(addr)
	if err != nil {
		return err
	}

	if _, err := conn.Write(req); err != nil {
		return fmt.Errorf("socks5: write CONNECT: %w", err)
	}

	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil {
		return fmt.Errorf("socks5: read CONNECT reply: %w", err)
	}

	if head[0] != version5 {
		return ErrBadVersion
	}

	if code := ReplyCode(head[1]); code != ReplySucceeded {
		return &ReplyError{Code: code}
	}

	// Drain the bound address so the stream starts at the target's first byte.
	return discardBoundAddr(conn, head[3])
}

func connectRequest(addr string) ([]byte, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadAddress, err)
	}

	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("%w: port %q", ErrBadAddress, portStr)
	}

	req := []byte{version5, cmdConnect, 0x00}

	switch ip := net.ParseIP(host); {
	case ip != nil && ip.To4() != nil:
		req = append(req, atypIPv4)
		req = append(req, ip.To4()...)
	case ip != nil:
		req = append(req, atypIPv6)
		req = append(req, ip.To16()...)
	default:
		if host == "" || len(host) > maxFieldLen {
			return nil, fmt.Errorf("%w: host %q", ErrBadAddress, host)
		}

		req = append(req, atypDomain, byte(len(host)))
		req = append(req, host...)
	}

	return append(req, byte(port>>8), byte(port)), nil
}

func discardBoundAddr(conn io.Reader, atyp byte) error {
	var length int

	switch atyp {
	case atypIPv4:
		length = ipv4Len
	case atypIPv6:
		length = ipv6Len
	case atypDomain:
		size := make([]byte, 1)
		if _, err := io.ReadFull(conn, size); err != nil {
			return fmt.Errorf("socks5: read CONNECT reply: %w", err)
		}

		length = int(size[0])
	default:
		return fmt.Errorf("%w: unknown address type %d", ErrBadReply, atyp)
	}

	if _, err := io.ReadFull(conn, make([]byte, length+portLen)); err != nil {
		return fmt.Errorf("socks5: read CONNECT reply: %w", err)
	}

	return nil
}
