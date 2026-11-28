// Command velyr turns velyr.toml into Swarm services and Orbital entries.
//
//	velyr compose [-f velyr.toml] [-check] <env>   rewrite the velyr block of the env's compose file
//	velyr orbital [-f velyr.toml] <env>            print the env's Orbital services.yaml entries
//	velyr launch [-f velyr.toml]                   print the CNB launch.toml processes (used by the buildpacks)
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

const usage = "usage: velyr compose [-f velyr.toml] [-check] <env> | velyr orbital [-f velyr.toml] <env> | velyr launch [-f velyr.toml]"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "velyr:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	manifestPath := flags.String("f", "velyr.toml", "manifest path")
	check := flags.Bool("check", false, "fail if the compose file is out of date instead of writing it")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	wantArgs := 1
	if args[0] == "launch" {
		wantArgs = 0
	}
	if flags.NArg() != wantArgs {
		return errors.New(usage)
	}
	envName := flags.Arg(0)
	m, err := loadManifest(*manifestPath)
	if err != nil {
		return err
	}

	switch args[0] {
	case "launch":
		return m.writeLaunch(os.Stdout)
	case "compose":
		return writeCompose(m, envName, filepath.Dir(*manifestPath), *check)
	case "orbital":
		lines, err := m.orbitalLines(envName)
		for _, line := range lines {
			fmt.Printf("  - %s\n", line)
		}
		return err
	}
	return errors.New(usage)
}

func writeCompose(m *Manifest, envName, root string, check bool) error {
	block, err := m.renderServices(envName)
	if err != nil {
		return err
	}
	path := filepath.Join(root, m.Envs[envName].File)
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	updated, err := splice(string(current), block)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if updated == string(current) {
		return nil
	}
	if check {
		return fmt.Errorf("%s is out of date: run velyr compose %s", path, envName)
	}
	return os.WriteFile(path, []byte(updated), 0o644)
}
