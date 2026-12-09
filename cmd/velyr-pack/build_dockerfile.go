package main

import (
	"fmt"
	"io/fs"
	"path"
	"strings"
)

const (
	runtimeImage = "gcr.io/distroless/static-debian12"
	// runtimeUser is the uid:gid the paketo images ran as, so existing volumes keep working.
	runtimeUser = "1002:1000"
)

// frontRecipe is how one package manager installs dependencies and runs the build script.
type frontRecipe struct {
	image, setup, cache, install, build string
}

var frontRecipes = map[string]frontRecipe{
	"bun":  {"oven/bun:1", "", "/root/.bun/install/cache", "bun install --frozen-lockfile", "bun run build"},
	"pnpm": {"node:22-bookworm-slim", "RUN corepack enable\n", "/root/.local/share/pnpm/store", "pnpm install --frozen-lockfile", "pnpm run build"},
	"yarn": {"node:22-bookworm-slim", "RUN corepack enable\n", "/usr/local/share/.cache/yarn", "yarn install --frozen-lockfile", "yarn run build"},
	"npm":  {"node:22-bookworm-slim", "", "/root/.npm", "npm ci", "npm run build"},
}

// dockerfile renders the multi-stage build: one stage per front, one for go build, then the runtime.
func (p *buildPlan) dockerfile() string {
	var b strings.Builder
	b.WriteString("# syntax=docker/dockerfile:1\n")
	if !p.NoFront {
		for i, f := range p.Fronts {
			fmt.Fprintf(&b, "\n%s", f.stage(i))
		}
	}
	fmt.Fprintf(&b, "\nFROM --platform=$BUILDPLATFORM golang:%s-bookworm AS build\n", p.GoVersion)
	b.WriteString("ARG TARGETOS TARGETARCH\nWORKDIR /src\n")
	b.WriteString("ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH\n")
	if p.HasGoSum {
		b.WriteString("COPY go.mod go.sum ./\n")
	} else {
		b.WriteString("COPY go.mod ./\n")
	}
	b.WriteString("RUN --mount=type=cache,target=/go/pkg/mod go mod download\n")
	b.WriteString("COPY . .\n")
	for i, f := range p.Fronts {
		dist := path.Join("/src", f.Dir, "dist")
		if p.NoFront {
			fmt.Fprintf(&b, "RUN mkdir -p %s && touch %s/.keep\n", dist, dist)
		} else {
			fmt.Fprintf(&b, "COPY --from=front%d %s %s\n", i, dist, dist)
		}
	}
	fmt.Fprintf(&b, "RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \\\n"+
		"    go build -trimpath -ldflags %s -o /out/%s %s\n", shellQuote(p.Ldflags), p.Name, p.Target)
	fmt.Fprintf(&b, "\nFROM %s\n", runtimeImage)
	// Swarm healthchecks run /cnb/process/<name>; distroless has no shell, so the file is copied twice.
	fmt.Fprintf(&b, "COPY --from=build /out/%[1]s /app/%[1]s\nCOPY --from=build /out/%[1]s /cnb/process/%[1]s\n", p.Name)
	fmt.Fprintf(&b, "USER %s\nENTRYPOINT [\"/app/%s\"]\n", runtimeUser, p.Name)
	return b.String()
}

func (f front) stage(index int) string {
	r := frontRecipes[f.Manager]
	src := path.Join("/src", f.Dir)
	manifest := "package.json"
	if f.Lockfile != "" {
		manifest += " " + f.Lockfile
	}
	var b strings.Builder
	fmt.Fprintf(&b, "FROM --platform=$BUILDPLATFORM %s AS front%d\n%sWORKDIR %s\n", r.image, index, r.setup, src)
	fmt.Fprintf(&b, "COPY %s ./\n", prefixed(f.Dir, manifest))
	install := r.install
	if f.Lockfile == "" {
		install = strings.Replace(strings.Replace(install, " --frozen-lockfile", "", 1), "npm ci", "npm install", 1)
	}
	fmt.Fprintf(&b, "RUN --mount=type=cache,target=%s %s\n", r.cache, install)
	fmt.Fprintf(&b, "COPY %s ./\nRUN %s\n", path.Join(f.Dir)+"/", r.build)
	return b.String()
}

// prefixed joins dir onto each space-separated file name.
func prefixed(dir, files string) string {
	var out []string
	for _, f := range strings.Fields(files) {
		out = append(out, path.Join(dir, f))
	}
	return strings.Join(out, " ")
}

// shellQuote wraps s in single quotes so the shell form of RUN passes it through untouched.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// dockerignore lists what stays out of the build context, followed by the repo's own .dockerignore.
func (p *buildPlan) dockerignore(fsys fs.FS) string {
	lines := []string{".git", "**/node_modules", "*.db", "*.db-wal", "*.db-shm"}
	for _, f := range p.Fronts {
		lines = append(lines, path.Join(f.Dir, "dist"))
	}
	return withOwnIgnore(fsys, lines)
}

// withOwnIgnore renders lines, followed by the repo's own .dockerignore, if any.
func withOwnIgnore(fsys fs.FS, lines []string) string {
	out := strings.Join(lines, "\n") + "\n"
	if own, err := fs.ReadFile(fsys, ".dockerignore"); err == nil {
		out += "\n" + strings.TrimRight(string(own), "\n") + "\n"
	}
	return out
}
