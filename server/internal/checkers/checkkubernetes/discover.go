package checkkubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/discovery"
)

// Bounds of the facts of a workload, so a finding stays under
// checkerdef.MaxFindingFactsBytes.
const (
	maxFactImages     = 8
	maxFactConditions = 8
	maxFactEndpoints  = 16
)

var _ checkerdef.Discoverer = (*KubernetesChecker)(nil)

// Discover implements checkerdef.Discoverer (spec 2026-12-19-05): the
// Deployments and bare ReplicaSets of the cluster the check talks to, every
// namespace it can see, with their externally reachable endpoints, as the
// Kubernetes scans listed them. Pages are in the order of the workload UIDs;
// the cursor is the last UID of the previous page.
func (c *KubernetesChecker) Discover(
	ctx context.Context, config checkerdef.Config, cursor string,
) (*checkerdef.Findings, error) {
	cfg, err := checkerdef.AssertConfig[*KubernetesConfig](config)
	if err != nil {
		return nil, err
	}

	resolver := resolverFromContext(ctx)
	if resolver == nil {
		return nil, ErrResolverNotConfigured
	}

	client, err := resolver(ctx, cfg.ClusterUID)
	if err != nil {
		return nil, fmt.Errorf("resolve kubernetes cluster connection: %w", err)
	}

	workloads, err := discovery.ListWorkloads(ctx, client, nil, 0, slog.Default())
	if err != nil {
		return nil, fmt.Errorf("list kubernetes workloads: %w", err)
	}

	sort.Slice(workloads, func(i, j int) bool { return workloads[i].UID < workloads[j].UID })

	page := &checkerdef.Findings{Items: make([]checkerdef.Finding, 0)}

	for i := range workloads {
		if workloads[i].UID == "" || workloads[i].UID <= cursor {
			continue
		}

		if len(page.Items) == checkerdef.MaxFindingsPerPage {
			page.Next = page.Items[len(page.Items)-1].Key

			break
		}

		page.Items = append(page.Items, WorkloadFinding(&workloads[i]))
	}

	return page, nil
}

// WorkloadFinding is the raw facts of one workload.
func WorkloadFinding(workload *discovery.DiscoveredWorkload) checkerdef.Finding {
	images := make([]any, 0, min(len(workload.Images), maxFactImages))
	for _, image := range workload.Images[:min(len(workload.Images), maxFactImages)] {
		images = append(images, image)
	}

	conditions := make([]any, 0, min(len(workload.Conditions), maxFactConditions))
	for i := range min(len(workload.Conditions), maxFactConditions) {
		cond := &workload.Conditions[i]
		conditions = append(conditions, map[string]any{"type": cond.Type, "status": cond.Status, "reason": cond.Reason})
	}

	endpoints := make([]any, 0, min(len(workload.Endpoints), maxFactEndpoints))
	for i := range min(len(workload.Endpoints), maxFactEndpoints) {
		endpoint := &workload.Endpoints[i]
		endpoints = append(endpoints, map[string]any{
			"address": endpoint.Address, "port": endpoint.Port, "scheme": endpoint.Scheme, "source": endpoint.Source,
		})
	}

	label := workload.Namespace + "/" + workload.Name
	if len(label) > checkerdef.MaxFindingLabelBytes {
		label = label[:checkerdef.MaxFindingLabelBytes]
	}

	facts := map[string]any{
		discovery.FactUID:               workload.UID,
		discovery.FactKind:              workload.Kind,
		discovery.FactNamespace:         workload.Namespace,
		discovery.FactName:              workload.Name,
		discovery.FactImages:            images,
		discovery.FactDesiredReplicas:   workload.DesiredReplicas,
		discovery.FactReadyReplicas:     workload.ReadyReplicas,
		discovery.FactAvailableReplicas: workload.AvailableReplicas,
		discovery.FactConditions:        conditions,
		discovery.FactEndpoints:         endpoints,
	}

	// A workload with very long names or images keeps its identity and drops
	// the display facts rather than the page.
	if raw, err := json.Marshal(facts); err != nil || len(raw) > checkerdef.MaxFindingFactsBytes {
		facts[discovery.FactImages] = []any{}
		facts[discovery.FactConditions] = []any{}
	}

	return checkerdef.Finding{Key: workload.UID, Label: label, Facts: facts}
}
