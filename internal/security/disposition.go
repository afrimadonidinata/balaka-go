package security

import (
	"fmt"
	"strings"
	"unicode"
)

// DownloadName keeps path components and control characters out of headers.
func DownloadName(filename string) string {
	name := strings.Map(func(r rune) rune {
		switch {
		case r == 0:
			return -1
		case unicode.IsControl(r) || strings.ContainsRune("/\\<>:\"|?*", r):
			return '_'
		}
		return r
	}, filename)
	if strings.Trim(name, ". ") == "" {
		return "download"
	}
	chars := []rune(name)
	if len(chars) <= 200 {
		return name
	}
	end := 200
	ext := ""
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		suffix := []rune(name[i:])
		if len(suffix) < 20 {
			end -= len(suffix)
			ext = string(suffix)
		}
	}
	return string(chars[:end]) + ext
}

func Attachment(filename string) string { return disposition("attachment", filename) }
func Inline(filename string) string     { return disposition("inline", filename) }

func disposition(kind, filename string) string {
	name := DownloadName(filename)
	fallback := strings.Map(func(r rune) rune {
		if r > 126 {
			return '_'
		}
		return r
	}, name)
	// RFC 8187 attr-char excludes quotes, percent and delimiters.
	var encoded strings.Builder
	for i := 0; i < len(name); i++ {
		b := name[i]
		if b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || strings.IndexByte("!#$&+-.^_\x60|~", b) >= 0 {
			encoded.WriteByte(b)
		} else {
			fmt.Fprintf(&encoded, "%%%02X", b)
		}
	}
	return kind + "; filename=\"" + fallback + "\"; filename*=UTF-8''" + encoded.String()
}
