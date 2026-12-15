package components

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
	"github.com/Starlexxx/lazy-k8s/internal/utils"
)

const historyOperationWidth = 22

// UndoRequestMsg is returned by the history viewer when the user
// presses 'u' on an undoable operation entry.
type UndoRequestMsg struct {
	RecordID int
}

// HistoryViewer renders a scrollable full-screen list of past operations
// with undo support for reversible entries.
type HistoryViewer struct {
	styles *theme.Styles
	store  *HistoryStore
	cursor int
	offset int
	width  int
	height int
}

func NewHistoryViewer(
	styles *theme.Styles,
	store *HistoryStore,
) *HistoryViewer {
	return &HistoryViewer{
		styles: styles,
		store:  store,
	}
}

// Reset returns cursor and scroll to the top.
func (h *HistoryViewer) Reset() {
	h.cursor = 0
	h.offset = 0
}

func (h *HistoryViewer) Update(msg tea.Msg) (*HistoryViewer, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return h, nil
	}

	records := h.store.Records()

	switch keyMsg.String() {
	case "up", "k":
		if h.cursor > 0 {
			h.cursor--
			h.ensureVisible()
		}
	case "down", "j":
		if h.cursor < len(records)-1 {
			h.cursor++
			h.ensureVisible()
		}
	case "g":
		h.cursor = 0
		h.offset = 0
	case "G":
		h.cursor = max(len(records)-1, 0)
		h.ensureVisible()
	case "pgup", "ctrl+u":
		h.cursor -= pageStep(h.visibleHeight())
		if h.cursor < 0 {
			h.cursor = 0
		}

		h.ensureVisible()
	case "pgdown", "ctrl+d":
		h.cursor += pageStep(h.visibleHeight())
		if h.cursor >= len(records) {
			h.cursor = max(len(records)-1, 0)
		}

		h.ensureVisible()
	case "u":
		if h.cursor < len(records) {
			rec := records[h.cursor]
			if rec.Undoable && !rec.Undone {
				return h, func() tea.Msg {
					return UndoRequestMsg{RecordID: rec.ID}
				}
			}
		}
	}

	return h, nil
}

func (h *HistoryViewer) visibleHeight() int {
	return visibleViewerRows(h.styles.Modal, h.height, false)
}

func (h *HistoryViewer) ensureVisible() {
	vis := h.visibleHeight()

	if h.cursor < h.offset {
		h.offset = h.cursor
	}

	if h.cursor >= h.offset+vis {
		h.offset = h.cursor - vis + 1
	}
}

func (h *HistoryViewer) View(width, height int) string {
	h.width = width
	h.height = height
	layout := layoutViewer(h.styles.Modal, width, height)

	records := h.store.Records()

	var b strings.Builder

	title := h.styles.ModalTitle.Render("Operations History")
	countLabel := h.styles.Muted.Render(
		fmt.Sprintf("(%d operations)", len(records)),
	)
	hint := h.styles.Muted.Render(
		"↑/↓ navigate • u undo • esc close",
	)
	titleBar := lipgloss.JoinHorizontal(
		lipgloss.Center, title, " ", countLabel, "  ", hint,
	)

	b.WriteString(titleBar)
	b.WriteString("\n")
	b.WriteString(layout.separator)
	b.WriteString("\n")

	if len(records) == 0 {
		b.WriteString(h.styles.Muted.Render("  No operations recorded yet."))
		b.WriteString("\n")
	} else {
		vis := h.visibleHeight()
		endIdx := min(h.offset+vis, len(records))

		for i := h.offset; i < endIdx; i++ {
			line := h.renderRecord(records[i], i == h.cursor, layout.markedLineWidth)
			b.WriteString(line)
			b.WriteString("\n")
		}

		b.WriteString(layout.scrollbar(h.styles.Muted, h.offset, len(records), vis))
	}

	return layout.modal.Render(b.String())
}

func (h *HistoryViewer) renderRecord(
	rec OperationRecord,
	selected bool,
	maxWidth int,
) string {
	ts := rec.Timestamp.Format(time.TimeOnly)
	label := operationLabel(rec.Type)

	var undoTag string
	if rec.Undone {
		undoTag = " [undone]"
	} else if rec.Undoable {
		undoTag = " [undo]"
	}

	line := fmt.Sprintf(
		"%s  %-*s  %s/%s%s",
		ts, historyOperationWidth, label, rec.Namespace, rec.Resource, undoTag,
	)

	line = utils.Truncate(line, maxWidth)

	if selected {
		return h.styles.ListItemFocused.Render("► " + line)
	}

	if rec.Undone {
		return h.styles.Muted.Render("  " + line)
	}

	return lipgloss.NewStyle().
		Foreground(h.styles.Text).
		Render("  " + line)
}

// SelectedRecord returns the record currently under the cursor.
func (h *HistoryViewer) SelectedRecord() (OperationRecord, bool) {
	records := h.store.Records()
	if h.cursor < 0 || h.cursor >= len(records) {
		return OperationRecord{}, false
	}

	return records[h.cursor], true
}
