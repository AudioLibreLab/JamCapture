package audio

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// backingLinkInterval is how often the backing track looks for apps that
// started or stopped playing: short enough that a count-in is not lost.
const backingLinkInterval = 500 * time.Millisecond

// linker creates and removes PipeWire links (tests inject a fake).
type linker interface {
	Connect(src, dst string) error
	Disconnect(src, dst string) error
}

// pwLinker links with pw-link.
type pwLinker struct{ pw *PipeWire }

func (l pwLinker) Connect(src, dst string) error    { return l.pw.ensureConnected(src, dst) }
func (l pwLinker) Disconnect(src, dst string) error { return l.pw.DisconnectPorts(src, dst) }

// channelInputs is the number of JACK inputs a channel takes in jamcapture_rec.
func channelInputs(ch config.Channel) int {
	if ch.AudioMode == "stereo" {
		return 2
	}
	return 1
}

// inputPort is the name of jamcapture_rec's input number n (from 1).
func inputPort(n int) string {
	return fmt.Sprintf("jamcapture_rec:input_%d", n)
}

// backingSourceMatcher is an enabled backing app with its parsed criteria.
type backingSourceMatcher struct {
	id       string
	criteria []config.Criterion
}

// linkedNode is a backing node linked into the recording.
type linkedNode struct {
	app   string
	ports []string
}

// backingState is the live state of the backing track while recording.
// Only the backing goroutine touches it.
type backingState struct {
	left, right string // jamcapture_rec inputs of the backing track
	sources     []backingSourceMatcher
	linked      map[int]linkedNode // by node ID
	idle        map[int]bool       // matched nodes seen not running
}

// newBackingState returns nil when the channels have no backing track.
func newBackingState(channels []config.Channel, sources []config.BackingSource) *backingState {
	input := 1
	for _, ch := range channels {
		if ch.Role == "backing" {
			s := &backingState{
				left:   inputPort(input),
				right:  inputPort(input + channelInputs(ch) - 1),
				linked: map[int]linkedNode{},
				idle:   map[int]bool{},
			}
			for _, src := range sources {
				criteria, err := config.ParseCriteria(src.Match)
				if err != nil {
					slog.Warn("Backing source ignored", "source", src.ID, "error", err)
					continue
				}
				s.sources = append(s.sources, backingSourceMatcher{src.ID, criteria})
			}
			return s
		}
		input += channelInputs(ch)
	}
	return nil
}

// linkBacking links the running backing apps into the backing track and
// unlinks the ones that stopped. A stream that goes away is forgotten: the
// recording goes on, and it is linked again when it comes back.
func (r *PipeWireRecorder) linkBacking(nodes []OutputNode) {
	r.backingMu.Lock()
	defer r.backingMu.Unlock()
	if r.backing == nil {
		r.backing = newBackingState(r.sessionChannels(), r.cfg.BackingSources)
		if r.backing == nil {
			return
		}
	}
	b := r.backing
	present := map[int]bool{}
	var apps []string
	appSeen := map[string]bool{}
	for _, src := range b.sources {
		for _, n := range MatchNodes(nodes, src.criteria) {
			if present[n.ID] {
				continue // already matched by an earlier source
			}
			present[n.ID] = true
			if n.Running {
				delete(b.idle, n.ID)
				if _, ok := b.linked[n.ID]; !ok && len(n.Ports) > 0 && r.connectBackingNode(n) {
					b.linked[n.ID] = linkedNode{app: src.id, ports: linkPorts(n)}
				}
				if _, ok := b.linked[n.ID]; ok && !appSeen[src.id] {
					appSeen[src.id] = true
					apps = append(apps, src.id)
				}
				continue
			}
			if l, ok := b.linked[n.ID]; ok {
				r.disconnectBackingNode(n.Name, l.ports)
				delete(b.linked, n.ID)
			}
			b.idle[n.ID] = true
		}
	}
	for id, l := range b.linked {
		if !present[id] {
			slog.Info("Backing source gone, waiting for it to come back", "app", l.app)
			delete(b.linked, id)
		}
	}
	for id := range b.idle {
		if !present[id] {
			delete(b.idle, id)
		}
	}

	r.mutex.Lock()
	if r.session != nil {
		r.session.BackingApps = apps
	}
	r.mutex.Unlock()
}

// linkPorts returns the ports to link n by: their object ids when known,
// since apps like Chrome open several streams under one name and a link by
// name could reach, or cut, another stream than n.
func linkPorts(n OutputNode) []string {
	if len(n.PortIDs) == len(n.Ports) {
		return n.PortIDs
	}
	return n.Ports
}

// backingDestinations pairs a node's ports with the backing inputs:
// a mono node feeds both sides.
func (b *backingState) destinations(ports []string) [][2]string {
	if len(ports) == 1 || b.left == b.right {
		out := [][2]string{{ports[0], b.left}}
		if b.left != b.right {
			out = append(out, [2]string{ports[0], b.right})
		}
		return out
	}
	return [][2]string{{ports[0], b.left}, {ports[1], b.right}}
}

// connectBackingNode links every port of n and reports whether all links
// succeeded. A node with a failed link is not marked linked, so the next
// tick tries again (links that already exist are kept as they are).
func (r *PipeWireRecorder) connectBackingNode(n OutputNode) bool {
	ok := true
	for _, d := range r.backing.destinations(linkPorts(n)) {
		if err := r.links.Connect(d[0], d[1]); err != nil {
			slog.Warn("Backing link failed, retrying next tick", "source", d[0], "dest", d[1], "error", err)
			ok = false
		}
	}
	if ok {
		slog.Info("Backing source linked", "node", n.Name)
	}
	return ok
}

func (r *PipeWireRecorder) disconnectBackingNode(name string, ports []string) {
	for _, d := range r.backing.destinations(ports) {
		if err := r.links.Disconnect(d[0], d[1]); err != nil {
			slog.Debug("Backing unlink failed", "source", d[0], "dest", d[1], "error", err)
		}
	}
	slog.Info("Backing source idle, unlinked", "node", name)
}

// backingWorker links backing apps every backingLinkInterval until stop.
func (r *PipeWireRecorder) backingWorker(stop <-chan struct{}) {
	// A new recording starts from a clean state
	r.backingMu.Lock()
	r.backing = nil
	r.backingMu.Unlock()

	ticker := time.NewTicker(backingLinkInterval)
	defer ticker.Stop()
	for {
		nodes, err := r.listNodes()
		if err != nil {
			slog.Debug("Backing: cannot list nodes", "error", err)
		} else {
			r.linkBacking(nodes)
		}
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
	}
}

// sessionChannels returns the channels of the current session: the profile's
// channels with matched instruments resolved to live ports. The profile's
// channels themselves are never changed.
func (r *PipeWireRecorder) sessionChannels() []config.Channel {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.channels == nil {
		r.channels = append([]config.Channel(nil), r.cfg.Channels...)
	}
	return append([]config.Channel(nil), r.channels...)
}

// resolveInstruments matches the instruments recognised live (Match) against
// the playing nodes, stores their ports in the session channels, and returns
// the names of those not found.
func (r *PipeWireRecorder) resolveInstruments() (channels []config.Channel, missing []string) {
	channels, missing = r.matchInstruments(r.sessionChannels())
	r.mutex.Lock()
	r.channels = channels
	r.mutex.Unlock()
	return append([]config.Channel(nil), channels...), missing
}

// matchInstruments gives the instruments recognised live the ports of the
// playing nodes, and returns the names of those not found.
func (r *PipeWireRecorder) matchInstruments(channels []config.Channel) (matched []config.Channel, missing []string) {
	needed := false
	for _, ch := range channels {
		if len(ch.Match) > 0 {
			needed = true
		}
	}
	if !needed {
		return channels, nil
	}
	nodes, err := r.listNodes()
	if err != nil {
		slog.Debug("Cannot list nodes to resolve instruments", "error", err)
	}
	for i, ch := range channels {
		if len(ch.Match) == 0 {
			continue
		}
		criteria, err := config.ParseCriteria(ch.Match)
		var found []OutputNode
		if err == nil {
			found = MatchNodes(nodes, criteria)
		}
		if len(found) == 0 {
			channels[i].Sources = nil
			missing = append(missing, ch.Name)
			continue
		}
		ports := found[0].Ports
		if len(ports) > channelInputs(ch) {
			ports = ports[:channelInputs(ch)]
		}
		channels[i].Sources = append([]string(nil), ports...)
	}
	return channels, missing
}
