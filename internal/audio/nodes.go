package audio

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// ownNodeName is JamCapture's own FFmpeg JACK client: never a source.
const ownNodeName = "jamcapture_rec"

// OutputNode is a PipeWire node producing audio that could feed a recording:
// an app's playback stream or a JACK client. Hardware nodes are left out.
type OutputNode struct {
	ID        int
	Name      string // node.name
	Binary    string // application.process.binary
	AppName   string // application.name
	FlatpakID string // pipewire.access.portal.app_id
	JACK      bool   // the node's client is a JACK client
	Running   bool   // the node is processing audio now
	Ports     []string
	PortIDs   []string // port object ids, same order as Ports: names are not unique
}

// ParseOutputNodes extracts the candidate output nodes from pw-dump objects.
func ParseOutputNodes(objects []map[string]interface{}) []OutputNode {
	clients := map[int]map[string]interface{}{}
	type port struct {
		id    int
		obj   int // the port's object id, unique in the graph
		alias string
	}
	ports := map[int][]port{}
	for _, obj := range objects {
		props := objProps(obj)
		switch obj["type"] {
		case "PipeWire:Interface:Client":
			if id, ok := objID(obj); ok {
				clients[id] = props
			}
		case "PipeWire:Interface:Port":
			if str(props, "port.direction") != "out" || !strings.Contains(str(props, "format.dsp"), "audio") {
				continue
			}
			nodeID, ok := num(props, "node.id")
			alias := str(props, "port.alias")
			if !ok || alias == "" {
				continue
			}
			portID, _ := num(props, "port.id")
			objectID, _ := objID(obj)
			ports[nodeID] = append(ports[nodeID], port{portID, objectID, alias})
		}
	}

	var nodes []OutputNode
	for _, obj := range objects {
		if obj["type"] != "PipeWire:Interface:Node" {
			continue
		}
		id, ok := objID(obj)
		props := objProps(obj)
		name := str(props, "node.name")
		// Never our own recorder, a hardware device, or a capture stream
		// (Chrome's microphone stream has monitor outputs too)
		if !ok || name == ownNodeName || props["device.id"] != nil || len(ports[id]) == 0 ||
			strings.HasPrefix(str(props, "media.class"), "Stream/Input") {
			continue
		}
		client := map[string]interface{}{}
		if cid, ok := num(props, "client.id"); ok && clients[cid] != nil {
			client = clients[cid]
		}
		pick := func(key string) string {
			if v := str(props, key); v != "" {
				return v
			}
			return str(client, key)
		}
		ps := ports[id]
		sort.Slice(ps, func(i, j int) bool { return ps[i].id < ps[j].id })
		n := OutputNode{
			ID:        id,
			Name:      name,
			Binary:    pick("application.process.binary"),
			AppName:   pick("application.name"),
			FlatpakID: pick("pipewire.access.portal.app_id"),
			JACK:      str(client, "client.api") == "jack",
		}
		if info, ok := obj["info"].(map[string]interface{}); ok {
			n.Running = info["state"] == "running"
		}
		for _, p := range ps {
			n.Ports = append(n.Ports, p.alias)
			n.PortIDs = append(n.PortIDs, strconv.Itoa(p.obj))
		}
		nodes = append(nodes, n)
	}
	return nodes
}

// ListOutputNodes returns the candidate output nodes of the live PipeWire graph.
func ListOutputNodes() ([]OutputNode, error) {
	objects, ok := parsePwDump()
	if !ok {
		return nil, fmt.Errorf("pw-dump failed: is PipeWire running?")
	}
	return ParseOutputNodes(objects), nil
}

// MatchNodes returns the nodes matching at least one criterion.
func MatchNodes(nodes []OutputNode, criteria []config.Criterion) []OutputNode {
	var out []OutputNode
	for _, n := range nodes {
		for _, c := range criteria {
			if matches(n, c) {
				out = append(out, n)
				break
			}
		}
	}
	return out
}

func matches(n OutputNode, c config.Criterion) bool {
	switch c.Kind {
	case "binary":
		return n.Binary != "" && strings.EqualFold(n.Binary, c.Pattern)
	case "flatpak":
		return n.FlatpakID != "" && n.FlatpakID == c.Pattern
	case "jack":
		return n.JACK && c.MatchesName(n.Name)
	case "node":
		return c.MatchesName(n.Name)
	}
	return false
}

// SuggestMatch builds the criterion that recognises this node next time:
// its JACK name for JACK clients (their binary is often python or java),
// else its binary, else its node name.
func SuggestMatch(n OutputNode) string {
	exact := "^" + regexp.QuoteMeta(n.Name) + "$"
	switch {
	case n.JACK:
		return "jack:" + exact
	case n.Binary != "":
		return "binary:" + n.Binary
	default:
		return "node:" + exact
	}
}

func objProps(obj map[string]interface{}) map[string]interface{} {
	info, _ := obj["info"].(map[string]interface{})
	props, _ := info["props"].(map[string]interface{})
	if props == nil {
		return map[string]interface{}{}
	}
	return props
}

func objID(obj map[string]interface{}) (int, bool) {
	id, ok := obj["id"].(float64)
	return int(id), ok
}

func str(m map[string]interface{}, key string) string {
	s, _ := m[key].(string)
	return s
}

func num(m map[string]interface{}, key string) (int, bool) {
	v, ok := m[key].(float64)
	return int(v), ok
}
