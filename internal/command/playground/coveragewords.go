package playground

import "strings"

// coverageHeading says what the coverage counts.
const coverageHeading = "Ways to get access that the tests tried"

// wayWords says one of the coverage's ways to get access, which the runner names
// by short labels such as "ttu:parent/viewer".
func wayWords(label string) string {
	kind, rest, _ := strings.Cut(label, ":")
	switch kind {
	case "direct":
		// "a user", as that u is said "you".
		if strings.ContainsAny(rest[:min(len(rest), 1)], "aeio") {
			return "given to an " + rest
		}
		return "given to a " + rest
	case "wildcard":
		return "given to every " + rest
	case "computed":
		return "through " + rest
	case "ttu":
		return "through " + fromWords(rest)
	case "but-not":
		return "taken away by " + fromWords(rest)
	case "condition":
		name, value, _ := strings.Cut(rest, "=")
		if value == "false" {
			return "condition " + name + " not met"
		}
		return "condition " + name + " met"
	}
	return label
}

// fromWords turns "parent/viewer" into "viewer from parent", as a model says it.
// A longer expression stays as it is.
func fromWords(s string) string {
	via, target, ok := strings.Cut(s, "/")
	if !ok || strings.ContainsAny(s, "()|&") {
		return s
	}
	return target + " from " + via
}
