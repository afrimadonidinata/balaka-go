package security

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestFileEncryption(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	other := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	original := []byte("private file")
	a, err := EncryptFile(key, original)
	if err != nil {
		t.Fatal(err)
	}
	b, err := EncryptFile(key, original)
	if err != nil || bytes.Equal(a, b) || !bytes.HasPrefix(a, []byte("ENCF\x01")) || len(a) != len(original)+33 {
		t.Fatal("Java envelope or nonce", err)
	}
	plain, err := DecryptFile(key, a)
	if err != nil || !bytes.Equal(plain, original) {
		t.Fatal(err)
	}
	if _, err = DecryptFile(other, a); err == nil {
		t.Fatal("accepted wrong key")
	}
	for _, i := range []int{0, 4, 5, len(a) - 1} {
		bad := bytes.Clone(a)
		bad[i] ^= 1
		if _, err = DecryptFile(key, bad); err == nil {
			t.Fatal("accepted tampering", i)
		}
	}
	for _, data := range [][]byte{nil, original, a[:20]} {
		if _, err = DecryptFile(key, data); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
}
func TestMaskID(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	for raw, want := range map[string]string{"": "", "123": "****", "1234": "****", "321234567810": "32****10"} {
		encrypted, e := Seal(key, raw)
		if e != nil {
			t.Fatal(e)
		}
		for _, v := range []string{raw, encrypted} {
			if got, err := MaskID(key, v); err != nil || got != want {
				t.Fatal("mask mismatch", err)
			}
		}
	}
	if got, err := MaskID(key, "ENC:broken"); err == nil || got != "" {
		t.Fatal("failed to protect malformed ciphertext")
	}
}
func TestLogoValidation(t *testing.T) {
	for _, v := range [][]byte{nil, []byte("text"), []byte("\x89PNG\r\n\x1a\n"), make([]byte, MaxLogo+1)} {
		if ValidLogo(v, "image/png") || ValidLogo(v, "image/jpeg") {
			t.Fatal("invalid upload accepted")
		}
	}
}
