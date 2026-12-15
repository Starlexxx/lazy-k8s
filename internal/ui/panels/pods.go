package panels

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	corev1 "k8s.io/api/core/v1"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
	"github.com/Starlexxx/lazy-k8s/internal/utils"
)

const (
	podReadyWidth    = 5
	podRestartsWidth = 8
)

type PodsPanel struct {
	BasePanel
	client   *k8s.Client
	styles   *theme.Styles
	pods     []corev1.Pod
	filtered []corev1.Pod
	metrics  map[string]k8s.PodMetrics
}

func NewPodsPanel(client *k8s.Client, styles *theme.Styles) *PodsPanel {
	return &PodsPanel{
		BasePanel: BasePanel{
			title:       "Pods",
			shortcutKey: "2",
		},
		client: client,
		styles: styles,
	}
}

func (p *PodsPanel) Init() tea.Cmd {
	return p.Refresh()
}

func (p *PodsPanel) Update(msg tea.Msg) (Panel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, panelKeys.PortForward):
			if p.cursor >= len(p.filtered) {
				return p, nil
			}

			pod := p.filtered[p.cursor]

			var ports []int32

			for _, container := range pod.Spec.Containers {
				for _, port := range container.Ports {
					ports = append(ports, port.ContainerPort)
				}
			}

			return p, func() tea.Msg {
				return PortForwardRequestMsg{
					PodName:   pod.Name,
					Namespace: pod.Namespace,
					Ports:     ports,
				}
			}
		case key.Matches(msg, panelKeys.Exec):
			if p.cursor >= len(p.filtered) {
				return p, nil
			}

			pod := p.filtered[p.cursor]

			var containers []string
			for _, container := range pod.Spec.Containers {
				containers = append(containers, container.Name)
			}

			return p, func() tea.Msg {
				return ExecRequestMsg{
					PodName:    pod.Name,
					Namespace:  pod.Namespace,
					Containers: containers,
				}
			}
		default:
			p.handleNavigation(msg, len(p.filtered))
		}

	case podsLoadedMsg:
		p.pods = msg.pods
		p.applyFilter()

		return p, nil

	case MetricsMsg:
		p.metrics = msg.Pods

		return p, nil

	case RefreshMsg:
		if msg.PanelName == p.Title() {
			return p, p.Refresh()
		}
	}

	return p, nil
}

func (p *PodsPanel) View() string {
	return renderList(&p.BasePanel, p.styles, p.filtered, p.renderPodLine, p.renderPodHeader)
}

func (p *PodsPanel) renderPodHeader() string {
	hasMetrics := len(p.metrics) > 0

	header := rowIndent + utils.PadRight("NAME", p.podNameWidth(hasMetrics))

	if hasMetrics {
		header += metricsHeader()
	}

	header += columnGap + utils.PadRight("STATUS", statusWidth)
	header += columnGap + utils.PadRight("READY", podReadyWidth)
	header += columnGap + utils.PadRight("RESTARTS", podRestartsWidth)
	header += columnGap + utils.PadRight("AGE", ageWidth)

	if p.showNamespace() {
		header += columnGap + utils.PadRight("NAMESPACE", namespaceWidth)
	}

	return p.styles.TableHeader.Render(
		utils.Truncate(header, p.width-p.styles.Panel.GetHorizontalPadding()),
	)
}

func (p *PodsPanel) podNameWidth(hasMetrics bool) int {
	reserved := tableReserve(hasMetrics, statusWidth, podReadyWidth, podRestartsWidth, ageWidth)

	return p.namespacedNameWidth(reserved)
}

func (p *PodsPanel) renderPodLine(pod *corev1.Pod, line string) string {
	status := k8s.GetPodStatus(pod)
	statusStyle := p.styles.GetStatusStyle(status)

	metricsKey := pod.Namespace + "/" + pod.Name

	var metrics string

	if m, ok := p.metrics[metricsKey]; ok {
		metrics = metricsColumns(p.styles, m.CPU, m.Memory)
	}

	if !p.wide() {
		line = p.compactMetricRow(line, pod.Name, metrics, defaultNameReserve, compactStatusReserve)

		return line + columnGap + statusStyle.Render(utils.Truncate(status, statusWidth))
	}

	line += cell(pod.Name, p.podNameWidth(metrics != "")) + metrics
	line += columnGap + statusStyle.Render(cell(status, statusWidth))

	ready := k8s.GetPodReadyCount(pod)
	line += columnGap + utils.PadRight(ready, podReadyWidth)

	restarts := fmt.Sprintf("%d", k8s.GetPodRestarts(pod))
	line += columnGap + utils.PadRight(restarts, podRestartsWidth)

	age := utils.FormatAgeFromMeta(pod.CreationTimestamp)
	line += columnGap + utils.PadRight(age, ageWidth)

	line += p.namespaceColumn(pod.Namespace)

	return line
}

func (p *PodsPanel) DetailView(width, height int) string {
	if p.cursor >= len(p.filtered) {
		return "No pod selected"
	}

	pod := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(p.styles.DetailTitle.Render("Pod: " + pod.Name))
	b.WriteString("\n\n")

	status := k8s.GetPodStatus(&pod)

	b.WriteString(p.styles.DetailLabel.Render("Status:"))
	b.WriteString(p.styles.GetStatusStyle(status).Render(status))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Ready:"))
	b.WriteString(p.styles.DetailValue.Render(k8s.GetPodReadyCount(&pod)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Restarts:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", k8s.GetPodRestarts(&pod))))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Age:"))
	b.WriteString(p.styles.DetailValue.Render(utils.FormatAgeFromMeta(pod.CreationTimestamp)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Node:"))
	b.WriteString(p.styles.DetailValue.Render(pod.Spec.NodeName))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("IP:"))
	b.WriteString(p.styles.DetailValue.Render(pod.Status.PodIP))
	b.WriteString("\n")

	if p.allNs {
		b.WriteString(p.styles.DetailLabel.Render("Namespace:"))
		b.WriteString(p.styles.DetailValue.Render(pod.Namespace))
		b.WriteString("\n")
	}

	// Show metrics if available
	metricsKey := pod.Namespace + "/" + pod.Name
	if m, ok := p.metrics[metricsKey]; ok {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Resource Usage:"))
		b.WriteString("\n")

		b.WriteString(p.styles.DetailLabel.Render("CPU:"))
		b.WriteString(p.styles.DetailValue.Render(utils.FormatCPU(m.CPU)))
		b.WriteString("\n")

		b.WriteString(p.styles.DetailLabel.Render("Memory:"))
		b.WriteString(p.styles.DetailValue.Render(utils.FormatMemory(m.Memory)))
		b.WriteString("\n")
	}

	b.WriteString("\n")
	b.WriteString(p.styles.DetailTitle.Render("Containers:"))
	b.WriteString("\n")

	containerRow := func(name, ready, state, restarts string) string {
		const (
			containerNameWidth  = 20
			containerReadyWidth = 8
		)

		return fmt.Sprintf("  %-*s %-*s %-*s %-*s",
			containerNameWidth, utils.Truncate(name, containerNameWidth),
			containerReadyWidth, ready,
			statusWidth, utils.Truncate(state, statusWidth),
			podRestartsWidth, restarts,
		)
	}

	header := containerRow("NAME", "READY", "STATUS", "RESTARTS")
	b.WriteString(p.styles.TableHeader.Render(header))
	b.WriteString("\n")

	for _, container := range pod.Spec.Containers {
		var cs *corev1.ContainerStatus

		for i := range pod.Status.ContainerStatuses {
			if pod.Status.ContainerStatuses[i].Name == container.Name {
				cs = &pod.Status.ContainerStatuses[i]

				break
			}
		}

		ready := "false"
		state := "Unknown"
		restarts := int32(0)

		if cs != nil {
			if cs.Ready {
				ready = "true"
			}

			restarts = cs.RestartCount

			if cs.State.Running != nil {
				state = "Running"
			} else if cs.State.Waiting != nil {
				state = cs.State.Waiting.Reason
			} else if cs.State.Terminated != nil {
				state = cs.State.Terminated.Reason
			}
		}

		row := containerRow(container.Name, ready, state, fmt.Sprint(restarts))
		b.WriteString(p.styles.TableRow.Render(row))
		b.WriteString("\n")
	}

	b.WriteString("\n")
	b.WriteString(p.styles.Muted.Render("[l]ogs [x]exec [p]ort-forward [d]escribe [y]aml [D]elete"))

	return b.String()
}

func (p *PodsPanel) Refresh() tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()

		var (
			pods []corev1.Pod
			err  error
		)

		if p.allNs {
			pods, err = p.client.ListPodsAllNamespaces(ctx)
		} else {
			pods, err = p.client.ListPods(ctx, "")
		}

		if err != nil {
			return ErrorMsg{Error: err}
		}

		return podsLoadedMsg{pods: pods}
	}
}

func (p *PodsPanel) Delete() tea.Cmd {
	if p.cursor >= len(p.filtered) {
		return nil
	}

	pod := p.filtered[p.cursor]

	return func() tea.Msg {
		ctx := context.Background()

		err := p.client.DeletePod(ctx, pod.Namespace, pod.Name)
		if err != nil {
			return ErrorMsg{Error: err}
		}

		return StatusMsg{Message: fmt.Sprintf("Deleted pod: %s", pod.Name)}
	}
}

func (p *PodsPanel) SelectedItem() any {
	item := selectedItem(p.filtered, p.cursor)
	if item == nil {
		return nil
	}

	return item
}

func (p *PodsPanel) SelectedName() string {
	return selectedName(p.filtered, p.cursor, func(pod corev1.Pod) string {
		return pod.Name
	})
}

func (p *PodsPanel) SelectedPod() *corev1.Pod {
	return selectedItem(p.filtered, p.cursor)
}

func (p *PodsPanel) GetSelectedYAML() (string, error) {
	return marshalSelectedYAML(p.filtered, p.cursor)
}

func (p *PodsPanel) GetSelectedDescribe() (string, error) {
	if p.cursor >= len(p.filtered) {
		return "", ErrNoSelection
	}

	pod := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Name:         %s\n", pod.Name))
	b.WriteString(fmt.Sprintf("Namespace:    %s\n", pod.Namespace))
	b.WriteString(fmt.Sprintf("Node:         %s\n", pod.Spec.NodeName))

	startTime := ""
	if pod.Status.StartTime != nil {
		startTime = utils.FormatTimestampFromMeta(*pod.Status.StartTime)
	}

	b.WriteString(fmt.Sprintf("Start Time:   %s\n", startTime))
	b.WriteString(fmt.Sprintf("Status:       %s\n", k8s.GetPodStatus(&pod)))
	b.WriteString(fmt.Sprintf("IP:           %s\n", pod.Status.PodIP))

	if len(pod.Labels) > 0 {
		b.WriteString("\nLabels:\n")

		for k, v := range pod.Labels {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	if len(pod.Annotations) > 0 {
		b.WriteString("\nAnnotations:\n")

		for k, v := range pod.Annotations {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	b.WriteString("\nContainers:\n")

	for _, container := range pod.Spec.Containers {
		b.WriteString(fmt.Sprintf("  %s:\n", container.Name))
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

		for _, cs := range pod.Status.ContainerStatuses {
			if cs.Name == container.Name {
				b.WriteString(fmt.Sprintf("    Ready:   %v\n", cs.Ready))
				b.WriteString(fmt.Sprintf("    Restarts: %d\n", cs.RestartCount))

				break
			}
		}
	}

	return b.String(), nil
}

func (p *PodsPanel) applyFilter() {
	p.filtered = filterByName(p.pods, p.filter, (*corev1.Pod).GetName, &p.cursor)
}

func (p *PodsPanel) SetFilter(query string) {
	p.BasePanel.SetFilter(query)
	p.applyFilter()
}

// SetTestPods replaces the pod list for cross-package testing.
func (p *PodsPanel) SetTestPods(pods []corev1.Pod) {
	p.pods = pods
}

func (p *PodsPanel) SearchItems(query string) []SearchResult {
	return searchByName(
		p.pods,
		query,
		p.title,
		func(pod corev1.Pod) string { return pod.Name },
		func(pod corev1.Pod) string { return pod.Namespace },
		func(pod corev1.Pod) string { return k8s.GetPodStatus(&pod) },
	)
}

func (p *PodsPanel) NavigateTo(name, namespace string) bool {
	return navigateTo(
		p.filtered,
		&p.cursor,
		func(pod corev1.Pod) string { return pod.Name },
		func(pod corev1.Pod) string { return pod.Namespace },
		name,
		namespace,
	)
}

type podsLoadedMsg struct {
	pods []corev1.Pod
}
