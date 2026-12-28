package config

// Another program may write the file between our load and our save. Then only
// what we changed is applied to the file as it is now, unless both changed the
// same thing: then nothing is written and the user is told which.

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// ConflictError reports a save refused because the file on disk changed the
// same values as this program did.
type ConflictError struct {
	Path   string
	Values []string // names only: a value may be a secret
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("another program changed %s, so your change was not saved", strings.Join(e.Values, ", "))
}

// Merges counts the saves and reloads that took in another program's changes,
// so that whoever shows the config knows to show it again.
func (c *Config) Merges() int { return c.merges }

// Reload replaces what is held with the file as it is now.
func (c *Config) Reload() error {
	fresh, err := LoadFrom(c.path)
	if err != nil {
		return err
	}
	if fresh.loadErr != nil {
		return fresh.loadErr
	}
	fresh.merges = c.merges
	if fresh.fingerprint != c.fingerprint {
		fresh.merges++
	}
	*c = *fresh
	return nil
}

// decodeConfig reads a config document without judging it.
func decodeConfig(data []byte) (*Config, error) {
	cfg := &Config{Profiles: map[string]Profile{}}
	if err := toml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]Profile{}
	}
	// As LoadFrom does, or these would look like changes of ours.
	if len(cfg.Profiles) == 0 {
		cfg.Profiles["default"] = Profile{APIURL: DefaultAPIURL}
	}
	if cfg.Active == "" {
		cfg.Active = "default"
	}
	// An empty list says the same as no list, and is written as none.
	for name, p := range cfg.Profiles {
		if len(p.Headers) == 0 {
			p.Headers = nil
		}
		if len(p.Auth.Scopes) == 0 {
			p.Auth.Scopes = nil
		}
		cfg.Profiles[name] = p
	}
	return cfg, nil
}

// parsePlace says where a config stopped making sense. The parser's own words
// quote the file, which holds secrets, so none of them are passed on.
func parsePlace(err error) string {
	var bad toml.ParseError
	if errors.As(err, &bad) {
		return fmt.Sprintf(" at line %d, column %d", bad.Position.Line, bad.Position.Col)
	}
	// A value of the wrong type is only said in words. A key can be any text
	// too, so none but a field's own name is passed on.
	found := wrongType.FindStringSubmatch(err.Error())
	if found == nil {
		return ""
	}
	name := found[2][strings.LastIndex(found[2], ".")+1:]
	if !isFieldName(name) {
		name = "a value"
	}
	if found[1] != "" {
		name += " at line " + found[1]
	}
	return ": " + name + " has the wrong type"
}

var wrongType = regexp.MustCompile(`^toml: (?:line (\d+) )?\(last key "((?:[^"\\]|\\.)*)"\): incompatible types`)

func isFieldName(name string) bool {
	for _, of := range []any{Config{}, Profile{}, Auth{}, CredentialCleanup{}} {
		t := reflect.TypeOf(of)
		for i := range t.NumField() {
			if f := t.Field(i); f.IsExported() && tomlName(f) == name {
				return true
			}
		}
	}
	return false
}

// merged is the file's current content with our changes since the load on top.
func (c *Config) merged(current []byte) (*Config, error) {
	base, err := decodeConfig(c.loaded)
	if err != nil {
		return nil, err
	}
	// Ours as it would read back, to compare like with like.
	var written bytes.Buffer
	if err := toml.NewEncoder(&written).Encode(c); err != nil {
		return nil, fmt.Errorf("encode config: %w", err)
	}
	mine, err := decodeConfig(written.Bytes())
	if err != nil {
		return nil, err
	}
	next, err := decodeConfig(current)
	if err != nil {
		return nil, fmt.Errorf("another program left the config unreadable%s (%s)", parsePlace(err), c.path)
	}
	if next.Version > SchemaVersion {
		return nil, fmt.Errorf("config %s changed on disk to schema version %d; please upgrade ofga", c.path, next.Version)
	}

	var conflicts []string
	b, ours, theirs := reflect.ValueOf(base).Elem(), reflect.ValueOf(mine).Elem(), reflect.ValueOf(next).Elem()
	for i := range b.NumField() {
		f := b.Type().Field(i)
		switch {
		case !f.IsExported() || f.Name == "Version" || f.Name == "Profiles" || f.Name == "PendingCredentialCleanups":
		case !apply(b.Field(i), ours.Field(i), theirs.Field(i)):
			conflicts = append(conflicts, tomlName(f))
		}
	}

	names := map[string]bool{}
	for _, held := range []*Config{base, mine} {
		for name := range held.Profiles {
			names[name] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		was, wasOK := base.Profiles[name]
		ours, mineOK := mine.Profiles[name]
		there, thereOK := next.Profiles[name]
		switch {
		case mineOK == wasOK && reflect.DeepEqual(ours, was), // not ours to say
			mineOK == thereOK && reflect.DeepEqual(ours, there): // both say the same
		case thereOK == wasOK && reflect.DeepEqual(there, was):
			if mineOK {
				next.Profiles[name] = ours
			} else {
				delete(next.Profiles, name)
			}
		case wasOK && mineOK && thereOK:
			merged, clashes := mergeProfile(was, ours, there)
			next.Profiles[name] = merged
			for _, clash := range clashes {
				conflicts = append(conflicts, fmt.Sprintf("%s of profile %q", clash, name))
			}
		default:
			conflicts = append(conflicts, fmt.Sprintf("profile %q", name))
		}
	}
	// One side using a profile and the other removing it would leave a file
	// that names a profile it does not hold.
	if _, ok := next.Profiles[next.Active]; !ok {
		if !slices.Contains(conflicts, "active_profile") {
			conflicts = append(conflicts, "active_profile")
		}
	}
	if len(conflicts) > 0 {
		return nil, &ConflictError{Path: c.path, Values: conflicts}
	}

	for _, pending := range c.PendingCredentialCleanups {
		next.queueCredentialCleanup(pending.Profile, pending.Fields)
	}
	next.path, next.existed, next.loaded = c.path, true, current
	next.fingerprint, next.fingerprintSet = sha256.Sum256(current), true
	if next.Version == 0 {
		next.Version = SchemaVersion
	}
	return next, nil
}

// mergeProfile merges a profile both sides changed, one setting at a time. The
// server's address is different: the sign-in, headers, store and model belong
// to it, so a new one on either side clashes with any change on the other.
func mergeProfile(was, mine, there Profile) (Profile, []string) {
	if mine.APIURL != was.APIURL || there.APIURL != was.APIURL {
		return there, []string{"api_url"}
	}
	var clashes []string
	// A model id means nothing without its store.
	if mine.StoreID != was.StoreID || mine.ModelID != was.ModelID {
		switch {
		case there.StoreID == was.StoreID && there.ModelID == was.ModelID:
			there.StoreID, there.ModelID = mine.StoreID, mine.ModelID
		case mine.StoreID != there.StoreID:
			clashes = append(clashes, "store_id")
		case mine.ModelID != there.ModelID:
			clashes = append(clashes, "model_id")
		}
	}
	b, ours, theirs := reflect.ValueOf(&was).Elem(), reflect.ValueOf(&mine).Elem(), reflect.ValueOf(&there).Elem()
	for i := range b.NumField() {
		switch f := b.Type().Field(i); f.Name {
		case "APIURL", "StoreID", "ModelID":
		default:
			if !apply(b.Field(i), ours.Field(i), theirs.Field(i)) {
				clashes = append(clashes, tomlName(f))
			}
		}
	}
	return there, clashes
}

// apply puts our change of one value onto theirs, and reports false when they
// changed it to something else.
func apply(was, mine, there reflect.Value) bool {
	same := func(a, b reflect.Value) bool { return reflect.DeepEqual(a.Interface(), b.Interface()) }
	switch {
	case same(mine, was) || same(mine, there):
		return true
	case same(there, was):
		there.Set(mine)
		return true
	}
	return false
}

func tomlName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("toml"), ",")
	return name
}
