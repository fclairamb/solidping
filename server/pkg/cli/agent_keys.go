package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/urfave/cli/v3"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// `solidping agent keys rotate` (issue #1177 part B): adds a new sealing
// identity on top of an agent identity, offline. The agent registers it at its
// next start, proving it holds both keys, and its blobs are re-wrapped.

const (
	flagKeysFile = "file"
	envAgentKeys = "SP_AGENT_KEYS"
)

// Errors of `solidping agent keys rotate`.
var (
	ErrAgentKeysNoInput = errors.New("no agent identity: pass --file, or set SP_AGENT_KEYS")
	ErrAgentKeysInvalid = errors.New("the agent identity holds no sealing key")
)

// agentKeysCommand is `solidping agent keys`.
func agentKeysCommand() *cli.Command {
	return &cli.Command{
		Name:  "keys",
		Usage: "The agent's own identity",
		Commands: []*cli.Command{
			{
				Name: "rotate",
				Usage: "Add a new sealing key to an agent identity (SP_AGENT_KEYS or --file). With --file the " +
					"file is rewritten; otherwise the new SP_AGENT_KEYS value is printed. The agent registers " +
					"the new key at its next start",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: flagKeysFile, Usage: "agent keys file to rewrite (SP_AGENT_KEYS_FILE)"},
				},
				Action: func(_ context.Context, cmd *cli.Command) error {
					return rotateAgentKeys(cmd.String(flagKeysFile), os.Getenv(envAgentKeys), os.Stdout)
				},
			},
		},
	}
}

// rotateAgentKeys reads the identity from file (or the base64 envValue), adds
// a sealing identity and writes it back to file, or prints the new
// SP_AGENT_KEYS value.
func rotateAgentKeys(file, envValue string, out io.Writer) error {
	var raw []byte

	switch {
	case file != "":
		content, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("read %s: %w", file, err)
		}

		raw = content
	case envValue != "":
		decoded, err := base64.StdEncoding.DecodeString(envValue)
		if err != nil {
			return fmt.Errorf("decode SP_AGENT_KEYS: %w", err)
		}

		raw = decoded
	default:
		return ErrAgentKeysNoInput
	}

	rotated, recipient, err := addSealingIdentity(raw)
	if err != nil {
		return err
	}

	fingerprint := credentials.RecipientFingerprint(recipient)

	if file != "" {
		if writeErr := agents.WriteFileAtomic(file, rotated); writeErr != nil {
			return writeErr
		}

		_, err = fmt.Fprintf(out, "New sealing key added to %s (fingerprint %s): restart the agent to register it\n",
			file, fingerprint)

		return err
	}

	_, err = fmt.Fprintf(out, "# new sealing key fingerprint: %s\n# store this value as the agent's secret, "+
		"then restart the agent\nSP_AGENT_KEYS=%s\n", fingerprint, base64.StdEncoding.EncodeToString(rotated))

	return err
}

// addSealingIdentity adds a sealing identity on top of an identity JSON,
// keeping every other field as it is. It returns the new JSON and the new
// public key.
func addSealingIdentity(raw []byte) ([]byte, string, error) {
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, "", fmt.Errorf("parse the agent identity: %w", err)
	}

	var keys agents.AgentKeys
	if err := json.Unmarshal(raw, &keys); err != nil {
		return nil, "", fmt.Errorf("parse the agent identity: %w", err)
	}

	if len(keys.SealingIdentityList()) == 0 {
		return nil, "", ErrAgentKeysInvalid
	}

	recipient, err := keys.AddSealingIdentity()
	if err != nil {
		return nil, "", err
	}

	fields["sealingIdentities"] = keys.SealingIdentities

	out, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return nil, "", fmt.Errorf("serialize the agent identity: %w", err)
	}

	return out, recipient, nil
}
