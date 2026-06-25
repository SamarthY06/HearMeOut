package auth

import (
	"regexp"
	"testing"
)

func TestGenerateAlias_Format(t *testing.T) {
	// Pseudonym is a single realistic first name, e.g. "Rahul".
	re := regexp.MustCompile(`^[A-Z][a-z]+$`)
	for i := 0; i < 50; i++ {
		a := GenerateAlias()
		if !re.MatchString(a) {
			t.Fatalf("alias %q does not match expected pseudonym format", a)
		}
	}
}
