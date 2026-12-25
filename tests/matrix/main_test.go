package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/dokku/dokku-datastore/internal/registry"
)

func load(t *testing.T) *registry.Registry {
	t.Helper()

	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	return loaded
}

// full is every job of the named definitions, as jobs describes them.
func full(names ...string) []string {
	jobs := []string{}
	for _, name := range names {
		jobs = append(jobs, name+" agreement", name+" compose "+suite, name+" docker "+suite)
	}

	return jobs
}

// each is one docker job per definition, given the same tests.
func each(names []string, tests string) []string {
	jobs := []string{}
	for _, name := range names {
		jobs = append(jobs, name+" docker "+tests)
	}

	return jobs
}

// jobs describes everything a selector picked, one line per job.
func jobs(selected *selector) []string {
	described := []string{}
	for _, job := range selected.dockerTests() {
		described = append(described, job.Definition+" "+job.Backend+" "+job.Tests)
	}

	for _, job := range selected.backendAgreements() {
		described = append(described, job.Definition+" agreement")
	}

	return described
}

func TestSelection(t *testing.T) {
	loaded := load(t)

	// the newest of each datastore's own definitions, with the major before
	// postgres's since its upgrade tests skip themselves on the newest
	representatives := []string{}
	for _, plugin := range loaded.Plugins() {
		newest, err := loaded.For(plugin, "")
		if err != nil {
			t.Fatalf("no definition for %s: %s", plugin, err)
		}

		representatives = append(representatives, newest.Name)
		// a datastore whose newest definition migrates the data of a service
		// moved onto it is run on the major below as well, which its upgrade
		// tests move a service off
		if newest.Dokku.Upgrade.Migrate {
			own := []string{}
			for _, name := range loaded.NamesFor(plugin) {
				if strings.Count(name, "-") == 1 {
					own = append(own, name)
				}
			}
			representatives = append(representatives, own[len(own)-2])
		}
	}

	postgres := []string{}
	for _, name := range representatives {
		if strings.HasPrefix(name, "postgres-") {
			postgres = append(postgres, name)
		}
	}

	agreements := []string{}
	for _, name := range representatives {
		agreements = append(agreements, name+" agreement")
	}

	tests := map[string]struct {
		changed []string
		want    []string
	}{
		"nothing": {},
		"a definition": {
			changed: []string{"internal/registry/definitions/redis/Dockerfile"},
			want:    full("redis"),
		},
		"a definition the previous major upgrades onto": {
			changed: []string{"internal/registry/definitions/postgres-16/Dockerfile"},
			want:    full("postgres-15", "postgres-16"),
		},
		"a definition another takes an image from": {
			changed: []string{"internal/registry/definitions/mongo/Dockerfile"},
			want:    full("mongo", "documentdb-pg17", "documentdb-pg18"),
		},
		// the dependent's own previous major comes along, since its upgrade tests
		// move a service onto the dependent, but not the dependents of the
		// changed definition's previous major, which runs nothing that changed
		"a definition another takes an image from, with previous majors": {
			changed: []string{"internal/registry/definitions/postgres-18/Dockerfile"},
			want:    full("postgres-17", "postgres-18", "postgres-timescaledb-pg17", "postgres-timescaledb-pg18"),
		},
		"the oldest major another takes an image from": {
			changed: []string{"internal/registry/definitions/postgres-17/Dockerfile"},
			want:    full("postgres-16", "postgres-17", "postgres-timescaledb-pg17"),
		},
		"a flavor the previous major upgrades onto": {
			changed: []string{"internal/registry/definitions/postgres-pgvector-pg18/Dockerfile"},
			want:    full("postgres-pgvector-pg17", "postgres-pgvector-pg18"),
		},
		"a definition the previous major does not migrate onto": {
			changed: []string{"internal/registry/definitions/elasticsearch-8/Dockerfile"},
			want:    full("elasticsearch-8"),
		},
		"a definition that was removed": {
			changed: []string{"internal/registry/definitions/removed/Dockerfile"},
			want:    full(loaded.Names()...),
		},
		"test files": {
			changed: []string{"tests/definition/link.bats", "tests/definition/clone.bats"},
			want:    each(representatives, "tests/definition/clone.bats tests/definition/link.bats"),
		},
		"a test file that was removed": {
			changed: []string{"tests/definition/removed.bats"},
		},
		"the test helper": {
			changed: []string{"tests/test_helper.bash"},
			want:    each(representatives, suite),
		},
		"a fixture": {
			changed: []string{"tests/fixtures/rabbitmq-pre-tls/docker-compose.yml"},
			want:    each(representatives, suite),
		},
		"a probe": {
			changed: []string{"tests/probes/postgres.sh"},
			want:    each(postgres, suite),
		},
		"the backend comparison": {
			changed: []string{"tests/backends.bats", "tests/inspect-diff.sh"},
			want:    agreements,
		},
		"the workflow": {
			changed: []string{".github/workflows/test.yaml", "tests/matrix/main_test.go"},
			want:    full("redis"),
		},
		"paths no integration test depends on": {
			changed: []string{
				".github/dependabot.yml", ".gitignore", "Dockerfile", "Dockerfile.hub", "LICENSE", "Makefile", "README.md",
				"docs/docs.yaml", "docs/getting-started.md",
				"internal/create_test.go", "internal/render/testdata/container_args.golden", "tests/sdk.bats", "tests/sdk/plugin/main.go",
			},
		},
		"shared code": {
			changed: []string{"internal/create.go"},
			want:    full(loaded.Names()...),
		},
		"a dependency": {
			changed: []string{"go.mod", "go.sum"},
			want:    full(loaded.Names()...),
		},
		"the sdk package": {
			changed: []string{"sdk/sdk.go"},
			want:    full(loaded.Names()...),
		},
		"a test file and the definition it already runs on": {
			changed: []string{"tests/definition/link.bats", "internal/registry/definitions/redis/Dockerfile"},
			want: append(full("redis"), each(slices.DeleteFunc(slices.Clone(representatives), func(name string) bool {
				return name == "redis"
			}), "tests/definition/link.bats")...),
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			selected := newSelector(loaded, func(path string) bool {
				return !strings.Contains(path, "removed")
			})
			for _, changed := range test.changed {
				selected.add(changed)
			}

			got, want := jobs(selected), slices.Clone(test.want)
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("expected\n%s\ngot\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
			}
		})
	}
}

// The workflow skips a job on exactly [], since github fails an empty matrix.
func TestRunWritesEmptyListsWhenNothingIsPicked(t *testing.T) {
	output := bytes.Buffer{}
	if err := run(false, strings.NewReader("README.md\n"), &output); err != nil {
		t.Fatal(err)
	}

	if want := "docker-test=[]\nbackend-agreement=[]\n"; output.String() != want {
		t.Errorf("expected %q, got %q", want, output.String())
	}
}

func TestRunPicksEverythingWhenAskedTo(t *testing.T) {
	output := bytes.Buffer{}
	if err := run(true, strings.NewReader(""), &output); err != nil {
		t.Fatal(err)
	}

	for _, name := range load(t).Names() {
		for _, backend := range backends {
			if want := `{"definition":"` + name + `","backend":"` + backend + `","tests":"tests/definition"}`; !strings.Contains(output.String(), want) {
				t.Errorf("expected %s to be picked", want)
			}
		}
	}
}
