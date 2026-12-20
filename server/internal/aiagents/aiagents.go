// Package aiagents gives an AI agent (A2A) integration an identity of its own
// (spec 2026-12-11-12): a service-account user, viewer of the integration's
// organization, that cannot sign in and whose scoped tokens reach the MCP
// endpoint only. Its writes then read "AI agent (A2A): <name>", never the
// name of the person who set it up.
package aiagents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
)

// Scopes of an agent token: read through MCP, write notes. Never `mcp`.
const (
	ScopeMCPRead        = "mcp:read"
	ScopeKnowledgeWrite = auth.ScopeKnowledgeWrite
)

// EmailDomain is the reserved domain of the agents' addresses: .invalid never
// resolves (RFC 2606), so no mail ever leaves for an agent.
const EmailDomain = "agents.solidping.invalid"

// Errors of the service.
var (
	ErrOrganizationNotFound = errors.New("organization not found")
	ErrIntegrationNotFound  = errors.New("integration not found")
	ErrNotAgentIntegration  = errors.New("only an AI agent (A2A) integration has an agent token")
	ErrTokenNotFound        = errors.New("agent token not found")
)

// TokenIssuer mints and revokes the personal access tokens of a user.
type TokenIssuer interface {
	CreatePAT(ctx context.Context, orgSlug, userUID string, req auth.CreateTokenRequest) (*auth.CreateTokenResponse, error)
	RevokeToken(ctx context.Context, userUID, tokenUID string) error
}

// Service manages the identity of AI agent integrations.
type Service struct {
	db      db.Service
	tokens  TokenIssuer
	baseURL string
}

// NewService builds the service. baseURL is the public URL the MCP endpoint
// is served under.
func NewService(dbService db.Service, tokens TokenIssuer, baseURL string) *Service {
	return &Service{db: dbService, tokens: tokens, baseURL: baseURL}
}

// DisplayName is the name of an agent's user, as A2A comments already read.
func DisplayName(integrationName string) string {
	return "AI agent (A2A): " + integrationName
}

// TokenResponse is a new agent token, shown once.
type TokenResponse struct {
	UID       string    `json:"uid"`
	Name      string    `json:"name"`
	Token     string    `json:"token"`
	Scopes    []string  `json:"scopes"`
	MCPURL    string    `json:"mcpUrl"`
	CreatedAt time.Time `json:"createdAt"`
}

// TokenInfo is an agent token as listed.
type TokenInfo struct {
	UID          string     `json:"uid"`
	Name         string     `json:"name"`
	CreatedAt    time.Time  `json:"createdAt"`
	LastActiveAt *time.Time `json:"lastActiveAt,omitempty"`
}

// TokenList is the agent tokens of an integration and its user.
type TokenList struct {
	Data      []TokenInfo `json:"data"`
	AgentName string      `json:"agentName,omitempty"`
	MCPURL    string      `json:"mcpUrl"`
}

// CreateTokenRequest names a new agent token.
type CreateTokenRequest struct {
	Name string `json:"name"`
}

// mcpURL is the MCP endpoint the agent connects to, the same URL the A2A
// messages carry.
func (s *Service) mcpURL() string {
	return strings.TrimRight(s.baseURL, "/") + "/api/v1/mcp"
}

// integration loads an A2A integration of the organization.
func (s *Service) integration(
	ctx context.Context, orgSlug, integrationUID string,
) (*models.Organization, *models.Integration, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrOrganizationNotFound
		}

		return nil, nil, fmt.Errorf("get organization: %w", err)
	}

	conn, err := s.db.GetChannel(ctx, integrationUID)
	if err != nil || conn == nil || conn.OrganizationUID != org.UID || conn.DeletedAt != nil {
		return nil, nil, ErrIntegrationNotFound
	}

	if conn.Type != models.ConnectionTypeA2A {
		return nil, nil, ErrNotAgentIntegration
	}

	return org, conn, nil
}

// ensureUser returns the agent user of an integration, creating it with its
// viewer membership the first time.
func (s *Service) ensureUser(
	ctx context.Context, org *models.Organization, conn *models.Integration,
) (*models.User, error) {
	user, err := s.db.GetUserByAgentIntegration(ctx, conn.UID)
	if err == nil {
		if user.Name != DisplayName(conn.Name) {
			name := DisplayName(conn.Name)
			if errName := s.db.UpdateUser(ctx, user.UID, &models.UserUpdate{Name: &name}); errName == nil {
				user.Name = name
			}
		}

		return user, nil
	}

	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("get agent user: %w", err)
	}

	user = models.NewUser("agent-" + conn.UID + "@" + EmailDomain)
	user.Name = DisplayName(conn.Name)
	uid := conn.UID
	user.AgentIntegrationUID = &uid

	if err := s.db.CreateUser(ctx, user); err != nil {
		return nil, fmt.Errorf("create agent user: %w", err)
	}

	member := models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleViewer)
	if err := s.db.CreateOrganizationMember(ctx, member); err != nil {
		return nil, fmt.Errorf("create agent membership: %w", err)
	}

	return user, nil
}

// CreateToken mints a token for the agent of an A2A integration, creating its
// user with the first one. The token is shown once.
func (s *Service) CreateToken(
	ctx context.Context, orgSlug, integrationUID string, req *CreateTokenRequest,
) (*TokenResponse, error) {
	org, conn, err := s.integration(ctx, orgSlug, integrationUID)
	if err != nil {
		return nil, err
	}

	user, err := s.ensureUser(ctx, org, conn)
	if err != nil {
		return nil, err
	}

	name := req.Name
	if name == "" {
		name = conn.Name
	}

	scopes := []string{ScopeMCPRead, ScopeKnowledgeWrite}

	created, err := s.tokens.CreatePAT(ctx, org.Slug, user.UID, auth.CreateTokenRequest{Name: name, Scopes: scopes})
	if err != nil {
		return nil, fmt.Errorf("create agent token: %w", err)
	}

	return &TokenResponse{
		UID: created.UID, Name: created.Name, Token: created.Token, Scopes: scopes,
		MCPURL: s.mcpURL(), CreatedAt: created.CreatedAt,
	}, nil
}

// ListTokens lists the live tokens of an integration's agent.
func (s *Service) ListTokens(ctx context.Context, orgSlug, integrationUID string) (*TokenList, error) {
	_, conn, err := s.integration(ctx, orgSlug, integrationUID)
	if err != nil {
		return nil, err
	}

	out := &TokenList{Data: []TokenInfo{}, MCPURL: s.mcpURL()}

	user, err := s.db.GetUserByAgentIntegration(ctx, conn.UID)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}

	if err != nil {
		return nil, fmt.Errorf("get agent user: %w", err)
	}

	out.AgentName = user.Name

	tokens, err := s.db.ListUserTokensByType(ctx, user.UID, models.TokenTypePAT)
	if err != nil {
		return nil, fmt.Errorf("list agent tokens: %w", err)
	}

	for _, token := range tokens {
		name, _ := token.Properties["name"].(string)
		out.Data = append(out.Data, TokenInfo{
			UID: token.UID, Name: name, CreatedAt: token.CreatedAt, LastActiveAt: token.LastActiveAt,
		})
	}

	return out, nil
}

// RevokeToken revokes one token of an integration's agent.
func (s *Service) RevokeToken(ctx context.Context, orgSlug, integrationUID, tokenUID string) error {
	_, conn, err := s.integration(ctx, orgSlug, integrationUID)
	if err != nil {
		return err
	}

	user, err := s.db.GetUserByAgentIntegration(ctx, conn.UID)
	if err != nil {
		return ErrTokenNotFound
	}

	if err := s.tokens.RevokeToken(ctx, user.UID, tokenUID); err != nil {
		if errors.Is(err, auth.ErrTokenNotFound) {
			return ErrTokenNotFound
		}

		return fmt.Errorf("revoke agent token: %w", err)
	}

	return nil
}

// RemoveForIntegration revokes the tokens of a deleted integration's agent and
// deletes its user and membership. No agent is a no-op.
func (s *Service) RemoveForIntegration(ctx context.Context, conn *models.Integration) error {
	user, err := s.db.GetUserByAgentIntegration(ctx, conn.UID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("get agent user: %w", err)
	}

	tokens, err := s.db.ListUserTokens(ctx, user.UID)
	if err != nil {
		return fmt.Errorf("list agent tokens: %w", err)
	}

	for _, token := range tokens {
		if errRevoke := s.tokens.RevokeToken(ctx, user.UID, token.UID); errRevoke != nil {
			slog.WarnContext(ctx, "Failed to revoke an agent token", "error", errRevoke, "tokenUid", token.UID)
		}
	}

	if member, errMember := s.db.GetMemberByUserAndOrg(ctx, user.UID, conn.OrganizationUID); errMember == nil {
		if errDelete := s.db.DeleteOrganizationMember(ctx, member.UID); errDelete != nil {
			return fmt.Errorf("delete agent membership: %w", errDelete)
		}
	}

	if err := s.db.DeleteUser(ctx, user.UID); err != nil {
		return fmt.Errorf("delete agent user: %w", err)
	}

	return nil
}
