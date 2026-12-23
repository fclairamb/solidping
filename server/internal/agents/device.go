package agents

import (
	"encoding/base32"
	"encoding/hex"
	"errors"
	"strings"
)

// A device is an agent too small to be given an enrollment token: an ESP32
// board shows a short code, an admin types it in the dashboard, and the board
// enrolls with the key the code stands for. The code is derived from the
// device's Ed25519 public key, so it names one key and holds no secret: only
// the holder of the private half can use an approval.

// deviceCodeAlphabet is Crockford's base32: no I, L, O or U to misread.
const deviceCodeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// deviceCodeLen is the number of characters of a device code, 60 bits: too
// many to grind a second key that has the same code.
const deviceCodeLen = 12

// deviceCodeGroup is how many characters a displayed code has between dashes.
const deviceCodeGroup = 4

// deviceFingerprintLen is how many hex characters of the key fingerprint those
// 60 bits are.
const deviceFingerprintLen = 15

// deviceTokenPrefix separates the stored hash of an approved code from the
// hash of an enrollment token: neither can be presented as the other.
const deviceTokenPrefix = "device-code:"

// ErrInvalidDeviceCode is returned for a string that is not a device code.
var ErrInvalidDeviceCode = errors.New("a device code is 12 letters and digits, like 7K3M-Q9WD-2HXA")

//nolint:gochecknoglobals // stateless encoder
var deviceCodeEncoding = base32.NewEncoding(deviceCodeAlphabet).WithPadding(base32.NoPadding)

// DeviceCode returns the code of a device from its base64 Ed25519 public key:
// the first 60 bits of the SHA-256 KeyFingerprint shows, as XXXX-XXXX-XXXX.
func DeviceCode(publicKeyB64 string) string {
	raw, err := hex.DecodeString(KeyFingerprint(publicKeyB64))
	if err != nil {
		return ""
	}

	code := deviceCodeEncoding.EncodeToString(raw)[:deviceCodeLen]

	return code[:deviceCodeGroup] + "-" + code[deviceCodeGroup:2*deviceCodeGroup] + "-" + code[2*deviceCodeGroup:]
}

// NormalizeDeviceCode reads a code as a person types it (any case, spaces and
// dashes ignored, O for 0, I and L for 1) and returns it as DeviceCode does.
func NormalizeDeviceCode(input string) (string, error) {
	code := strings.NewReplacer("-", "", " ", "", "O", "0", "I", "1", "L", "1").Replace(strings.ToUpper(input))

	if len(code) != deviceCodeLen {
		return "", ErrInvalidDeviceCode
	}

	for _, char := range code {
		if !strings.ContainsRune(deviceCodeAlphabet, char) {
			return "", ErrInvalidDeviceCode
		}
	}

	return code[:deviceCodeGroup] + "-" + code[deviceCodeGroup:2*deviceCodeGroup] + "-" + code[2*deviceCodeGroup:], nil
}

// HashDeviceCode is the enrollment token hash an approved device code is
// stored under. The code must be normalized.
func HashDeviceCode(code string) string {
	return HashEnrollmentToken(deviceTokenPrefix + code)
}

// DeviceFingerprintPrefix returns the start of the key fingerprint of the
// device a normalized code stands for.
func DeviceFingerprintPrefix(code string) (string, error) {
	// 12 characters are 60 bits. Padded to 13 (65 bits) they decode to 8 bytes,
	// whose first 60 bits are the code's.
	raw, err := deviceCodeEncoding.DecodeString(strings.ReplaceAll(code, "-", "") + "0")
	if err != nil {
		return "", ErrInvalidDeviceCode
	}

	return hex.EncodeToString(raw)[:deviceFingerprintLen], nil
}
