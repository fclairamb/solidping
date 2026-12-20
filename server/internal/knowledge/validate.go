// Package knowledge holds what the operators of an organization write about
// it, its check groups and its checks (spec 2026-12-11-11): the validation of
// that text, and the effective context an agent or a human on call reads.
package knowledge

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Limits of a knowledge entry.
const (
	// MaxContextBodyBytes is the size limit of a context body.
	MaxContextBodyBytes = 16 * 1024
	// MaxNoteBodyBytes is the size limit of a note body.
	MaxNoteBodyBytes = 2 * 1024
	// MaxRunbookBodyBytes is the size limit of a runbook body.
	MaxRunbookBodyBytes = 32 * 1024
	// MaxAgentNotesPerScopePerDay is how many notes AI agents write on one
	// scope in 24 hours (spec 2026-12-11-12).
	MaxAgentNotesPerScopePerDay = 20
	// MaxUnvalidatedAgentNotesPerScope is how many notes of AI agents wait
	// for a human on one scope before agents may write no more there.
	MaxUnvalidatedAgentNotesPerScope = 50
	// MaxNotesPerScope is how many notes one scope holds.
	MaxNotesPerScope = 200
	// MaxTitleLength is the size limit of a note or runbook title, in characters.
	MaxTitleLength = 200
	// MaxFieldLength is the size limit of one context field, in characters.
	MaxFieldLength = 500
)

// Context field names (decision Q3).
const (
	FieldOwner       = "owner"
	FieldAccess      = "access"
	FieldLogs        = "logs"
	FieldCriticality = "criticality"
)

// FieldNames lists the context fields in display order.
func FieldNames() []string {
	return []string{FieldOwner, FieldAccess, FieldLogs, FieldCriticality}
}

// criticalities are the accepted values of the criticality field.
func criticalities() []string {
	return []string{"low", "medium", "high", "critical"}
}

// ValidationError names the field a request got wrong.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Message
}

// ErrValidation is wrapped by every ValidationError, for errors.Is.
var ErrValidation = errors.New("invalid knowledge entry")

// Is makes errors.Is(err, ErrValidation) true for every ValidationError.
func (e *ValidationError) Is(target error) bool {
	return target == ErrValidation
}

func invalid(field, format string, args ...any) error {
	return &ValidationError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// secretPattern is a format that cannot be prose: a body holding one is refused.
type secretPattern struct {
	label string
	re    *regexp.Regexp
}

// secretPatterns are refused. Phrases such as "password: see the vault" are
// not: an honest sentence is never refused (see WarningPatterns).
//
//nolint:gochecknoglobals // Compiled once; effectively constant.
var secretPatterns = []secretPattern{
	{"a private key", regexp.MustCompile(`-----BEGIN ([A-Z0-9]+ )*PRIVATE KEY-----`)},
	{"a SolidPing token", regexp.MustCompile(`\b(pat|spe)_[A-Za-z0-9_-]{24,}`)},
	{"an AWS access key id", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"a Slack token", regexp.MustCompile(`\bxox[bpa]-[A-Za-z0-9-]+`)},
	{"a GitHub token", regexp.MustCompile(`\b(ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`)},
}

// warningPattern flags a line the editor warns about. The server never
// refuses it.
var warningPattern = regexp.MustCompile(`(?i)\b(password|token|secret)\s*[:=]`)

// FindSecret returns the 1-based line holding a refused secret format and what
// it looks like, or 0 when the text holds none.
func FindSecret(text string) (int, string) {
	for i, line := range strings.Split(text, "\n") {
		for _, pattern := range secretPatterns {
			if pattern.re.MatchString(line) {
				return i + 1, pattern.label
			}
		}
	}

	return 0, ""
}

// WarningLines returns the 1-based lines that look like they hold a secret
// ("password: ..."), which the editor warns about and the server accepts.
func WarningLines(text string) []int {
	var lines []int

	for i, line := range strings.Split(text, "\n") {
		if warningPattern.MatchString(line) {
			lines = append(lines, i+1)
		}
	}

	return lines
}

func checkSecret(field, text string) error {
	if line, label := FindSecret(text); line > 0 {
		return invalid(field, "line %d looks like %s: keep secrets in a vault and write where to find them", line, label)
	}

	return nil
}

// ValidateBody checks the size of a body and refuses the secret formats.
func ValidateBody(kind models.KnowledgeKind, body string) error {
	limit := MaxNoteBodyBytes

	switch kind {
	case models.KnowledgeKindContext:
		limit = MaxContextBodyBytes
	case models.KnowledgeKindRunbook:
		limit = MaxRunbookBodyBytes
	case models.KnowledgeKindNote:
	}

	if len(body) > limit {
		return invalid("body", "is %d bytes, the limit of a %s is %d", len(body), kind, limit)
	}

	return checkSecret("body", body)
}

// ValidateTitle checks a note or runbook title. A context has none.
func ValidateTitle(kind models.KnowledgeKind, title *string) error {
	if kind == models.KnowledgeKindContext {
		if title != nil && strings.TrimSpace(*title) != "" {
			return invalid("title", "a context has no title")
		}

		return nil
	}

	if title == nil || strings.TrimSpace(*title) == "" {
		return invalid("title", "a %s needs a title", kind)
	}

	if len([]rune(*title)) > MaxTitleLength {
		return invalid("title", "is longer than %d characters", MaxTitleLength)
	}

	return checkSecret("title", *title)
}

// NormalizeFields checks the context fields and returns them without the empty
// ones, or nil when none is set. A note has none.
func NormalizeFields(kind models.KnowledgeKind, fields map[string]any) (models.JSONMap, error) {
	if len(fields) == 0 {
		return nil, nil //nolint:nilnil // No field set is a valid, empty result.
	}

	if kind != models.KnowledgeKindContext {
		return nil, invalid("fields", "only a context has fields")
	}

	out := models.JSONMap{}

	for name, raw := range fields {
		if !isFieldName(name) {
			return nil, invalid("fields."+name, "unknown field, expected one of %s", strings.Join(FieldNames(), ", "))
		}

		if raw == nil {
			continue
		}

		value, isString := raw.(string)
		if !isString {
			return nil, invalid("fields."+name, "must be a string")
		}

		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}

		if len([]rune(value)) > MaxFieldLength {
			return nil, invalid("fields."+name, "is longer than %d characters", MaxFieldLength)
		}

		if name == FieldCriticality && !slices.Contains(criticalities(), value) {
			return nil, invalid("fields."+name, "must be one of %s", strings.Join(criticalities(), ", "))
		}

		if err := checkSecret("fields."+name, value); err != nil {
			return nil, err
		}

		out[name] = value
	}

	if len(out) == 0 {
		return nil, nil //nolint:nilnil // No field set is a valid, empty result.
	}

	return out, nil
}

func isFieldName(name string) bool {
	return slices.Contains(FieldNames(), name)
}

type orgEditorKey struct{}

// WithOrgEditor records whether the caller may write the organization's own
// knowledge (an admin). Group and check scopes follow teamaccess instead.
func WithOrgEditor(ctx context.Context, admin bool) context.Context {
	return context.WithValue(ctx, orgEditorKey{}, admin)
}

// IsOrgEditor reports whether the caller may write the organization's own
// knowledge. A context that never said so may not.
func IsOrgEditor(ctx context.Context) bool {
	admin, _ := ctx.Value(orgEditorKey{}).(bool)

	return admin
}

type agentKey struct{}

// WithAgent records that the caller is the service-account user of the AI
// agent integration integrationUID (spec 2026-12-11-12): it may write notes,
// and edit or archive only its own.
func WithAgent(ctx context.Context, integrationUID string) context.Context {
	return context.WithValue(ctx, agentKey{}, integrationUID)
}

// AgentFromContext returns the integration of the AI agent calling, "" for a
// person.
func AgentFromContext(ctx context.Context) string {
	uid, _ := ctx.Value(agentKey{}).(string)

	return uid
}
