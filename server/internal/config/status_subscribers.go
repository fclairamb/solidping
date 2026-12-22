package config

import (
	"os"
	"strconv"
)

// Defaults for StatusSubscribersConfig (spec 2026-10-28-02). Exported so the
// subscribers service and its tests cannot drift from the documented values.
const (
	// DefaultStatusSubscriberConfirmPerRecipientPerHour bounds the confirm
	// mails one address receives, across every status page of the instance.
	DefaultStatusSubscriberConfirmPerRecipientPerHour = 3
	// DefaultStatusSubscriberConfirmPerPagePerHour bounds the confirm mails
	// one status page sends.
	DefaultStatusSubscriberConfirmPerPagePerHour = 100
	// DefaultStatusSubscriberConfirmPerIPPerHour bounds the confirm mails one
	// client IP (trusted-proxy resolution) can trigger.
	DefaultStatusSubscriberConfirmPerIPPerHour = 20
	// DefaultStatusSubscriberFreshLinkPerSubscriberPerHour bounds the fresh
	// unsubscribe-link mails one subscriber receives (spec 2026-12-21-01).
	DefaultStatusSubscriberFreshLinkPerSubscriberPerHour = 1
	// DefaultStatusSubscriberFreshLinkPerPagePerHour bounds the fresh
	// unsubscribe-link mails one status page sends.
	DefaultStatusSubscriberFreshLinkPerPagePerHour = 100
	// DefaultStatusSubscriberFreshLinkPerIPPerHour bounds the fresh
	// unsubscribe-link mails one client IP can trigger.
	DefaultStatusSubscriberFreshLinkPerIPPerHour = 20
)

// Env names of the confirm-mail budgets. Their key segments are snake_case,
// which koanf's env provider collapses to dots, so applyStatusSubscribersEnv
// reads them by hand.
const (
	EnvStatusSubscriberConfirmPerRecipient = "SP_STATUS_SUBSCRIBERS_CONFIRM_PER_RECIPIENT_PER_HOUR"
	EnvStatusSubscriberConfirmPerPage      = "SP_STATUS_SUBSCRIBERS_CONFIRM_PER_PAGE_PER_HOUR"
	EnvStatusSubscriberConfirmPerIP        = "SP_STATUS_SUBSCRIBERS_CONFIRM_PER_IP_PER_HOUR"
	// The fresh unsubscribe-link budgets (spec 2026-12-21-01).
	EnvStatusSubscriberFreshLinkPerSubscriber = "SP_STATUS_SUBSCRIBERS_FRESH_LINK_PER_SUBSCRIBER_PER_HOUR"
	EnvStatusSubscriberFreshLinkPerPage       = "SP_STATUS_SUBSCRIBERS_FRESH_LINK_PER_PAGE_PER_HOUR"
	EnvStatusSubscriberFreshLinkPerIP         = "SP_STATUS_SUBSCRIBERS_FRESH_LINK_PER_IP_PER_HOUR"
)

// StatusSubscribersConfig budgets the mails the public status-page subscriber
// endpoints send: the double opt-in mail of the subscribe endpoint (Confirm*)
// and the fresh unsubscribe link of an expired one (FreshLink*). Every budget is a count per sliding hour; 0
// disables that budget. Over budget the endpoint still answers 202 but sends
// nothing, so it is neither a mail cannon nor an oracle.
type StatusSubscribersConfig struct {
	ConfirmPerRecipientPerHour int `koanf:"confirm_per_recipient_per_hour"`
	ConfirmPerPagePerHour      int `koanf:"confirm_per_page_per_hour"`
	ConfirmPerIPPerHour        int `koanf:"confirm_per_ip_per_hour"`

	FreshLinkPerSubscriberPerHour int `koanf:"fresh_link_per_subscriber_per_hour"`
	FreshLinkPerPagePerHour       int `koanf:"fresh_link_per_page_per_hour"`
	FreshLinkPerIPPerHour         int `koanf:"fresh_link_per_ip_per_hour"`
}

// DefaultStatusSubscribersConfig returns the shipped budgets: 3 per recipient,
// 100 per page and 20 per client IP for the confirm mail; 1 per subscriber, 100
// per page and 20 per client IP for the fresh link; each per hour.
func DefaultStatusSubscribersConfig() StatusSubscribersConfig {
	return StatusSubscribersConfig{
		ConfirmPerRecipientPerHour: DefaultStatusSubscriberConfirmPerRecipientPerHour,
		ConfirmPerPagePerHour:      DefaultStatusSubscriberConfirmPerPagePerHour,
		ConfirmPerIPPerHour:        DefaultStatusSubscriberConfirmPerIPPerHour,

		FreshLinkPerSubscriberPerHour: DefaultStatusSubscriberFreshLinkPerSubscriberPerHour,
		FreshLinkPerPagePerHour:       DefaultStatusSubscriberFreshLinkPerPagePerHour,
		FreshLinkPerIPPerHour:         DefaultStatusSubscriberFreshLinkPerIPPerHour,
	}
}

// applyStatusSubscribersEnv reads the SP_STATUS_SUBSCRIBERS_* budgets. A
// non-negative integer applies (0 disables the budget); anything else is
// ignored and the configured value stays.
func applyStatusSubscribersEnv(cfg *StatusSubscribersConfig) {
	read := func(raw string, dst *int) {
		if raw == "" {
			return
		}

		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			*dst = n
		}
	}

	read(os.Getenv("SP_STATUS_SUBSCRIBERS_CONFIRM_PER_RECIPIENT_PER_HOUR"), &cfg.ConfirmPerRecipientPerHour)
	read(os.Getenv("SP_STATUS_SUBSCRIBERS_CONFIRM_PER_PAGE_PER_HOUR"), &cfg.ConfirmPerPagePerHour)
	read(os.Getenv("SP_STATUS_SUBSCRIBERS_CONFIRM_PER_IP_PER_HOUR"), &cfg.ConfirmPerIPPerHour)
	read(os.Getenv(EnvStatusSubscriberFreshLinkPerSubscriber), &cfg.FreshLinkPerSubscriberPerHour)
	read(os.Getenv(EnvStatusSubscriberFreshLinkPerPage), &cfg.FreshLinkPerPagePerHour)
	read(os.Getenv(EnvStatusSubscriberFreshLinkPerIP), &cfg.FreshLinkPerIPPerHour)
}
