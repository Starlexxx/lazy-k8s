package panels

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
	"github.com/Starlexxx/lazy-k8s/internal/utils"
)

type PVCPanel struct {
	BasePanel
	client   *k8s.Client
	styles   *theme.Styles
	pvcs     []corev1.PersistentVolumeClaim
	filtered []corev1.PersistentVolumeClaim
}

func NewPVCPanel(client *k8s.Client, styles *theme.Styles) *PVCPanel {
	return &PVCPanel{
		BasePanel: BasePanel{
			title:       "PersistentVolumeClaims",
			shortcutKey: "V",
		},
		client: client,
		styles: styles,
	}
}

func (p *PVCPanel) Init() tea.Cmd {
	return p.Refresh()
}

func (p *PVCPanel) Update(msg tea.Msg) (Panel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		p.handleNavigation(msg, len(p.filtered))

	case pvcLoadedMsg:
		p.pvcs = msg.pvcs
		p.applyFilter()

		return p, nil

	case RefreshMsg:
		if msg.PanelName == p.Title() {
			return p, p.Refresh()
		}
	}

	return p, nil
}

func (p *PVCPanel) View() string {
	return renderList(&p.BasePanel, p.styles, p.filtered, p.renderPVCLine, nil)
}

func (p *PVCPanel) renderPVCLine(pvc *corev1.PersistentVolumeClaim, line string) string {
	const claimDetailsReserve = 35

	status := string(pvc.Status.Phase)

	if p.wide() {
		nameW := p.namespacedNameWidth(claimDetailsReserve)

		line += cell(pvc.Name, nameW)

		statusStyle := p.styles.GetStatusStyle(status)
		line += columnGap + statusStyle.Render(cell(status, statusWidth))

		if len(pvc.Status.Capacity) > 0 {
			capacity := pvc.Status.Capacity[corev1.ResourceStorage]
			line += columnGap + utils.PadRight(capacity.String(), capacityWidth)
		} else {
			line += columnGap + utils.PadRight("-", capacityWidth)
		}

		age := utils.FormatAgeFromMeta(pvc.CreationTimestamp)
		line += columnGap + utils.PadRight(age, ageWidth)
		line += p.namespaceColumn(pvc.Namespace)
	} else {
		line = p.compactName(line, pvc.Name, compactStatusReserve)
		statusStyle := p.styles.GetStatusStyle(status)
		line += columnGap + statusStyle.Render(utils.Truncate(status, statusWidth))
	}

	return line
}

func (p *PVCPanel) DetailView(width, height int) string {
	if p.cursor >= len(p.filtered) {
		return "No PVC selected"
	}

	pvc := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(p.styles.DetailTitle.Render("PersistentVolumeClaim: " + pvc.Name))
	b.WriteString("\n\n")

	status := string(pvc.Status.Phase)

	b.WriteString(p.styles.DetailLabel.Render("Status:"))
	b.WriteString(p.styles.GetStatusStyle(status).Render(status))
	b.WriteString("\n")

	// Capacity (if bound)
	if len(pvc.Status.Capacity) > 0 {
		capacity := pvc.Status.Capacity[corev1.ResourceStorage]

		b.WriteString(p.styles.DetailLabel.Render("Capacity:"))
		b.WriteString(p.styles.DetailValue.Render(capacity.String()))
		b.WriteString("\n")
	}

	if pvc.Spec.Resources.Requests != nil {
		requested := pvc.Spec.Resources.Requests[corev1.ResourceStorage]

		b.WriteString(p.styles.DetailLabel.Render("Requested:"))
		b.WriteString(p.styles.DetailValue.Render(requested.String()))
		b.WriteString("\n")
	}

	b.WriteString(p.styles.DetailLabel.Render("Access Modes:"))

	modes := make([]string, 0)
	for _, mode := range pvc.Spec.AccessModes {
		modes = append(modes, string(mode))
	}

	b.WriteString(p.styles.DetailValue.Render(strings.Join(modes, ", ")))
	b.WriteString("\n")

	if pvc.Spec.StorageClassName != nil && *pvc.Spec.StorageClassName != "" {
		b.WriteString(p.styles.DetailLabel.Render("Storage Class:"))
		b.WriteString(p.styles.DetailValue.Render(*pvc.Spec.StorageClassName))
		b.WriteString("\n")
	}

	if pvc.Spec.VolumeName != "" {
		b.WriteString(p.styles.DetailLabel.Render("Volume:"))
		b.WriteString(p.styles.DetailValue.Render(pvc.Spec.VolumeName))
		b.WriteString("\n")
	}

	b.WriteString(p.styles.DetailLabel.Render("Age:"))
	b.WriteString(p.styles.DetailValue.Render(utils.FormatAgeFromMeta(pvc.CreationTimestamp)))
	b.WriteString("\n")

	if p.allNs {
		b.WriteString(p.styles.DetailLabel.Render("Namespace:"))
		b.WriteString(p.styles.DetailValue.Render(pvc.Namespace))
		b.WriteString("\n")
	}

	if len(pvc.Status.Conditions) > 0 {
		b.WriteString("\n")
		b.WriteString(p.styles.DetailTitle.Render("Conditions:"))
		b.WriteString("\n")

		for _, cond := range pvc.Status.Conditions {
			b.WriteString(fmt.Sprintf("  %s: %s\n", cond.Type, cond.Status))

			if cond.Message != "" {
				b.WriteString(fmt.Sprintf("    %s\n", cond.Message))
			}
		}
	}

	b.WriteString("\n")
	b.WriteString(p.styles.Muted.Render("[d]escribe [y]aml [D]elete"))

	return b.String()
}

func (p *PVCPanel) Refresh() tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()

		var (
			pvcs *corev1.PersistentVolumeClaimList
			err  error
		)

		if p.allNs {
			pvcs, err = p.client.Clientset().
				CoreV1().
				PersistentVolumeClaims("").
				List(ctx, metav1.ListOptions{})
		} else {
			pvcs, err = p.client.Clientset().
				CoreV1().
				PersistentVolumeClaims(p.client.CurrentNamespace()).
				List(ctx, metav1.ListOptions{})
		}

		if err != nil {
			return ErrorMsg{Error: err}
		}

		return pvcLoadedMsg{pvcs: pvcs.Items}
	}
}

func (p *PVCPanel) Delete() tea.Cmd {
	if p.cursor >= len(p.filtered) {
		return nil
	}

	pvc := p.filtered[p.cursor]

	return func() tea.Msg {
		ctx := context.Background()

		err := p.client.Clientset().
			CoreV1().
			PersistentVolumeClaims(pvc.Namespace).
			Delete(ctx, pvc.Name, metav1.DeleteOptions{})
		if err != nil {
			return ErrorMsg{Error: err}
		}

		return StatusMsg{Message: fmt.Sprintf("Deleted PVC: %s", pvc.Name)}
	}
}

func (p *PVCPanel) SelectedItem() any {
	item := selectedItem(p.filtered, p.cursor)
	if item == nil {
		return nil
	}

	return item
}

func (p *PVCPanel) SelectedName() string {
	return selectedName(
		p.filtered,
		p.cursor,
		func(pvc corev1.PersistentVolumeClaim) string { return pvc.Name },
	)
}

func (p *PVCPanel) GetSelectedYAML() (string, error) {
	return marshalSelectedYAML(p.filtered, p.cursor)
}

func (p *PVCPanel) GetSelectedDescribe() (string, error) {
	if p.cursor >= len(p.filtered) {
		return "", ErrNoSelection
	}

	pvc := p.filtered[p.cursor]

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Name:          %s\n", pvc.Name))
	b.WriteString(fmt.Sprintf("Namespace:     %s\n", pvc.Namespace))
	b.WriteString(fmt.Sprintf("Status:        %s\n", pvc.Status.Phase))

	if len(pvc.Status.Capacity) > 0 {
		capacity := pvc.Status.Capacity[corev1.ResourceStorage]
		b.WriteString(fmt.Sprintf("Capacity:      %s\n", capacity.String()))
	}

	modes := make([]string, 0)
	for _, mode := range pvc.Spec.AccessModes {
		modes = append(modes, string(mode))
	}

	b.WriteString(fmt.Sprintf("Access Modes:  %s\n", strings.Join(modes, ", ")))

	if pvc.Spec.StorageClassName != nil {
		b.WriteString(fmt.Sprintf("Storage Class: %s\n", *pvc.Spec.StorageClassName))
	}

	b.WriteString(fmt.Sprintf("Volume:        %s\n", pvc.Spec.VolumeName))

	if len(pvc.Labels) > 0 {
		b.WriteString("\nLabels:\n")

		for k, v := range pvc.Labels {
			b.WriteString(fmt.Sprintf("  %s=%s\n", k, v))
		}
	}

	return b.String(), nil
}

func (p *PVCPanel) applyFilter() {
	p.filtered = filterByName(p.pvcs, p.filter, (*corev1.PersistentVolumeClaim).GetName, &p.cursor)
}

func (p *PVCPanel) SetFilter(query string) {
	p.BasePanel.SetFilter(query)
	p.applyFilter()
}

func (p *PVCPanel) SearchItems(query string) []SearchResult {
	return searchByName(
		p.pvcs,
		query,
		p.title,
		func(pvc corev1.PersistentVolumeClaim) string { return pvc.Name },
		func(pvc corev1.PersistentVolumeClaim) string { return pvc.Namespace },
		func(pvc corev1.PersistentVolumeClaim) string { return string(pvc.Status.Phase) },
	)
}

func (p *PVCPanel) NavigateTo(name, namespace string) bool {
	return navigateTo(
		p.filtered,
		&p.cursor,
		func(pvc corev1.PersistentVolumeClaim) string { return pvc.Name },
		func(pvc corev1.PersistentVolumeClaim) string { return pvc.Namespace },
		name,
		namespace,
	)
}

type pvcLoadedMsg struct {
	pvcs []corev1.PersistentVolumeClaim
}
