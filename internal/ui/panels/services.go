package panels

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	corev1 "k8s.io/api/core/v1"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
	"github.com/Starlexxx/lazy-k8s/internal/utils"
)

type ServicesPanel struct {
	BasePanel
	client   *k8s.Client
	styles   *theme.Styles
	services []corev1.Service
	filtered []corev1.Service
}

func NewServicesPanel(client *k8s.Client, styles *theme.Styles) *ServicesPanel {
	return &ServicesPanel{
		BasePanel: BasePanel{
			title:       "Services",
			shortcutKey: "4",
		},
		client: client,
		styles: styles,
	}
}

func (p *ServicesPanel) Init() tea.Cmd {
	return p.Refresh()
}

func (p *ServicesPanel) Update(msg tea.Msg) (Panel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		p.handleNavigation(msg, len(p.filtered))

	case servicesLoadedMsg:
		p.services = msg.services
		p.applyFilter()

		return p, nil

	case RefreshMsg:
		if msg.PanelName == p.Title() {
			return p, p.Refresh()
		}
	}

	return p, nil
}

func (p *ServicesPanel) View() string {
	return renderList(&p.BasePanel, p.styles, p.filtered, p.renderServiceLine, nil)
}

func (p *ServicesPanel) renderServiceLine(svc *corev1.Service, line string) string {
	const (
		serviceDetailsReserve = 50
		typeWidth             = 12
		clusterIPWidth        = 15
		portsWidth            = 20
		externalIPWidth       = 18
		compactTypeWidth      = 10
		compactTypeReserve    = compactTypeWidth + compactSuffixMargins
	)

	svcType := string(svc.Spec.Type)

	if p.wide() {
		reserved := serviceDetailsReserve
		if p.extraWide() {
			reserved += externalIPWidth
		}

		nameW := max(p.width-reserved, minNameWidth)

		line += cell(svc.Name, nameW)
		line += columnGap + cell(svcType, typeWidth)
		line += columnGap + cell(svc.Spec.ClusterIP, clusterIPWidth)

		ports := k8s.GetServicePorts(svc)
		line += columnGap + utils.Truncate(ports, portsWidth)

		if p.extraWide() {
			extIP := k8s.GetServiceExternalIP(svc)
			line += columnGap + utils.Truncate(extIP, externalIPWidth)
		}
	} else {
		line = p.compactName(line, svc.Name, compactTypeReserve)
		line += columnGap + utils.Truncate(svcType, compactTypeWidth)
	}

	return line
}

func (p *ServicesPanel) DetailView(width, height int) string {
	if p.cursor >= len(p.filtered) {
		return "No service selected"
	}

	svc := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(p.styles.DetailTitle.Render("Service: " + svc.Name))
	b.WriteString("\n\n")

	b.WriteString(p.styles.DetailLabel.Render("Type:"))
	b.WriteString(p.styles.DetailValue.Render(string(svc.Spec.Type)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Cluster IP:"))
	b.WriteString(p.styles.DetailValue.Render(svc.Spec.ClusterIP))
	b.WriteString("\n")

	externalIP := k8s.GetServiceExternalIP(&svc)

	b.WriteString(p.styles.DetailLabel.Render("External IP:"))
	b.WriteString(p.styles.DetailValue.Render(externalIP))
	b.WriteString("\n")

	ports := k8s.GetServicePorts(&svc)

	b.WriteString(p.styles.DetailLabel.Render("Ports:"))
	b.WriteString(p.styles.DetailValue.Render(ports))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Age:"))
	b.WriteString(p.styles.DetailValue.Render(utils.FormatAgeFromMeta(svc.CreationTimestamp)))
	b.WriteString("\n")

	if p.allNs {
		b.WriteString(p.styles.DetailLabel.Render("Namespace:"))
		b.WriteString(p.styles.DetailValue.Render(svc.Namespace))
		b.WriteString("\n")
	}

	if len(svc.Spec.Selector) > 0 {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Selector:"))
		b.WriteString("\n")

		for k, v := range svc.Spec.Selector {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	if len(svc.Spec.Ports) > 0 {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Port Details:"))
		b.WriteString("\n")

		portRow := func(name, port, target, protocol string) string {
			const (
				portNameWidth  = 15
				portFieldWidth = 10
			)

			return fmt.Sprintf("  %-*s %-*s %-*s %-*s",
				portNameWidth, utils.Truncate(name, portNameWidth),
				portFieldWidth, port,
				portFieldWidth, target,
				portFieldWidth, protocol,
			)
		}

		header := portRow("NAME", "PORT", "TARGET", "PROTOCOL")
		b.WriteString(p.styles.TableHeader.Render(header))
		b.WriteString("\n")

		for _, port := range svc.Spec.Ports {
			name := port.Name
			if name == "" {
				name = "-"
			}

			row := portRow(
				name, fmt.Sprint(port.Port), port.TargetPort.String(), string(port.Protocol),
			)
			b.WriteString(p.styles.TableRow.Render(row))
			b.WriteString("\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(p.styles.Muted.Render("[p]ort-forward [d]escribe [y]aml [D]elete"))

	return b.String()
}

func (p *ServicesPanel) Refresh() tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()

		var (
			services []corev1.Service
			err      error
		)

		if p.allNs {
			services, err = p.client.ListServicesAllNamespaces(ctx)
		} else {
			services, err = p.client.ListServices(ctx, "")
		}

		if err != nil {
			return ErrorMsg{Error: err}
		}

		return servicesLoadedMsg{services: services}
	}
}

func (p *ServicesPanel) Delete() tea.Cmd {
	if p.cursor >= len(p.filtered) {
		return nil
	}

	svc := p.filtered[p.cursor]

	return func() tea.Msg {
		ctx := context.Background()

		err := p.client.DeleteService(ctx, svc.Namespace, svc.Name)
		if err != nil {
			return ErrorMsg{Error: err}
		}

		return StatusMsg{Message: fmt.Sprintf("Deleted service: %s", svc.Name)}
	}
}

func (p *ServicesPanel) SelectedItem() any {
	item := selectedItem(p.filtered, p.cursor)
	if item == nil {
		return nil
	}

	return item
}

func (p *ServicesPanel) SelectedName() string {
	return selectedName(p.filtered, p.cursor, func(svc corev1.Service) string {
		return svc.Name
	})
}

func (p *ServicesPanel) GetSelectedYAML() (string, error) {
	return marshalSelectedYAML(p.filtered, p.cursor)
}

func (p *ServicesPanel) GetSelectedDescribe() (string, error) {
	if p.cursor >= len(p.filtered) {
		return "", ErrNoSelection
	}

	svc := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Name:              %s\n", svc.Name))
	b.WriteString(fmt.Sprintf("Namespace:         %s\n", svc.Namespace))
	b.WriteString(fmt.Sprintf("Type:              %s\n", svc.Spec.Type))
	b.WriteString(fmt.Sprintf("IP:                %s\n", svc.Spec.ClusterIP))
	b.WriteString(fmt.Sprintf("External IP:       %s\n", k8s.GetServiceExternalIP(&svc)))

	if len(svc.Labels) > 0 {
		b.WriteString("\nLabels:\n")

		for k, v := range svc.Labels {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	if len(svc.Spec.Selector) > 0 {
		b.WriteString("\nSelector:\n")

		for k, v := range svc.Spec.Selector {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	if len(svc.Spec.Ports) > 0 {
		b.WriteString("\nPorts:\n")

		for _, port := range svc.Spec.Ports {
			name := port.Name
			if name == "" {
				name = "<unnamed>"
			}

			b.WriteString(
				fmt.Sprintf(
					"  %s  %d/%s -> %s\n",
					name,
					port.Port,
					port.Protocol,
					port.TargetPort.String(),
				),
			)
		}
	}

	return b.String(), nil
}

func (p *ServicesPanel) applyFilter() {
	p.filtered = filterByName(p.services, p.filter, (*corev1.Service).GetName, &p.cursor)
}

func (p *ServicesPanel) SetFilter(query string) {
	p.BasePanel.SetFilter(query)
	p.applyFilter()
}

func (p *ServicesPanel) SearchItems(query string) []SearchResult {
	return searchByName(
		p.services,
		query,
		p.title,
		func(svc corev1.Service) string { return svc.Name },
		func(svc corev1.Service) string { return svc.Namespace },
		func(svc corev1.Service) string { return string(svc.Spec.Type) },
	)
}

func (p *ServicesPanel) NavigateTo(name, namespace string) bool {
	return navigateTo(
		p.filtered,
		&p.cursor,
		func(svc corev1.Service) string { return svc.Name },
		func(svc corev1.Service) string { return svc.Namespace },
		name,
		namespace,
	)
}

type servicesLoadedMsg struct {
	services []corev1.Service
}
