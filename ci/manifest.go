package main

import (
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/BurntSushi/toml"
)

// Manifest is velyr.toml: the app's processes and how each environment runs them.
type Manifest struct {
	Processes map[string]Process `toml:"processes"`
	Envs      map[string]Env     `toml:"envs"`
}

type Process struct {
	Command []string `toml:"command"`
	Grace   string   `toml:"grace"`
	Health  *Health  `toml:"health"`
}

// Health marks a process as web: it gets an HTTP healthcheck and the start-first rollout.
type Health struct {
	Path        string `toml:"path"`
	Port        int    `toml:"port"`
	StartPeriod string `toml:"start_period"`
}

type Env struct {
	File           string    `toml:"file"`
	Image          string    `toml:"image"`
	ServiceExtends []string  `toml:"service_extends"`
	DeployExtends  []string  `toml:"deploy_extends"`
	Replicas       int       `toml:"replicas"`
	CPUs           string    `toml:"cpus"`
	Memory         string    `toml:"memory"`
	OrbitalPrefix  string    `toml:"orbital_prefix"`
	Services       []Service `toml:"services"`
}

type Service struct {
	Name     string   `toml:"name"`
	Process  string   `toml:"process"`
	Args     []string `toml:"args"`
	Command  []string `toml:"command"`
	Replicas int      `toml:"replicas"`
	CPUs     string   `toml:"cpus"`
	Memory   string   `toml:"memory"`
	Grace    string   `toml:"grace"`
	Note     string   `toml:"note"`
	Scale    *Scale   `toml:"scale"`
	// Extends and DeployExtends replace the env's lists for this service.
	Extends       []string `toml:"extends"`
	DeployExtends []string `toml:"deploy_extends"`
	// Environment is a YAML alias (*common-env). Dokploy copies every merge key, so env stays a plain alias.
	Environment string   `toml:"environment"`
	Volumes     []string `toml:"volumes"`
	EnvFile     []string `toml:"env_file"`
}

func (s Service) serviceExtends(env Env) []string {
	if s.Extends != nil {
		return s.Extends
	}
	return env.ServiceExtends
}

func (s Service) deployExtends(env Env) []string {
	if s.DeployExtends != nil {
		return s.DeployExtends
	}
	return env.DeployExtends
}

// Scale becomes one Orbital entry: name:source:ref:min:max:target[:conn_weight].
type Scale struct {
	Source     string `toml:"source"`
	Ref        string `toml:"ref"`
	Min        int    `toml:"min"`
	Max        int    `toml:"max"`
	Target     int    `toml:"target"`
	ConnWeight int    `toml:"conn_weight"`
}

var (
	namePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	anchorPattern = regexp.MustCompile(`^\*[A-Za-z0-9_-]+$`)
	cpusPattern   = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	memoryPattern = regexp.MustCompile(`^[0-9]+[KMG]?$`)
	scaleSources  = []string{"kafka", "list", "stream", "caddy", "cpu"}
)

func loadManifest(path string) (*Manifest, error) {
	var m Manifest
	meta, err := toml.DecodeFile(path, &m)
	if err != nil {
		return nil, err
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return nil, fmt.Errorf("%s: unknown key %s", path, undecoded[0])
	}
	return &m, m.validate()
}

func (m *Manifest) validate() error {
	for name, p := range m.Processes {
		if !namePattern.MatchString(name) || len(p.Command) == 0 {
			return fmt.Errorf("process %q: needs a lowercase name and a command", name)
		}
		if err := checkDuration(p.Grace); err != nil {
			return fmt.Errorf("process %q: grace: %w", name, err)
		}
		if h := p.Health; h != nil {
			if h.Path == "" || h.Port <= 0 {
				return fmt.Errorf("process %q: health needs path and port", name)
			}
			if err := checkDuration(h.StartPeriod); err != nil {
				return fmt.Errorf("process %q: health.start_period: %w", name, err)
			}
		}
	}
	for envName, env := range m.Envs {
		if err := m.validateEnv(env); err != nil {
			return fmt.Errorf("env %q: %w", envName, err)
		}
	}
	return nil
}

func (m *Manifest) validateEnv(env Env) error {
	if env.File == "" {
		return fmt.Errorf("file is required")
	}
	if env.Image != "" && env.Image != "dockerfile" && env.Image != "cnb" {
		return fmt.Errorf("image must be dockerfile or cnb")
	}
	for _, anchor := range slices.Concat(env.ServiceExtends, env.DeployExtends) {
		if !anchorPattern.MatchString(anchor) {
			return fmt.Errorf("extends %q: must be a YAML alias like *worker-base", anchor)
		}
	}
	seen := map[string]bool{}
	for _, s := range env.Services {
		if !namePattern.MatchString(s.Name) || seen[s.Name] {
			return fmt.Errorf("service %q: invalid or duplicate name", s.Name)
		}
		seen[s.Name] = true
		if err := m.validateService(env, s); err != nil {
			return fmt.Errorf("service %q: %w", s.Name, err)
		}
	}
	return nil
}

func (m *Manifest) validateService(env Env, s Service) error {
	for _, anchor := range slices.Concat(s.Extends, s.DeployExtends, []string{s.Environment}) {
		if anchor != "" && !anchorPattern.MatchString(anchor) {
			return fmt.Errorf("extends or environment %q: must be a YAML alias like *common-env", anchor)
		}
	}
	if (s.Process == "") == (len(s.Command) == 0) {
		return fmt.Errorf("set exactly one of process or command")
	}
	if s.Process != "" {
		if _, ok := m.Processes[s.Process]; !ok {
			return fmt.Errorf("unknown process %q", s.Process)
		}
	} else if env.Image == "cnb" {
		return fmt.Errorf("a cnb image runs declared processes only: use process")
	}
	if len(s.Command) > 0 && len(s.Args) > 0 {
		return fmt.Errorf("args only apply to a process")
	}
	if err := checkDuration(s.Grace); err != nil {
		return fmt.Errorf("grace: %w", err)
	}
	if cpus := pick(s.CPUs, env.CPUs); !cpusPattern.MatchString(cpus) {
		return fmt.Errorf("cpus %q: set it on the service or the env, like \"0.5\"", cpus)
	}
	if memory := pick(s.Memory, env.Memory); !memoryPattern.MatchString(memory) {
		return fmt.Errorf("memory %q: set it on the service or the env, like 512M", memory)
	}
	if sc := s.Scale; sc != nil {
		if !slices.Contains(scaleSources, sc.Source) {
			return fmt.Errorf("scale.source must be one of %v", scaleSources)
		}
		if sc.Min < 1 || sc.Max < sc.Min || sc.Target < 0 || sc.ConnWeight < 0 {
			return fmt.Errorf("scale needs 1 <= min <= max and non-negative target and conn_weight")
		}
	}
	return nil
}

func checkDuration(value string) error {
	if value == "" {
		return nil
	}
	_, err := time.ParseDuration(value)
	return err
}

func pick(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}
