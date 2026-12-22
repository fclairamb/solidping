package config

// FindingKeyPrefix starts the key of a server finding: the key is the
// server's UUID, which never changes.
const FindingKeyPrefix = "uuid:"

// Facts of a server finding: written by the checker's listing, read by the
// suggester of the discovery package. Facts come from the panel: untrusted.
const (
	FactIdentifier  = "identifier"
	FactName        = "name"
	FactNode        = "node"
	FactEgg         = "egg"
	FactDockerImage = "dockerImage"
	FactStatus      = "status"
	FactSuspended   = "suspended"
	FactSFTPHost    = "sftpHost"
	FactGameIP      = "gameIp"
	FactGameIPAlias = "gameIpAlias"
	FactGamePort    = "gamePort"
)

// ValidServerIdentifier reports whether value can be a server identifier.
func ValidServerIdentifier(value string) bool {
	return serverIdentifier.MatchString(value)
}
