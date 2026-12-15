package components

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"

	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
)

const (
	viewerSearchWidth    = 30
	viewerHeaderRows     = 2 // title and separator
	viewerFooterRows     = 1
	viewerMarkerWidth    = 2 // "► ", "+ " or "- "
	viewerControlMargins = 4
	minScrollbarWidth    = 3
)

type viewerLayout struct {
	modal           lipgloss.Style
	separator       string
	lineWidth       int
	markedLineWidth int
	controlWidth    int
}

func layoutViewer(modal lipgloss.Style, width, height int) viewerLayout {
	modalWidth := max(width-modal.GetHorizontalPadding(), 0)
	modalHeight := max(height-modal.GetVerticalPadding(), 0)
	lineWidth := max(width-modal.GetHorizontalFrameSize(), 0)

	return viewerLayout{
		modal:           modal.Width(modalWidth).Height(modalHeight),
		separator:       strings.Repeat("─", modalWidth),
		lineWidth:       lineWidth,
		markedLineWidth: max(lineWidth-viewerMarkerWidth, 0),
		controlWidth:    max(lineWidth-viewerControlMargins, 0),
	}
}

func viewerBodyRows(modal lipgloss.Style, height int) int {
	return height - modal.GetVerticalFrameSize() - viewerHeaderRows
}

func visibleViewerRows(modal lipgloss.Style, height int, showSearch bool) int {
	rows := viewerBodyRows(modal, height) - viewerFooterRows
	if showSearch {
		rows--
	}

	return max(rows, 1)
}

func pageStep(height int) int {
	const stepsPerPage = 2

	return height / stepsPerPage
}

func (v viewerLayout) scrollbar(style lipgloss.Style, offset, total, visible int) string {
	if total <= visible || v.controlWidth < minScrollbarWidth {
		return ""
	}

	position := float64(offset) / float64(total-visible)
	left := min(max(int(float64(v.controlWidth)*position), 0), v.controlWidth)
	right := max(v.controlWidth-left-1, 0)

	return "\n" + style.Render(strings.Repeat("─", left)+"█"+strings.Repeat("─", right))
}

func newViewerSearch(styles *theme.Styles) textinput.Model {
	ti := newTextInput(viewerSearchWidth)
	ti.Placeholder = "search..."
	ti.Prompt = "/ "
	ti.PromptStyle = lipgloss.NewStyle().Foreground(styles.Primary)
	ti.TextStyle = lipgloss.NewStyle().Foreground(styles.Text)
	ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(styles.MutedColor)

	return ti
}

func matchLabel(query string, index, total int) string {
	return fmt.Sprintf(" [%s] %d/%d matches", query, index+1, total)
}
