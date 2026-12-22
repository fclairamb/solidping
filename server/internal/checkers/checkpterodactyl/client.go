package checkpterodactyl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/version"
)

// maxResponseBytes caps a Client API response. A page of 100 servers with
// their allocations stays well under it.
const maxResponseBytes = 4 * 1024 * 1024

// Run-time failures of the Client API, classified with errors.Is.
var (
	// ErrKeyRefused: the panel answered 401 or 403. The key is wrong, revoked,
	// or not a Client API key (an Application key, ptla_, is refused here).
	ErrKeyRefused = errors.New("the panel refused the API key")
	// ErrServerNotFound: the panel answered 404 for the server, or the key
	// cannot see it.
	ErrServerNotFound = errors.New("server not found")
	// ErrNotAPanel: the URL answered, but not as a Pterodactyl Client API.
	ErrNotAPanel = errors.New("not a Pterodactyl Client API")
	// ErrRateLimited: the panel answered 429.
	ErrRateLimited = errors.New("the panel rate-limited the API key")
	// ErrStateConflict: the panel answered 409, which it does for a server
	// that is installing, suspended, transferring or restoring a backup.
	ErrStateConflict = errors.New("the server is not in a state that reports resources")
	// ErrUnexpectedStatus: any other non-2xx answer.
	ErrUnexpectedStatus = errors.New("unexpected HTTP status")
	// ErrResponseTooLarge: the answer is over maxResponseBytes.
	ErrResponseTooLarge = errors.New("response too large")
)

// apiClient calls the Client API of one panel.
type apiClient struct {
	cfg  *PterodactylConfig
	http *http.Client
}

// newAPIClient builds the client. The transport comes from the shared
// checkerdef helper, so the egress guard and a tunnel apply. Redirects are not
// followed: the key would follow them.
func newAPIClient(ctx context.Context, cfg *PterodactylConfig) *apiClient {
	return &apiClient{
		cfg: cfg,
		http: &http.Client{
			Timeout:   cfg.ResolveTimeout(),
			Transport: checkerdef.HTTPTransportFor(ctx, false),
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// get calls path (under /api/client) and decodes the JSON answer into out.
func (c *apiClient) get(ctx context.Context, path string, query url.Values, out any) error {
	target := c.cfg.BaseURL() + "/api/client" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)

	if version.UserAgent != "" {
		req.Header.Set("User-Agent", version.UserAgent)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}

	if len(body) > maxResponseBytes {
		return ErrResponseTooLarge
	}

	if statusErr := classifyStatus(resp.StatusCode, body); statusErr != nil {
		return statusErr
	}

	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%w: the answer is not JSON (%s)", ErrNotAPanel, err.Error())
	}

	return nil
}

// apiErrors is the error body of the Client API.
type apiErrors struct {
	Errors []struct {
		Code   string `json:"code"`
		Detail string `json:"detail"`
	} `json:"errors"`
}

// detailOf returns the first error detail of a Client API error body, "" when
// there is none. It is the panel's own text, kept short.
func detailOf(body []byte) string {
	var parsed apiErrors
	if json.Unmarshal(body, &parsed) != nil || len(parsed.Errors) == 0 {
		return ""
	}

	const maxDetail = 200

	detail := parsed.Errors[0].Detail
	if len(detail) > maxDetail {
		detail = detail[:maxDetail]
	}

	return detail
}

// classifyStatus maps a non-2xx status to its sentinel.
func classifyStatus(code int, body []byte) error {
	if code >= http.StatusOK && code < http.StatusMultipleChoices {
		return nil
	}

	var sentinel error

	switch code {
	case http.StatusUnauthorized, http.StatusForbidden:
		sentinel = ErrKeyRefused
	case http.StatusNotFound:
		sentinel = ErrServerNotFound
	case http.StatusConflict:
		sentinel = ErrStateConflict
	case http.StatusTooManyRequests:
		sentinel = ErrRateLimited
	default:
		sentinel = ErrUnexpectedStatus
	}

	if detail := detailOf(body); detail != "" {
		return fmt.Errorf("%w (HTTP %d: %s)", sentinel, code, detail)
	}

	return fmt.Errorf("%w (HTTP %d)", sentinel, code)
}

// account is GET /api/client/account.
type account struct {
	Object     string `json:"object"`
	Attributes struct {
		Admin bool `json:"admin"`
	} `json:"attributes"`
}

// serverList is GET /api/client.
type serverList struct {
	Object string         `json:"object"`
	Data   []serverObject `json:"data"`
	Meta   struct {
		Pagination struct {
			Total       int `json:"total"`
			CurrentPage int `json:"current_page"` //nolint:tagliatelle // Pterodactyl API
			TotalPages  int `json:"total_pages"`  //nolint:tagliatelle // Pterodactyl API
		} `json:"pagination"`
	} `json:"meta"`
}

// serverObject is one server of the Client API.
type serverObject struct {
	Object     string           `json:"object"`
	Attributes serverAttributes `json:"attributes"`
}

// serverAttributes are the fields of a server this check reads.
//
//nolint:tagliatelle // Pterodactyl API field names
type serverAttributes struct {
	Identifier             string `json:"identifier"`
	UUID                   string `json:"uuid"`
	Name                   string `json:"name"`
	Node                   string `json:"node"`
	IsNodeUnderMaintenance bool   `json:"is_node_under_maintenance"`
	Status                 string `json:"status"`
	IsSuspended            bool   `json:"is_suspended"`
	IsInstalling           bool   `json:"is_installing"`
	IsTransferring         bool   `json:"is_transferring"`
	DockerImage            string `json:"docker_image"`
	SFTPDetails            struct {
		IP   string `json:"ip"`
		Port int    `json:"port"`
	} `json:"sftp_details"`
	Limits struct {
		Memory int64 `json:"memory"`
		Disk   int64 `json:"disk"`
		CPU    int64 `json:"cpu"`
	} `json:"limits"`
	Relationships struct {
		Allocations struct {
			Data []struct {
				Attributes allocation `json:"attributes"`
			} `json:"data"`
		} `json:"allocations"`
		Egg struct {
			Attributes struct {
				Name string `json:"name"`
			} `json:"attributes"`
		} `json:"egg"`
	} `json:"relationships"`
}

// allocation is one address and port of a server.
//
//nolint:tagliatelle // Pterodactyl API field names
type allocation struct {
	IP        string  `json:"ip"`
	IPAlias   *string `json:"ip_alias"`
	Port      int     `json:"port"`
	IsDefault bool    `json:"is_default"`
}

// stats is GET /api/client/servers/{server}/resources.
//
//nolint:tagliatelle // Pterodactyl API field names
type stats struct {
	Object     string `json:"object"`
	Attributes struct {
		CurrentState string `json:"current_state"`
		IsSuspended  bool   `json:"is_suspended"`
		Resources    struct {
			MemoryBytes    int64   `json:"memory_bytes"`
			CPUAbsolute    float64 `json:"cpu_absolute"`
			DiskBytes      int64   `json:"disk_bytes"`
			NetworkRxBytes int64   `json:"network_rx_bytes"`
			NetworkTxBytes int64   `json:"network_tx_bytes"`
			Uptime         int64   `json:"uptime"`
		} `json:"resources"`
	} `json:"attributes"`
}

// getAccount checks that the panel answers and accepts the key.
func (c *apiClient) getAccount(ctx context.Context) (*account, error) {
	var out account
	if err := c.get(ctx, "/account", nil, &out); err != nil {
		return nil, err
	}

	if out.Object != "user" {
		return nil, fmt.Errorf("%w: /api/client/account did not answer a user", ErrNotAPanel)
	}

	return &out, nil
}

// listServers returns one page (from 1) of the servers the key can see.
func (c *apiClient) listServers(ctx context.Context, page, perPage int) (*serverList, error) {
	query := url.Values{}
	query.Set("page", strconv.Itoa(page))
	query.Set("per_page", strconv.Itoa(perPage))
	query.Set("include", "allocations,egg")

	var out serverList
	if err := c.get(ctx, "", query, &out); err != nil {
		return nil, err
	}

	if out.Object != "list" {
		return nil, fmt.Errorf("%w: /api/client did not answer a list", ErrNotAPanel)
	}

	return &out, nil
}

// getServer returns one server.
func (c *apiClient) getServer(ctx context.Context, server string) (*serverAttributes, error) {
	var out serverObject
	if err := c.get(ctx, "/servers/"+url.PathEscape(server), nil, &out); err != nil {
		return nil, err
	}

	if out.Object != "server" {
		return nil, fmt.Errorf("%w: the server endpoint did not answer a server", ErrNotAPanel)
	}

	return &out.Attributes, nil
}

// getResources returns the live state and usage of one server.
func (c *apiClient) getResources(ctx context.Context, server string) (*stats, error) {
	var out stats
	if err := c.get(ctx, "/servers/"+url.PathEscape(server)+"/resources", nil, &out); err != nil {
		return nil, err
	}

	if out.Object != "stats" {
		return nil, fmt.Errorf("%w: the resources endpoint did not answer stats", ErrNotAPanel)
	}

	return &out, nil
}
