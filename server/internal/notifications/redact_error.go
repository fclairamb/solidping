package notifications

import (
	"errors"
	neturl "net/url"
	"strconv"
	"strings"
)

// CredentialURLMask is what replaces the part of a credential URL past its
// host, and the value of a credential header, when it is shown to a caller who
// may not read it.
const CredentialURLMask = "…"

// MaskCredentialURL keeps the scheme and the host of a URL and replaces the
// rest (path, query, fragment, user info) with CredentialURLMask, for example
// "https://hooks.slack.com/…". A chat webhook URL is a bearer credential: its
// path or query is the secret, its host is not. A value that does not parse as
// an absolute URL is masked whole.
func MaskCredentialURL(raw string) string {
	parsed, err := neturl.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return CredentialURLMask
	}

	return parsed.Scheme + "://" + parsed.Host + "/" + CredentialURLMask
}

// DeliveryErrorText is the text of a delivery error as it is stored on the
// notification row, which every org member can read. The HTTP client's
// *url.Error prints the full request URL, and the URL of a chat webhook is a
// credential, so every *url.Error in the chain has its URL masked by
// MaskCredentialURL: "Post https://hooks.slack.com/…: <inner error>". An error
// with no *url.Error is returned unchanged.
func DeliveryErrorText(err error) string {
	if err == nil {
		return ""
	}

	text := err.Error()

	for current := error(err); current != nil; {
		var urlErr *neturl.Error
		if !errors.As(current, &urlErr) {
			break
		}

		if urlErr.URL != "" {
			masked := MaskCredentialURL(urlErr.URL)
			text = strings.ReplaceAll(text, strconv.Quote(urlErr.URL), masked)
			text = strings.ReplaceAll(text, urlErr.URL, masked)
		}

		current = urlErr.Err
	}

	return text
}
