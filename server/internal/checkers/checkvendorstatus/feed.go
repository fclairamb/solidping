package checkvendorstatus

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

const (
	// feedWindow is how long an entry without a resolution word stays open.
	feedWindow = 24 * time.Hour
	// maxFeedEntries caps the entries read from a feed.
	maxFeedEntries = 50
	feedPageName   = "Feed"
)

var errNotFeed = errors.New("not an RSS or Atom feed")

// resolutionWords end an entry, whatever the case.
func resolutionWords() []string {
	return []string{"resolved", "completed", "mitigated", "restored", "closed"}
}

// feedLayouts are the date formats of RSS and Atom feeds in the wild.
func feedLayouts() []string {
	return []string{
		time.RFC3339, time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 02 Jan 2006 15:04:05 Z", "Mon, 2 Jan 2006 15:04:05 Z", "2006-01-02T15:04:05",
	}
}

type feedLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Text string `xml:",chardata"`
}

// feedEntry is an RSS <item> or an Atom <entry>.
type feedEntry struct {
	Title       string     `xml:"title"`
	Links       []feedLink `xml:"link"`
	Description string     `xml:"description"`
	Summary     string     `xml:"summary"`
	Content     string     `xml:"content"`
	PubDate     string     `xml:"pubDate"`
	Updated     string     `xml:"updated"`
	Published   string     `xml:"published"`
}

// link returns the entry's URL: the RSS text, or the Atom alternate href.
func (e *feedEntry) link() string {
	for i := range e.Links {
		link := &e.Links[i]

		if link.Rel != "" && link.Rel != "alternate" {
			continue
		}

		if link.Href != "" {
			return link.Href
		}

		if text := strings.TrimSpace(link.Text); text != "" {
			return text
		}
	}

	return ""
}

// date returns the entry's time, false when it has none that can be read.
func (e *feedEntry) date() (time.Time, string, bool) {
	for _, raw := range []string{e.Updated, e.PubDate, e.Published} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}

		for _, layout := range feedLayouts() {
			if parsed, err := time.Parse(layout, raw); err == nil {
				return parsed, raw, true
			}
		}
	}

	return time.Time{}, "", false
}

// resolved reports whether the title or the text of the entry says it is over.
func (e *feedEntry) resolved() bool {
	text := strings.ToLower(e.Title + " " + e.Description + " " + e.Summary + " " + e.Content)

	for _, word := range resolutionWords() {
		if strings.Contains(text, word) {
			return true
		}
	}

	return false
}

// passThrough lets a feed declare a non-UTF-8 charset: its markup is read as is.
func passThrough(_ string, input io.Reader) (io.Reader, error) {
	return input, nil
}

// parseFeed decodes an RSS 2.0 or Atom document: an entry newer than feedWindow
// and not resolved is an open problem (a warning, a feed cannot tell an outage
// from a notice).
func parseFeed(body []byte) (*summary, error) {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	decoder.CharsetReader = passThrough

	out := &summary{ProblemList: true, NoComponents: true}
	root, entries, now := "", 0, time.Now()

	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return nil, errNotFeed
		}

		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}

		if root == "" {
			root = start.Name.Local
			if root != "rss" && root != "feed" {
				return nil, errNotFeed
			}

			continue
		}

		switch start.Name.Local {
		case "title":
			var title string
			if err := decoder.DecodeElement(&title, &start); err == nil && out.Page.Name == "" {
				out.Page.Name = strings.TrimSpace(title)
			}
		case "item", "entry":
			if entries >= maxFeedEntries {
				return finishFeed(out, root)
			}

			entries++

			var entry feedEntry
			if err := decoder.DecodeElement(&entry, &start); err != nil {
				return nil, errNotFeed
			}

			addFeedEntry(out, &entry, now)
		}
	}

	return finishFeed(out, root)
}

func finishFeed(out *summary, root string) (*summary, error) {
	if root == "" {
		return nil, errNotFeed
	}

	if out.Page.Name == "" {
		out.Page.Name = feedPageName
	}

	return out, nil
}

func addFeedEntry(out *summary, entry *feedEntry, now time.Time) {
	published, raw, ok := entry.date()
	if !ok || now.Sub(published) > feedWindow || entry.resolved() {
		return
	}

	out.Problems = append(out.Problems, openProblem{
		Status: statusDegraded, Title: strings.TrimSpace(entry.Title), Link: entry.link(),
		Updated: raw, Matches: func(string) bool { return true },
	})
}

// fetchFeed reads the feed at the page URL itself.
func fetchFeed(ctx context.Context, client *checkhttp.HTTPChecker, root string) (*fetchOutcome, error) {
	return fetchDocument(ctx, client, root, config.FormatFeed, errNotFeed.Error(), parseFeed)
}
