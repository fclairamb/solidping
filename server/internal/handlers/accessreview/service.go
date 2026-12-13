// Package accessreview provides the organization access review report: who is
// a member, how they sign in, whether they have a second factor and which
// long-lived credentials they hold (spec 2026-12-13-11, ISO 27001 A.5.18).
package accessreview

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
)

// MaxNoteLength is the longest note a review completion accepts, in characters.
const MaxNoteLength = 2000

// Sign-in method names. The federated ones are the models.ProviderType values
// (the same vocabulary the auth audit trail records on auth.login_succeeded).
const (
	methodPassword = "password"
	methodPasskey  = "passkey"
)

var (
	// ErrOrganizationNotFound is returned when the organization does not exist.
	ErrOrganizationNotFound = errors.New("organization not found")
	// ErrNoteTooLong is returned when the completion note exceeds MaxNoteLength.
	ErrNoteTooLong = errors.New("note too long")
	// ErrNotRecorded is returned when the completion event could not be stored:
	// a review nobody can prove happened must not be reported as done.
	ErrNotRecorded = errors.New("access review could not be recorded")
)

// UserRef identifies a user in a response.
type UserRef struct {
	UID   string `json:"uid"`
	Email string `json:"email"`
}

// TwoFactor is a member's second-factor status.
type TwoFactor struct {
	Enabled  bool `json:"enabled"`
	TOTP     bool `json:"totp"`
	Passkeys int  `json:"passkeys"`
}

// Credentials counts active credentials of one kind and when one was last used.
type Credentials struct {
	Active     int        `json:"active"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

// Row is one member of the access review report.
type Row struct {
	UserUID       string      `json:"userUid"`
	Email         string      `json:"email"`
	Name          string      `json:"name"`
	Role          string      `json:"role"`
	RoleSource    *string     `json:"roleSource"`
	SignInMethods []string    `json:"signInMethods"`
	TwoFactor     TwoFactor   `json:"twoFactor"`
	JoinedAt      time.Time   `json:"joinedAt"`
	UserCreatedAt time.Time   `json:"userCreatedAt"`
	LastSignInAt  *time.Time  `json:"lastSignInAt"`
	LastActiveAt  *time.Time  `json:"lastActiveAt"`
	Tokens        Credentials `json:"tokens"`
	OAuthGrants   Credentials `json:"oauthGrants"`
	InvitedBy     *UserRef    `json:"invitedBy"`
}

// LastReview is the latest recorded completion of the review.
type LastReview struct {
	CompletedAt time.Time `json:"completedAt"`
	CompletedBy *UserRef  `json:"completedBy"`
}

// Report is the response of GET /orgs/:org/access-review.
type Report struct {
	Data        []*Row      `json:"data"`
	LastReview  *LastReview `json:"lastReview"`
	GeneratedAt time.Time   `json:"generatedAt"`
}

// Service builds the access review report and records its completion.
type Service struct {
	db db.Service
}

// NewService creates the access review service.
func NewService(dbService db.Service) *Service {
	return &Service{db: dbService}
}

// prefetchedPasskeys answers auth.HasSecondFactor from the passkeys already
// loaded in one query, so the report keeps the one definition of "has 2FA"
// without one query per member.
type prefetchedPasskeys map[string][]*models.UserPasskey

func (p prefetchedPasskeys) ListUserPasskeysByUser(_ context.Context, userUID string) ([]*models.UserPasskey, error) {
	return p[userUID], nil
}

// Report builds the report for the organization.
func (s *Service) Report(ctx context.Context, orgSlug string) (*Report, error) {
	org, err := s.organization(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	rows, err := s.rows(ctx, org)
	if err != nil {
		return nil, err
	}

	last, err := s.lastReview(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	return &Report{Data: rows, LastReview: last, GeneratedAt: time.Now().UTC()}, nil
}

func (s *Service) organization(ctx context.Context, orgSlug string) (*models.Organization, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, fmt.Errorf("get organization: %w", err)
	}

	return org, nil
}

// memberData is everything the rows are joined from, one query per table.
type memberData struct {
	passkeys  prefetchedPasskeys
	providers map[string][]*models.UserProvider
	pats      []*models.UserToken
	grants    []*models.UserToken
	activity  map[string]db.UserTokenActivity
}

func (s *Service) loadData(ctx context.Context, orgUID string, userUIDs []string) (*memberData, error) {
	data := &memberData{passkeys: prefetchedPasskeys{}, providers: map[string][]*models.UserProvider{}}

	passkeys, err := s.db.ListUserPasskeysByUsers(ctx, userUIDs)
	if err != nil {
		return nil, fmt.Errorf("list passkeys: %w", err)
	}

	for _, passkey := range passkeys {
		data.passkeys[passkey.UserUID] = append(data.passkeys[passkey.UserUID], passkey)
	}

	providers, err := s.db.ListUserProvidersByUsers(ctx, userUIDs)
	if err != nil {
		return nil, fmt.Errorf("list providers: %w", err)
	}

	for _, provider := range providers {
		data.providers[provider.UserUID] = append(data.providers[provider.UserUID], provider)
	}

	tokens, err := s.db.ListOrgTokensByType(ctx, orgUID,
		[]models.TokenType{models.TokenTypePAT, models.TokenTypeOAuthRefresh})
	if err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}

	for _, token := range tokens {
		if token.Type == models.TokenTypePAT {
			data.pats = append(data.pats, token)
		} else {
			data.grants = append(data.grants, token)
		}
	}

	data.activity, err = s.db.TokenActivityByUsers(ctx, userUIDs)
	if err != nil {
		return nil, fmt.Errorf("token activity: %w", err)
	}

	return data, nil
}

func (s *Service) rows(ctx context.Context, org *models.Organization) ([]*Row, error) {
	members, err := s.db.ListMembersByOrg(ctx, org.UID)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}

	active := make([]*models.OrganizationMember, 0, len(members))
	userUIDs := make([]string, 0, len(members))
	emails := make(map[string]string, len(members))

	for _, member := range members {
		if member.User == nil || member.User.DeletedAt != nil {
			continue
		}

		active = append(active, member)
		userUIDs = append(userUIDs, member.UserUID)
		emails[member.UserUID] = member.User.Email
	}

	data, err := s.loadData(ctx, org.UID, userUIDs)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	pats := credentialsByUser(data.pats, now)
	grants := credentialsByUser(data.grants, now)
	rows := make([]*Row, 0, len(active))

	for _, member := range active {
		invitedBy, invErr := s.invitedBy(ctx, member, emails)
		if invErr != nil {
			return nil, invErr
		}

		rows = append(rows, buildRow(ctx, member, data, invitedBy, pats[member.UserUID], grants[member.UserUID]))
	}

	sort.SliceStable(rows, func(i, j int) bool {
		return strings.ToLower(rows[i].Email) < strings.ToLower(rows[j].Email)
	})

	return rows, nil
}

func buildRow(
	ctx context.Context, member *models.OrganizationMember, data *memberData,
	invitedBy *UserRef, tokens, grants Credentials,
) *Row {
	user := member.User
	passkeys := data.passkeys[user.UID]

	joinedAt := member.CreatedAt
	if member.JoinedAt != nil {
		joinedAt = *member.JoinedAt
	}

	lastActive := user.LastActiveAt
	activity := data.activity[user.UID]
	lastActive = latest(latest(lastActive, activity.SessionAt), activity.TokenAt)

	return &Row{
		UserUID:       user.UID,
		Email:         user.Email,
		Name:          user.Name,
		Role:          string(member.Role),
		RoleSource:    member.RoleSource,
		SignInMethods: signInMethods(user, len(passkeys), data.providers[user.UID]),
		TwoFactor: TwoFactor{
			Enabled:  auth.HasSecondFactor(ctx, data.passkeys, user),
			TOTP:     user.TOTPEnabled,
			Passkeys: len(passkeys),
		},
		JoinedAt:      joinedAt.UTC(),
		UserCreatedAt: user.CreatedAt.UTC(),
		LastSignInAt:  utcPtr(user.LastActiveAt),
		LastActiveAt:  utcPtr(lastActive),
		Tokens:        tokens,
		OAuthGrants:   grants,
		InvitedBy:     invitedBy,
	}
}

// signInMethods lists the ways the account can actually sign in.
func signInMethods(user *models.User, passkeys int, providers []*models.UserProvider) []string {
	methods := []string{}

	if user.PasswordHash != nil && *user.PasswordHash != "" {
		methods = append(methods, methodPassword)
	}

	if passkeys > 0 {
		methods = append(methods, methodPasskey)
	}

	federated := []string{}

	for _, provider := range providers {
		switch provider.ProviderType {
		case models.ProviderTypeGoogle, models.ProviderTypeGitHub, models.ProviderTypeGitLab,
			models.ProviderTypeMicrosoft, models.ProviderTypeDiscord, models.ProviderTypeOIDC,
			models.ProviderTypeSAML, models.ProviderTypeLDAP:
			federated = append(federated, string(provider.ProviderType))
		case models.ProviderTypeTwitter, models.ProviderTypeSlack:
			// Linked accounts that are not sign-in methods of this server.
		}
	}

	sort.Strings(federated)

	for _, name := range federated {
		if len(methods) == 0 || methods[len(methods)-1] != name {
			methods = append(methods, name)
		}
	}

	return methods
}

// credentialsByUser counts the live (not expired) tokens per user and keeps the
// latest last-used time among them.
func credentialsByUser(tokens []*models.UserToken, now time.Time) map[string]Credentials {
	out := map[string]Credentials{}

	for _, token := range tokens {
		if token.DeletedAt != nil || (token.ExpiresAt != nil && !token.ExpiresAt.After(now)) {
			continue
		}

		creds := out[token.UserUID]
		creds.Active++
		creds.LastUsedAt = utcPtr(latest(creds.LastUsedAt, token.LastActiveAt))
		out[token.UserUID] = creds
	}

	return out
}

func (s *Service) invitedBy(
	ctx context.Context, member *models.OrganizationMember, emails map[string]string,
) (*UserRef, error) {
	if member.InvitedByUID == nil || *member.InvitedByUID == "" {
		return nil, nil //nolint:nilnil // no inviter is a normal answer
	}

	uid := *member.InvitedByUID
	if email, ok := emails[uid]; ok {
		return &UserRef{UID: uid, Email: email}, nil
	}

	user, err := s.db.GetUser(ctx, uid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return &UserRef{UID: uid}, nil
		}

		return nil, fmt.Errorf("get inviter: %w", err)
	}

	return &UserRef{UID: uid, Email: user.Email}, nil
}

// lastReview reads the latest completion event.
func (s *Service) lastReview(ctx context.Context, orgUID string) (*LastReview, error) {
	events, err := s.db.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: orgUID,
		EventTypes:      []models.EventType{models.EventTypeOrgAccessReviewCompleted},
		Limit:           1,
	})
	if err != nil {
		return nil, fmt.Errorf("list review events: %w", err)
	}

	if len(events) == 0 {
		return nil, nil //nolint:nilnil // never reviewed is a normal answer
	}

	return s.lastReviewFromEvent(ctx, events[0])
}

func (s *Service) lastReviewFromEvent(ctx context.Context, event *models.Event) (*LastReview, error) {
	review := &LastReview{CompletedAt: event.CreatedAt.UTC()}

	uid, _ := event.Payload["reviewerUid"].(string)
	if uid == "" {
		return review, nil
	}

	review.CompletedBy = &UserRef{UID: uid}

	user, err := s.db.GetUser(ctx, uid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return review, nil
		}

		return nil, fmt.Errorf("get reviewer: %w", err)
	}

	review.CompletedBy.Email = user.Email

	return review, nil
}

// Complete records that the review was done by reviewer and returns the new
// lastReview. The counts are computed from the report as it stands now.
func (s *Service) Complete(
	ctx context.Context, orgSlug string, reviewer *models.User, note string,
) (*LastReview, error) {
	if utf8.RuneCountInString(note) > MaxNoteLength {
		return nil, ErrNoteTooLong
	}

	org, err := s.organization(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	rows, err := s.rows(ctx, org)
	if err != nil {
		return nil, err
	}

	without, tokens := 0, 0

	for _, row := range rows {
		if !row.TwoFactor.Enabled {
			without++
		}

		tokens += row.Tokens.Active
	}

	event := audit.NewEvent(ctx, org.UID, models.EventTypeOrgAccessReviewCompleted,
		audit.Target{Type: "organization", UID: org.UID, Name: org.Slug},
		models.JSONMap{
			"reviewerUid":             reviewer.UID,
			"memberCount":             len(rows),
			"membersWithoutTwoFactor": without,
		})
	// Set after the redaction audit.NewEvent applies: its denylist drops any
	// key containing "token" (activeTokens is a count, not a credential) and
	// truncates strings to 256 characters, which would cut the reviewer's note.
	event.Payload["activeTokens"] = tokens
	event.Payload["note"] = note

	if err = s.db.CreateEvent(ctx, event); err != nil {
		slog.ErrorContext(ctx, "Failed to record the access review", "orgUid", org.UID, "error", err)

		return nil, ErrNotRecorded
	}

	return s.lastReviewFromEvent(ctx, event)
}

func latest(first, second *time.Time) *time.Time {
	switch {
	case first == nil:
		return second
	case second == nil:
		return first
	case second.After(*first):
		return second
	default:
		return first
	}
}

func utcPtr(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}

	utc := value.UTC()

	return &utc
}
