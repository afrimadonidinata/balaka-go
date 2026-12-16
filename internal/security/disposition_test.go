package security

import (
	"mime"
	"strings"
	"testing"
)

func TestDownloadName(t *testing.T) {
	for input, want := range map[string]string{
		"": "download", "...": "download", "path/to\\file.txt": "path_to_file.txt", "file\x00name.txt": "filename.txt",
		"file<>:\"|?*.txt": "file_______.txt", strings.Repeat("a", 250) + ".pdf": strings.Repeat("a", 196) + ".pdf",
		strings.Repeat("a", 250): strings.Repeat("a", 200), "laporan-keuangan_2025.xlsx": "laporan-keuangan_2025.xlsx",
		"Laporan Pajak Maret 2025.pdf": "Laporan Pajak Maret 2025.pdf", "a\r\nb.txt": "a__b.txt",
		strings.Repeat("é", 210) + ".png": strings.Repeat("é", 196) + ".png",
	} {
		if got := DownloadName(input); got != want {
			t.Errorf("%q got %q want %q", input, got, want)
		}
	}
}

func TestContentDisposition(t *testing.T) {
	for _, tc := range []struct {
		format     func(string) string
		name, want string
	}{
		{Attachment, "report.pdf", "attachment; filename=\"report.pdf\"; filename*=UTF-8''report.pdf"},
		{Attachment, "Laporan Pajak – Maret.pdf", "attachment; filename=\"Laporan Pajak _ Maret.pdf\"; filename*=UTF-8''Laporan%20Pajak%20%E2%80%93%20Maret.pdf"},
		{Attachment, "a\"; filename=evil.bat", "attachment; filename=\"a_; filename=evil.bat\"; filename*=UTF-8''a_%3B%20filename%3Devil.bat"},
		{Inline, "image.png", "inline; filename=\"image.png\"; filename*=UTF-8''image.png"},
		{Inline, "../../etc/passwd", "inline; filename=\".._.._etc_passwd\"; filename*=UTF-8''.._.._etc_passwd"},
	} {
		got := tc.format(tc.name)
		if got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
		_, params, err := mime.ParseMediaType(got)
		if err != nil || params["filename"] != DownloadName(tc.name) {
			t.Errorf("invalid filename %v %v", params, err)
		}
	}
}
