package httpclientpool

import (
	"errors"
	"net/url"
)

// RedactURLError strips the path, query and userinfo from the URL carried by
// a *url.Error, the error type (*http.Client).Do returns. Its Error() embeds
// the full request URL, and for a webhook, a Slack response_url or any URL
// whose path is a bearer token, that URL is the secret: once wrapped and
// logged, the token lands in the logs. The result keeps only scheme://host,
// and is still a *url.Error wrapping the same cause, so errors.Is
// (context.Canceled, a policy refusal...) and Timeout() keep working.
//
// Any other error is returned unchanged; nil stays nil.
func RedactURLError(err error) error {
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		return err
	}

	return &url.Error{Op: urlErr.Op, URL: redactedOrigin(urlErr.URL), Err: urlErr.Err}
}

// redactedOrigin returns scheme://host of raw, or a fixed placeholder when it
// does not parse: never the raw string.
func redactedOrigin(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "[redacted]"
	}

	return (&url.URL{Scheme: parsed.Scheme, Host: parsed.Host}).String()
}
