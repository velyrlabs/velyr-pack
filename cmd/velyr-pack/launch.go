package main

import (
	"io"
	"slices"

	"github.com/BurntSushi/toml"
)

type launchProcess struct {
	Type    string   `toml:"type"`
	Command []string `toml:"command"`
	Default bool     `toml:"default,omitempty"`
}

// writeLaunch writes the CNB launch.toml processes of velyr.toml. The command is fixed and the compose
// command arrives as extra arguments, so one process serves every instance (messaging:consume <group>).
// The only process with health, if there is exactly one, is the image default.
func (m *Manifest) writeLaunch(w io.Writer) error {
	names := make([]string, 0, len(m.Processes))
	var web []string
	for name, p := range m.Processes {
		names = append(names, name)
		if p.Health != nil {
			web = append(web, name)
		}
	}
	slices.Sort(names)

	var launch struct {
		Processes []launchProcess `toml:"processes"`
	}
	for _, name := range names {
		launch.Processes = append(launch.Processes, launchProcess{
			Type:    name,
			Command: m.Processes[name].Command,
			Default: len(web) == 1 && web[0] == name,
		})
	}
	return toml.NewEncoder(w).Encode(launch)
}
