// Package checkkubernetes provides a Kubernetes workload replica-health check.
// The check references a stored "cluster connection" Integration of type
// `kubernetes` by UID; at execution time the connection's encrypted
// token/kubeconfig is resolved to a clientset via the package-level
// ClientsetResolver indirection (wired from the API server at startup), exactly
// like the freebox_line checker resolves its app_token.
//
// The check reports replica readiness for a single workload (Deployment or
// ReplicaSet) — the structural analog of how the docker checker mirrors a
// container's HEALTHCHECK. No secret ever lives in the check config: only the
// cluster UID plus (namespace, kind, name).
package checkkubernetes

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkkubernetes/config"
)

const microsecondsPerMilli = 1000.0

// metricQueryTimeMs is the metric key for the per-execution API query time.
const metricQueryTimeMs = "query_time_ms"

// reasonProgressDeadlineExceeded is the Deployment Progressing-condition reason
// the controller sets when a rollout exceeds its progress deadline (a stuck
// rollout). It is a stable Kubernetes API string; we match on it without
// importing the kubernetes core package (not vendored).
const reasonProgressDeadlineExceeded = "ProgressDeadlineExceeded"

// ErrUnsupportedKind is returned for a workload kind not handled by the
// checker. Validate rejects bad kinds before Execute, so this is unreachable in
// practice; it exists to satisfy the static-error contract.
var ErrUnsupportedKind = errors.New("kubernetes: unsupported workload kind")

// ClientsetResolver resolves a stored cluster connection UID to an
// authenticated clientset. An empty UID is an in-cluster check: the cluster the
// process runs in, with its pod's service account. Implementations own the DB lookup and the
// credentials decryption; the checker stays free of those concerns so this
// package is importable from unit tests without a database. The resolver is
// wired by the API server at startup (see internal/app/server.go).
type ClientsetResolver func(ctx context.Context, clusterUID string) (kubernetes.Interface, error)

// clientsetResolver holds the active resolver. Production wires it once at
// startup; tests should prefer WithResolver(ctx, …) so parallel tests don't
// race over a single global. It is a package-level variable (not a checker
// field) so the registry-built checker (a zero-valued struct) still has access
// without plumbing services through the checkerdef.Checker interface — the same
// indirection checkfreeboxline uses.
//
//nolint:gochecknoglobals // Mirrors the checkfreeboxline.ConnectionResolverFunc pattern.
var clientsetResolver atomic.Pointer[ClientsetResolver]

// SetClientsetResolver installs the active resolver, once per server or agent at startup.
// Atomic: a test process builds several servers while checks of another one
// run (issue #1188).
func SetClientsetResolver(resolver ClientsetResolver) {
	clientsetResolver.Store(&resolver)
}

// ClientsetResolverFunc returns the active resolver, nil when none is wired.
func ClientsetResolverFunc() ClientsetResolver {
	if resolver := clientsetResolver.Load(); resolver != nil {
		return *resolver
	}

	return nil
}

// resolverCtxKeyType makes the context-key unique within the binary.
type resolverCtxKeyType struct{}

//nolint:gochecknoglobals // sentinel value for context key
var resolverCtxKey = resolverCtxKeyType{}

// WithResolver returns a context carrying the given resolver, taking precedence
// over the package-level ClientsetResolverFunc. Intended for tests.
func WithResolver(ctx context.Context, resolver ClientsetResolver) context.Context {
	return context.WithValue(ctx, resolverCtxKey, resolver)
}

// resolverFromContext returns the per-context resolver if set, otherwise the
// package-level ClientsetResolverFunc.
func resolverFromContext(ctx context.Context) ClientsetResolver {
	if v, ok := ctx.Value(resolverCtxKey).(ClientsetResolver); ok && v != nil {
		return v
	}

	return ClientsetResolverFunc()
}

// ErrResolverNotConfigured is returned when Execute is called without a
// ClientsetResolver wired up — typically a unit-test misconfiguration.
var ErrResolverNotConfigured = errors.New("kubernetes: ClientsetResolver is not set")

// KubernetesChecker implements checkerdef.Checker for the `kubernetes` type.
type KubernetesChecker struct{}

// Type returns the check type identifier.
func (c *KubernetesChecker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypeKubernetes
}

// Validate checks if the configuration is valid. Every rule lives in the light
// `config` sub-package so an offline validator (`sp checks validate`) can run it
// without linking this checker's execution client.
func (c *KubernetesChecker) Validate(spec *checkerdef.CheckSpec) error {
	return checkconfig.ValidateSpec(spec)
}

// workloadStatus is the normalized replica view extracted from a Deployment or
// ReplicaSet, so the up/warning/down decision is kind-agnostic.
type workloadStatus struct {
	desired     int32
	ready       int32
	available   int32
	updated     int32
	unavailable int32
	images      []string
	conditions  []conditionView
	// stuckRollout is true when a Deployment's Progressing condition reports
	// ProgressDeadlineExceeded (a stuck rollout). Always false for ReplicaSets.
	stuckRollout bool
}

// conditionView is a compact, JSON-friendly view of a workload condition.
type conditionView struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// Execute resolves the clientset, fetches the workload, and reports replica
// health per the spec's Q1 rule.
func (c *KubernetesChecker) Execute(
	ctx context.Context, config checkerdef.Config,
) (*checkerdef.Result, error) {
	cfg, err := checkerdef.AssertConfig[*KubernetesConfig](config)
	if err != nil {
		return nil, err
	}

	resolver := resolverFromContext(ctx)
	if resolver == nil {
		return nil, ErrResolverNotConfigured
	}

	ctx, cancel := context.WithTimeout(ctx, cfg.ResolveTimeout())
	defer cancel()

	start := time.Now()

	clientset, err := resolver(ctx, cfg.ClusterUID)
	if err != nil {
		// Connection/auth/credential failure → error (a misconfiguration, not a
		// "the workload is down" signal). Mirrors checkdocker's createClient
		// branch.
		return errorResult(start, fmt.Errorf("resolve cluster connection: %w", err)), nil
	}

	status, err := fetchWorkloadStatus(ctx, clientset, cfg)
	if err != nil {
		return classifyFetchError(ctx, err, start), nil
	}

	return buildResult(cfg, status, start), nil
}

// fetchWorkloadStatus loads the workload and normalizes its replica view.
func fetchWorkloadStatus(
	ctx context.Context, clientset kubernetes.Interface, cfg *KubernetesConfig,
) (*workloadStatus, error) {
	switch cfg.Kind {
	case KindDeployment:
		dep, err := clientset.AppsV1().Deployments(cfg.Namespace).Get(ctx, cfg.Name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}

		return deploymentStatus(dep), nil
	case KindReplicaSet:
		rs, err := clientset.AppsV1().ReplicaSets(cfg.Namespace).Get(ctx, cfg.Name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}

		return replicaSetStatus(rs), nil
	default:
		// Unreachable: Validate rejects other kinds before Execute.
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedKind, cfg.Kind)
	}
}

// deploymentStatus normalizes a Deployment's spec/status into a workloadStatus.
func deploymentStatus(dep *appsv1.Deployment) *workloadStatus {
	status := &workloadStatus{
		desired:     derefReplicas(dep.Spec.Replicas),
		ready:       dep.Status.ReadyReplicas,
		available:   dep.Status.AvailableReplicas,
		updated:     dep.Status.UpdatedReplicas,
		unavailable: dep.Status.UnavailableReplicas,
		images:      containerImages(dep.Spec.Template.Spec.Containers),
	}

	conds := dep.Status.Conditions
	for i := range conds {
		cond := &conds[i]
		status.conditions = append(status.conditions, conditionView{
			Type:   string(cond.Type),
			Status: string(cond.Status),
			Reason: cond.Reason,
		})

		if cond.Type == appsv1.DeploymentProgressing &&
			cond.Status == corev1.ConditionFalse &&
			cond.Reason == reasonProgressDeadlineExceeded {
			status.stuckRollout = true
		}
	}

	return status
}

// replicaSetStatus normalizes a ReplicaSet's spec/status. ReplicaSets have no
// Progressing condition, so stuckRollout is never set.
func replicaSetStatus(replicaSet *appsv1.ReplicaSet) *workloadStatus {
	return &workloadStatus{
		desired:   derefReplicas(replicaSet.Spec.Replicas),
		ready:     replicaSet.Status.ReadyReplicas,
		available: replicaSet.Status.AvailableReplicas,
		updated:   replicaSet.Status.FullyLabeledReplicas,
		images:    containerImages(replicaSet.Spec.Template.Spec.Containers),
	}
}

// buildResult applies the spec's Q1 up/warning/down rule and assembles the
// Result with outputs + metrics.
func buildResult(
	cfg *KubernetesConfig, workload *workloadStatus, start time.Time,
) *checkerdef.Result {
	output := map[string]any{
		"namespace":  cfg.Namespace,
		"kind":       cfg.Kind,
		"name":       cfg.Name,
		"images":     workload.images,
		"conditions": workload.conditions,
	}

	metrics := map[string]any{
		"desiredReplicas":     workload.desired,
		"readyReplicas":       workload.ready,
		"availableReplicas":   workload.available,
		"updatedReplicas":     workload.updated,
		"unavailableReplicas": workload.unavailable,
		metricQueryTimeMs:     durationMs(time.Since(start)),
	}

	status, note := classifyReplicaHealth(workload)
	if note != "" {
		output[checkerdef.OutputKeyError] = note
	}

	return &checkerdef.Result{
		Status:   status,
		Duration: time.Since(start),
		Metrics:  metrics,
		Output:   output,
	}
}

// classifyReplicaHealth implements the Q1 decision table:
//
//   - down: stuck rollout (ProgressDeadlineExceeded), or readyReplicas == 0
//     with desiredReplicas > 0;
//   - warning: 0 < ready < desired (mid-rollout / partially degraded), or
//     desired == 0 (intentionally scaled to zero — surfaced, not paged);
//   - up: ready == desired and desired > 0.
//
// The returned note is a human-readable reason for non-up statuses.
func classifyReplicaHealth(workload *workloadStatus) (checkerdef.Status, string) {
	if workload.stuckRollout {
		return checkerdef.StatusDown, "rollout stuck: " + reasonProgressDeadlineExceeded
	}

	if workload.desired == 0 {
		return checkerdef.StatusWarning, "workload is scaled to zero (0 desired replicas)"
	}

	if workload.ready == 0 {
		return checkerdef.StatusDown, fmt.Sprintf("no ready replicas (0/%d ready)", workload.desired)
	}

	if workload.ready < workload.desired {
		return checkerdef.StatusWarning, fmt.Sprintf("partially ready (%d/%d ready)", workload.ready, workload.desired)
	}

	return checkerdef.StatusUp, ""
}

// classifyFetchError maps a workload Get error to a Result. NotFound → down
// (the workload no longer exists, per Q1); deadline → timeout; everything else
// → down. Unlike checkdocker's handleInspectError (which folds everything to
// down without a NotFound branch), we add the explicit IsNotFound check.
func classifyFetchError(ctx context.Context, err error, start time.Time) *checkerdef.Result {
	if apierrors.IsNotFound(err) {
		return &checkerdef.Result{
			Status:   checkerdef.StatusDown,
			Duration: time.Since(start),
			Metrics:  map[string]any{metricQueryTimeMs: durationMs(time.Since(start))},
			Output:   map[string]any{checkerdef.OutputKeyError: "workload not found"},
		}
	}

	if ctx.Err() != nil {
		return &checkerdef.Result{
			Status:   checkerdef.StatusTimeout,
			Duration: time.Since(start),
			Metrics:  map[string]any{metricQueryTimeMs: durationMs(time.Since(start))},
			Output:   map[string]any{checkerdef.OutputKeyError: "connection timeout"},
		}
	}

	return &checkerdef.Result{
		Status:   checkerdef.StatusDown,
		Duration: time.Since(start),
		Metrics:  map[string]any{metricQueryTimeMs: durationMs(time.Since(start))},
		Output:   map[string]any{checkerdef.OutputKeyError: "workload fetch failed: " + err.Error()},
	}
}

// errorResult builds a StatusError result (used for client/auth/resolver
// failures that are misconfigurations rather than workload-down signals).
func errorResult(start time.Time, err error) *checkerdef.Result {
	return &checkerdef.Result{
		Status:   checkerdef.StatusError,
		Duration: time.Since(start),
		Output:   map[string]any{checkerdef.OutputKeyError: err.Error()},
	}
}

// derefReplicas returns the desired replica count, treating a nil pointer as 0
// (the API server defaults spec.replicas to 1, but a nil guard is cheap).
func derefReplicas(r *int32) int32 {
	if r == nil {
		return 0
	}

	return *r
}

// containerImages collects the container images from a pod template, for the
// output. Preallocated since the count is known.
func containerImages(containers []corev1.Container) []string {
	images := make([]string, 0, len(containers))
	for i := range containers {
		images = append(images, containers[i].Image)
	}

	return images
}

func durationMs(duration time.Duration) float64 {
	return float64(duration.Microseconds()) / microsecondsPerMilli
}
