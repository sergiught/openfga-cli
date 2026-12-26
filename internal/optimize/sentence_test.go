package optimize

import "testing"

// What is found is said in words that name the relations of the model.
func TestRewriteReasonsAreSentences(t *testing.T) {
	for _, c := range []struct {
		name string
		rule rule
		dsl  string
		want string
	}{
		{"S1", ruleS1, "    define owner: [user]\n    define editor: [user] or owner\n    define v: editor or owner\n",
			"Everyone with `owner` already has `editor`, so 'or owner' adds nothing."},
		{"S1 can_", ruleS1, "    define can_a: [user]\n    define can_b: [user] or can_a\n    define v: can_b or can_a\n",
			"Everyone with `can_a` already has `can_b`, so 'or can_a' adds nothing."},
		{"S2", ruleS2, "    define owner: [user]\n    define editor: [user] or owner\n    define v: owner and editor\n",
			"Everyone with `owner` already has `editor`, so 'and editor' changes nothing."},
		{"S3", ruleS3, "    define editor: [user]\n    define viewer: editor or editor\n",
			"`viewer` lists `editor` twice."},
		{"S3 and", ruleS3, "    define a: [user]\n    define b: [user]\n    define v: (a and b) or (a and b)\n",
			"`v` has the same part twice."},
		{"S3 but not", ruleS3, "    define a: [user]\n    define b: [user]\n    define v: (a but not b) or (a but not b)\n",
			"`v` has the same part twice."},
		{"S4", ruleS4, "    define parent: [doc]\n    define owner: [user]\n    define editor: [user] or owner from parent\n    define v: editor or owner from parent\n",
			"Everyone with `owner from parent` already has `editor`, so 'or owner from parent' adds nothing."},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs := findingsFor(t, c.rule, hdr+c.dsl)
			for _, f := range fs {
				if f.Reason == c.want {
					return
				}
			}
			t.Errorf("want %q, got %+v", c.want, fs)
		})
	}
}

func TestAdviceHasATitleThatNamesTheRelation(t *testing.T) {
	fs := advise(loadInline(t, hdr+
		"    define banned: [user]\n    define parent: [doc]\n    define nested: [user] or nested from parent\n"+
		"    define open: nested but not banned\n    define wide: [user] or banned or nested or open\n"))
	want := map[string]string{
		"open C1":   "`open` follows nested data inside an 'and' or a 'but not'.",
		"open C2":   "`open` has a 'but not', which every Check reads too.",
		"nested T1": "`nested` is nested: each level of data makes a Check read more.",
		"wide T2":   "`wide` has many ways in, and a Check that finds none tries all of them.",
	}
	for _, f := range fs {
		k := f.Relation + " " + f.ID
		if w, ok := want[k]; ok && f.Title == w {
			delete(want, k)
		}
	}
	if len(want) > 0 {
		t.Errorf("missing %v in %+v", want, fs)
	}
}
