package playground

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/fga"
)

// Field validators used for inline (on-blur) form validation. Each is lenient
// on an empty value — required-ness is enforced at submit — so navigating an
// empty field never nags; only a non-empty, malformed value is flagged.

// shapeMsg is the validation message for a value that is not type:id: what is
// needed first, then the form's own example. Dialogs are as narrow as 34
// cells and a message wider than its row is cut, so it is kept short.
func shapeMsg(example string) string { return "type:id, e.g. " + example }

// vUser and vObject take the example their field's placeholder shows, so the
// message and the placeholder always quote the same value.
func vUser(example string) func(string) error {
	return func(s string) error {
		if s = strings.TrimSpace(s); s == "" {
			return nil
		}
		if !strings.Contains(s, ":") {
			return errors.New(shapeMsg(example))
		}
		return nil
	}
}

func vObject(example string) func(string) error {
	return func(s string) error {
		if s = strings.TrimSpace(s); s == "" {
			return nil
		}
		typ, id := fga.SplitObject(s)
		if typ == "" || id == "" {
			return errors.New(shapeMsg(example))
		}
		if id == "*" || strings.Contains(s, "#") {
			return errors.New("must be a concrete type:id")
		}
		return nil
	}
}

// vType is for the fields that ask for a type alone, where a ":" would be
// refused by the server. A userset type such as team#member passes.
func vType(example string) func(string) error {
	return func(s string) error {
		if strings.Contains(strings.TrimSpace(s), ":") {
			return errors.New("type only, e.g. " + example)
		}
		return nil
	}
}

// issuerURLExample is the placeholder of the Token URL fields.
const issuerURLExample = "https://issuer/oauth/token"

const textInQuotes = "text goes in double quotes"

func vJSON(s string) error {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	var v any
	err := json.Unmarshal([]byte(s), &v)
	var syntax *json.SyntaxError
	if !errors.As(err, &syntax) {
		return nil // what else is wrong with it is said when it is sent
	}
	// Offset counts the bytes read, the one at fault included.
	at := utf8.RuneCountInString(s[:syntax.Offset])
	why := "it is not written as JSON"
	// "after object key:value pair" also starts as "after object key" does.
	for _, known := range [][2]string{
		{"unexpected end", "it ends too soon"},
		{"looking for beginning of value", "a value is missing"},
		{"in literal", textInQuotes},
		{"object key string", "a name in quotes is expected"},
		{"after object key:value pair", "a comma or } is missing"},
		{"after object key", "a colon is missing"},
		{"after array element", "a comma or ] is missing"},
		{"after top-level value", "there is text after the end"},
	} {
		if strings.Contains(syntax.Error(), known[0]) {
			why = known[1]
			break
		}
	}
	// The character at fault, and what stands right before it.
	before, fault := s[:max(syntax.Offset-1, 0)], s[max(syntax.Offset-1, 0):]
	switch next, _ := utf8.DecodeRuneInString(fault); {
	case why == "a value is missing" && !strings.ContainsRune("}],", next):
		// Something is there, only not written as a value.
		why = "a value is expected here"
		if next == '\'' || unicode.IsLetter(next) {
			why = textInQuotes
		}
	case strings.HasPrefix(why, "a comma or") && before != "" && unicode.IsDigit(rune(before[len(before)-1])) && (unicode.IsLetter(next) || strings.ContainsRune("-:.", next)):
		// A date or a time without quotes reads as a number and then junk.
		why = textInQuotes
	}
	return fmt.Errorf("Not valid JSON at character %d: %s", at, why) //nolint:staticcheck // drawn on screen as it stands
}

// vContextualTuples flags a contextual-tuples list the query would refuse, with
// the parser's own message.
func vContextualTuples(s string) error {
	_, err := parseContextualTuples(s)
	return err
}

func vURL(s string) error { return checkURL(s, config.DefaultAPIURL) }

func vTokenURL(s string) error { return checkURL(s, issuerURLExample) }

// checkURL quotes example, an address of the kind the field asks for.
func checkURL(s, example string) error {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	if !strings.Contains(s, "://") {
		return errors.New("Start the address with https:// or http://") //nolint:staticcheck // shown under the field as a sentence
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("Write one address, like " + example) //nolint:staticcheck // shown under the field as a sentence
	}
	return nil
}

// The Filter Tuples validators let fga decide, as the --user, --relation and
// --object flags do, but say it in a message short enough for the dialog and
// quoting the form's own example; the flags keep their longer wording.

func vReadUser(example string) func(string) error {
	return func(s string) error {
		if fga.ValidateReadUser(s) == nil {
			return nil
		}
		return errors.New(shapeMsg(example))
	}
}

func vReadRelation(example string) func(string) error {
	return func(s string) error {
		if fga.ValidateReadRelation(s) == nil {
			return nil
		}
		if len([]rune(strings.TrimSpace(s))) > 50 {
			return errors.New("max 50 characters")
		}
		return errors.New("bare name, e.g. " + example)
	}
}

func vReadObject(example string) func(string) error {
	return func(s string) error {
		if fga.ValidateReadObject(s) == nil {
			return nil
		}
		s = strings.TrimSpace(s)
		switch _, id, _ := strings.Cut(s, ":"); {
		case strings.Contains(s, "#"):
			return errors.New("an object, not a userset")
		case id == "*":
			return errors.New("no wildcard; use type: for all")
		}
		return errors.New(shapeMsg(example))
	}
}

// vStoreName is the Create Store rule: the 3 to 64 characters
// the server's name pattern allows. The pattern also limits which characters
// may appear; the server remains the judge of those.
func vStoreName(s string) error {
	n := len([]rune(strings.TrimSpace(s)))
	switch {
	case n == 0: // required-ness is the field's Required, enforced at submit
		return nil
	case n < 3 || n > 64:
		return errors.New("3 to 64 characters")
	}
	return nil
}

// vRequired is a submit check for a field that may not be empty.
func vRequired(msg string) func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New(msg)
		}
		return nil
	}
}

// vFilterObject is the filter's cross-field rule, worded short enough for the
// dialog; it runs on submit only, since an empty object is fine until another
// field is filled. user and relation read the other two fields' values.
func vFilterObject(example string, user, relation func() string) func(string) error {
	return func(s string) error {
		switch fga.NewReadFilter(user(), relation(), s).Validate() {
		case nil:
			return nil
		case fga.ErrReadFilterBareType:
			return errors.New("add an object id or a user")
		}
		return errors.New("needs an object, e.g. " + typeOf(example) + ":")
	}
}
