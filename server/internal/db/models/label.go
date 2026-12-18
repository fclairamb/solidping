package models

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
)

// LabelKeyPatternSource is THE label key rule, spelled once. It is what the
// Postgres `labels_key_check` CHECK has always enforced and what the dashboard
// enforces on authoring (web/dash0 label-shared.ts KEY_REGEX): lowercase,
// starts with a letter, 3-51 characters, letters/digits/hyphens only.
//
// Before spec 2026-09-10-01 there were three different rules — this one, a
// laxer import/document regex that accepted 1-2 char keys, leading digits and
// dots, and a SQLite CHECK that accepted anything up to 50 characters. A
// document that passed the import validator could therefore be refused by
// Postgres at write time, with a raw SQLSTATE for a message. There is now one
// rule, checked in Go before any write, and mirrored by both backends' CHECK.
const LabelKeyPatternSource = `^[a-z][a-z0-9-]{2,50}$`

// LabelKeyPattern is the compiled LabelKeyPatternSource.
var LabelKeyPattern = regexp.MustCompile(LabelKeyPatternSource)

// LabelValueMaxLen caps a label value, matching the `labels.value` CHECK on
// both backends and the dashboard's VALUE_MAX.
const LabelValueMaxLen = 200

// labelKeyRuleHint is the human half of the key error: the regex alone tells a
// user nothing about WHY "os" or "k8s.cluster" was refused.
const labelKeyRuleHint = "(lowercase, starts with a letter, 3-51 chars, letters/digits/hyphens)"

// Label validation errors. The API layer maps both onto VALIDATION_ERROR, and
// import reports them per item — neither may ever reach a caller as a driver
// error.
var (
	// ErrLabelKeyInvalid is returned for a key no label may carry.
	ErrLabelKeyInvalid = errors.New("label key is invalid")
	// ErrLabelValueInvalid is returned for an empty or over-long value.
	ErrLabelValueInvalid = errors.New("label value is invalid")
)

// ValidateLabelKey checks one label key against the canonical rule. The
// message names both the offending key and the rule, so a 47-line import
// report tells the operator what to fix without reading the source.
func ValidateLabelKey(key string) error {
	if LabelKeyPattern.MatchString(key) {
		return nil
	}

	return fmt.Errorf("%w: %q: must match %s %s",
		ErrLabelKeyInvalid, key, LabelKeyPatternSource, labelKeyRuleHint)
}

// ValidateLabelValue checks one label value. The key is carried into the
// message because a value error with no key is unactionable on a check that
// carries a dozen labels.
//
// Empty is refused even though the Postgres CHECK only bounds the length: an
// empty value is indistinguishable from "label absent" everywhere it is read
// (selectors, filters, the dashboard), so accepting it would store a label
// that can never be matched.
func ValidateLabelValue(key, value string) error {
	if value != "" && len(value) <= LabelValueMaxLen {
		return nil
	}

	return fmt.Errorf("%w: %q: must be non-empty and at most %d characters",
		ErrLabelValueInvalid, key, LabelValueMaxLen)
}

// ValidateLabels checks a whole label map and returns the FIRST problem in
// sorted-key order. Sorted rather than map order so the same document always
// produces the same message — an import report that reshuffles its errors
// between runs is not a report anybody can diff.
func ValidateLabels(labels map[string]string) error {
	if len(labels) == 0 {
		return nil
	}

	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		if err := ValidateLabelKey(key); err != nil {
			return err
		}

		if err := ValidateLabelValue(key, labels[key]); err != nil {
			return err
		}
	}

	return nil
}

// IsLabelValidationError reports whether err is one of the two label
// validation errors — the single predicate the HTTP layer uses to answer 400
// rather than 500.
func IsLabelValidationError(err error) bool {
	return errors.Is(err, ErrLabelKeyInvalid) || errors.Is(err, ErrLabelValueInvalid)
}

// Reserved label keys of check templates (spec 2026-12-17-30). Only the
// template endpoints write them, through one internal helper: every other
// path that takes labels from a caller refuses a change to one of them.
const (
	// TemplateLabelKey marks a check as a template. Its value is the
	// template's visibility.
	TemplateLabelKey = "solidping-template"
	// TemplateLinkedLabelKey is set on a check kept in sync with a template;
	// its value is the template reference `<org>/<slug>`.
	TemplateLinkedLabelKey = "solidping-template-linked"
	// TemplateSourceLabelKey is set on a copy of a template (never resynced).
	TemplateSourceLabelKey = "solidping-template-source"
	// TemplateHashLabelKey holds the TemplateHash of the template a check was
	// created from.
	TemplateHashLabelKey = "solidping-template-hash"
	// TemplateVisibilityPrivate is the visibility of a template readable by
	// the members of its organization only.
	TemplateVisibilityPrivate = "private"
	// TemplateVisibilityLink is the visibility of a template anyone with its
	// address can read, without signing in (spec 2026-12-17-32).
	TemplateVisibilityLink = "link"
	// TemplateVisibilityListed is TemplateVisibilityLink, and returned by the
	// public list of the instance.
	TemplateVisibilityListed = "listed"
)

// IsSharedTemplateVisibility reports whether a template visibility makes it
// readable outside its organization.
func IsSharedTemplateVisibility(visibility string) bool {
	return visibility == TemplateVisibilityLink || visibility == TemplateVisibilityListed
}

// ReservedTemplateLabelKeys lists the reserved template label keys.
func ReservedTemplateLabelKeys() []string {
	return []string{TemplateLabelKey, TemplateLinkedLabelKey, TemplateSourceLabelKey, TemplateHashLabelKey}
}

// IsReservedTemplateLabelKey reports whether key is one of the reserved
// template label keys.
func IsReservedTemplateLabelKey(key string) bool {
	switch key {
	case TemplateLabelKey, TemplateLinkedLabelKey, TemplateSourceLabelKey, TemplateHashLabelKey:
		return true
	default:
		return false
	}
}
