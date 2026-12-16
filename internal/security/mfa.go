package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // RFC 6238 with the Java reference's SHA-1 authenticator profile.
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

func RandomBase32(size int) string {
	b := make([]byte, size)
	rand.Read(b)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
}

func TOTP(secret string, step int64) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if err != nil || len(key) == 0 {
		return "", errors.New("invalid TOTP secret")
	}
	mac := hmac.New(sha1.New, key)
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(step)))
	sum := mac.Sum(nil)
	n := binary.BigEndian.Uint32(sum[sum[len(sum)-1]&15:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000), nil
}

// MatchStep permits one step of clock drift and rejects replays.
func MatchStep(secret, code string, now, last int64) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	for _, step := range []int64{now, now - 1, now + 1} {
		expected, err := TOTP(secret, step)
		if err == nil && step > last && subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func ValidateEncryptionKey(key string) error {
	_, err := aead(key)
	if err != nil {
		return errors.New("APP_ENCRYPTION_KEY must encode 32 bytes in base64")
	}
	return nil
}

func aead(key string) (cipher.AEAD, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(key))
	if err != nil || len(raw) != 32 {
		return nil, errors.New("invalid encryption key")
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Seal and Open match EncryptedStringConverter's ENC:base64(nonce || ciphertext || tag).
func Seal(key, value string) (string, error) {
	g, err := aead(key)
	if err != nil {
		return "", err
	}
	return "ENC:" + base64.StdEncoding.EncodeToString(g.Seal(nil, nil, []byte(value), nil)), nil
}
func Open(key, value string) (string, error) {
	g, err := aead(key)
	if err != nil {
		return "", err
	}
	encoded, ok := strings.CutPrefix(value, "ENC:")
	if !ok {
		return "", errors.New("missing encrypted prefix")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	plain, err := g.Open(nil, nil, raw, nil)
	return string(plain), err
}
