package audio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// PipeWire manages PipeWire/JACK port operations
type PipeWire struct{}

// NewPipeWire creates a new PipeWire instance
func NewPipeWire() *PipeWire {
	return &PipeWire{}
}

// ListPorts returns all available JACK ports via PipeWire
func (pw *PipeWire) ListPorts() ([]string, error) {
	cmd := exec.Command("pw-link", "-io")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to list PipeWire ports: %w", err)
	}

	lines := strings.Split(string(output), "\n")
	var ports []string

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "Input ports:") && !strings.HasPrefix(line, "Output ports:") {
			ports = append(ports, line)
		}
	}

	return ports, nil
}

// ValidatePort checks if a specific port exists and has no duplicates
func (pw *PipeWire) ValidatePort(portName string) error {
	if portName == "" || portName == "disabled" {
		return nil
	}

	if !pw.portExists(portName) {
		return fmt.Errorf("port not found: %s", portName)
	}

	// Check for duplicate sources
	duplicates, err := pw.findPortDuplicates(portName)
	if err != nil {
		return fmt.Errorf("failed to check port duplicates: %w", err)
	}

	if len(duplicates) > 1 {
		return fmt.Errorf("duplicate sources detected for '%s': %v. Please close conflicting applications", portName, duplicates)
	}

	return nil
}

// findPortDuplicates finds all ports with exactly the same name
func (pw *PipeWire) findPortDuplicates(portName string) ([]string, error) {
	allPorts, err := pw.ListPorts()
	if err != nil {
		return nil, fmt.Errorf("failed to list ports: %w", err)
	}

	var duplicates []string
	for _, port := range allPorts {
		if port == portName {
			duplicates = append(duplicates, port)
		}
	}

	return duplicates, nil
}

// portExists checks if a port exists in the current JACK graph
func (pw *PipeWire) portExists(portName string) bool {
	cmd := exec.Command("pw-link", "-io")
	output, err := cmd.Output()
	if err != nil {
		slog.Debug("Failed to check port existence", "port", portName, "error", err)
		return false
	}

	lines := strings.Split(string(output), "\n")
	for _, line := range lines {
		if strings.TrimSpace(line) == portName {
			return true
		}
	}

	return false
}

// ConnectPortsWithRetry connects two JACK ports with intelligent retry logic
func (pw *PipeWire) ConnectPortsWithRetry(sourcePort, destPort string) error {
	// Determine if this is an ephemeral port (browser, etc.)
	isEphemeral := pw.isEphemeralPort(sourcePort)

	var maxRetries int
	var retryDelay time.Duration

	if isEphemeral {
		// Browsers and streaming apps may take longer to appear
		maxRetries = 15
		retryDelay = 1 * time.Second
		slog.Debug("Using ephemeral port retry strategy", "source", sourcePort, "retries", maxRetries)
	} else {
		// Hardware devices should be available quickly
		maxRetries = 5
		retryDelay = 500 * time.Millisecond
		slog.Debug("Using hardware port retry strategy", "source", sourcePort, "retries", maxRetries)
	}

	for attempt := 1; attempt <= maxRetries; attempt++ {
		if pw.portExists(sourcePort) {
			// Port exists, try to connect
			err := pw.connectPorts(sourcePort, destPort)
			if err == nil {
				slog.Debug("Successfully connected ports", "source", sourcePort, "dest", destPort, "attempt", attempt)
				return nil
			}
			slog.Debug("Connection attempt failed", "source", sourcePort, "dest", destPort, "attempt", attempt, "error", err)
		} else {
			slog.Debug("Source port not yet available", "source", sourcePort, "attempt", attempt)
		}

		if attempt < maxRetries {
			time.Sleep(retryDelay)
		}
	}

	return fmt.Errorf("failed to connect %s to %s after %d attempts", sourcePort, destPort, maxRetries)
}

// connectPorts performs the actual port connection
func (pw *PipeWire) connectPorts(sourcePort, destPort string) error {
	cmd := exec.Command("pw-link", sourcePort, destPort)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to connect ports: %w (output: %s)", err, string(output))
	}

	slog.Debug("Connected ports successfully", "source", sourcePort, "dest", destPort)
	return nil
}

// isEphemeralPort determines if a port is ephemeral (may appear/disappear)
func (pw *PipeWire) isEphemeralPort(portName string) bool {
	lowerPort := strings.ToLower(portName)
	for _, app := range knownSoftwareApps {
		if strings.Contains(lowerPort, app) {
			return true
		}
	}
	return false
}

// fallbackQuantum is used when PipeWire's default quantum cannot be read.
const fallbackQuantum = 256

// defaultQuantum returns PipeWire's configured default quantum (clock.quantum
// in the settings metadata), or fallbackQuantum if it cannot be read.
func defaultQuantum() int {
	output, err := exec.Command("pw-metadata", "-n", "settings").Output()
	if err != nil {
		slog.Debug("pw-metadata failed, using fallback quantum", "error", err, "quantum", fallbackQuantum)
		return fallbackQuantum
	}
	// update: id:0 key:'clock.quantum' value:'128' type:''
	for _, line := range strings.Split(string(output), "\n") {
		if !strings.Contains(line, "key:'clock.quantum'") {
			continue
		}
		var q int
		if _, err := fmt.Sscanf(line[strings.Index(line, "value:'"):], "value:'%d'", &q); err == nil && q > 0 {
			return q
		}
	}
	slog.Debug("clock.quantum not found in pw-metadata, using fallback quantum", "quantum", fallbackQuantum)
	return fallbackQuantum
}

// parsePwDump runs pw-dump and returns the parsed JSON objects.
// Returns (nil, false) on error — callers should fail-open.
func parsePwDump() ([]map[string]interface{}, bool) {
	cmd := exec.Command("pw-dump")
	output, err := cmd.Output()
	if err != nil {
		slog.Debug("pw-dump failed", "error", err)
		return nil, false
	}
	objects, err := parseDump(output)
	if err != nil {
		slog.Warn("Cannot read the list of apps and inputs from pw-dump", "error", err)
		return nil, false
	}
	return objects, true
}

// parseDump reads what pw-dump printed: a list of objects, and one more list
// for each change that came while it ran, before or after. There, an object
// without info is gone.
func parseDump(output []byte) ([]map[string]interface{}, error) {
	var objects []map[string]interface{}
	place := map[int]int{} // of each id in objects
	lists := json.NewDecoder(bytes.NewReader(output))
	for {
		var list []map[string]interface{}
		if err := lists.Decode(&list); errors.Is(err, io.EOF) {
			return slices.DeleteFunc(objects, func(o map[string]interface{}) bool { return o == nil }), nil
		} else if err != nil {
			return nil, err
		}
		for _, obj := range list {
			id, known := objID(obj)
			at, seen := place[id]
			switch gone := obj["type"] == nil && obj["info"] == nil; {
			case known && seen && gone:
				objects[at] = nil
				delete(place, id)
			case known && seen:
				objects[at] = obj
			case !gone:
				place[id] = len(objects)
				objects = append(objects, obj)
			}
		}
	}
}

// isPortNodeRunning returns true only when the node hosting the port is actively processing audio.
// Fail-open: returns true if pw-dump is unavailable, preserving old connect-always behaviour.
func (pw *PipeWire) isPortNodeRunning(portAlias string) bool {
	objects, ok := parsePwDump()
	if !ok {
		slog.Debug("pw-dump unavailable, assuming port is live", "port", portAlias)
		return true
	}

	// Pass 1: find port by alias → get node.id
	nodeID := -1
	for _, obj := range objects {
		if obj["type"] != "PipeWire:Interface:Port" {
			continue
		}
		info, _ := obj["info"].(map[string]interface{})
		props, _ := info["props"].(map[string]interface{})
		if props["port.alias"] == portAlias {
			if nid, ok := props["node.id"].(float64); ok {
				nodeID = int(nid)
			}
			break
		}
	}
	if nodeID < 0 {
		return false
	}

	// Pass 2: find node → check state
	for _, obj := range objects {
		if id, ok := obj["id"].(float64); ok && int(id) == nodeID {
			info, _ := obj["info"].(map[string]interface{})
			return info["state"] == "running"
		}
	}
	return false
}

// ensureConnected idempotently connects two JACK ports (treats EEXIST as success).
func (pw *PipeWire) ensureConnected(sourcePort, destPort string) error {
	cmd := exec.Command("pw-link", sourcePort, destPort)
	output, err := cmd.CombinedOutput()
	if err == nil {
		slog.Info("Connection monitor: reconnected port", "source", sourcePort, "dest", destPort)
		return nil
	}
	out := string(output)
	if strings.Contains(out, "File exists") || strings.Contains(out, "already") {
		return nil
	}
	return fmt.Errorf("failed to connect ports: %w (output: %s)", err, out)
}

// DisconnectPorts disconnects two JACK ports
func (pw *PipeWire) DisconnectPorts(sourcePort, destPort string) error {
	cmd := exec.Command("pw-link", "-d", sourcePort, destPort)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to disconnect ports: %w (output: %s)", err, string(output))
	}

	slog.Debug("Disconnected ports successfully", "source", sourcePort, "dest", destPort)
	return nil
}
