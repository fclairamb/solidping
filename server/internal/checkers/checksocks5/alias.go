package checksocks5

import checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checksocks5/config"

// SOCKS5Config is this check's configuration. It lives in the light `config`
// sub-package; this alias keeps `checksocks5.SOCKS5Config` call sites short.
type SOCKS5Config = checkconfig.SOCKS5Config
