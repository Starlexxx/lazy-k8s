package theme

import (
	"github.com/charmbracelet/bubbles/key"
)

type KeyMap struct {
	// Navigation
	Up        key.Binding
	Down      key.Binding
	Left      key.Binding
	Right     key.Binding
	Top       key.Binding
	Bottom    key.Binding
	NextPanel key.Binding
	PrevPanel key.Binding
	Enter     key.Binding
	Back      key.Binding
	Zoom      key.Binding

	Panels []key.Binding

	// Actions
	Quit         key.Binding
	Help         key.Binding
	Refresh      key.Binding
	Search       key.Binding
	ClearSearch  key.Binding
	Delete       key.Binding
	Describe     key.Binding
	Yaml         key.Binding
	Edit         key.Binding
	Logs         key.Binding
	Exec         key.Binding
	PortForward  key.Binding
	Scale        key.Binding
	Restart      key.Binding
	Rollback     key.Binding
	Copy         key.Binding
	CopyName     key.Binding
	Context      key.Binding
	Namespace    key.Binding
	AllNamespace key.Binding
	FollowLogs   key.Binding
	Diff         key.Binding
	GlobalSearch key.Binding
	History      key.Binding
}

func NewKeyMap() *KeyMap {
	const shortcuts = "123456789"

	panels := make([]key.Binding, len(shortcuts))
	for i, shortcut := range shortcuts {
		label := string(shortcut)
		panels[i] = key.NewBinding(key.WithKeys(label), key.WithHelp(label, "panel "+label))
	}

	return &KeyMap{
		Up: key.NewBinding(
			key.WithKeys("k", "up"),
			key.WithHelp("↑/k", "up"),
		),
		Down: key.NewBinding(
			key.WithKeys("j", "down"),
			key.WithHelp("↓/j", "down"),
		),
		Left: key.NewBinding(
			key.WithKeys("h", "left"),
			key.WithHelp("←/h", "left"),
		),
		Right: key.NewBinding(
			key.WithKeys("l", "right"),
			key.WithHelp("→/l", "right"),
		),
		Top: key.NewBinding(
			key.WithKeys("g"),
			key.WithHelp("g", "go to top"),
		),
		Bottom: key.NewBinding(
			key.WithKeys("G"),
			key.WithHelp("G", "go to bottom"),
		),
		NextPanel: key.NewBinding(
			key.WithKeys("tab"),
			key.WithHelp("tab", "next panel"),
		),
		PrevPanel: key.NewBinding(
			key.WithKeys("shift+tab"),
			key.WithHelp("shift+tab", "prev panel"),
		),
		Enter: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "select"),
		),
		Back: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "back/cancel"),
		),
		Zoom: key.NewBinding(
			key.WithKeys("z"),
			key.WithHelp("z", "zoom panel"),
		),

		Panels: panels,

		Quit: key.NewBinding(
			key.WithKeys("q", "ctrl+c"),
			key.WithHelp("q", "quit"),
		),
		Help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "help"),
		),
		Refresh: key.NewBinding(
			key.WithKeys("ctrl+r"),
			key.WithHelp("ctrl+r", "refresh"),
		),
		Search: key.NewBinding(
			key.WithKeys("/"),
			key.WithHelp("/", "search"),
		),
		ClearSearch: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "clear search"),
		),
		Delete: key.NewBinding(
			key.WithKeys("D"),
			key.WithHelp("D", "delete"),
		),
		Describe: key.NewBinding(
			key.WithKeys("d"),
			key.WithHelp("d", "describe"),
		),
		Yaml: key.NewBinding(
			key.WithKeys("y"),
			key.WithHelp("y", "view yaml"),
		),
		Edit: key.NewBinding(
			key.WithKeys("e"),
			key.WithHelp("e", "edit"),
		),
		Logs: key.NewBinding(
			key.WithKeys("l"),
			key.WithHelp("l", "logs"),
		),
		Exec: key.NewBinding(
			key.WithKeys("x"),
			key.WithHelp("x", "exec"),
		),
		PortForward: key.NewBinding(
			key.WithKeys("p"),
			key.WithHelp("p", "port-forward"),
		),
		Scale: key.NewBinding(
			key.WithKeys("s"),
			key.WithHelp("s", "scale"),
		),
		Restart: key.NewBinding(
			key.WithKeys("r"),
			key.WithHelp("r", "restart"),
		),
		Rollback: key.NewBinding(
			key.WithKeys("R"),
			key.WithHelp("R", "rollback"),
		),
		Copy: key.NewBinding(
			key.WithKeys("ctrl+y"),
			key.WithHelp("ctrl+y", "copy yaml"),
		),
		CopyName: key.NewBinding(
			key.WithKeys("c"),
			key.WithHelp("c", "copy name"),
		),
		Context: key.NewBinding(
			key.WithKeys("K"),
			key.WithHelp("K", "switch context"),
		),
		Namespace: key.NewBinding(
			key.WithKeys("n"),
			key.WithHelp("n", "switch namespace"),
		),
		AllNamespace: key.NewBinding(
			key.WithKeys("A"),
			key.WithHelp("A", "all namespaces"),
		),
		FollowLogs: key.NewBinding(
			key.WithKeys("f"),
			key.WithHelp("f", "follow logs"),
		),
		Diff: key.NewBinding(
			key.WithKeys("V"),
			key.WithHelp("V", "version diff"),
		),
		GlobalSearch: key.NewBinding(
			key.WithKeys("ctrl+f"),
			key.WithHelp("ctrl+f", "global search"),
		),
		History: key.NewBinding(
			key.WithKeys("H"),
			key.WithHelp("H", "history"),
		),
	}
}

func (k KeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Help, k.Quit, k.NextPanel, k.Search}
}

func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Left, k.Right},
		{k.NextPanel, k.PrevPanel, k.Top, k.Bottom},
		{k.Enter, k.Back, k.Zoom, k.Search, k.GlobalSearch, k.History, k.Refresh},
		{k.Describe, k.Yaml, k.Logs, k.Exec},
		{k.Delete, k.Scale, k.Restart, k.PortForward, k.Diff},
		{k.Context, k.Namespace, k.CopyName, k.Copy},
		{k.Help, k.Quit},
	}
}
