package main

import (
	"context"
	"fmt"
	"time"
)

// uptimeKuma drives Uptime Kuma 2.x through the Socket.IO events of its own
// dashboard: it has no REST API to create monitors.
type uptimeKuma struct{}

const (
	kumaPort     = 3001
	kumaUser     = "bench"
	kumaPassword = "bench-First-Pass-1"
)

func (uptimeKuma) app(name, image string, db database, dbHost string) *containerSpec {
	env := []string{"UPTIME_KUMA_DB_TYPE=" + string(db)}

	if db == dbMariaDB {
		env = append(env,
			"UPTIME_KUMA_DB_HOSTNAME="+dbHost, "UPTIME_KUMA_DB_PORT=3306", "UPTIME_KUMA_DB_NAME="+dbName,
			"UPTIME_KUMA_DB_USERNAME="+dbName, "UPTIME_KUMA_DB_PASSWORD="+dbPassword)
	}

	return &containerSpec{name: name, image: image, env: env, publish: kumaPort}
}

func (uptimeKuma) ready(ctx context.Context, baseURL string) bool {
	return answersOK(ctx, baseURL+"/api/entry-page")
}

func (uptimeKuma) sqlitePath() string { return "/app/data/kuma.db" }

func (uptimeKuma) storedQuery() string { return "SELECT COUNT(*) FROM heartbeat WHERE status = 1" }

func (uptimeKuma) seed(ctx context.Context, baseURL string, urls []string, interval time.Duration) error {
	socket, err := dialSocketIO(ctx, baseURL)
	if err != nil {
		return err
	}
	// Closed after seeding: no dashboard stays open during the measure, on
	// either side.
	defer socket.close()

	// Emitted once every handler is registered: an event sent earlier is lost.
	if err := socket.waitEvent(ctx, "loginRequired"); err != nil {
		return err
	}

	if err := socket.callOK(ctx, "setup", kumaUser, kumaPassword); err != nil {
		return err
	}

	if err := socket.callOK(ctx, "login",
		map[string]any{"username": kumaUser, passwordField: kumaPassword, "token": ""}); err != nil {
		return err
	}

	for index, url := range urls {
		if err := socket.callOK(ctx, "add", kumaMonitor(fmt.Sprintf("Bench %d", index), url, interval)); err != nil {
			return err
		}
	}

	return nil
}

// kumaMonitor is what the "Add New Monitor" page sends for an HTTP monitor
// whose name, URL and interval are the only fields filled in: the
// monitorDefaults of src/pages/EditMonitor.vue (2.5.13). The page derives the
// timeout from the interval (80%).
func kumaMonitor(name, url string, interval time.Duration) map[string]any {
	seconds := int(interval / time.Second)

	return map[string]any{
		"type": "http", "name": name, "url": url, "method": "GET", "parent": nil,
		"interval": seconds, "retryInterval": seconds, "timeout": seconds * 8 / 10,
		"resendInterval": 0, "maxretries": 0, "retryOnlyOnStatusCodeFailure": false,
		"notificationIDList": map[string]any{}, "ignoreTls": false, "upsideDown": false,
		"expiryNotification": false, "domainExpiryNotification": true, "maxredirects": 10,
		"accepted_statuscodes": []string{"200-299"},
		"saveResponse":         false, "saveErrorResponse": true, "responseMaxLength": 1024,
		"dns_resolve_type": "A", "dns_resolve_server": "", "docker_container": "", "docker_host": nil,
		"proxyId": nil, "ipFamily": nil, "location": "world", "protocol": nil,
		"basic_auth_user": "", "basic_auth_pass": "", "bearer_token": "", "authMethod": nil,
		"oauth_auth_method": "client_secret_basic", "httpBodyEncoding": "json", "cacheBust": false,
		"mqttUsername": "", "mqttPassword": "", "mqttTopic": "", "mqttWebsocketPath": "",
		"mqttSuccessMessage": "", "mqttCheckType": "keyword",
		"kafkaProducerBrokers": []string{}, "kafkaProducerSaslOptions": map[string]any{"mechanism": "None"},
		"kafkaProducerSsl": false, "kafkaProducerAllowAutoTopicCreation": false,
		"gamedigGivenPortOnly": true, "gamedigToken": "", "remote_browser": nil, "screenshot_delay": 0,
		"rabbitmqNodes": []string{}, "rabbitmqUsername": "", "rabbitmqPassword": "",
		"conditions": []string{}, "system_service_name": "", "sshAuthMethod": "password",
		"ntpStratumThreshold": 5, "ntpTimeOffsetThreshold": 1000, "ntpRootDispersionThreshold": 500,
		"wsSubprotocol": "",
	}
}
