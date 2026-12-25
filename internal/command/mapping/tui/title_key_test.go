package tui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// "a Add" stands in the heading, so the status row does not say it again.
func TestAKeyOnAHeadingButtonIsNotRepeated(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.resize(150, 42)
	rows := strings.Split(h.view(), "\n")
	assert.Contains(t, strings.Join(rows[:4], "\n"), "Add")
	assert.NotContains(t, rows[len(rows)-1], "a add")
	assert.Contains(t, rows[len(rows)-1], "ctrl+s save")
}
