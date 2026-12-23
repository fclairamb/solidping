// Package i18n localizes the text SolidPing renders on the server: emails
// first (spec 2026-10-21-01), in English, French, German, Spanish, Simplified
// Chinese, Russian, Polish, Japanese, Korean, Italian, Ukrainian and Portuguese
// (Brazil and Portugal), the same set as the dashboard.
//
// A Locale is a language plus a timezone. Its zero value is English in UTC,
// which is also what every unknown or unset preference falls back to. Strings
// live in embedded JSON catalogs (locales/<lang>/<namespace>.json), looked up
// by dotted key ("common.footer.unsubscribe"). Dates, durations and numbers are
// formatted by the Locale so that a template never prints an English month or
// a dot decimal separator to a French reader.
//
// The phase-B guide for adding strings is wiki/conventions/email-i18n.md.
package i18n

import (
	"errors"
	"strings"
	"sync"
	"time"
)

// Supported language codes. Portuguese ships as two regional variants; the
// other languages are single codes.
const (
	LangEnglish      = "en"
	LangFrench       = "fr"
	LangGerman       = "de"
	LangSpanish      = "es"
	LangChinese      = "zh"
	LangRussian      = "ru"
	LangPolish       = "pl"
	LangJapanese     = "ja"
	LangKorean       = "ko"
	LangItalian      = "it"
	LangUkrainian    = "uk"
	LangPortugueseBR = "pt-BR"
	LangPortuguesePT = "pt-PT"
)

// normalizeEntry is one row of the resolution table behind Normalize: a
// supported code, its primary language subtag, and whether it is the default
// region of that language (a bare or foreign-region tag resolves there).
// Portuguese is the only language with a regional split today; a third
// regional variant later is one more table row.
type normalizeEntry struct {
	code            string
	lang            string
	isDefaultRegion bool
}

// normalizeTable enumerates every supported code. Order does not matter.
//
//nolint:gochecknoglobals // constant resolution table; Go has no const slices.
var normalizeTable = []normalizeEntry{
	{LangEnglish, "en", false},
	{LangFrench, "fr", false},
	{LangGerman, "de", false},
	{LangSpanish, "es", false},
	{LangChinese, "zh", false},
	{LangRussian, "ru", false},
	{LangPolish, "pl", false},
	{LangJapanese, "ja", false},
	{LangKorean, "ko", false},
	{LangItalian, "it", false},
	{LangUkrainian, "uk", false},
	{LangPortugueseBR, "pt", false},
	{LangPortuguesePT, "pt", true},
}

// Supported lists every language a catalog exists for, English first. Same
// set as dash0 and status0.
func Supported() []string {
	return []string{
		LangEnglish, LangFrench, LangGerman, LangSpanish, LangChinese,
		LangRussian, LangPolish, LangJapanese, LangKorean, LangItalian, LangUkrainian, LangPortugueseBR,
		LangPortuguesePT,
	}
}

// Normalize maps a BCP 47 tag ("fr-FR", "pt_BR", " de ") to a supported
// language code, or "" when the language is not supported. Region-aware:
//
//   - an exact lang-REGION match wins ("pt-BR" stays "pt-BR");
//   - a script subtag and anything after it are dropped ("zh-Hans-TW" → "zh");
//   - a language with a default region resolves there ("pt", "pt-AO" → "pt-PT");
//   - otherwise only the primary subtag counts ("fr-CA" → "fr").
//
// Case-insensitive; "_" separates subtags like "-".
func Normalize(tag string) string {
	// Canonical form: trimmed, "-"-separated, lowercase language subtag,
	// uppercase region subtag.
	parts := strings.Split(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"), "-")
	for i, part := range parts {
		if i == 0 {
			parts[i] = strings.ToLower(part)
		} else {
			parts[i] = strings.ToUpper(part)
		}
	}

	// Drop a 4-letter script subtag and anything after it ("zh-Hans-CN" →
	// ["zh"]). Four letters cannot be a region.
	for i, part := range parts {
		if i > 0 && len(part) == 4 {
			parts = parts[:i]

			break
		}
	}

	// Exact lang-REGION match wins, whatever follows the region
	// ("pt-BR-u-nu-latn" stays "pt-BR").
	if len(parts) >= 2 {
		full := parts[0] + "-" + parts[1]
		for i := range normalizeTable {
			if normalizeTable[i].code == full {
				return normalizeTable[i].code
			}
		}
	}

	primary := parts[0]

	// A language with a default region resolves there (bare "pt" → "pt-PT").
	for i := range normalizeTable {
		if normalizeTable[i].isDefaultRegion && normalizeTable[i].lang == primary {
			return normalizeTable[i].code
		}
	}

	// Plain language match.
	for i := range normalizeTable {
		if normalizeTable[i].code == primary {
			return normalizeTable[i].code
		}
	}

	return ""
}

// ErrUnknownTimezone is returned by ParseTimezone for a name the tz database
// does not know, an empty name, or "Local" (the server's own zone, which says
// nothing about the reader).
var ErrUnknownTimezone = errors.New("unknown timezone")

// locationCache keeps loaded zones: time.LoadLocation reads the tz database on
// every call, and a mail run asks for the same few zones over and over.
//
//nolint:gochecknoglobals // process-wide memo of an immutable lookup.
var locationCache sync.Map

// ParseTimezone resolves an IANA zone name ("Europe/Paris").
func ParseTimezone(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "Local" {
		return nil, ErrUnknownTimezone
	}

	if cached, ok := locationCache.Load(name); ok {
		loc, _ := cached.(*time.Location)

		return loc, nil
	}

	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, errors.Join(ErrUnknownTimezone, err)
	}

	// LoadOrStore, not Store: two renders racing on a cold zone must end up
	// with the same *time.Location, the one the cache keeps.
	stored, _ := locationCache.LoadOrStore(name, loc)
	loc, _ = stored.(*time.Location)

	return loc, nil
}

// Locale is the language and timezone one message is rendered for. The zero
// value is English in UTC. Build one with New, never field by field.
type Locale struct {
	lang     string
	location *time.Location
	// now is the clock Date and Day compare against to decide whether the year
	// is worth printing. nil means time.Now; tests pin it with WithClock.
	now func() time.Time
	// cats replaces the embedded catalogs. nil in production; tests set it to
	// exercise keys the real catalogs do not have (plurals, markup).
	cats map[string]map[string]string
}

// Default is the locale used when nothing is known about the reader: English,
// UTC. It is the zero Locale.
//
//nolint:gochecknoglobals // a named zero value, never mutated.
var Default = Locale{}

// English is English in UTC, for the output other channels (Slack, Discord,
// SMS...) keep. Same value as Default, different intent: a producer shared
// with those channels keeps X() == XIn(i18n.English).
//
//nolint:gochecknoglobals // a named zero value, never mutated.
var English = Locale{}

// New builds a Locale from a stored preference. The language and the timezone
// fall back independently: an unsupported language gives English, an unknown
// or empty timezone gives UTC.
func New(locale, timezone string) Locale {
	out := Locale{lang: Normalize(locale)}

	if loc, err := ParseTimezone(timezone); err == nil {
		out.location = loc
	}

	return out
}

// Lang is the language code: "en", "fr", "de", "es", "zh", "ru", "pl", "ja", "ko", "it", "uk", "pt-BR" or "pt-PT".
func (l Locale) Lang() string {
	if l.lang == "" {
		return LangEnglish
	}

	return l.lang
}

// Location is the timezone dates are shown in.
func (l Locale) Location() *time.Location {
	if l.location == nil {
		return time.UTC
	}

	return l.location
}

// Timezone is the IANA name of Location ("UTC" when unset), the form a job
// config stores.
func (l Locale) Timezone() string {
	return l.Location().String()
}

// In returns a copy that shows dates in location (UTC when nil) instead of
// the reader's zone. Only for a calendar date anchored to a zone: an uptime
// report's month is the schedule's month, its day strip counts UTC days.
// Printing such a date in the reader's zone moves "Oct 1 00:00 Paris" to
// "September" in New York. An instant (when something happened) stays in the
// reader's zone.
func (l Locale) In(location *time.Location) Locale {
	l.location = location

	return l
}

// InZone is In for an IANA name. An unknown or empty name gives UTC, as in New.
func (l Locale) InZone(name string) Locale {
	location, err := ParseTimezone(name)
	if err != nil {
		location = nil
	}

	return l.In(location)
}

// WithClock returns a copy whose "current year" comes from now. Tests only.
func (l Locale) WithClock(now func() time.Time) Locale {
	l.now = now

	return l
}

func (l Locale) currentTime() time.Time {
	if l.now == nil {
		return time.Now()
	}

	return l.now()
}
