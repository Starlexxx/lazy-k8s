package components

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Starlexxx/lazy-k8s/internal/config"
	"github.com/Starlexxx/lazy-k8s/internal/k8s"
	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
	"github.com/Starlexxx/lazy-k8s/internal/utils"
)

const (
	logBufferLimit         = 10_000
	logFooterMinWidth      = 41
	logFooterReservedWidth = 30
)

type LogBatchMsg struct {
	Lines          []string
	Error          error
	ctx            context.Context
	totalPods      int
	connectedDelta int
	next           tea.Cmd
}

type LogViewer struct {
	styles        *theme.Styles
	lines         []string
	offset        int
	height        int
	follow        bool
	pod           string
	title         string
	totalPods     int
	connectedPods int
	ctx           context.Context
	cancel        context.CancelFunc
	ended         bool
	streamErr     error
	maxLines      int
	searchActive  bool
	searchInput   textinput.Model
	searchQuery   string
	firstLine     int
	matchLines    []int
	matchIndex    int
}

func NewLogViewer(styles *theme.Styles) *LogViewer {
	return &LogViewer{
		styles:      styles,
		follow:      true,
		maxLines:    logBufferLimit,
		searchInput: newViewerSearch(styles),
	}
}

func (l *LogViewer) begin(defaults config.DefaultsConfig) (context.Context, k8s.LogOptions) {
	l.Stop()
	*l = *NewLogViewer(l.styles)
	l.ctx, l.cancel = context.WithCancel(context.Background())
	l.follow = defaults.FollowLogs

	tail := defaults.LogLines
	if tail <= 0 {
		tail = config.DefaultLogLines
	}

	return l.ctx, k8s.LogOptions{Follow: true, TailLines: int64(tail)}
}

func (l *LogViewer) Start(
	client *k8s.Client,
	namespace, pod, container string,
	defaults config.DefaultsConfig,
) tea.Cmd {
	ctx, opts := l.begin(defaults)
	l.pod = pod
	opts.Container = container

	return func() tea.Msg {
		stream, err := client.StreamPodLogs(ctx, namespace, pod, opts)
		if err != nil {
			return LogBatchMsg{ctx: ctx, Error: err}
		}

		return readLogBatch(ctx, stream)
	}
}

// Wait for one event, then drain at most one channel buffer without waiting
// for another write. Only Update can schedule the next read.
func readLogBatch(ctx context.Context, stream <-chan k8s.LogEvent) tea.Msg {
	msg := LogBatchMsg{ctx: ctx}

	for range max(1, cap(stream)) {
		select {
		case <-ctx.Done():
			return nil
		case event, ok := <-stream:
			if !ok || (event.Error != nil && event.Pod == "") {
				msg.Error = event.Error

				return msg
			}

			if event.ConnectedDelta != 0 {
				msg.connectedDelta += event.ConnectedDelta
			} else {
				msg.Lines = append(msg.Lines, formatLogLine(event))
			}
		}

		if len(stream) == 0 {
			break
		}
	}

	msg.next = func() tea.Msg { return readLogBatch(ctx, stream) }

	return msg
}

func formatLogLine(event k8s.LogEvent) string {
	line := strings.TrimSuffix(event.Content, "\n")
	if event.Pod == "" {
		return line
	}

	if event.Error != nil {
		line = "<error: " + strings.Join(strings.Fields(event.Error.Error()), " ") + ">"
	}

	return "[" + event.Pod + "] " + line
}

func (l *LogViewer) StartMulti(
	client *k8s.Client,
	namespace, workloadKind, workloadName, selector string,
	defaults config.DefaultsConfig,
) tea.Cmd {
	ctx, opts := l.begin(defaults)
	l.title = "Logs: " + workloadKind + "/" + workloadName

	return func() tea.Msg {
		stream, total, err := client.StreamWorkloadLogs(ctx, namespace, selector, opts)
		if err != nil {
			return LogBatchMsg{ctx: ctx, Error: err}
		}

		if total == 0 {
			return LogBatchMsg{ctx: ctx, Lines: []string{"No pods match selector: " + selector}}
		}

		return LogBatchMsg{
			ctx:       ctx,
			totalPods: total,
			next:      func() tea.Msg { return readLogBatch(ctx, stream) },
		}
	}
}

func podCountLabel(n int) string {
	if n == 1 {
		return "1 pod"
	}

	return strconv.Itoa(n) + " pods"
}

func (l *LogViewer) Stop() {
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
		l.ctx = nil
	}
}

func (l *LogViewer) visibleRows() int {
	return visibleViewerRows(l.styles.Modal, l.height, l.searchActive || len(l.matchLines) > 0)
}

func (l *LogViewer) maxOffset() int {
	return max(len(l.lines)-l.visibleRows(), 0)
}

func (l *LogViewer) Update(msg tea.Msg) (*LogViewer, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if l.searchActive {
			switch msg.String() {
			case "esc":
				l.searchActive = false
				l.searchInput.Blur()

				return l, nil
			case "enter":
				l.searchActive = false
				l.searchInput.Blur()
				l.searchQuery = l.searchInput.Value()
				l.performSearch()

				if len(l.matchLines) > 0 {
					l.offset = l.matchLines[0] - l.firstLine
					l.follow = false
				}

				return l, nil
			default:
				var cmd tea.Cmd

				l.searchInput, cmd = l.searchInput.Update(msg)

				return l, cmd
			}
		}

		switch msg.String() {
		case "/":
			l.searchActive = true
			l.searchInput.Focus()
			l.searchInput.SetValue("")

			return l, nil
		case "n":
			if len(l.matchLines) > 0 {
				l.matchIndex = (l.matchIndex + 1) % len(l.matchLines)
				l.offset = l.matchLines[l.matchIndex] - l.firstLine
				l.follow = false
			}
		case "N":
			if len(l.matchLines) > 0 {
				l.matchIndex--
				if l.matchIndex < 0 {
					l.matchIndex = len(l.matchLines) - 1
				}

				l.offset = l.matchLines[l.matchIndex] - l.firstLine
				l.follow = false
			}
		case "up", "k":
			if l.offset > 0 {
				l.offset--
				l.follow = false
			}
		case "down", "j":
			maxOffset := l.maxOffset()

			if l.offset < maxOffset {
				l.offset++
			}
			// Re-enable follow if at bottom
			if l.offset >= maxOffset {
				l.follow = true
			}
		case "g":
			l.offset = 0
			l.follow = false
		case "G":
			l.offset = l.maxOffset()
			l.follow = true
		case "f":
			l.follow = !l.follow
			if l.follow {
				l.offset = l.maxOffset()
			}
		case "pgup", "ctrl+u":
			l.offset -= pageStep(l.height)
			if l.offset < 0 {
				l.offset = 0
			}

			l.follow = false
		case "pgdown", "ctrl+d":
			maxOffset := l.maxOffset()

			l.offset += pageStep(l.height)
			if l.offset > maxOffset {
				l.offset = maxOffset
			}

			if l.offset >= maxOffset {
				l.follow = true
			}
		}

	case LogBatchMsg:
		if msg.ctx != l.ctx {
			return l, nil
		}

		if msg.totalPods > 0 {
			l.totalPods = msg.totalPods
		}

		l.connectedPods += msg.connectedDelta
		l.appendLines(msg.Lines)

		if msg.next == nil {
			l.streamErr = msg.Error
			l.ended = true
			l.Stop()
		}

		return l, msg.next
	}

	return l, nil
}

func (l *LogViewer) appendLines(lines []string) {
	l.lines = append(l.lines, lines...)

	if dropped := len(l.lines) - l.maxLines; dropped > 0 {
		clear(l.lines[:dropped])
		l.lines = l.lines[dropped:]
		l.offset = max(0, l.offset-dropped)
		l.firstLine += dropped

		// Matches use absolute line numbers so eviction only removes a prefix.
		for len(l.matchLines) > 0 && l.matchLines[0] < l.firstLine {
			l.matchLines = l.matchLines[1:]
			l.matchIndex = max(0, l.matchIndex-1)
		}
	}

	l.indexMatches(max(0, len(l.lines)-len(lines)))

	if l.follow {
		l.offset = l.maxOffset()
	}
}

func (l *LogViewer) performSearch() {
	l.matchLines = l.matchLines[:0]
	l.matchIndex = 0
	l.indexMatches(0)
}

func (l *LogViewer) indexMatches(start int) {
	if l.searchQuery == "" {
		return
	}

	query := strings.ToLower(l.searchQuery)

	for i := start; i < len(l.lines); i++ {
		if strings.Contains(strings.ToLower(l.lines[i]), query) {
			l.matchLines = append(l.matchLines, l.firstLine+i)
		}
	}
}

func (l *LogViewer) isCurrentMatch(lineIdx int) bool {
	if len(l.matchLines) == 0 || l.matchIndex >= len(l.matchLines) {
		return false
	}

	return l.matchLines[l.matchIndex] == l.firstLine+lineIdx
}

func (l *LogViewer) View(width, height int) string {
	l.height = height
	layout := layoutViewer(l.styles.Modal, width, height)

	if l.follow {
		l.offset = l.maxOffset()
	} else {
		l.offset = min(l.offset, l.maxOffset())
	}

	var b strings.Builder

	titleText := l.title
	if titleText == "" {
		titleText = "Logs: " + l.pod
	}

	var indicator string

	switch {
	case l.streamErr != nil:
		indicator = l.styles.StatusError.Render(" [ERROR]")
	case l.ended:
		indicator = l.styles.Muted.Render(" [EOF]")
	case l.follow:
		indicator = l.styles.StatusSuccess.Render(" [FOLLOW]")
	default:
		indicator = l.styles.StatusWarning.Render(" [PAUSED]")
	}

	if l.totalPods > 0 {
		count := strconv.Itoa(l.connectedPods) + "/" + podCountLabel(l.totalPods)
		indicator = " (" + count + ")" + indicator
	}

	var hint string
	if l.searchActive {
		hint = l.styles.Muted.Render("enter search • esc cancel")
	} else {
		hint = l.styles.Muted.Render("/ search • n/N next/prev • f follow • esc close")
	}

	titleWidth := layout.lineWidth - lipgloss.Width(indicator)
	title := l.styles.ModalTitle.MarginBottom(0).Render(utils.Truncate(titleText, titleWidth))
	titleBar := title + indicator + "  " + hint
	b.WriteString(lipgloss.NewStyle().MaxWidth(layout.lineWidth).Render(titleBar))
	b.WriteString("\n")

	if l.searchActive {
		l.searchInput.Width = layout.controlWidth
		b.WriteString(l.searchInput.View())
		b.WriteString("\n")
	} else if l.searchQuery != "" && len(l.matchLines) > 0 {
		label := matchLabel(l.searchQuery, l.matchIndex, len(l.matchLines))
		matchInfo := lipgloss.NewStyle().
			Foreground(l.styles.Primary).
			MaxWidth(layout.lineWidth).
			Render(label)
		b.WriteString(matchInfo)
		b.WriteString("\n")
	}

	if l.streamErr != nil {
		reason := strings.Join(strings.Fields(l.streamErr.Error()), " ")
		b.WriteString(
			l.styles.StatusError.Render(utils.Truncate("Error: "+reason, layout.lineWidth)),
		)
	} else {
		b.WriteString(strings.Repeat("─", layout.lineWidth))
	}

	b.WriteString("\n")

	visibleHeight := l.visibleRows()
	endIdx := min(l.offset+visibleHeight, len(l.lines))

	startIdx := max(l.offset, 0)

	for i := startIdx; i < endIdx; i++ {
		lineWidth := layout.lineWidth
		if l.isCurrentMatch(i) {
			lineWidth = layout.markedLineWidth
		}

		line := utils.Truncate(l.lines[i], lineWidth)
		highlighted := l.highlightLogLine(line)

		searchMatch := l.searchQuery != "" &&
			strings.Contains(strings.ToLower(l.lines[i]), strings.ToLower(l.searchQuery))

		if searchMatch {
			if l.isCurrentMatch(i) {
				highlighted = l.styles.ListItemFocused.Render("► " + highlighted)
			} else {
				highlighted = lipgloss.NewStyle().
					Background(lipgloss.Color("#3d4966")).
					Render(highlighted)
			}
		}

		b.WriteString(highlighted)
		b.WriteString("\n")
	}

	// Fill remaining space
	for i := endIdx - startIdx; i < visibleHeight; i++ {
		b.WriteString("\n")
	}

	if width >= logFooterMinWidth {
		separator := strings.Repeat("─", width-logFooterReservedWidth)
		count := l.styles.StatusValue.Render("Lines: " + strconv.Itoa(len(l.lines)))
		lineInfo := lipgloss.NewStyle().Align(lipgloss.Right).Width(layout.markedLineWidth).
			Render(separator + " " + count)
		b.WriteString(l.styles.Muted.Render(lineInfo))
	}

	return layout.modal.Width(layout.lineWidth + l.styles.Modal.GetHorizontalPadding()).
		Render(b.String())
}

func (l *LogViewer) highlightLogLine(line string) string {
	timestampStyle := l.styles.Muted
	errorStyle := lipgloss.NewStyle().Foreground(l.styles.Error)
	warnStyle := lipgloss.NewStyle().Foreground(l.styles.Warning)
	infoStyle := lipgloss.NewStyle().Foreground(l.styles.Text)

	lower := strings.ToLower(line)

	if strings.Contains(lower, "error") || strings.Contains(lower, "fatal") ||
		strings.Contains(lower, "panic") {
		return errorStyle.Render(line)
	}

	if strings.Contains(lower, "warn") {
		return warnStyle.Render(line)
	}

	if timestamp, message, ok := strings.Cut(line, " "); ok {
		date, _, hasTime := strings.Cut(timestamp, "T")
		if hasTime && len(date) == len(time.DateOnly) && strings.Contains(date, "-") {
			return timestampStyle.Render(timestamp) + " " + infoStyle.Render(message)
		}
	}

	return infoStyle.Render(line)
}
