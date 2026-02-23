package ipc

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const sessionEnvVar = "BONTREE_SESSION"

var invalidSessionChar = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

type SessionMeta struct {
	Session   string    `json:"session"`
	Socket    string    `json:"socket"`
	PID       int       `json:"pid"`
	RootPath  string    `json:"root_path"`
	StartedAt time.Time `json:"started_at"`
}

func ResolveServerSession(explicit string) string {
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		return explicit
	}
	if env := strings.TrimSpace(os.Getenv(sessionEnvVar)); env != "" {
		return env
	}
	return randomSessionName()
}

func ResolveClientSession(explicit string) string {
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		return explicit
	}
	return strings.TrimSpace(os.Getenv(sessionEnvVar))
}

func RuntimeDir() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); xdg != "" {
		return filepath.Join(xdg, "bontree")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("bontree-%d", os.Getuid()))
}

func EnsureRuntimeDir() (string, error) {
	dir := RuntimeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func SessionPaths(session string) (socketPath, metaPath string, err error) {
	dir, err := EnsureRuntimeDir()
	if err != nil {
		return "", "", err
	}
	name := sanitizeSessionName(session)
	return filepath.Join(dir, name+".sock"), filepath.Join(dir, name+".json"), nil
}

func sanitizeSessionName(session string) string {
	name := strings.TrimSpace(session)
	name = invalidSessionChar.ReplaceAllString(name, "_")
	name = strings.Trim(name, "._-")
	if name == "" {
		return "session"
	}
	return name
}

func randomSessionName() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("session-%d", time.Now().UnixNano())
	}
	return "session-" + hex.EncodeToString(b[:])
}
