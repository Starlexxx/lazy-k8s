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

type DeploymentsPanel struct {
	BasePanel
	client      *k8s.Client
	styles      *theme.Styles
	deployments []appsv1.Deployment
	filtered    []appsv1.Deployment
}

func NewDeploymentsPanel(client *k8s.Client, styles *theme.Styles) *DeploymentsPanel {
	return &DeploymentsPanel{
		BasePanel: BasePanel{
			title:       "Deployments",
			shortcutKey: "3",
		},
		client: client,
		styles: styles,
	}
}

func (p *DeploymentsPanel) Init() tea.Cmd {
	return p.Refresh()
}

func (p *DeploymentsPanel) Update(msg tea.Msg) (Panel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, panelKeys.Scale):
			if p.cursor >= len(p.filtered) {
				return p, nil
			}

			deploy := p.filtered[p.cursor]

			replicas := int32(0)
			if deploy.Spec.Replicas != nil {
				replicas = *deploy.Spec.Replicas
			}

			return p, func() tea.Msg {
				return ScaleRequestMsg{
					DeploymentName:  deploy.Name,
					Namespace:       deploy.Namespace,
					CurrentReplicas: replicas,
				}
			}
		case key.Matches(msg, panelKeys.Restart):
			if p.cursor >= len(p.filtered) {
				return p, nil
			}

			deploy := p.filtered[p.cursor]

			return p, func() tea.Msg {
				return RestartDeploymentRequestMsg{
					DeploymentName: deploy.Name,
					Namespace:      deploy.Namespace,
				}
			}
		case key.Matches(msg, panelKeys.Rollback):
			if p.cursor >= len(p.filtered) {
				return p, nil
			}

			deploy := p.filtered[p.cursor]

			return p, func() tea.Msg {
				return RollbackRequestMsg{
					DeploymentName: deploy.Name,
					Namespace:      deploy.Namespace,
				}
			}
		case key.Matches(msg, panelKeys.Diff):
			if p.cursor >= len(p.filtered) {
				return p, nil
			}

			deploy := p.filtered[p.cursor]

			return p, func() tea.Msg {
				return DiffRequestMsg{
					DeploymentName: deploy.Name,
					Namespace:      deploy.Namespace,
				}
			}
		default:
			p.handleNavigation(msg, len(p.filtered))
		}

	case deploymentsLoadedMsg:
		p.deployments = msg.deployments
		p.applyFilter()

		return p, nil

	case RefreshMsg:
		if msg.PanelName == p.Title() {
			return p, p.Refresh()
		}
	}

	return p, nil
}

func (p *DeploymentsPanel) View() string {
	return renderList(&p.BasePanel, p.styles, p.filtered, p.renderDeploymentLine, nil)
}

func (p *DeploymentsPanel) renderDeploymentLine(deploy *appsv1.Deployment, line string) string {
	const (
		deploymentDetailsReserve = 28
		imageWidth               = 30
	)

	ready := k8s.GetDeploymentReadyCount(deploy)

	readyStyle := p.styles.StatusRunning
	if deploy.Status.ReadyReplicas < k8s.GetDeploymentDesiredReplicas(deploy) {
		readyStyle = p.styles.StatusPending
	}

	if p.wide() {
		nameW := p.namespacedNameWidth(deploymentDetailsReserve)

		line += cell(deploy.Name, nameW)
		line += columnGap + readyStyle.Render(utils.PadRight(ready, readyCountWidth))

		age := utils.FormatAgeFromMeta(deploy.CreationTimestamp)
		line += columnGap + utils.PadRight(age, ageWidth)

		images := k8s.GetDeploymentImages(deploy)
		if len(images) > 0 {
			imgStr := utils.Truncate(images[0], imageWidth)
			line += columnGap + p.styles.Muted.Render(imgStr)
		}

		line += p.namespaceColumn(deploy.Namespace)
	} else {
		line = p.compactName(line, deploy.Name, compactReadyReserve)
		line += columnGap + readyStyle.Render(ready)
	}

	return line
}

func (p *DeploymentsPanel) DetailView(width, height int) string {
	if p.cursor >= len(p.filtered) {
		return "No deployment selected"
	}

	deploy := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(p.styles.DetailTitle.Render("Deployment: " + deploy.Name))
	b.WriteString("\n\n")

	b.WriteString(p.styles.DetailLabel.Render("Ready:"))
	b.WriteString(p.styles.DetailValue.Render(k8s.GetDeploymentReadyCount(&deploy)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Up-to-date:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", deploy.Status.UpdatedReplicas)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Available:"))
	b.WriteString(p.styles.DetailValue.Render(fmt.Sprintf("%d", deploy.Status.AvailableReplicas)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Age:"))
	b.WriteString(p.styles.DetailValue.Render(utils.FormatAgeFromMeta(deploy.CreationTimestamp)))
	b.WriteString("\n")

	if p.allNs {
		b.WriteString(p.styles.DetailLabel.Render("Namespace:"))
		b.WriteString(p.styles.DetailValue.Render(deploy.Namespace))
		b.WriteString("\n")
	}

	// Strategy
	b.WriteString(p.styles.DetailLabel.Render("Strategy:"))
	b.WriteString(p.styles.DetailValue.Render(string(deploy.Spec.Strategy.Type)))
	b.WriteString("\n")

	images := k8s.GetDeploymentImages(&deploy)
	if len(images) > 0 {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Images:"))
		b.WriteString("\n")

		for _, img := range images {
			b.WriteString("  " + img + "\n")
		}
	}

	if len(deploy.Status.Conditions) > 0 {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Conditions:"))
		b.WriteString("\n")

		for _, cond := range deploy.Status.Conditions {
			status := "False"
			if cond.Status == "True" {
				status = "True"
			}

			b.WriteString(fmt.Sprintf("  %s: %s\n", cond.Type, status))
		}
	}

	b.WriteString("\n")
	b.WriteString(
		p.styles.Muted.Render(
			"[s]cale [r]estart [R]ollback [V]ersion diff [l]ogs [d]escribe [y]aml [D]elete",
		),
	)

	return b.String()
}

func (p *DeploymentsPanel) Refresh() tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()

		var (
			deployments []appsv1.Deployment
			err         error
		)

		if p.allNs {
			deployments, err = p.client.ListDeploymentsAllNamespaces(ctx)
		} else {
			deployments, err = p.client.ListDeployments(ctx, "")
		}

		if err != nil {
			return ErrorMsg{Error: err}
		}

		return deploymentsLoadedMsg{deployments: deployments}
	}
}

func (p *DeploymentsPanel) Delete() tea.Cmd {
	if p.cursor >= len(p.filtered) {
		return nil
	}

	deploy := p.filtered[p.cursor]

	return func() tea.Msg {
		ctx := context.Background()

		err := p.client.DeleteDeployment(ctx, deploy.Namespace, deploy.Name)
		if err != nil {
			return ErrorMsg{Error: err}
		}

		return StatusMsg{Message: fmt.Sprintf("Deleted deployment: %s", deploy.Name)}
	}
}

func (p *DeploymentsPanel) SelectedItem() any {
	item := selectedItem(p.filtered, p.cursor)
	if item == nil {
		return nil
	}

	return item
}

func (p *DeploymentsPanel) SelectedName() string {
	return selectedName(
		p.filtered, p.cursor, func(d appsv1.Deployment) string { return d.Name },
	)
}

func (p *DeploymentsPanel) GetSelectedYAML() (string, error) {
	return marshalSelectedYAML(p.filtered, p.cursor)
}

func (p *DeploymentsPanel) GetSelectedDescribe() (string, error) {
	if p.cursor >= len(p.filtered) {
		return "", ErrNoSelection
	}

	deploy := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Name:               %s\n", deploy.Name))
	b.WriteString(fmt.Sprintf("Namespace:          %s\n", deploy.Namespace))
	b.WriteString(
		fmt.Sprintf(
			"CreationTimestamp:  %s\n",
			utils.FormatTimestampFromMeta(deploy.CreationTimestamp),
		),
	)
	b.WriteString(
		fmt.Sprintf(
			"Replicas:           %d desired | %d updated | %d total | %d available | %d unavailable\n",
			k8s.GetDeploymentDesiredReplicas(&deploy),
			deploy.Status.UpdatedReplicas,
			deploy.Status.Replicas,
			deploy.Status.AvailableReplicas,
			deploy.Status.UnavailableReplicas,
		),
	)
	b.WriteString(fmt.Sprintf("Strategy:           %s\n", deploy.Spec.Strategy.Type))

	if len(deploy.Labels) > 0 {
		b.WriteString("\nLabels:\n")

		for k, v := range deploy.Labels {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	b.WriteString("\nPod Template:\n")

	for _, container := range deploy.Spec.Template.Spec.Containers {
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

	if len(deploy.Status.Conditions) > 0 {
		b.WriteString("\nConditions:\n")

		for _, cond := range deploy.Status.Conditions {
			b.WriteString(fmt.Sprintf("  %s: %s (%s)\n", cond.Type, cond.Status, cond.Reason))
		}
	}

	return b.String(), nil
}

func (p *DeploymentsPanel) applyFilter() {
	p.filtered = filterByName(p.deployments, p.filter, (*appsv1.Deployment).GetName, &p.cursor)
}

func (p *DeploymentsPanel) SetFilter(query string) {
	p.BasePanel.SetFilter(query)
	p.applyFilter()
}

// SetTestDeployments replaces the deployment list for cross-package testing.
func (p *DeploymentsPanel) SetTestDeployments(
	deploys []appsv1.Deployment,
) {
	p.deployments = deploys
}

func (p *DeploymentsPanel) SearchItems(query string) []SearchResult {
	return searchByName(
		p.deployments,
		query,
		p.title,
		func(d appsv1.Deployment) string { return d.Name },
		func(d appsv1.Deployment) string { return d.Namespace },
		func(d appsv1.Deployment) string { return k8s.GetDeploymentReadyCount(&d) },
	)
}

func (p *DeploymentsPanel) NavigateTo(name, namespace string) bool {
	return navigateTo(
		p.filtered,
		&p.cursor,
		func(d appsv1.Deployment) string { return d.Name },
		func(d appsv1.Deployment) string { return d.Namespace },
		name,
		namespace,
	)
}

type deploymentsLoadedMsg struct {
	deployments []appsv1.Deployment
}
