package settings

import "testing"

// TestSensitiveInAnySpelling checks that no file gets past the developer by the spelling of its name. A Mac's disk takes
// .Claude/ for .claude/, and é for e with a combining accent.
func TestSensitiveInAnySpelling(t *testing.T) {
	t.Parallel()

	for file, name := range map[string]string{
		".Claude/settings.json":    ".claude",
		"billing/tax.go":           "Billing/",
		"caf\xc3\xa9/tax.go":       "cafe\xcc\x81/", // both are shown as café
		"CAF\xc3\x89/tax.go":       "cafe\xcc\x81/",
		"\xc5\xbfrc/tax.go":        "src/", // a long s
		"stra\xc3\x9fe/tax.go":     "STRASSE/",
		"a\xcd\x85\xcc\x81/tax.go": "a\xcc\x81\xce\xb9/", // two accents, one of which has a letter as its other case
	} {
		if !Under(file, name) {
			t.Errorf("%+q is not under %+q", file, name)
		}
	}

	for file, name := range map[string]string{"cafe/tax.go": "caf\xc3\xa9/", "billings/tax.go": "billing/"} {
		if Under(file, name) {
			t.Errorf("%+q is under %+q", file, name)
		}
	}
}
