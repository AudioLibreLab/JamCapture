package config

import "sort"

// ComputerOnlyProfile is the profile that records no instrument, only what the
// computer plays. Every installation has it, without it being in the file.
const ComputerOnlyProfile = "computer-only"

// ProfileNames returns the names of the profiles, sorted.
func (r *RootConfig) ProfileNames() []string {
	names := r.fileProfiles()
	if _, own := r.Configs[ComputerOnlyProfile]; !own {
		names = append(names, ComputerOnlyProfile)
	}
	return names
}

func (r *RootConfig) fileProfiles() []string {
	names := make([]string, 0, len(r.Configs)+1)
	for name := range r.Configs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// profile returns a profile of the file, or the built-in one, which records in
// the same place and format as the first of the file. It always mixes: the mix
// is what is listened to.
func (r *RootConfig) profile(name string) (*ConfigProfile, bool) {
	if p, ok := r.Configs[name]; ok || name != ComputerOnlyProfile {
		return p, ok
	}
	names := r.fileProfiles()
	if len(names) == 0 || r.Configs[names[0]] == nil {
		return nil, false
	}
	first := r.Configs[names[0]]
	return &ConfigProfile{Audio: first.Audio, Output: first.Output, AutoMix: true}, true
}
