package escalationpolicies_test

// Integration tests for the escalation-policy service against an in-memory
// sqlite backend, focused on uid addressing for GET/PATCH/DELETE.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/escalationpolicies"
)

func newPolicyTestService(t *testing.T) (*escalationpolicies.Service, *models.Organization) {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)

	t.Cleanup(func() { _ = dbSvc.Close() })

	require.NoError(t, dbSvc.Initialize(t.Context()))

	org := models.NewOrganization("test", "")
	require.NoError(t, dbSvc.CreateOrganization(t.Context(), org))

	return escalationpolicies.NewService(dbSvc), org
}

func createTestPolicy(
	t *testing.T, svc *escalationpolicies.Service, orgUID, name string,
) *models.EscalationPolicy {
	t.Helper()

	policy, err := svc.CreatePolicy(t.Context(), &escalationpolicies.CreatePolicyInput{
		OrganizationUID: orgUID,
		Name:            name,
		Steps: []escalationpolicies.StepInput{
			{
				DelaySeconds: 0,
				Targets: []escalationpolicies.TargetInput{
					{Type: models.EscalationTargetAllAdmins},
				},
			},
		},
	})
	require.NoError(t, err)

	return policy
}

func TestServiceGetPolicy(t *testing.T) {
	t.Parallel()

	svc, org := newPolicyTestService(t)
	policy := createTestPolicy(t, svc, org.UID, "oncall")

	t.Run("by uid", func(t *testing.T) {
		t.Parallel()

		detail, err := svc.GetPolicy(t.Context(), org.UID, policy.UID)
		require.NoError(t, err)
		require.Equal(t, policy.UID, detail.Policy.UID)
		require.Len(t, detail.Steps, 1)
	})

	t.Run("slug-shaped identifier returns not found", func(t *testing.T) {
		t.Parallel()

		_, err := svc.GetPolicy(t.Context(), org.UID, "oncall")
		require.ErrorIs(t, err, escalationpolicies.ErrPolicyNotFound)
	})

	t.Run("unknown uid returns not found", func(t *testing.T) {
		t.Parallel()

		_, err := svc.GetPolicy(t.Context(), org.UID, "00000000-0000-0000-0000-000000000000")
		require.ErrorIs(t, err, escalationpolicies.ErrPolicyNotFound)
	})
}

func TestServiceUpdatePolicy(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, org := newPolicyTestService(t)
	policy := createTestPolicy(t, svc, org.UID, "oncall")

	newName := "On-Call Policy"

	// Update addressed by UID.
	detail, err := svc.UpdatePolicy(t.Context(), org.UID, policy.UID, &escalationpolicies.UpdatePolicyInput{
		Name: &newName,
	})
	r.NoError(err)
	r.Equal("On-Call Policy", detail.Policy.Name)

	// A slug-shaped identifier no longer resolves → not found.
	_, err = svc.UpdatePolicy(t.Context(), org.UID, "oncall", &escalationpolicies.UpdatePolicyInput{
		Name: &newName,
	})
	r.ErrorIs(err, escalationpolicies.ErrPolicyNotFound)
}

func TestServiceDeletePolicy(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, org := newPolicyTestService(t)

	// Delete by UID.
	p1 := createTestPolicy(t, svc, org.UID, "byuid")
	r.NoError(svc.DeletePolicy(t.Context(), org.UID, p1.UID))
	_, err := svc.GetPolicy(t.Context(), org.UID, p1.UID)
	r.ErrorIs(err, escalationpolicies.ErrPolicyNotFound)

	// A slug-shaped identifier no longer resolves → not found.
	r.ErrorIs(svc.DeletePolicy(t.Context(), org.UID, "ghost"), escalationpolicies.ErrPolicyNotFound)
}

// TestServiceDeletePolicyInUseThroughAncestorGroup covers nested check groups
// (spec 2026-12-08-02): a policy set on a grandparent group is in use while a
// check two levels below it has an open incident.
func TestServiceDeletePolicyInUseThroughAncestorGroup(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	r.NoError(dbSvc.Initialize(ctx))

	org := models.NewOrganization("nested", "")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	svc := escalationpolicies.NewService(dbSvc)
	inUse := createTestPolicy(t, svc, org.UID, "root-policy")
	unused := createTestPolicy(t, svc, org.UID, "unused-policy")

	root := models.NewCheckGroup(org.UID, "root", "root")
	root.EscalationPolicyUID = &inUse.UID
	r.NoError(dbSvc.CreateCheckGroup(ctx, root))
	child := models.NewCheckGroup(org.UID, "child", "child")
	child.ParentUID = &root.UID
	r.NoError(dbSvc.CreateCheckGroup(ctx, child))
	leaf := models.NewCheckGroup(org.UID, "leaf", "leaf")
	leaf.ParentUID = &child.UID
	r.NoError(dbSvc.CreateCheckGroup(ctx, leaf))

	check := models.NewCheck(org.UID, "leaf-check", "http")
	check.CheckGroupUID = &leaf.UID
	r.NoError(dbSvc.CreateCheck(ctx, check))
	r.NoError(dbSvc.CreateIncident(ctx, models.NewIncident(org.UID, check.UID, time.Now(), "down")))

	r.ErrorIs(svc.DeletePolicy(ctx, org.UID, inUse.UID), escalationpolicies.ErrPolicyInUse)
	// Positive control: a policy nothing in the chain names deletes fine.
	r.NoError(svc.DeletePolicy(ctx, org.UID, unused.UID))
}

// TestServiceCreatePolicyRejectsAgent: the user of an AI agent (spec
// 2026-12-11-12) is never an escalation target, on create as on update.
func TestServiceCreatePolicyRejectsAgent(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	r.NoError(dbSvc.Initialize(t.Context()))

	org := models.NewOrganization("test", "")
	r.NoError(dbSvc.CreateOrganization(t.Context(), org))

	svc := escalationpolicies.NewService(dbSvc)

	integration := models.NewIntegration(org.UID, models.ConnectionTypeA2A, "Triage bot")
	r.NoError(dbSvc.CreateChannel(t.Context(), integration))

	agent := models.NewUser("agent-x@agents.solidping.invalid")
	agent.AgentIntegrationUID = &integration.UID
	r.NoError(dbSvc.CreateUser(t.Context(), agent))

	person := models.NewUser("person@acme.test")
	r.NoError(dbSvc.CreateUser(t.Context(), person))

	steps := func(userUID string) []escalationpolicies.StepInput {
		return []escalationpolicies.StepInput{{
			Targets: []escalationpolicies.TargetInput{
				{Type: models.EscalationTargetAllAdmins},
				{Type: models.EscalationTargetUser, UID: userUID},
			},
		}}
	}

	_, err = svc.CreatePolicy(t.Context(), &escalationpolicies.CreatePolicyInput{
		OrganizationUID: org.UID, Name: "agent", Steps: steps(agent.UID),
	})
	r.ErrorIs(err, escalationpolicies.ErrTargetIsAgent)

	policy, err := svc.CreatePolicy(t.Context(), &escalationpolicies.CreatePolicyInput{
		OrganizationUID: org.UID, Name: "person", Steps: steps(person.UID),
	})
	r.NoError(err, "positive control: a person is accepted")

	agentSteps := steps(agent.UID)
	_, err = svc.UpdatePolicy(t.Context(), org.UID, policy.UID,
		&escalationpolicies.UpdatePolicyInput{Steps: &agentSteps})
	r.ErrorIs(err, escalationpolicies.ErrTargetIsAgent)
}
