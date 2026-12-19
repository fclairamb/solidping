package notifications

import (
	"errors"
	neturl "net/url"
	"regexp"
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

// credentialURLPattern matches an absolute URL (a scheme followed by "://")
// inside arbitrary error text. Only real "://" URLs are matched: a bare
// "scheme:" like "mailto:" or the "dial tcp 10.0.0.5:443" of a transport
// error is left untouched. The URL body stops at the characters Go's
// error strings quote with (whitespace, quotes, backtick) and at the
// delimiters of HTML and shell contexts, so the closing quote of a
// *url.Error (Post "https://…": dial tcp) is never swallowed.
var credentialURLPattern = regexp.MustCompile(
	`[A-Za-z][A-Za-z0-9+.\-]*://[^\s"'` + "`" + `<>\\^{}|]*`)

// trailingURLPunctuation is punctuation that may legally follow a URL in
// prose or an error message without belonging to it: "see https://x.y/a.",
// "(https://x.y/a)", "Post "https://x.y/a": dial tcp". It is stripped from
// the end of a match before masking and appended back afterwards, so it
// survives in the text.
const trailingURLPunctuation = ".,;:!?)"

// MaskCredentialURLsInText replaces every absolute URL in free-form error
// text with MaskCredentialURL of it: scheme and host kept, path, query,
// fragment and user info masked. It is the defense in depth for error text
// assembled outside DeliveryErrorText — a *url.Error embedded in a wrapper,
// an HTTP client error from a handler-level probe — which may still print
// the full credential URL. Text without an absolute URL is unchanged.
func MaskCredentialURLsInText(text string) string {
	if text == "" {
		return ""
	}

	return credentialURLPattern.ReplaceAllStringFunc(text, func(match string) string {
		trimmed := strings.TrimRight(match, trailingURLPunctuation)

		return MaskCredentialURL(trimmed) + match[len(trimmed):]
	})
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

	for current := err; current != nil; {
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
