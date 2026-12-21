package ui

// StatusTextOptions returns status text from most to least detailed, followed
// by the omitted variant.
func StatusTextOptions(full, short string) []string {
	if full == "" {
		return []string{""}
	}
	options := []string{full}
	if short != "" && StripANSI(short) != StripANSI(full) {
		options = append(options, short)
	}
	return append(options, "")
}
