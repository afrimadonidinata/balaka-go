package security

import "strings"

// Log fields are single-line and bounded. This does not redact credentials.
func LogMessage(v *string) string  { return logField(v, 500, false) }
func LogUsername(v *string) string { return logField(v, 100, false) }
func LogFilename(v *string) string { return logField(v, 255, false) }
func LogIP(v *string) string       { return logField(v, 100, true) }

func logField(v *string, limit int, ip bool) string {
	if v == nil {
		if ip {
			return "unknown"
		}
		return "null"
	}
	var out strings.Builder
	for _, r := range *v {
		if limit == 0 {
			out.WriteString("...[truncated]")
			break
		}
		limit--
		if ip {
			if !strings.ContainsRune("0123456789abcdefABCDEF.:,", r) {
				r = '_'
			}
		} else {
			switch r {
			case '\n', '\r':
				r = '_'
			case '\t':
				r = ' '
			default:
				if r < 32 || r == 127 {
					r = '?'
				}
			}
		}
		out.WriteRune(r)
	}
	return out.String()
}
