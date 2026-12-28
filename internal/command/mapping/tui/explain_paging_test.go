package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func twoTupleSrc(keys, tuples int) string {
	var data, want []string
	for i := range keys {
		data = append(data, fmt.Sprintf("k%02d: v", i))
	}
	for i := range tuples {
		want = append(want, fmt.Sprintf(`      - {user: "user:u%02d", relation: member, object: "organization:acme"}`, i))
	}
	return `version: "1"
rules:
  - name: joined
    when: input.type == "x"
    tuples:
      - {user: "user:a", relation: "member", object: "organization:acme"}
tests:
  - name: joins
    input: {type: x, data: {` + strings.Join(data, ", ") + `}}
    expect_tuples:
` + strings.Join(want, "\n") + "\n"
}

var eventRange = regexp.MustCompile(`lines (\d+)-(\d+) of (\d+)`)

func TestPagingTheEventSkipsNoLine(t *testing.T) {
	h := loadedWs(t, twoTupleSrc(14, 2))
	h.resize(60, 20)
	h.press("3", "enter")
	last := 0
	for range 30 {
		m := eventRange.FindStringSubmatch(h.view())
		if m == nil {
			t.Fatalf("the event says no range:\n%s", h.view())
		}
		from, _ := strconv.Atoi(m[1])
		to, _ := strconv.Atoi(m[2])
		of, _ := strconv.Atoi(m[3])
		if from > last+1 {
			t.Fatalf("paging went from line %d to %d:\n%s", last, from, h.view())
		}
		if to-from+1 < 3 {
			t.Fatalf("only %d lines of the event:\n%s", to-from+1, h.view())
		}
		if last = to; to == of {
			return
		}
		h.press("pgdown")
	}
	t.Fatalf("never reached the end:\n%s", h.view())
}

func TestPagingMovesThroughTheTuplesWhenTheEventFits(t *testing.T) {
	h := loadedWs(t, twoTupleSrc(0, 30))
	h.resize(100, 30)
	h.press("3", "enter", "pgdown", "pgdown")
	if v := h.view(); !strings.Contains(v, "u18 member") {
		t.Errorf("pgdn did not page the expected tuples:\n%s", v)
	}
}
