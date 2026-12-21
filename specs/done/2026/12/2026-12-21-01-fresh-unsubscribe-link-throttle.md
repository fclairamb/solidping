---
model: opus
effort: medium
---

# The public fresh-unsubscribe-link endpoint mails a subscriber without any budget

## Problem

Found by the security scan of 2026-12-21 (finding N1).

Severity: Medium. Who can trigger it: anyone holding one genuine status-page unsubscribe token. The token sits in the footer of every update mail a subscriber receives, so whoever reads one of those mails can use it: a forwarded mail, a distribution-list subscriber whose list is archived, a mailbox shared by a team. No account is needed. Not released yet: the endpoint came with #1677 (4845086ce). No tag contains it (latest is v0.72.0), so it should be fixed before v0.73.0.

- `POST /api/v1/public/status-subscribers/unsubscribe/fresh-link` is public (`server/internal/app/server.go:2680`).
- The handler (`server/internal/handlers/statussubscribers/handler.go:612-623`) calls `SendFreshUnsubscribeLink` (`service.go:707-724`). That accepts a token that is still valid as well as an expired one (`err != nil && !errors.Is(err, ErrTokenExpired)`), then `Notifier.SendFreshLink` (`notifier.go:383-403`) sends a mail to the subscriber at once.
- Nothing counts these mails: no per-subscriber, per-page or per-IP budget. Only the global per-IP API limiter applies (about 30 requests per second per IP).
- Impact:
  - the subscriber's mailbox is flooded by mails sent from the status page's own sender;
  - on a shared instance, the flood also burns the reputation and quota of the instance mail provider. That provider also carries incident alerts, so a suspension or throttling there delays every org's alerting.
- The public subscribe endpoint already solved the same problem for the confirm mail: per-IP, per-recipient and per-page hourly budgets (`spendConfirmBudget`, `service.go:423-455`, config `status_subscribers.*`). The fresh-link path never got one.

## Proposal

1. Budget the fresh-link mail like the confirm mail. In `SendFreshUnsubscribeLink` (`service.go:707`), before `SendFreshLink`, spend:
   - a per-subscriber budget (the subscriber UID, or the hash of its address): at most 1 mail per hour is enough for a person whose link expired;
   - a per-client-IP budget, from `h.clientIP(req)` (`handler.go:75-81`, trusted-proxy aware), so pass the IP from the handler;
   - a per-page budget, reusing `ConfirmPerPagePerHour` or a new value.
   Reuse `BumpGlobalCounter` and a new counter prefix. Add the new limits to `config.StatusSubscribersConfig` with defaults, or reuse the confirm values if that reads naturally.
2. Over budget, send nothing and answer the same landing page as today (`linkSent`), so the response says nothing about the budget or the subscriber.
3. Refuse a token that is still valid: the page exists for an expired link, so a live one gets no mail. The holder can already unsubscribe with it. Keep the same landing answer.
4. Document the budgets next to the subscribe ones in `web/docs/` (the status-page subscribers page), with "Since v0.73" if it ships in that release.

## Tests

- `server/internal/handlers/statussubscribers/fresh_link_test.go`:
  - regression: two fresh-link requests with the same expired token inside an hour send exactly one mail (a recording mailer). It fails before the fix, which sends two.
  - a live (unexpired) token sends no mail and still answers the `linkSent` page.
  - positive control: one request with an expired token sends one mail with a new valid link.
  - per-IP budget: N different subscribers' expired tokens from one IP stop sending past the IP limit; the same from another IP still sends.
  - over budget the response body and status match the sent case.

## To verify

- Whether `SendFreshLink`'s `sendOne` path is synchronous or queued, so the test's recording mailer sees the send.
