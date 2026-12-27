package playground

import "testing"

func TestURLFieldsQuoteTheirOwnExample(t *testing.T) {
	for name, c := range map[string]struct {
		check func(string) error
		want  string
	}{
		"api":   {vURL, "Write one address, like http://localhost:8080"},
		"token": {vTokenURL, "Write one address, like https://issuer/oauth/token"},
	} {
		if err := c.check("ftp://x.local"); err == nil || err.Error() != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
}
