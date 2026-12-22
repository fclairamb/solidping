// Package config holds the kubernetes check's configuration: the struct, its
// map parsing and serialization, its key constants and the whole offline rule
// set (ValidateSpec).
//
// It is deliberately free of the execution client the parent checkkubernetes package
// links, so `sp checks validate` can run the server's own validators against a
// config-as-code manifest without carrying a protocol driver. The parent keeps a
// type alias, so every existing call site is unaffected.
package config

import (
	"errors"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// Workload kinds supported in v1.
const (
	KindDeployment = "Deployment"
	KindReplicaSet = "ReplicaSet"
)

const (
	defaultTimeout = 10 * time.Second
	maxTimeout     = 30 * time.Second
)

// ErrClusterAmbiguous refuses a config that names a cluster connection and asks
// for the in-cluster account.
var ErrClusterAmbiguous = errors.New("cannot be set together with clusterUid")

// Config map keys — kept as constants so FromMap / GetConfig can't drift.
const (
	keyClusterUID = "clusterUid"
	keyInCluster  = "inCluster"
	keyNamespace  = "namespace"
	keyKind       = "kind"
	keyName       = "name"
	keyTimeout    = "timeout"
)

// KubernetesConfig holds the configuration for a workload replica-health check.
// The cluster is either "connection-backed" (ClusterUID refers to an
// integrations row of type `kubernetes` that owns the encrypted credentials) or
// the one the executing worker runs in (InCluster).
type KubernetesConfig struct {
	// ClusterUID references an integrations row with type "kubernetes".
	ClusterUID string `json:"clusterUid,omitempty"`
	// InCluster targets the cluster the executing worker runs in, with the
	// service account of its own pod: a private-location agent deployed in the
	// cluster needs no stored credentials. The worker's operator opts in with
	// SP_K8S_ALLOW_IN_CLUSTER. Exactly one of ClusterUID and InCluster is set.
	InCluster bool `json:"inCluster,omitempty"`
	// Namespace is the workload's namespace. Required.
	Namespace string `json:"namespace"`
	// Kind is the workload kind: "Deployment" or "ReplicaSet". Required.
	//
	// The `jsonschema` tag mirrors the Validate() switch below into the
	// generated JSON Schema (server/gen/checkerschema). Keep the two in step:
	// the tag is documentation, the switch is the rule.
	Kind string `json:"kind" jsonschema:"enum=Deployment,enum=ReplicaSet"`
	// Name is the workload name. Required.
	Name string `json:"name"`
	// Timeout caps the API call(s); default 10s, max 60s.
	Timeout time.Duration `json:"timeout,omitempty"`
}

// FromMap populates the configuration from a map (typically the JSONB `config`
// column shape).
func (c *KubernetesConfig) FromMap(configMap map[string]any) error {
	if v, ok := configMap[keyClusterUID].(string); ok {
		c.ClusterUID = v
	} else if configMap[keyClusterUID] != nil {
		return checkerdef.NewConfigError(keyClusterUID, "must be a string")
	}

	if v, ok := configMap[keyInCluster].(bool); ok {
		c.InCluster = v
	} else if configMap[keyInCluster] != nil {
		return checkerdef.NewConfigError(keyInCluster, "must be a boolean")
	}

	if v, ok := configMap[keyNamespace].(string); ok {
		c.Namespace = v
	} else if configMap[keyNamespace] != nil {
		return checkerdef.NewConfigError(keyNamespace, "must be a string")
	}

	if v, ok := configMap[keyKind].(string); ok {
		c.Kind = v
	} else if configMap[keyKind] != nil {
		return checkerdef.NewConfigError(keyKind, "must be a string")
	}

	if v, ok := configMap[keyName].(string); ok {
		c.Name = v
	} else if configMap[keyName] != nil {
		return checkerdef.NewConfigError(keyName, "must be a string")
	}

	if v, ok := configMap[keyTimeout].(string); ok {
		duration, err := time.ParseDuration(v)
		if err != nil {
			return checkerdef.NewConfigError(keyTimeout, "must be a valid duration string")
		}

		c.Timeout = duration
	} else if configMap[keyTimeout] != nil {
		return checkerdef.NewConfigError(keyTimeout, "must be a string")
	}

	return nil
}

// GetConfig serializes the config back to a map. The zero-valued timeout is
// omitted to keep the persisted JSONB tidy.
func (c *KubernetesConfig) GetConfig() map[string]any {
	cfg := map[string]any{
		keyNamespace: c.Namespace,
		keyKind:      c.Kind,
		keyName:      c.Name,
	}

	if c.InCluster {
		cfg[keyInCluster] = true
	} else {
		cfg[keyClusterUID] = c.ClusterUID
	}

	if c.Timeout != 0 {
		cfg[keyTimeout] = c.Timeout.String()
	}

	return cfg
}

// Validate ensures the configuration is well-formed. Performed without any
// network call — wire validation happens during Execute.
func (c *KubernetesConfig) Validate() error {
	if c.InCluster && c.ClusterUID != "" {
		return checkerdef.NewConfigError(keyInCluster, ErrClusterAmbiguous.Error())
	}

	if !c.InCluster && c.ClusterUID == "" {
		return checkerdef.NewRequiredConfigError(keyClusterUID)
	}

	if c.Namespace == "" {
		return checkerdef.NewRequiredConfigError(keyNamespace)
	}

	if c.Name == "" {
		return checkerdef.NewRequiredConfigError(keyName)
	}

	switch c.Kind {
	case KindDeployment, KindReplicaSet:
	default:
		return checkerdef.NewConfigErrorf(
			keyKind,
			"must be %q or %q, got %q", KindDeployment, KindReplicaSet, c.Kind,
		)
	}

	if c.Timeout != 0 && (c.Timeout <= 0 || c.Timeout > maxTimeout) {
		return checkerdef.NewConfigErrorf(
			keyTimeout, "must be > 0 and <= 30s, got %s", c.Timeout.String(),
		)
	}

	return nil
}

// SecretFields implements credentials.SecretFielder. The check config itself
// carries no secrets — the cluster token/kubeconfig lives on the referenced
// Integration. Returning an empty slice (rather than nil) makes the no-secret
// intent explicit.
func (c *KubernetesConfig) SecretFields() []string {
	return []string{}
}

// HostLocalField implements checkerdef.HostLocalTarget: an in-cluster check
// reads the cluster of the worker that executes it, so it never runs on a SaaS
// shared worker.
func (c *KubernetesConfig) HostLocalField() string {
	if c.InCluster {
		return keyInCluster
	}

	return ""
}

// SchemaExclusiveGroups implements checkerdef.SchemaExclusiveGrouper: the
// cluster is a connection or the worker's own, never both.
func (c *KubernetesConfig) SchemaExclusiveGroups() [][]string {
	return [][]string{{keyClusterUID, keyInCluster}}
}

// ResolveTimeout returns the per-execution timeout, defaulting to 10s.
func (c *KubernetesConfig) ResolveTimeout() time.Duration {
	if c.Timeout != 0 {
		return c.Timeout
	}

	return defaultTimeout
}

// Ensure KubernetesConfig satisfies the Config interface at compile time.
var _ checkerdef.Config = (*KubernetesConfig)(nil)
