//go:build darwin

package ax

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestPickArchivedBack: in one navigation bar, the Back button pressed after drafting into an
// archived chat must have the identifier BackButton and offer AXPress, beside an AXHeading
// labeled "Archived". Each case drops one part, so the bar's Back is left alone.
func TestPickArchivedBack(t *testing.T) {
	heading := barItem{heading: true, labeled: true}
	back := barItem{back: true, pressable: true}
	for _, c := range []struct {
		name  string
		items []barItem
		want  int
	}{
		{"the archived bar", []barItem{back, heading}, 0},
		{"heading first", []barItem{heading, {}, back}, 2},
		{"the first of two Back buttons", []barItem{heading, back, back}, 1},
		{"a pressable Back after one that is not", []barItem{heading, {back: true}, back}, 2},
		{"no heading", []barItem{back}, -1},
		{"a heading not labeled Archived", []barItem{{heading: true}, back}, -1},
		{"Archived on something other than a heading", []barItem{{labeled: true}, back}, -1},
		{"Back without AXPress", []barItem{heading, {back: true}}, -1},
		{"a pressable button that is not BackButton", []barItem{heading, {pressable: true}}, -1},
		{"an empty bar", nil, -1},
	} {
		assert.Equal(t, c.want, pickArchivedBack(c.items), c.name)
	}
}
