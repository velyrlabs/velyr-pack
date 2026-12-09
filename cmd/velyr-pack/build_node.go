package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// shortcut: Node 22 is fixed, read .nvmrc/engines when a project needs another major
const nodeMajor = "22"

const (
	nodeBuildImage = "node:" + nodeMajor + "-bookworm-slim"
	nodeNextImage  = "node:" + nodeMajor + "-alpine"
	pnpmStoreCache = "--mount=type=cache,target=/root/.local/share/pnpm/store"
)

// The version is the only changing part, so this layer is rebuilt only when Playwright is upgraded.
// shortcut: only the Chromium headless shell is installed, add a flag when an app needs Firefox, WebKit or headed Chromium
const playwrightLayer = `ENV PLAYWRIGHT_BROWSERS_PATH=/ms-playwright
# curl stays available for stack healthchecks, as it was in the official Playwright image
RUN apt-get update && apt-get install -y --no-install-recommends curl \
    && npx -y playwright@%s install --with-deps --only-shell chromium \
    && rm -rf /var/lib/apt/lists/* /root/.npm
`

var (
	envAssignment   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=[^\r\n]*$`)
	playwrightEntry = regexp.MustCompile(`(?m)^\s*'?playwright@(\d+\.\d+\.\d+)'?:`)
	nextConfigNames = []string{"next.config.ts", "next.config.js", "next.config.mjs"}
)

// buildPlanner is what runBuild needs from any plan, whatever the language.
type buildPlanner interface {
	dockerfile() string
	dockerignore(fsys fs.FS) string
}

// nodePlan is a pnpm workspace package, built either as a Next.js standalone server or run with its start script.
type nodePlan struct {
	Target     string // workspace package directory, "." for the root
	Next       bool
	BuildImage string
	// PlaywrightVersion is set when the package depends on playwright.
	PlaywrightVersion string
	StartScript       string
	HasBuild          bool
	HasPublic         bool
	HasWorkspace      bool     // pnpm-workspace.yaml exists
	BuildArgs         []string // KEY=VALUE, baked at build time
	Env               []string // KEY=VALUE, set in the runtime stage
}

type nodePackage struct {
	Dependencies map[string]string `json:"dependencies"`
	Scripts      map[string]string `json:"scripts"`
}

// detectProject picks the plan: Go, then PHP (error), then Node, else nothing to build.
func detectProject(fsys fs.FS, opts buildOptions) (buildPlanner, error) {
	switch {
	case exists(fsys, "go.mod"):
		if len(opts.BuildArgs)+len(opts.Env) > 0 {
			return nil, errors.New("-build-arg and -env are only supported for Node apps")
		}
	case exists(fsys, "composer.json"):
	case exists(fsys, "package.json"):
		return detectNode(fsys, opts)
	}
	plan, err := detectBuild(fsys, opts)
	if err != nil {
		return nil, err
	}
	return plan, nil
}

func detectNode(fsys fs.FS, opts buildOptions) (*nodePlan, error) {
	lock, err := fs.ReadFile(fsys, "pnpm-lock.yaml")
	if err != nil {
		return nil, errors.New("only pnpm is supported for Node apps: package.json found but pnpm-lock.yaml is missing")
	}
	for _, kv := range append(append([]string{}, opts.BuildArgs...), opts.Env...) {
		if !envAssignment.MatchString(kv) {
			return nil, fmt.Errorf("invalid KEY=VALUE %q", kv)
		}
	}
	target := path.Clean(pick(opts.Target, "."))
	if !fs.ValidPath(target) {
		return nil, fmt.Errorf("invalid -target %q: it must be inside the project", opts.Target)
	}
	pkg, err := readNodePackage(fsys, target)
	if err != nil {
		return nil, err
	}
	plan := &nodePlan{
		Target:       target,
		BuildArgs:    opts.BuildArgs,
		Env:          opts.Env,
		HasBuild:     pkg.Scripts["build"] != "",
		HasPublic:    exists(fsys, path.Join(target, "public")),
		HasWorkspace: exists(fsys, "pnpm-workspace.yaml"),
	}
	if _, hasNext := pkg.Dependencies["next"]; hasNext && hasStandalone(fsys, target) {
		plan.Next, plan.BuildImage = true, nodeNextImage
		return plan, nil
	}
	if plan.StartScript = pkg.Scripts["start"]; plan.StartScript == "" {
		return nil, fmt.Errorf("%s/package.json has no start script", target)
	}
	plan.BuildImage = nodeBuildImage
	if _, hasPlaywright := pkg.Dependencies["playwright"]; hasPlaywright {
		m := playwrightEntry.FindSubmatch(lock)
		if m == nil {
			return nil, errors.New("playwright is a dependency but its version was not found in pnpm-lock.yaml")
		}
		plan.PlaywrightVersion = string(m[1])
	}
	return plan, nil
}

func readNodePackage(fsys fs.FS, target string) (nodePackage, error) {
	var pkg nodePackage
	file := path.Join(target, "package.json")
	raw, err := fs.ReadFile(fsys, file)
	if err != nil {
		return pkg, fmt.Errorf("%s not found: pass -target <workspace package dir>", file)
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return pkg, fmt.Errorf("%s: %w", file, err)
	}
	return pkg, nil
}

func hasStandalone(fsys fs.FS, target string) bool {
	for _, name := range nextConfigNames {
		if src, err := fs.ReadFile(fsys, path.Join(target, name)); err == nil && strings.Contains(string(src), "standalone") {
			return true
		}
	}
	return false
}

func (p *nodePlan) dockerfile() string {
	runtime := p.startRuntime
	if p.Next {
		runtime = p.nextRuntime
	}
	return "# syntax=docker/dockerfile:1\n" + p.buildStage() + runtime()
}

// installFilter limits the install to the target and its workspace dependencies.
func (p *nodePlan) installFilter() string {
	if !p.HasWorkspace || p.Target == "." {
		return ""
	}
	return fmt.Sprintf(" --filter \"./%s...\"", p.Target)
}

func (p *nodePlan) buildStage() string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nFROM %s AS build\nRUN corepack enable\nWORKDIR /app\n", p.BuildImage)
	fmt.Fprintf(&b, "COPY . .\nRUN %s pnpm install --frozen-lockfile%s\n", pnpmStoreCache, p.installFilter())
	for _, kv := range p.BuildArgs {
		key, _, _ := strings.Cut(kv, "=")
		fmt.Fprintf(&b, "ARG %[1]s\nENV %[1]s=$%[1]s\n", key)
	}
	switch {
	case p.Next:
		fmt.Fprintf(&b, "RUN --mount=type=cache,target=%s pnpm --dir %s run build\n", path.Join("/app", p.Target, ".next/cache"), p.Target)
	case p.HasBuild:
		fmt.Fprintf(&b, "RUN pnpm --dir %s run build\n", p.Target)
	}
	return b.String()
}

// nextRuntime assumes outputFileTracingRoot is the workspace root, so the standalone output nests at <target>/server.js.
func (p *nodePlan) nextRuntime() string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nFROM %s\nWORKDIR /app\n", nodeNextImage)
	fmt.Fprintf(&b, "COPY --from=build %s/. ./\n", path.Join("/app", p.Target, ".next/standalone"))
	fmt.Fprintf(&b, "COPY --from=build %s ./%s\n", path.Join("/app", p.Target, ".next/static"), path.Join(p.Target, ".next/static"))
	if p.HasPublic {
		fmt.Fprintf(&b, "COPY --from=build %s ./%s\n", path.Join("/app", p.Target, "public"), path.Join(p.Target, "public"))
	}
	fmt.Fprintf(&b, "WORKDIR %s\nENV NODE_ENV=production HOSTNAME=0.0.0.0\n", path.Join("/app", p.Target))
	b.WriteString(envLines(p.Env))
	b.WriteString("CMD [\"node\", \"server.js\"]\n")
	return b.String()
}

func (p *nodePlan) startRuntime() string {
	var b strings.Builder
	workdir := path.Join("/app", p.Target)
	fmt.Fprintf(&b, "\nFROM %s\n", nodeBuildImage)
	if p.PlaywrightVersion != "" {
		fmt.Fprintf(&b, playwrightLayer, p.PlaywrightVersion)
	}
	fmt.Fprintf(&b, "COPY --from=build /app /app\nWORKDIR %s\n", workdir)
	fmt.Fprintf(&b, "ENV NODE_ENV=production PATH=%s/node_modules/.bin:$PATH\n", workdir)
	b.WriteString(envLines(p.Env))
	b.WriteString("# exec so the app is PID 1 and receives SIGTERM; the start script is taken verbatim from package.json\n")
	fmt.Fprintf(&b, "CMD %s\n", jsonArray("sh", "-c", "exec "+p.StartScript))
	return b.String()
}

func envLines(env []string) string {
	var b strings.Builder
	for _, kv := range env {
		key, value, _ := strings.Cut(kv, "=")
		fmt.Fprintf(&b, "ENV %s=%s\n", key, dockerQuote(value))
	}
	return b.String()
}

// dockerQuote wraps s in double quotes, escaping what Dockerfile ENV would otherwise interpret.
func dockerQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`).Replace(s) + `"`
}

func jsonArray(items ...string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(items) // encoding a []string cannot fail
	return strings.TrimSpace(buf.String())
}

func (p *nodePlan) dockerignore(fsys fs.FS) string {
	return withOwnIgnore(fsys, []string{".git", "**/node_modules", "**/.next"})
}
