package ipc

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"time"
)

func SendToSession(session string, req Request, timeout time.Duration) (Response, error) {
	socketPath, _, err := SessionPaths(session)
	if err != nil {
		return Response{}, err
	}
	return SendToSocket(socketPath, req, timeout)
}

func SendToSocket(socketPath string, req Request, timeout time.Duration) (Response, error) {
	if req.V == 0 {
		req.V = ProtocolVersion
	}

	conn, err := net.DialTimeout("unix", socketPath, timeout)
	if err != nil {
		return Response{}, err
	}
	defer conn.Close()

	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return Response{}, err
	}

	enc := json.NewEncoder(conn)
	if err := enc.Encode(req); err != nil {
		return Response{}, err
	}

	var resp Response
	dec := json.NewDecoder(conn)
	if err := dec.Decode(&resp); err != nil {
		return Response{}, err
	}
	if !resp.OK {
		if resp.Error == "" {
			resp.Error = "request failed"
		}
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}

func SessionAlive(session string, timeout time.Duration) bool {
	resp, err := SendToSession(session, Request{Command: CommandPing}, timeout)
	return err == nil && resp.OK
}

func SocketAlive(socketPath string, timeout time.Duration) bool {
	resp, err := SendToSocket(socketPath, Request{Command: CommandPing}, timeout)
	return err == nil && resp.OK
}

func RuntimeDirExists() bool {
	_, err := os.Stat(RuntimeDir())
	return err == nil
}
