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

type ServiceAccountsPanel struct {
	BasePanel
	client          *k8s.Client
	styles          *theme.Styles
	serviceAccounts []corev1.ServiceAccount
	filtered        []corev1.ServiceAccount
}

func NewServiceAccountsPanel(client *k8s.Client, styles *theme.Styles) *ServiceAccountsPanel {
	return &ServiceAccountsPanel{
		BasePanel: BasePanel{
			title:       "ServiceAccounts",
			shortcutKey: "",
		},
		client: client,
		styles: styles,
	}
}

func (p *ServiceAccountsPanel) Init() tea.Cmd {
	return p.Refresh()
}

func (p *ServiceAccountsPanel) Update(msg tea.Msg) (Panel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		p.handleNavigation(msg, len(p.filtered))

	case serviceAccountsLoadedMsg:
		p.serviceAccounts = msg.serviceAccounts
		p.applyFilter()

		return p, nil

	case RefreshMsg:
		if msg.PanelName == p.Title() {
			return p, p.Refresh()
		}
	}

	return p, nil
}

func (p *ServiceAccountsPanel) View() string {
	return renderList(&p.BasePanel, p.styles, p.filtered, p.renderServiceAccountLine, nil)
}

func (p *ServiceAccountsPanel) renderServiceAccountLine(
	sa *corev1.ServiceAccount,
	line string,
) string {
	const compactSecretsReserve = 25

	secrets := k8s.GetServiceAccountSecretsSummary(sa)

	if p.wide() {
		nameW := p.namespacedNameWidth(summaryAndAgeReserve)

		line += cell(sa.Name, nameW)
		line += columnGap + p.styles.StatusRunning.Render(utils.PadRight(secrets, summaryWidth))

		age := utils.FormatAgeFromMeta(sa.CreationTimestamp)
		line += columnGap + utils.PadRight(age, ageWidth)
		line += p.namespaceColumn(sa.Namespace)
	} else {
		line = p.compactName(line, sa.Name, compactSecretsReserve)
		line += columnGap + p.styles.StatusRunning.Render(secrets)
	}

	return line
}

func (p *ServiceAccountsPanel) DetailView(width, height int) string {
	if p.cursor >= len(p.filtered) {
		return "No service account selected"
	}

	sa := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(p.styles.DetailTitle.Render("ServiceAccount: " + sa.Name))
	b.WriteString("\n\n")

	b.WriteString(p.styles.DetailLabel.Render("Secrets:"))
	b.WriteString(
		p.styles.DetailValue.Render(fmt.Sprintf("%d", k8s.GetServiceAccountSecretCount(&sa))),
	)
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Image Pull Secrets:"))
	b.WriteString(
		p.styles.DetailValue.Render(
			fmt.Sprintf("%d", k8s.GetServiceAccountImagePullSecretCount(&sa)),
		),
	)
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Automount Token:"))
	b.WriteString(p.styles.DetailValue.Render(k8s.GetServiceAccountAutoMount(&sa)))
	b.WriteString("\n")

	b.WriteString(p.styles.DetailLabel.Render("Age:"))
	b.WriteString(p.styles.DetailValue.Render(utils.FormatAgeFromMeta(sa.CreationTimestamp)))
	b.WriteString("\n")

	if p.allNs {
		b.WriteString(p.styles.DetailLabel.Render("Namespace:"))
		b.WriteString(p.styles.DetailValue.Render(sa.Namespace))
		b.WriteString("\n")
	}

	if len(sa.Secrets) > 0 {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Secrets:"))
		b.WriteString("\n")

		for _, secret := range sa.Secrets {
			b.WriteString(fmt.Sprintf("  %s\n", secret.Name))
		}
	}

	if len(sa.ImagePullSecrets) > 0 {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Image Pull Secrets:"))
		b.WriteString("\n")

		for _, secret := range sa.ImagePullSecrets {
			b.WriteString(fmt.Sprintf("  %s\n", secret.Name))
		}
	}

	b.WriteString("\n")
	b.WriteString(p.styles.Muted.Render("[d]escribe [y]aml [D]elete"))

	return b.String()
}

func (p *ServiceAccountsPanel) Refresh() tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()

		var (
			serviceAccounts []corev1.ServiceAccount
			err             error
		)

		if p.allNs {
			serviceAccounts, err = p.client.ListServiceAccountsAllNamespaces(ctx)
		} else {
			serviceAccounts, err = p.client.ListServiceAccounts(ctx, "")
		}

		if err != nil {
			return ErrorMsg{Error: err}
		}

		return serviceAccountsLoadedMsg{serviceAccounts: serviceAccounts}
	}
}

func (p *ServiceAccountsPanel) Delete() tea.Cmd {
	if p.cursor >= len(p.filtered) {
		return nil
	}

	sa := p.filtered[p.cursor]

	return func() tea.Msg {
		ctx := context.Background()

		err := p.client.DeleteServiceAccount(ctx, sa.Namespace, sa.Name)
		if err != nil {
			return ErrorMsg{Error: err}
		}

		return StatusMsg{Message: fmt.Sprintf("Deleted service account: %s", sa.Name)}
	}
}

func (p *ServiceAccountsPanel) SelectedItem() any {
	item := selectedItem(p.filtered, p.cursor)
	if item == nil {
		return nil
	}

	return item
}

func (p *ServiceAccountsPanel) SelectedName() string {
	return selectedName(p.filtered, p.cursor, func(sa corev1.ServiceAccount) string {
		return sa.Name
	})
}

func (p *ServiceAccountsPanel) GetSelectedYAML() (string, error) {
	return marshalSelectedYAML(p.filtered, p.cursor)
}

func (p *ServiceAccountsPanel) GetSelectedDescribe() (string, error) {
	if p.cursor >= len(p.filtered) {
		return "", ErrNoSelection
	}

	sa := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Name:                %s\n", sa.Name))
	b.WriteString(fmt.Sprintf("Namespace:           %s\n", sa.Namespace))
	b.WriteString(
		fmt.Sprintf(
			"CreationTimestamp:   %s\n",
			utils.FormatTimestampFromMeta(sa.CreationTimestamp),
		),
	)
	b.WriteString(fmt.Sprintf("Automount Token:     %s\n", k8s.GetServiceAccountAutoMount(&sa)))

	if len(sa.Labels) > 0 {
		b.WriteString("\nLabels:\n")

		for k, v := range sa.Labels {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	if len(sa.Annotations) > 0 {
		b.WriteString("\nAnnotations:\n")

		for k, v := range sa.Annotations {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	if len(sa.Secrets) > 0 {
		b.WriteString("\nMountable Secrets:\n")

		for _, secret := range sa.Secrets {
			b.WriteString(fmt.Sprintf("  %s\n", secret.Name))
		}
	}

	if len(sa.ImagePullSecrets) > 0 {
		b.WriteString("\nImage Pull Secrets:\n")

		for _, secret := range sa.ImagePullSecrets {
			b.WriteString(fmt.Sprintf("  %s\n", secret.Name))
		}
	}

	return b.String(), nil
}

func (p *ServiceAccountsPanel) applyFilter() {
	p.filtered = filterByName(
		p.serviceAccounts, p.filter, (*corev1.ServiceAccount).GetName, &p.cursor,
	)
}

func (p *ServiceAccountsPanel) SetFilter(query string) {
	p.BasePanel.SetFilter(query)
	p.applyFilter()
}

func (p *ServiceAccountsPanel) SearchItems(query string) []SearchResult {
	return searchByName(
		p.serviceAccounts,
		query,
		p.title,
		func(sa corev1.ServiceAccount) string { return sa.Name },
		func(sa corev1.ServiceAccount) string { return sa.Namespace },
		func(sa corev1.ServiceAccount) string {
			return fmt.Sprintf("%d secrets", k8s.GetServiceAccountSecretCount(&sa))
		},
	)
}

func (p *ServiceAccountsPanel) NavigateTo(name, namespace string) bool {
	return navigateTo(
		p.filtered,
		&p.cursor,
		func(sa corev1.ServiceAccount) string { return sa.Name },
		func(sa corev1.ServiceAccount) string { return sa.Namespace },
		name,
		namespace,
	)
}

type serviceAccountsLoadedMsg struct {
	serviceAccounts []corev1.ServiceAccount
}
