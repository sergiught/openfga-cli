package hit

import tea "charm.land/bubbletea/v2"

// Hoverer is a program that lights up what the pointer is on.
type Hoverer interface {
	HoverAt(x, y int) string // what is on a cell now
	Hovered() string         // what is lit
}

// Filter drops a pointer move that stays on the same thing, before it can cost
// an update or a redraw. It is meant for tea.WithFilter. A drag passes.
func Filter(m tea.Model, msg tea.Msg) tea.Msg {
	move, ok := msg.(tea.MouseMotionMsg)
	if !ok || move.Button != tea.MouseNone {
		return msg
	}
	if h, ok := m.(Hoverer); ok && h.HoverAt(move.X, move.Y) == h.Hovered() {
		return nil
	}
	return msg
}
