package core

// TruncateRunes truncates on a rune boundary so multibyte text is not split.
func TruncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
