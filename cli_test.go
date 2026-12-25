package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/dokku/dokku-datastore/internal/service"
)

// cliBinary is the binary the cli tests run, built once by TestMain
var cliBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "dokku-datastore-cli")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	cliBinary = filepath.Join(dir, "dokku-datastore")
	build := exec.Command("go", "build", "-ldflags", "-X main.Version=0.0.0-test", "-o", cliBinary, ".")
	build.Stdout = os.Stdout
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.RemoveAll(dir) //nolint:errcheck
		os.Exit(1)
	}

	code := m.Run()
	os.RemoveAll(dir) //nolint:errcheck
	os.Exit(code)
}

// cliResult is what a run of the binary printed and exited with
type cliResult struct {
	stdout string
	stderr string
	code   int
}

// runCLI runs the binary with args and env added to an environment cleared
// of anything that changes its output
func runCLI(t *testing.T, env []string, args ...string) cliResult {
	t.Helper()

	cmd := exec.Command(cliBinary, args...)
	for _, value := range os.Environ() {
		name, _, _ := strings.Cut(value, "=")
		switch name {
		case "NO_COLOR", "FORCE_COLOR", "TERM", "DOKKU_QUIET_OUTPUT", "DOKKU_TRACE", "DEBUG", "DOKKU_DATASTORE_NO_COLOR", "DOKKU_DATASTORE_DEBUG":
			continue
		}
		cmd.Env = append(cmd.Env, value)
	}
	cmd.Env = append(cmd.Env, env...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	code := 0
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatalf("failed to run %v: %v", args, err)
	}

	return cliResult{stdout: stdout.String(), stderr: stderr.String(), code: code}
}

// cliInterface is every command and its flags, as long|short, from before the
// cli framework upgrade. Each must keep working.
var cliInterface = map[string][]string{
	"app-links":                          {"format", "no-color", "quiet", "trace"},
	"backup":                             {"all-databases", "format", "id", "no-color", "quiet", "trace", "use-iam|u"},
	"backup-auth":                        {"format", "id", "no-color", "quiet", "trace"},
	"backup-deauth":                      {"format", "id", "no-color", "quiet", "trace"},
	"backup-logs":                        {"format", "no-color", "quiet", "tail|t", "trace"},
	"backup-schedule":                    {"format", "id", "no-color", "quiet", "trace", "use-iam|u"},
	"backup-schedule-cat":                {"format", "id", "no-color", "quiet", "trace"},
	"backup-set-encryption":              {"format", "id", "no-color", "quiet", "trace"},
	"backup-set-public-key-encryption":   {"format", "id", "no-color", "quiet", "trace"},
	"backup-unschedule":                  {"all", "format", "id", "no-color", "quiet", "trace"},
	"backup-unset-encryption":            {"format", "id", "no-color", "quiet", "trace"},
	"backup-unset-public-key-encryption": {"format", "id", "no-color", "quiet", "trace"},
	"clone":                              {"config-options|c", "custom-env|C", "format", "image-version|I", "image|i", "initial-network|N", "label", "log-driver", "log-opt", "memory|m", "no-color", "password|p", "post-create-network|P", "post-start-network|S", "quiet", "restart", "root-password|r", "service-memory", "shm-size|s", "trace", "volume-target", "volume", "wait-timeout"},
	"connect":                            {"database", "format", "no-color", "quiet", "trace", "user"},
	"create":                             {"backend", "config-options|c", "custom-env|C", "definition", "format", "image-version|I", "image|i", "initial-network|N", "label", "log-driver", "log-opt", "memory|m", "no-color", "password|p", "post-create-network|P", "post-start-network|S", "quiet", "restart", "root-password|r", "service-memory", "shm-size|s", "trace", "volume-target", "volume", "wait-timeout"},
	"create-database":                    {"format", "no-color", "quiet", "trace"},
	"create-user":                        {"format", "no-color", "quiet", "trace"},
	"destroy":                            {"force|f", "format", "no-color", "quiet", "trace"},
	"destroy-database":                   {"force|f", "format", "no-color", "quiet", "trace"},
	"destroy-user":                       {"force|f", "format", "no-color", "quiet", "trace"},
	"enter":                              {"format", "no-color", "quiet", "trace"},
	"exists":                             {"format", "no-color", "quiet", "trace"},
	"export":                             {"all-databases", "database", "file|f", "force", "format", "no-color", "quiet", "trace"},
	"expose":                             {"ambassador-image", "force|f", "format", "no-color", "quiet", "trace"},
	"generate":                           {"format", "no-color", "plugin-dir", "quiet", "trace"},
	"import":                             {"all-databases", "database", "file|f", "format", "no-color", "quiet", "trace"},
	"info":                               {"backend", "backup-access-key-id-fingerprint", "backup-all-databases", "backup-auth-fingerprint", "backup-authenticated", "backup-bucket", "backup-default-region", "backup-encrypted", "backup-encryption-fingerprint", "backup-endpoint-url", "backup-keyserver", "backup-mailto", "backup-object-name", "backup-public-key-id", "backup-schedules", "backup-schedule", "backup-secret-access-key-fingerprint", "backup-signature-version", "backup-storage-class", "backup-timestamp", "backup-use-iam", "config-dir", "config-options", "custom-env", "data-dir", "database-name", "databases", "definition", "dsn", "export-args", "expose-host", "expose-mode", "exposed-dsn", "exposed-ports", "format", "id", "image-version", "image", "import-args", "initial-network", "internal-ip", "labels", "links", "log-driver", "log-opt", "memory", "mounts", "no-color", "password-fingerprint", "port-bind-address", "port-source-range", "post-create-network", "post-start-network", "quiet", "restart-policy", "root-password-fingerprint", "service-memory", "service-root", "service", "shm-size", "status", "trace", "users", "version", "volume-targets", "wait-timeout"},
	"invoke":                             {"format", "no-color", "quiet", "trace"},
	"label":                              {"format", "no-color", "quiet", "trace"},
	"link":                               {"alias|a", "database", "env-var|e", "format", "jdbc|j", "no-color", "no-restart|n", "querystring|q", "quiet", "trace", "user"},
	"link-migrate":                       {"format", "no-color", "quiet", "trace"},
	"linked":                             {"format", "no-color", "quiet", "trace"},
	"links":                              {"format", "no-color", "quiet", "trace"},
	"list":                               {"format", "no-color", "quiet", "trace"},
	"logs":                               {"format", "no-color", "quiet", "tail|t", "trace"},
	"mount":                              {"format", "no-color", "quiet", "replace", "trace", "volume-chown", "volume-options", "volume-readonly", "volume-subpath"},
	"pause":                              {"format", "no-color", "quiet", "trace"},
	"promote":                            {"format", "no-color", "quiet", "trace"},
	"readme":                             {"format", "no-color", "plugin-dir", "quiet", "trace"},
	"reexpose":                           {"ambassador-image", "force|f", "format", "no-color", "quiet", "trace"},
	"reset":                              {"database", "force|f", "format", "no-color", "quiet", "trace"},
	"restart":                            {"ambassador-image", "format", "no-color", "quiet", "trace"},
	"set":                                {"allow-restart", "ambassador-image", "format", "global", "id", "no-color", "no-restart", "quiet", "trace"},
	"set-user-password":                  {"format", "no-color", "no-restart|n", "quiet", "trace"},
	"start":                              {"ambassador-image", "format", "no-color", "quiet", "trace"},
	"stop":                               {"format", "no-color", "quiet", "trace"},
	"trigger":                            {"format", "no-color", "quiet", "trace"},
	"trigger-backup-service-export":      {"format", "no-color", "quiet", "trace"},
	"trigger-backup-service-import":      {"format", "no-color", "quiet", "trace"},
	"trigger-cron-entries":               {"format", "no-color", "quiet", "trace"},
	"trigger-help":                       {"format", "no-color", "quiet", "trace"},
	"trigger-install":                    {"format", "no-color", "quiet", "trace"},
	"trigger-namespace-help":             {"format", "no-color", "quiet", "trace"},
	"trigger-post-app-clone-setup":       {"format", "no-color", "quiet", "trace"},
	"trigger-post-app-rename-setup":      {"format", "no-color", "quiet", "trace"},
	"trigger-post-container-create":      {"format", "no-color", "quiet", "trace"},
	"trigger-pre-build":                  {"format", "no-color", "quiet", "trace"},
	"trigger-pre-delete":                 {"format", "no-color", "quiet", "trace"},
	"trigger-pre-release-builder":        {"format", "no-color", "quiet", "trace"},
	"trigger-pre-restore":                {"format", "no-color", "quiet", "trace"},
	"trigger-pre-start":                  {"format", "no-color", "quiet", "trace"},
	"trigger-service-list":               {"format", "no-color", "quiet", "trace"},
	"unexpose":                           {"force|f", "format", "no-color", "quiet", "trace"},
	"unlabel":                            {"all", "format", "no-color", "quiet", "trace"},
	"unlink":                             {"format", "no-color", "no-restart|n", "quiet", "trace"},
	"unmount":                            {"all", "format", "no-color", "quiet", "trace"},
	"upgrade":                            {"ambassador-image", "config-options|c", "custom-env|C", "definition", "force|f", "format", "image-version|I", "image|i", "initial-network|N", "label", "log-driver", "log-opt", "memory|m", "no-color", "no-migrate", "post-create-network|P", "post-start-network|S", "quiet", "restart-apps|R", "restart", "service-memory", "shm-size|s", "trace", "volume-target", "volume", "wait-timeout"},
	"version":                            {"no-color"},
}

func TestCLIVersionAndHelp(t *testing.T) {
	for _, args := range [][]string{{"--version"}, {"version"}, {"--help"}} {
		if result := runCLI(t, nil, args...); result.code != 0 {
			t.Errorf("[cli] expected %v to exit 0, got %d: %s", args, result.code, result.stderr)
		}
	}
}

func TestCLIKeepsEveryCommandAndFlag(t *testing.T) {
	for name, flags := range cliInterface {
		t.Run(name, func(t *testing.T) {
			result := runCLI(t, nil, name, "--help")
			if result.code != 0 {
				t.Fatalf("[cli] expected %s --help to exit 0, got %d: %s", name, result.code, result.stderr)
			}

			if helped := runCLI(t, nil, "help", name); helped.code != 0 {
				t.Errorf("[cli] expected help %s to exit 0, got %d: %s", name, helped.code, helped.stderr)
			}

			for _, flag := range flags {
				long, short, _ := strings.Cut(flag, "|")
				pattern := `--` + regexp.QuoteMeta(long) + `\b`
				if short != "" {
					pattern = `-` + regexp.QuoteMeta(short) + `, ` + pattern
				}

				if !regexp.MustCompile(pattern).MatchString(result.stdout) {
					t.Errorf("[cli] expected %s --help to show %s, got:\n%s", name, pattern, result.stdout)
				}
			}
		})
	}
}

func TestCLIReportsAMissingServiceNameAsThePluginsDid(t *testing.T) {
	result := runCLI(t, nil, "destroy", "redis")
	if result.code != 1 {
		t.Errorf("[cli] expected exit 1, got %d", result.code)
	}
	if !strings.Contains(result.stderr, "Please specify a valid name for the service") {
		t.Errorf("[cli] expected the bash plugins' message, got: %s", result.stderr)
	}

	result = runCLI(t, nil, "destroy", "redis", "--format", "json")
	if result.code != 1 {
		t.Errorf("[cli] expected exit 1 in json, got %d", result.code)
	}
	if !strings.Contains(result.stderr, `"error":"Please specify a valid name for the service"`) {
		t.Errorf("[cli] expected the message as json, got: %s", result.stderr)
	}
}

func TestCLIUsageErrors(t *testing.T) {
	if result := runCLI(t, nil, "destroy", "redis", "lollipop", "--bogus"); result.code != 2 {
		t.Errorf("[cli] expected an unknown flag to exit 2, got %d", result.code)
	}

	if result := runCLI(t, nil); result.code != 2 {
		t.Errorf("[cli] expected no arguments to exit 2, got %d", result.code)
	}
}

// Every flag a command had is still parsed: each invocation gets past its
// flags and fails on the datastore type instead
func TestCLIParsesEveryFlagAtOnce(t *testing.T) {
	tests := [][]string{
		{"destroy", "nosuchdb", "lollipop", "-f", "--quiet", "--format", "json", "--trace", "--no-color", "--no-input", "--no-pager"},
		{"link", "nosuchdb", "lollipop", "app", "-a", "FOO", "-e", "BAR", "-q", "a=b", "-j", "-n", "--database", "d", "--user", "u", "--quiet", "--no-color", "--format", "text", "--trace"},
		{"set", "nosuchdb", "lollipop", "key", "value", "--quiet", "--trace"},
		{"set", "--global", "nosuchdb", "key", "value"},
		{"export", "nosuchdb", "lollipop", "--quiet", "--", "--extra"},
		{"import", "nosuchdb", "lollipop", "--quiet", "--", "--extra"},
		{"enter", "nosuchdb", "lollipop", "ls", "-la"},
		{"invoke", "nosuchdb", "command", "lollipop", "a", "b"},
		{"trigger", "post-delete", "nosuchdb", "a", "b"},
	}

	for _, args := range tests {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			result := runCLI(t, nil, args...)
			if result.code != 1 {
				t.Errorf("[cli] expected exit 1, got %d: %s", result.code, result.stderr+result.stdout)
			}

			if !strings.Contains(result.stderr+result.stdout, "datastore type nosuchdb is not supported") {
				t.Errorf("[cli] expected the datastore type to be refused, got: %s", result.stderr+result.stdout)
			}
		})
	}
}

func TestCLIQuietHidesHeaders(t *testing.T) {
	env := []string{"DOKKU_LIB_ROOT=" + t.TempDir()}
	if result := runCLI(t, env, "list", "redis"); !strings.Contains(result.stdout+result.stderr, "redis services") {
		t.Fatalf("[cli] expected the list header, got: %s", result.stdout+result.stderr)
	}

	tests := map[string]struct {
		env  []string
		args []string
	}{
		"--quiet":            {args: []string{"list", "redis", "--quiet"}},
		"-q":                 {args: []string{"list", "redis", "-q"}},
		"before the command": {args: []string{"--quiet", "list", "redis"}},
		"from dokku":         {env: []string{"DOKKU_QUIET_OUTPUT=1"}, args: []string{"list", "redis"}},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			result := runCLI(t, append(env, test.env...), test.args...)
			if result.code != 0 {
				t.Fatalf("[cli] expected exit 0, got %d: %s", result.code, result.stderr)
			}

			if strings.Contains(result.stdout+result.stderr, "redis services") {
				t.Errorf("[cli] expected no header, got: %s", result.stdout+result.stderr)
			}
		})
	}
}

func TestCLIColorFollowsTheFramework(t *testing.T) {
	for _, name := range []string{"destroy", "link"} {
		args := []string{name, "nosuchdb", "lollipop", "app"}
		if name == "destroy" {
			args = args[:3]
		}

		if result := runCLI(t, []string{"FORCE_COLOR=1"}, args...); !strings.Contains(result.stderr, "\x1b[") {
			t.Errorf("[cli] expected %s to color its error under FORCE_COLOR, got: %q", name, result.stderr)
		}

		if result := runCLI(t, []string{"FORCE_COLOR=1"}, append(args, "--no-color")...); strings.Contains(result.stderr, "\x1b[") {
			t.Errorf("[cli] expected %s --no-color to print no color, got: %q", name, result.stderr)
		}

		if result := runCLI(t, []string{"FORCE_COLOR=1", "NO_COLOR=1"}, args...); strings.Contains(result.stderr, "\x1b[") {
			t.Errorf("[cli] expected %s under NO_COLOR to print no color, got: %q", name, result.stderr)
		}
	}
}

// Every command and flag the binary has is in the command reference, which is
// written by hand and so would otherwise fall behind
func TestCommandReferenceDocumentsEveryCommandAndFlag(t *testing.T) {
	contents, err := os.ReadFile(filepath.Join("docs", "command-reference.md"))
	if err != nil {
		t.Fatal(err)
	}

	// each command has a section of its own, and the flags every command takes
	// have one they share
	sections := map[string]string{}
	for _, section := range regexp.MustCompile(`(?m)^#{2,3} `).Split(string(contents), -1) {
		heading, body, _ := strings.Cut(section, "\n")
		sections[heading] = body
	}

	shared, ok := sections["Flags every command takes"]
	if !ok {
		t.Fatal("[docs] expected a section on the flags every command takes")
	}

	help := runCLI(t, nil, "--help")
	_, listing, _ := strings.Cut(help.stdout, "COMMANDS\n")
	listing, _, _ = strings.Cut(listing, "\n\n")
	commands := regexp.MustCompile(`(?m)^  ([a-z][a-z-]*)`).FindAllStringSubmatch(listing, -1)
	if len(commands) < len(cliInterface) {
		t.Fatalf("[docs] expected at least %d commands in --help, got %d", len(cliInterface), len(commands))
	}

	flagPattern := regexp.MustCompile(`(?m)^ +(?:-[a-zA-Z], )?(--[a-z][a-z-]*)`)
	for _, command := range commands {
		name := command[1]
		section, ok := sections[name]
		if !ok {
			t.Errorf("[docs] docs/command-reference.md has no section for %s", name)
			continue
		}

		_, options, _ := strings.Cut(runCLI(t, nil, name, "--help").stdout, "OPTIONS\n")
		flags := flagPattern.FindAllStringSubmatch(options, -1)
		if len(flags) == 0 {
			t.Errorf("[docs] expected %s --help to list flags", name)
		}

		for _, flag := range flags {
			documented := regexp.MustCompile("`" + regexp.QuoteMeta(flag[1]) + "[` ]")
			if !documented.MatchString(section) && !documented.MatchString(shared) {
				t.Errorf("[docs] docs/command-reference.md does not document %s %s", name, flag[1])
			}
		}
	}
}

// Every datastore's readme renders with the commands the binary really has. A
// definition's own sections are templates only the readme renders, so nothing
// else says when one names a field that does not exist.
func TestReadmeRendersForEveryDatastore(t *testing.T) {
	for name := range service.Datastores {
		t.Run(name, func(t *testing.T) {
			result := runCLI(t, nil, "readme", name, "--plugin-dir", t.TempDir())
			if result.code != 0 {
				t.Fatalf("[readme] expected exit code 0, got %d: %s", result.code, result.stderr)
			}

			for _, unexpected := range []string{"{{", "<no value>"} {
				if strings.Contains(result.stdout, unexpected) {
					t.Errorf("[readme] expected no %q in the readme", unexpected)
				}
			}

			// supported or not, every readme says whether apps can share a service
			if count := strings.Count(result.stdout, "\n### Sharing a single container between several apps\n"); count != 1 {
				t.Errorf("[readme] expected one section on sharing a container, got %d", count)
			}
		})
	}
}
