package panels

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	autoscalingv2 "k8s.io/api/autoscaling/v2"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
	"github.com/Starlexxx/lazy-k8s/internal/utils"
)

type HPAPanel struct {
	BasePanel
	client   *k8s.Client
	styles   *theme.Styles
	hpas     []autoscalingv2.HorizontalPodAutoscaler
	filtered []autoscalingv2.HorizontalPodAutoscaler
}

func NewHPAPanel(client *k8s.Client, styles *theme.Styles) *HPAPanel {
	return &HPAPanel{
		BasePanel: BasePanel{
			title:       "HPAs",
			shortcutKey: "",
		},
		client: client,
		styles: styles,
	}
}

func (p *HPAPanel) Init() tea.Cmd {
	return p.Refresh()
}

func (p *HPAPanel) Update(msg tea.Msg) (Panel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "m":
			if p.cursor >= len(p.filtered) {
				return p, nil
			}

			hpa := p.filtered[p.cursor]

			minReplicas := int32(1)
			if hpa.Spec.MinReplicas != nil {
				minReplicas = *hpa.Spec.MinReplicas
			}

			return p, func() tea.Msg {
				return EditHPAMinReplicasRequestMsg{
					HPAName:     hpa.Name,
					Namespace:   hpa.Namespace,
					MinReplicas: minReplicas,
				}
			}
		case "M":
			if p.cursor >= len(p.filtered) {
				return p, nil
			}

			hpa := p.filtered[p.cursor]

			return p, func() tea.Msg {
				return EditHPAMaxReplicasRequestMsg{
					HPAName:     hpa.Name,
					Namespace:   hpa.Namespace,
					MaxReplicas: hpa.Spec.MaxReplicas,
				}
			}
		default:
			p.handleNavigation(msg, len(p.filtered))
		}

	case hpaLoadedMsg:
		p.hpas = msg.hpas
		p.applyFilter()

		return p, nil

	case RefreshMsg:
		if msg.PanelName == p.Title() {
			return p, p.Refresh()
		}
	}

	return p, nil
}

func (p *HPAPanel) View() string {
	return renderList(&p.BasePanel, p.styles, p.filtered, p.renderHPALine, nil)
}

func (p *HPAPanel) renderHPALine(hpa *autoscalingv2.HorizontalPodAutoscaler, line string) string {
	const (
		replicasAndTargetReserve = 35
		replicasWidth            = 12
		targetWidth              = 15
		compactReplicasReserve   = 15
		compactNameReserve       = 18
	)

	replicas := k8s.GetHPAReplicaCount(hpa)

	if p.wide() {
		nameW := p.namespacedNameWidth(replicasAndTargetReserve)

		line += cell(hpa.Name, nameW)
		line += columnGap + p.styles.StatusRunning.Render(utils.PadRight(replicas, replicasWidth))

		target := k8s.GetHPATargetRef(hpa)
		line += columnGap + cell(target, targetWidth)

		age := utils.FormatAgeFromMeta(hpa.CreationTimestamp)
		line += columnGap + utils.PadRight(age, ageWidth)
		line += p.namespaceColumn(hpa.Namespace)
	} else {
		line += utils.Truncate(hpa.Name, p.width-compactNameReserve)
		line = utils.PadRight(line, p.width-compactReplicasReserve)
		line += columnGap + p.styles.StatusRunning.Render(replicas)
	}

	return line
}

func (p *HPAPanel) DetailView(width, height int) string {
	if p.cursor >= len(p.filtered) {
		return "No HPA selected"
	}

	hpa := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(p.styles.DetailTitle.Render("HPA: " + hpa.Name))
	b.WriteString("\n\n")

	b.WriteString(p.styles.DetailLabel.Render("Target:"))
	b.WriteString(p.styles.DetailValue.Render(k8s.GetHPATargetRef(&hpa)))
	b.WriteString("\n")

	minReplicas := int32(1)
	if hpa.Spec.MinReplicas != nil {
		minReplicas = *hpa.Spec.MinReplicas
	}

	b.WriteString(p.styles.DetailLabel.Render("Min Replicas:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", minReplicas)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Max Replicas:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", hpa.Spec.MaxReplicas)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Current:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", hpa.Status.CurrentReplicas)))
	b.WriteString("\n")

	if hpa.Status.DesiredReplicas != hpa.Status.CurrentReplicas {
		b.WriteString(p.styles.DetailLabel.Render("Desired:"))
		b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", hpa.Status.DesiredReplicas)))
		b.WriteString("\n")
	}

	b.WriteString(p.styles.DetailLabel.Render("Age:"))
	b.WriteString(p.styles.DetailValue.Render(utils.FormatAgeFromMeta(hpa.CreationTimestamp)))
	b.WriteString("\n")

	if p.allNs {
		b.WriteString(p.styles.DetailLabel.Render("Namespace:"))
		b.WriteString(p.styles.DetailValue.Render(hpa.Namespace))
		b.WriteString("\n")
	}

	if len(hpa.Spec.Metrics) > 0 {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Metrics:"))
		b.WriteString("\n")

		for _, metric := range hpa.Spec.Metrics {
			b.WriteString(fmt.Sprintf("  Type: %s\n", metric.Type))

			switch metric.Type {
			case autoscalingv2.ResourceMetricSourceType:
				if metric.Resource != nil {
					b.WriteString(fmt.Sprintf("    Resource: %s\n", metric.Resource.Name))

					if metric.Resource.Target.AverageUtilization != nil {
						b.WriteString(
							fmt.Sprintf(
								"    Target: %d%%\n",
								*metric.Resource.Target.AverageUtilization,
							),
						)
					}
				}
			case autoscalingv2.ExternalMetricSourceType:
				if metric.External != nil {
					b.WriteString(fmt.Sprintf("    Metric: %s\n", metric.External.Metric.Name))
				}
			case autoscalingv2.ObjectMetricSourceType,
				autoscalingv2.PodsMetricSourceType,
				autoscalingv2.ContainerResourceMetricSourceType:
			}
		}
	}

	if len(hpa.Status.Conditions) > 0 {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Conditions:"))
		b.WriteString("\n")

		for _, cond := range hpa.Status.Conditions {
			b.WriteString(fmt.Sprintf("  %s: %s\n", cond.Type, cond.Status))
		}
	}

	b.WriteString("\n")
	b.WriteString(p.styles.Muted.Render("[m]in replicas [M]ax replicas [d]escribe [y]aml [D]elete"))

	return b.String()
}

func (p *HPAPanel) Refresh() tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()

		var (
			hpas []autoscalingv2.HorizontalPodAutoscaler
			err  error
		)

		if p.allNs {
			hpas, err = p.client.ListHPAsAllNamespaces(ctx)
		} else {
			hpas, err = p.client.ListHPAs(ctx, "")
		}

		if err != nil {
			return ErrorMsg{Error: err}
		}

		return hpaLoadedMsg{hpas: hpas}
	}
}

func (p *HPAPanel) Delete() tea.Cmd {
	if p.cursor >= len(p.filtered) {
		return nil
	}

	hpa := p.filtered[p.cursor]

	return func() tea.Msg {
		ctx := context.Background()

		err := p.client.DeleteHPA(ctx, hpa.Namespace, hpa.Name)
		if err != nil {
			return ErrorMsg{Error: err}
		}

		return StatusMsg{Message: fmt.Sprintf("Deleted HPA: %s", hpa.Name)}
	}
}

func (p *HPAPanel) SelectedItem() any {
	item := selectedItem(p.filtered, p.cursor)
	if item == nil {
		return nil
	}

	return item
}

func (p *HPAPanel) SelectedName() string {
	return selectedName(
		p.filtered,
		p.cursor,
		func(h autoscalingv2.HorizontalPodAutoscaler) string { return h.Name },
	)
}

func (p *HPAPanel) GetSelectedYAML() (string, error) {
	return marshalSelectedYAML(p.filtered, p.cursor)
}

func (p *HPAPanel) GetSelectedDescribe() (string, error) {
	if p.cursor >= len(p.filtered) {
		return "", ErrNoSelection
	}

	hpa := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Name:               %s\n", hpa.Name))
	b.WriteString(fmt.Sprintf("Namespace:          %s\n", hpa.Namespace))
	b.WriteString(
		fmt.Sprintf(
			"CreationTimestamp:  %s\n",
			utils.FormatTimestampFromMeta(hpa.CreationTimestamp),
		),
	)
	b.WriteString(
		fmt.Sprintf(
			"Reference:          %s/%s\n",
			hpa.Spec.ScaleTargetRef.Kind,
			hpa.Spec.ScaleTargetRef.Name,
		),
	)

	minReplicas := int32(1)
	if hpa.Spec.MinReplicas != nil {
		minReplicas = *hpa.Spec.MinReplicas
	}

	b.WriteString(fmt.Sprintf("Min Replicas:       %d\n", minReplicas))
	b.WriteString(fmt.Sprintf("Max Replicas:       %d\n", hpa.Spec.MaxReplicas))
	b.WriteString(fmt.Sprintf("Current Replicas:   %d\n", hpa.Status.CurrentReplicas))
	b.WriteString(fmt.Sprintf("Desired Replicas:   %d\n", hpa.Status.DesiredReplicas))

	if len(hpa.Labels) > 0 {
		b.WriteString("\nLabels:\n")

		for k, v := range hpa.Labels {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	if len(hpa.Spec.Metrics) > 0 {
		b.WriteString("\nMetrics:\n")

		for _, metric := range hpa.Spec.Metrics {
			b.WriteString(fmt.Sprintf("  - Type: %s\n", metric.Type))
		}
	}

	if len(hpa.Status.Conditions) > 0 {
		b.WriteString("\nConditions:\n")

		for _, cond := range hpa.Status.Conditions {
			b.WriteString(fmt.Sprintf("  %s: %s (%s)\n", cond.Type, cond.Status, cond.Reason))
		}
	}

	return b.String(), nil
}

func (p *HPAPanel) applyFilter() {
	p.filtered = filterByName(
		p.hpas, p.filter, (*autoscalingv2.HorizontalPodAutoscaler).GetName, &p.cursor,
	)
}

func (p *HPAPanel) SetFilter(query string) {
	p.BasePanel.SetFilter(query)
	p.applyFilter()
}

func (p *HPAPanel) SearchItems(query string) []SearchResult {
	return searchByName(
		p.hpas,
		query,
		p.title,
		func(h autoscalingv2.HorizontalPodAutoscaler) string { return h.Name },
		func(h autoscalingv2.HorizontalPodAutoscaler) string { return h.Namespace },
		func(h autoscalingv2.HorizontalPodAutoscaler) string { return k8s.GetHPAReplicaCount(&h) },
	)
}

func (p *HPAPanel) NavigateTo(name, namespace string) bool {
	return navigateTo(
		p.filtered,
		&p.cursor,
		func(h autoscalingv2.HorizontalPodAutoscaler) string { return h.Name },
		func(h autoscalingv2.HorizontalPodAutoscaler) string { return h.Namespace },
		name,
		namespace,
	)
}

type hpaLoadedMsg struct {
	hpas []autoscalingv2.HorizontalPodAutoscaler
}
