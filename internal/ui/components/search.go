package components

import (
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
)

const filterInputWidth = 50

type Search struct {
	styles *theme.Styles
	input  textinput.Model
}

func NewSearch(styles *theme.Styles) *Search {
	ti := newTextInput(filterInputWidth)
	ti.Placeholder = "type to filter..."
	ti.Prompt = "/ "
	ti.PromptStyle = lipgloss.NewStyle().Foreground(styles.Primary)
	ti.TextStyle = lipgloss.NewStyle().Foreground(styles.Text)
	ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(styles.MutedColor)
	ti.Cursor.Style = lipgloss.NewStyle().Foreground(styles.Primary)

	return &Search{
		styles: styles,
		input:  ti,
	}
}

func (s *Search) Focus() {
	s.input.Focus()
}

func (s *Search) Blur() {
	s.input.Blur()
}

func (s *Search) Clear() {
	s.input.SetValue("")
}

func (s *Search) Value() string {
	return s.input.Value()
}

func (s *Search) SetValue(v string) {
	s.input.SetValue(v)
}

func (s *Search) Update(msg tea.Msg) (*Search, tea.Cmd) {
	var cmd tea.Cmd

	s.input, cmd = s.input.Update(msg)

	return s, cmd
}

func (s *Search) View(width int) string {
	bar := lipgloss.NewStyle().Foreground(s.styles.Text).Padding(0, 1)
	barWidth := width - bar.GetHorizontalPadding()
	s.input.Width = barWidth - bar.GetHorizontalPadding() - lipgloss.Width(s.input.Prompt)

	return bar.Width(barWidth).Render(s.input.View())
}
