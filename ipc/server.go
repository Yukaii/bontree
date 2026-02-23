package ipc

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"
)

type Envelope struct {
	Request Request
	Reply   chan Response
}

type Server struct {
	session    string
	rootPath   string
	socketPath string
	metaPath   string

	listener net.Listener
	requests chan Envelope
	closed   chan struct{}
	oneClose sync.Once
}

func NewServer(session, rootPath string) (*Server, error) {
	socketPath, metaPath, err := SessionPaths(session)
	if err != nil {
		return nil, err
	}
	return &Server{
		session:    session,
		rootPath:   rootPath,
		socketPath: socketPath,
		metaPath:   metaPath,
		requests:   make(chan Envelope),
		closed:     make(chan struct{}),
	}, nil
}

func (s *Server) Session() string {
	return s.session
}

func (s *Server) Requests() <-chan Envelope {
	return s.requests
}

func (s *Server) Start() error {
	if err := s.prepareSocketPath(); err != nil {
		return err
	}

	ln, err := net.Listen("unix", s.socketPath)
	if err != nil {
		return err
	}
	s.listener = ln
	if err := os.Chmod(s.socketPath, 0o600); err != nil {
		_ = s.listener.Close()
		return err
	}

	if err := s.writeMeta(); err != nil {
		_ = s.listener.Close()
		_ = os.Remove(s.socketPath)
		return err
	}

	go s.acceptLoop()
	return nil
}

func (s *Server) Close() error {
	var err error
	s.oneClose.Do(func() {
		close(s.closed)
		if s.listener != nil {
			err = s.listener.Close()
		}
		_ = os.Remove(s.socketPath)
		_ = os.Remove(s.metaPath)
	})
	return err
}

func (s *Server) prepareSocketPath() error {
	if _, err := os.Stat(s.socketPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	if SocketAlive(s.socketPath, 300*time.Millisecond) {
		return fmt.Errorf("session %q is already active", s.session)
	}
	if err := os.Remove(s.socketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_ = os.Remove(s.metaPath)
	return nil
}

func (s *Server) writeMeta() error {
	meta := SessionMeta{
		Session:   s.session,
		Socket:    s.socketPath,
		PID:       os.Getpid(),
		RootPath:  s.rootPath,
		StartedAt: time.Now().UTC(),
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.metaPath, data, 0o600)
}

func (s *Server) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			select {
			case <-s.closed:
				return
			default:
			}
			continue
		}
		go s.handleConn(conn)
	}
}

func (s *Server) handleConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	dec := json.NewDecoder(conn)
	var req Request
	if err := dec.Decode(&req); err != nil {
		_ = json.NewEncoder(conn).Encode(Response{V: ProtocolVersion, OK: false, Error: "invalid request"})
		return
	}
	if req.V == 0 {
		req.V = ProtocolVersion
	}

	env := Envelope{Request: req, Reply: make(chan Response, 1)}
	select {
	case s.requests <- env:
	case <-s.closed:
		_ = json.NewEncoder(conn).Encode(Response{V: ProtocolVersion, ID: req.ID, OK: false, Error: "server is shutting down"})
		return
	case <-time.After(5 * time.Second):
		_ = json.NewEncoder(conn).Encode(Response{V: ProtocolVersion, ID: req.ID, OK: false, Error: "server busy"})
		return
	}

	select {
	case resp := <-env.Reply:
		if resp.V == 0 {
			resp.V = ProtocolVersion
		}
		_ = json.NewEncoder(conn).Encode(resp)
	case <-time.After(5 * time.Second):
		_ = json.NewEncoder(conn).Encode(Response{V: ProtocolVersion, ID: req.ID, OK: false, Error: "request timeout"})
	}
}
