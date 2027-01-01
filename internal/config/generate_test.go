package config

import (
	"sort"
	"strings"
	"testing"
)

// --- stereoRightPort ---

func TestStereoRightPortExplicit(t *testing.T) {
	got := stereoRightPort("capture_AUX16", "capture_AUX17")
	if got != "capture_AUX17" {
		t.Errorf("expected capture_AUX17, got %s", got)
	}
}

func TestStereoRightPortAutoIncrement(t *testing.T) {
	got := stereoRightPort("capture_AUX16", "")
	if got != "capture_AUX17" {
		t.Errorf("expected capture_AUX17, got %s", got)
	}
}

func TestStereoRightPortSuffix(t *testing.T) {
	got := stereoRightPort("capture_FL", "")
	// "FL" ends with no digit — ReplaceAllStringFunc finds no match → unchanged
	// This case doesn't arise in practice; just document the behaviour.
	if got != "capture_FL" {
		t.Errorf("no trailing digit: expected capture_FL unchanged, got %s", got)
	}
}

// --- IdentifyDevices ---

func xr18Port(suffix string) string {
	return "alsa_input.usb-BEHRINGER_XR18_production_03-00.pro-input-0:" + suffix
}

func scarlettPort(suffix string) string {
	return "alsa_input.usb-Focusrite_Scarlett_2i2_USB_Y814JK8264026F-00.analog-stereo:" + suffix
}

func TestIdentifyDevicesXR18(t *testing.T) {
	hwInputs := [][]string{
		{xr18Port("capture_AUX0")},
		{xr18Port("capture_AUX1")},
		{xr18Port("capture_AUX2")},
		{xr18Port("capture_AUX16")},
		{xr18Port("capture_AUX17")},
	}

	devices, unmatched := IdentifyDevices(hwInputs)

	if len(unmatched) != 0 {
		t.Errorf("expected 0 unmatched, got %d", len(unmatched))
	}
	if len(devices) != 1 {
		t.Fatalf("expected 1 device, got %d", len(devices))
	}
	dev := devices[0]
	if dev.Template.Fingerprint != "BEHRINGER_XR18" {
		t.Errorf("expected BEHRINGER_XR18, got %s", dev.Template.Fingerprint)
	}
	if !dev.ActualPorts["capture_AUX0"] {
		t.Error("capture_AUX0 should be in ActualPorts")
	}
	if !dev.ActualPorts["capture_AUX16"] {
		t.Error("capture_AUX16 should be in ActualPorts")
	}
}

func TestIdentifyDevicesScarlett2i2(t *testing.T) {
	hwInputs := [][]string{
		{scarlettPort("capture_FL")},
		{scarlettPort("capture_FR")},
	}

	devices, unmatched := IdentifyDevices(hwInputs)

	if len(unmatched) != 0 {
		t.Errorf("expected 0 unmatched, got %d", len(unmatched))
	}
	if len(devices) != 1 {
		t.Fatalf("expected 1 device, got %d", len(devices))
	}
	if devices[0].Template.ProfilePrefix != "2i2" {
		t.Errorf("expected prefix 2i2, got %s", devices[0].Template.ProfilePrefix)
	}
	if !devices[0].ActualPorts["capture_FL"] {
		t.Error("capture_FL should be present")
	}
}

func TestIdentifyDevicesMixed(t *testing.T) {
	hwInputs := [][]string{
		{xr18Port("capture_AUX0")},
		{xr18Port("capture_AUX1")},
		{scarlettPort("capture_FL")},
		{scarlettPort("capture_FR")},
	}

	devices, unmatched := IdentifyDevices(hwInputs)

	if len(unmatched) != 0 {
		t.Errorf("expected 0 unmatched, got %d", len(unmatched))
	}
	if len(devices) != 2 {
		t.Fatalf("expected 2 devices, got %d", len(devices))
	}
}

func TestIdentifyDevicesGeneric(t *testing.T) {
	hwInputs := [][]string{
		{"alsa_input.pci-0000_00_1f.3:capture_1"},
		{"alsa_input.pci-0000_00_1f.3:capture_2"},
	}

	devices, unmatched := IdentifyDevices(hwInputs)

	if len(devices) != 0 {
		t.Errorf("expected 0 known devices, got %d", len(devices))
	}
	if len(unmatched) != 2 {
		t.Errorf("expected 2 unmatched, got %d", len(unmatched))
	}
}

// --- GenerateConfig ---

func scarlett(ports ...string) DetectedDevice {
	actual := map[string]bool{}
	for _, p := range ports {
		actual[p] = true
	}
	return DetectedDevice{
		Template:    &KnownDevices[1], // Scarlett 2i2
		PortPrefix:  "alsa_input.usb-Focusrite_Scarlett_2i2_USB_SERIAL-00.analog-stereo",
		ActualPorts: actual,
	}
}

func profileNames(root *RootConfig) string {
	var names []string
	for name := range root.Configs {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

func TestGenerateOneProfilePerKnownInterface(t *testing.T) {
	generic := []NamedPort{
		{Ports: []string{"alsa_input.pci-0000:capture_1"}},
		{Ports: []string{"alsa_input.pci-0000:capture_2"}},
	}
	root := GenerateConfig([]DetectedDevice{scarlett("capture_FL", "capture_FR")}, generic)
	if root == nil {
		t.Fatal("GenerateConfig returned nil")
	}
	if got := profileNames(root); got != "2i2" {
		t.Fatalf("profiles = %s, want 2i2 only", got)
	}
	if root.ActiveConfig != "2i2" || root.Version != ConfigVersion {
		t.Fatalf("active_config = %q, version = %d", root.ActiveConfig, root.Version)
	}
	for _, d := range root.Definitions.Channels {
		if d.Type == "software" {
			t.Errorf("unexpected software definition %s: the backing track is automatic", d.ID)
		}
	}
	var guitar *ChannelDefinition
	for i, d := range root.Definitions.Channels {
		if d.ID == "2i2_guitar" {
			guitar = &root.Definitions.Channels[i]
		}
	}
	if guitar == nil || guitar.Name != "guitar" {
		t.Fatalf("2i2_guitar definition = %+v", guitar)
	}
}

func TestGenerateTwoKnownInterfaces(t *testing.T) {
	xr18 := DetectedDevice{
		Template:    &KnownDevices[0], // XR18
		PortPrefix:  "alsa_input.usb-BEHRINGER_XR18_SERIAL-00.pro-input-0",
		ActualPorts: map[string]bool{"capture_AUX0": true},
	}
	root := GenerateConfig([]DetectedDevice{xr18, scarlett("capture_FL", "capture_FR")}, nil)
	want := "2i2,all_devices," + KnownDevices[0].ProfilePrefix
	parts := strings.Split(want, ",")
	sort.Strings(parts)
	if got := profileNames(root); got != strings.Join(parts, ",") {
		t.Fatalf("profiles = %s, want %s", got, strings.Join(parts, ","))
	}
}

func TestGenerateNoKnownInterface(t *testing.T) {
	genericPorts := []NamedPort{
		{Ports: []string{"alsa_input.pci-0000:capture_1"}},
		{Ports: []string{"alsa_input.pci-0000:capture_2"}},
	}
	root := GenerateConfig(nil, genericPorts)
	if root == nil {
		t.Fatal("GenerateConfig returned nil")
	}
	if got := profileNames(root); got != "default" || root.ActiveConfig != "default" {
		t.Fatalf("profiles = %s, active = %s, want default", got, root.ActiveConfig)
	}
	ids := make(map[string]bool)
	for _, d := range root.Definitions.Channels {
		ids[d.ID] = true
	}
	if !ids["hw_input_1"] || !ids["hw_input_2"] {
		t.Errorf("expected hw_input_1 and hw_input_2, got %v", ids)
	}
}

func TestGenerateConfigEmpty(t *testing.T) {
	root := GenerateConfig(nil, nil)
	if got := profileNames(root); got != "default" || root.ActiveConfig != ComputerOnlyProfile || len(root.Definitions.Channels) != 0 {
		t.Errorf("profiles = %s, active = %s, channels = %v, want an empty default and %s active",
			got, root.ActiveConfig, root.Definitions.Channels, ComputerOnlyProfile)
	}
}

// channelsOf lists "id:mode:sources" for each channel of the generated config.
func channelsOf(root *RootConfig) []string {
	var out []string
	for _, d := range root.Definitions.Channels {
		out = append(out, d.ID+":"+d.AudioMode+":"+strings.Join(d.Sources, ","))
	}
	return out
}

// A laptop: the built-in microphone is one stereo track, the webcam microphone
// is left out. An unknown USB interface keeps one track per input.
func TestGenerateLaptop(t *testing.T) {
	const builtin = "alsa_input.pci-0000_00_1f.3.analog-stereo"
	const webcam = "alsa_input.usb-046d_HD_Pro_Webcam_C920-02.analog-stereo"
	const usb = "alsa_input.usb-Generic_USB_Audio-00.analog-stereo"
	root := GenerateConfig(nil, []NamedPort{
		{Ports: []string{builtin + ":capture_FL"}, DeviceName: "Built-in Audio Analog Stereo"},
		{Ports: []string{builtin + ":capture_FR"}, DeviceName: "Built-in Audio Analog Stereo"},
		{Ports: []string{webcam + ":capture_FL"}, DeviceName: "HD Pro Webcam C920 Analog Stereo"},
		{Ports: []string{webcam + ":capture_FR"}, DeviceName: "HD Pro Webcam C920 Analog Stereo"},
		{Ports: []string{usb + ":capture_FL"}, DeviceName: "USB Audio"},
		{Ports: []string{usb + ":capture_FR"}, DeviceName: "USB Audio"},
	})
	want := []string{
		"built_in_audio_analog_stereo:stereo:" + builtin + ":capture_FL," + builtin + ":capture_FR",
		"usb_audio_1:mono:" + usb + ":capture_FL",
		"usb_audio_2:mono:" + usb + ":capture_FR",
	}
	if got := channelsOf(root); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("channels:\n got %v\nwant %v", got, want)
	}
	for _, c := range root.Definitions.Channels {
		if c.ID == "built_in_audio_analog_stereo" && c.Name != "Built-in Audio Analog Stereo" {
			t.Errorf("built-in microphone named %q", c.Name)
		}
	}
}

// A webcam microphone is all there is: it is used.
func TestGenerateWebcamOnly(t *testing.T) {
	const webcam = "alsa_input.usb-Webcam_C270-02.mono-fallback"
	root := GenerateConfig(nil, []NamedPort{{Ports: []string{webcam + ":capture_MONO"}, DeviceName: "Webcam C270 Mono"}})
	if root == nil || len(root.Definitions.Channels) != 1 {
		t.Fatalf("the webcam microphone is not used: %v", root)
	}
}
