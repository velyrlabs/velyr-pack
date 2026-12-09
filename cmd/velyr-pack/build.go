package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const buildUsage = "usage: velyr-pack build [-C dir] [-target ./cmd/x] [-name x] [-t image:tag]... [-ldflags \"...\"] [-no-front] [-build-arg KEY=VALUE]... [-env KEY=VALUE]... [-push] [-print] [-platform linux/amd64]"

// stringList is a repeatable string flag.
type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

// runBuild detects the project in -C, generates a Dockerfile and builds it with BuildKit cache mounts.
func runBuild(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("build", flag.ContinueOnError)
	var tags stringList
	dir := flags.String("C", ".", "project directory")
	opts := buildOptions{}
	flags.StringVar(&opts.Target, "target", "", "Go package (default: detected) or Node workspace package dir (default: .)")
	flags.StringVar(&opts.Name, "name", "", "binary and process name (default: from the target)")
	flags.StringVar(&opts.Ldflags, "ldflags", "", "go build -ldflags (default: -s -w)")
	flags.BoolVar(&opts.NoFront, "no-front", false, "skip the embedded JS front and embed an empty dist")
	var buildArgs, env stringList
	flags.Var(&buildArgs, "build-arg", "Node: build-time KEY=VALUE, e.g. NEXT_PUBLIC_* (repeatable)")
	flags.Var(&env, "env", "Node: runtime ENV KEY=VALUE (repeatable)")
	flags.Var(&tags, "t", "image tag (repeatable)")
	push := flags.Bool("push", false, "push the image instead of loading it into the local daemon")
	printOnly := flags.Bool("print", false, "print the generated Dockerfile and .dockerignore, do not build")
	platform := flags.String("platform", "", "target platform, e.g. linux/amd64")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || (len(tags) == 0 && !*printOnly) {
		return errors.New(buildUsage)
	}
	fsys := os.DirFS(*dir)
	opts.BuildArgs, opts.Env = buildArgs, env
	plan, err := detectProject(fsys, opts)
	if err != nil {
		return err
	}
	if *printOnly {
		_, err := fmt.Fprintf(stdout, "%s\n# ---- Dockerfile.dockerignore ----\n%s", plan.dockerfile(), plan.dockerignore(fsys))
		return err
	}
	tmp, err := os.MkdirTemp("", "velyr-pack-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dockerfile := filepath.Join(tmp, "Dockerfile")
	// BuildKit reads <Dockerfile>.dockerignore next to the Dockerfile.
	if err := os.WriteFile(dockerfile, []byte(plan.dockerfile()), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(dockerfile+".dockerignore", []byte(plan.dockerignore(fsys)), 0o600); err != nil {
		return err
	}
	cmd := exec.Command("docker", buildxArgs(dockerfile, *dir, *platform, tags, buildArgs, *push)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker buildx build: %w", err)
	}
	return nil
}

func buildxArgs(dockerfile, dir, platform string, tags, buildArgs []string, push bool) []string {
	args := []string{"buildx", "build", "-f", dockerfile, "--progress=plain"}
	if platform != "" {
		args = append(args, "--platform", platform)
	}
	for _, t := range tags {
		args = append(args, "-t", t)
	}
	for _, a := range buildArgs {
		args = append(args, "--build-arg", a)
	}
	if push {
		args = append(args, "--push")
	} else {
		args = append(args, "--load")
	}
	return append(args, dir)
}
