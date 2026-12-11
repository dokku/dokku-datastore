package registry

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// dependabotConfig is the part of .github/dependabot.yml these tests read.
type dependabotConfig struct {
	Updates []dependabotUpdate `yaml:"updates"`
}

// dependabotUpdate is one entry of the updates list, which watches either a
// single directory or several bumped together.
type dependabotUpdate struct {
	PackageEcosystem string   `yaml:"package-ecosystem"`
	Directory        string   `yaml:"directory"`
	Directories      []string `yaml:"directories"`
	Ignore           []struct {
		DependencyName string   `yaml:"dependency-name"`
		UpdateTypes    []string `yaml:"update-types"`
	} `yaml:"ignore"`
}

// watched lists every directory an entry watches, however it names them.
func (update dependabotUpdate) watched() []string {
	if update.Directory == "" {
		return update.Directories
	}

	return append([]string{update.Directory}, update.Directories...)
}

// definitionsDirectory is where dependabot finds the definitions, as it names
// the directory: from the repository root.
const definitionsDirectory = "/internal/registry/definitions/"

func loadDependabot(t *testing.T) dependabotConfig {
	t.Helper()

	contents, err := os.ReadFile(filepath.Join("..", "..", ".github", "dependabot.yml"))
	if err != nil {
		t.Fatalf("unable to read dependabot.yml: %s", err)
	}

	config := dependabotConfig{}
	if err := yaml.Unmarshal(contents, &config); err != nil {
		t.Fatalf("unable to parse dependabot.yml: %s", err)
	}

	return config
}

// Dependabot is configured one definition at a time, because a definition split
// by major version has to say which majors it accepts, and that cannot be said
// for a glob. So a definition missing from the list is one nothing watches, and
// a listed directory that no longer exists is an entry that fails every run.
func TestEveryDefinitionIsWatchedByDependabot(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	watched := []string{}
	for _, update := range loadDependabot(t).Updates {
		if update.PackageEcosystem != "docker" {
			continue
		}

		for _, directory := range update.watched() {
			name, found := strings.CutPrefix(directory, definitionsDirectory)
			if !found {
				continue
			}

			watched = append(watched, name)
			if _, ok := loaded.Definition(name); !ok {
				t.Errorf("dependabot watches %s, which is not a definition", directory)
			}
		}
	}

	for _, name := range loaded.Names() {
		if !slices.Contains(watched, name) {
			t.Errorf("%s is not watched by dependabot", name)
		}
	}
}

// An older major exists to keep the services created on it running what they
// were created with, so dependabot must never move it onto the next one.
//
// How that is held depends on how the image writes its tags. Where the major
// leads the tag, as 17.11 and 17-3.5 do, dependabot reads it as the semver
// major and an ignore of semver-major updates holds it. Where the major is a
// suffix, as 0.8.6-pg17 is, or a prefix written as a word, as pg17-1.2.0 is,
// dependabot only ever moves a tag to one with the same suffix or prefix, and
// nothing more is needed - an ignore there would stop a major of the image's
// own, which is not one of postgres's.
func TestAnOlderVariantIsHeldInsideItsMajorByDependabot(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	ignoresMajors := map[string]string{}
	for _, update := range loadDependabot(t).Updates {
		for _, directory := range update.watched() {
			name, found := strings.CutPrefix(directory, definitionsDirectory)
			if !found {
				continue
			}

			for _, ignore := range update.Ignore {
				if slices.Contains(ignore.UpdateTypes, "version-update:semver-major") {
					ignoresMajors[name] = ignore.DependencyName
				}
			}
		}
	}

	checked := 0
	for _, plugin := range loaded.Plugins() {
		byFlavor := map[string][]string{}
		for _, name := range loaded.NamesFor(plugin) {
			flavor := parseVariant(name).flavor
			byFlavor[flavor] = append(byFlavor[flavor], name)
		}

		for _, names := range byFlavor {
			if len(names) < 2 {
				continue
			}

			// sorted oldest first, so everything but the last is an older variant
			for _, name := range names[:len(names)-1] {
				checked++
				t.Run(name, func(t *testing.T) {
					found, _ := loaded.Definition(name)
					if majorBesideVersion(found.DefaultImageVersion, parseVariant(name)) {
						if _, ignored := ignoresMajors[name]; ignored {
							t.Errorf("carries its major beside the version in %s, so ignoring semver-major updates would only stop the image's own majors",
								found.DefaultImageVersion)
						}
						return
					}

					if ignored := ignoresMajors[name]; ignored != found.DefaultImage {
						t.Errorf("expected dependabot to ignore semver-major updates of %s, got %q",
							found.DefaultImage, ignored)
					}
				})
			}
		}
	}

	if checked == 0 {
		t.Error("expected at least one older variant to check")
	}
}

// majorBesideVersion reports whether a tag carries a definition's major as a
// part of its own beside the version, after it the way 0.8.6-pg17 does or
// before it the way pg17-1.2.0 does, rather than as the version's leading
// number. Dependabot reads such a part as the tag's suffix or prefix, which it
// never changes.
func majorBesideVersion(imageVersion string, found variant) bool {
	if found.prefix == "" {
		return false
	}

	parts := strings.Split(imageVersion, "-")
	return len(parts) > 1 && slices.Contains(parts, found.prefix+strconv.Itoa(found.major))
}

// A major written as a word beside the version is one dependabot never changes,
// whichever side of the version it is on, and a tag that leads with the major as
// a number is not.
func TestMajorBesideVersion(t *testing.T) {
	tests := []struct {
		version  string
		name     string
		expected bool
	}{
		{version: "0.8.6-pg17", name: "postgres-pgvector-pg17", expected: true},
		{version: "0.8.6-pg17-trixie", name: "postgres-pgvector-pg17", expected: true},
		{version: "pg17-1.2.0", name: "documentdb-pg17", expected: true},
		{version: "17-3.5", name: "postgres-postgis-pg17", expected: false},
		{version: "17.11", name: "postgres-17", expected: false},
		// a tag that is nothing but the major has no version to hold beside
		{version: "pg17", name: "postgres-pgvector-pg17", expected: false},
		{version: "pg18-1.2.0", name: "documentdb-pg17", expected: false},
	}

	for _, test := range tests {
		t.Run(test.name+":"+test.version, func(t *testing.T) {
			if actual := majorBesideVersion(test.version, parseVariant(test.name)); actual != test.expected {
				t.Errorf("expected %t, got %t", test.expected, actual)
			}
		})
	}
}
