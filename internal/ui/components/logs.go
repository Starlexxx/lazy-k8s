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
	logTickInterval        = 100 * time.Millisecond
	logFooterMinWidth      = 41
	logFooterReservedWidth = 30
)

type LogLineMsg struct {
	Line  string
	Error error
	title string
}

type LogViewer struct {
	styles    *theme.Styles
	lines     []string
	offset    int
	width     int
	height    int
	follow    bool
	pod       string
	namespace string
	container string
	// title overrides "Logs: <pod>" when streaming from multiple pods
	// (e.g. "Logs: Deployment/my-app (3 pods)"). Empty in single-pod mode.
	title        string
	cancel       context.CancelFunc
	maxLines     int
	searchActive bool
	searchInput  textinput.Model
	searchQuery  string
	matchLines   []int
	matchIndex   int
}

func NewLogViewer(styles *theme.Styles) *LogViewer {
	return &LogViewer{
		styles:      styles,
		lines:       make([]string, 0),
		follow:      true,
		maxLines:    logBufferLimit,
		searchInput: newViewerSearch(styles),
		matchLines:  make([]int, 0),
	}
}

func (l *LogViewer) Start(client *k8s.Client, namespace, pod, container string) tea.Cmd {
	l.pod = pod
	l.namespace = namespace
	l.container = container
	l.title = ""
	l.lines = make([]string, 0)
	l.offset = 0

	ctx, cancel := context.WithCancel(context.Background())
	l.cancel = cancel

	return func() tea.Msg {
		logChan, err := client.StreamPodLogs(ctx, namespace, pod, k8s.LogOptions{
			Container: container,
			Follow:    true,
			TailLines: config.DefaultLogLines,
		})
		if err != nil {
			return LogLineMsg{Error: err}
		}

		go func() {
			for logLine := range logChan {
				if logLine.Error != nil {
					// Send error but don't stop
					continue
				}
			}
		}()

		// Initial load - get snapshot
		logs, err := client.GetPodLogSnapshot(ctx, namespace, pod, k8s.LogOptions{
			Container: container,
			TailLines: config.DefaultLogLines,
		})
		if err != nil {
			return LogLineMsg{Error: err}
		}

		return LogLineMsg{Line: logs}
	}
}

// StartMulti tails logs from every pod matching selector, prefixing each line
// with the pod name so multiplexed output is readable. The title reflects the
// owning workload ("Logs: Deployment/my-app (3 pods)") rather than a pod name.
//
// If no pods match the selector, returns a status line instead of silent
// emptiness — a label typo is the common reason and empty UI hides it.
func (l *LogViewer) StartMulti(
	client *k8s.Client,
	namespace, workloadKind, workloadName, selector string,
) tea.Cmd {
	l.pod = ""
	l.namespace = namespace
	l.container = ""
	l.title = "Logs: " + workloadKind + "/" + workloadName
	l.lines = make([]string, 0)
	l.offset = 0

	ctx, cancel := context.WithCancel(context.Background())
	l.cancel = cancel

	return func() tea.Msg {
		pods, err := client.ListPodsBySelector(ctx, namespace, selector)
		if err != nil {
			return LogLineMsg{Error: err}
		}

		if len(pods) == 0 {
			return LogLineMsg{Line: "No pods match selector: " + selector + "\n"}
		}

		names := make([]string, 0, len(pods))
		for _, p := range pods {
			names = append(names, p.Name)
		}

		title := "Logs: " + workloadKind + "/" + workloadName +
			" (" + podCountLabel(len(names)) + ")"

		logs, err := client.GetPodsLogSnapshot(ctx, namespace, names, k8s.LogOptions{
			TailLines: config.DefaultLogLines,
		})
		if err != nil {
			return LogLineMsg{Error: err, title: title}
		}

		return LogLineMsg{Line: logs, title: title}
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
	}
}

func (l *LogViewer) maxOffset() int {
	return max(len(l.lines)-viewerBodyRows(l.styles.Modal, l.height), 0)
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
				l.performSearch()

				if len(l.matchLines) > 0 {
					l.matchIndex = 0
					l.offset = l.matchLines[0]
					l.follow = false
				}

				return l, nil
			default:
				var cmd tea.Cmd

				l.searchInput, cmd = l.searchInput.Update(msg)
				l.searchQuery = l.searchInput.Value()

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
				l.offset = l.matchLines[l.matchIndex]
				l.follow = false
			}
		case "N":
			if len(l.matchLines) > 0 {
				l.matchIndex--
				if l.matchIndex < 0 {
					l.matchIndex = len(l.matchLines) - 1
				}

				l.offset = l.matchLines[l.matchIndex]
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

	case LogLineMsg:
		if msg.title != "" {
			l.title = msg.title
		}

		if msg.Error != nil {
			l.lines = append(l.lines, "Error: "+msg.Error.Error())
		} else if msg.Line != "" {
			newLines := strings.Split(msg.Line, "\n")
			l.lines = append(l.lines, newLines...)

			if len(l.lines) > l.maxLines {
				l.lines = l.lines[len(l.lines)-l.maxLines:]
			}

			if l.follow {
				l.offset = l.maxOffset()
			}
		}

		return l, l.tickCmd()
	}

	return l, nil
}

func (l *LogViewer) tickCmd() tea.Cmd {
	return tea.Tick(logTickInterval, func(time.Time) tea.Msg {
		return nil
	})
}

func (l *LogViewer) performSearch() {
	l.matchLines = make([]int, 0)

	if l.searchQuery == "" {
		return
	}

	query := strings.ToLower(l.searchQuery)

	for i, line := range l.lines {
		if strings.Contains(strings.ToLower(line), query) {
			l.matchLines = append(l.matchLines, i)
		}
	}
}

func (l *LogViewer) isCurrentMatch(lineIdx int) bool {
	if len(l.matchLines) == 0 || l.matchIndex >= len(l.matchLines) {
		return false
	}

	return l.matchLines[l.matchIndex] == lineIdx
}

func (l *LogViewer) View(width, height int) string {
	l.width = width
	l.height = height
	layout := layoutViewer(l.styles.Modal, width, height)

	var b strings.Builder

	titleText := l.title
	if titleText == "" {
		titleText = "Logs: " + l.pod
	}

	title := l.styles.ModalTitle.Render(titleText)

	followIndicator := ""
	if l.follow {
		followIndicator = l.styles.StatusSuccess.Render(" [FOLLOW]")
	}

	var hint string
	if l.searchActive {
		hint = l.styles.Muted.Render("enter search • esc cancel")
	} else {
		hint = l.styles.Muted.Render("/ search • n/N next/prev • f follow • esc close")
	}

	titleBar := lipgloss.JoinHorizontal(lipgloss.Center, title, followIndicator, "  ", hint)
	b.WriteString(titleBar)
	b.WriteString("\n")

	if l.searchActive {
		l.searchInput.Width = layout.controlWidth
		b.WriteString(l.searchInput.View())
		b.WriteString("\n")
	} else if l.searchQuery != "" && len(l.matchLines) > 0 {
		label := matchLabel(l.searchQuery, l.matchIndex, len(l.matchLines))
		matchInfo := lipgloss.NewStyle().Foreground(l.styles.Primary).Render(label)
		b.WriteString(matchInfo)
		b.WriteString("\n")
	}

	b.WriteString(layout.separator)
	b.WriteString("\n")

	showSearch := l.searchActive || (l.searchQuery != "" && len(l.matchLines) > 0)
	visibleHeight := visibleViewerRows(l.styles.Modal, height, showSearch)
	endIdx := min(l.offset+visibleHeight, len(l.lines))

	startIdx := max(l.offset, 0)

	for i := startIdx; i < endIdx; i++ {
		line := utils.Truncate(l.lines[i], layout.lineWidth)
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

	return layout.modal.Render(b.String())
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
