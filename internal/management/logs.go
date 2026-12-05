package management

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type LogEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level,omitempty"`
	Source    string    `json:"source"`
	Message   string    `json:"message"`
}

// CollectLogs reads bounded local files. On systemd hosts the agent should
// write its structured output to the configured service journal; this file
// provider is the safe local-development fallback and never executes a
// browser-supplied command.
func CollectLogs(source string, limit int, query string) ([]LogEntry, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	var paths []string
	switch source {
	case "agent":
		paths = []string{os.Getenv("SPUDSHELL_AGENT_LOG"), "/var/log/spudshell/agent.log"}
	case "system":
		paths = []string{"/var/log/syslog", "/var/log/messages"}
	default:
		paths = []string{os.Getenv("SPUDSHELL_AGENT_LOG"), "/var/log/syslog", "/var/log/messages"}
	}
	var entries []LogEntry
	if source == "agent" || source == "system" || source == "" {
		unit := "spudshell-agent"
		if source == "system" {
			unit = ""
		}
		args := []string{"--no-pager", "-n", strconv.Itoa(limit), "-o", "short-iso"}
		if unit != "" {
			args = append(args, "-u", unit)
		}
		if output, err := exec.Command("journalctl", args...).Output(); err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
				if line == "" || (query != "" && !strings.Contains(strings.ToLower(line), strings.ToLower(query))) {
					continue
				}
				entries = append(entries, parseLogLine(source, line))
			}
			if len(entries) > 0 {
				return entries, nil
			}
		}
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			message := scanner.Text()
			if query != "" && !strings.Contains(strings.ToLower(message), strings.ToLower(query)) {
				continue
			}
			entries = append(entries, parseLogLine(source, message))
			if len(entries) >= limit {
				break
			}
		}
		_ = f.Close()
		if len(entries) >= limit {
			break
		}
	}
	if entries == nil {
		entries = []LogEntry{}
	}
	return entries, nil
}
func parseLogLine(source, message string) LogEntry {
	level := ""
	upper := strings.ToUpper(message)
	for _, candidate := range []string{"TRACE", "DEBUG", "INFO", "WARN", "ERROR", "FATAL"} {
		if strings.Contains(upper, candidate) {
			level = strings.ToLower(candidate)
			break
		}
	}
	return LogEntry{Timestamp: time.Now().UTC(), Level: level, Source: source, Message: message}
}
func LogPath(dir string) string { return filepath.Join(dir, "agent.log") }
