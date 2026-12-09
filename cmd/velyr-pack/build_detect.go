package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
)

// buildOptions are the `velyr-pack build` flags that change what gets detected.
type buildOptions struct {
	Target  string
	Name    string
	Ldflags string
	NoFront bool
	// BuildArgs and Env are KEY=VALUE pairs, Node only.
	BuildArgs []string
	Env       []string
}

// buildPlan is everything the Dockerfile needs, detected from the source tree.
type buildPlan struct {
	GoVersion string // major.minor, e.g. "1.24"
	HasGoSum  bool
	Target    string // package passed to go build, e.g. "./cmd/controller"
	Name      string // binary and process name
	Ldflags   string
	NoFront   bool
	Fronts    []front
}

// front is a JS project whose dist/ is embedded into the Go binary.
type front struct {
	Dir      string // relative to the repo root, "." for the root
	Manager  string // bun, pnpm, yarn or npm
	Lockfile string // empty when there is none
}

var (
	goDirective    = regexp.MustCompile(`(?m)^go\s+(\d+\.\d+)`)
	toolchainLine  = regexp.MustCompile(`(?m)^toolchain\s+go(\d+\.\d+)`)
	moduleLine     = regexp.MustCompile(`(?m)^module\s+(\S+)`)
	packageMain    = regexp.MustCompile(`(?m)^package\s+main\b`)
	embedDirective = regexp.MustCompile(`(?m)^//go:embed\s+(.+)$`)
	binaryName     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	skipDirs       = []string{"node_modules", ".git", "vendor"}
	lockfiles      = []struct{ file, manager string }{
		{"bun.lock", "bun"}, {"bun.lockb", "bun"}, {"pnpm-lock.yaml", "pnpm"},
		{"yarn.lock", "yarn"}, {"package-lock.json", "npm"},
	}
)

// detectBuild inspects the source tree and decides how to build it.
func detectBuild(fsys fs.FS, opts buildOptions) (*buildPlan, error) {
	gomod, err := fs.ReadFile(fsys, "go.mod")
	if err != nil {
		if exists(fsys, "composer.json") {
			return nil, errors.New("PHP apps build with the velyr-php builder: pack build ... (see docs/velyr-php.md)")
		}
		return nil, errors.New("nothing to build: looked for go.mod (Go), composer.json (PHP) and package.json + pnpm-lock.yaml (Node) in the project root")
	}
	plan := &buildPlan{Ldflags: pick(opts.Ldflags, "-s -w"), NoFront: opts.NoFront, HasGoSum: exists(fsys, "go.sum")}
	if plan.GoVersion = goVersion(string(gomod)); plan.GoVersion == "" {
		return nil, errors.New("go.mod has no go directive")
	}
	if plan.Target, err = resolveTarget(fsys, opts.Target); err != nil {
		return nil, err
	}
	plan.Name = pick(opts.Name, targetName(plan.Target, string(gomod)))
	if !binaryName.MatchString(plan.Name) {
		return nil, fmt.Errorf("invalid binary name %q: use -name", plan.Name)
	}
	plan.Fronts, err = detectFronts(fsys)
	return plan, err
}

func exists(fsys fs.FS, name string) bool {
	_, err := fs.Stat(fsys, name)
	return err == nil
}

// goVersion prefers the toolchain line, which is the exact version the module was built with.
func goVersion(gomod string) string {
	for _, re := range []*regexp.Regexp{toolchainLine, goDirective} {
		if m := re.FindStringSubmatch(gomod); m != nil {
			return m[1]
		}
	}
	return ""
}

func targetName(target, gomod string) string {
	if target != "." {
		return path.Base(target)
	}
	if m := moduleLine.FindStringSubmatch(gomod); m != nil {
		return path.Base(m[1])
	}
	return "app"
}

func resolveTarget(fsys fs.FS, flagTarget string) (string, error) {
	if flagTarget != "" {
		return flagTarget, nil
	}
	var commands []string
	entries, _ := fs.ReadDir(fsys, "cmd")
	for _, e := range entries {
		if e.IsDir() && hasGoFiles(fsys, path.Join("cmd", e.Name())) {
			commands = append(commands, e.Name())
		}
	}
	if len(commands) == 1 {
		return "./cmd/" + commands[0], nil
	}
	if len(commands) > 1 {
		return "", fmt.Errorf("several commands: pass -target ./cmd/<name> (found %s)", strings.Join(commands, ", "))
	}
	if rootIsMain(fsys) {
		return ".", nil
	}
	return "", errors.New("no main package found: pass -target")
}

func goSources(fsys fs.FS, dir string) []string {
	entries, _ := fs.ReadDir(fsys, dir)
	var files []string
	for _, e := range entries {
		if n := e.Name(); !e.IsDir() && strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			files = append(files, path.Join(dir, n))
		}
	}
	return files
}

func hasGoFiles(fsys fs.FS, dir string) bool { return len(goSources(fsys, dir)) > 0 }

func rootIsMain(fsys fs.FS) bool {
	for _, f := range goSources(fsys, ".") {
		if src, err := fs.ReadFile(fsys, f); err == nil && packageMain.Match(src) {
			return true
		}
	}
	return false
}

// detectFronts returns the JS projects (root or one level deep) that have a build script and whose dist/
// is embedded by some Go file.
func detectFronts(fsys fs.FS) ([]front, error) {
	embedded, err := embeddedPaths(fsys)
	if err != nil {
		return nil, err
	}
	var fronts []front
	for _, dir := range jsDirs(fsys) {
		if !hasBuildScript(fsys, dir) || !embedsDist(embedded, dir) {
			continue
		}
		f := front{Dir: dir, Manager: "npm"}
		for _, l := range lockfiles {
			if exists(fsys, path.Join(dir, l.file)) {
				f.Manager, f.Lockfile = l.manager, l.file
				break
			}
		}
		fronts = append(fronts, f)
	}
	return fronts, nil
}

func jsDirs(fsys fs.FS) []string {
	dirs := []string{"."}
	entries, _ := fs.ReadDir(fsys, ".")
	for _, e := range entries {
		if e.IsDir() && !slices.Contains(skipDirs, e.Name()) && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, e.Name())
		}
	}
	return dirs
}

func hasBuildScript(fsys fs.FS, dir string) bool {
	raw, err := fs.ReadFile(fsys, path.Join(dir, "package.json"))
	if err != nil {
		return false
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	return json.Unmarshal(raw, &pkg) == nil && pkg.Scripts["build"] != ""
}

// embeddedPaths lists every path named by a //go:embed directive, relative to the repo root.
func embeddedPaths(fsys fs.FS) ([]string, error) {
	var paths []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && slices.Contains(skipDirs, d.Name()) {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") {
			return nil
		}
		src, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		for _, m := range embedDirective.FindAllStringSubmatch(string(src), -1) {
			for _, pattern := range strings.Fields(m[1]) {
				paths = append(paths, path.Join(path.Dir(p), strings.TrimPrefix(pattern, "all:")))
			}
		}
		return nil
	})
	return paths, err
}

func embedsDist(embedded []string, dir string) bool {
	dist := path.Join(dir, "dist")
	return slices.ContainsFunc(embedded, func(p string) bool { return p == dist || strings.HasPrefix(p, dist+"/") })
}
