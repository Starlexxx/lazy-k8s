package panels

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	appsv1 "k8s.io/api/apps/v1"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
	"github.com/Starlexxx/lazy-k8s/internal/utils"
)

type DaemonSetsPanel struct {
	BasePanel
	client     *k8s.Client
	styles     *theme.Styles
	daemonsets []appsv1.DaemonSet
	filtered   []appsv1.DaemonSet
}

func NewDaemonSetsPanel(client *k8s.Client, styles *theme.Styles) *DaemonSetsPanel {
	return &DaemonSetsPanel{
		BasePanel: BasePanel{
			title:       "DaemonSets",
			shortcutKey: "",
		},
		client: client,
		styles: styles,
	}
}

func (p *DaemonSetsPanel) Init() tea.Cmd {
	return p.Refresh()
}

func (p *DaemonSetsPanel) Update(msg tea.Msg) (Panel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, panelKeys.Restart):
			if p.cursor >= len(p.filtered) {
				return p, nil
			}

			ds := p.filtered[p.cursor]

			return p, func() tea.Msg {
				return RestartDaemonSetRequestMsg{
					DaemonSetName: ds.Name,
					Namespace:     ds.Namespace,
				}
			}
		default:
			p.handleNavigation(msg, len(p.filtered))
		}

	case daemonSetsLoadedMsg:
		p.daemonsets = msg.daemonsets
		p.applyFilter()

		return p, nil

	case RefreshMsg:
		if msg.PanelName == p.Title() {
			return p, p.Refresh()
		}
	}

	return p, nil
}

func (p *DaemonSetsPanel) View() string {
	return renderList(&p.BasePanel, p.styles, p.filtered, p.renderDaemonSetLine, nil)
}

func (p *DaemonSetsPanel) renderDaemonSetLine(ds *appsv1.DaemonSet, line string) string {
	ready := k8s.GetDaemonSetReadyCount(ds)

	readyStyle := p.styles.StatusRunning
	if ds.Status.NumberReady < ds.Status.DesiredNumberScheduled {
		readyStyle = p.styles.StatusPending
	}

	if p.wide() {
		nameW := p.namespacedNameWidth(readyAndAgeReserve)

		line += cell(ds.Name, nameW)
		line += columnGap + readyStyle.Render(utils.PadRight(ready, readyCountWidth))

		age := utils.FormatAgeFromMeta(ds.CreationTimestamp)
		line += columnGap + utils.PadRight(age, ageWidth)
		line += p.namespaceColumn(ds.Namespace)
	} else {
		line = p.compactName(line, ds.Name, compactReadyReserve)
		line += columnGap + readyStyle.Render(ready)
	}

	return line
}

func (p *DaemonSetsPanel) DetailView(width, height int) string {
	if p.cursor >= len(p.filtered) {
		return "No daemonset selected"
	}

	ds := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(p.styles.DetailTitle.Render("DaemonSet: " + ds.Name))
	b.WriteString("\n\n")

	b.WriteString(p.styles.DetailLabel.Render("Desired:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", ds.Status.DesiredNumberScheduled)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Current:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", ds.Status.CurrentNumberScheduled)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Ready:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", ds.Status.NumberReady)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Up-to-date:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", ds.Status.UpdatedNumberScheduled)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Available:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", ds.Status.NumberAvailable)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Age:"))
	b.WriteString(p.styles.DetailValue.Render(utils.FormatAgeFromMeta(ds.CreationTimestamp)))
	b.WriteString("\n")

	if p.allNs {
		b.WriteString(p.styles.DetailLabel.Render("Namespace:"))
		b.WriteString(p.styles.DetailValue.Render(ds.Namespace))
		b.WriteString("\n")
	}

	b.WriteString(p.styles.DetailLabel.Render("Update Strategy:"))
	b.WriteString(p.styles.DetailValue.Render(string(ds.Spec.UpdateStrategy.Type)))
	b.WriteString("\n")

	if len(ds.Spec.Template.Spec.NodeSelector) > 0 {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Node Selector:"))
		b.WriteString("\n")

		for k, v := range ds.Spec.Template.Spec.NodeSelector {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	images := k8s.GetDaemonSetImages(&ds)
	if len(images) > 0 {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Images:"))
		b.WriteString("\n")

		for _, img := range images {
			b.WriteString("  " + img + "\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(p.styles.Muted.Render("[r]estart [l]ogs [d]escribe [y]aml [D]elete"))

	return b.String()
}

func (p *DaemonSetsPanel) Refresh() tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()

		var (
			daemonsets []appsv1.DaemonSet
			err        error
		)

		if p.allNs {
			daemonsets, err = p.client.ListDaemonSetsAllNamespaces(ctx)
		} else {
			daemonsets, err = p.client.ListDaemonSets(ctx, "")
		}

		if err != nil {
			return ErrorMsg{Error: err}
		}

		return daemonSetsLoadedMsg{daemonsets: daemonsets}
	}
}

func (p *DaemonSetsPanel) Delete() tea.Cmd {
	if p.cursor >= len(p.filtered) {
		return nil
	}

	ds := p.filtered[p.cursor]

	return func() tea.Msg {
		ctx := context.Background()

		err := p.client.DeleteDaemonSet(ctx, ds.Namespace, ds.Name)
		if err != nil {
			return ErrorMsg{Error: err}
		}

		return StatusMsg{Message: fmt.Sprintf("Deleted daemonset: %s", ds.Name)}
	}
}

func (p *DaemonSetsPanel) SelectedItem() any {
	item := selectedItem(p.filtered, p.cursor)
	if item == nil {
		return nil
	}

	return item
}

func (p *DaemonSetsPanel) SelectedName() string {
	return selectedName(p.filtered, p.cursor, func(ds appsv1.DaemonSet) string { return ds.Name })
}

func (p *DaemonSetsPanel) GetSelectedYAML() (string, error) {
	return marshalSelectedYAML(p.filtered, p.cursor)
}

func (p *DaemonSetsPanel) GetSelectedDescribe() (string, error) {
	if p.cursor >= len(p.filtered) {
		return "", ErrNoSelection
	}

	ds := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Name:               %s\n", ds.Name))
	b.WriteString(fmt.Sprintf("Namespace:          %s\n", ds.Namespace))
	b.WriteString(
		fmt.Sprintf(
			"CreationTimestamp:  %s\n",
			utils.FormatTimestampFromMeta(ds.CreationTimestamp),
		),
	)
	b.WriteString(
		fmt.Sprintf(
			"Selector:           %s\n",
			ds.Spec.Selector.String(),
		),
	)
	b.WriteString(
		fmt.Sprintf(
			"Node-Selector:      %v\n",
			ds.Spec.Template.Spec.NodeSelector,
		),
	)
	b.WriteString(
		fmt.Sprintf(
			"Pods Status:        %d Running / %d Waiting / %d Succeeded / %d Failed\n",
			ds.Status.NumberReady,
			ds.Status.DesiredNumberScheduled-ds.Status.NumberReady,
			0,
			ds.Status.NumberMisscheduled,
		),
	)
	b.WriteString(fmt.Sprintf("Update Strategy:    %s\n", ds.Spec.UpdateStrategy.Type))

	if len(ds.Labels) > 0 {
		b.WriteString("\nLabels:\n")

		for k, v := range ds.Labels {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	b.WriteString("\nPod Template:\n")

	for _, container := range ds.Spec.Template.Spec.Containers {
		b.WriteString(fmt.Sprintf("  Container: %s\n", container.Name))
		b.WriteString(fmt.Sprintf("    Image:   %s\n", container.Image))

		if len(container.Ports) > 0 {
			b.WriteString("    Ports:   ")

			var ports []string
			for _, port := range container.Ports {
				ports = append(ports, fmt.Sprintf("%d/%s", port.ContainerPort, port.Protocol))
			}

			b.WriteString(strings.Join(ports, ", "))
			b.WriteString("\n")
		}
	}

	return b.String(), nil
}

func (p *DaemonSetsPanel) applyFilter() {
	p.filtered = filterByName(p.daemonsets, p.filter, (*appsv1.DaemonSet).GetName, &p.cursor)
}

func (p *DaemonSetsPanel) SetFilter(query string) {
	p.BasePanel.SetFilter(query)
	p.applyFilter()
}

func (p *DaemonSetsPanel) SearchItems(query string) []SearchResult {
	return searchByName(
		p.daemonsets,
		query,
		p.title,
		func(ds appsv1.DaemonSet) string { return ds.Name },
		func(ds appsv1.DaemonSet) string { return ds.Namespace },
		func(ds appsv1.DaemonSet) string { return k8s.GetDaemonSetReadyCount(&ds) },
	)
}

func (p *DaemonSetsPanel) NavigateTo(name, namespace string) bool {
	return navigateTo(
		p.filtered,
		&p.cursor,
		func(ds appsv1.DaemonSet) string { return ds.Name },
		func(ds appsv1.DaemonSet) string { return ds.Namespace },
		name,
		namespace,
	)
}

type daemonSetsLoadedMsg struct {
	daemonsets []appsv1.DaemonSet
}
