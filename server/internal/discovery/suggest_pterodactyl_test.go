package discovery

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

func pterodactylSource(server string) *models.Check {
	source := models.NewCheck("org", "panel", "pterodactyl")
	source.Config = models.JSONMap{"url": "https://panel.acme.com", "discovery": map[string]any{}}

	if server != "" {
		source.Config["server"] = server
	}

	return source
}

func pterodactylFinding(facts map[string]any) checkerdef.Finding {
	base := map[string]any{
		"identifier": "1a2b3c4d", "name": "Survival", "node": "node-1", "egg": "Paper",
		"dockerImage": "ghcr.io/acme/yolks:java_21", "status": "", "suspended": false,
		"sftpHost": "node1.acme.com", "gameIp": "203.0.113.10", "gamePort": float64(25565),
	}

	for key, value := range facts {
		if value == nil {
			delete(base, key)

			continue
		}

		base[key] = value
	}

	return checkerdef.Finding{Key: "uuid:1a2b3c4d-0000", Label: "Survival", Facts: base}
}

func decodeConfig(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()

	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))

	return out
}

func TestSuggestPterodactylMinecraftJava(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	suggested := SuggestPterodactylFinding(pterodactylSource(""), "", pterodactylFinding(nil))
	r.Len(suggested, 2)

	server := suggested[0]
	r.Equal("pterodactyl", server.Type)
	r.Equal(ItemKeyPterodactylServer, server.ItemKey)
	r.Equal(models.DiscoveryRelationDepends, server.Relation)
	r.Equal("uuid:1a2b3c4d-0000", server.GroupKey)
	r.Equal("Survival", server.Name)
	r.Equal(map[string]any{"url": "https://panel.acme.com", "server": "1a2b3c4d"}, decodeConfig(t, server.Config))
	r.NotContains(string(server.Config), "apiKey")

	game := suggested[1]
	r.Equal("minecraft", game.Type)
	r.Equal(ItemKeyPterodactylGame, game.ItemKey)
	r.Equal(models.DiscoveryRelationAutonomous, game.Relation)
	r.Equal(map[string]any{"host": "203.0.113.10", "port": float64(25565)}, decodeConfig(t, game.Config))
	r.Equal("Survival · MINECRAFT", game.Name)
	r.NotEqual(server.Slug, game.Slug)

	var meta map[string]any
	r.NoError(json.Unmarshal(game.Metadata, &meta))
	r.Equal("Paper", meta["egg"])
	r.Equal("node-1", meta["node"])
}

func TestSuggestPterodactylGames(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		facts    map[string]any
		wantType string
		wantHost string
		edition  string
	}{
		{
			name: "bedrock", facts: map[string]any{"egg": "Vanilla Bedrock"},
			wantType: "minecraft", wantHost: "203.0.113.10", edition: "bedrock",
		},
		{
			name: "source engine", facts: map[string]any{"egg": "Garrys Mod", "gamePort": float64(27015)},
			wantType: "a2s", wantHost: "203.0.113.10",
		},
		{
			name: "image tells the game", facts: map[string]any{"egg": "Custom", "dockerImage": "acme/srcds"},
			wantType: "a2s", wantHost: "203.0.113.10",
		},
		{
			name: "alias wins", facts: map[string]any{"gameIpAlias": "play.acme.com"},
			wantType: "minecraft", wantHost: "play.acme.com",
		},
		{
			name: "wildcard ip falls back on the node", facts: map[string]any{"gameIp": "0.0.0.0"},
			wantType: "minecraft", wantHost: "node1.acme.com",
		},
		{name: "unknown game", facts: map[string]any{"egg": "Rust", "dockerImage": "acme/rust"}},
		{name: "no port", facts: map[string]any{"gamePort": nil}},
		{name: "no usable host", facts: map[string]any{"gameIp": "0.0.0.0", "sftpHost": "localhost"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			suggested := SuggestPterodactylFinding(pterodactylSource(""), "", pterodactylFinding(tc.facts))

			if tc.wantType == "" {
				r.Len(suggested, 1)
				r.Equal("pterodactyl", suggested[0].Type)

				return
			}

			r.Len(suggested, 2)
			r.Equal(tc.wantType, suggested[1].Type)

			config := decodeConfig(t, suggested[1].Config)
			r.Equal(tc.wantHost, config["host"])

			if tc.edition != "" {
				r.Equal(tc.edition, config["edition"])
			} else {
				r.NotContains(config, "edition")
			}
		})
	}
}

func TestSuggestPterodactylRefuses(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// The server the source watches is not suggested again.
	r.Empty(SuggestPterodactylFinding(pterodactylSource("1a2b3c4d"), "", pterodactylFinding(nil)))

	// An identifier that does not look like one.
	r.Empty(SuggestPterodactylFinding(pterodactylSource(""), "", pterodactylFinding(map[string]any{"identifier": "../x"})))

	// A source without a URL.
	noURL := pterodactylSource("")
	delete(noURL.Config, "url")
	r.Empty(SuggestPterodactylFinding(noURL, "", pterodactylFinding(nil)))

	// A nameless server is named by its identifier.
	suggested := SuggestPterodactylFinding(pterodactylSource(""), "", pterodactylFinding(map[string]any{"name": ""}))
	r.Equal("1a2b3c4d", suggested[0].Name)
}

func TestPterodactylSuggesterRegistered(t *testing.T) {
	t.Parallel()

	_, ok := SuggesterFor(checkerdef.CheckTypePterodactyl)
	require.True(t, ok)
}
