package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/almonk/bontree/ipc"
	tea "github.com/charmbracelet/bubbletea"
)

type ipcRequestMsg struct {
	env ipc.Envelope
}

func waitIPCRequest(ch <-chan ipc.Envelope) tea.Cmd {
	return func() tea.Msg {
		env, ok := <-ch
		if !ok {
			return nil
		}
		return ipcRequestMsg{env: env}
	}
}

func (m *Model) handleIPCRequest(msg ipcRequestMsg) tea.Cmd {
	req := msg.env.Request
	resp := ipc.Response{
		V:       ipc.ProtocolVersion,
		ID:      req.ID,
		OK:      true,
		Session: m.session,
		Root:    m.rootPath,
	}

	sendError := func(err error) tea.Cmd {
		resp.OK = false
		resp.Error = err.Error()
		msg.env.Reply <- resp
		return waitIPCRequest(m.ipcReqs)
	}

	switch req.Command {
	case ipc.CommandPing:
		resp.Message = "pong"

	case ipc.CommandStatus:
		if node := m.selectedNode(); node != nil {
			resp.Focused = strings.TrimPrefix(node.Path, "./")
		}

	case ipc.CommandRefresh:
		m.refreshTree()
		if node := m.selectedNode(); node != nil {
			resp.Focused = strings.TrimPrefix(node.Path, "./")
		}

	case ipc.CommandFocus:
		if strings.TrimSpace(req.Path) == "" {
			return sendError(fmt.Errorf("focus path is required"))
		}
		if err := m.focusByPath(req.Path); err != nil {
			return sendError(err)
		}
		if node := m.selectedNode(); node != nil {
			resp.Focused = strings.TrimPrefix(node.Path, "./")
		}

	case ipc.CommandSetRoot:
		if strings.TrimSpace(req.Path) == "" {
			return sendError(fmt.Errorf("root path is required"))
		}
		if err := m.setRootPath(req.Path); err != nil {
			return sendError(err)
		}
		if strings.TrimSpace(req.FocusPath) != "" {
			focusPath := req.FocusPath
			if !filepath.IsAbs(focusPath) {
				focusPath = filepath.Join(m.rootPath, focusPath)
			}
			if err := m.focusByPath(focusPath); err != nil {
				return sendError(err)
			}
		}
		resp.Root = m.rootPath
		if node := m.selectedNode(); node != nil {
			resp.Focused = strings.TrimPrefix(node.Path, "./")
		}

	default:
		return sendError(fmt.Errorf("unknown command: %s", req.Command))
	}

	msg.env.Reply <- resp
	return waitIPCRequest(m.ipcReqs)
}
