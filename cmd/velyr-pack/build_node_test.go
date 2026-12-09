package main

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func workspaceFS() fstest.MapFS {
	return fstest.MapFS{
		"package.json":           {Data: []byte(`{"packageManager":"pnpm@11.3.0"}`)},
		"pnpm-lock.yaml":         {Data: []byte("packages:\n\n  playwright@1.61.1:\n    resolution: {}\n")},
		"pnpm-workspace.yaml":    {Data: []byte("packages:\n  - apps/*\n")},
		"apps/ui/package.json":   {Data: []byte(`{"dependencies":{"next":"^15"},"scripts":{"build":"next build","start":"next start"}}`)},
		"apps/ui/next.config.ts": {Data: []byte(`export default { output: "standalone" };`)},
		"apps/ui/public/a.svg":   {Data: []byte("")},
		"apps/api/package.json":  {Data: []byte(`{"dependencies":{"playwright":"^1.49.0"},"scripts":{"start":"tsx server/index.ts"}}`)},
	}
}

func nodeDockerfile(t *testing.T, fsys fstest.MapFS, opts buildOptions) string {
	t.Helper()
	plan, err := detectProject(fsys, opts)
	if err != nil {
		t.Fatal(err)
	}
	return plan.dockerfile()
}

func TestNodeNextKind(t *testing.T) {
	df := nodeDockerfile(t, workspaceFS(), buildOptions{
		Target:    "./apps/ui",
		BuildArgs: []string{"NEXT_PUBLIC_API_URL=https://x.test"},
		Env:       []string{"PORT=4319", `MSG=a "b" $c`},
	})
	mustContain(t, df,
		"FROM node:22-alpine AS build\nRUN corepack enable\nWORKDIR /app\n",
		"pnpm install --frozen-lockfile --filter \"./apps/ui...\"\n",
		"ARG NEXT_PUBLIC_API_URL\nENV NEXT_PUBLIC_API_URL=$NEXT_PUBLIC_API_URL\n",
		"RUN --mount=type=cache,target=/app/apps/ui/.next/cache pnpm --dir apps/ui run build\n",
		"COPY --from=build /app/apps/ui/.next/standalone/. ./\n",
		"COPY --from=build /app/apps/ui/.next/static ./apps/ui/.next/static\n",
		"COPY --from=build /app/apps/ui/public ./apps/ui/public\n",
		"WORKDIR /app/apps/ui\nENV NODE_ENV=production HOSTNAME=0.0.0.0\n",
		"ENV PORT=\"4319\"\n",
		`ENV MSG="a \"b\" \$c"`,
		`CMD ["node", "server.js"]`,
	)
}

func TestNodeNextWithoutPublicAtRoot(t *testing.T) {
	fsys := fstest.MapFS{
		"package.json":    {Data: []byte(`{"dependencies":{"next":"^15"}}`)},
		"pnpm-lock.yaml":  {},
		"next.config.mjs": {Data: []byte(`export default { output: 'standalone' }`)},
	}
	df := nodeDockerfile(t, fsys, buildOptions{})
	mustContain(t, df, "COPY --from=build /app/.next/static ./.next/static\n", "WORKDIR /app\nENV NODE_ENV")
	if strings.Contains(df, "public") {
		t.Errorf("public should be skipped:\n%s", df)
	}
}

func TestNodeStartWithPlaywright(t *testing.T) {
	df := nodeDockerfile(t, workspaceFS(), buildOptions{Target: "apps/api", Env: []string{"PORT=4310"}})
	mustContain(t, df,
		"FROM node:22-bookworm-slim AS build",
		"pnpm install --frozen-lockfile --filter \"./apps/api...\"\n",
		"FROM node:22-bookworm-slim\nENV PLAYWRIGHT_BROWSERS_PATH=/ms-playwright\n",
		"apt-get install -y --no-install-recommends curl \\\n    && npx -y playwright@1.61.1 install --with-deps --only-shell chromium \\\n    && rm -rf /var/lib/apt/lists/* /root/.npm\nCOPY --from=build /app /app\nWORKDIR /app/apps/api\n",
		"ENV NODE_ENV=production PATH=/app/apps/api/node_modules/.bin:$PATH\n",
		"ENV PORT=\"4310\"\n",
		`CMD ["sh","-c","exec tsx server/index.ts"]`,
	)
	if strings.Contains(df, "run build") {
		t.Errorf("no build script, no build step:\n%s", df)
	}
}

func TestNodeStartWithoutPlaywright(t *testing.T) {
	fsys := fstest.MapFS{
		"package.json":   {Data: []byte(`{"scripts":{"build":"tsc","start":"node dist/main.js"}}`)},
		"pnpm-lock.yaml": {},
	}
	df := nodeDockerfile(t, fsys, buildOptions{})
	if strings.Contains(df, "--filter") || strings.Contains(df, "PLAYWRIGHT") {
		t.Errorf("root target needs no filter or browser:\n%s", df)
	}
	mustContain(t, df, "RUN pnpm --dir . run build\n", "\nFROM node:22-bookworm-slim\n", "WORKDIR /app\n",
		`CMD ["sh","-c","exec node dist/main.js"]`)
	if strings.Contains(df, "pnpm fetch") || strings.Contains(df, "--offline") {
		t.Errorf("no fetch step:\n%s", df)
	}
}

func TestNodeDockerignore(t *testing.T) {
	fsys := workspaceFS()
	fsys[".dockerignore"] = &fstest.MapFile{Data: []byte("docs\n")}
	plan, _ := detectProject(fsys, buildOptions{Target: "apps/ui"})
	mustContain(t, plan.dockerignore(fsys), ".git\n", "**/node_modules\n", "**/.next\n", "docs\n")
}

func TestNodeErrors(t *testing.T) {
	noLock := workspaceFS()
	delete(noLock, "pnpm-lock.yaml")
	noPlaywright := workspaceFS()
	noPlaywright["pnpm-lock.yaml"] = &fstest.MapFile{Data: []byte("packages: {}\n")}
	noStart := workspaceFS()
	noStart["apps/api/package.json"] = &fstest.MapFile{Data: []byte(`{"scripts":{}}`)}
	goApp := fstest.MapFS{"go.mod": {Data: []byte("module x/y\n\ngo 1.24\n")}, "main.go": {Data: []byte("package main\n")}}
	cases := []struct {
		name string
		fsys fstest.MapFS
		opts buildOptions
		want string
	}{
		{"no lockfile", noLock, buildOptions{}, "only pnpm is supported"},
		{"missing target", workspaceFS(), buildOptions{Target: "apps/none"}, "apps/none/package.json not found"},
		{"target outside project", workspaceFS(), buildOptions{Target: "../x"}, "inside the project"},
		{"no start script", noStart, buildOptions{Target: "apps/api"}, "no start script"},
		{"playwright not locked", noPlaywright, buildOptions{Target: "apps/api"}, "version was not found in pnpm-lock.yaml"},
		{"build-arg on Go", goApp, buildOptions{BuildArgs: []string{"A=b"}}, "only supported for Node apps"},
		{"env on Go", goApp, buildOptions{Env: []string{"A=b"}}, "only supported for Node apps"},
		{"malformed build-arg", workspaceFS(), buildOptions{Target: "apps/ui", BuildArgs: []string{"NOEQUALS"}}, "invalid KEY=VALUE"},
		{"malformed env", workspaceFS(), buildOptions{Target: "apps/ui", Env: []string{"1A=b"}}, "invalid KEY=VALUE"},
	}
	for _, c := range cases {
		if _, err := detectProject(c.fsys, c.opts); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestDetectProjectKeepsGoAndPhpFirst(t *testing.T) {
	fsys := orbitalFS()
	fsys["package.json"] = &fstest.MapFile{Data: []byte(`{}`)}
	fsys["pnpm-lock.yaml"] = &fstest.MapFile{}
	if _, err := detectProject(fsys, buildOptions{Target: "./cmd/watch"}); err != nil {
		t.Errorf("go.mod must win over package.json: %v", err)
	}
	_, err := detectProject(fstest.MapFS{"composer.json": {}, "package.json": {}}, buildOptions{})
	if err == nil || !strings.Contains(err.Error(), "velyr-php builder") {
		t.Errorf("php err = %v", err)
	}
}

func TestBuildxArgsPassesBuildArgs(t *testing.T) {
	args := buildxArgs("/tmp/Dockerfile", ".", "", []string{"img:1"}, []string{"A=1", "B=2"}, false)
	if !slices.Equal(args[len(args)-6:], []string{"--build-arg", "A=1", "--build-arg", "B=2", "--load", "."}) {
		t.Errorf("args = %v", args)
	}
}
