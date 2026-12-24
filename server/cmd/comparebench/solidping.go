package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// solidPing drives SolidPing in production mode, through its public REST API.
type solidPing struct{}

const (
	solidPingPort          = 4000
	solidPingFirstPassword = "bench-First-Pass-1"
	solidPingPassword      = "bench-Second-Pass-2"
)

// passwordField is what both login APIs call it.
const passwordField = "password"

var errSolidPing = errors.New("solidping")

func (solidPing) app(name, image string, db database, dbHost string) *containerSpec {
	env := []string{
		// Uptime Kuma starts empty; so must SolidPing.
		"SP_SAMPLE_CHECKS=false",
		"SP_ADMIN_PASSWORD=" + solidPingFirstPassword,
		// A bench is not an install: keep it out of the usage statistics.
		"SP_I_USE_BUT_DONT_WANT_TO_HELP=true",
	}

	if db == dbPostgres {
		env = append(env, "SP_DB_TYPE=postgres",
			fmt.Sprintf("SP_DB_URL=postgres://%s:%s@%s:5432/%s?sslmode=disable", dbName, dbPassword, dbHost, dbName))
	}

	return &containerSpec{name: name, image: image, env: env, publish: solidPingPort}
}

func (solidPing) ready(ctx context.Context, baseURL string) bool {
	return answersOK(ctx, baseURL+"/api/mgmt/health")
}

func (solidPing) sqlitePath() string { return "/data/solidping.db" }

func (solidPing) storedQuery() string {
	return "SELECT COUNT(*) FROM results r JOIN checks c ON c.uid = r.check_uid " +
		"WHERE r.period_type = 'raw' AND r.status = 3 AND c.slug LIKE 'bench-%'"
}

func (s solidPing) seed(ctx context.Context, baseURL string, urls []string, interval time.Duration) error {
	// The admin account exists before the server is ready, or nearly.
	var token string

	err := waitUntil(ctx, "the first login", time.Minute, func() bool {
		var loginErr error

		token, loginErr = s.login(ctx, baseURL, solidPingFirstPassword)

		return loginErr == nil
	})
	if err != nil {
		return err
	}

	if err = s.post(ctx, baseURL+"/api/v1/auth/change-password", token, map[string]any{
		"currentPassword": solidPingFirstPassword, "newPassword": solidPingPassword,
	}, nil); err != nil {
		return err
	}

	token, err = s.login(ctx, baseURL, solidPingPassword)
	if err != nil {
		return err
	}

	if len(urls) == 0 {
		return nil
	}

	checks := make([]map[string]any, 0, len(urls))
	for index, url := range urls {
		checks = append(checks, map[string]any{
			"name": fmt.Sprintf("Bench %d", index), "slug": fmt.Sprintf("bench-%d", index),
			"type": "http", "enabled": true, "period": interval.String(), "config": map[string]any{"url": url},
		})
	}

	var imported struct {
		Created int             `json:"created"`
		Errors  json.RawMessage `json:"errors"`
	}

	if err := s.post(ctx, baseURL+"/api/v1/orgs/default/checks/import", token,
		map[string]any{"version": 2, "checks": checks}, &imported); err != nil {
		return err
	}

	if imported.Created != len(urls) {
		return fmt.Errorf("%w: created %d checks of %d: %.300s",
			errSolidPing, imported.Created, len(urls), imported.Errors)
	}

	return nil
}

func (s solidPing) login(ctx context.Context, baseURL, password string) (string, error) {
	var answer struct {
		AccessToken string `json:"accessToken"`
	}

	err := s.post(ctx, baseURL+"/api/v1/auth/login", "", map[string]any{
		"org": "default", "email": "admin@solidping.io", passwordField: password,
	}, &answer)

	return answer.AccessToken, err
}

func (solidPing) post(ctx context.Context, url, token string, body, answer any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := localHTTP().Do(req)
	if err != nil {
		return fmt.Errorf("post %s: %w", url, err)
	}

	defer func() { _ = resp.Body.Close() }()

	content, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read the answer of %s: %w", url, err)
	}

	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%w: %s answered %d: %.300s", errSolidPing, url, resp.StatusCode, content)
	}

	if answer == nil {
		return nil
	}

	if err := json.Unmarshal(content, answer); err != nil {
		return fmt.Errorf("decode the answer of %s: %w", url, err)
	}

	return nil
}
