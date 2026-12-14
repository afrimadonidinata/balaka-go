package security

import (
	"bytes"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strings"
)

const MaxLogo = 2 << 20
const header = "ENCF\x01"

func EncryptFile(key string, data []byte) ([]byte, error) {
	g, err := aead(key)
	if err != nil {
		return nil, err
	}
	return g.Seal([]byte(header), nil, data, nil), nil
}

func DecryptFile(key string, data []byte) ([]byte, error) {
	g, err := aead(key)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(data, []byte(header)) || len(data) < len(header)+g.Overhead() {
		return nil, errors.New("invalid encrypted file")
	}
	return g.Open(nil, nil, data[len(header):], nil)
}

func ValidLogo(data []byte, declared string) bool {
	if len(data) == 0 || len(data) > MaxLogo || declared != "image/png" && declared != "image/jpeg" || http.DetectContentType(data) != declared {
		return false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 {
		return false
	}
	_, _, err = image.Decode(bytes.NewReader(data))
	return err == nil
}

func MaskID(key, value string) (string, error) {
	if strings.HasPrefix(value, "ENC:") {
		plain, err := Open(key, value)
		if err != nil {
			return "", err
		}
		value = plain
	}
	if value == "" {
		return "", nil
	}
	r := []rune(value)
	if len(r) <= 4 {
		return "****", nil
	}
	return string(r[:2]) + "****" + string(r[len(r)-2:]), nil
}
