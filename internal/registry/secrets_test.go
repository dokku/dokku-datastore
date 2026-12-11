package registry

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// the templates a definition renders a password or a key from
var secretTemplates = []string{".Secret.", ".Password", ".NewSecret"}

// A command's argv is readable by every user on the host, through the process
// list of the container it runs in, where its environment is readable only by
// its owner. So no definition renders a secret into an argv: a command is
// handed one in its environment, and the tool is given it from there.
func TestNoCommandLineCarriesASecret(t *testing.T) {
	entries, err := os.ReadDir("definitions")
	if err != nil {
		t.Fatalf("unable to read the definitions: %s", err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		t.Run(entry.Name(), func(t *testing.T) {
			contents, err := os.ReadFile(filepath.Join("definitions", entry.Name(), "docker-compose.yml"))
			if err != nil {
				t.Fatalf("unable to read the compose file: %s", err)
			}

			var document yaml.Node
			if err := yaml.Unmarshal(contents, &document); err != nil {
				t.Fatalf("unable to parse the compose file: %s", err)
			}

			for _, found := range argvSecrets(&document, "", false) {
				t.Errorf("expected no secret on the command line, got one at %s", found)
			}
		})
	}
}

// argvSecrets walks a compose file for the lists a container or a command is
// run with, and names each one an element of which renders a secret
func argvSecrets(node *yaml.Node, path string, argv bool) []string {
	found := []string{}
	switch node.Kind {
	case yaml.DocumentNode:
		for _, child := range node.Content {
			found = append(found, argvSecrets(child, path, false)...)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i].Value
			found = append(found, argvSecrets(node.Content[i+1], path+"."+key, key == "exec" || key == "entrypoint" || key == "command")...)
		}
	case yaml.SequenceNode:
		for _, child := range node.Content {
			if argv && child.Kind == yaml.ScalarNode && containsSecretTemplate(child.Value) {
				found = append(found, path)
				continue
			}

			found = append(found, argvSecrets(child, path, false)...)
		}
	case yaml.ScalarNode:
		if argv && containsSecretTemplate(node.Value) {
			found = append(found, path)
		}
	}

	return found
}

func containsSecretTemplate(value string) bool {
	for _, template := range secretTemplates {
		if strings.Contains(value, template) {
			return true
		}
	}

	return false
}

// a variable holding a password, given as the value of a flag. A shell expands
// it into the argv of the tool it runs, so the password shows in the process
// list as surely as one rendered there
var passwordFlag = regexp.MustCompile(`(^|[\s(])(-p|-a|--password|--passwd|--pass|--auth|--user-command-password)[ =]+["']?\$\{?[A-Za-z_]*(?i:pass|secret|token)`)

// handsPasswordToAFlag reports whether a line of a script gives a password as
// the value of a flag, other than in a comment or to the helper that writes it
// to an argument file
func handsPasswordToAFlag(line string) bool {
	if strings.HasPrefix(strings.TrimSpace(line), "#") {
		return false
	}

	for _, match := range passwordFlag.FindAllStringIndex(line, -1) {
		if !strings.HasSuffix(strings.TrimSpace(line[:match[0]+1]), "argument") {
			return true
		}
	}

	return false
}

// The scripts a definition runs, inline in its compose file and in its rootfs,
// hand a password to a tool some other way than as the value of a flag: in its
// environment, on its stdin, or in a file. A helper that writes such a flag to a
// file the tool reads its arguments from is not running the tool.
func TestNoScriptHandsAPasswordToAFlag(t *testing.T) {
	err := filepath.WalkDir("definitions", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Name() == "Dockerfile" {
			return err
		}

		contents, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		for number, line := range strings.Split(string(contents), "\n") {
			if handsPasswordToAFlag(line) {
				t.Errorf("expected no password given as a flag, got %s:%d: %s", path, number+1, strings.TrimSpace(line))
			}
		}

		return nil
	})
	if err != nil {
		t.Fatalf("unable to read the definitions: %s", err)
	}
}

// The check finds the shapes it is there to find, so that the test above
// passing means something.
func TestPasswordFlagFindsAPasswordGivenAsAFlag(t *testing.T) {
	tests := []struct {
		line    string
		matches bool
	}{
		{line: `mongosh -u admin -p "$ROOT_PASSWORD" admin`, matches: true},
		{line: `"$client" --user=admin -p "$OMNISCI_ROOT_PASSWORD" -q`, matches: true},
		{line: `--user "$ARTEMIS_USER" --password "$ARTEMIS_PASSWORD" --silent`, matches: true},
		{line: `clickhouse client --password=$DOKKU_CLICKHOUSE_PASSWORD`, matches: true},
		{line: `redis-cli -a "${REDIS_PASSWORD}" ping`, matches: true},
		{line: `3<<<"$(argument --password "$ARTEMIS_PASSWORD")"`, matches: false},
		{line: `PGPASSWORD="$ROOT_PASSWORD" psql -U postgres`, matches: false},
		{line: `printf '%s' "$NEW_PASSWORD" | rabbitmqctl -q add_user "$1"`, matches: false},
		{line: `--user "$DOKKU_ARTEMIS_USER" @/dev/fd/3`, matches: false},
		{line: `pg_dump -p "$PG_PORT"`, matches: false},
		{line: `  # mongosh -p "$ROOT_PASSWORD" is not used`, matches: false},
	}

	for _, test := range tests {
		if actual := handsPasswordToAFlag(test.line); actual != test.matches {
			t.Errorf("expected %q to match %t, got %t", test.line, test.matches, actual)
		}
	}
}
