package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `
[processes.consume]
command = ["php", "artisan", "messaging:consume"]

[processes.web]
command = ["php", "artisan", "octane:start", "--port=8000"]
health = { path = "/up", port = 8000, start_period = "120s" }

[envs.hmg]
file = "stack.yml"
service_extends = ["*worker-base"]
deploy_extends = ["*common-restart-any", "*common-placement"]
cpus = "0.5"
memory = "512M"
orbital_prefix = "ad-hmg-"
services = [
  { name = "messages", process = "consume", args = ["messages"], scale = { source = "kafka", ref = "messages", min = 2, max = 6, target = 1000 } },
  { name = "app", process = "web", replicas = 2, cpus = "2", memory = "2560M", note = "HTTP API" },
  { name = "dlq", command = ["php", "artisan", "dlq:consume"], grace = "20s", scale = { source = "cpu", min = 1, max = 2, target = 60, conn_weight = 3 } },
]

[envs.cnb]
file = "stack.yml"
cpus = "1"
memory = "1G"
image = "cnb"
services = [{ name = "messages", process = "consume", args = ["messages"] }]
`

func manifestFrom(t *testing.T, body string) (*Manifest, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "velyr.toml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return loadManifest(path)
}

func TestRenderWorkerKeepsStopFirstRollout(t *testing.T) {
	m, err := manifestFrom(t, sample)
	if err != nil {
		t.Fatal(err)
	}
	out, err := m.renderServices("hmg")
	if err != nil {
		t.Fatal(err)
	}
	want := `  messages:
    <<: *worker-base
    init: true
    command: ["php", "artisan", "messaging:consume", "messages"]
    deploy:
      mode: replicated
      replicas: 1
      update_config: {parallelism: 1, order: stop-first, failure_action: rollback, monitor: 30s}
      rollback_config: {parallelism: 1, order: stop-first, failure_action: pause}
      <<: [*common-restart-any, *common-placement]
      resources:
        limits:
          cpus: "0.5"
          memory: 512M
`
	if !strings.Contains(out, want) {
		t.Fatalf("worker block not found in:\n%s", out)
	}
	if !strings.HasPrefix(out, beginMarker) || !strings.HasSuffix(out, endMarker+"\n") {
		t.Fatalf("block must be wrapped in velyr markers:\n%s", out)
	}
}

func TestRenderWebRollsStartFirstBehindHealthcheck(t *testing.T) {
	m, _ := manifestFrom(t, sample)
	out, _ := m.renderServices("hmg")
	for _, want := range []string{
		"  # HTTP API\n  app:\n",
		`test: ["CMD", "curl", "-fsS", "http://localhost:8000/up"]`,
		"start_period: 120s",
		"stop_grace_period: 45s",
		"replicas: 2",
		"update_config: {parallelism: 1, order: start-first, failure_action: rollback, monitor: 120s}",
		"rollback_config: {parallelism: 1, order: start-first, failure_action: pause}",
		`cpus: "2"`,
		`command: ["php", "artisan", "dlq:consume"]`,
		"stop_grace_period: 20s",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestRenderCnbUsesProcessEntrypoint(t *testing.T) {
	m, _ := manifestFrom(t, sample)
	out, _ := m.renderServices("cnb")
	if !strings.Contains(out, "    entrypoint: [\"/cnb/process/consume\"]\n    command: [\"messages\"]\n") {
		t.Fatalf("cnb service must run the process entrypoint with args:\n%s", out)
	}
}

func TestSpliceReplacesOnlyTheVelyrBlock(t *testing.T) {
	file := "x-a: &a\n  k: v\nservices:\n" + beginMarker + " old\n  old: {}\n" + endMarker + "\n  manual:\n    image: x\n"
	got, err := splice(file, beginMarker+" new\n  new: {}\n"+endMarker+"\n")
	if err != nil {
		t.Fatal(err)
	}
	want := "x-a: &a\n  k: v\nservices:\n" + beginMarker + " new\n  new: {}\n" + endMarker + "\n  manual:\n    image: x\n"
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
	if _, err := splice("services:\n  a: {}\n", "x"); err == nil {
		t.Fatal("a file without markers must be rejected")
	}
}

func TestOrbitalLines(t *testing.T) {
	m, _ := manifestFrom(t, sample)
	lines, err := m.orbitalLines("hmg")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(lines, "\n")
	want := "ad-hmg-messages:kafka:messages:2:6:1000\nad-hmg-dlq:cpu:-:1:2:60:3"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestComposeCheckDetectsDrift(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "velyr.toml")
	stack := filepath.Join(dir, "stack.yml")
	os.WriteFile(manifest, []byte(sample), 0o644)
	os.WriteFile(stack, []byte("services:\n"+beginMarker+"\n"+endMarker+"\n"), 0o644)

	if err := run([]string{"compose", "-f", manifest, "-check", "hmg"}); err == nil {
		t.Fatal("check must fail on a stale file")
	}
	if err := run([]string{"compose", "-f", manifest, "hmg"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"compose", "-f", manifest, "-check", "hmg"}); err != nil {
		t.Fatalf("check must pass after compose: %v", err)
	}
}

func TestManifestValidation(t *testing.T) {
	base := "[processes.consume]\ncommand = [\"php\"]\n[envs.e]\nfile = \"s.yml\"\ncpus = \"1\"\nmemory = \"1G\"\n"
	for name, body := range map[string]string{
		"unknown key":        base + "colour = \"red\"\n",
		"unknown process":    base + "services = [{ name = \"a\", process = \"nope\" }]\n",
		"process and cmd":    base + "services = [{ name = \"a\", process = \"consume\", command = [\"x\"] }]\n",
		"duplicate service":  base + "services = [{ name = \"a\", process = \"consume\" }, { name = \"a\", process = \"consume\" }]\n",
		"bad grace":          base + "services = [{ name = \"a\", process = \"consume\", grace = \"soon\" }]\n",
		"bad memory":         base + "services = [{ name = \"a\", process = \"consume\", memory = \"lots\" }]\n",
		"bad alias":          base + "service_extends = [\"worker-base\"]\n",
		"cnb raw command":    base + "image = \"cnb\"\nservices = [{ name = \"a\", command = [\"x\"] }]\n",
		"scale min over max": base + "services = [{ name = \"a\", process = \"consume\", scale = { source = \"kafka\", min = 3, max = 1 } }]\n",
	} {
		if _, err := manifestFrom(t, body); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func TestRenderServiceOverrides(t *testing.T) {
	body := sample + `
[envs.one]
file = "stack.yml"
service_extends = ["*worker-base"]
deploy_extends = ["*common-restart-any"]
cpus = "1"
memory = "1G"
services = [{ name = "app", process = "web", extends = ["*common-image", "*common-logging"], deploy_extends = ["*common-restart-on-failure"], environment = "*common-env", volumes = ["storage:/var/www/html/storage"], env_file = ["app.env"] }]
`
	m, err := manifestFrom(t, body)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := m.renderServices("one")
	for _, want := range []string{
		"    <<: [*common-image, *common-logging]\n",
		"    volumes:\n      - \"storage:/var/www/html/storage\"\n    environment: *common-env\n    env_file:\n      - \"app.env\"\n",
		"      <<: *common-restart-on-failure\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "*worker-base") || strings.Contains(out, "*common-restart-any") {
		t.Errorf("service lists must replace the env lists:\n%s", out)
	}
}

func TestLaunchDeclaresEveryProcessWithWebAsDefault(t *testing.T) {
	m, _ := manifestFrom(t, sample)
	var b strings.Builder
	if err := m.writeLaunch(&b); err != nil {
		t.Fatal(err)
	}
	want := `[[processes]]
  type = "consume"
  command = ["php", "artisan", "messaging:consume"]

[[processes]]
  type = "web"
  command = ["php", "artisan", "octane:start", "--port=8000"]
  default = true
`
	if b.String() != want {
		t.Fatalf("got:\n%s", b.String())
	}
}

func TestEmptyExtendsOptsOutOfEnvDefaults(t *testing.T) {
	body := sample + `
[envs.bare]
file = "stack.yml"
service_extends = ["*worker-base"]
deploy_extends = ["*common-placement"]
cpus = "1"
memory = "1G"
services = [{ name = "solo", process = "consume", extends = [], deploy_extends = [] }]
`
	m, err := manifestFrom(t, body)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := m.renderServices("bare")
	if strings.Contains(out, "<<:") {
		t.Fatalf("an empty list must drop the env aliases:\n%s", out)
	}
}

func TestVersionCommand(t *testing.T) {
	if err := run([]string{"version"}); err != nil {
		t.Fatal(err)
	}
}
