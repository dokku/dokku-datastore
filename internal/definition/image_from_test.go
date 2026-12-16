package definition

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestParseRejectsAMisplacedImageFrom(t *testing.T) {
	tests := []struct {
		name     string
		compose  string
		expected string
	}{
		{
			name:     "an image and a definition to take one from",
			compose:  validCompose + "  commands:\n    export:\n      mode: sidecar\n      image: other:1.0\n      image_from: other\n      exec: [dump]\n",
			expected: `command "export" names both an image and a definition to take its image from`,
		},
		{
			// exec'd into the running service, which has the only image it runs in
			name:     "a command run in the service",
			compose:  validCompose + "  commands:\n    export:\n      image_from: other\n      exec: [dump]\n",
			expected: `command "export" cannot take its image from "other"`,
		},
		{
			// started in the service's own image, whatever the command names
			name:     "an offline command",
			compose:  validCompose + "  commands:\n    export:\n      mode: offline\n      image_from: other\n      exec: [dump]\n",
			expected: `command "export" cannot take its image from "other"`,
		},
		{
			name:     "a command run on the host",
			compose:  validCompose + "  custom_commands:\n    thing-expose:\n      description: expose thing\n      mode: host\n      image_from: other\n      exec: [thing-expose]\n",
			expected: `command "thing-expose" cannot take its image from "other"`,
		},
		{
			// run as the verbs are, so in the service unless it is a sidecar
			name:     "a post_create hook run in the service",
			compose:  validCompose + "  hooks:\n    post_create:\n      image_from: other\n      exec: [setup]\n",
			expected: `command "hooks.post_create" cannot take its image from "other"`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := parseCompose(t, test.compose)
			if err == nil {
				t.Fatal("expected an error")
			}

			if !strings.Contains(err.Error(), test.expected) {
				t.Errorf("expected an error mentioning %q, got: %s", test.expected, err)
			}
		})
	}
}

// image_from is accepted wherever a command chooses its own image, and left
// for the registry to resolve: Parse alone knows no other definition.
func TestParseAcceptsImageFromWhereAnImageIsUsed(t *testing.T) {
	tests := map[string]string{
		"a sidecar":                validCompose + "  commands:\n    export:\n      mode: sidecar\n      image_from: other\n      exec: [dump]\n",
		"the pre_create hook":      validCompose + "  hooks:\n    pre_create:\n      image_from: other\n      exec: [setup]\n",
		"a sidecar post_create":    validCompose + "  hooks:\n    post_create:\n      mode: sidecar\n      image_from: other\n      exec: [setup]\n",
		"an upgrade step":          strings.Replace(migratingCompose, "        image: thing-upgrade:1-to-2\n", "        image_from: other\n", 1),
		"an upgrade check":         migratingCompose + "    requires:\n      exec: [versions]\n    check:\n      stdin: true\n      image_from: other\n      exec: [compare]\n",
		"an every-database export": validCompose + "  commands:\n    export:\n      exec: [dump]\n      all_databases:\n        mode: sidecar\n        image_from: other\n        exec: [dump-all]\n    import:\n      stdin: true\n      exec: [load]\n      all_databases:\n        stdin: true\n        exec: [load-all]\n",
	}

	for name, compose := range tests {
		t.Run(name, func(t *testing.T) {
			parsed, err := parseCompose(t, compose)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			if sources := parsed.ImageSources(); !slices.Equal(sources, []string{"other"}) {
				t.Errorf("expected the image to be taken from other, got %v", sources)
			}
		})
	}
}

func TestResolveImages(t *testing.T) {
	compose := strings.Replace(migratingCompose, "        image: thing-upgrade:1-to-2\n", "        image_from: upgrader\n", 1)
	compose = strings.Replace(compose, "    export:\n      exec: [dump]\n", "    export:\n      exec: [dump]\n      all_databases:\n        mode: sidecar\n        image_from: other\n        exec: [dump-all]\n", 1)
	compose = strings.Replace(compose, "      exec: [restore]\n", "      exec: [restore]\n      all_databases:\n        stdin: true\n        exec: [load-all]\n", 1)
	compose = strings.Replace(compose, "x-dokku:\n", "x-dokku:\n  hooks:\n    pre_create:\n      image_from: other\n      exec: [setup]\n", 1)
	compose += "    requires:\n      exec: [versions]\n    check:\n      stdin: true\n      image_from: upgrader\n      exec: [compare]\n"

	parsed, err := parseCompose(t, compose)
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	if sources := parsed.ImageSources(); !slices.Equal(sources, []string{"other", "upgrader"}) {
		t.Errorf("expected images taken from other and upgrader, got %v", sources)
	}

	known := map[string]Definition{
		"other":    {Name: "other", DefaultImage: "other", DefaultImageVersion: "2.1"},
		"upgrader": {Name: "upgrader", DefaultImage: "registry.example.com:5000/upgrade", DefaultImageVersion: "1-to-2"},
	}
	lookup := func(name string) (Definition, bool) {
		found, ok := known[name]
		return found, ok
	}

	if err := parsed.ResolveImages(lookup); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	tests := []struct {
		name    string
		command *Command
		image   string
		from    string
	}{
		{name: "pre_create hook", command: parsed.Dokku.Hooks.PreCreate, image: "other:2.1", from: "other"},
		{name: "every-database export", command: parsed.Dokku.Commands["export"].AllDatabases, image: "other:2.1", from: "other"},
		{name: "upgrade step", command: new(parsed.Dokku.Upgrade.From["thing-1"]), image: "registry.example.com:5000/upgrade:1-to-2", from: "upgrader"},
		{name: "upgrade check", command: parsed.Dokku.Upgrade.Check, image: "registry.example.com:5000/upgrade:1-to-2", from: "upgrader"},
		// left alone, since it names neither
		{name: "export", command: new(parsed.Dokku.Commands["export"]), image: ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.command.Image != test.image {
				t.Errorf("expected image %q, got %q", test.image, test.command.Image)
			}

			if test.command.ImageFrom != test.from {
				t.Errorf("expected image_from kept as %q, got %q", test.from, test.command.ImageFrom)
			}
		})
	}
}

func TestResolveImagesRefuses(t *testing.T) {
	tests := []struct {
		name     string
		from     string
		expected string
	}{
		{name: "a definition that does not exist", from: "missing", expected: `thing: command "export" takes its image from "missing", which is not a definition`},
		{name: "its own definition", from: "thing", expected: `thing: command "export" takes its image from its own definition`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			parsed, err := parseCompose(t, validCompose+"  commands:\n    export:\n      mode: sidecar\n      image_from: "+test.from+"\n      exec: [dump]\n")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			err = parsed.ResolveImages(func(name string) (Definition, bool) {
				if name == "thing" {
					return parsed, true
				}

				return Definition{}, false
			})
			if err == nil {
				t.Fatal("expected an error")
			}

			if !strings.Contains(err.Error(), test.expected) {
				t.Errorf("expected an error mentioning %q, got: %s", test.expected, err)
			}
		})
	}
}

// editCommands has to reach every command allCommands names, or a command
// added to one and not the other would keep an image_from nothing resolves.
// Every slot a command can be declared in is filled here, so a slot added to
// allCommands should be added to this definition as well.
func TestEditCommandsReachesEveryCommand(t *testing.T) {
	command := func() *Command {
		return &Command{Exec: []string{"run"}, AllDatabases: &Command{Exec: []string{"run-all"}}}
	}

	every := Definition{
		Name: "thing",
		Dokku: Dokku{
			Hooks: Hooks{PreCreate: command(), PostCreate: command(), Ready: command()},
			Commands: map[string]Command{
				"export": *command(),
				"import": *command(),
			},
			CustomCommands: map[string]Command{"thing-tidy": *command()},
			Triggers:       map[string]Command{"post-deploy": *command()},
			Upgrade: Upgrade{
				Export:   command(),
				Import:   command(),
				Requires: command(),
				Check:    command(),
				From:     map[string]Command{"thing-1": *command()},
			},
			Secrets:       map[string]Secret{"root_password": {Change: command()}},
			ServiceMemory: &ServiceMemory{Change: command()},
			Databases:     &Databases{Create: command(), Destroy: command()},
			Users:         &Users{Create: command(), Destroy: command(), Change: command()},
		},
	}

	edited := []string{}
	err := editCommands(&every, func(name string, command *Command) error {
		edited = append(edited, name)
		command.Image = "edited:" + name
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	named := slices.Sorted(maps.Keys(allCommands(every)))
	slices.Sort(edited)
	if !slices.Equal(edited, named) {
		t.Fatalf("expected editCommands to reach\n%s\ngot\n%s", strings.Join(named, "\n"), strings.Join(edited, "\n"))
	}

	// and what it changed is kept, including in the commands held by value
	for name, command := range allCommands(every) {
		if command.Image != "edited:"+name {
			t.Errorf("expected the edit to %s to be kept, got %q", name, command.Image)
		}
	}
}
