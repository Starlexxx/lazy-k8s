package panels

import (
	"context"
	"errors"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	sigs_yaml "sigs.k8s.io/yaml"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
)

var ErrNoSelection = errors.New("no item selected")

var panelKeys = theme.NewKeyMap()

type RefreshMsg struct {
	PanelName string
}

type ErrorMsg struct {
	Error error
}

type StatusMsg struct {
	Message string
}

// Used after mutating operations (scale, restart, etc.) to refresh all panels.
type RefreshAllPanelsMsg struct{}

// Displays a status notification and triggers a full panel refresh when processed.
type StatusWithRefreshMsg struct {
	Message string
}

type NamespaceSelectedMsg struct {
	Namespace string
}

type DiffRequestMsg struct {
	DeploymentName string
	Namespace      string
}

type ScaleRequestMsg struct {
	DeploymentName  string
	Namespace       string
	CurrentReplicas int32
}

type RollbackRequestMsg struct {
	DeploymentName string
	Namespace      string
}

type PortForwardRequestMsg struct {
	PodName   string
	Namespace string
	Ports     []int32
}

type ExecRequestMsg struct {
	PodName    string
	Namespace  string
	Containers []string
}

type ScaleStatefulSetRequestMsg struct {
	StatefulSetName string
	Namespace       string
	CurrentReplicas int32
}

type EditHPAMinReplicasRequestMsg struct {
	HPAName     string
	Namespace   string
	MinReplicas int32
}

type EditHPAMaxReplicasRequestMsg struct {
	HPAName     string
	Namespace   string
	MaxReplicas int32
}

// RestartDeploymentRequestMsg is emitted by the deployments panel
// so ui.go can execute the restart and record it in history.
type RestartDeploymentRequestMsg struct {
	DeploymentName string
	Namespace      string
}

// RestartStatefulSetRequestMsg is emitted by the statefulsets panel.
type RestartStatefulSetRequestMsg struct {
	StatefulSetName string
	Namespace       string
}

// RestartDaemonSetRequestMsg is emitted by the daemonsets panel.
type RestartDaemonSetRequestMsg struct {
	DaemonSetName string
	Namespace     string
}

// ToggleSuspendCronJobRequestMsg is emitted by the cronjobs panel.
type ToggleSuspendCronJobRequestMsg struct {
	CronJobName    string
	Namespace      string
	CurrentSuspend bool
}

// TriggerCronJobRequestMsg is emitted by the cronjobs panel.
type TriggerCronJobRequestMsg struct {
	CronJobName string
	Namespace   string
}

// MetricsMsg shares a read-only snapshot across panels.
type MetricsMsg struct {
	Pods  map[string]k8s.PodMetrics
	Nodes map[string]k8s.NodeMetrics
}

// SearchResult represents a single resource match from cross-panel global search.
type SearchResult struct {
	Name      string
	Namespace string
	Kind      string // panel Title(), e.g. "Pods", "Deployments"
	Status    string // resource-specific status string
	PanelIdx  int    // set by ui.go when aggregating results
}

type Panel interface {
	Update(msg tea.Msg) (Panel, tea.Cmd)
	View() string
	DetailView(width, height int) string
	Title() string
	ShortcutKey() string
	SetSize(width, height int)
	SetFocused(focused bool)
	IsFocused() bool
	SelectedItem() any
	SelectedName() string
	Refresh(ctx context.Context) tea.Cmd
	SetFilter(query string)
	SetAllNamespaces(all bool)
	GetSelectedYAML() (string, error)
	GetSelectedDescribe() (string, error)
	// SearchItems returns matches from the unfiltered item list without mutating panel state.
	SearchItems(query string) []SearchResult
	// NavigateTo positions the cursor on the item matching name+namespace.
	NavigateTo(name, namespace string) bool
}

type BasePanel struct {
	title       string
	shortcutKey string
	width       int
	height      int
	focused     bool
	filter      string
	allNs       bool
	cursor      int
}

func (b *BasePanel) Title() string {
	return b.title
}

func (b *BasePanel) ShortcutKey() string {
	return b.shortcutKey
}

func (b *BasePanel) SetSize(width, height int) {
	b.width = width
	b.height = height
}

func (b *BasePanel) SetFocused(focused bool) {
	b.focused = focused
}

func (b *BasePanel) IsFocused() bool {
	return b.focused
}

func (b *BasePanel) SetFilter(query string) {
	b.filter = query
}

func (b *BasePanel) SetAllNamespaces(all bool) {
	b.allNs = all
}

func (b *BasePanel) handleNavigation(msg tea.KeyMsg, count int) {
	switch {
	case key.Matches(msg, panelKeys.Up):
		b.MoveUp()
	case key.Matches(msg, panelKeys.Down):
		b.MoveDown(count)
	case key.Matches(msg, panelKeys.Top):
		b.MoveToTop()
	case key.Matches(msg, panelKeys.Bottom):
		b.MoveToBottom(count)
	}
}

func (b *BasePanel) MoveUp() {
	if b.cursor > 0 {
		b.cursor--
	}
}

func (b *BasePanel) MoveDown(maxItems int) {
	if b.cursor < maxItems-1 {
		b.cursor++
	}
}

func (b *BasePanel) MoveToTop() {
	b.cursor = 0
}

func (b *BasePanel) MoveToBottom(maxItems int) {
	b.cursor = max(maxItems-1, 0)
}

func (b *BasePanel) Cursor() int {
	return b.cursor
}

func (b *BasePanel) SetCursor(cursor int) {
	b.cursor = cursor
}

func (b *BasePanel) Width() int {
	return b.width
}

func (b *BasePanel) Height() int {
	return b.height
}

func (b *BasePanel) Filter() string {
	return b.filter
}

func (b *BasePanel) AllNamespaces() bool {
	return b.allNs
}

func filterByName[T any](items []T, filter string, name func(*T) string, cursor *int) []T {
	return filterItems(items, filter, func(item *T, query string) bool {
		return strings.Contains(strings.ToLower(name(item)), query)
	}, cursor)
}

// An empty filter reuses the source slice, but a refresh can still shrink it.
func filterItems[T any](items []T, filter string, matches func(*T, string) bool, cursor *int) []T {
	out := items

	if filter != "" {
		query := strings.ToLower(filter)
		out = make([]T, 0, len(items))

		for i := range items {
			if matches(&items[i], query) {
				out = append(out, items[i])
			}
		}
	}

	*cursor = max(0, min(*cursor, len(out)-1))

	return out
}

func renderList[T any](
	panel *BasePanel,
	styles *theme.Styles,
	items []T,
	renderLine func(item *T, prefix string) string,
	wideHeader func() string,
) string {
	frame, title, selected := styles.Panel, styles.PanelTitle, styles.ListItemSelected
	if panel.focused {
		frame, title, selected = styles.PanelFocused, styles.PanelTitleActive, styles.ListItemFocused
	}

	var b strings.Builder
	b.WriteString(title.Render(panel.renderTitle()))
	b.WriteByte('\n')

	const titleRows = 1

	reservedRows := frame.GetVerticalFrameSize() + titleRows

	if wideHeader != nil && panel.wide() {
		b.WriteString(wideHeader())
		b.WriteByte('\n')

		reservedRows++
	}

	start, end := panel.visibleWindow(len(items), reservedRows)
	for i := start; i < end; i++ {
		if i == panel.cursor {
			b.WriteString(selected.Render(renderLine(&items[i], cursorPrefix)))
		} else {
			b.WriteString(styles.ListItem.Render(renderLine(&items[i], rowIndent)))
		}

		b.WriteByte('\n')
	}

	return frame.Width(panel.width).Height(panel.height).Render(b.String())
}

func (b *BasePanel) visibleWindow(total, reservedRows int) (start, end int) {
	visible := max(b.height-reservedRows, 1)

	start = 0
	if b.cursor >= visible {
		start = b.cursor - visible + 1
	}

	end = min(start+visible, total)

	return start, end
}

// renderTitle returns the panel title string, optionally with a [key] suffix.
// When shortcutKey is empty the bracket is omitted.
func (b *BasePanel) renderTitle() string {
	if b.shortcutKey == "" {
		return b.title
	}

	return b.title + " [" + b.shortcutKey + "]"
}

// marshalSelectedYAML marshals the item at cursor to YAML.
func marshalSelectedYAML[T any](items []T, cursor int) (string, error) {
	if cursor >= len(items) {
		return "", ErrNoSelection
	}

	data, err := sigs_yaml.Marshal(items[cursor])
	if err != nil {
		return "", err
	}

	return string(data), nil
}

// selectedItem returns a pointer to the item at cursor, or nil.
func selectedItem[T any](items []T, cursor int) *T {
	if cursor >= len(items) {
		return nil
	}

	return &items[cursor]
}

// selectedName returns the name of the item at cursor via the name accessor.
func selectedName[T any](items []T, cursor int, name func(T) string) string {
	if cursor >= len(items) {
		return ""
	}

	return name(items[cursor])
}

// searchByName returns SearchResults for all items whose name contains query.
// status is a per-item callback to compute the Status field.
// namespace is a per-item callback; pass nil for cluster-scoped resources.
func searchByName[T any](
	items []T,
	query, kind string,
	name func(T) string,
	namespace func(T) string,
	status func(T) string,
) []SearchResult {
	if query == "" {
		return nil
	}

	q := strings.ToLower(query)

	var results []SearchResult

	for _, item := range items {
		if strings.Contains(strings.ToLower(name(item)), q) {
			ns := ""
			if namespace != nil {
				ns = namespace(item)
			}

			results = append(results, SearchResult{
				Name:      name(item),
				Namespace: ns,
				Kind:      kind,
				Status:    status(item),
			})
		}
	}

	return results
}

// navigateTo moves cursor to the first item matching name+namespace.
// For cluster-scoped resources pass nil for namespace and "" for targetNamespace.
func navigateTo[T any](
	items []T,
	cursor *int,
	name func(T) string,
	namespace func(T) string,
	targetName, targetNamespace string,
) bool {
	for i, item := range items {
		ns := ""
		if namespace != nil {
			ns = namespace(item)
		}

		if name(item) == targetName && ns == targetNamespace {
			*cursor = i

			return true
		}
	}

	return false
}
