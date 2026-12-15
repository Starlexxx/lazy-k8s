package panels

import (
	"context"
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	corev1 "k8s.io/api/core/v1"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
	"github.com/Starlexxx/lazy-k8s/internal/utils"
)

type EventsPanel struct {
	BasePanel
	client   *k8s.Client
	styles   *theme.Styles
	events   []corev1.Event
	filtered []corev1.Event
}

func NewEventsPanel(client *k8s.Client, styles *theme.Styles) *EventsPanel {
	return &EventsPanel{
		BasePanel: BasePanel{
			title:       "Events",
			shortcutKey: "8",
		},
		client: client,
		styles: styles,
	}
}

func (p *EventsPanel) Init() tea.Cmd {
	return p.Refresh()
}

func (p *EventsPanel) Update(msg tea.Msg) (Panel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		p.handleNavigation(msg, len(p.filtered))

	case eventsLoadedMsg:
		p.events = msg.events
		// Sort by last timestamp (most recent first)
		sort.Slice(p.events, func(i, j int) bool {
			ti := p.events[i].LastTimestamp.Time

			tj := p.events[j].LastTimestamp.Time
			if ti.IsZero() {
				ti = p.events[i].EventTime.Time
			}

			if tj.IsZero() {
				tj = p.events[j].EventTime.Time
			}

			return ti.After(tj)
		})
		p.applyFilter()

		return p, nil

	case RefreshMsg:
		if msg.PanelName == p.Title() {
			return p, p.Refresh()
		}
	}

	return p, nil
}

func (p *EventsPanel) View() string {
	return renderList(&p.BasePanel, p.styles, p.filtered, p.renderEventLine, nil)
}

func (p *EventsPanel) renderEventLine(event *corev1.Event, line string) string {
	const (
		eventDetailsReserve = 50
		eventTypeWidth      = 8
		objectWidth         = 25
		compactTypeReserve  = eventTypeWidth + compactSuffixMargins
	)

	eventType := event.Type

	typeStyle := p.styles.StatusRunning
	if eventType == "Warning" {
		typeStyle = p.styles.StatusWarning
	}

	if p.wide() {
		reasonW := p.namespacedNameWidth(eventDetailsReserve)

		line += cell(event.Reason, reasonW)
		line += columnGap + typeStyle.Render(cell(eventType, eventTypeWidth))

		object := fmt.Sprintf(
			"%s/%s",
			event.InvolvedObject.Kind,
			event.InvolvedObject.Name,
		)
		line += columnGap + cell(object, objectWidth)

		lastSeen := event.LastTimestamp.Time
		if lastSeen.IsZero() {
			lastSeen = event.EventTime.Time
		}

		age := utils.FormatAge(lastSeen)
		line += columnGap + utils.PadRight(age, ageWidth)
		line += p.namespaceColumn(event.Namespace)
	} else {
		line = p.compactName(line, event.Reason, compactTypeReserve)
		line += columnGap + typeStyle.Render(utils.Truncate(eventType, eventTypeWidth))
	}

	return line
}

func (p *EventsPanel) DetailView(width, height int) string {
	if p.cursor >= len(p.filtered) {
		return "No event selected"
	}

	event := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(p.styles.DetailTitle.Render("Event"))
	b.WriteString("\n\n")

	typeStyle := p.styles.StatusRunning
	if event.Type == "Warning" {
		typeStyle = p.styles.StatusWarning
	}

	b.WriteString(p.styles.DetailLabel.Render("Type:"))
	b.WriteString(typeStyle.Render(event.Type))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Reason:"))
	b.WriteString(p.styles.DetailValue.Render(event.Reason))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Object:"))
	b.WriteString(
		p.styles.DetailValue.Render(
			fmt.Sprintf("%s/%s", event.InvolvedObject.Kind, event.InvolvedObject.Name),
		),
	)
	b.WriteString("\n")

	lastSeen := event.LastTimestamp.Time
	if lastSeen.IsZero() {
		lastSeen = event.EventTime.Time
	}

	b.WriteString(p.styles.DetailLabel.Render("Last Seen:"))
	b.WriteString(p.styles.DetailValue.Render(utils.FormatAge(lastSeen)))
	b.WriteString("\n")

	firstSeen := event.FirstTimestamp.Time
	if !firstSeen.IsZero() {
		b.WriteString(p.styles.DetailLabel.Render("First Seen:"))
		b.WriteString(p.styles.DetailValue.Render(utils.FormatAge(firstSeen)))
		b.WriteString("\n")
	}

	b.WriteString(p.styles.DetailLabel.Render("Count:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", event.Count)))
	b.WriteString("\n")

	if p.allNs {
		b.WriteString(p.styles.DetailLabel.Render("Namespace:"))
		b.WriteString(p.styles.DetailValue.Render(event.Namespace))
		b.WriteString("\n")
	}

	if event.Source.Component != "" {
		b.WriteString(p.styles.DetailLabel.Render("Source:"))

		source := event.Source.Component
		if event.Source.Host != "" {
			source += " on " + event.Source.Host
		}

		b.WriteString(p.styles.DetailValue.Render(source))
		b.WriteString("\n")
	}

	b.WriteString("\n")
	b.WriteString(p.styles.DetailTitle.Render("Message:"))
	b.WriteString("\n")

	const messageIndent = "  "

	wrapped := utils.WrapText(event.Message, width-2*len(messageIndent))
	for _, line := range wrapped {
		b.WriteString(messageIndent + line + "\n")
	}

	return b.String()
}

func (p *EventsPanel) Refresh() tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()

		var (
			events []corev1.Event
			err    error
		)

		if p.allNs {
			events, err = p.client.ListEventsAllNamespaces(ctx)
		} else {
			events, err = p.client.ListEvents(ctx, "")
		}

		if err != nil {
			return ErrorMsg{Error: err}
		}

		return eventsLoadedMsg{events: events}
	}
}

func (p *EventsPanel) Delete() tea.Cmd {
	return func() tea.Msg {
		return StatusMsg{Message: "Events cannot be deleted"}
	}
}

func (p *EventsPanel) SelectedItem() any {
	item := selectedItem(p.filtered, p.cursor)
	if item == nil {
		return nil
	}

	return item
}

func (p *EventsPanel) SelectedName() string {
	return selectedName(p.filtered, p.cursor, func(e corev1.Event) string { return e.Name })
}

func (p *EventsPanel) GetSelectedYAML() (string, error) {
	return marshalSelectedYAML(p.filtered, p.cursor)
}

func (p *EventsPanel) GetSelectedDescribe() (string, error) {
	if p.cursor >= len(p.filtered) {
		return "", ErrNoSelection
	}

	event := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Name:          %s\n", event.Name))
	b.WriteString(fmt.Sprintf("Namespace:     %s\n", event.Namespace))
	b.WriteString(fmt.Sprintf("Type:          %s\n", event.Type))
	b.WriteString(fmt.Sprintf("Reason:        %s\n", event.Reason))
	b.WriteString(
		fmt.Sprintf("Object:        %s/%s\n", event.InvolvedObject.Kind, event.InvolvedObject.Name),
	)
	b.WriteString(fmt.Sprintf("Count:         %d\n", event.Count))

	if !event.FirstTimestamp.IsZero() {
		b.WriteString(
			fmt.Sprintf("First Seen:    %s\n", utils.FormatTimestampFromMeta(event.FirstTimestamp)),
		)
	}

	if !event.LastTimestamp.IsZero() {
		b.WriteString(
			fmt.Sprintf("Last Seen:     %s\n", utils.FormatTimestampFromMeta(event.LastTimestamp)),
		)
	}

	if event.Source.Component != "" {
		b.WriteString(fmt.Sprintf("Source:        %s\n", event.Source.Component))
	}

	b.WriteString(fmt.Sprintf("\nMessage:\n%s\n", event.Message))

	return b.String(), nil
}

func (p *EventsPanel) applyFilter() {
	p.filtered = filterItems(p.events, p.filter, matchesEvent, &p.cursor)
}

func matchesEvent(event *corev1.Event, query string) bool {
	return strings.Contains(strings.ToLower(event.Reason), query) ||
		strings.Contains(strings.ToLower(event.Message), query) ||
		strings.Contains(strings.ToLower(event.InvolvedObject.Name), query)
}

func (p *EventsPanel) SetFilter(query string) {
	p.BasePanel.SetFilter(query)
	p.applyFilter()
}

func (p *EventsPanel) SearchItems(query string) []SearchResult {
	if query == "" {
		return nil
	}

	q := strings.ToLower(query)

	var results []SearchResult

	for i := range p.events {
		event := &p.events[i]
		if matchesEvent(event, q) {
			results = append(results, SearchResult{
				Name:      event.Name,
				Namespace: event.Namespace,
				Kind:      p.title,
				Status:    event.Reason,
			})
		}
	}

	return results
}

func (p *EventsPanel) NavigateTo(name, namespace string) bool {
	return navigateTo(
		p.filtered,
		&p.cursor,
		func(e corev1.Event) string { return e.Name },
		func(e corev1.Event) string { return e.Namespace },
		name,
		namespace,
	)
}

type eventsLoadedMsg struct {
	events []corev1.Event
}
