package mapping

import "github.com/sergiught/openfga-cli/internal/mapping/snapshot"

const driftMapping = `version: "1"
rules:
  - name: organization.member.added
    when: input.type == "organization.member.added" || input.type == "snapshot.organization.member"
    tuples:
      - user: "user:{{ input.user }}"
        relation: member
        object: "organization:{{ input.org }}"
  - name: organization.member.removed
    when: input.type == "user.deleted"
    action: delete
    tuples:
      - user: "user:{{ input.user }}"
        relation: member
        object: "organization:{{ input.org }}"
  - name: user.updated
    when: input.type == "user.updated"
    tuples:
      - user: "user:{{ input.user }}"
        relation: identity
        object: "connection:{{ input.conn }}"
`

func member(user string) map[string]any {
	return map[string]any{"user": "user:" + user, "relation": "member", "object": "organization:o1"}
}

// memberResult is a snapshot with one member event per user.
func memberResult(users ...string) *snapshot.Result {
	res := fakeResult()
	res.Events = nil
	for _, u := range users {
		res.Events = append(res.Events, map[string]any{"type": "snapshot.organization.member", "user": u, "org": "o1"})
	}
	return res
}
