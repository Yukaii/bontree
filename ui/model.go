package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almonk/bontree/config"
	"github.com/almonk/bontree/ipc"
	"github.com/almonk/bontree/tree"
	tea "github.com/charmbracelet/bubbletea"
)

// Model is the Bubble Tea model
type Model struct {
	root       *tree.Node
	flatNodes  []*tree.Node
	cursor     int
	width      int
	height     int
	rootPath   string
	flashMsg   string
	showHelp   bool
	scrollOff  int
	gitBranch  string
	gitFiles   map[string]gitFileStatus // relative path -> status
	showHidden bool
	cfg        *config.Config
	session    string
	ipcServer  *ipc.Server
	ipcReqs    <-chan ipc.Envelope

	// Mouse
	lastClickTime time.Time
	lastClickRow  int

	// Search
	searching          bool
	filtered           bool
	flatSearch         bool // true = flat file search (ctrl+f), false = hierarchy search (/)
	searchQuery        string
	searchNodes        []*tree.Node
	searchMatchIndices map[*tree.Node][]int // match indices within the node name
	searchPathIndices  map[*tree.Node][]int // match indices within the parent path (flat search)

	// Saved state before search
	savedExpanded  map[*tree.Node]bool
	savedCursor    int
	savedScrollOff int
}

// New creates a new Model with the given config. If cfg is nil, defaults are used.
func New(rootPath string, cfg *config.Config) (Model, error) {
	return NewWithFocusAndSession(rootPath, "", "", cfg)
}

// NewWithFocus creates a new Model and optionally reveals/focuses focusPath.
func NewWithFocus(rootPath, focusPath string, cfg *config.Config) (Model, error) {
	return NewWithFocusAndSession(rootPath, focusPath, "", cfg)
}

// NewWithFocusAndSession creates a new Model, configures optional startup focus,
// and starts a local IPC server when session is non-empty.
func NewWithFocusAndSession(rootPath, focusPath, session string, cfg *config.Config) (Model, error) {
	if cfg == nil {
		cfg = config.DefaultConfig()
	}

	tree.ShowHidden = cfg.ShowHidden
	tree.RefreshGitIgnored(rootPath)
	root, err := tree.BuildTree(rootPath)
	if err != nil {
		return Model{}, err
	}

	m := Model{
		root:       root,
		flatNodes:  flattenTree(root),
		rootPath:   rootPath,
		showHidden: cfg.ShowHidden,
		cfg:        cfg,
		session:    strings.TrimSpace(session),
	}

	if err := m.focusByPath(focusPath); err != nil {
		return Model{}, err
	}

	if m.session != "" {
		srv, err := ipc.NewServer(m.session, m.rootPath)
		if err != nil {
			return Model{}, err
		}
		if err := srv.Start(); err != nil {
			return Model{}, err
		}
		m.ipcServer = srv
		m.ipcReqs = srv.Requests()
	}

	return m, nil
}

// focusByPath expands ancestor directories and moves the cursor to the target path.
// targetPath may be absolute or relative to rootPath.
func (m *Model) focusByPath(targetPath string) error {
	if strings.TrimSpace(targetPath) == "" {
		return nil
	}
	if !filepath.IsAbs(targetPath) {
		targetPath = filepath.Join(m.rootPath, targetPath)
	}

	rootAbs, err := filepath.Abs(m.rootPath)
	if err != nil {
		return err
	}
	targetAbs, err := filepath.Abs(targetPath)
	if err != nil {
		return err
	}

	relPath, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil {
		return err
	}
	relPath = filepath.ToSlash(relPath)
	if relPath == "." {
		m.cursor = 0
		m.ensureVisible()
		return nil
	}
	if relPath == ".." || strings.HasPrefix(relPath, "../") {
		return fmt.Errorf("focus path %q is outside root %q", targetPath, m.rootPath)
	}

	parts := strings.Split(relPath, "/")
	current := m.root
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}

		if !current.Loaded {
			if err := current.Expand(); err != nil {
				return err
			}
		}

		var next *tree.Node
		for _, child := range current.Children {
			if child.Name == part {
				next = child
				break
			}
		}
		if next == nil {
			return fmt.Errorf("focus path %q not found", targetPath)
		}

		if i < len(parts)-1 {
			if !next.IsDir {
				return fmt.Errorf("focus path %q is invalid", targetPath)
			}
			if err := next.Expand(); err != nil {
				return err
			}
		}
		current = next
	}

	m.refreshFlatNodes()
	for i, n := range m.flatNodes {
		if n == current {
			m.cursor = i
			break
		}
	}
	m.ensureVisible()
	return nil
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{fetchGitInfo(m.rootPath), gitRefreshTick()}
	if m.ipcReqs != nil {
		cmds = append(cmds, waitIPCRequest(m.ipcReqs))
	}
	return tea.Batch(cmds...)
}

// Close releases background resources (IPC server socket, metadata).
func (m *Model) Close() error {
	if m.ipcServer == nil {
		return nil
	}
	return m.ipcServer.Close()
}

func (m *Model) setRootPath(newRoot string) error {
	if strings.TrimSpace(newRoot) == "" {
		return fmt.Errorf("root path is required")
	}
	if !filepath.IsAbs(newRoot) {
		newRoot = filepath.Join(m.rootPath, newRoot)
	}
	absRoot, err := filepath.Abs(newRoot)
	if err != nil {
		return err
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", absRoot)
	}

	m.rootPath = absRoot
	tree.RefreshGitIgnored(m.rootPath)
	root, err := tree.BuildTree(m.rootPath)
	if err != nil {
		return err
	}

	m.root = root
	m.filtered = false
	m.searching = false
	m.flatSearch = false
	m.searchQuery = ""
	m.searchNodes = nil
	m.searchMatchIndices = nil
	m.searchPathIndices = nil
	m.savedExpanded = nil
	m.cursor = 0
	m.scrollOff = 0
	m.refreshFlatNodes()
	m.ensureVisible()
	return nil
}

func (m *Model) selectedNode() *tree.Node {
	if m.cursor < 0 || m.cursor >= len(m.flatNodes) {
		return nil
	}
	return m.flatNodes[m.cursor]
}

// --- Helpers ---

// refreshFlatNodes rebuilds the flat node list and clamps the cursor.
func (m *Model) refreshFlatNodes() {
	m.flatNodes = flattenTree(m.root)
	m.clampCursor()
}

// clampCursor ensures cursor is within bounds.
func (m *Model) clampCursor() {
	if m.cursor >= len(m.flatNodes) {
		m.cursor = len(m.flatNodes) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

// moveCursor moves the cursor by delta and ensures it stays visible.
func (m *Model) moveCursor(delta int) {
	m.cursor += delta
	m.clampCursor()
	m.ensureVisible()
}

// setExpandAll recursively sets the expanded state on all directory nodes.
func (m *Model) setExpandAll(node *tree.Node, expanded bool) {
	if node.IsDir {
		if expanded {
			node.Expand()
		} else {
			node.Collapse()
		}
		for _, child := range node.Children {
			m.setExpandAll(child, expanded)
		}
	}
}

// refreshTree rebuilds the file tree from disk, preserving expanded state and cursor.
func (m *Model) refreshTree() {
	// Capture expanded paths and cursor path
	expandedPaths := make(map[string]bool)
	for _, n := range tree.FlattenAll(m.root) {
		if n.IsDir && n.Expanded {
			expandedPaths[n.Path] = true
		}
	}
	var cursorPath string
	if m.cursor >= 0 && m.cursor < len(m.flatNodes) {
		cursorPath = m.flatNodes[m.cursor].Path
	}

	// Rebuild
	root, err := tree.BuildTree(m.rootPath)
	if err != nil {
		return
	}
	m.root = root

	// Restore expanded state
	for _, n := range tree.FlattenAll(m.root) {
		if n.IsDir {
			if expandedPaths[n.Path] {
				n.Expand()
			} else {
				n.Collapse()
			}
		}
	}
	m.root.Expanded = true

	if m.filtered && m.searchNodes != nil {
		m.applySearchFilter()
	} else {
		m.refreshFlatNodes()
	}

	// Restore cursor position
	if cursorPath != "" {
		for i, n := range m.flatNodes {
			if n.Path == cursorPath {
				m.cursor = i
				break
			}
		}
	}
	m.clampCursor()
	m.ensureVisible()
}

// --- Viewport ---

func (m *Model) viewportHeight() int {
	h := m.height - 1 // status bar
	if m.searching {
		h-- // search input
	}
	if h < 1 {
		h = 1
	}
	return h
}

func (m *Model) ensureVisible() {
	if m.height <= 0 {
		return
	}
	viewH := m.viewportHeight()
	if m.cursor < m.scrollOff {
		m.scrollOff = m.cursor
	}
	if m.cursor >= m.scrollOff+viewH {
		m.scrollOff = m.cursor - viewH + 1
	}
}

// --- Utility ---

func flattenTree(root *tree.Node) []*tree.Node {
	return tree.Flatten(root)
}
