// Package kubernetes resolves a stored, encrypted "cluster connection"
// Integration to an authenticated Kubernetes clientset. It is the single
// decryption chokepoint for cluster credentials: both the `kubernetes` checker
// (server/internal/checkers/checkkubernetes) and, later, the Kubernetes
// discovery job call ResolveClientset rather than touching settings_private
// themselves.
//
// It mirrors server/internal/integrations/freebox/lanlookup.go — depending only
// on db.Service + credentials.Service keeps this package free of any handlers
// import (avoiding a layering inversion).
package kubernetes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
)

var (
	// ErrClusterNotFound is returned when the requested connection does not
	// exist, belongs to another organization, or is not a Kubernetes cluster
	// connection. It is deliberately coarse so callers can map any of those to
	// a single 404/422 without leaking which condition failed.
	ErrClusterNotFound = errors.New("kubernetes: cluster connection not found")

	// ErrEncryptionDisabled is returned when a connection carries an encrypted
	// secret but the credentials service has no master key configured, so the
	// token/kubeconfig cannot be decrypted.
	ErrEncryptionDisabled = errors.New("kubernetes: connection has encrypted credentials but encryption is disabled")

	// ErrMissingCredentials is returned when a non-in-cluster connection has
	// neither a token nor a kubeconfig to authenticate with.
	ErrMissingCredentials = errors.New("kubernetes: connection has no token or kubeconfig")

	// ErrMissingAPIServer is returned when a token-authenticated connection
	// does not specify an API server URL.
	ErrMissingAPIServer = errors.New("kubernetes: connection has no apiServer URL")
)

// ResolveClientset loads the Kubernetes cluster connection by UID, verifies it
// belongs to the org and is a kubernetes-type connection, decrypts its
// token/kubeconfig, builds a *rest.Config, and returns a clientset.
//
// This is the single place cluster secrets are decrypted. Both the checker and
// the discovery engine call it. The returned value is a kubernetes.Interface so
// tests can substitute a fake clientset via the package-level factory.
func ResolveClientset(
	ctx context.Context,
	dbSvc db.Service,
	creds credentials.Service,
	orgUID, clusterUID string,
) (kubernetes.Interface, error) {
	settings, priv, err := resolveClusterConnection(ctx, dbSvc, creds, orgUID, clusterUID)
	if err != nil {
		return nil, err
	}

	restCfg, err := BuildRestConfig(settings, priv)
	if err != nil {
		return nil, err
	}

	applyEgressGuard(ctx, restCfg)

	return clientsetFactory(restCfg)
}

// ErrConnectionOnAgent is returned on a private-location agent for a check that
// names a cluster connection: its credentials stay on the server.
var ErrConnectionOnAgent = errors.New(
	"kubernetes: a cluster connection cannot be used from a private location: " +
		"set inCluster instead of clusterUid and run the agent in the cluster")

// ResolveInCluster returns a clientset for the cluster this process runs in,
// with the service account of its pod. ErrInClusterDisabled unless the operator
// opted in with SP_K8S_ALLOW_IN_CLUSTER.
func ResolveInCluster(ctx context.Context) (kubernetes.Interface, error) {
	restCfg, err := BuildRestConfig(&models.KubernetesSettings{InCluster: true}, nil)
	if err != nil {
		return nil, err
	}

	applyEgressGuard(ctx, restCfg)

	return clientsetFactory(restCfg)
}

// ResolveOnAgent resolves the cluster of a check run by a private-location
// agent, which has no database: only its own cluster (an empty clusterUID).
func ResolveOnAgent(ctx context.Context, clusterUID string) (kubernetes.Interface, error) {
	if clusterUID != "" {
		return nil, ErrConnectionOnAgent
	}

	return ResolveInCluster(ctx)
}

// resolveClusterConnection loads the connection, verifies org + type, parses
// the public settings, and decrypts the secret half. Mirrors the freebox
// resolveGrantedFreeboxChannel helper but with no handler dependencies.
func resolveClusterConnection(
	ctx context.Context,
	dbSvc db.Service,
	creds credentials.Service,
	orgUID, clusterUID string,
) (*models.KubernetesSettings, *models.KubernetesPrivateSettings, error) {
	conn, err := dbSvc.GetChannel(ctx, clusterUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrClusterNotFound
		}

		return nil, nil, fmt.Errorf("get cluster connection: %w", err)
	}

	if conn.OrganizationUID != orgUID || conn.Type != models.ConnectionTypeKubernetes {
		return nil, nil, ErrClusterNotFound
	}

	settings, err := models.KubernetesSettingsFromJSONMap(conn.Settings)
	if err != nil {
		return nil, nil, fmt.Errorf("parse kubernetes settings: %w", err)
	}

	priv, err := resolvePrivateSettings(ctx, creds, conn)
	if err != nil {
		return nil, nil, err
	}

	return settings, priv, nil
}

// resolvePrivateSettings decrypts the token/kubeconfig stored on a cluster
// connection. Honors both the encrypted-private path and the plaintext fallback
// (credentials disabled), matching the integrations service's
// applySettingsEncryption fallback behavior.
func resolvePrivateSettings(
	ctx context.Context, creds credentials.Service, conn *models.Integration,
) (*models.KubernetesPrivateSettings, error) {
	if conn.SettingsPrivate != nil && *conn.SettingsPrivate != "" {
		// A plaintext envelope opens with no master key; only AES-GCM / sealed
		// envelopes require one — so a no-key self-hosted deployment can still
		// read a cluster's split-out token/kubeconfig.
		if credentials.RequiresKey(*conn.SettingsPrivate) && !creds.Enabled() {
			return nil, ErrEncryptionDisabled
		}

		decrypted, err := creds.DecryptForOrg(ctx, conn.OrganizationUID, *conn.SettingsPrivate)
		if err != nil {
			return nil, fmt.Errorf("decrypt kubernetes credentials: %w", err)
		}

		return models.KubernetesPrivateSettingsFromMap(decrypted), nil
	}

	// Plaintext fallback (credentials disabled): the same keys live on the
	// public Settings map (matching the integrations service's
	// applySettingsEncryption fallback behavior).
	return models.KubernetesPrivateSettingsFromMap(conn.Settings), nil
}

// BuildRestConfig turns a cluster connection's public + secret settings into a
// *rest.Config. Three mutually exclusive auth shapes, in precedence order:
//
//  1. in-cluster (rest.InClusterConfig) when settings.InCluster is set, and
//     only if the deployment opted in (ErrInClusterDisabled otherwise);
//  2. a pasted kubeconfig when priv.Kubeconfig is set, after
//     ValidateKubeconfigSafe (no exec / auth-provider / file references);
//  3. apiServer URL + bearer token (+ CA cert / insecureSkipTLSVerify).
func BuildRestConfig(
	settings *models.KubernetesSettings, priv *models.KubernetesPrivateSettings,
) (*rest.Config, error) {
	if settings == nil {
		settings = &models.KubernetesSettings{}
	}

	if priv == nil {
		priv = &models.KubernetesPrivateSettings{}
	}

	if settings.InCluster {
		// The pod's own service-account token is reachable only when the
		// operator opted in (SP_K8S_ALLOW_IN_CLUSTER); never on SaaS.
		if !InClusterAllowed() {
			return nil, ErrInClusterDisabled
		}

		cfg, err := inClusterConfig()
		if err != nil {
			return nil, fmt.Errorf("load in-cluster config: %w", err)
		}

		return cfg, nil
	}

	if priv.Kubeconfig != "" {
		// Reject exec / auth-provider / file references before client-go
		// sees the kubeconfig: RESTConfigFromKubeConfig would carry an exec
		// plugin onto the rest.Config and run its command on the first call.
		if err := ValidateKubeconfigSafe(priv.Kubeconfig); err != nil {
			return nil, err
		}

		cfg, err := clientcmd.RESTConfigFromKubeConfig([]byte(priv.Kubeconfig))
		if err != nil {
			return nil, fmt.Errorf("parse kubeconfig: %w", err)
		}

		// Belt and braces: never hand a plugin to the transport.
		cfg.ExecProvider = nil
		cfg.AuthProvider = nil

		return cfg, nil
	}

	return buildTokenConfig(settings, priv)
}

// buildTokenConfig builds a rest.Config from an apiServer URL + bearer token.
func buildTokenConfig(
	settings *models.KubernetesSettings, priv *models.KubernetesPrivateSettings,
) (*rest.Config, error) {
	if settings.APIServer == "" {
		return nil, ErrMissingAPIServer
	}

	if priv.Token == "" {
		return nil, ErrMissingCredentials
	}

	cfg := &rest.Config{
		Host:        settings.APIServer,
		BearerToken: priv.Token,
	}

	cfg.Insecure = settings.InsecureSkipTLSVerify

	if !settings.InsecureSkipTLSVerify && settings.CACert != "" {
		cfg.CAData = []byte(settings.CACert)
	}

	return cfg, nil
}

// applyEgressGuard routes a rest.Config through the egress guard carried by
// ctx (spec 2026-09-25-19). A `kubernetes` check executing on a worker carries
// that worker's guard: the API server is a user-chosen target, so under an
// enforcing policy every connection to it dials through the guard (client-go
// negotiates TLS above Dial).
//
// The proxy is switched off too: client-go otherwise defaults to
// http.ProxyFromEnvironment, and with HTTPS_PROXY set the only connection the
// guard would ever see is the one to the proxy, which then reaches the API
// server on our behalf (that also overrides a kubeconfig proxy-url). Discovery
// (scan-start probe and scan job) and the connection test put the process
// guard on their context too (spec 2026-10-16-10). A nil or permissive guard
// leaves the config unchanged.
func applyEgressGuard(ctx context.Context, restCfg *rest.Config) {
	guard := egress.FromContext(ctx)
	if !guard.Enforcing() {
		return
	}

	restCfg.Dial = guard.DialContext
	restCfg.Proxy = func(*http.Request) (*url.URL, error) { return nil, nil } //nolint:nilnil // nil URL = no proxy
}

// inClusterConfig is indirected so tests can exercise the InCluster branch of
// BuildRestConfig without running inside a real pod.
//
//nolint:gochecknoglobals // test seam, mirrors clientsetFactory below.
var inClusterConfig = rest.InClusterConfig
