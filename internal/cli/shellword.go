package cli

import "strings"

// ShellWord single-quotes s for a POSIX shell unless it is plainly safe.
func ShellWord(s string) string {
	const safe = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:@%+=,"
	if s != "" && strings.Trim(s, safe) == "" { // every byte is in safe
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
