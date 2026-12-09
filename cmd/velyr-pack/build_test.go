package main

import (
	"strings"
	"testing"
	"testing/fstest"
)

func orbitalFS() fstest.MapFS {
	return fstest.MapFS{
		"go.mod":                  {Data: []byte("module gitlab.com/x/autoscaler\n\ngo 1.24\n")},
		"go.sum":                  {Data: []byte("")},
		"cmd/controller/main.go":  {Data: []byte("package main\n")},
		"cmd/watch/main.go":       {Data: []byte("package main\n")},
		"web/package.json":        {Data: []byte(`{"scripts":{"build":"vite build"}}`)},
		"web/bun.lock":            {Data: []byte("")},
		"web/embed.go":            {Data: []byte("package web\n\n//go:embed all:dist\nvar dist embed.FS\n")},
		"web/node_modules/a/b.go": {Data: []byte("//go:embed all:dist\n")},
	}
}

func mustContain(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

func TestDetectOrbitalRequiresTarget(t *testing.T) {
	_, err := detectBuild(orbitalFS(), buildOptions{})
	if err == nil || !strings.Contains(err.Error(), "several commands: pass -target ./cmd/<name>") ||
		!strings.Contains(err.Error(), "controller, watch") {
		t.Fatalf("err = %v", err)
	}
}

func TestDetectOrbitalControllerWithBunFront(t *testing.T) {
	plan, err := detectBuild(orbitalFS(), buildOptions{Target: "./cmd/controller"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.GoVersion != "1.24" || plan.Name != "controller" || len(plan.Fronts) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	if f := plan.Fronts[0]; f.Dir != "web" || f.Manager != "bun" || f.Lockfile != "bun.lock" {
		t.Fatalf("front = %+v", f)
	}
	mustContain(t, plan.dockerfile(),
		"# syntax=docker/dockerfile:1\n",
		"FROM --platform=$BUILDPLATFORM oven/bun:1 AS front0",
		"--mount=type=cache,target=/root/.bun/install/cache bun install --frozen-lockfile",
		"COPY --from=front0 /src/web/dist /src/web/dist",
		"golang:1.24-bookworm AS build",
		"--mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build",
		"go build -trimpath -ldflags '-s -w' -o /out/controller ./cmd/controller",
		"COPY --from=build /out/controller /app/controller",
		"COPY --from=build /out/controller /cnb/process/controller",
		"USER 1002:1000",
		`ENTRYPOINT ["/app/controller"]`,
	)
}

func TestNoFrontWritesKeep(t *testing.T) {
	plan, err := detectBuild(orbitalFS(), buildOptions{Target: "./cmd/watch", NoFront: true})
	if err != nil {
		t.Fatal(err)
	}
	df := plan.dockerfile()
	mustContain(t, df, "RUN mkdir -p /src/web/dist && touch /src/web/dist/.keep")
	if strings.Contains(df, "oven/bun") {
		t.Errorf("front stage should be skipped:\n%s", df)
	}
}

func TestDetectSingleCmdAndLdflags(t *testing.T) {
	fsys := fstest.MapFS{
		"go.mod":               {Data: []byte("module x/y\n\ngo 1.23\ntoolchain go1.23.4\n")},
		"cmd/api/main.go":      {Data: []byte("package main\n")},
		"cmd/api/main_test.go": {Data: []byte("package main\n")},
	}
	plan, err := detectBuild(fsys, buildOptions{Ldflags: "-X main.v=it's"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Target != "./cmd/api" || plan.Name != "api" || plan.GoVersion != "1.23" || plan.HasGoSum {
		t.Fatalf("plan = %+v", plan)
	}
	mustContain(t, plan.dockerfile(), `-ldflags '-X main.v=it'\''s'`, "COPY go.mod ./\n")
}

func TestDetectRootMainNamedAfterModule(t *testing.T) {
	fsys := fstest.MapFS{
		"go.mod":  {Data: []byte("module github.com/a/tool\n\ngo 1.24\n")},
		"main.go": {Data: []byte("package main\n")},
	}
	plan, err := detectBuild(fsys, buildOptions{})
	if err != nil || plan.Target != "." || plan.Name != "tool" {
		t.Fatalf("plan = %+v, err = %v", plan, err)
	}
}

func TestDetectNpmWithoutLockfile(t *testing.T) {
	fsys := fstest.MapFS{
		"go.mod":          {Data: []byte("module x/app\n\ngo 1.24\n")},
		"main.go":         {Data: []byte("package main\n\n//go:embed ui/dist\nvar x int\n")},
		"ui/package.json": {Data: []byte(`{"scripts":{"build":"x"}}`)},
	}
	plan, err := detectBuild(fsys, buildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, plan.dockerfile(), "node:22-bookworm-slim AS front0", "COPY ui/package.json ./", "target=/root/.npm npm install\n")
	if got := plan.dockerignore(fsys); !strings.Contains(got, "ui/dist") {
		t.Errorf("dockerignore = %q", got)
	}
}

func TestFrontWithoutEmbedIsIgnored(t *testing.T) {
	fsys := orbitalFS()
	delete(fsys, "web/embed.go")
	plan, err := detectBuild(fsys, buildOptions{Target: "./cmd/watch"})
	if err != nil || len(plan.Fronts) != 0 {
		t.Fatalf("plan = %+v, err = %v", plan, err)
	}
}

func TestDetectErrors(t *testing.T) {
	_, err := detectBuild(fstest.MapFS{"composer.json": {}}, buildOptions{})
	if err == nil || !strings.Contains(err.Error(), "velyr-php builder") {
		t.Errorf("php err = %v", err)
	}
	_, err = detectBuild(fstest.MapFS{"README.md": {}}, buildOptions{})
	if err == nil || !strings.Contains(err.Error(), "go.mod") || !strings.Contains(err.Error(), "composer.json") {
		t.Errorf("nothing err = %v", err)
	}
}

func TestDockerignoreAppendsRepoFile(t *testing.T) {
	fsys := orbitalFS()
	fsys[".dockerignore"] = &fstest.MapFile{Data: []byte("docs\n")}
	plan, _ := detectBuild(fsys, buildOptions{Target: "./cmd/watch"})
	got := plan.dockerignore(fsys)
	mustContain(t, got, ".git\n", "**/node_modules\n", "web/dist\n", "*.db-shm\n", "docs\n")
}
