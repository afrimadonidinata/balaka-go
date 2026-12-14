package security

import (
	"encoding/base32"
	"encoding/base64"
	"testing"
)

func TestTOTP(t *testing.T) {
	secret := base32.StdEncoding.EncodeToString([]byte("12345678901234567890"))
	for _, v := range []struct {
		unix int64
		want string
	}{{59, "287082"}, {1111111109, "081804"}, {1234567890, "005924"}, {2000000000, "279037"}} {
		step := v.unix / 30
		code, err := TOTP(secret, step)
		if err != nil || code != v.want {
			t.Fatal(v, code, err)
		}
		for _, delta := range []int64{-1, 0, 1} {
			if got, ok := MatchStep(secret, code, step+delta, -1); !ok || got != step {
				t.Fatal("clock drift", delta)
			}
		}
		if _, ok := MatchStep(secret, code, step, step); ok {
			t.Fatal("replayed step")
		}
		if _, ok := MatchStep(secret, code, step+2, -1); ok {
			t.Fatal("expired step")
		}
	}
}
func TestEncryptedString(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	text := RandomBase32(20)
	v, err := Seal(key, text)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := Seal(key, text)
	if v == w || v == text {
		t.Fatal("nonce reused")
	}
	if plain, err := Open(key, v); err != nil || plain != text {
		t.Fatal("round trip")
	}
	if _, err := Open(key, v[:10]+"!"+v[11:]); err == nil {
		t.Fatal("tampered ciphertext")
	}
	if _, err := Seal("", text); err == nil {
		t.Fatal("missing key")
	}
}
