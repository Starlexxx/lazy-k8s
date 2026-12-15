package components

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
)

const (
	helpColumnWidth       = 35
	helpKeyWidth          = 12
	helpHorizontalMargins = 4
)

type Help struct {
	styles *theme.Styles
	keys   *theme.KeyMap
}

func NewHelp(styles *theme.Styles, keys *theme.KeyMap) *Help {
	return &Help{
		styles: styles,
		keys:   keys,
	}
}

func (h *Help) View(width, height int) string {
	var b strings.Builder

	b.WriteString(h.styles.ModalTitle.Render("lazy-k8s - Keyboard Shortcuts"))
	b.WriteString("\n\n")

	sections := []struct {
		title    string
		bindings []struct{ key, desc string }
	}{
		{
			title: "Navigation",
			bindings: []struct{ key, desc string }{
				{"↑/k", "Move up"},
				{"↓/j", "Move down"},
				{"g", "Go to top"},
				{"G", "Go to bottom"},
				{"Tab", "Next panel"},
				{"Shift+Tab", "Previous panel"},
				{"1-9", "Jump to panel"},
				{"z", "Zoom/fullscreen panel"},
				{"Enter", "Select/expand"},
				{"Esc", "Back/cancel"},
			},
		},
		{
			title: "General",
			bindings: []struct{ key, desc string }{
				{"?", "Show help"},
				{"q/Ctrl+c", "Quit"},
				{"/", "Search/filter"},
				{"Ctrl+r", "Refresh"},
				{"K", "Switch context"},
				{"n", "Switch namespace"},
				{"A", "Toggle all namespaces"},
			},
		},
		{
			title: "Resource Actions",
			bindings: []struct{ key, desc string }{
				{"d", "Describe resource"},
				{"y", "View YAML"},
				{"e", "Edit resource"},
				{"D", "Delete (with confirm)"},
				{"c", "Copy name"},
				{"Ctrl+y", "Copy YAML"},
			},
		},
		{
			title: "Pod Actions",
			bindings: []struct{ key, desc string }{
				{"l", "View logs"},
				{"f", "Toggle follow logs"},
				{"x", "Exec into container"},
				{"p", "Port forward"},
			},
		},
		{
			title: "Deployment Actions",
			bindings: []struct{ key, desc string }{
				{"s", "Scale"},
				{"r", "Restart (rollout)"},
				{"R", "Rollback"},
				{"V", "Version diff"},
			},
		},
	}

	keyStyle := h.styles.StatusKey
	descStyle := h.styles.StatusValue
	sectionStyle := lipgloss.NewStyle().
		MarginBottom(1).
		Width(helpColumnWidth)

	var leftCol, rightCol strings.Builder

	columns := []*strings.Builder{&leftCol, &rightCol}

	for i, section := range sections {
		col := columns[i%len(columns)]

		col.WriteString(h.styles.DetailTitle.Render(section.title))
		col.WriteString("\n")

		for _, binding := range section.bindings {
			key := keyStyle.Width(helpKeyWidth).Render(binding.key)
			desc := descStyle.Render(binding.desc)
			col.WriteString("  " + key + desc + "\n")
		}

		col.WriteString("\n")
	}

	left := sectionStyle.Render(leftCol.String())
	right := sectionStyle.Render(rightCol.String())

	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, left, "  ", right))

	b.WriteString("\n")
	b.WriteString(h.styles.Muted.Render("Press ? or Esc to close"))

	frameWidth, frameHeight := h.styles.Modal.GetFrameSize()
	content := h.styles.Modal.
		Width(width - frameWidth - helpHorizontalMargins).
		MaxHeight(height - frameHeight).
		Render(b.String())

	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, content)
}
