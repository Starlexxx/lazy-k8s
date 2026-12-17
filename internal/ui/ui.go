package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Starlexxx/lazy-k8s/internal/config"
	"github.com/Starlexxx/lazy-k8s/internal/k8s"
	"github.com/Starlexxx/lazy-k8s/internal/ui/components"
	"github.com/Starlexxx/lazy-k8s/internal/ui/panels"
	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
	"github.com/Starlexxx/lazy-k8s/internal/utils"
)

var (
	ErrInvalidReplicaCount = errors.New("replica count must be non-negative")
	ErrInvalidPortFormat   = errors.New("invalid port format, use local:remote or port")
	ErrMinReplicasTooLow   = errors.New("min replicas must be at least 1")
	ErrMaxReplicasTooLow   = errors.New("max replicas must be at least 1")
	ErrApplyFailed         = errors.New("kubectl apply failed")
)

type ViewMode int

const (
	ViewNormal ViewMode = iota
	ViewHelp
	ViewYaml
	ViewLogs
	ViewConfirm
	ViewInput
	ViewContextSwitch
	ViewNamespaceSwitch
	ViewContainerSelect
	ViewDiff
	ViewGlobalSearch
	ViewHistory
)

const (
	metricsRefreshInterval = 10 * time.Second
	headerRows             = 1
	statusBarRows          = 1
	searchBarRows          = 2
	sidebarWidthDivisor    = 4
	panelGap               = 1
)

type metricsTickMsg time.Time

type sessionMsg struct {
	ctx context.Context
	msg tea.Msg
}

type Model struct {
	// Core dependencies
	k8sClient *k8s.Client
	config    *config.Config
	styles    *theme.Styles
	keys      *theme.KeyMap

	// Dimensions
	width  int
	height int

	// Panels
	panels         []panels.Panel
	activePanelIdx int

	// Components
	header    *components.Header
	statusBar *components.StatusBar
	help      *components.Help
	confirm   *components.Confirm
	yamlView  *components.YamlViewer
	logView   *components.LogViewer
	diffView  *components.DiffViewer
	search    *components.Search
	input     *components.Input

	pendingInputAction func(value string) tea.Cmd

	// State
	viewMode     ViewMode
	lastError    string
	lastStatus   string
	showAllNs    bool
	zoomed       bool
	searchActive bool
	searchQuery  string

	// Context/namespace switching
	sessionCtx         context.Context
	cancelSession      context.CancelFunc
	contextList        []string
	namespaceList      []string
	selectIdx          int
	switchFilter       string
	switchFiltered     []string
	switchFilterActive bool

	// Port forwarding
	portForwards map[string]*k8s.PortForwarder

	// Exec container selection
	execContainers []string
	execPodName    string
	execNamespace  string

	// Global search
	globalSearch        *components.GlobalSearch
	globalSearchResults []panels.SearchResult

	// Metrics
	metricsClient *k8s.MetricsClient

	// Operations history
	historyStore *components.HistoryStore
	historyView  *components.HistoryViewer
}

func NewModel(client *k8s.Client, cfg *config.Config) *Model {
	styles := theme.NewStyles(&cfg.Theme)
	keys := theme.NewKeyMap()

	m := &Model{
		config:       cfg,
		styles:       styles,
		keys:         keys,
		viewMode:     ViewNormal,
		portForwards: make(map[string]*k8s.PortForwarder),
	}

	m.statusBar = components.NewStatusBar(styles)
	m.help = components.NewHelp(styles, keys)
	m.confirm = components.NewConfirm(styles)
	m.yamlView = components.NewYamlViewer(styles)
	m.logView = components.NewLogViewer(styles)
	m.diffView = components.NewDiffViewer(styles)
	m.search = components.NewSearch(styles)
	m.input = components.NewInput(styles)
	m.globalSearch = components.NewGlobalSearch(styles)
	m.historyStore = components.NewHistoryStore()
	m.historyView = components.NewHistoryViewer(styles, m.historyStore)

	m.useContext(client)

	return m
}

func (m *Model) useContext(client *k8s.Client) {
	if m.config.Namespace != "" {
		client.SetNamespace(m.config.Namespace)
	}

	m.metricsClient, _ = client.NewMetricsClient()
	m.resetSession(client, m.showAllNs)
}

func (m *Model) resetSession(client *k8s.Client, allNamespaces bool) {
	if m.cancelSession != nil {
		m.cancelSession()
		m.logView.Stop()
	}

	m.sessionCtx, m.cancelSession = context.WithCancel(context.Background())
	m.k8sClient = client
	m.showAllNs = allNamespaces

	namespace := client.CurrentNamespace()
	if allNamespaces {
		namespace = metav1.NamespaceAll
	}

	m.header = components.NewHeader(m.styles, client.CurrentContext(), namespace)
	m.globalSearchResults = nil
	m.initPanels()
	m.updatePanelSizes()
}

// Cancellation stops in-flight reads, but a completed result may already be queued.
func (m *Model) sessionCmd(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}

	ctx := m.sessionCtx

	return func() tea.Msg {
		return sessionMsg{ctx: ctx, msg: cmd()}
	}
}

func (m *Model) initPanels() {
	m.panels = make([]panels.Panel, 0)

	for _, panelName := range m.config.Panels.Visible {
		switch panelName {
		case "namespaces":
			m.panels = append(m.panels, panels.NewNamespacesPanel(m.k8sClient, m.styles))
		case "pods":
			m.panels = append(m.panels, panels.NewPodsPanel(m.k8sClient, m.styles))
		case "deployments":
			m.panels = append(m.panels, panels.NewDeploymentsPanel(m.k8sClient, m.styles))
		case "services":
			m.panels = append(m.panels, panels.NewServicesPanel(m.k8sClient, m.styles))
		case "configmaps":
			m.panels = append(m.panels, panels.NewConfigMapsPanel(m.k8sClient, m.styles))
		case "secrets":
			m.panels = append(m.panels, panels.NewSecretsPanel(m.k8sClient, m.styles))
		case "nodes":
			m.panels = append(m.panels, panels.NewNodesPanel(m.k8sClient, m.styles))
		case "events":
			m.panels = append(m.panels, panels.NewEventsPanel(m.k8sClient, m.styles))
		case "jobs":
			m.panels = append(m.panels, panels.NewJobsPanel(m.k8sClient, m.styles))
		case "ingress", "ingresses":
			m.panels = append(m.panels, panels.NewIngressPanel(m.k8sClient, m.styles))
		case "pv", "persistentvolumes":
			m.panels = append(m.panels, panels.NewPVPanel(m.k8sClient, m.styles))
		case "pvc", "persistentvolumeclaims":
			m.panels = append(m.panels, panels.NewPVCPanel(m.k8sClient, m.styles))
		case "statefulsets", "sts":
			m.panels = append(m.panels, panels.NewStatefulSetsPanel(m.k8sClient, m.styles))
		case "daemonsets", "ds":
			m.panels = append(m.panels, panels.NewDaemonSetsPanel(m.k8sClient, m.styles))
		case "cronjobs", "cj":
			m.panels = append(m.panels, panels.NewCronJobsPanel(m.k8sClient, m.styles))
		case "hpa", "horizontalpodautoscalers":
			m.panels = append(m.panels, panels.NewHPAPanel(m.k8sClient, m.styles))
		case "networkpolicies", "netpol":
			m.panels = append(m.panels, panels.NewNetworkPoliciesPanel(m.k8sClient, m.styles))
		case "serviceaccounts", "sa":
			m.panels = append(m.panels, panels.NewServiceAccountsPanel(m.k8sClient, m.styles))
		}
	}

	for i, panel := range m.panels {
		panel.SetFocused(i == m.activePanelIdx)
		panel.SetAllNamespaces(m.showAllNs)
	}
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.loadSession(), m.metricsTickCmd())
}

func (m *Model) loadSession() tea.Cmd {
	return tea.Batch(m.refreshAllPanels(), m.fetchMetrics())
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if scoped, ok := msg.(sessionMsg); ok {
		if scoped.ctx != m.sessionCtx {
			return m, nil
		}

		msg = scoped.msg
	}

	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.updatePanelSizes()

		return m, nil

	case tea.KeyMsg:
		// Handle view-specific keys first
		switch m.viewMode {
		case ViewHelp:
			if key.Matches(msg, m.keys.Back) || key.Matches(msg, m.keys.Help) ||
				msg.String() == "q" {
				m.viewMode = ViewNormal

				return m, nil
			}

			return m, nil

		case ViewYaml:
			if key.Matches(msg, m.keys.Back) {
				m.viewMode = ViewNormal

				return m, nil
			}

			var cmd tea.Cmd

			m.yamlView, cmd = m.yamlView.Update(msg)

			return m, cmd

		case ViewLogs:
			if key.Matches(msg, m.keys.Back) {
				m.viewMode = ViewNormal
				m.logView.Stop()

				return m, nil
			}

			var cmd tea.Cmd

			m.logView, cmd = m.logView.Update(msg)

			return m, cmd

		case ViewDiff:
			if key.Matches(msg, m.keys.Back) {
				m.viewMode = ViewNormal

				return m, nil
			}

			var cmd tea.Cmd

			m.diffView, cmd = m.diffView.Update(msg)

			return m, cmd

		case ViewConfirm:
			var cmd tea.Cmd

			m.confirm, cmd = m.confirm.Update(msg)
			if m.confirm.Done() {
				m.viewMode = ViewNormal
				if m.confirm.Confirmed() {
					return m, m.sessionCmd(m.confirm.Action())
				}
			}

			return m, cmd

		case ViewContextSwitch:
			return m.handleContextSwitch(msg)

		case ViewNamespaceSwitch:
			return m.handleNamespaceSwitch(msg)

		case ViewContainerSelect:
			return m.handleContainerSelect(msg)

		case ViewInput:
			var cmd tea.Cmd

			m.input, cmd = m.input.Update(msg)

			return m, cmd

		case ViewGlobalSearch:
			return m.handleGlobalSearch(msg)

		case ViewHistory:
			if key.Matches(msg, m.keys.Back) {
				m.viewMode = ViewNormal

				return m, nil
			}

			var cmd tea.Cmd

			m.historyView, cmd = m.historyView.Update(msg)

			return m, m.sessionCmd(cmd)

		case ViewNormal:
			// Fall through to normal key handling below
		}

		if m.zoomed && !m.searchActive && key.Matches(msg, m.keys.Back) {
			m.zoomed = false
			m.updatePanelSizes()

			return m, nil
		}

		// Search mode
		if m.searchActive {
			if key.Matches(msg, m.keys.Back) {
				m.searchActive = false
				m.searchQuery = ""
				m.search.Clear()

				return m, nil
			}

			var cmd tea.Cmd

			m.search, cmd = m.search.Update(msg)
			m.searchQuery = m.search.Value()

			if len(m.panels) > m.activePanelIdx {
				m.panels[m.activePanelIdx].SetFilter(m.searchQuery)
			}

			return m, cmd
		}

		switch {
		case key.Matches(msg, m.keys.Quit):
			m.cancelSession()
			m.stopAllPortForwards()

			return m, tea.Quit

		case key.Matches(msg, m.keys.Help):
			m.viewMode = ViewHelp

			return m, nil

		case key.Matches(msg, m.keys.GlobalSearch):
			m.globalSearch.Reset()
			m.globalSearchResults = nil
			m.viewMode = ViewGlobalSearch

			return m, nil

		case key.Matches(msg, m.keys.History):
			m.historyView.Reset()
			m.viewMode = ViewHistory

			return m, nil

		case key.Matches(msg, m.keys.Search):
			m.searchActive = true
			m.search.Focus()

			return m, nil

		case key.Matches(msg, m.keys.Zoom):
			m.zoomed = !m.zoomed
			m.updatePanelSizes()

			return m, nil

		case key.Matches(msg, m.keys.NextPanel):
			m.nextPanel()

			return m, nil

		case key.Matches(msg, m.keys.PrevPanel):
			m.prevPanel()

			return m, nil

		case key.Matches(msg, m.keys.Context):
			return m.startContextSwitch()

		case key.Matches(msg, m.keys.Namespace):
			return m.startNamespaceSwitch()

		case key.Matches(msg, m.keys.Refresh):
			m.statusBar.SetMessage("Refreshed all panels")

			return m, m.refreshAllPanels()

		case key.Matches(msg, m.keys.AllNamespace):
			m.resetSession(m.k8sClient, !m.showAllNs)
			m.statusBar.Clear()

			return m, m.loadSession()

		case key.Matches(msg, m.keys.Yaml):
			return m.showYaml()

		case key.Matches(msg, m.keys.Logs):
			return m.showLogs()

		case key.Matches(msg, m.keys.Delete):
			return m.confirmDelete()

		case key.Matches(msg, m.keys.Describe):
			return m.showDescribe()

		case key.Matches(msg, m.keys.CopyName):
			return m.copyNameToClipboard()

		case key.Matches(msg, m.keys.Copy):
			return m.copyYamlToClipboard()

		case key.Matches(msg, m.keys.Edit):
			return m.editResource()

		default:
			for i, binding := range m.keys.Panels {
				if key.Matches(msg, binding) {
					m.selectPanel(i)

					return m, nil
				}
			}

			if len(m.panels) > m.activePanelIdx {
				panel, cmd := m.panels[m.activePanelIdx].Update(msg)
				m.panels[m.activePanelIdx] = panel

				return m, m.sessionCmd(cmd)
			}
		}

	case components.LogLineMsg:
		var cmd tea.Cmd

		m.logView, cmd = m.logView.Update(msg)

		return m, cmd

	case panels.RefreshMsg:
		for _, panel := range m.panels {
			if panel.Title() == msg.PanelName {
				cmds = append(cmds, m.sessionCmd(panel.Refresh(m.sessionCtx)))
			}
		}

		return m, tea.Batch(cmds...)

	case panels.NamespaceSelectedMsg:
		return m, m.selectNamespace(msg.Namespace)

	case panels.ErrorMsg:
		m.lastError = msg.Error.Error()
		m.statusBar.SetError(m.lastError)

		return m, nil

	case panels.StatusMsg:
		m.lastStatus = msg.Message
		m.statusBar.SetMessage(m.lastStatus)

		return m, nil

	case panels.RefreshAllPanelsMsg:
		return m, m.refreshAllPanels()

	case panels.StatusWithRefreshMsg:
		m.lastStatus = msg.Message
		m.statusBar.SetMessage(m.lastStatus)

		return m, m.refreshAllPanels()

	case metricsTickMsg:
		return m, tea.Batch(m.metricsTickCmd(), m.fetchMetrics())

	case components.InputSubmitMsg:
		m.viewMode = ViewNormal
		if m.pendingInputAction != nil {
			action := m.pendingInputAction
			m.pendingInputAction = nil

			return m, m.sessionCmd(action(msg.Value))
		}

		return m, nil

	case components.InputCancelMsg:
		m.viewMode = ViewNormal
		m.pendingInputAction = nil

		return m, nil

	case panels.ScaleRequestMsg:
		description := fmt.Sprintf(
			"Enter new replica count for %s (current: %d)",
			msg.DeploymentName,
			msg.CurrentReplicas,
		)
		currentReplicas := msg.CurrentReplicas

		m.showInput(
			"Scale Deployment",
			description,
			strconv.Itoa(int(msg.CurrentReplicas)),
			func(value string) tea.Cmd {
				return m.scaleDeployment(
					msg.Namespace, msg.DeploymentName,
					value, currentReplicas,
				)
			},
		)
		m.input.SetValue(strconv.Itoa(int(msg.CurrentReplicas)))

		return m, nil

	case panels.RollbackRequestMsg:
		description := fmt.Sprintf(
			"Are you sure you want to rollback %s to the previous revision?",
			msg.DeploymentName,
		)
		m.confirm.Show(
			fmt.Sprintf("Rollback %s?", msg.DeploymentName),
			description,
			func() tea.Cmd {
				return m.rollbackDeployment(msg.Namespace, msg.DeploymentName)
			},
		)
		m.viewMode = ViewConfirm

		return m, nil

	case panels.DiffRequestMsg:
		return m, m.sessionCmd(m.loadRevisionDiff(msg.Namespace, msg.DeploymentName))

	case diffLoadedMsg:
		m.diffView.SetContent(msg.title, msg.oldYAML, msg.newYAML)
		m.viewMode = ViewDiff

		return m, nil

	case panels.PortForwardRequestMsg:
		if len(msg.Ports) == 0 {
			m.statusBar.SetMessage("No ports exposed on this pod")

			return m, nil
		}

		defaultPort := msg.Ports[0]
		m.showInput(
			"Port Forward",
			fmt.Sprintf("Enter ports as local:remote (e.g., 8080:%d)", defaultPort),
			fmt.Sprintf("%d:%d", defaultPort, defaultPort),
			func(value string) tea.Cmd {
				return m.startPortForward(msg.Namespace, msg.PodName, value)
			},
		)
		m.input.SetValue(fmt.Sprintf("%d:%d", defaultPort, defaultPort))

		return m, nil

	case panels.ExecRequestMsg:
		if len(msg.Containers) == 0 {
			m.statusBar.SetError("No containers in this pod")

			return m, nil
		}

		if len(msg.Containers) == 1 {
			return m, m.execIntoPod(msg.Namespace, msg.PodName, msg.Containers[0])
		}

		m.execContainers = msg.Containers
		m.execPodName = msg.PodName
		m.execNamespace = msg.Namespace
		m.selectIdx = 0
		m.switchFilter = ""
		m.switchFiltered = msg.Containers
		m.viewMode = ViewContainerSelect

		return m, nil

	case panels.ScaleStatefulSetRequestMsg:
		description := fmt.Sprintf(
			"Enter new replica count for %s (current: %d)",
			msg.StatefulSetName,
			msg.CurrentReplicas,
		)
		currentReplicas := msg.CurrentReplicas

		m.showInput(
			"Scale StatefulSet",
			description,
			strconv.Itoa(int(msg.CurrentReplicas)),
			func(value string) tea.Cmd {
				return m.scaleStatefulSet(
					msg.Namespace, msg.StatefulSetName,
					value, currentReplicas,
				)
			},
		)
		m.input.SetValue(strconv.Itoa(int(msg.CurrentReplicas)))

		return m, nil

	case panels.EditHPAMinReplicasRequestMsg:
		description := fmt.Sprintf(
			"Enter new minimum replicas for %s (current: %d)",
			msg.HPAName,
			msg.MinReplicas,
		)
		currentMin := msg.MinReplicas

		m.showInput(
			"Edit HPA Min Replicas",
			description,
			strconv.Itoa(int(msg.MinReplicas)),
			func(value string) tea.Cmd {
				return m.updateHPAMinReplicas(
					msg.Namespace, msg.HPAName, value, currentMin,
				)
			},
		)
		m.input.SetValue(strconv.Itoa(int(msg.MinReplicas)))

		return m, nil

	case panels.EditHPAMaxReplicasRequestMsg:
		description := fmt.Sprintf(
			"Enter new maximum replicas for %s (current: %d)",
			msg.HPAName,
			msg.MaxReplicas,
		)
		currentMax := msg.MaxReplicas

		m.showInput(
			"Edit HPA Max Replicas",
			description,
			strconv.Itoa(int(msg.MaxReplicas)),
			func(value string) tea.Cmd {
				return m.updateHPAMaxReplicas(
					msg.Namespace, msg.HPAName, value, currentMax,
				)
			},
		)
		m.input.SetValue(strconv.Itoa(int(msg.MaxReplicas)))

		return m, nil

	case panels.RestartDeploymentRequestMsg:
		return m, m.sessionCmd(m.restartDeployment(msg.Namespace, msg.DeploymentName))

	case panels.RestartStatefulSetRequestMsg:
		return m, m.sessionCmd(m.restartStatefulSet(msg.Namespace, msg.StatefulSetName))

	case panels.RestartDaemonSetRequestMsg:
		return m, m.sessionCmd(m.restartDaemonSet(msg.Namespace, msg.DaemonSetName))

	case panels.ToggleSuspendCronJobRequestMsg:
		return m, m.sessionCmd(m.toggleSuspendCronJob(
			msg.Namespace, msg.CronJobName, msg.CurrentSuspend,
		))

	case panels.TriggerCronJobRequestMsg:
		return m, m.sessionCmd(m.triggerCronJob(msg.Namespace, msg.CronJobName))

	case components.UndoRequestMsg:
		return m, m.sessionCmd(m.handleUndo(msg.RecordID))
	}

	// Update ALL panels so they can process their respective loaded messages
	// (e.g., podsLoadedMsg, deploymentsLoadedMsg) after namespace/context switch
	for i := range m.panels {
		panel, cmd := m.panels[i].Update(msg)
		m.panels[i] = panel

		if cmd != nil {
			cmds = append(cmds, m.sessionCmd(cmd))
		}
	}

	return m, tea.Batch(cmds...)
}

func (m *Model) View() string {
	if m.width == 0 || m.height == 0 {
		return "Loading..."
	}

	var content string

	switch m.viewMode {
	case ViewHelp:
		content = m.help.View(m.width, m.height)
	case ViewYaml:
		content = m.yamlView.View(m.width, m.height)
	case ViewLogs:
		content = m.logView.View(m.width, m.height)
	case ViewDiff:
		content = m.diffView.View(m.width, m.height)
	case ViewConfirm:
		content = m.overlayView(m.confirm.View())
	case ViewContextSwitch, ViewNamespaceSwitch, ViewContainerSelect:
		content = m.renderSwitchView()
	case ViewGlobalSearch:
		content = m.renderGlobalSearchView()
	case ViewHistory:
		content = m.historyView.View(m.width, m.height)
	case ViewInput:
		content = m.overlayView(m.input.View())
	case ViewNormal:
		content = m.renderNormalView()
	}

	return content
}

func (m *Model) renderNormalView() string {
	header := m.header.View(m.width)
	statusBar := m.statusBar.View(m.width)

	minPanelRows := m.styles.Panel.GetVerticalFrameSize() + 1
	panelHeight := max(m.height-lipgloss.Height(header)-lipgloss.Height(statusBar), minPanelRows)

	var searchView string

	if m.searchActive {
		searchView = m.search.View(m.width)
		panelHeight -= searchBarRows
	}

	// Bubble Tea drops the top of an oversized frame, including the active context.
	panelsView := lipgloss.NewStyle().
		MaxHeight(panelHeight).
		Render(m.renderPanels(m.width, panelHeight))

	var b strings.Builder
	b.WriteString(header)
	b.WriteString("\n")

	if m.searchActive {
		b.WriteString(searchView)
		b.WriteString("\n")
	}

	b.WriteString(panelsView)
	b.WriteString("\n")
	b.WriteString(statusBar)

	return b.String()
}

func (m *Model) renderPanels(width, height int) string {
	if len(m.panels) == 0 {
		return "No panels configured"
	}

	borderLines := m.styles.Panel.GetVerticalFrameSize()

	if m.zoomed {
		panelHeight := max(height-borderLines, 1)
		activePanel := m.panels[m.activePanelIdx]
		activePanel.SetSize(width, panelHeight)
		activePanel.SetFocused(true)

		return activePanel.View()
	}

	leftPanelWidth := width / sidebarWidthDivisor
	rightPanelWidth := width - leftPanelWidth - panelGap

	numPanels := len(m.panels)
	borderOverhead := numPanels * borderLines

	availableHeight := max(height-borderOverhead, numPanels)

	panelHeight := availableHeight / numPanels

	var leftPanels []string

	for i, panel := range m.panels {
		panel.SetSize(leftPanelWidth, panelHeight)
		panel.SetFocused(i == m.activePanelIdx)
		leftPanels = append(leftPanels, panel.View())
	}

	leftView := lipgloss.JoinVertical(lipgloss.Left, leftPanels...)

	detailHeight := max(height-borderLines, 1)

	rightView := m.renderDetailView(rightPanelWidth, detailHeight)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftView, rightView)
}

func (m *Model) renderDetailView(width, height int) string {
	if len(m.panels) == 0 || m.activePanelIdx >= len(m.panels) {
		return ""
	}

	activePanel := m.panels[m.activePanelIdx]
	detail := activePanel.DetailView(width, height)

	style := m.styles.Panel.Width(width).Height(height)

	return style.Render(detail)
}

func (m *Model) renderSwitchView() string {
	const (
		minSwitchWidth      = 50
		modalWidthDivisor   = 2
		cursorCenterDivisor = 2
		minSwitchItems      = 3
		maxSwitchItems      = 20
		titleAndFilterRows  = 4
		scrollHintRows      = 2
		footerRows          = 2
	)

	var title string

	switch m.viewMode {
	case ViewContextSwitch:
		title = "Switch Context"
	case ViewNamespaceSwitch:
		title = "Switch Namespace"
	case ViewContainerSelect:
		title = "Select Container"
	case ViewNormal, ViewHelp, ViewYaml, ViewLogs, ViewDiff, ViewConfirm, ViewInput,
		ViewGlobalSearch, ViewHistory:
		// These view modes don't use renderSwitchView
	}

	items := m.switchFiltered
	selectedIdx := m.selectIdx

	var b strings.Builder
	b.WriteString(m.styles.ModalTitle.Render(title))
	b.WriteString("\n\n")

	// Show filter input - vim-style: press / to activate filter mode
	if m.switchFilterActive {
		filterDisplay := m.switchFilter + "_"
		b.WriteString(m.styles.StatusKey.Render("  / "))
		b.WriteString(m.styles.StatusValue.Render(filterDisplay))
	} else if m.switchFilter != "" {
		b.WriteString(m.styles.Muted.Render("  / " + m.switchFilter))
	} else {
		b.WriteString(m.styles.Muted.Render("  / to filter, j/k to navigate"))
	}

	b.WriteString("\n\n")

	availableRows := m.height - m.styles.Modal.GetVerticalFrameSize() -
		titleAndFilterRows - scrollHintRows - footerRows
	maxVisible := max(min(availableRows, maxSwitchItems), minSwitchItems)

	// Calculate scroll window to keep selected item visible
	startIdx := 0
	endIdx := len(items)

	if len(items) > maxVisible {
		cursorRow := maxVisible / cursorCenterDivisor
		startIdx = max(selectedIdx-cursorRow, 0)

		endIdx = startIdx + maxVisible
		if endIdx > len(items) {
			endIdx = len(items)
			startIdx = max(endIdx-maxVisible, 0)
		}
	}

	if startIdx > 0 {
		b.WriteString(m.styles.Muted.Render(fmt.Sprintf("  ↑ %d more", startIdx)))
		b.WriteString("\n")
	}

	for i := startIdx; i < endIdx; i++ {
		item := items[i]
		if i == selectedIdx {
			b.WriteString(m.styles.ListItemFocused.Render("> " + item))
		} else {
			b.WriteString(m.styles.ListItem.Render("  " + item))
		}

		b.WriteString("\n")
	}

	if endIdx < len(items) {
		b.WriteString(m.styles.Muted.Render(fmt.Sprintf("  ↓ %d more", len(items)-endIdx)))
		b.WriteString("\n")
	}

	if len(items) == 0 && m.switchFilter != "" {
		b.WriteString(m.styles.Muted.Render("  No matches"))
		b.WriteString("\n")
	}

	b.WriteString("\n")
	b.WriteString(m.styles.Muted.Render("↑/↓ navigate • enter select • esc cancel"))

	modalWidth := max(m.width/modalWidthDivisor, minSwitchWidth)

	content := m.styles.Modal.Width(modalWidth).Render(b.String())

	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
}

// overlayView centers the overlay on a blank background; the underlying
// content is intentionally not drawn behind it.
func (m *Model) overlayView(overlay string) string {
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, overlay,
		lipgloss.WithWhitespaceChars(" "),
		lipgloss.WithWhitespaceForeground(m.styles.Background))
}

func (m *Model) updatePanelSizes() {
	if len(m.panels) == 0 {
		return
	}

	barRows := headerRows + m.styles.Header.GetVerticalFrameSize() +
		statusBarRows + m.styles.StatusBar.GetVerticalFrameSize()
	contentRows := m.height - barRows - m.styles.Panel.GetVerticalFrameSize()

	if m.zoomed {
		panelHeight := max(contentRows, 1)
		m.panels[m.activePanelIdx].SetSize(m.width, panelHeight)

		return
	}

	leftPanelWidth := m.width / sidebarWidthDivisor
	panelHeight := contentRows / len(m.panels)

	for _, panel := range m.panels {
		panel.SetSize(leftPanelWidth, panelHeight)
	}
}

func (m *Model) nextPanel() {
	if len(m.panels) == 0 {
		return
	}

	m.panels[m.activePanelIdx].SetFocused(false)
	m.activePanelIdx = (m.activePanelIdx + 1) % len(m.panels)
	m.panels[m.activePanelIdx].SetFocused(true)
	m.exitZoom()
}

func (m *Model) prevPanel() {
	if len(m.panels) == 0 {
		return
	}

	m.panels[m.activePanelIdx].SetFocused(false)
	m.activePanelIdx = (m.activePanelIdx - 1 + len(m.panels)) % len(m.panels)
	m.panels[m.activePanelIdx].SetFocused(true)
	m.exitZoom()
}

func (m *Model) selectPanel(idx int) {
	if idx < 0 || idx >= len(m.panels) {
		return
	}

	m.panels[m.activePanelIdx].SetFocused(false)
	m.activePanelIdx = idx
	m.panels[m.activePanelIdx].SetFocused(true)
	m.exitZoom()
}

func (m *Model) exitZoom() {
	if m.zoomed {
		m.zoomed = false
		m.updatePanelSizes()
	}
}

func (m *Model) startContextSwitch() (*Model, tea.Cmd) {
	m.contextList = m.k8sClient.GetContexts()
	m.switchFilter = ""
	m.switchFilterActive = false
	m.switchFiltered = m.contextList

	m.selectIdx = 0
	for i, ctx := range m.switchFiltered {
		if ctx == m.k8sClient.CurrentContext() {
			m.selectIdx = i

			break
		}
	}

	m.viewMode = ViewContextSwitch

	return m, nil
}

func (m *Model) startNamespaceSwitch() (*Model, tea.Cmd) {
	nsList, err := m.k8sClient.ListNamespaces(m.sessionCtx)
	if err != nil {
		m.statusBar.SetError(fmt.Sprintf("Failed to list namespaces: %v", err))

		return m, nil
	}

	m.namespaceList = make([]string, 0, len(nsList))
	for _, ns := range nsList {
		m.namespaceList = append(m.namespaceList, ns.Name)
	}

	m.switchFilter = ""
	m.switchFilterActive = false
	m.switchFiltered = m.namespaceList

	m.selectIdx = 0
	for i, ns := range m.switchFiltered {
		if ns == m.k8sClient.CurrentNamespace() {
			m.selectIdx = i

			break
		}
	}

	m.viewMode = ViewNamespaceSwitch

	return m, nil
}

// handleListSelect implements the shared key handling for the filterable
// selection lists (context switch, namespace switch, container select).
// onSelect runs when an item is chosen and is responsible for setting the
// resulting view mode.
func (m *Model) handleListSelect(
	msg tea.KeyMsg,
	source []string,
	onSelect func(item string) (*Model, tea.Cmd),
) (*Model, tea.Cmd) {
	if m.switchFilterActive {
		switch msg.String() {
		case "esc":
			m.switchFilterActive = false
			m.switchFilter = ""
			m.applySwitchFilter(source)
		case "enter":
			m.switchFilterActive = false
		case "backspace":
			if len(m.switchFilter) > 0 {
				m.switchFilter = m.switchFilter[:len(m.switchFilter)-1]
				m.applySwitchFilter(source)
			}
		default:
			if r := msg.Runes; len(r) == 1 && isValidFilterChar(r[0]) {
				m.switchFilter += string(r)
				m.applySwitchFilter(source)
			}
		}

		return m, nil
	}

	switch msg.String() {
	case "up", "k":
		if m.selectIdx > 0 {
			m.selectIdx--
		}
	case "down", "j":
		if m.selectIdx < len(m.switchFiltered)-1 {
			m.selectIdx++
		}
	case "/":
		m.switchFilterActive = true
	case "enter":
		if m.selectIdx < len(m.switchFiltered) {
			return onSelect(m.switchFiltered[m.selectIdx])
		}

		m.viewMode = ViewNormal
	case "esc":
		if m.switchFilter != "" {
			m.switchFilter = ""
			m.applySwitchFilter(source)
		} else {
			m.viewMode = ViewNormal
		}
	}

	return m, nil
}

func (m *Model) handleContextSwitch(msg tea.KeyMsg) (*Model, tea.Cmd) {
	return m.handleListSelect(msg, m.contextList, func(ctx string) (*Model, tea.Cmd) {
		m.viewMode = ViewNormal

		client := *m.k8sClient
		if err := client.SwitchContext(ctx); err != nil {
			m.statusBar.SetError(fmt.Sprintf("Failed to switch context: %v", err))

			return m, nil
		}

		m.useContext(&client)
		m.statusBar.SetMessage(fmt.Sprintf("Switched to context: %s", ctx))

		return m, m.loadSession()
	})
}

func (m *Model) handleNamespaceSwitch(msg tea.KeyMsg) (*Model, tea.Cmd) {
	return m.handleListSelect(msg, m.namespaceList, func(ns string) (*Model, tea.Cmd) {
		m.viewMode = ViewNormal

		return m, m.selectNamespace(ns)
	})
}

func (m *Model) selectNamespace(ns string) tea.Cmd {
	client := *m.k8sClient
	client.SetNamespace(ns)
	m.resetSession(&client, false)
	m.statusBar.SetMessage(fmt.Sprintf("Switched to namespace: %s", ns))

	return m.loadSession()
}

// applySwitchFilter filters the source list by the current switchFilter
// and resets the selection cursor.
func (m *Model) applySwitchFilter(source []string) {
	if m.switchFilter == "" {
		m.switchFiltered = source
		m.selectIdx = 0

		return
	}

	query := strings.ToLower(m.switchFilter)
	m.switchFiltered = make([]string, 0)

	for _, item := range source {
		if strings.Contains(strings.ToLower(item), query) {
			m.switchFiltered = append(m.switchFiltered, item)
		}
	}

	m.selectIdx = 0
}

// isValidFilterChar returns true if the character is valid for filtering
// Kubernetes resource names (alphanumeric, hyphen, underscore, dot).
func isValidFilterChar(r rune) bool {
	return (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') ||
		r == '-' || r == '_' || r == '.'
}

func (m *Model) showYaml() (*Model, tea.Cmd) {
	if len(m.panels) == 0 || m.activePanelIdx >= len(m.panels) {
		return m, nil
	}

	activePanel := m.panels[m.activePanelIdx]

	yaml, err := activePanel.GetSelectedYAML()
	if err != nil {
		m.statusBar.SetError(fmt.Sprintf("Failed to get YAML: %v", err))

		return m, nil
	}

	m.yamlView.SetContent(yaml)
	m.viewMode = ViewYaml

	return m, nil
}

func (m *Model) showLogs() (*Model, tea.Cmd) {
	if len(m.panels) == 0 || m.activePanelIdx >= len(m.panels) {
		return m, nil
	}

	activePanel := m.panels[m.activePanelIdx]

	// Single-pod logs keep the original code path; workload panels fan out
	// across every pod matched by the workload's pod selector.
	if podPanel, ok := activePanel.(*panels.PodsPanel); ok {
		pod := podPanel.SelectedPod()
		if pod == nil {
			return m, nil
		}

		m.viewMode = ViewLogs
		cmd := m.logView.Start(m.k8sClient, pod.Namespace, pod.Name, "")

		return m, m.sessionCmd(cmd)
	}

	kind, name, namespace, selector, ok := workloadLogTarget(activePanel.SelectedItem())
	if !ok {
		m.statusBar.SetMessage("Logs not available for this resource")

		return m, nil
	}

	if selector == "" {
		m.statusBar.SetError(fmt.Sprintf("%s %s has no pod selector", kind, name))

		return m, nil
	}

	m.viewMode = ViewLogs
	cmd := m.logView.StartMulti(m.k8sClient, namespace, kind, name, selector)

	return m, m.sessionCmd(cmd)
}

// workloadLogTarget extracts the workload kind/name/namespace/selector for a
// selected panel item. Returns ok=false when item is nil or isn't a workload
// type we know how to fan out logs over.
func workloadLogTarget(item any) (kind, name, namespace, selector string, ok bool) {
	if item == nil {
		return "", "", "", "", false
	}

	switch v := item.(type) {
	case *appsv1.Deployment:
		return "Deployment", v.Name, v.Namespace, k8s.GetDeploymentPodSelector(v), true
	case *appsv1.StatefulSet:
		return "StatefulSet", v.Name, v.Namespace, k8s.GetStatefulSetPodSelector(v), true
	case *appsv1.DaemonSet:
		return "DaemonSet", v.Name, v.Namespace, k8s.GetDaemonSetPodSelector(v), true
	case *batchv1.Job:
		return "Job", v.Name, v.Namespace, k8s.GetJobPodSelector(v), true
	}

	return "", "", "", "", false
}

func (m *Model) confirmDelete() (*Model, tea.Cmd) {
	if len(m.panels) == 0 || m.activePanelIdx >= len(m.panels) {
		return m, nil
	}

	item, ok := m.panels[m.activePanelIdx].SelectedItem().(metav1.Object)
	if !ok {
		return m, nil
	}

	request, err := m.k8sClient.PrepareDelete(item)
	if err != nil {
		m.statusBar.SetError(err.Error())

		return m, nil
	}

	target := request.Name
	if request.Namespace != "" {
		target = request.Namespace + "/" + target
	}

	m.confirm.Show(
		fmt.Sprintf("Delete %s?", request.Kind),
		fmt.Sprintf(
			"Context: %s\nTarget: %s\nUID: %s\n\nThis action cannot be undone.",
			m.k8sClient.CurrentContext(), target, request.UID,
		),
		func() tea.Cmd {
			return m.deleteResource(request)
		},
	)
	m.viewMode = ViewConfirm

	return m, nil
}

func (m *Model) deleteResource(request k8s.PreparedDelete) tea.Cmd {
	return func() tea.Msg {
		err := request.Execute(context.Background())
		if apierrors.IsNotFound(err) || apierrors.IsConflict(err) {
			return panels.ErrorMsg{
				Error: fmt.Errorf("stale selection, refresh and select again: %w", err),
			}
		}

		if err != nil {
			return panels.ErrorMsg{Error: err}
		}

		message := fmt.Sprintf("Deleted %s %s", request.Kind, request.Name)
		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpDeleteResource,
			Resource:  request.Name,
			Namespace: request.Namespace,
			Message:   message,
		})

		return panels.StatusWithRefreshMsg{Message: message}
	}
}

func (m *Model) showDescribe() (*Model, tea.Cmd) {
	if len(m.panels) == 0 || m.activePanelIdx >= len(m.panels) {
		return m, nil
	}

	activePanel := m.panels[m.activePanelIdx]

	describe, err := activePanel.GetSelectedDescribe()
	if err != nil {
		m.statusBar.SetError(fmt.Sprintf("Failed to describe: %v", err))

		return m, nil
	}

	m.yamlView.SetContent(describe)
	m.viewMode = ViewYaml

	return m, nil
}

func (m *Model) showInput(title, description, placeholder string, action func(string) tea.Cmd) {
	m.input.Show(title, description, placeholder)
	m.pendingInputAction = action
	m.viewMode = ViewInput
}

// parseReplicaCount parses a replica string and validates it against
// a minimum value. Returns the parsed count or an error message.
func parseReplicaCount(
	replicaStr string,
	minValue int64,
	minErr error,
) (int32, tea.Msg) {
	replicas, err := strconv.ParseInt(replicaStr, 10, 32)
	if err != nil {
		return 0, panels.ErrorMsg{
			Error: fmt.Errorf("invalid replica count: %w", err),
		}
	}

	if replicas < minValue {
		return 0, panels.ErrorMsg{Error: minErr}
	}

	return int32(replicas), nil
}

// A queued write must still target the client that was active when it was requested.
func (m *Model) clientCmd(run func(context.Context, *k8s.Client) tea.Msg) tea.Cmd {
	client := m.k8sClient

	return func() tea.Msg { return run(context.Background(), client) }
}

func (m *Model) scaleDeployment(
	namespace, name, replicaStr string,
	currentReplicas int32,
) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		replicas, errMsg := parseReplicaCount(
			replicaStr, 0, ErrInvalidReplicaCount,
		)
		if errMsg != nil {
			return errMsg
		}

		err := client.ScaleDeployment(
			ctx, namespace, name, replicas,
		)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf("failed to scale deployment: %w", err),
			}
		}

		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpScaleDeployment,
			Resource:  name,
			Namespace: namespace,
			Message: fmt.Sprintf(
				"Scaled %s from %d to %d replicas",
				name, currentReplicas, replicas,
			),
			Undoable: true,
			UndoData: components.UndoData{
				PreviousReplicas: currentReplicas,
			},
		})

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf(
				"Scaled %s to %d replicas", name, replicas,
			),
		}
	})
}

func (m *Model) rollbackDeployment(namespace, name string) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		if err := client.RollbackDeployment(ctx, namespace, name); err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf("failed to rollback deployment: %w", err),
			}
		}

		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpRollbackDeployment,
			Resource:  name,
			Namespace: namespace,
			Message: fmt.Sprintf(
				"Rolled back %s to previous revision", name,
			),
		})

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf("Rolled back %s to previous revision", name),
		}
	})
}

func (m *Model) loadRevisionDiff(namespace, name string) tea.Cmd {
	const requiredRevisions = 2

	ctx, client := m.sessionCtx, m.k8sClient

	return func() tea.Msg {
		revisions, err := client.ListDeploymentRevisions(ctx, namespace, name)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf("failed to list revisions: %w", err),
			}
		}

		if len(revisions) < requiredRevisions {
			return panels.StatusMsg{
				Message: fmt.Sprintf(
					"%s has fewer than %d revisions — nothing to diff",
					name, requiredRevisions,
				),
			}
		}

		// Compare the two most recent revisions (current vs previous)
		currentYAML, err := client.GetRevisionYAML(
			ctx, namespace, name, revisions[0].Revision,
		)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf("failed to get current revision YAML: %w", err),
			}
		}

		previousYAML, err := client.GetRevisionYAML(
			ctx, namespace, name, revisions[1].Revision,
		)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf("failed to get previous revision YAML: %w", err),
			}
		}

		title := fmt.Sprintf(
			"Diff: %s (rev %d → %d)",
			name,
			revisions[1].Revision,
			revisions[0].Revision,
		)

		return diffLoadedMsg{
			title:   title,
			oldYAML: previousYAML,
			newYAML: currentYAML,
		}
	}
}

func (m *Model) scaleStatefulSet(
	namespace, name, replicaStr string,
	currentReplicas int32,
) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		replicas, errMsg := parseReplicaCount(
			replicaStr, 0, ErrInvalidReplicaCount,
		)
		if errMsg != nil {
			return errMsg
		}

		err := client.ScaleStatefulSet(
			ctx, namespace, name, replicas,
		)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf(
					"failed to scale statefulset: %w", err,
				),
			}
		}

		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpScaleStatefulSet,
			Resource:  name,
			Namespace: namespace,
			Message: fmt.Sprintf(
				"Scaled %s from %d to %d replicas",
				name, currentReplicas, replicas,
			),
			Undoable: true,
			UndoData: components.UndoData{
				PreviousReplicas: currentReplicas,
			},
		})

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf(
				"Scaled %s to %d replicas", name, replicas,
			),
		}
	})
}

func (m *Model) updateHPAMinReplicas(
	namespace, name, replicaStr string,
	currentMin int32,
) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		replicas, errMsg := parseReplicaCount(
			replicaStr, 1, ErrMinReplicasTooLow,
		)
		if errMsg != nil {
			return errMsg
		}

		err := client.UpdateHPAMinReplicas(
			ctx, namespace, name, replicas,
		)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf(
					"failed to update HPA min replicas: %w", err,
				),
			}
		}

		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpEditHPAMin,
			Resource:  name,
			Namespace: namespace,
			Message: fmt.Sprintf(
				"Updated %s min replicas from %d to %d",
				name, currentMin, replicas,
			),
			Undoable: true,
			UndoData: components.UndoData{
				PreviousMinReplicas: currentMin,
			},
		})

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf(
				"Updated %s min replicas to %d", name, replicas,
			),
		}
	})
}

func (m *Model) updateHPAMaxReplicas(
	namespace, name, replicaStr string,
	currentMax int32,
) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		replicas, errMsg := parseReplicaCount(
			replicaStr, 1, ErrMaxReplicasTooLow,
		)
		if errMsg != nil {
			return errMsg
		}

		err := client.UpdateHPAMaxReplicas(
			ctx, namespace, name, replicas,
		)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf(
					"failed to update HPA max replicas: %w", err,
				),
			}
		}

		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpEditHPAMax,
			Resource:  name,
			Namespace: namespace,
			Message: fmt.Sprintf(
				"Updated %s max replicas from %d to %d",
				name, currentMax, replicas,
			),
			Undoable: true,
			UndoData: components.UndoData{
				PreviousMaxReplicas: currentMax,
			},
		})

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf(
				"Updated %s max replicas to %d", name, replicas,
			),
		}
	})
}

func (m *Model) startPortForward(namespace, podName, portSpec string) tea.Cmd {
	return m.clientCmd(func(_ context.Context, client *k8s.Client) tea.Msg {
		var localPort, remotePort int

		_, err := fmt.Sscanf(portSpec, "%d:%d", &localPort, &remotePort)
		if err != nil {
			_, err = fmt.Sscanf(portSpec, "%d", &remotePort)
			if err != nil {
				return panels.ErrorMsg{Error: ErrInvalidPortFormat}
			}

			localPort = remotePort
		}

		stopCh := make(chan struct{})
		readyCh := make(chan struct{})

		opts := k8s.PortForwardOptions{
			Namespace:  namespace,
			PodName:    podName,
			LocalPort:  localPort,
			RemotePort: remotePort,
			StopCh:     stopCh,
			ReadyCh:    readyCh,
		}

		pf, err := client.NewPortForwarder(opts)
		if err != nil {
			return panels.ErrorMsg{Error: fmt.Errorf("failed to create port forwarder: %w", err)}
		}

		go func() {
			_ = pf.Start()
		}()

		<-readyCh

		key := fmt.Sprintf("%s/%s:%d", namespace, podName, remotePort)
		m.portForwards[key] = pf

		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpPortForward,
			Resource:  podName,
			Namespace: namespace,
			Message: fmt.Sprintf(
				"Port forwarding %d -> %s:%d",
				localPort, podName, remotePort,
			),
		})

		return panels.StatusMsg{
			Message: fmt.Sprintf(
				"Port forwarding %d -> %s:%d",
				localPort, podName, remotePort,
			),
		}
	})
}

func (m *Model) stopAllPortForwards() {
	for key, pf := range m.portForwards {
		pf.Stop()
		delete(m.portForwards, key)
	}
}

func (m *Model) refreshAllPanels() tea.Cmd {
	var cmds []tea.Cmd

	for _, panel := range m.panels {
		cmds = append(cmds, m.sessionCmd(panel.Refresh(m.sessionCtx)))
	}

	return tea.Batch(cmds...)
}

func (m *Model) handleContainerSelect(msg tea.KeyMsg) (*Model, tea.Cmd) {
	return m.handleListSelect(msg, m.execContainers, func(container string) (*Model, tea.Cmd) {
		m.viewMode = ViewNormal

		return m, m.execIntoPod(m.execNamespace, m.execPodName, container)
	})
}

func (m *Model) execIntoPod(namespace, podName, container string) tea.Cmd {
	m.historyStore.Add(components.OperationRecord{
		Type:      components.OpExec,
		Resource:  podName,
		Namespace: namespace,
		Message: fmt.Sprintf(
			"Exec into %s (container: %s)", podName, container,
		),
	})

	args := []string{
		"exec", "-it",
		podName,
		"-c", container,
		"--", "/bin/sh", "-c",
		"if command -v bash > /dev/null; then exec bash; else exec sh; fi",
	}

	return m.execProcess(
		m.newKubectlCmd(namespace, args...),
		func(err error) tea.Msg {
			if err != nil {
				return panels.ErrorMsg{
					Error: fmt.Errorf("exec failed: %w", err),
				}
			}

			return panels.StatusMsg{
				Message: fmt.Sprintf(
					"Exited shell in %s/%s", podName, container,
				),
			}
		},
	)
}

func (m *Model) copyNameToClipboard() (*Model, tea.Cmd) {
	if len(m.panels) == 0 || m.activePanelIdx >= len(m.panels) {
		return m, nil
	}

	activePanel := m.panels[m.activePanelIdx]
	name := activePanel.SelectedName()

	if name == "" {
		m.statusBar.SetMessage("No resource selected")

		return m, nil
	}

	if err := clipboard.WriteAll(name); err != nil {
		m.statusBar.SetError(fmt.Sprintf("Failed to copy: %v", err))

		return m, nil
	}

	m.statusBar.SetMessage(fmt.Sprintf("Copied '%s' to clipboard", name))

	return m, nil
}

func (m *Model) copyYamlToClipboard() (*Model, tea.Cmd) {
	if len(m.panels) == 0 || m.activePanelIdx >= len(m.panels) {
		return m, nil
	}

	activePanel := m.panels[m.activePanelIdx]

	yamlContent, err := activePanel.GetSelectedYAML()
	if err != nil {
		m.statusBar.SetError(fmt.Sprintf("Failed to get YAML: %v", err))

		return m, nil
	}

	if err := clipboard.WriteAll(yamlContent); err != nil {
		m.statusBar.SetError(fmt.Sprintf("Failed to copy: %v", err))

		return m, nil
	}

	m.statusBar.SetMessage("Copied YAML to clipboard")

	return m, nil
}

func (m *Model) editResource() (*Model, tea.Cmd) {
	if len(m.panels) == 0 || m.activePanelIdx >= len(m.panels) {
		return m, nil
	}

	activePanel := m.panels[m.activePanelIdx]

	item, ok := activePanel.SelectedItem().(metav1.Object)
	if !ok {
		m.statusBar.SetMessage("No resource selected")

		return m, nil
	}

	name, ns := item.GetName(), item.GetNamespace()

	yamlContent, err := activePanel.GetSelectedYAML()
	if err != nil {
		m.statusBar.SetError(fmt.Sprintf("Failed to get YAML: %v", err))

		return m, nil
	}

	tmpDir := os.TempDir()

	f, err := os.CreateTemp(tmpDir, fmt.Sprintf("lazy-k8s-%s-*.yaml", name))
	if err != nil {
		m.statusBar.SetError(fmt.Sprintf("Failed to create temp file: %v", err))

		return m, nil
	}

	tmpFile := f.Name()

	if _, err := f.WriteString(yamlContent); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpFile)

		m.statusBar.SetError(fmt.Sprintf("Failed to write temp file: %v", err))

		return m, nil
	}

	if err := f.Close(); err != nil {
		_ = os.Remove(tmpFile)

		m.statusBar.SetError(fmt.Sprintf("Failed to close temp file: %v", err))

		return m, nil
	}

	// Get editor from environment, fall back to vim
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = os.Getenv("VISUAL")
	}

	if editor == "" {
		editor = "vim"
	}

	cmd := exec.CommandContext(m.sessionCtx, editor, tmpFile) //nolint:gosec
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	applyCmd := m.newKubectlCmd(ns, "apply", "-f", tmpFile)

	return m, m.execProcess(cmd, func(err error) tea.Msg {
		defer func() { _ = os.Remove(tmpFile) }()

		if err != nil {
			return panels.ErrorMsg{Error: fmt.Errorf("editor failed: %w", err)}
		}

		output, err := applyCmd.CombinedOutput()
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf("%w: %s", ErrApplyFailed, strings.TrimSpace(string(output))),
			}
		}

		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpEditResource,
			Resource:  name,
			Namespace: ns,
			Message: fmt.Sprintf(
				"Edited and applied changes to %s", name,
			),
		})

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf("Applied changes to %s", name),
		}
	})
}

func (m *Model) newKubectlCmd(namespace string, args ...string) *exec.Cmd {
	var flags []string
	if path := m.k8sClient.Kubeconfig(); path != "" {
		flags = append(flags, "--kubeconfig", path)
	}

	if name := m.k8sClient.CurrentContext(); name != "" {
		flags = append(flags, "--context", name)
	}

	if namespace != "" {
		flags = append(flags, "-n", namespace)
	}

	return exec.CommandContext(m.sessionCtx, "kubectl", append(flags, args...)...) //nolint:gosec
}

// Bubble Tea handles the process message itself; only its callback belongs to Update.
func (m *Model) execProcess(cmd *exec.Cmd, onExit tea.ExecCallback) tea.Cmd {
	ctx := m.sessionCtx

	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return sessionMsg{ctx: ctx, msg: onExit(err)}
	})
}

func (m *Model) restartDeployment(namespace, name string) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		err := client.RestartDeployment(ctx, namespace, name)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf(
					"failed to restart deployment: %w", err,
				),
			}
		}

		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpRestartDeployment,
			Resource:  name,
			Namespace: namespace,
			Message:   fmt.Sprintf("Restarted deployment %s", name),
		})

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf("Restarted deployment: %s", name),
		}
	})
}

func (m *Model) restartStatefulSet(namespace, name string) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		err := client.RestartStatefulSet(ctx, namespace, name)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf(
					"failed to restart statefulset: %w", err,
				),
			}
		}

		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpRestartStatefulSet,
			Resource:  name,
			Namespace: namespace,
			Message:   fmt.Sprintf("Restarted statefulset %s", name),
		})

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf("Restarted statefulset: %s", name),
		}
	})
}

func (m *Model) restartDaemonSet(namespace, name string) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		err := client.RestartDaemonSet(ctx, namespace, name)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf(
					"failed to restart daemonset: %w", err,
				),
			}
		}

		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpRestartDaemonSet,
			Resource:  name,
			Namespace: namespace,
			Message:   fmt.Sprintf("Restarted daemonset %s", name),
		})

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf("Restarted daemonset: %s", name),
		}
	})
}

func (m *Model) toggleSuspendCronJob(
	namespace, name string,
	currentSuspend bool,
) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		newSuspend := !currentSuspend

		err := client.SuspendCronJob(
			ctx, namespace, name, newSuspend,
		)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf(
					"failed to toggle suspend cronjob: %w", err,
				),
			}
		}

		opType := components.OpSuspendCronJob
		action := "Suspended"

		if !newSuspend {
			opType = components.OpResumeCronJob
			action = "Resumed"
		}

		m.historyStore.Add(components.OperationRecord{
			Type:      opType,
			Resource:  name,
			Namespace: namespace,
			Message:   fmt.Sprintf("%s cronjob %s", action, name),
			Undoable:  true,
			UndoData: components.UndoData{
				PreviousSuspend: currentSuspend,
			},
		})

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf("%s cronjob: %s", action, name),
		}
	})
}

func (m *Model) triggerCronJob(namespace, name string) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		job, err := client.TriggerCronJob(ctx, namespace, name)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf(
					"failed to trigger cronjob: %w", err,
				),
			}
		}

		m.historyStore.Add(components.OperationRecord{
			Type:      components.OpTriggerCronJob,
			Resource:  name,
			Namespace: namespace,
			Message: fmt.Sprintf(
				"Triggered cronjob %s (job: %s)", name, job.Name,
			),
		})

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf("Triggered job: %s", job.Name),
		}
	})
}

// handleUndo reverses a previously recorded operation when possible.
func (m *Model) handleUndo(recordID int) tea.Cmd {
	rec, ok := m.historyStore.Get(recordID)
	if !ok || !rec.Undoable || rec.Undone {
		return nil
	}

	m.historyStore.MarkUndone(recordID)

	switch rec.Type {
	case components.OpScaleDeployment:
		return m.undoScaleDeployment(
			rec.Namespace, rec.Resource,
			rec.UndoData.PreviousReplicas,
		)
	case components.OpScaleStatefulSet:
		return m.undoScaleStatefulSet(
			rec.Namespace, rec.Resource,
			rec.UndoData.PreviousReplicas,
		)
	case components.OpSuspendCronJob, components.OpResumeCronJob:
		return m.toggleSuspendCronJob(
			rec.Namespace, rec.Resource,
			!rec.UndoData.PreviousSuspend,
		)
	case components.OpEditHPAMin:
		return m.undoHPAMinReplicas(
			rec.Namespace, rec.Resource,
			rec.UndoData.PreviousMinReplicas,
		)
	case components.OpEditHPAMax:
		return m.undoHPAMaxReplicas(
			rec.Namespace, rec.Resource,
			rec.UndoData.PreviousMaxReplicas,
		)
	case components.OpRestartDeployment,
		components.OpRestartStatefulSet,
		components.OpRestartDaemonSet,
		components.OpRollbackDeployment,
		components.OpDeleteResource,
		components.OpPortForward,
		components.OpExec,
		components.OpEditResource,
		components.OpTriggerCronJob:
		// These operations are not reversible
		return nil
	}

	return nil
}

func (m *Model) undoScaleDeployment(
	namespace, name string,
	replicas int32,
) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		err := client.ScaleDeployment(
			ctx, namespace, name, replicas,
		)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf("undo scale failed: %w", err),
			}
		}

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf(
				"Undone: restored %s to %d replicas",
				name, replicas,
			),
		}
	})
}

func (m *Model) undoScaleStatefulSet(
	namespace, name string,
	replicas int32,
) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		err := client.ScaleStatefulSet(
			ctx, namespace, name, replicas,
		)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf("undo scale failed: %w", err),
			}
		}

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf(
				"Undone: restored %s to %d replicas",
				name, replicas,
			),
		}
	})
}

func (m *Model) undoHPAMinReplicas(
	namespace, name string,
	replicas int32,
) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		err := client.UpdateHPAMinReplicas(
			ctx, namespace, name, replicas,
		)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf(
					"undo HPA min replicas failed: %w", err,
				),
			}
		}

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf(
				"Undone: restored %s min replicas to %d",
				name, replicas,
			),
		}
	})
}

func (m *Model) undoHPAMaxReplicas(
	namespace, name string,
	replicas int32,
) tea.Cmd {
	return m.clientCmd(func(ctx context.Context, client *k8s.Client) tea.Msg {
		err := client.UpdateHPAMaxReplicas(
			ctx, namespace, name, replicas,
		)
		if err != nil {
			return panels.ErrorMsg{
				Error: fmt.Errorf(
					"undo HPA max replicas failed: %w", err,
				),
			}
		}

		return panels.StatusWithRefreshMsg{
			Message: fmt.Sprintf(
				"Undone: restored %s max replicas to %d",
				name, replicas,
			),
		}
	})
}

func (m *Model) metricsTickCmd() tea.Cmd {
	return tea.Tick(metricsRefreshInterval, func(t time.Time) tea.Msg {
		return metricsTickMsg(t)
	})
}

func (m *Model) fetchMetrics() tea.Cmd {
	client := m.metricsClient
	if client == nil {
		return nil
	}

	allNamespaces := m.showAllNs
	namespace := m.k8sClient.CurrentNamespace()
	ctx := m.sessionCtx

	return m.sessionCmd(func() tea.Msg {
		var metrics panels.MetricsMsg

		if allNamespaces {
			metrics.Pods, _ = client.GetAllPodMetrics(ctx)
		} else {
			metrics.Pods, _ = client.GetPodMetrics(ctx, namespace)
		}

		metrics.Nodes, _ = client.GetNodeMetrics(ctx)

		return metrics
	})
}

type diffLoadedMsg struct {
	title   string
	oldYAML string
	newYAML string
}

// handleGlobalSearch processes key events while the global search modal is open.
func (m *Model) handleGlobalSearch(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keys.Back) {
		m.viewMode = ViewNormal

		return m, nil
	}

	if key.Matches(msg, m.keys.Enter) {
		m.navigateToSearchResult()

		return m, nil
	}

	var queryChanged bool

	m.globalSearch, _, queryChanged = m.globalSearch.Update(
		msg, len(m.globalSearchResults),
	)

	if queryChanged {
		m.aggregateSearchResults()
	}

	return m, nil
}

// aggregateSearchResults collects matches from all panels for the current query.
func (m *Model) aggregateSearchResults() {
	query := m.globalSearch.Query()
	m.globalSearchResults = nil

	for i, panel := range m.panels {
		results := panel.SearchItems(query)

		for j := range results {
			results[j].PanelIdx = i
		}

		m.globalSearchResults = append(m.globalSearchResults, results...)
	}
}

// navigateToSearchResult switches to the panel and item matching the selected result.
func (m *Model) navigateToSearchResult() {
	idx := m.globalSearch.Cursor()
	if idx < 0 || idx >= len(m.globalSearchResults) {
		return
	}

	result := m.globalSearchResults[idx]

	m.selectPanel(result.PanelIdx)

	// Clear any active per-panel filter so NavigateTo sees all items
	m.panels[result.PanelIdx].SetFilter("")
	m.searchQuery = ""
	m.searchActive = false

	m.panels[result.PanelIdx].NavigateTo(result.Name, result.Namespace)
	m.viewMode = ViewNormal
}

func (m *Model) renderGlobalSearchView() string {
	const (
		modalWidthParts  = 3
		screenWidthParts = 4
		minModalWidth    = 30
		minResultRows    = 3
		searchHeaderRows = 3 // title, input, separator
		scrollbarRows    = 2 // gap, indicator
	)

	preferredWidth := m.width * modalWidthParts / screenWidthParts
	availableWidth := m.width - m.styles.Modal.GetHorizontalBorderSize()
	modalWidth := max(min(preferredWidth, availableWidth), minModalWidth)

	innerWidth := max(modalWidth-m.styles.Modal.GetHorizontalFrameSize(), 1)

	var b strings.Builder

	title := m.styles.ModalTitle.Render("Global Search")

	hint := m.styles.Muted.Render("↑/↓ • enter • esc")

	b.WriteString(lipgloss.JoinHorizontal(
		lipgloss.Center, title, "  ", hint,
	))
	b.WriteString("\n")

	// Search input
	b.WriteString(m.globalSearch.InputView())
	b.WriteString("  ")
	b.WriteString(m.styles.Muted.Render(
		fmt.Sprintf("%d results", len(m.globalSearchResults)),
	))
	b.WriteString("\n")

	b.WriteString(strings.Repeat("─", innerWidth))
	b.WriteString("\n")

	modalHeight := m.height - m.styles.Modal.GetVerticalBorderSize()
	visibleHeight := max(modalHeight-searchHeaderRows-scrollbarRows, minResultRows)

	m.globalSearch.SetVisibleHeight(visibleHeight)
	cursorIdx := m.globalSearch.Cursor()

	// Build flat display list with group headers interleaved
	type displayLine struct {
		isHeader bool
		text     string
		resultID int // index into globalSearchResults, -1 for headers
	}

	var lines []displayLine

	currentKind := ""

	for i, r := range m.globalSearchResults {
		if r.Kind != currentKind {
			// Count how many results of this kind exist
			kindCount := 0

			for _, rr := range m.globalSearchResults {
				if rr.Kind == r.Kind {
					kindCount++
				}
			}

			currentKind = r.Kind
			lines = append(lines, displayLine{
				isHeader: true,
				text: fmt.Sprintf(
					"%s (%d)", r.Kind, kindCount,
				),
				resultID: -1,
			})
		}

		lines = append(lines, displayLine{
			isHeader: false,
			resultID: i,
		})
	}

	// Map cursor from result index to line index
	cursorLineIdx := 0

	for li, line := range lines {
		if !line.isHeader && line.resultID == cursorIdx {
			cursorLineIdx = li

			break
		}
	}

	// Scroll the lines view
	startLine := min(cursorLineIdx, m.globalSearch.Offset())

	if cursorLineIdx >= startLine+visibleHeight {
		startLine = cursorLineIdx - visibleHeight + 1
	}

	if startLine < 0 {
		startLine = 0
	}

	endLine := min(startLine+visibleHeight, len(lines))

	const (
		wideResultsWidth = 60
		namespaceWidth   = 12
		statusWidth      = 10
		minColumnWidth   = 8
		columnGap        = "  "
		selectedPrefix   = "> "
		unselectedPrefix = "  "
		shortEllipsis    = ".."
	)

	nsW, statusW := namespaceWidth, statusWidth

	if innerWidth < wideResultsWidth {
		nsW, statusW = minColumnWidth, minColumnWidth
	}

	fixedWidth := len(selectedPrefix) + len(columnGap) + nsW + len(columnGap) + statusW
	maxNameW := max(innerWidth-fixedWidth, minColumnWidth)

	for li := startLine; li < endLine; li++ {
		line := lines[li]

		if line.isHeader {
			b.WriteString(m.styles.DetailTitle.Render(line.text))
			b.WriteString("\n")

			continue
		}

		r := m.globalSearchResults[line.resultID]
		isSelected := line.resultID == cursorIdx

		prefix := unselectedPrefix

		if isSelected {
			prefix = selectedPrefix
		}

		name := utils.Truncate(r.Name, maxNameW)
		ns := utils.TruncateWithSuffix(r.Namespace, nsW, shortEllipsis)
		status := utils.TruncateWithSuffix(r.Status, statusW, shortEllipsis)

		entry := prefix + fmt.Sprintf(
			"%-*s"+columnGap+"%-*s"+columnGap+"%s",
			maxNameW, name, nsW, ns, status,
		)

		if isSelected {
			b.WriteString(m.styles.ListItemFocused.Render(entry))
		} else {
			b.WriteString(m.styles.ListItem.Render(entry))
		}

		b.WriteString("\n")
	}

	if len(m.globalSearchResults) == 0 && m.globalSearch.Query() != "" {
		b.WriteString(m.styles.Muted.Render("  No matches"))
		b.WriteString("\n")
	}

	// Scrollbar
	if len(lines) > visibleHeight {
		const (
			scrollbarPadding  = 4
			minScrollbarWidth = 3
		)

		barWidth := max(innerWidth-scrollbarPadding, minScrollbarWidth)

		scrollPos := float64(startLine) / float64(
			len(lines)-visibleHeight,
		)

		leftWidth := min(max(int(float64(barWidth)*scrollPos), 0), barWidth)

		rightWidth := max(barWidth-leftWidth-1, 0)

		indicator := strings.Repeat("─", leftWidth) +
			"█" + strings.Repeat("─", rightWidth)

		b.WriteString("\n")
		b.WriteString(m.styles.Muted.Render(indicator))
	}

	content := m.styles.Modal.
		Width(modalWidth).
		Render(b.String())

	return lipgloss.Place(
		m.width, m.height,
		lipgloss.Center, lipgloss.Center,
		content,
	)
}
