package discovery

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	pteroconfig "github.com/fclairamb/solidping/server/internal/checkers/checkpterodactyl/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Item keys of the checks suggested for a Pterodactyl server.
const (
	// ItemKeyPterodactylServer is the state check of the server.
	ItemKeyPterodactylServer = "server"
	// ItemKeyPterodactylGame is the game protocol check of its default
	// allocation (minecraft or a2s).
	ItemKeyPterodactylGame = "game"
)

// Check types and their labels for a server's game check.
const (
	checkTypePterodactyl = "pterodactyl"
	checkTypeMinecraft   = "minecraft"
	checkTypeA2S         = "a2s"
	editionBedrock       = "bedrock"
	ownedHost            = "config.host"
)

// Words of an egg name or a Docker image that tell the game. Only games whose
// query answers on the game port are matched: a check on the wrong port would
// be red from the first day, so anything else gets no game check (the state
// check still covers it).
//
//nolint:gochecknoglobals // read-only word lists
var (
	minecraftBedrockWords = []string{"bedrock", "pocketmine", "nukkit"}
	minecraftJavaWords    = []string{
		"minecraft", "paper", "spigot", "bukkit", "forge", "fabric", "bungeecord", "waterfall",
		"velocity", "sponge", "purpur", "folia",
	}
	sourceEngineWords = []string{
		"garry", "gmod", "counter-strike", "counter strike", "csgo", "cs:go", "cs2", "team fortress", "tf2",
		"insurgency", "left 4 dead", "l4d", "source engine", "srcds",
	}
)

//nolint:gochecknoinits // the built-in suggesters register with the registry, like the checkers
func init() {
	RegisterSuggester(checkerdef.CheckTypePterodactyl, SuggesterFunc(SuggestPterodactylFinding))
}

// SuggestPterodactylFinding turns a server listed by a pterodactyl check into
// a state check on the same panel (it depends on the source: a panel that
// does not answer says nothing about its servers) and, when the egg tells the
// game, a minecraft or a2s check on its default allocation (autonomous: the
// game answers whatever the panel does). The state check takes the panel's
// API key from the source when it is promoted. Facts are untrusted: the
// identifier must look like one, the host must be a hostname or an address.
func SuggestPterodactylFinding(source *models.Check, _ string, finding checkerdef.Finding) []SuggestedCheck {
	panelURL, _ := source.Config[pteroconfig.KeyURL].(string)
	identifier := factString(finding.Facts, pteroconfig.FactIdentifier)

	if panelURL == "" || !pteroconfig.ValidServerIdentifier(identifier) {
		return nil
	}

	// The server the source itself watches is not suggested again.
	if watched, _ := source.Config[pteroconfig.KeyServer].(string); watched == identifier {
		return nil
	}

	name := cleanDeviceName(factString(finding.Facts, pteroconfig.FactName))
	if name == "" {
		name = identifier
	}

	egg := cleanDeviceName(factString(finding.Facts, pteroconfig.FactEgg))
	meta := mustJSON(map[string]any{
		"node":       cleanDeviceName(factString(finding.Facts, pteroconfig.FactNode)),
		"egg":        egg,
		"status":     cleanDeviceName(factString(finding.Facts, pteroconfig.FactStatus)),
		"suspended":  finding.Facts[pteroconfig.FactSuspended] == true,
		"identifier": identifier,
	})

	seen := make(map[string]struct{})
	suggested := []SuggestedCheck{{
		GroupKey:   finding.Key,
		GroupLabel: name,
		Name:       name,
		Slug:       dedupSlug(seen, checkSlug(name, checkTypePterodactyl, 0)),
		Type:       checkTypePterodactyl,
		Config:     mustJSON(map[string]any{pteroconfig.KeyURL: panelURL, pteroconfig.KeyServer: identifier}),
		Metadata:   meta,
		ItemKey:    ItemKeyPterodactylServer,
		Owned:      []string{ownedName},
		Relation:   models.DiscoveryRelationDepends,
	}}

	if game := pterodactylGameCheck(finding, name, egg, seen); game != nil {
		game.Metadata = meta
		suggested = append(suggested, *game)
	}

	return suggested
}

// pterodactylGameCheck is the game protocol check of a server, nil when the
// egg does not tell a game whose query this can reach, or when the server
// has no usable address.
func pterodactylGameCheck(
	finding checkerdef.Finding, name, egg string, seen map[string]struct{},
) *SuggestedCheck {
	host := pterodactylGameHost(finding.Facts)

	port, ok := factPort(finding.Facts[pteroconfig.FactGamePort])
	if host == "" || !ok {
		return nil
	}

	hint := strings.ToLower(egg + " " + factString(finding.Facts, pteroconfig.FactDockerImage))
	config := map[string]any{cfgKeyHost: host, cfgKeyPort: port}

	var checkType string

	switch {
	case containsAny(hint, minecraftBedrockWords):
		checkType = checkTypeMinecraft
		config["edition"] = editionBedrock
	case containsAny(hint, minecraftJavaWords):
		checkType = checkTypeMinecraft
	case containsAny(hint, sourceEngineWords):
		checkType = checkTypeA2S
	default:
		return nil
	}

	return &SuggestedCheck{
		GroupKey:   finding.Key,
		GroupLabel: name,
		Name:       fmt.Sprintf("%s · %s", name, strings.ToUpper(checkType)),
		Slug:       dedupSlug(seen, checkSlug(name, checkType, port)),
		Type:       checkType,
		Config:     mustJSON(config),
		ItemKey:    ItemKeyPterodactylGame,
		Owned:      []string{ownedName, ownedHost, ownedPort},
		Relation:   models.DiscoveryRelationAutonomous,
	}
}

// pterodactylGameHost is the address players reach the server on: the alias
// of its allocation, its IP unless it is a wildcard, else the node's SFTP
// host (the node FQDN). "" when none is usable.
func pterodactylGameHost(facts map[string]any) string {
	for _, key := range []string{pteroconfig.FactGameIPAlias, pteroconfig.FactGameIP, pteroconfig.FactSFTPHost} {
		value := strings.TrimSpace(factString(facts, key))
		if value == "" {
			continue
		}

		if addr, err := netip.ParseAddr(value); err == nil {
			if addr.IsUnspecified() {
				continue
			}

			return addr.String()
		}

		if host := CleanHostname(value); host != "" && strings.Contains(host, ".") {
			return host
		}
	}

	return ""
}

// containsAny reports whether text contains one of words.
func containsAny(text string, words []string) bool {
	for _, word := range words {
		if strings.Contains(text, word) {
			return true
		}
	}

	return false
}
