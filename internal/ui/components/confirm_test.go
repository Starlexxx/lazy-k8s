package components

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestConfirmSelection(t *testing.T) {
	confirm := NewConfirm(createTestStyles())

	for _, tc := range []struct {
		name string
		keys []tea.KeyType
		want bool
	}{
		{"default no", nil, false},
		{"tab selects yes", []tea.KeyType{tea.KeyTab}, true},
		{"tab twice selects no", []tea.KeyType{tea.KeyTab, tea.KeyTab}, false},
		{"right selects yes", []tea.KeyType{tea.KeyRight}, true},
		{"left selects no", []tea.KeyType{tea.KeyRight, tea.KeyLeft}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			confirm.Show("Confirm", "Continue?", nil)

			for _, key := range tc.keys {
				confirm.Update(tea.KeyMsg{Type: key})
			}

			confirm.Update(tea.KeyMsg{Type: tea.KeyEnter})

			if !confirm.Done() || confirm.Confirmed() != tc.want {
				t.Errorf(
					"done=%t, confirmed=%t, want true, %t",
					confirm.Done(), confirm.Confirmed(), tc.want,
				)
			}
		})
	}
}
