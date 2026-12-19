package checkkubernetes_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ktypes "k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkkubernetes"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
)

var errNoCluster = errors.New("no cluster")

func workload(uid, name string, labels map[string]string) *appsv1.Deployment {
	replicas := int32(2)

	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{UID: ktypes.UID(uid), Name: name, Namespace: "prod"},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "nginx:1.27"}}},
			},
		},
		Status: appsv1.DeploymentStatus{ReadyReplicas: 2, AvailableReplicas: 2},
	}
}

func cluster() kubernetes.Interface {
	return fake.NewSimpleClientset(
		workload("uid-api", "api", map[string]string{"app": "api"}),
		workload("uid-web", "web", map[string]string{"app": "web"}),
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "web-lb", Namespace: "prod"},
			Spec: corev1.ServiceSpec{
				Type: corev1.ServiceTypeLoadBalancer, Selector: map[string]string{"app": "web"},
				Ports: []corev1.ServicePort{{Port: 443}},
			},
			Status: corev1.ServiceStatus{LoadBalancer: corev1.LoadBalancerStatus{
				Ingress: []corev1.LoadBalancerIngress{{IP: "203.0.113.10"}},
			}},
		},
	)
}

// scanSuggestions is what the Kubernetes scan suggested for the workloads of
// a cluster: SuggestKubernetesChecks over each one, as its job did.
func scanSuggestions(t *testing.T, client kubernetes.Interface, clusterUID string) []discovery.SuggestedCheck {
	t.Helper()

	workloads, err := discovery.ListWorkloads(t.Context(), client, nil, 0, nil)
	require.NoError(t, err)

	var out []discovery.SuggestedCheck

	for i := range workloads {
		w := &workloads[i]
		input := &discovery.KubernetesSuggestInput{
			UID: w.UID, ClusterUID: clusterUID, Kind: w.Kind, Namespace: w.Namespace, Name: w.Name,
			Images: w.Images, DesiredReplicas: w.DesiredReplicas, ReadyReplicas: w.ReadyReplicas,
			AvailableReplicas: w.AvailableReplicas,
		}

		for _, cond := range w.Conditions {
			input.Conditions = append(input.Conditions, discovery.KubernetesCondition{
				Type: cond.Type, Status: cond.Status, Reason: cond.Reason,
			})
		}

		for _, endpoint := range w.Endpoints {
			input.Endpoints = append(input.Endpoints, discovery.KubernetesEndpoint{
				Address: endpoint.Address, Port: endpoint.Port, Scheme: endpoint.Scheme, Source: endpoint.Source,
			})
		}

		out = append(out, discovery.SuggestKubernetesChecks(input)...)
	}

	return out
}

// shape is what a suggestion stores, without what only listings add.
func shape(list []discovery.SuggestedCheck) []string {
	out := make([]string, 0, len(list))
	for i := range list {
		s := &list[i]
		out = append(out, fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s", s.GroupKey, s.GroupLabel, s.Name, s.Slug, s.Type,
			s.Config, s.Metadata))
	}

	return out
}

// The suggestions of a listing equal those of the scan for the same cluster;
// a promoted check depends on the cluster check (A8); the workload the
// source watches is not suggested again.
func TestDiscoverMatchesTheScan(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	client := cluster()
	ctx := checkkubernetes.WithResolver(t.Context(), func(context.Context, string) (kubernetes.Interface, error) {
		return client, nil
	})

	source := models.NewCheck("org", "cluster", string(checkerdef.CheckTypeKubernetes))
	source.Config = models.JSONMap{"clusterUid": "cluster-1", "namespace": "prod", "kind": "Deployment", "name": "other"}

	checker := &checkkubernetes.KubernetesChecker{}
	cfg := &checkkubernetes.KubernetesConfig{ClusterUID: "cluster-1", Namespace: "prod", Kind: "Deployment", Name: "other"}

	page, err := checker.Discover(ctx, cfg, "")
	r.NoError(err)
	r.Empty(page.Next)
	r.Len(page.Items, 2)
	r.Equal("uid-api", page.Items[0].Key)
	r.Equal("prod/api", page.Items[0].Label)
	r.NoError(checkerdef.ValidateFindings(page.Items))

	// The facts travel as JSON.
	raw, err := json.Marshal(page.Items)
	r.NoError(err)

	var items []checkerdef.Finding
	r.NoError(json.Unmarshal(raw, &items))

	var listed []discovery.SuggestedCheck
	for _, item := range items {
		suggested := discovery.SuggestKubernetesFinding(source, "", item)
		for i := range suggested {
			r.Equal(models.DiscoveryRelationDepends, suggested[i].Relation)
			r.NotEmpty(suggested[i].ItemKey)
		}

		listed = append(listed, suggested...)
	}

	r.ElementsMatch(shape(scanSuggestions(t, client, "cluster-1")), shape(listed))
	r.Len(listed, 3, "api, web and its https endpoint")

	// The source's own workload is not suggested.
	source.Config["name"] = "api"
	r.Empty(discovery.SuggestKubernetesFinding(source, "", items[0]))

	// Past the cursor.
	page, err = checker.Discover(ctx, cfg, "uid-api")
	r.NoError(err)
	r.Len(page.Items, 1)
}

func TestDiscoverErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	checker := &checkkubernetes.KubernetesChecker{}
	cfg := &checkkubernetes.KubernetesConfig{ClusterUID: "c", Namespace: "prod", Kind: "Deployment", Name: "x"}

	ctx := checkkubernetes.WithResolver(t.Context(), func(context.Context, string) (kubernetes.Interface, error) {
		return nil, errNoCluster
	})

	_, err := checker.Discover(ctx, cfg, "")
	r.ErrorIs(err, errNoCluster)

	_, err = checker.Discover(ctx, nil, "")
	r.Error(err)
}

// A cluster with more workloads than a page holds is listed page by page;
// a workload with huge facts keeps its identity.
func TestDiscoverPages(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	objects := make([]runtime.Object, 0, checkerdef.MaxFindingsPerPage+1)
	for i := range checkerdef.MaxFindingsPerPage + 1 {
		objects = append(objects, workload(fmt.Sprintf("uid-%04d", i), fmt.Sprintf("w%04d", i), nil))
	}

	client := fake.NewSimpleClientset(objects...)
	ctx := checkkubernetes.WithResolver(t.Context(), func(context.Context, string) (kubernetes.Interface, error) {
		return client, nil
	})

	checker := &checkkubernetes.KubernetesChecker{}
	cfg := &checkkubernetes.KubernetesConfig{ClusterUID: "c", Namespace: "prod", Kind: "Deployment", Name: "x"}

	page, err := checker.Discover(ctx, cfg, "")
	r.NoError(err)
	r.Len(page.Items, checkerdef.MaxFindingsPerPage)
	r.Equal("uid-0199", page.Next)

	page, err = checker.Discover(ctx, cfg, page.Next)
	r.NoError(err)
	r.Len(page.Items, 1)
	r.Empty(page.Next)

	huge := &discovery.DiscoveredWorkload{UID: "u", Kind: "Deployment", Namespace: "prod", Name: fmt.Sprintf("%0250d", 0)}
	for i := range 8 {
		huge.Images = append(huge.Images, fmt.Sprintf("%0600d", i))
	}

	finding := checkkubernetes.WorkloadFinding(huge)
	r.NoError(checkerdef.ValidateFindings([]checkerdef.Finding{finding}))
	r.Empty(finding.Facts[discovery.FactImages])
}
