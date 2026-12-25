// Command matrix picks the integration tests a change needs, from the paths it
// changes: the test workflow hands it a diff and runs the jobs it prints.
//
// Paths are read from stdin, one per line and relative to the repository root,
// which is also where it has to be run from. With --all every test is picked.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/dokku/dokku-datastore/internal/registry"
)

const (
	definitionsDirectory = "internal/registry/definitions/"
	probesDirectory      = "tests/probes/"

	// suite is every test of a definition, which is what bats is given unless
	// only some of the files are needed
	suite = "tests/definition"

	// smokeDefinition is what a change to the workflow itself is tried on. Any
	// would do, and this one is quick
	smokeDefinition = "redis"
)

var backends = []string{"docker", "compose"}

// dockerTest is one docker-test job.
type dockerTest struct {
	Definition string `json:"definition"`
	Backend    string `json:"backend"`

	// Tests is what bats is given, separated by spaces
	Tests string `json:"tests"`
}

// agreement is one backend-agreement job.
type agreement struct {
	Definition string `json:"definition"`
}

// target is what the tests of one docker-test job run against.
type target struct {
	definition string
	backend    string
}

// selector collects the jobs a change needs.
type selector struct {
	registry *registry.Registry

	// exists reports whether a path is still in the tree, since a diff also
	// names the files it removes
	exists func(string) bool

	tests      map[target]map[string]bool
	agreements map[string]bool
}

func newSelector(loaded *registry.Registry, exists func(string) bool) *selector {
	return &selector{
		registry:   loaded,
		exists:     exists,
		tests:      map[target]map[string]bool{},
		agreements: map[string]bool{},
	}
}

// add picks what one changed path needs. The first case that matches decides,
// and a path nothing here knows could affect any datastore, so it picks them all.
func (s *selector) add(changed string) {
	base := path.Base(changed)

	switch {
	case strings.HasPrefix(changed, definitionsDirectory):
		name, _, _ := strings.Cut(strings.TrimPrefix(changed, definitionsDirectory), "/")
		if _, ok := s.registry.Definition(name); !ok {
			s.addAll()
			return
		}

		for _, definition := range s.withPrevious(name) {
			s.addDefinition(definition)
		}

		// a definition that takes an image from this one runs whatever this
		// one pins, so a bump of it is as much a change to them as to this
		for _, dependent := range s.registry.TakingImagesFrom(name) {
			for _, definition := range s.withPrevious(dependent) {
				s.addDefinition(definition)
			}
		}
	case path.Dir(changed) == suite && path.Ext(changed) == ".bats":
		if !s.exists(changed) {
			return
		}

		for _, name := range s.representatives() {
			s.addTests(name, "docker", changed)
		}
	case changed == "tests/test_helper.bash", strings.HasPrefix(changed, "tests/fixtures/"):
		for _, name := range s.representatives() {
			s.addTests(name, "docker", suite)
		}
	case strings.HasPrefix(changed, probesDirectory):
		s.addProbe(strings.TrimSuffix(base, ".sh"))
	case changed == "tests/backends.bats", changed == "tests/inspect-diff.sh":
		for _, name := range s.representatives() {
			s.agreements[name] = true
		}
	case changed == ".github/workflows/test.yaml", strings.HasPrefix(changed, "tests/matrix/"):
		s.addDefinition(smokeDefinition)
	case untested(changed):
	default:
		s.addAll()
	}
}

// untested reports whether a path is one no integration test depends on, or one
// the jobs that always run already cover.
func untested(changed string) bool {
	if strings.HasSuffix(changed, "_test.go") || path.Ext(changed) == ".md" || strings.Contains(changed, "/testdata/") {
		return true
	}

	if strings.HasPrefix(changed, ".github/") || strings.HasPrefix(changed, "docs/") || strings.HasPrefix(changed, "tests/sdk/") || changed == "tests/sdk.bats" {
		return true
	}

	if strings.Contains(changed, "/") {
		return false
	}

	return strings.HasPrefix(changed, ".") || strings.HasPrefix(changed, "Dockerfile") ||
		changed == "Makefile" || changed == "LICENSE"
}

// addAll picks every test of every definition.
func (s *selector) addAll() {
	for _, name := range s.registry.Names() {
		s.addDefinition(name)
	}
}

// addDefinition picks every test of one definition.
func (s *selector) addDefinition(name string) {
	for _, backend := range backends {
		s.addTests(name, backend, suite)
	}

	s.agreements[name] = true
}

// addProbe picks the tests of what a probe is for, which is a datastore unless
// one of its definitions has a probe of its own.
func (s *selector) addProbe(name string) {
	if len(s.registry.NamesFor(name)) > 0 {
		for _, definition := range s.representativesOf(name) {
			s.addTests(definition, "docker", suite)
		}
		return
	}

	if _, ok := s.registry.Definition(name); ok {
		s.addTests(name, "docker", suite)
		return
	}

	s.addAll()
}

func (s *selector) addTests(definition string, backend string, tests string) {
	key := target{definition: definition, backend: backend}
	if s.tests[key] == nil {
		s.tests[key] = map[string]bool{}
	}

	s.tests[key][tests] = true
}

// representatives is one definition per datastore, for a change to the tests
// rather than to what they test.
func (s *selector) representatives() []string {
	names := []string{}
	for _, plugin := range s.registry.Plugins() {
		names = append(names, s.representativesOf(plugin)...)
	}

	return names
}

// representativesOf is the newest of a datastore's own definitions, and the one
// that upgrades onto it, since the upgrade tests skip themselves on the newest.
func (s *selector) representativesOf(plugin string) []string {
	newest, err := s.registry.For(plugin, "")
	if err != nil {
		return nil
	}

	return s.withPrevious(newest.Name)
}

var trailingMajor = regexp.MustCompile(`^(.*[^0-9])([0-9]+)$`)

// withPrevious is a definition and the one a major below it, where moving a
// service from that one migrates its data: its upgrade tests run this one's
// image. It is the other way around from next_definition in the test helper.
func (s *selector) withPrevious(name string) []string {
	found, ok := s.registry.Definition(name)
	if !ok || !found.Dokku.Upgrade.Migrate {
		return []string{name}
	}

	parts := trailingMajor.FindStringSubmatch(name)
	if parts == nil {
		return []string{name}
	}

	major, err := strconv.Atoi(parts[2])
	if err != nil {
		return []string{name}
	}

	previous := parts[1] + strconv.Itoa(major-1)
	if _, ok := s.registry.Definition(previous); !ok {
		return []string{name}
	}

	return []string{name, previous}
}

// dockerTests is the docker-test jobs picked, in a stable order.
func (s *selector) dockerTests() []dockerTest {
	jobs := []dockerTest{}
	for key, picked := range s.tests {
		tests := suite
		if !picked[suite] {
			files := make([]string, 0, len(picked))
			for file := range picked {
				files = append(files, file)
			}

			sort.Strings(files)
			tests = strings.Join(files, " ")
		}

		jobs = append(jobs, dockerTest{Definition: key.definition, Backend: key.backend, Tests: tests})
	}

	sort.Slice(jobs, func(i int, j int) bool {
		if jobs[i].Definition != jobs[j].Definition {
			return jobs[i].Definition < jobs[j].Definition
		}

		return slices.Index(backends, jobs[i].Backend) < slices.Index(backends, jobs[j].Backend)
	})

	return jobs
}

// backendAgreements is the backend-agreement jobs picked, in a stable order.
func (s *selector) backendAgreements() []agreement {
	jobs := []agreement{}
	for name := range s.agreements {
		jobs = append(jobs, agreement{Definition: name})
	}

	sort.Slice(jobs, func(i int, j int) bool {
		return jobs[i].Definition < jobs[j].Definition
	})

	return jobs
}

func run(all bool, changes io.Reader, output io.Writer) error {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		return fmt.Errorf("unable to load the registry: %w", err)
	}

	selected := newSelector(loaded, func(name string) bool {
		_, err := os.Stat(name)
		return err == nil
	})

	if all {
		selected.addAll()
	} else {
		scanner := bufio.NewScanner(changes)
		for scanner.Scan() {
			if changed := strings.TrimSpace(scanner.Text()); changed != "" {
				selected.add(changed)
			}
		}

		if err := scanner.Err(); err != nil {
			return fmt.Errorf("unable to read the changed paths: %w", err)
		}
	}

	dockerTests, err := json.Marshal(selected.dockerTests())
	if err != nil {
		return err
	}

	agreements, err := json.Marshal(selected.backendAgreements())
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(output, "docker-test=%s\nbackend-agreement=%s\n", dockerTests, agreements)
	return err
}

func main() {
	all := flag.Bool("all", false, "pick every test, whatever changed")
	flag.Parse()

	if err := run(*all, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
