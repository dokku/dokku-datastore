package registry

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"testing"

	"github.com/dokku/dokku-datastore/internal/definition"
	"github.com/dokku/dokku-datastore/internal/hostenv"
	"gopkg.in/yaml.v3"
	"strings"
)

// TestEveryEmbeddedDefinitionLoads is the check that stops a broken definition
// reaching a release. It runs on every pull request, needs no docker, and is the
// reason a definition can be added with confidence.
func TestEveryEmbeddedDefinitionLoads(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("an embedded definition does not load: %s", err)
	}

	if len(loaded.Names()) == 0 {
		t.Fatal("expected at least one embedded definition")
	}

	for _, name := range loaded.Names() {
		t.Run(name, func(t *testing.T) {
			parsed, ok := loaded.Definition(name)
			if !ok {
				t.Fatalf("%s is listed but does not resolve", name)
			}

			if _, _, _, err := definition.ImageFromDockerfile(parsed.Dockerfile); err != nil {
				t.Errorf("the dockerfile does not pin an image: %s", err)
			}

			if _, ok := parsed.PrimaryPort(); !ok && len(parsed.Service.Ports) > 0 {
				t.Error("expected a primary port")
			}
		})
	}
}

func TestRedisDefinition(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load: %s", err)
	}

	redis, ok := loaded.Definition("redis")
	if !ok {
		t.Fatal("expected an embedded redis definition")
	}

	tests := []struct {
		name     string
		actual   string
		expected string
	}{
		{name: "plugin", actual: redis.Dokku.Plugin, expected: "redis"},
		{name: "title", actual: redis.Dokku.Title, expected: "Redis"},
		{name: "scheme", actual: redis.Dokku.Scheme, expected: "redis"},
		{name: "alias", actual: redis.Dokku.Alias, expected: "REDIS"},
		{name: "alt alias", actual: redis.Dokku.AltAlias, expected: "DOKKU_REDIS"},
		{name: "variable", actual: redis.Dokku.Variable, expected: "REDIS"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.actual != test.expected {
				t.Errorf("expected %q, got %q", test.expected, test.actual)
			}
		})
	}

	port, ok := redis.PortFor("native")
	if !ok || port.Target != 6379 {
		t.Errorf("expected a native port on 6379, got %+v", port)
	}
}

// Valkey is a datastore of its own rather than a flavor of redis, so a linked app
// is told so in both the url and the variable holding it.
func TestValkeyDefinition(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load: %s", err)
	}

	valkey, ok := loaded.Definition("valkey")
	if !ok {
		t.Fatal("expected an embedded valkey definition")
	}

	tests := []struct {
		name     string
		actual   string
		expected string
	}{
		{name: "plugin", actual: valkey.Dokku.Plugin, expected: "valkey"},
		{name: "title", actual: valkey.Dokku.Title, expected: "Valkey"},
		{name: "scheme", actual: valkey.Dokku.Scheme, expected: "valkey"},
		{name: "alias", actual: valkey.Dokku.Alias, expected: "VALKEY"},
		{name: "alt alias", actual: valkey.Dokku.AltAlias, expected: "DOKKU_VALKEY"},
		{name: "variable", actual: valkey.Dokku.Variable, expected: "VALKEY"},
		{name: "image", actual: valkey.DefaultImage, expected: "valkey/valkey"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.actual != test.expected {
				t.Errorf("expected %q, got %q", test.expected, test.actual)
			}
		})
	}

	port, ok := valkey.PortFor("native")
	if !ok || port.Target != 6379 {
		t.Errorf("expected a native port on 6379, got %+v", port)
	}
}

func TestLookupAndPlugins(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load: %s", err)
	}

	if _, err := loaded.For("redis", "8.8.0"); err != nil {
		t.Errorf("unexpected error: %s", err)
	}

	if _, err := loaded.For("nonsense", ""); err == nil {
		t.Error("expected an unknown datastore type to be an error")
	}

	found := false
	for _, plugin := range loaded.Plugins() {
		if plugin == "redis" {
			found = true
		}
	}

	if !found {
		t.Errorf("expected redis among the plugins, got %v", loaded.Plugins())
	}
}

// TestPluginOverrideWins covers the layer a plugin checkout supplies. It is worth
// a real test because the resolution is whole-definition rather than per-file: a
// half merged definition is a container nobody wrote down.
func TestPluginOverrideWins(t *testing.T) {
	pluginDir := t.TempDir()
	definitionDir := filepath.Join(pluginDir, "datastore", "redis")
	if err := os.MkdirAll(definitionDir, 0755); err != nil {
		t.Fatalf("unable to create the override directory: %s", err)
	}

	compose := `
services:
  redis:
    image: "{{ .Image }}:{{ .ImageVersion }}"
    volumes:
      - type: bind
        source: "{{ .HostRoot }}/data"
        target: /data
    ports:
      - name: native
        target: 6379
        primary: true
x-dokku:
  plugin: redis
  title: Valkey
  scheme: redis
  alias: REDIS
  dsn: "{{ .Scheme }}://{{ .Host }}:{{ .Port.native }}"
  wait: native
`
	write := func(name string, contents string) {
		if err := os.WriteFile(filepath.Join(definitionDir, name), []byte(contents), 0644); err != nil {
			t.Fatalf("unable to write %s: %s", name, err)
		}
	}
	write("docker-compose.yml", compose)
	write("Dockerfile", "ARG IMAGE=valkey/valkey:9.0.0\nFROM ${IMAGE}\n")

	loaded, err := Load(LoadInput{PluginDir: pluginDir})
	if err != nil {
		t.Fatalf("unable to load with an override: %s", err)
	}

	redis, ok := loaded.Definition("redis")
	if !ok {
		t.Fatal("expected redis to resolve")
	}

	if redis.Dokku.Title != "Valkey" {
		t.Errorf("expected the plugin's definition to win, got title %q", redis.Dokku.Title)
	}

	// the override replaces the embedded definition rather than joining it
	if len(redis.Service.Command) != 0 {
		t.Errorf("expected the embedded command to be gone, got %v", redis.Service.Command)
	}
}

func TestPluginWithoutOverridesFallsBack(t *testing.T) {
	loaded, err := Load(LoadInput{PluginDir: t.TempDir()})
	if err != nil {
		t.Fatalf("unable to load: %s", err)
	}

	redis, ok := loaded.Definition("redis")
	if !ok || redis.Dokku.Title != "Redis" {
		t.Error("expected the embedded definition when a plugin supplies no override")
	}
}

func TestMalformedOverrideIsAnError(t *testing.T) {
	pluginDir := t.TempDir()
	definitionDir := filepath.Join(pluginDir, "datastore", "redis")
	if err := os.MkdirAll(definitionDir, 0755); err != nil {
		t.Fatalf("unable to create the override directory: %s", err)
	}

	if err := os.WriteFile(filepath.Join(definitionDir, "docker-compose.yml"), []byte("services: {}\n"), 0644); err != nil {
		t.Fatalf("unable to write the override: %s", err)
	}

	if err := os.WriteFile(filepath.Join(definitionDir, "Dockerfile"), []byte("FROM redis\n"), 0644); err != nil {
		t.Fatalf("unable to write the dockerfile: %s", err)
	}

	// falling back would quietly run something other than what the operator
	// asked for, so a broken override has to be loud
	if _, err := Load(LoadInput{PluginDir: pluginDir}); err == nil {
		t.Error("expected a malformed override to be an error rather than a fall back")
	}
}

func TestMajorVersion(t *testing.T) {
	tests := []struct {
		version  string
		expected string
	}{
		{version: "18.4", expected: "18"},
		{version: "8.8.0", expected: "8"},
		{version: "v1.45.0", expected: "1"},
		{version: "latest", expected: ""},
		{version: "", expected: ""},
	}

	for _, test := range tests {
		t.Run(test.version, func(t *testing.T) {
			if actual := majorVersion(test.version); actual != test.expected {
				t.Errorf("expected %q, got %q", test.expected, actual)
			}
		})
	}
}

func TestOverrideReadsBinAndRootfsAsTrees(t *testing.T) {
	pluginDir := t.TempDir()
	definitionDir := filepath.Join(pluginDir, "datastore", "redis")

	write := func(name string, contents string) {
		t.Helper()

		full := filepath.Join(definitionDir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("unable to create the directory for %s: %s", name, err)
		}

		if err := os.WriteFile(full, []byte(contents), 0644); err != nil {
			t.Fatalf("unable to write %s: %s", name, err)
		}
	}

	write("docker-compose.yml", `
services:
  redis:
    image: "{{ .Image }}:{{ .ImageVersion }}"
    volumes:
      - type: bind
        source: "{{ .HostRoot }}/data"
        target: /data
    ports:
      - name: native
        target: 6379
        primary: true
x-dokku:
  plugin: redis
  title: Redis
  scheme: redis
  alias: REDIS
  dsn: "{{ .Scheme }}://{{ .Host }}:{{ .Port.native }}"
  wait: native
`)
	write("Dockerfile", "ARG IMAGE=redis:8.8.0\nFROM ${IMAGE}\nCOPY rootfs/ /\n")
	write("bin/pre-create", "#!/usr/bin/env bash\n")
	// rootfs is a tree, not a flat list, so a walk is what lets a definition
	// place a file anywhere in the image
	write("rootfs/usr/local/bin/dokku-redis-export", "#!/usr/bin/env bash\n")

	loaded, err := Load(LoadInput{PluginDir: pluginDir})
	if err != nil {
		t.Fatalf("unable to load with an override: %s", err)
	}

	redis, ok := loaded.Definition("redis")
	if !ok {
		t.Fatal("expected redis to resolve")
	}

	if _, ok := redis.Scripts["pre-create"]; !ok {
		t.Errorf("expected bin/pre-create, got %v", keys(redis.Scripts))
	}

	if _, ok := redis.Rootfs["usr/local/bin/dokku-redis-export"]; !ok {
		t.Errorf("expected the nested rootfs file, got %v", keys(redis.Rootfs))
	}

	// a Dockerfile that copies a payload in is a real build, unlike the
	// eighteen that only declare a base
	if !redis.Builds {
		t.Error("expected a definition copying a payload in to build")
	}

	if redis.DefaultImage != "redis" || redis.DefaultImageVersion != "8.8.0" {
		t.Errorf("expected redis:8.8.0, got %s:%s", redis.DefaultImage, redis.DefaultImageVersion)
	}
}

func keys(files map[string][]byte) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}

	sort.Strings(names)
	return names
}

// What a datastore cannot do is derived from what it declares, so the list the
// bash plugin maintained by hand is worth checking against once: memcached is a
// cache, so it has nothing to dump and nothing built on dumping.
func TestMemcachedImplementsOnlyWhatItCan(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	memcached, ok := loaded.Definition("memcached")
	if !ok {
		t.Fatal("expected a memcached definition")
	}

	for _, subcommand := range []string{
		"backup", "backup-auth", "backup-deauth", "backup-logs", "backup-schedule",
		"backup-schedule-cat", "backup-set-encryption", "backup-unschedule",
		"backup-unset-encryption", "clone", "export", "import",
	} {
		if memcached.Implements(subcommand) {
			t.Errorf("expected memcached not to implement %s", subcommand)
		}
	}

	if !memcached.Implements("connect") {
		t.Error("expected memcached to implement connect")
	}

	// no credentials and nothing on disk, which is what makes it the simplest
	// definition there is
	if len(memcached.Dokku.Secrets) != 0 {
		t.Errorf("expected no secrets, got %v", memcached.Dokku.Secrets)
	}

	if len(memcached.Service.Volumes) != 0 {
		t.Errorf("expected no volumes, got %v", memcached.Service.Volumes)
	}
}

// Couchdb's sidecar image is one dokku already ships, so it is pinned in two
// places: here and in the tool. An image a command names is now fetched when the
// command runs, so this is no longer what stands between a service and an image
// nothing ever pulled; it is what keeps couchdb from adding a fifth image to
// every host that installs it.
func TestCouchdbSidecarImageIsOnePluginShips(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	couchdb, ok := loaded.Definition("couchdb")
	if !ok {
		t.Fatal("expected a couchdb definition")
	}

	commands := map[string]definition.Command{
		"export":               couchdb.Dokku.Commands["export"],
		"export.all_databases": *couchdb.Dokku.Commands["export"].AllDatabases,
		"import":               couchdb.Dokku.Commands["import"],
		"import.all_databases": *couchdb.Dokku.Commands["import"].AllDatabases,
		"reset":                couchdb.Dokku.Commands["reset"],
		"hooks.post_create":    *couchdb.Dokku.Hooks.PostCreate,
	}

	for name, command := range commands {
		if command.Image != hostenv.S3BackupImage {
			t.Errorf("%s runs in %q, which is not the image the plugin pulls (%q)", name, command.Image, hostenv.S3BackupImage)
		}
	}
}

// Qdrant's image ships no client, so its data is exported, imported and reset
// from the image the plugin ships dumps to s3 with, which every host already
// has, rather than from an image only these commands would pull.
func TestQdrantSidecarImageIsOnePluginShips(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	qdrant, ok := loaded.Definition("qdrant")
	if !ok {
		t.Fatal("expected a qdrant definition")
	}

	for _, name := range []string{"export", "import", "reset"} {
		command, declared := qdrant.Dokku.Commands[name]
		if !declared {
			t.Errorf("expected qdrant to declare %s", name)
			continue
		}

		if command.Image != hostenv.S3BackupImage {
			t.Errorf("%s runs in %q, which is not the image the plugin pulls (%q)", name, command.Image, hostenv.S3BackupImage)
		}
	}
}

// Elasticmq holds its h2 database open, and reading a message through the sqs
// api changes it, so its data is exported, imported and reset with the service
// down, in its own image with the entrypoint cleared, since the entrypoint
// would start the server rather than run the command.
func TestElasticmqDataCommandsRunOffline(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	elasticmq, ok := loaded.Definition("elasticmq")
	if !ok {
		t.Fatal("expected an elasticmq definition")
	}

	for _, name := range []string{"export", "import", "reset"} {
		command, declared := elasticmq.Dokku.Commands[name]
		if !declared {
			t.Errorf("expected elasticmq to declare %s", name)
			continue
		}

		if command.Mode != definition.ModeOffline {
			t.Errorf("expected %s to run offline, got %q", name, command.Mode)
		}

		if command.Entrypoint == nil || *command.Entrypoint != "" {
			t.Errorf("expected %s to clear the image's entrypoint", name)
		}

		if command.Env["DOKKU_ELASTICMQ_DATA"] != "{{ .Target.data }}" {
			t.Errorf("expected %s to be told where the data volume is, got %q", name, command.Env["DOKKU_ELASTICMQ_DATA"])
		}
	}

	if !elasticmq.Dokku.Commands["import"].Stdin {
		t.Error("expected import to read the archive from stdin")
	}

	// the image ships no sqs client, so there is nothing to connect with
	if elasticmq.Implements("connect") {
		t.Error("expected elasticmq not to implement connect")
	}
}

// Elasticmq never checks the credentials a client signs with, so a service has
// no secret, and the url a linked app is handed carries none.
func TestElasticmqHasNoCredentials(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	elasticmq, ok := loaded.Definition("elasticmq")
	if !ok {
		t.Fatal("expected an elasticmq definition")
	}

	if len(elasticmq.Dokku.Secrets) != 0 {
		t.Errorf("expected no secrets, got %v", elasticmq.Dokku.Secrets)
	}

	expected := "{{ .Scheme }}://{{ .Host }}:{{ .Port.native }}"
	if elasticmq.Dokku.DSN != expected {
		t.Errorf("expected the dsn to be %q, got %q", expected, elasticmq.Dokku.DSN)
	}

	if elasticmq.Dokku.Scheme != "http" || elasticmq.Dokku.Alias != "ELASTICMQ" {
		t.Errorf("expected an http url on ELASTICMQ, got %s on %s", elasticmq.Dokku.Scheme, elasticmq.Dokku.Alias)
	}
}

// Etcd's image is distroless, so its auth is turned on, its password changed and
// its data exported, imported and reset from the image the plugin ships dumps to
// s3 with, which every host already has, rather than from an image only these
// commands would pull.
// Gel's image bootstraps the admin account with the password inside a statement
// it hands the server as an argument, which anyone on the host could read, so a
// service is bootstrapped with a statement of its own and given the password
// afterwards, through the admin socket.
func TestGelBootstrapsWithoutItsPassword(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	gel, ok := loaded.Definition("gel-7")
	if !ok {
		t.Fatal("expected a gel-7 definition")
	}

	bootstrap, ok := gel.Service.Environment["GEL_SERVER_BOOTSTRAP_COMMAND"]
	if !ok {
		t.Fatal("expected gel to be bootstrapped with a statement of its own")
	}
	if strings.Contains(bootstrap, "{{") {
		t.Errorf("expected the bootstrap statement to name nothing of the service, got %q", bootstrap)
	}

	for name, value := range gel.Service.Environment {
		if strings.Contains(value, ".Secret") {
			t.Errorf("%s hands the container a secret, which the image would bootstrap with as an argument", name)
		}
	}

	hook := gel.Dokku.Hooks.PostCreate
	if hook == nil {
		t.Fatal("expected gel to give the admin account its password once the server is up")
	}
	if !slices.Equal(hook.Exec, []string{"dokku-gel", "change-password"}) {
		t.Errorf("expected the post_create hook to change the password, got %v", hook.Exec)
	}
	if hook.Env["USER_NAME"] != "admin" || hook.Env["NEW_PASSWORD"] != "{{ .Secret.password }}" {
		t.Errorf("expected the post_create hook to give admin the service password, got %v", hook.Env)
	}
}

// The certificate a gel service is created with names no host, which a client
// checks by default, so the url a linked app is given asks for an encrypted
// connection without checking it, or the app could not connect at all.
func TestGelURLDoesNotVerifyTheCertificate(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	gel, ok := loaded.Definition("gel-7")
	if !ok {
		t.Fatal("expected a gel-7 definition")
	}

	if !strings.HasSuffix(gel.Dokku.DSN, "?tls_security=insecure") {
		t.Errorf("expected the dsn to end in ?tls_security=insecure, got %q", gel.Dokku.DSN)
	}
}

// Gel's data commands reach the server through its admin socket inside the
// service's container, which takes no password, so none of them is handed one.
func TestGelDataCommandsAreHandedNoPassword(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	gel, ok := loaded.Definition("gel-7")
	if !ok {
		t.Fatal("expected a gel-7 definition")
	}

	commands := map[string]*definition.Command{}
	for _, name := range []string{"export", "import", "reset"} {
		command, declared := gel.Dokku.Commands[name]
		if !declared {
			t.Errorf("expected gel to declare %s", name)
			continue
		}
		commands[name] = &command
		if command.AllDatabases != nil {
			commands[name+".all_databases"] = command.AllDatabases
		}
	}
	for _, name := range []string{"export", "import"} {
		if _, declared := commands[name+".all_databases"]; !declared {
			t.Errorf("expected gel to declare %s for every database", name)
		}
	}

	for name, command := range commands {
		if command.Mode != "" && command.Mode != definition.ModeService {
			t.Errorf("%s runs in mode %q rather than in the service's container", name, command.Mode)
		}

		for key, value := range command.Env {
			if strings.Contains(value, ".Secret") || strings.Contains(value, ".Password") {
				t.Errorf("%s is handed a password in %s", name, key)
			}
		}
	}
}

// Neo4j's image hands the password it reads from NEO4J_AUTH or the file
// NEO4J_AUTH_PATH names to neo4j-admin as an argument each time it starts, so
// the container is handed neither, and the start script reads the password
// from a file only it can read, the first time the service starts.
func TestNeo4jIsNeverHandedItsPasswordInTheEnvironment(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	neo4j, ok := loaded.Definition("neo4j")
	if !ok {
		t.Fatal("expected a neo4j definition")
	}

	for name, value := range neo4j.Service.Environment {
		if strings.Contains(value, ".Secret") {
			t.Errorf("%s hands the container a secret, which anyone able to inspect it could read", name)
		}
		if strings.HasPrefix(name, "NEO4J_AUTH") {
			t.Errorf("%s has the image set the password as an argument each time it starts", name)
		}
	}

	if !slices.Equal(neo4j.Service.Command, []string{"dokku-neo4j-start"}) {
		t.Errorf("expected the start script to set the password, got %v", neo4j.Service.Command)
	}
	if neo4j.Service.Entrypoint == nil || *neo4j.Service.Entrypoint != "" {
		t.Error("expected the image's entrypoint to be cleared, or it would run the start script in place of neo4j")
	}

	var auth *definition.ServiceConfig
	for i := range neo4j.Service.Configs {
		if neo4j.Service.Configs[i].Source == "auth" {
			auth = &neo4j.Service.Configs[i]
		}
	}
	if auth == nil {
		t.Fatal("expected the password to be seeded into a file")
	}
	if auth.Mode != "0600" || !auth.Rewrite {
		t.Errorf("expected the password file to be readable by its owner alone and written each time, got mode %q rewrite %t", auth.Mode, auth.Rewrite)
	}
	if neo4j.Service.Environment["DOKKU_NEO4J_AUTH"] != "{{ .Target.config }}/auth" {
		t.Errorf("expected the start script to read the password from the config volume, got %q", neo4j.Service.Environment["DOKKU_NEO4J_AUTH"])
	}
}

// A driver handed a neo4j:// url asks the server where to connect, and a server
// on its own answers with an address a linked app cannot reach, so the url is a
// bolt:// one.
func TestNeo4jURLConnectsDirectly(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	neo4j, ok := loaded.Definition("neo4j")
	if !ok {
		t.Fatal("expected a neo4j definition")
	}

	if neo4j.Dokku.Scheme != "bolt" {
		t.Errorf("expected the bolt scheme, got %q", neo4j.Dokku.Scheme)
	}
	if !strings.HasPrefix(neo4j.Dokku.DSN, "{{ .Scheme }}://neo4j:") {
		t.Errorf("expected the dsn to name the neo4j account, got %q", neo4j.Dokku.DSN)
	}
}

// The community edition only dumps and loads a database while the server is
// stopped, so export, import and reset run with the service down, as the user
// neo4j runs as and with the image's entrypoint cleared, which writes to
// stdout and would spoil a dump. It holds a single database, so there is no
// dump of every database to declare.
func TestNeo4jDataCommandsRunOffline(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	neo4j, ok := loaded.Definition("neo4j")
	if !ok {
		t.Fatal("expected a neo4j definition")
	}

	for _, name := range []string{"export", "import", "reset"} {
		command, declared := neo4j.Dokku.Commands[name]
		if !declared {
			t.Errorf("expected neo4j to declare %s", name)
			continue
		}

		if command.Mode != definition.ModeOffline {
			t.Errorf("%s runs in mode %q rather than with the service down", name, command.Mode)
		}
		if command.User != "7474" {
			t.Errorf("%s runs as %q rather than as the user neo4j runs as", name, command.User)
		}
		if command.Entrypoint == nil || *command.Entrypoint != "" {
			t.Errorf("%s keeps the image's entrypoint", name)
		}
		if command.AllDatabases != nil {
			t.Errorf("%s declares every database, but the community edition holds one", name)
		}
	}

	if neo4j.Dokku.Databases != nil || neo4j.Dokku.Users != nil {
		t.Error("expected neo4j to declare no databases or users, since the community edition holds one database and every account it has is an administrator")
	}
}

// seaweedfsDefinition is the seaweedfs definition the registry ships
func seaweedfsDefinition(t *testing.T) definition.Definition {
	t.Helper()

	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	seaweedfs, ok := loaded.Definition("seaweedfs")
	if !ok {
		t.Fatal("expected a seaweedfs definition")
	}

	return seaweedfs
}

// Seaweedfs takes a password from its config file, a security file or the
// environment, and a flag would put it in the process list, so the container
// is handed neither in its environment nor its command: the start script
// reads them from files only it can read and writes the ones weed reads.
func TestSeaweedFSIsNeverHandedItsPasswordsInTheEnvironment(t *testing.T) {
	seaweedfs := seaweedfsDefinition(t)

	for name, value := range seaweedfs.Service.Environment {
		if strings.Contains(value, ".Secret") {
			t.Errorf("%s hands the container a secret, which anyone able to inspect it could read", name)
		}
		if strings.HasPrefix(name, "AWS_") {
			t.Errorf("%s has weed make an identity from the environment", name)
		}
	}

	if !slices.Equal(seaweedfs.Service.Command, []string{"dokku-seaweedfs-start"}) {
		t.Errorf("expected the start script to write the credentials, got %v", seaweedfs.Service.Command)
	}
	if seaweedfs.Service.Entrypoint == nil || *seaweedfs.Service.Entrypoint != "" {
		t.Error("expected the image's entrypoint to be cleared, or it would hand the start script to weed")
	}

	seeded := map[string]string{"auth": ".Secret.password", "root_auth": ".Secret.root_password"}
	for _, config := range seaweedfs.Service.Configs {
		secret, ok := seeded[config.Source]
		if !ok {
			continue
		}
		delete(seeded, config.Source)

		if config.Mode != "0600" || !config.Rewrite {
			t.Errorf("expected %s to be readable by its owner alone and written each time, got mode %q rewrite %t", config.Source, config.Mode, config.Rewrite)
		}
		if content := seaweedfs.Configs[config.Source].Content; !strings.Contains(content, secret) {
			t.Errorf("expected %s to hold %s, got %q", config.Source, secret, content)
		}
	}
	for source := range seeded {
		t.Errorf("expected a password to be seeded into %s", source)
	}

	start := string(seaweedfs.Rootfs["usr/local/bin/dokku-seaweedfs-start"])
	for _, flag := range []string{"-adminPassword", "-admin.password", "-readOnlyPassword"} {
		if strings.Contains(start, flag) {
			t.Errorf("expected the start script never to pass %s, which puts a password in the process list", flag)
		}
	}
}

// The master, volume server and filer take no credentials, so only the s3
// gateway binds the network, and the usage report and the catalogs the gateway
// would otherwise serve are turned off.
func TestSeaweedFSOnlyServesS3AndTheAdminUi(t *testing.T) {
	seaweedfs := seaweedfsDefinition(t)

	start := string(seaweedfs.Rootfs["usr/local/bin/dokku-seaweedfs-start"])
	for _, flag := range []string{
		"-ip=127.0.0.1",
		"-ip.bind=127.0.0.1",
		"-s3.ip.bind=0.0.0.0",
		"-s3.port.iceberg=0",
		"-s3.port.lance=0",
		"-master.telemetry=false",
		"-port.legacy=0",
		"exec /entrypoint.sh server",
	} {
		if !strings.Contains(start, flag) {
			t.Errorf("expected the start script to run weed with %s", flag)
		}
	}

	// the admin ui decides for itself to bind the network because it has a
	// password, which keeps its worker port on the loopback interface, so it
	// is never given an address, and the server is given every one it has
	if strings.Count(start, "-ip=") != 1 {
		t.Error("expected only the server to be given an address")
	}

	ports := []string{}
	for _, port := range seaweedfs.Service.Ports {
		ports = append(ports, fmt.Sprintf("%s:%d", port.Name, port.Target))
	}
	if !slices.Equal(ports, []string{"native:8333", "admin:23646"}) {
		t.Errorf("expected s3 and the admin ui to be the only ports, got %v", ports)
	}
}

// A linked app is handed the account's keys and the bucket, and buckets are
// named the way s3 takes them, which an underscore is not.
func TestSeaweedFSURLNamesTheKeysAndTheBucket(t *testing.T) {
	seaweedfs := seaweedfsDefinition(t)

	if seaweedfs.Dokku.DSN != "{{ .Scheme }}://{{ .Username }}:{{ .Password }}@{{ .Host }}:{{ .Port.native }}/{{ .Database }}" {
		t.Errorf("unexpected dsn %q", seaweedfs.Dokku.DSN)
	}
	if seaweedfs.Dokku.Scheme != "http" {
		t.Errorf("expected the http scheme, which an s3 client takes as its endpoint, got %q", seaweedfs.Dokku.Scheme)
	}
	if rule := seaweedfs.Dokku.Databases.NamingRule(); rule != definition.DatabaseNamingS3Bucket {
		t.Errorf("expected buckets to be named the way s3 takes them, got %q", rule)
	}
	if !slices.Contains(seaweedfs.Dokku.Users.Reserved, "anonymous") {
		t.Error("expected the identity seaweedfs gives unauthenticated requests to be reserved")
	}
}

// The identity the service was created with is told its new password while
// the service runs, and the admin ui's is read as it starts.
func TestSeaweedFSPasswordsChangeTheWayWeedReadsThem(t *testing.T) {
	seaweedfs := seaweedfsDefinition(t)

	password := seaweedfs.Dokku.Secrets["password"]
	if password.Change == nil || password.RestartsService() {
		t.Error("expected the service password to change without a restart")
	}
	if password.Change != nil && password.Change.Mode != "" {
		t.Errorf("expected the password to change in the service's own container, which can signal weed, got mode %q", password.Change.Mode)
	}

	root := seaweedfs.Dokku.Secrets["root_password"]
	if root.File != "ROOTPASSWORD" || !root.Rebuild {
		t.Errorf("expected the admin ui's password to be ROOTPASSWORD, read as the container is made, got %+v", root)
	}
}

// Each command that talks to s3 runs beside the service, in an image with the
// aws cli, and export and import declare every bucket together.
func TestSeaweedFSDataCommandsRunBesideTheService(t *testing.T) {
	seaweedfs := seaweedfsDefinition(t)

	commands := map[string]*definition.Command{
		"databases.create":  seaweedfs.Dokku.Databases.Create,
		"databases.destroy": seaweedfs.Dokku.Databases.Destroy,
		"users.create":      seaweedfs.Dokku.Users.Create,
		"users.destroy":     seaweedfs.Dokku.Users.Destroy,
		"users.change":      seaweedfs.Dokku.Users.Change,
		"post_create":       seaweedfs.Dokku.Hooks.PostCreate,
	}
	for _, name := range []string{"export", "import", "reset"} {
		command := seaweedfs.Dokku.Commands[name]
		commands[name] = &command
	}
	commands["export.all_databases"] = seaweedfs.Dokku.Commands["export"].AllDatabases
	commands["import.all_databases"] = seaweedfs.Dokku.Commands["import"].AllDatabases

	for name, command := range commands {
		if command == nil {
			t.Errorf("expected seaweedfs to declare %s", name)
			continue
		}
		if command.Mode != definition.ModeSidecar || command.Image != "dokku/s3backup:0.20.0" {
			t.Errorf("expected %s to run beside the service in dokku/s3backup, got mode %q image %q", name, command.Mode, command.Image)
		}
		for key, value := range command.Env {
			if strings.Contains(value, ".Secret") && key != "SEAWEEDFS_SECRET_KEY" {
				t.Errorf("%s hands a secret over as %s", name, key)
			}
		}
		for _, argument := range command.Exec {
			if strings.Contains(argument, ".Secret") || strings.Contains(argument, ".NewSecret") {
				t.Errorf("%s passes a secret as an argument", name)
			}
		}
	}

	if _, ok := seaweedfs.Dokku.Commands["connect"]; ok {
		t.Error("expected no connect, since s3 has no client to connect with")
	}
}

func vernemqDefinition(t *testing.T) definition.Definition {
	t.Helper()

	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	vernemq, ok := loaded.Definition("vernemq")
	if !ok {
		t.Fatal("expected a vernemq definition")
	}

	return vernemq
}

// An image that will not start until its license is accepted is only ever run
// by a definition that says so, which is what tells the user of the terms each
// time a service is made, rather than the acceptance being buried in a config.
func TestEveryDefinitionAcceptingALicenseDeclaresIt(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	accepts := regexp.MustCompile(`(?i)accept_?(eula|license)`)
	for _, name := range loaded.Names() {
		t.Run(name, func(t *testing.T) {
			found, _ := loaded.Definition(name)

			bodies := []string{}
			for key, value := range found.Service.Environment {
				bodies = append(bodies, key+"="+value)
			}
			for _, config := range found.Configs {
				bodies = append(bodies, config.Content)
			}

			for _, body := range bodies {
				if accepts.MatchString(body) && found.Dokku.License == nil {
					t.Errorf("expected a definition that accepts a license to declare it under x-dokku.license, found %q", accepts.FindString(body))
				}
			}
		})
	}
}

// The vernemq image runs under a license of its own, which the service accepts
// in the file the broker reads it from, and which the definition declares, so
// that the user is told of it each time a service is made.
func TestVerneMQDeclaresTheLicenseItAccepts(t *testing.T) {
	vernemq := vernemqDefinition(t)

	license := vernemq.Dokku.License
	if license == nil {
		t.Fatal("expected vernemq to declare its license")
	}
	if license.Name != "VerneMQ EULA" || license.URL != "https://vernemq.com/end-user-license-agreement" {
		t.Errorf("unexpected license %+v", license)
	}
	if !strings.Contains(license.Notice, "non-commercial") {
		t.Errorf("expected the notice to say what the license allows, got %q", license.Notice)
	}

	if !strings.Contains(vernemq.Configs["vernemq_conf"].Content, "accept_eula = yes") {
		t.Error("expected vernemq.conf to accept the license, which the broker reads nowhere else")
	}
}

// The broker's settings are written by dokku each time the container is made,
// rather than by the image's entrypoint, which would bind its listeners to the
// address of one network and name the node after an address it may not keep.
func TestVerneMQIsStartedOnTheConfigDokkuWrites(t *testing.T) {
	vernemq := vernemqDefinition(t)

	if !slices.Equal(vernemq.Service.Command, []string{"vernemq", "console", "-noshell", "-noinput"}) {
		t.Errorf("expected the broker to be started directly, got %v", vernemq.Service.Command)
	}
	if vernemq.Service.Entrypoint == nil || *vernemq.Service.Entrypoint != "" {
		t.Error("expected the image's entrypoint to be cleared, or it would write vernemq.conf and vm.args over")
	}

	targets := map[string]string{}
	for _, config := range vernemq.Service.Configs {
		targets[config.Source] = config.Target
		rewrites := config.Source == "vernemq_conf" || config.Source == "vm_args"
		if config.Rewrite != rewrites {
			t.Errorf("expected %s to be rewritten=%t, got %t", config.Source, rewrites, config.Rewrite)
		}
	}
	expected := map[string]string{
		"vernemq_conf": "/vernemq/etc/vernemq.conf",
		"vm_args":      "/vernemq/etc/vm.args",
		"vmq_acl":      "/vernemq/etc/vmq.acl",
		"local_conf":   "/vernemq/etc/conf.d/local.conf",
	}
	if !maps.Equal(targets, expected) {
		t.Errorf("expected configs %v, got %v", expected, targets)
	}

	conf := vernemq.Configs["vernemq_conf"].Content
	for _, setting := range []string{
		"listener.tcp.default = 0.0.0.0:1883",
		"listener.ws.default = 0.0.0.0:8080",
		"listener.http.default = 0.0.0.0:8888",
		"listener.ssl.default = 0.0.0.0:8883",
		"listener.vmq.clustering = 127.0.0.1:44053",
		"allow_anonymous = off",
		"log.console = console",
		"vmq_passwd.password_file = {{ .Target.config }}/auth/vmq.passwd",
		"vmq_acl.acl_file = {{ .Target.config }}/vmq.acl",
	} {
		if !strings.Contains(conf, setting) {
			t.Errorf("expected vernemq.conf to set %q", setting)
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(conf), "include conf.d/*.conf") {
		t.Error("expected conf.d to be read last, so that an operator's settings win")
	}
}

// Erlang distribution runs code on whatever node asks with the cookie, which is
// the image's well known one, so neither the node nor epmd listen past the
// container.
func TestVerneMQKeepsErlangDistributionToTheContainer(t *testing.T) {
	vernemq := vernemqDefinition(t)

	args := vernemq.Configs["vm_args"].Content
	for _, line := range []string{"-name VerneMQ@127.0.0.1", "-kernel inet_dist_use_interface {127,0,0,1}"} {
		if !strings.Contains(args, line) {
			t.Errorf("expected vm.args to hold %q", line)
		}
	}
	if vernemq.Service.Environment["ERL_EPMD_ADDRESS"] != "127.0.0.1" {
		t.Error("expected epmd to be kept to the container")
	}

	ports := []string{}
	for _, port := range vernemq.Service.Ports {
		ports = append(ports, fmt.Sprintf("%s:%d", port.Name, port.Target))
	}
	if !slices.Equal(ports, []string{"native:1883", "websocket:8080", "http:8888", "native_tls:8883"}) {
		t.Errorf("expected mqtt, websockets, http and mqtts to be the only ports, got %v", ports)
	}
}

// A password is never handed to the broker: the service's account is written
// to the password file by the hook that prepares the service, and every other
// account by the users script, each of which feeds it to vmq-passwd's input.
func TestVerneMQIsNeverHandedAPassword(t *testing.T) {
	vernemq := vernemqDefinition(t)

	for name, value := range vernemq.Service.Environment {
		if strings.Contains(value, ".Secret") {
			t.Errorf("%s hands the container a secret, which anyone able to inspect it could read", name)
		}
	}
	for name, config := range vernemq.Configs {
		if strings.Contains(config.Content, ".Secret") {
			t.Errorf("config %s holds a secret", name)
		}
	}

	hook := vernemq.Dokku.Hooks.PreCreate
	if hook == nil || hook.Env["VERNEMQ_PASSWORD"] != "{{ .Secret.password }}" {
		t.Fatal("expected the hook preparing the service to write its account")
	}

	commands := map[string]*definition.Command{
		"users.create":    vernemq.Dokku.Users.Create,
		"users.destroy":   vernemq.Dokku.Users.Destroy,
		"users.change":    vernemq.Dokku.Users.Change,
		"password.change": vernemq.Dokku.Secrets["password"].Change,
	}
	for name, command := range commands {
		if command == nil {
			t.Errorf("expected vernemq to declare %s", name)
			continue
		}
		if command.Mode != definition.ModeSidecar || command.Image != "" {
			t.Errorf("expected %s to run beside the service in its own image, got mode %q image %q", name, command.Mode, command.Image)
		}
		if command.Exec[0] != "dokku-vernemq-users" {
			t.Errorf("expected %s to run the users script, got %v", name, command.Exec)
		}
	}

	if vernemq.Dokku.Secrets["password"].RestartsService() {
		t.Error("expected the password to change while the service runs")
	}

	script := string(vernemq.Rootfs["usr/local/bin/dokku-vernemq-users"])
	if !strings.Contains(script, `<<<"$NEW_PASSWORD`) {
		t.Error("expected the users script to hand the password to vmq-passwd on its input")
	}
}

// A reset empties the data directory, which holds every message, subscription
// and session, while the service is stopped. The accounts are in the config
// directory, and are kept.
func TestVerneMQResetEmptiesTheDataDirectory(t *testing.T) {
	vernemq := vernemqDefinition(t)

	reset, ok := vernemq.Dokku.Commands["reset"]
	if !ok {
		t.Fatal("expected vernemq to declare reset")
	}
	if reset.Mode != definition.ModeOffline {
		t.Errorf("expected reset to run while the service is stopped, got mode %q", reset.Mode)
	}
	if !slices.Equal(reset.Exec, []string{"find", "{{ .Target.data }}", "-mindepth", "1", "-delete"}) {
		t.Errorf("expected reset to empty the data directory, got %v", reset.Exec)
	}

	for _, name := range []string{"connect", "export", "import"} {
		if _, ok := vernemq.Dokku.Commands[name]; ok {
			t.Errorf("expected no %s, since vernemq ships no client and no dump", name)
		}
	}

	if vernemq.Dokku.DSN != "{{ .Scheme }}://{{ .Username }}:{{ .Password }}@{{ .Host }}:{{ .Port.native }}" || vernemq.Dokku.Scheme != "mqtt" {
		t.Errorf("unexpected dsn %q with scheme %q", vernemq.Dokku.DSN, vernemq.Dokku.Scheme)
	}
}

// The broker listens before it has loaded the plugins that log clients in, so
// the service is only waited on until both have registered, in its own
// container, which is where vmq-admin reaches the node.
func TestVerneMQIsReadyOnceItsAuthPluginsAreLoaded(t *testing.T) {
	vernemq := vernemqDefinition(t)

	ready := vernemq.Dokku.Hooks.Ready
	if ready == nil {
		t.Fatal("expected vernemq to declare a readiness check")
	}
	if ready.Mode != "" {
		t.Errorf("expected the check to run in the service's container, got mode %q", ready.Mode)
	}

	check := strings.Join(ready.Exec, " ")
	for _, hook := range []string{"vmq_passwd:auth_on_register/", "vmq_acl:auth_on_publish/"} {
		if !strings.Contains(check, hook) {
			t.Errorf("expected the check to wait for %s", hook)
		}
	}
}

// Leveldb is held to the service memory when there is one, and is otherwise
// left to vernemq, which is a share of the host's memory.
func TestVerneMQHoldsLeveldbToTheServiceMemory(t *testing.T) {
	vernemq := vernemqDefinition(t)

	if vernemq.Dokku.ServiceMemory == nil || vernemq.Dokku.ServiceMemory.Default != 0 {
		t.Errorf("expected a service memory with no default, got %+v", vernemq.Dokku.ServiceMemory)
	}

	conf := vernemq.Configs["vernemq_conf"].Content
	if !strings.Contains(conf, "{{- if .ServiceMemory }}") || !strings.Contains(conf, "leveldb.maximum_memory = {{ .ServiceMemory }}MB") {
		t.Errorf("expected leveldb to be held to the service memory only when there is one")
	}
}

func TestEtcdSidecarImageIsOnePluginShips(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	etcd, ok := loaded.Definition("etcd")
	if !ok {
		t.Fatal("expected an etcd definition")
	}

	commands := map[string]*definition.Command{
		"hooks.post_create": etcd.Dokku.Hooks.PostCreate,
		"secrets.password":  etcd.Dokku.Secrets["password"].Change,
	}
	for _, name := range []string{"export", "import", "reset"} {
		command, declared := etcd.Dokku.Commands[name]
		if !declared {
			t.Errorf("expected etcd to declare %s", name)
			continue
		}
		commands[name] = &command
	}

	for name, command := range commands {
		if command == nil {
			t.Errorf("expected etcd to declare %s", name)
			continue
		}

		if command.Mode != definition.ModeSidecar {
			t.Errorf("%s runs in mode %q rather than beside the service", name, command.Mode)
		}

		if command.Image != hostenv.S3BackupImage {
			t.Errorf("%s runs in %q, which is not the image the plugin pulls (%q)", name, command.Image, hostenv.S3BackupImage)
		}
	}
}

// Qdrant serves http, which a linked app is handed the url of, and grpc beside
// it. The http port comes first, so it is the one the url names and the first
// an exposed service is given a host port for.
func TestQdrantPortsKeepTheirOrder(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	qdrant, ok := loaded.Definition("qdrant")
	if !ok {
		t.Fatal("expected a qdrant definition")
	}

	targets := []int{}
	for _, port := range qdrant.Service.Ports {
		targets = append(targets, port.Target)
	}

	expected := []int{6333, 6334}
	if !slices.Equal(targets, expected) {
		t.Errorf("expected the qdrant ports to be %v, got %v", expected, targets)
	}

	if !qdrant.Service.Ports[0].Primary {
		t.Error("expected the http port to be the primary one")
	}
}

// Cassandra's image ships no openssl, so its certificate is made in the image the
// plugin ships dumps to s3 with, which every host already has, rather than in an
// image only this hook would pull.
func TestCassandraMakesItsCertificateInAnImagePluginShips(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	cassandra, ok := loaded.Definition("cassandra")
	if !ok {
		t.Fatal("expected a cassandra definition")
	}

	if actual := cassandra.Dokku.Hooks.PreCreate.Image; actual != hostenv.S3BackupImage {
		t.Errorf("the certificate is made in %q, which is not the image the plugin pulls (%q)", actual, hostenv.S3BackupImage)
	}
}

// Cassandra makes a superuser named cassandra with a password every copy of it
// shares. It is kept as the service's root account with a generated password,
// so that the account a linked app is given need not be a superuser, and every
// account is changed while the server runs rather than by making it again.
func TestCassandraKeepsItsSuperuserBehindARootPassword(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	cassandra, ok := loaded.Definition("cassandra")
	if !ok {
		t.Fatal("expected a cassandra definition")
	}

	root, ok := cassandra.Dokku.Secrets["root_password"]
	if !ok {
		t.Fatal("expected a root password to be generated")
	}
	if root.File != "ROOTPASSWORD" || root.Env != "SERVICE_ROOT_PASSWORD" || root.Length == 0 {
		t.Errorf("expected a generated root password set with --root-password, got %+v", root)
	}

	for name, secret := range cassandra.Dokku.Secrets {
		if !secret.Changeable() || secret.RestartsService() {
			t.Errorf("expected the %s secret to be changed while the service runs", name)
		}
	}

	if !slices.Contains(cassandra.Dokku.Users.Reserved, "cassandra") {
		t.Error("expected the superuser's name to be reserved, so that no user takes it")
	}
}

// The bash plugin downloads a dump tool into the running container on every
// export and import, from a branch rather than a tag.
func TestCouchdbFetchesNothingAtRuntime(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	couchdb, _ := loaded.Definition("couchdb")
	for name, command := range couchdb.Dokku.Commands {
		for _, argument := range command.Exec {
			if strings.Contains(argument, "http://") || strings.Contains(argument, "https://") {
				t.Errorf("%s reaches out to %q", name, argument)
			}
		}
	}

	for path := range couchdb.Rootfs {
		if strings.Contains(string(couchdb.Rootfs[path]), "githubusercontent") {
			t.Errorf("%s fetches from github", path)
		}
	}
}

// Rabbitmq mounts its configuration as a file rather than a directory. Docker
// makes a missing bind source a directory, so the file has to be seeded before
// the container is created, and the definition has to declare it for that to
// happen at all.
func TestRabbitmqSeedsTheFileItMounts(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	rabbitmq, ok := loaded.Definition("rabbitmq")
	if !ok {
		t.Fatal("expected a rabbitmq definition")
	}

	// the operator's own config, and the one that turns tls on
	for _, target := range []string{"/etc/rabbitmq/rabbitmq.conf", "/etc/rabbitmq/conf.d/20-dokku-tls.conf"} {
		mounted := false
		for _, volume := range rabbitmq.Service.Volumes {
			if volume.Target == target {
				mounted = true
			}
		}

		if !mounted {
			t.Fatalf("expected %s to be mounted", target)
		}

		seeded := false
		for _, config := range rabbitmq.Service.Configs {
			if config.Target == target {
				seeded = true
			}
		}

		if !seeded {
			t.Errorf("expected %s to be seeded, or docker will make it a directory", target)
		}
	}
}

// A service exposed before rabbitmq served tls holds a host port for each of
// the four ports it had then, in their order. The tls ports come after them, so
// each of those host ports stays on the container port it was exposed on and
// the tls ports are the ones left unexposed.
func TestRabbitmqTLSPortsComeLast(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	rabbitmq, ok := loaded.Definition("rabbitmq")
	if !ok {
		t.Fatal("expected a rabbitmq definition")
	}

	targets := []int{}
	for _, port := range rabbitmq.Service.Ports {
		targets = append(targets, port.Target)
	}

	expected := []int{5672, 4369, 35197, 15672, 5671, 15671}
	if !slices.Equal(targets, expected) {
		t.Errorf("expected the rabbitmq ports to be %v, got %v", expected, targets)
	}
}

// Clickhouse answers on two ports with two protocols, and an app says which it
// wants by overriding the scheme. The url has to follow: the http port takes no
// database in the path and the native one does, so the two are not the same url
// with a different number in it.
func TestClickhouseUrlFollowsTheScheme(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	clickhouse, ok := loaded.Definition("clickhouse")
	if !ok {
		t.Fatal("expected a clickhouse definition")
	}

	scope := clickhouse.WithDefaultAccount(definition.Scope{
		ServiceName: "analytics",
		Database:    "analytics",
		Host:        "dokku-clickhouse-analytics",
		Secret:      map[string]string{"password": "hunter2"},
		Port:        map[string]int{"native": 9000, "http": 8123},
	})

	tests := []struct {
		name     string
		scheme   string
		expected string
	}{
		{
			name:     "the native protocol",
			scheme:   "clickhouse",
			expected: "clickhouse://analytics:hunter2@dokku-clickhouse-analytics:9000/analytics",
		},
		{
			// no database in the path: over http the database is a parameter of
			// the query rather than part of the address
			name:     "an app asking for http",
			scheme:   "http",
			expected: "http://analytics:hunter2@dokku-clickhouse-analytics:8123",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			scope.Scheme = test.scheme
			actual, err := definition.Render(clickhouse.Dokku.DSN, scope)
			if err != nil {
				t.Fatalf("unable to render the dsn: %s", err)
			}

			if actual != test.expected {
				t.Errorf("expected %q, got %q", test.expected, actual)
			}
		})
	}
}

// Elasticsearch is the first datastore split by major version, so it is the
// first to be selected between: a service says which it runs by the version it
// pinned, and gets the definition for that line rather than the newest.
func TestElasticsearchVariantFollowsTheImageVersion(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	tests := []struct {
		name         string
		imageVersion string
		expected     string
	}{
		{name: "a seven", imageVersion: "7.17.28", expected: "elasticsearch-7"},
		{name: "an eight", imageVersion: "8.19.10", expected: "elasticsearch-8"},
		{name: "a nine", imageVersion: "9.4.1", expected: "elasticsearch-9"},
		{
			// a service whose container is gone has no version recorded, and
			// reporting on it must not be an error
			name:         "nothing recorded",
			imageVersion: "",
			expected:     "elasticsearch-9",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			found, err := loaded.For("elasticsearch", test.imageVersion)
			if err != nil {
				t.Fatalf("unable to select a definition: %s", err)
			}

			if found.Name != test.expected {
				t.Errorf("expected %s, got %s", test.expected, found.Name)
			}
		})
	}
}

// The versions differ in one setting: security, which seven predates and the
// later lines turn on by default, which is the reason they are separate
// definitions rather than one.
func TestElasticsearchVersionsDifferWhereTheyShould(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	seven, _ := loaded.Definition("elasticsearch-7")
	nine, _ := loaded.Definition("elasticsearch-9")

	// security arrived on by default in eight, and the plugin hands over an
	// address with nothing to authenticate with
	if strings.Contains(seven.Configs["elasticsearch_yml"].Content, "xpack.security") {
		t.Error("expected seven not to mention security, which it predates")
	}

	if !strings.Contains(nine.Configs["elasticsearch_yml"].Content, "xpack.security.enabled: false") {
		t.Error("expected nine to turn security off")
	}

	// they are one datastore, however many definitions describe it
	for _, found := range []definition.Definition{seven, nine} {
		if found.Dokku.Plugin != "elasticsearch" {
			t.Errorf("expected %s to be the elasticsearch plugin, got %q", found.Name, found.Dokku.Plugin)
		}
	}
}

// Elasticsearch sizes its own heap from the container's memory limit unless
// elasticsearch.yml names a legacy role setting, in which case it pins the heap
// to a gigabyte whatever the limit. That is what kept a seven with a 512m limit
// from ever starting. The heap is set from the environment, so nothing in the
// create hook edits jvm.options either: since 7.11 it names no heap to edit.
func TestElasticsearchLeavesTheHeapToTheMemoryLimit(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	legacyRoleSettings := []string{
		"node.master",
		"node.ingest",
		"node.data",
		"node.voting_only",
		"node.ml",
		"node.transform",
		"node.remote_cluster_client",
	}

	for _, variant := range []string{"elasticsearch-7", "elasticsearch-8", "elasticsearch-9"} {
		t.Run(variant, func(t *testing.T) {
			found, ok := loaded.Definition(variant)
			if !ok {
				t.Fatalf("expected a %s definition", variant)
			}

			content := found.Configs["elasticsearch_yml"].Content
			for _, setting := range legacyRoleSettings {
				if strings.Contains(content, setting) {
					t.Errorf("expected no %s, which pins the heap to a gigabyte", setting)
				}
			}

			if found.Dokku.Hooks.PreCreate == nil {
				t.Fatal("expected a pre create hook")
			}

			for _, part := range found.Dokku.Hooks.PreCreate.Exec {
				if strings.Contains(part, "jvm.options") {
					t.Errorf("expected the pre create hook to leave jvm.options alone, got %q", part)
				}
			}
		})
	}
}

// Opensearch's majors differ in nothing but the image they run, so that a service
// upgraded from one to the other keeps the configuration and the scripts it had.
func TestOpensearchVersionsDifferOnlyInTheirImage(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for imageVersion, expected := range map[string]string{"2.19.8": "opensearch-2", "3.10.1": "opensearch-3", "": "opensearch-3"} {
		found, err := loaded.For("opensearch", imageVersion)
		if err != nil {
			t.Fatalf("unable to select a definition: %s", err)
		}

		if found.Name != expected {
			t.Errorf("expected %s for version %q, got %s", expected, imageVersion, found.Name)
		}
	}

	two, _ := loaded.Definition("opensearch-2")
	three, _ := loaded.Definition("opensearch-3")

	if !reflect.DeepEqual(two.Rootfs, three.Rootfs) {
		t.Error("expected both majors to ship the same scripts")
	}

	if !reflect.DeepEqual(two.Service, three.Service) || !reflect.DeepEqual(two.Configs, three.Configs) || !reflect.DeepEqual(two.Dokku, three.Dokku) {
		t.Error("expected both majors to declare the same service")
	}
}

// Documentdb publishes an image for each postgres major, which no other major's
// image can read the cluster of, so each has a definition of its own. The tag
// leads with the major the image is built on, which picks the definition, and
// otherwise the two are the same.
func TestDocumentdbVersionsDifferOnlyInTheirImage(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for imageVersion, expected := range map[string]string{"pg17-1.2.0": "documentdb-pg17", "pg18-1.2.0": "documentdb-pg18", "": "documentdb-pg18"} {
		found, err := loaded.For("documentdb", imageVersion)
		if err != nil {
			t.Fatalf("unable to select a definition: %s", err)
		}

		if found.Name != expected {
			t.Errorf("expected %s for version %q, got %s", expected, imageVersion, found.Name)
		}

		if imageVersion != "" && found.DefaultImageVersion[:len("pgNN")] != imageVersion[:len("pgNN")] {
			t.Errorf("expected %s to pin a tag of its own major, got %s", found.Name, found.DefaultImageVersion)
		}
	}

	seventeen, _ := loaded.Definition("documentdb-pg17")
	eighteen, _ := loaded.Definition("documentdb-pg18")

	if seventeen.DefaultImage != eighteen.DefaultImage {
		t.Errorf("expected both majors to run %s, got %s", eighteen.DefaultImage, seventeen.DefaultImage)
	}

	if !reflect.DeepEqual(seventeen.Rootfs, eighteen.Rootfs) {
		t.Error("expected both majors to ship the same scripts")
	}

	if !reflect.DeepEqual(seventeen.Service, eighteen.Service) || !reflect.DeepEqual(seventeen.Configs, eighteen.Configs) || !reflect.DeepEqual(seventeen.Dokku, eighteen.Dokku) {
		t.Error("expected both majors to declare the same service")
	}
}

// Solr moved where it keeps its cores in eight, which is the whole reason the
// two lines have definitions of their own: the same data directory has to be
// mounted somewhere different.
func TestSolrMountsItsCoresWhereTheVersionKeepsThem(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	tests := []struct {
		name     string
		variant  string
		expected string
	}{
		{name: "before eight", variant: "solr-7", expected: "/opt/solr/server/solr/mycores"},
		{name: "eight and since", variant: "solr-8", expected: "/var/solr/data"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			found, ok := loaded.Definition(test.variant)
			if !ok {
				t.Fatalf("expected a %s definition", test.variant)
			}

			if len(found.Service.Volumes) != 1 {
				t.Fatalf("expected one volume, got %d", len(found.Service.Volumes))
			}

			if found.Service.Volumes[0].Target != test.expected {
				t.Errorf("expected the cores at %s, got %s", test.expected, found.Service.Volumes[0].Target)
			}
		})
	}
}

// Solr ships a tenth major version, so the fallback a service with no recorded
// version takes has to count rather than compare names: ten sorts before seven
// as a word.
func TestVariantsAreOrderedByNumber(t *testing.T) {
	names := []string{"solr-8", "solr-10", "solr-7"}
	sortVariants(names)

	expected := []string{"solr-7", "solr-8", "solr-10"}
	for i, name := range expected {
		if names[i] != name {
			t.Fatalf("expected %v, got %v", expected, names)
		}
	}

	// a datastore that is not split by version is unaffected
	single := []string{"redis"}
	sortVariants(single)
	if single[0] != "redis" {
		t.Errorf("expected redis, got %v", single)
	}
}

// A flavor is its own line of majors, sorted after the datastore's own. A
// flavor's name does not end in a bare number, and reading it as version zero
// would sort pg18 before pg17 whenever the names happened to.
func TestFlavorsAreOrderedAfterTheDatastoresOwn(t *testing.T) {
	names := []string{
		"postgres-timescaledb-pg18",
		"postgres-pgvector-pg18",
		"postgres-18",
		"postgres-pgvector-pg17",
		"postgres-timescaledb-pg17",
		"postgres-17",
	}
	sortVariants(names)

	expected := []string{
		"postgres-17",
		"postgres-18",
		"postgres-pgvector-pg17",
		"postgres-pgvector-pg18",
		"postgres-timescaledb-pg17",
		"postgres-timescaledb-pg18",
	}
	if strings.Join(names, " ") != strings.Join(expected, " ") {
		t.Errorf("expected %v, got %v", expected, names)
	}
}

func TestParseVariant(t *testing.T) {
	tests := []struct {
		name     string
		expected variant
	}{
		{name: "redis", expected: variant{}},
		{name: "postgres-18", expected: variant{major: 18}},
		{name: "solr-10", expected: variant{major: 10}},
		{name: "postgres-pgvector-pg17", expected: variant{flavor: "pgvector", prefix: "pg", major: 17}},
		{name: "postgres-postgis-pg18", expected: variant{flavor: "postgis", prefix: "pg", major: 18}},
		{name: "postgres-pgvector", expected: variant{flavor: "pgvector"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if actual := parseVariant(test.name); actual != test.expected {
				t.Errorf("expected %+v, got %+v", test.expected, actual)
			}
		})
	}
}

// Each flavor writes its tags its own way, and the major has to come out of
// all of them: pgvector and timescaledb lead with their own version and carry
// postgres's as pg17, and postgis leads with postgres's.
func TestTagMajor(t *testing.T) {
	tests := []struct {
		version  string
		prefix   string
		expected int
		ok       bool
	}{
		{version: "18.4", prefix: "", expected: 18, ok: true},
		{version: "17-3.5", prefix: "pg", expected: 17, ok: true},
		{version: "pg17", prefix: "pg", expected: 17, ok: true},
		{version: "0.8.6-pg18", prefix: "pg", expected: 18, ok: true},
		{version: "0.8.6-pg17-trixie", prefix: "pg", expected: 17, ok: true},
		{version: "2.30.1-pg17", prefix: "pg", expected: 17, ok: true},
		{version: "latest-pg18", prefix: "pg", expected: 18, ok: true},
		// documentdb leads with the postgres major, before its own version
		{version: "pg17-1.2.0", prefix: "pg", expected: 17, ok: true},
		// the leading number is the extension's own version, which is what
		// used to be read as the major
		{version: "0.8.6", prefix: "pg", expected: 0, ok: true},
		{version: "latest", prefix: "pg", ok: false},
		{version: "", prefix: "", ok: false},
	}

	for _, test := range tests {
		t.Run(test.prefix+"/"+test.version, func(t *testing.T) {
			actual, ok := tagMajor(test.version, test.prefix)
			if ok != test.ok || actual != test.expected {
				t.Errorf("expected (%d, %t), got (%d, %t)", test.expected, test.ok, actual, ok)
			}
		})
	}
}

// The image picks the flavor, and a flavor is never picked for an image it does
// not ship: the datastore's own image, one no definition ships, and no image at
// all each land on the datastore's own definitions, which is where they ran
// before flavors existed.
func TestForImagePicksTheFlavor(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	newest := newestOf(t, loaded, "postgres", "")
	newestPgvector := newestOf(t, loaded, "postgres", "pgvector")

	tests := []struct {
		image    string
		version  string
		expected string
	}{
		{image: "", version: "", expected: newest},
		{image: "", version: "pg17", expected: newest},
		{image: "postgres", version: "14.24", expected: "postgres-14"},
		{image: "postgres", version: "15.7", expected: "postgres-15"},
		{image: "postgres", version: "16.15", expected: "postgres-16"},
		{image: "postgres", version: "17.11", expected: "postgres-17"},
		{image: "postgres", version: "18.7", expected: "postgres-18"},
		{image: "postgres", version: "19.0", expected: "postgres-19"},
		{image: "ghcr.io/example/postgres", version: "17.11", expected: "postgres-17"},
		{image: "pgvector/pgvector", version: "pg17", expected: "postgres-pgvector-pg17"},
		{image: "pgvector/pgvector", version: "", expected: newestPgvector},
		{image: "pgvector/pgvector", version: "0.8.7-pg18", expected: "postgres-pgvector-pg18"},
		{image: "postgis/postgis", version: "17-3.5", expected: "postgres-postgis-pg17"},
		{image: "timescale/timescaledb", version: "2.30.1-pg17", expected: "postgres-timescaledb-pg17"},
		{image: "timescale/timescaledb", version: "2.30.1-pg18", expected: "postgres-timescaledb-pg18"},
	}

	for _, test := range tests {
		t.Run(test.image+":"+test.version, func(t *testing.T) {
			found, err := loaded.ForImage("postgres", test.image, test.version)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			if found.Name != test.expected {
				t.Errorf("expected %s, got %s", test.expected, found.Name)
			}
		})
	}
}

// ForImageMajor only answers for a version naming the major of a definition
// shipping the image, which is what says a pin elsewhere is wrong. Where
// ForImage would fall back to the newest, it says nothing.
func TestForImageMajorNeverFallsBack(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	tests := []struct {
		image    string
		version  string
		expected string
	}{
		{image: "postgres", version: "15.7", expected: "postgres-15"},
		{image: "library/postgres", version: "14.24", expected: "postgres-14"},
		{image: "pgvector/pgvector", version: "0.8.1-pg17", expected: "postgres-pgvector-pg17"},
		{image: "postgis/postgis", version: "18-3.6", expected: "postgres-postgis-pg18"},
		// a major no definition has, which ForImage would place on the newest
		{image: "postgres", version: "12.1", expected: ""},
		// a version naming no major at all
		{image: "postgres", version: "custom-3", expected: ""},
		{image: "postgres", version: "", expected: ""},
		// an image no definition ships, which ForImage places on the plain ones
		{image: "myorg/postgres", version: "15.7", expected: ""},
		{image: "", version: "15.7", expected: ""},
	}

	for _, test := range tests {
		t.Run(test.image+":"+test.version, func(t *testing.T) {
			found, ok := loaded.ForImageMajor("postgres", test.image, test.version)
			if ok != (test.expected != "") || found.Name != test.expected {
				t.Errorf("expected %q, got %q (%t)", test.expected, found.Name, ok)
			}
		})
	}
}

// postgresDirectories is every postgres definition the plugin ships, read from
// the directories they are embedded from and put in the order the registry
// keeps them. A test that runs over every postgres definition checks it ran
// over these, so a definition that did not load as postgres is caught without
// the count being written out and changed with every major added.
func postgresDirectories(t *testing.T) []string {
	t.Helper()

	entries, err := os.ReadDir("definitions")
	if err != nil {
		t.Fatalf("unable to read the definitions: %s", err)
	}

	names := []string{}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "postgres-") {
			names = append(names, entry.Name())
		}
	}
	sortVariants(names)

	if len(names) < 2 {
		t.Fatalf("expected more than one postgres definition, got %v", names)
	}

	return names
}

// newestOf is the newest definition of a plugin's own, or of one of its
// flavors. A test that means the newest asks for it here rather than naming
// it, so that adding a major moves the test along with it; the test below is
// the one place the newest is spelled out.
func newestOf(t *testing.T, loaded *Registry, plugin string, flavor string) string {
	t.Helper()

	newest := ""
	for _, name := range loaded.NamesFor(plugin) {
		found := parseVariant(name)
		if found.flavor == flavor && (newest == "" || found.major > parseVariant(newest).major) {
			newest = name
		}
	}

	if newest == "" {
		t.Fatalf("expected %s to have a definition of flavor %q", plugin, flavor)
	}

	return newest
}

// A service created with no image, version or definition runs the datastore's
// own image on its newest major. A flavor is postgres with an extension the
// operator did not ask for, so it is never what a bare create lands on, however
// its name sorts and whatever major it ships.
func TestTheDefaultIsTheNewestPlainDefinition(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	// spelled out, so that a change to any of these names the datastore it moved
	expected := map[string]string{
		"elasticsearch": "elasticsearch-9",
		"opensearch":    "opensearch-3",
		"postgres":      "postgres-19",
		"redis":         "redis",
		"solr":          "solr-8",
		"valkey":        "valkey",
	}

	for _, plugin := range loaded.Plugins() {
		t.Run(plugin, func(t *testing.T) {
			newest := ""
			for _, name := range loaded.NamesFor(plugin) {
				found := parseVariant(name)
				if found.flavor != "" {
					continue
				}

				if newest == "" || found.major > parseVariant(newest).major {
					newest = name
				}
			}

			if newest == "" {
				t.Skipf("%s has no definition of its own", plugin)
			}

			if want, ok := expected[plugin]; ok && newest != want {
				t.Fatalf("expected %s to be the newest %s definition, got %s", want, plugin, newest)
			}

			viaFor, err := loaded.For(plugin, "")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			viaForImage, err := loaded.ForImage(plugin, "", "")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			for _, found := range []definition.Definition{viaFor, viaForImage} {
				if found.Name != newest {
					t.Errorf("expected %s, got %s", newest, found.Name)
				}
			}
		})
	}
}

// A flavor shipping a newer major than the datastore's own is still not the
// default: the default is the newest of the datastore's own definitions, not the
// newest of all of them.
func TestTheDefaultIsNotANewerFlavor(t *testing.T) {
	pluginDir := t.TempDir()
	writeOverride(t, pluginDir, "postgres-17", "postgres", "postgres:17.11")
	writeOverride(t, pluginDir, "postgres-pgvector-pg19", "postgres", "pgvector/pgvector:0.8.7-pg19")
	writeOverride(t, pluginDir, "postgres-timescaledb-pg20", "postgres", "timescale/timescaledb:2.30.2-pg20")

	loaded, err := Load(LoadInput{PluginDir: pluginDir})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	found, err := loaded.For("postgres", "")
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	if found.Name != "postgres-17" {
		t.Errorf("expected postgres-17, got %s", found.Name)
	}
}

// Every flavor is postgres on another image, so it has to stay postgres in
// everything but the image: the same plugin, and its data mounted where the
// datastore's own definition of the same major mounts it, since a service moved
// between the two by an upgrade keeps its data directory.
func TestFlavorsMountTheirDataWhereTheirMajorDoes(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	checked := 0
	for _, name := range loaded.NamesFor("postgres") {
		found := parseVariant(name)
		if found.flavor == "" {
			continue
		}

		checked++
		t.Run(name, func(t *testing.T) {
			flavor, _ := loaded.Definition(name)
			own, ok := loaded.Definition(fmt.Sprintf("postgres-%d", found.major))
			if !ok {
				t.Fatalf("expected a postgres-%d definition beside it", found.major)
			}

			if flavor.Dokku.Plugin != "postgres" {
				t.Errorf("expected plugin postgres, got %q", flavor.Dokku.Plugin)
			}

			if flavor.Service.Volumes[0] != own.Service.Volumes[0] {
				t.Errorf("mounts its data as %+v, but %s mounts it as %+v",
					flavor.Service.Volumes[0], own.Name, own.Service.Volumes[0])
			}
		})
	}

	if checked == 0 {
		t.Error("expected at least one flavor to check")
	}
}

// timescaledb ships no openssl, so its certificate is made in the plain postgres
// image of the same major. It takes its image from that definition, so that a
// host running both pulls one image rather than two, and so that a dependabot
// bump of the postgres Dockerfile carries the hook along with it.
func TestTimescaledbMakesItsCertificateInThePostgresImage(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for _, major := range []int{17, 18} {
		name := fmt.Sprintf("postgres-timescaledb-pg%d", major)
		t.Run(name, func(t *testing.T) {
			timescaledb, ok := loaded.Definition(name)
			if !ok {
				t.Fatalf("expected a %s definition", name)
			}

			own, _ := loaded.Definition(fmt.Sprintf("postgres-%d", major))
			expected := own.DefaultImage + ":" + own.DefaultImageVersion
			if actual := timescaledb.Dokku.Hooks.PreCreate.Image; actual != expected {
				t.Errorf("expected the pre_create hook to run in %s, got %q; %s/docker-compose.yml should take its image_from postgres-%d",
					expected, actual, name, major)
			}
		})
	}
}

// The documentdb image ships neither mongodump nor mongorestore, so its dumps are
// made and loaded beside it in the mongo image. They take their image from the
// mongo definition, so that a host running both pulls one image rather than two,
// and so that a dependabot bump of the mongo Dockerfile carries them along.
func TestDocumentdbDumpsInTheImageTheMongoDefinitionPins(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	mongo, ok := loaded.Definition("mongo")
	if !ok {
		t.Fatal("expected a mongo definition")
	}
	expected := mongo.DefaultImage + ":" + mongo.DefaultImageVersion

	for _, name := range []string{"documentdb-pg17", "documentdb-pg18"} {
		t.Run(name, func(t *testing.T) {
			documentdb, ok := loaded.Definition(name)
			if !ok {
				t.Fatalf("expected a %s definition", name)
			}

			commands := map[string]*definition.Command{}
			for _, verb := range []string{"export", "import"} {
				command, declared := documentdb.Dokku.Commands[verb]
				if !declared {
					t.Fatalf("expected %s to declare %s", name, verb)
				}
				commands[verb] = &command
				commands[verb+".all_databases"] = command.AllDatabases
			}
			commands["upgrade.export"] = documentdb.Dokku.Upgrade.Export
			commands["upgrade.import"] = documentdb.Dokku.Upgrade.Import

			// a dump made through the gateway holds none of the accounts, so a
			// service migrated onto this definition has them made again
			if !documentdb.Dokku.Upgrade.Migrate || !documentdb.Dokku.Upgrade.RemakeAccounts {
				t.Errorf("expected %s to migrate a service moved onto it and make its accounts again", name)
			}

			for verb, command := range commands {
				if command == nil {
					t.Errorf("expected %s to declare %s", name, verb)
					continue
				}

				if command.Mode != definition.ModeSidecar {
					t.Errorf("%s runs in mode %q rather than beside the service", verb, command.Mode)
				}

				if command.Image != expected {
					t.Errorf("expected %s to run in %s, got %q; %s/docker-compose.yml should take its image_from mongo", verb, expected, command.Image, name)
				}

				// the password is handed over in the environment, and from there
				// in a config file, rather than as an argument
				for _, arg := range command.Exec {
					if strings.Contains(arg, ".Password") || strings.Contains(arg, ".Secret") {
						t.Errorf("expected %s to keep the password out of its arguments, found %q", verb, arg)
					}
				}
			}
		})
	}
}

// writeCheckout puts one definition in a plugin checkout, with a sidecar export
// that takes its image from another definition, and returns the checkout.
func writeCheckout(t *testing.T, name string, plugin string, image string, imageFrom string) string {
	t.Helper()

	pluginDir := t.TempDir()
	definitionDir := filepath.Join(pluginDir, overrideDir, name)
	if err := os.MkdirAll(definitionDir, 0755); err != nil {
		t.Fatalf("unable to create the override directory: %s", err)
	}

	compose := fmt.Sprintf(`
services:
  %[1]s:
    image: "{{ .Image }}:{{ .ImageVersion }}"
    volumes:
      - type: bind
        source: "{{ .HostRoot }}/data"
        target: /data
    ports:
      - name: native
        target: 6379
        primary: true
x-dokku:
  plugin: %[2]s
  title: Checkout
  scheme: %[2]s
  alias: %[3]s
  dsn: "{{ .Scheme }}://{{ .Host }}:{{ .Port.native }}"
  wait: native
`, name, plugin, strings.ToUpper(plugin))
	if imageFrom != "" {
		compose += fmt.Sprintf("  commands:\n    export:\n      mode: sidecar\n      image_from: %s\n      exec: [dump]\n", imageFrom)
	}

	write := func(file string, contents string) {
		if err := os.WriteFile(filepath.Join(definitionDir, file), []byte(contents), 0644); err != nil {
			t.Fatalf("unable to write %s: %s", file, err)
		}
	}
	write("docker-compose.yml", compose)
	write("Dockerfile", "FROM "+image+"\n")

	return pluginDir
}

// A checkout's definition may take its image from one embedded in the binary,
// which is what a dokku-documentdb checkout does with the embedded mongo.
func TestCheckoutTakesAnImageFromAnEmbeddedDefinition(t *testing.T) {
	loaded, err := Load(LoadInput{PluginDir: writeCheckout(t, "redis", "redis", "redis:8.0", "mongo")})
	if err != nil {
		t.Fatalf("unable to load with an override: %s", err)
	}

	mongo, _ := loaded.Definition("mongo")
	redis, _ := loaded.Definition("redis")
	expected := mongo.DefaultImage + ":" + mongo.DefaultImageVersion
	if actual := redis.Dokku.Commands["export"].Image; actual != expected {
		t.Errorf("expected the checkout's export to run in %s, got %q", expected, actual)
	}

	if dependents := loaded.TakingImagesFrom("mongo"); !slices.Contains(dependents, "redis") {
		t.Errorf("expected redis among the definitions taking an image from mongo, got %v", dependents)
	}
}

// A definition taking its image from one a checkout replaces takes the
// checkout's: documentdb's dumps then run in the image the operator's mongo
// runs, which is the point of naming the definition rather than a tag.
func TestImageFromFollowsACheckout(t *testing.T) {
	loaded, err := Load(LoadInput{PluginDir: writeCheckout(t, "mongo", "mongo", "mongo:7.0.21", "")})
	if err != nil {
		t.Fatalf("unable to load with an override: %s", err)
	}

	for _, name := range []string{"documentdb-pg17", "documentdb-pg18"} {
		documentdb, _ := loaded.Definition(name)
		if actual := documentdb.Dokku.Commands["export"].Image; actual != "mongo:7.0.21" {
			t.Errorf("expected %s to export in the checkout's mongo:7.0.21, got %q", name, actual)
		}
	}
}

// A definition taking its image from one that is not loaded would run nothing,
// so the registry refuses to load rather than leaving the command without one.
func TestImageFromAMissingDefinitionIsRefused(t *testing.T) {
	_, err := Load(LoadInput{PluginDir: writeCheckout(t, "redis", "redis", "redis:8.0", "nothing-by-this-name")})
	if err == nil {
		t.Fatal("expected an error")
	}

	expected := `redis: command "export" takes its image from "nothing-by-this-name", which is not a definition`
	if !strings.Contains(err.Error(), expected) {
		t.Errorf("expected an error mentioning %q, got: %s", expected, err)
	}
}

// A command that runs in another definition's image names that definition
// rather than its tag. A tag written out by hand is one dependabot never moves,
// since it only watches the Dockerfiles, and the two drift apart until someone
// notices the host is pulling both.
func TestNoCommandPinsAnotherDefinitionsImageByHand(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	// several definitions share a repository, as every postgres major does, so a
	// repository alone cannot say which one was meant
	byRepository := map[string][]string{}
	for _, name := range loaded.Names() {
		found, _ := loaded.Definition(name)
		byRepository[found.DefaultImage] = append(byRepository[found.DefaultImage], name)
	}

	for _, name := range loaded.Names() {
		found, _ := loaded.Definition(name)
		for command, declared := range found.EveryCommand() {
			if declared.Image == "" || declared.ImageFrom != "" {
				continue
			}

			repository, _, _ := definition.CutImage(declared.Image)
			others := slices.DeleteFunc(slices.Clone(byRepository[repository]), func(other string) bool {
				return other == name
			})
			if len(others) > 0 {
				t.Errorf("%s: command %q runs %s, the image of %s; name the definition with image_from rather than its tag",
					name, command, declared.Image, strings.Join(others, " or "))
			}
		}
	}
}

// Solr's default image is a tenth major version, and there is no definition
// named for it, so it takes the newest line rather than erroring or taking the
// oldest.
func TestSolrTakesTheNewestLineForAVersionWithNoDefinition(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	found, err := loaded.For("solr", "10.0.0")
	if err != nil {
		t.Fatalf("unable to select a definition: %s", err)
	}

	if found.Name != "solr-8" {
		t.Errorf("expected solr-8, got %s", found.Name)
	}

	seven, err := loaded.For("solr", "7.7.3")
	if err != nil {
		t.Fatalf("unable to select a definition: %s", err)
	}

	if seven.Name != "solr-7" {
		t.Errorf("expected solr-7, got %s", seven.Name)
	}
}

// Postgres moved its data directory up one level in eighteen, which is the
// whole reason the two lines have definitions of their own.
func TestPostgresMountsItsDataWhereTheVersionKeepsIt(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	tests := []struct {
		name     string
		variant  string
		expected string
	}{
		{name: "fourteen", variant: "postgres-14", expected: "/var/lib/postgresql/data"},
		{name: "fifteen", variant: "postgres-15", expected: "/var/lib/postgresql/data"},
		{name: "sixteen", variant: "postgres-16", expected: "/var/lib/postgresql/data"},
		{name: "before eighteen", variant: "postgres-17", expected: "/var/lib/postgresql/data"},
		{name: "eighteen and since", variant: "postgres-18", expected: "/var/lib/postgresql"},
		{name: "nineteen", variant: "postgres-19", expected: "/var/lib/postgresql"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			found, ok := loaded.Definition(test.variant)
			if !ok {
				t.Fatalf("expected a %s definition", test.variant)
			}

			data := ""
			for _, volume := range found.Service.Volumes {
				if volume.Target != "/certs" {
					data = volume.Target
				}
			}

			if data != test.expected {
				t.Errorf("expected the data at %s, got %s", test.expected, data)
			}
		})
	}
}

// The configuration file postgres writes during its own initialisation does not
// exist until the service has run once, which is why the bash plugin pauses the
// service to edit it and starts it again. Saying the same thing in the server's
// own options needs no service to have run.
func TestPostgresTurnsSslOnWithoutRestarting(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	postgres, ok := loaded.Definition("postgres-18")
	if !ok {
		t.Fatal("expected a postgres-18 definition")
	}

	rendered, err := definition.RenderAll(postgres.Service.Command, postgres.WithTargets(definition.Scope{}))
	if err != nil {
		t.Fatalf("unable to render the command: %s", err)
	}

	command := strings.Join(rendered, " ")
	for _, expected := range []string{"ssl=on", "ssl_cert_file=/certs/server.crt", "ssl_key_file=/certs/server.key"} {
		if !strings.Contains(command, expected) {
			t.Errorf("expected the server to be told %s, got %q", expected, command)
		}
	}

	// the certificates are read from wherever the service mounts them
	rendered, err = definition.RenderAll(postgres.Service.Command, postgres.WithTargets(definition.Scope{Target: map[string]string{"certs": "/tls"}}))
	if err != nil {
		t.Fatalf("unable to render the command: %s", err)
	}

	command = strings.Join(rendered, " ")
	for _, expected := range []string{"ssl_cert_file=/tls/server.crt", "ssl_key_file=/tls/server.key"} {
		if !strings.Contains(command, expected) {
			t.Errorf("expected the server to be told %s, got %q", expected, command)
		}
	}

	// nothing runs after the service is up, because nothing needs to
	if postgres.Dokku.Hooks.PostCreate != nil {
		t.Error("expected nothing to run after the service is up")
	}

	if postgres.Dokku.Hooks.PreCreate == nil {
		t.Error("expected the certificate to be made before the service runs")
	}
}

// Every postgres definition turns ssl on, so every one of them has to hand out
// its certificate and document how a client uses it. The certificate is read
// from wherever the service mounts it, as the server does.
func TestEveryPostgresDefinitionDocumentsItsCertificate(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	names := loaded.NamesFor("postgres")
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			postgres, _ := loaded.Definition(name)
			certificate, ok := postgres.Dokku.CustomCommands["certificate"]
			if !ok {
				t.Fatal("expected a certificate command")
			}

			for target, expected := range map[string]string{"": "/certs/server.crt", "/tls": "/tls/server.crt"} {
				scope := definition.Scope{}
				if target != "" {
					scope.Target = map[string]string{"certs": target}
				}

				rendered, err := definition.RenderAll(certificate.Exec, postgres.WithTargets(scope))
				if err != nil {
					t.Fatalf("unable to render the command: %s", err)
				}

				if strings.Join(rendered, " ") != "cat "+expected {
					t.Errorf("expected the certificate to be read from %s, got %q", expected, rendered)
				}
			}

			documented := map[string]bool{}
			for _, section := range postgres.Dokku.Documentation {
				documented[section.Title] = true
			}

			if !documented["Encrypting connections with TLS"] {
				t.Error("expected the tls section")
			}

			// the flavors' images share the official image's entrypoint, so
			// every one of them reads the initdb arguments the section names
			if !documented["Choosing the database encoding and locale"] {
				t.Error("expected the encoding section")
			}
		})
	}

	if expected := postgresDirectories(t); !slices.Equal(names, expected) {
		t.Errorf("expected the postgres definitions %v, got %v", expected, names)
	}
}

// Rethinkdb is the first definition with more ports than a name to spare, and
// the one everything addresses is neither the lowest numbered nor the first the
// bash plugin listed. Naming them is what stops readiness waiting on the
// administrative web page instead of the port a driver connects on.
func TestRethinkdbAddressesTheDriverPort(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	rethinkdb, ok := loaded.Definition("rethinkdb")
	if !ok {
		t.Fatal("expected a rethinkdb definition")
	}

	primary, ok := rethinkdb.PrimaryPort()
	if !ok {
		t.Fatal("expected a primary port")
	}

	if primary.Target != 28015 {
		t.Errorf("expected the driver port, got %d", primary.Target)
	}

	wait, ok := rethinkdb.PortFor(rethinkdb.Dokku.Wait)
	if !ok {
		t.Fatalf("expected the wait port %q to be named", rethinkdb.Dokku.Wait)
	}

	if wait.Target != 28015 {
		t.Errorf("expected readiness on the driver port, got %d", wait.Target)
	}

	for _, name := range []string{"native", "cluster", "http"} {
		if _, ok := rethinkdb.PortFor(name); !ok {
			t.Errorf("expected a port named %s", name)
		}
	}
}

// The bash plugin offers connect and then fails with "Not yet implemented"
// once it has been called. A definition says the same thing by leaving the
// command out, which is a refusal rather than a failure.
func TestRethinkdbOffersNothingItCannotDo(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	rethinkdb, ok := loaded.Definition("rethinkdb")
	if !ok {
		t.Fatal("expected a rethinkdb definition")
	}

	for _, subcommand := range []string{"connect", "export", "import", "clone", "backup"} {
		if rethinkdb.Implements(subcommand) {
			t.Errorf("expected rethinkdb not to implement %s", subcommand)
		}
	}

	// the image starts with an open admin account, so there is no credential
	// to generate and none in the url
	if len(rethinkdb.Dokku.Secrets) != 0 {
		t.Errorf("expected no secrets, got %v", rethinkdb.Dokku.Secrets)
	}

	// the queries a reset needs go through the administrative endpoint, which
	// needs no client
	if !rethinkdb.Implements("reset") {
		t.Error("expected rethinkdb to implement reset")
	}
}

// Every datastore that keeps data can have it deleted. nats and pushpin keep
// none - nats holds no messages without jetstream, and pushpin only proxies - so
// a reset of either would be a restart, and they say so by leaving it out.
func TestEveryDatastoreWithDataCanBeReset(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	stateless := map[string]bool{"nats": true, "pushpin": true}
	for _, name := range loaded.Names() {
		t.Run(name, func(t *testing.T) {
			parsed, _ := loaded.Definition(name)
			if implements := parsed.Implements("reset"); implements == stateless[parsed.Dokku.Plugin] {
				t.Errorf("expected reset to be implemented=%t, got %t", !stateless[parsed.Dokku.Plugin], implements)
			}
		})
	}
}

// Every datastore that exports a server able to hold more than one database
// can export every one of them, which is what its backups hold. redis dumps
// the whole server already, so it has nothing more to offer.
func TestEveryDatastoreWithManyDatabasesExportsThemAll(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	many := map[string]bool{
		"cassandra":  true,
		"clickhouse": true,
		"couchdb":    true,
		"documentdb": true,
		"gel":        true,
		"mariadb":    true,
		"mongo":      true,
		"mysql":      true,
		"postgres":   true,
		"seaweedfs":  true,
	}
	for _, name := range loaded.Names() {
		t.Run(name, func(t *testing.T) {
			parsed, _ := loaded.Definition(name)
			if exports := parsed.ExportsAllDatabases(); exports != many[parsed.Dokku.Plugin] {
				t.Errorf("expected every database to be exported=%t, got %t", many[parsed.Dokku.Plugin], exports)
			}
		})
	}
}

// Only the datastores a java app reaches through a jdbc driver hand one over,
// and every definition of such a datastore does, so that link --jdbc does not
// start being refused once a service is upgraded onto another major
func TestEveryDatastoreWithAJDBCDriverDeclaresIt(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	drivers := map[string]bool{
		"mariadb":  true,
		"mysql":    true,
		"postgres": true,
	}
	for _, name := range loaded.Names() {
		t.Run(name, func(t *testing.T) {
			parsed, _ := loaded.Definition(name)
			if declared := parsed.Dokku.JDBC != nil; declared != drivers[parsed.Dokku.Plugin] {
				t.Errorf("expected jdbc to be declared=%t, got %t", drivers[parsed.Dokku.Plugin], declared)
			}
		})
	}
}

// The jdbc url names the account the dsn does, with the password escaped for
// the querystring it sits in rather than for userinfo
func TestJDBCNamesTheAccountTheDSNDoes(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	tests := []struct {
		name     string
		host     string
		port     int
		url      string
		username string
	}{
		{
			name:     "postgres-18",
			host:     "dokku-postgres-lollipop",
			port:     5432,
			url:      "jdbc:postgresql://dokku-postgres-lollipop:5432/lollipop?user=postgres&password=hun%26ter%3D2",
			username: "postgres",
		},
		{
			name:     "mysql",
			host:     "dokku-mysql-lollipop",
			port:     3306,
			url:      "jdbc:mysql://dokku-mysql-lollipop:3306/lollipop?user=mysql&password=hun%26ter%3D2",
			username: "mysql",
		},
		{
			name:     "mariadb",
			host:     "dokku-mariadb-lollipop",
			port:     3306,
			url:      "jdbc:mariadb://dokku-mariadb-lollipop:3306/lollipop?user=mariadb&password=hun%26ter%3D2",
			username: "mariadb",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			found, ok := loaded.Definition(test.name)
			if !ok {
				t.Fatalf("expected a %s definition", test.name)
			}

			scope := found.WithDefaultAccount(definition.Scope{
				Database: "lollipop",
				Host:     test.host,
				Secret:   map[string]string{"password": "hun&ter=2"},
				Port:     map[string]int{"native": test.port},
			})

			for _, check := range []struct {
				body     string
				expected string
			}{
				{found.Dokku.JDBC.URL, test.url},
				{found.Dokku.JDBC.Username, test.username},
				{found.Dokku.JDBC.Password, "hun&ter=2"},
			} {
				actual, err := definition.Render(check.body, scope)
				if err != nil {
					t.Fatalf("unable to render %q: %s", check.body, err)
				}

				if actual != check.expected {
					t.Errorf("expected %q, got %q", check.expected, actual)
				}
			}
		})
	}
}

// The every-database dumps are written once and copied to every postgres
// definition, as the reset is, so that no major or flavor dumps them otherwise.
func TestEveryDatabaseDumpsAreTheSameForPostgres(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	script := func(name string, verb string) string {
		t.Helper()

		parsed, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected a %s definition", name)
		}

		command := parsed.Dokku.Commands[verb].AllDatabases
		if command == nil || len(command.Exec) < 3 || command.Exec[0] != "sh" {
			t.Fatalf("expected %s to %s every database with an inline script", name, verb)
		}

		return command.Exec[2]
	}

	postgres := loaded.NamesFor("postgres")
	for _, verb := range []string{"export", "import"} {
		for _, name := range postgres[1:] {
			if script(name, verb) != script(postgres[0], verb) {
				t.Errorf("expected %s to %s every database as %s does", name, verb, postgres[0])
			}
		}
	}
}

// Issue 463: an export left out who owned what and what they were granted, and
// an import gave everything to postgres. Every definition keeps both, and
// decides whether the service has the roles for them in the same way.
func TestPostgresDumpsKeepOwnersAndGrants(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	// what an import does before it touches the database
	checksRoles := func(script string) string {
		check, _, _ := strings.Cut(script, "\nfi\n")
		return check
	}

	expected := ""
	for _, name := range loaded.NamesFor("postgres") {
		t.Run(name, func(t *testing.T) {
			found, _ := loaded.Definition(name)
			exports, imports := found.Dokku.Commands["export"], found.Dokku.Commands["import"]

			for verb, exec := range map[string][]string{"export": exports.Exec, "export.all_databases": exports.AllDatabases.Exec} {
				script := strings.Join(exec, " ")
				for _, flag := range []string{"--no-owner", "--no-acl"} {
					if strings.Contains(script, flag) {
						t.Errorf("expected %s to run pg_dump without %s", verb, flag)
					}
				}
			}

			if len(imports.Exec) < 3 || imports.Exec[0] != "sh" {
				t.Fatalf("expected import to be an inline script, got %q", imports.Exec)
			}

			check := checksRoles(imports.Exec[2])
			if !strings.Contains(check, `set -- -O -x "$@"`) {
				t.Errorf("expected import to leave the owners and grants out when the service lacks a role, got %q", check)
			}

			if expected == "" {
				expected = check
			}
			if check != expected {
				t.Errorf("expected import to check the roles as every other definition does, got %q", check)
			}
		})
	}
}

// The locale columns of pg_database differ by major: fourteen has none of them,
// fifteen and sixteen call the icu locale daticulocale, sixteen adds the icu
// rules and seventeen renames the locale to datlocale. A script naming any of
// them as a column fails outright on every major that lacks it, which is how
// backing up a postgres 15 service broke, so they are only ever read by name
// from the row as json, where a missing one is null.
func TestPostgresReadsTheLocaleOfEveryMajor(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	columns := []string{"datlocprovider", "datlocale", "daticulocale", "daticurules"}
	for _, name := range loaded.NamesFor("postgres") {
		t.Run(name, func(t *testing.T) {
			found, _ := loaded.Definition(name)

			scripts := map[string]string{"reset": strings.Join(found.Dokku.Commands["reset"].Exec, "\n")}
			if export := found.Dokku.Commands["export"].AllDatabases; export != nil {
				scripts["export.all_databases"] = strings.Join(export.Exec, "\n")
			}

			for verb, script := range scripts {
				if !strings.Contains(script, "to_jsonb(d) AS fields") {
					t.Errorf("expected %s to read pg_database as json", verb)
				}

				bare := script
				for _, column := range columns {
					bare = strings.ReplaceAll(bare, "fields ->> '"+column+"'", "")
				}

				for _, column := range columns {
					if strings.Contains(bare, column) {
						t.Errorf("expected %s to read %s from the json row rather than as a column", verb, column)
					}
				}
			}
		})
	}
}

// A reset is written once and copied to every definition that runs it, since a
// definition embeds what it runs rather than pointing at another's. A copy that
// drifted would leave one major or flavor deleting its data differently.
func TestResetsAreTheSameWhereTheDatastoreIs(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	resetScript := func(name string) string {
		t.Helper()

		parsed, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected a %s definition", name)
		}

		reset, ok := parsed.Dokku.Commands["reset"]
		if !ok {
			t.Fatalf("expected %s to declare a reset", name)
		}

		// the script, without the label and the arguments after it
		if len(reset.Exec) < 3 || reset.Exec[0] != "sh" {
			t.Fatalf("expected %s to reset with an inline script, got %q", name, reset.Exec)
		}

		return reset.Exec[2]
	}

	rootfsScript := func(name string, path string) string {
		t.Helper()

		parsed, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected a %s definition", name)
		}

		contents, ok := parsed.Rootfs[path]
		if !ok {
			t.Fatalf("expected %s to ship %s", name, path)
		}

		return string(contents)
	}

	postgres := loaded.NamesFor("postgres")
	if expected := postgresDirectories(t); !slices.Equal(postgres, expected) {
		t.Errorf("expected the postgres definitions %v, got %v", expected, postgres)
	}
	for _, name := range postgres[1:] {
		if resetScript(name) != resetScript(postgres[0]) {
			t.Errorf("expected %s to reset as %s does", name, postgres[0])
		}
	}

	if resetScript("mariadb") != resetScript("mysql") {
		t.Error("expected mariadb to reset as mysql does")
	}

	elasticsearch := loaded.NamesFor("elasticsearch")
	if len(elasticsearch) != 3 {
		t.Errorf("expected three elasticsearch definitions, got %v", elasticsearch)
	}
	for _, name := range elasticsearch[1:] {
		path := "usr/local/bin/dokku-elasticsearch-reset"
		if rootfsScript(name, path) != rootfsScript(elasticsearch[0], path) {
			t.Errorf("expected %s to reset as %s does", name, elasticsearch[0])
		}
	}
}

// Pushpin has five ports and the one a linked app is handed is neither the
// first the bash plugin listed by number nor the one clients are served on.
// Naming them is what keeps the url and the readiness wait on the port an app
// publishes to.
func TestPushpinPublishesWhereTheUrlPoints(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	pushpin, ok := loaded.Definition("pushpin")
	if !ok {
		t.Fatal("expected a pushpin definition")
	}

	expected := map[string]int{
		"publish":   5561,
		"http":      7999,
		"push":      5560,
		"subscribe": 5562,
		"command":   5563,
	}

	for name, target := range expected {
		port, ok := pushpin.PortFor(name)
		if !ok {
			t.Errorf("expected a port named %s", name)
			continue
		}

		if port.Target != target {
			t.Errorf("expected %s on %d, got %d", name, target, port.Target)
		}
	}

	primary, ok := pushpin.PrimaryPort()
	if !ok {
		t.Fatal("expected a primary port")
	}

	if primary.Name != "publish" {
		t.Errorf("expected the publish port to be primary, got %s", primary.Name)
	}

	if pushpin.Dokku.Wait != "publish" {
		t.Errorf("expected readiness on the publish port, got %s", pushpin.Dokku.Wait)
	}

	// WEBSOCKET rather than PUSHPIN, which is not derivable from the name
	if pushpin.Dokku.Alias != "WEBSOCKET" {
		t.Errorf("expected WEBSOCKET, got %s", pushpin.Dokku.Alias)
	}
}

// The bash plugin puts the service's own name in the url while creating an
// account called omnisci, so the url it hands a linked app names a user that
// was never made. The account the post-create step makes is the one the url
// has to name.
func TestOmnisciNamesTheAccountItMakes(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	omnisci, ok := loaded.Definition("omnisci")
	if !ok {
		t.Fatal("expected an omnisci definition")
	}

	// the url names whichever account a link is made as, which is omnisci
	// unless the link names a user made in the service
	url, err := definition.Render(omnisci.Dokku.DSN, omnisci.WithDefaultAccount(definition.Scope{
		ServiceName: "lollipop",
		Database:    "lollipop",
		Host:        "dokku-omnisci-lollipop",
		Scheme:      omnisci.Dokku.Scheme,
		Secret:      map[string]string{"password": "hunter2"},
		Port:        map[string]int{"native": 6274},
	}))
	if err != nil {
		t.Fatalf("unable to render the url: %s", err)
	}

	if !strings.Contains(url, "://omnisci:") {
		t.Errorf("expected the url to name the omnisci account, got %q", url)
	}

	if strings.Contains(omnisci.Dokku.DSN, "ServiceName") {
		t.Errorf("expected the url not to name the service, got %q", omnisci.Dokku.DSN)
	}

	if omnisci.Dokku.Hooks.PostCreate == nil {
		t.Fatal("expected the account and the database to be made after the service answers")
	}
}

// The image ships one administrative account whose password is the same in
// every installation of it. The bash plugin writes that password to disk and
// then sets the password to what it just read, so it never changes: a
// generated one is what makes the step it already meant to take a real one.
func TestOmnisciGeneratesItsRootPassword(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	omnisci, ok := loaded.Definition("omnisci")
	if !ok {
		t.Fatal("expected an omnisci definition")
	}

	root, ok := omnisci.Dokku.Secrets["root_password"]
	if !ok {
		t.Fatal("expected a root password to be generated")
	}

	if root.File != "ROOTPASSWORD" {
		t.Errorf("expected ROOTPASSWORD, got %s", root.File)
	}

	if root.Length == 0 {
		t.Error("expected a generated length rather than a fixed value")
	}

	// what --root-password is handed down as
	if root.Env != "SERVICE_ROOT_PASSWORD" {
		t.Errorf("expected --root-password to be wired up, got %q", root.Env)
	}

	// the password that ships with the image belongs in the script that has to
	// authenticate with it once, not in anything that is written to disk
	for name, secret := range omnisci.Dokku.Secrets {
		if secret.Length == 0 {
			t.Errorf("expected %s to be generated", name)
		}
	}
}

// Graphite is the definition the port names were introduced for: it has five,
// the one a linked app is handed is not the one readiness waits on, and the
// bash plugin distinguishes them only by position in a list.
func TestGraphiteNamesEveryPortItNeeds(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	graphite, ok := loaded.Definition("graphite")
	if !ok {
		t.Fatal("expected a graphite definition")
	}

	expected := map[string]int{
		"statsd":       8125,
		"statsd_admin": 8126,
		"web":          80,
		"web_alt":      81,
		"carbon":       2003,
	}

	for name, target := range expected {
		port, ok := graphite.PortFor(name)
		if !ok {
			t.Errorf("expected a port named %s", name)
			continue
		}

		if port.Target != target {
			t.Errorf("expected %s on %d, got %d", name, target, port.Target)
		}
	}

	// the url is the metrics port and readiness is grafana, which is the third
	// entry in the list the bash plugin has to count along
	primary, ok := graphite.PrimaryPort()
	if !ok {
		t.Fatal("expected a primary port")
	}

	if primary.Name != "statsd" {
		t.Errorf("expected statsd to be primary, got %s", primary.Name)
	}

	wait, ok := graphite.PortFor(graphite.Dokku.Wait)
	if !ok {
		t.Fatal("expected the wait port to be named")
	}

	if wait.Target != 80 {
		t.Errorf("expected readiness on grafana, got %d", wait.Target)
	}

	// what an exposed service publishes it over, so a client off the host that
	// sends metrics reaches it
	statsd, _ := graphite.PortFor("statsd")
	if statsd.Protocol != "udp" {
		t.Errorf("expected statsd to be recorded as udp, got %q", statsd.Protocol)
	}
}

// The config directory info reports is where carbon reads its configuration
// from, and is filled with the files the image ships before the mount hides
// them. The bash plugin made the directory and never mounted it, so nothing
// written there reached carbon.
func TestGraphiteMountsItsConfig(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	graphite, ok := loaded.Definition("graphite")
	if !ok {
		t.Fatal("expected a graphite definition")
	}

	mounted := false
	for _, volume := range graphite.Service.Volumes {
		if volume.Source == "{{ .HostRoot }}/config" && volume.Target == "/opt/graphite/conf" {
			mounted = true
		}
	}
	if !mounted {
		t.Errorf("expected the config directory to be mounted at /opt/graphite/conf, got %v", graphite.Service.Volumes)
	}

	hook := graphite.Dokku.Hooks.PreCreate
	if hook == nil {
		t.Fatal("expected a pre_create hook")
	}

	seeded := false
	for _, volume := range hook.Volumes {
		if volume.Source == "{{ .HostRoot }}/config" {
			seeded = true
		}
	}
	if !seeded {
		t.Errorf("expected the pre_create hook to mount the config directory, got %v", hook.Volumes)
	}

	// without -n a rebuild would put back what an operator changed
	if exec := strings.Join(hook.Exec, " "); !strings.Contains(exec, "cp -n /opt/graphite/conf/") {
		t.Errorf("expected the image's config to be copied without overwriting anything, got %q", exec)
	}
}

// Grafana loads the dashboards a graphite service starts with from its own
// provisioning directory. The image ships dashboards too, but nothing loads
// them, so a service the bash plugin made had a datasource and nothing to look
// at it with.
func TestGraphiteProvisionsDashboards(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	graphite, ok := loaded.Definition("graphite")
	if !ok {
		t.Fatal("expected a graphite definition")
	}

	// where grafana 13 reads its provisioning from, below the homepath the
	// image starts it with
	provider, ok := graphite.Rootfs["usr/share/grafana/conf/provisioning/dashboards/dokku.yaml"]
	if !ok {
		t.Fatalf("expected a dashboard provider, got %v", keys(graphite.Rootfs))
	}

	var config struct {
		Providers []struct {
			Folder         string `yaml:"folder"`
			Type           string `yaml:"type"`
			AllowUIUpdates bool   `yaml:"allowUiUpdates"`
			Options        struct {
				Path string `yaml:"path"`
			} `yaml:"options"`
		} `yaml:"providers"`
	}
	if err := yaml.Unmarshal(provider, &config); err != nil {
		t.Fatalf("unable to parse the dashboard provider: %s", err)
	}
	if len(config.Providers) != 1 {
		t.Fatalf("expected one provider, got %d", len(config.Providers))
	}

	// the files are mounted read only and written again with each container,
	// so a change saved in grafana could not be kept
	found := config.Providers[0]
	if found.Type != "file" || found.Folder != "Dokku" || found.AllowUIUpdates {
		t.Errorf("expected a file provider into the Dokku folder that refuses edits, got %+v", found)
	}

	dashboards := map[string]map[string]any{}
	for name, contents := range graphite.Rootfs {
		if path.Ext(name) != ".json" {
			continue
		}

		if "/"+path.Dir(name) != found.Options.Path {
			t.Errorf("expected %s to be in the provider's path %s", name, found.Options.Path)
		}

		var dashboard map[string]any
		if err := json.Unmarshal(contents, &dashboard); err != nil {
			t.Fatalf("unable to parse %s: %s", name, err)
		}
		dashboards[name] = dashboard
	}

	if len(dashboards) == 0 {
		t.Fatal("expected at least one dashboard")
	}

	uids := map[string]string{}
	for name, dashboard := range dashboards {
		uid, _ := dashboard["uid"].(string)
		if uid == "" {
			t.Errorf("expected %s to have a fixed uid", name)
		}
		if other, ok := uids[uid]; ok {
			t.Errorf("expected %s and %s to have different uids, both have %s", name, other, uid)
		}
		uids[uid] = name

		// the datasource the image adds has a uid of its own on every service,
		// so a panel names it through a variable rather than by uid
		templating, _ := dashboard["templating"].(map[string]any)
		variables, _ := templating["list"].([]any)
		picked := false
		for _, raw := range variables {
			variable, _ := raw.(map[string]any)
			if variable["name"] == "datasource" && variable["type"] == "datasource" && variable["query"] == "graphite" {
				picked = true
			}
		}
		if !picked {
			t.Errorf("expected %s to have a graphite datasource variable", name)
		}

		panels, _ := dashboard["panels"].([]any)
		for _, raw := range panels {
			panel, _ := raw.(map[string]any)
			if panel["type"] == "row" {
				continue
			}

			datasource, _ := panel["datasource"].(map[string]any)
			if datasource["uid"] != "${datasource}" {
				t.Errorf("expected panel %q in %s to use the datasource variable, got %v", panel["title"], name, panel["datasource"])
			}
		}
	}
}

// Every service the bash plugin creates gets an empty grafana password: it
// passes GRAPHITE_PASSWORD from a variable its create function never assigns.
func TestGraphitePassesThePasswordItGenerates(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	graphite, ok := loaded.Definition("graphite")
	if !ok {
		t.Fatal("expected a graphite definition")
	}

	secret, ok := graphite.Dokku.Secrets["password"]
	if !ok {
		t.Fatal("expected a password to be generated")
	}

	if secret.File != "PASSWORD" {
		t.Errorf("expected PASSWORD, got %s", secret.File)
	}

	password, ok := graphite.Service.Environment["GRAPHITE_PASSWORD"]
	if !ok {
		t.Fatal("expected the password to reach the container")
	}

	if !strings.Contains(password, ".Secret.password") {
		t.Errorf("expected the generated password, got %q", password)
	}

	// STATSD, which is not derivable from the datastore's name
	if graphite.Dokku.Alias != "STATSD" || graphite.Dokku.Variable != "STATSD" {
		t.Errorf("expected STATSD, got alias %s and variable %s", graphite.Dokku.Alias, graphite.Dokku.Variable)
	}
}

// Graphite is the one definition with a udp port, and the one that shows why
// readiness and the url are separate questions: the port an app sends metrics
// to cannot be probed by connecting to it, so a tcp port is named to wait on
// instead. A definition that did not do that is refused at parse.
func TestGraphiteWaitsOnAPortThatCanBeProbed(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	graphite, ok := loaded.Definition("graphite")
	if !ok {
		t.Fatal("expected a graphite definition")
	}

	primary, ok := graphite.PrimaryPort()
	if !ok {
		t.Fatal("expected a primary port")
	}

	if primary.Protocol != definition.ProtocolUDP {
		t.Errorf("expected the primary port to speak udp, got %q", primary.Protocol)
	}

	wait, ok := graphite.WaitPort()
	if !ok {
		t.Fatal("expected a wait port")
	}

	if wait.Protocol == definition.ProtocolUDP {
		t.Errorf("expected readiness on a port it can connect to, got %s", wait.Name)
	}

	if wait.Name == primary.Name {
		t.Error("expected readiness to be somewhere other than the metrics port")
	}
}

// Every other definition leaves the protocol unset, which is tcp. This is the
// check that a definition does not pick up a udp port by accident, since a udp
// port is now refused as a readiness target and would fail to load.
func TestEveryDefinitionCanBeWaitedFor(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for _, name := range loaded.Names() {
		found, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected a %s definition", name)
		}

		wait, ok := found.WaitPort()
		if !ok {
			continue
		}

		if wait.Protocol == definition.ProtocolUDP {
			t.Errorf("%s would wait on a udp port", name)
		}
	}
}

// Graphite is the only definition that needs root for part of what it does, and
// the split is the point: the script that runs on the host is unprivileged and
// ships in bin/, and only the part that writes under /etc is privileged.
func TestGraphiteSplitsThePrivilegedPart(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	graphite, ok := loaded.Definition("graphite")
	if !ok {
		t.Fatal("expected a graphite definition")
	}

	if _, ok := graphite.Privileged["nginx"]; !ok {
		t.Errorf("expected a privileged nginx helper, got %v", graphite.Privileged)
	}

	for _, name := range []string{"nginx-expose", "nginx-unexpose"} {
		script, ok := graphite.Scripts[name]
		if !ok {
			t.Fatalf("expected graphite to ship %s on the host", name)
		}

		// the unprivileged half asks for root rather than assuming it
		if !strings.Contains(string(script), "sudo ") {
			t.Errorf("expected %s to reach root through the helper", name)
		}

		declared, ok := graphite.CommandFor(name)
		if !ok {
			t.Fatalf("expected %s to be declared", name)
		}

		if declared.Mode != definition.ModeHost {
			t.Errorf("expected %s to run on the host, got %q", name, declared.Mode)
		}

		if declared.Description == "" {
			t.Errorf("expected %s to be documented", name)
		}
	}

	// and they are extra commands rather than base verbs, so they reach users
	// through invoke and no other datastore has to refuse them
	if _, base := graphite.Dokku.Commands["nginx-expose"]; base {
		t.Error("expected nginx-expose to be a custom command rather than a base verb")
	}

	if !graphite.ImplementsCustom("nginx-expose") {
		t.Error("expected graphite to implement nginx-expose")
	}
}

// Graphite and seaweedfs each ship one, to put the web ui they run behind the
// host's nginx. Nothing else does, so the mechanism grants root to exactly
// those scripts in the whole registry.
func TestOnlyGraphiteAndSeaweedFSShipAPrivilegedScript(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for _, name := range loaded.Names() {
		found, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected a %s definition", name)
		}

		if len(found.Privileged) > 0 && name != "graphite" && name != "seaweedfs" {
			t.Errorf("%s ships a privileged script, which needs saying out loud", name)
		}
	}
}

// Solr is the only datastore that implements a dokku trigger. dokku finds a
// trigger by the name of a file in the plugin directory, so a plugin ships one
// either way; what the definition carries is the work, so that the file can be
// generated rather than written by hand.
func TestSolrImplementsThePostExtractTrigger(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for _, variant := range []string{"solr-7", "solr-8"} {
		t.Run(variant, func(t *testing.T) {
			solr, ok := loaded.Definition(variant)
			if !ok {
				t.Fatalf("expected a %s definition", variant)
			}

			declared, ok := solr.TriggerFor("post-extract")
			if !ok {
				t.Fatalf("expected %s to implement post-extract, got %v", variant, solr.TriggerNames())
			}

			// on the host: the build it reads is a host directory, and the core
			// it writes to is the host side of a bind mount
			if declared.Mode != definition.ModeHost {
				t.Errorf("expected the trigger to run on the host, got %q", declared.Mode)
			}

			if _, ok := solr.Scripts["post-extract"]; !ok {
				t.Errorf("expected %s to ship the script it runs, got %v", variant, solr.Scripts)
			}

			// dokku passes the app, the directory and the revision, in that order
			names := []string{}
			for _, argument := range declared.Arguments {
				names = append(names, argument.Name)
			}

			if strings.Join(names, ",") != "app,directory,revision" {
				t.Errorf("expected the arguments dokku passes, got %v", names)
			}
		})
	}
}

// Nothing else implements one, so the mechanism is exercised by exactly one
// datastore and every other plugin ships no trigger file at all.
func TestOnlySolrImplementsATrigger(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for _, name := range loaded.Names() {
		found, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected a %s definition", name)
		}

		if len(found.TriggerNames()) > 0 && !strings.HasPrefix(name, "solr") {
			t.Errorf("%s implements a trigger, which needs saying out loud", name)
		}
	}
}

// writeOverride lays out one definition in a plugin checkout.
func writeOverride(t *testing.T, pluginDir string, name string, plugin string, image string) {
	t.Helper()

	definitionDir := filepath.Join(pluginDir, "datastore", name)
	if err := os.MkdirAll(definitionDir, 0755); err != nil {
		t.Fatalf("unable to create %s: %s", definitionDir, err)
	}

	compose := fmt.Sprintf(`
services:
  %s:
    image: "{{ .Image }}:{{ .ImageVersion }}"
    ports:
      - name: native
        target: 6379
        primary: true
x-dokku:
  plugin: %s
  title: Shipped
  scheme: %s
  alias: SHIPPED
  dsn: "{{ .Scheme }}://{{ .Host }}:{{ .Port.native }}"
  wait: native
`, plugin, plugin, plugin)

	files := map[string]string{
		"docker-compose.yml": compose,
		"Dockerfile":         fmt.Sprintf("ARG IMAGE=%s\nFROM ${IMAGE}\n", image),
	}
	for filename, contents := range files {
		if err := os.WriteFile(filepath.Join(definitionDir, filename), []byte(contents), 0644); err != nil {
			t.Fatalf("unable to write %s: %s", filename, err)
		}
	}
}

// A plugin that ships definitions ships all of them. Replacing only the ones it
// happens to name would leave a service pinned to an embedded variant running a
// definition its plugin never shipped and cannot see.
func TestAnOverrideReplacesTheWholeDatastore(t *testing.T) {
	pluginDir := t.TempDir()
	writeOverride(t, pluginDir, "postgres-18", "postgres", "postgres:18.4")

	loaded, err := Load(LoadInput{PluginDir: pluginDir})
	if err != nil {
		t.Fatalf("unable to load with an override: %s", err)
	}

	if _, ok := loaded.Definition("postgres-17"); ok {
		t.Error("expected the embedded postgres-17 to be dropped for a plugin shipping its own postgres")
	}

	if names := loaded.NamesFor("postgres"); len(names) != 1 || names[0] != "postgres-18" {
		t.Errorf("expected only the shipped postgres-18, got %v", names)
	}

	shipped, ok := loaded.Definition("postgres-18")
	if !ok || shipped.Dokku.Title != "Shipped" {
		t.Error("expected the plugin's own postgres-18")
	}
}

// A plugin may support fewer or differently named versions than the binary does,
// and a definition it ships is reachable whatever it is called. Before the
// replacement rule a checkout shipping an unversioned name loaded it, sorted it
// first, and never selected it.
func TestAnOverrideNamedWithoutAVersionIsStillSelected(t *testing.T) {
	pluginDir := t.TempDir()
	writeOverride(t, pluginDir, "postgres", "postgres", "postgres:18.4")

	loaded, err := Load(LoadInput{PluginDir: pluginDir})
	if err != nil {
		t.Fatalf("unable to load with an override: %s", err)
	}

	for _, imageVersion := range []string{"", "17.8", "18.4"} {
		found, err := loaded.For("postgres", imageVersion)
		if err != nil {
			t.Fatalf("unable to resolve postgres at %q: %s", imageVersion, err)
		}

		if found.Name != "postgres" {
			t.Errorf("expected the shipped postgres at %q, got %s", imageVersion, found.Name)
		}
	}
}

// A plugin ships the definitions for its own datastore and no other. Without
// this a redis checkout could add a postgres definition and the redis plugin
// would answer for a datastore it does not install or document.
func TestOverridesMustAgreeOnThePlugin(t *testing.T) {
	pluginDir := t.TempDir()
	writeOverride(t, pluginDir, "redis", "redis", "redis:8.8.0")
	writeOverride(t, pluginDir, "postgres-18", "postgres", "postgres:18.4")

	_, err := Load(LoadInput{PluginDir: pluginDir})
	if err == nil {
		t.Fatal("expected a checkout mixing datastores to be refused")
	}

	if !strings.Contains(err.Error(), "one datastore") {
		t.Errorf("expected the error to explain the rule, got %q", err)
	}
}

// The directory name is not the rule: a plugin may name its definition anything,
// and for a variant the name is not the plugin's name anyway.
func TestAnOverrideDirectoryNeedNotMatchThePlugin(t *testing.T) {
	pluginDir := t.TempDir()
	writeOverride(t, pluginDir, "keydb", "redis", "eqalpha/keydb:6.3.4")

	loaded, err := Load(LoadInput{PluginDir: pluginDir})
	if err != nil {
		t.Fatalf("unable to load a differently named definition: %s", err)
	}

	found, err := loaded.For("redis", "")
	if err != nil {
		t.Fatalf("unable to resolve redis: %s", err)
	}

	if found.Name != "keydb" {
		t.Errorf("expected the shipped keydb definition, got %s", found.Name)
	}
}

// An override taking a name another datastore already holds would leave that
// datastore pointing at a definition that is not its own.
func TestAnOverrideCannotTakeAnotherDatastoresName(t *testing.T) {
	pluginDir := t.TempDir()
	writeOverride(t, pluginDir, "mongo", "redis", "redis:8.8.0")

	_, err := Load(LoadInput{PluginDir: pluginDir})
	if err == nil {
		t.Fatal("expected a name another datastore holds to be refused")
	}

	if !strings.Contains(err.Error(), "already named this") {
		t.Errorf("expected the error to name the collision, got %q", err)
	}
}

// A datastore split by major version keeps one definition per major so that a
// service created on an older one goes on running it. That only holds while each
// of those definitions stays inside its own major: postgres-17 pinned to
// postgres 19 would be a service that asked for 17 and got a data directory
// nineteen expects.
//
// The newest of each is deliberately not checked. It is the one a new service
// gets, it is free to move ahead, and solr-8 already runs solr 10 for that
// reason. A flavor is its own line of majors, so postgres-pgvector-pg17 is
// checked for staying on pg17 while postgres-pgvector-pg18 is its newest.
func TestAnOlderVariantStaysInsideItsMajor(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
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
					expected := parseVariant(name)

					actual, ok := tagMajor(found.DefaultImageVersion, expected.prefix)
					if !ok || actual != expected.major {
						t.Errorf("is pinned to %s, which is major %d rather than %d",
							found.DefaultImageVersion, actual, expected.major)
					}
				})
			}
		}
	}

	if checked == 0 {
		t.Error("expected at least one older variant to check")
	}
}

// Extra arguments are only declared where the tool reads its argv. redis and
// couchdb dump and load with scripts that never look at theirs, so declaring it
// there would drop an operator's arguments without a word.
func TestExtraArgsAreDeclaredWhereTheToolReadsThem(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	accepts := map[string]bool{
		// mongo's own mongodump and mongorestore, run beside the service
		"documentdb-pg17": true,
		"documentdb-pg18": true,
		"mariadb":         true,
		"mongo":           true,
		"mysql":           true,
		"postgres-14":     true,
		"postgres-15":     true,
		"postgres-16":     true,
		"postgres-17":     true,
		"postgres-18":     true,
		"postgres-19":     true,
		// the flavors run the same pg_dump and pg_restore, timescaledb's
		// restore stopping its background workers around it as well

		"postgres-pgvector-pg17":    true,
		"postgres-pgvector-pg18":    true,
		"postgres-pgvector-pg19":    true,
		"postgres-postgis-pg17":     true,
		"postgres-postgis-pg18":     true,
		"postgres-timescaledb-pg17": true,
		"postgres-timescaledb-pg18": true,
	}

	for _, name := range loaded.Names() {
		t.Run(name, func(t *testing.T) {
			parsed, ok := loaded.Definition(name)
			if !ok {
				t.Fatalf("%s is listed but does not resolve", name)
			}

			for _, verb := range []string{"export", "import"} {
				command, declared := parsed.CommandFor(verb)
				if accepts[name] && !declared {
					t.Errorf("expected %s to declare %s", name, verb)
				}

				if actual := declared && command.ExtraArgs; actual != accepts[name] {
					t.Errorf("expected %s %s to take extra arguments to be %t, got %t", name, verb, accepts[name], actual)
				}
			}
		})
	}
}

// The case the issue was opened for: a service named mysql was handed the
// server's own mysql database. Postgres is the other side of the line: its
// postgres database is only the default one, and a service named after it works.
func TestReservedNamesAreTheDatastoresOwnDatabases(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load: %s", err)
	}

	tests := []struct {
		definition string
		name       string
		reserved   bool
	}{
		{definition: "mysql", name: "mysql", reserved: true},
		{definition: "mariadb", name: "mysql", reserved: true},
		{definition: "postgres-17", name: "template1", reserved: true},
		{definition: "postgres-18", name: "template1", reserved: true},
		{definition: "postgres-17", name: "postgres", reserved: false},
		{definition: "postgres-18", name: "postgres", reserved: false},
		{definition: "mongo", name: "admin", reserved: true},
		{definition: "clickhouse", name: "default", reserved: false},
		{definition: "redis", name: "redis", reserved: false},
	}

	for _, test := range tests {
		t.Run(test.definition+"/"+test.name, func(t *testing.T) {
			parsed, ok := loaded.Definition(test.definition)
			if !ok {
				t.Fatalf("expected an embedded %s definition", test.definition)
			}

			reserved := false
			for _, name := range parsed.Dokku.ReservedNames {
				if name == test.name {
					reserved = true
				}
			}

			if reserved != test.reserved {
				t.Errorf("expected %s reserved to be %t, got %t (%v)", test.name, test.reserved, reserved, parsed.Dokku.ReservedNames)
			}
		})
	}
}

// A definition naming one of its volumes' paths reads it from the scope, so
// every template it has must render against the targets every service gets by
// default. Parsing checks the names; this checks they render.
func TestEveryDefinitionRendersWithItsDefaultTargets(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for _, name := range loaded.Names() {
		t.Run(name, func(t *testing.T) {
			found, ok := loaded.Definition(name)
			if !ok {
				t.Fatalf("expected a %s definition", name)
			}

			scope := definition.Scope{
				ServiceName: "lollipop",
				Database:    "lollipop",
				Image:       found.DefaultImage,
				Scheme:      found.Dokku.Scheme,
				Secret:      map[string]string{},
				Port:        map[string]int{},
				// every command is handed the databases and users the service
				// holds, and the databases and users commands the one they act on
				Args: map[string]string{
					"database":  "paintshop",
					"databases": "lollipop paintshop",
					"user":      "painter",
					"users":     "lollipop painter",
				},
			}
			for secret := range found.Dokku.Secrets {
				scope.Secret[secret] = "hunter2"
			}
			scope = found.WithDefaultAccount(scope)
			for _, port := range found.Service.Ports {
				scope.Port[port.Name] = port.Target
			}

			bodies := []string{found.Service.Image, found.Dokku.DSN}
			if users := found.Dokku.Users; users != nil {
				bodies = append(bodies, users.Default)
			}
			if jdbc := found.Dokku.JDBC; jdbc != nil {
				bodies = append(bodies, jdbc.URL, jdbc.Username, jdbc.Password)
			}
			bodies = append(bodies, found.Service.Command...)
			for _, value := range found.Service.Environment {
				bodies = append(bodies, value)
			}

			commands := []definition.Command{}
			for _, hook := range []*definition.Command{found.Dokku.Hooks.PreCreate, found.Dokku.Hooks.PostCreate} {
				if hook != nil {
					commands = append(commands, *hook)
				}
			}
			// an upgrade step is the one thing told where the old data went
			scope.PreviousData = "data.previous.20261001T000000"
			for _, group := range []map[string]definition.Command{found.Dokku.Commands, found.Dokku.CustomCommands, found.Dokku.Triggers, found.Dokku.Upgrade.From} {
				for _, command := range group {
					commands = append(commands, command)
				}
			}
			// a secret's change is the one thing told the value it changes to
			scope.NewSecret = "hunter3"
			for _, secret := range found.Dokku.Secrets {
				if secret.Change != nil {
					commands = append(commands, *secret.Change)
				}
			}
			if databases := found.Dokku.Databases; databases != nil {
				for _, command := range []*definition.Command{databases.Create, databases.Destroy} {
					if command != nil {
						commands = append(commands, *command)
					}
				}
			}
			if users := found.Dokku.Users; users != nil {
				for _, command := range []*definition.Command{users.Create, users.Destroy, users.Change} {
					if command != nil {
						commands = append(commands, *command)
					}
				}
			}
			for _, command := range commands {
				for _, argument := range command.Arguments {
					scope.Args[argument.Name] = "argument"
				}
				bodies = append(bodies, command.Exec...)
				for _, value := range command.Env {
					bodies = append(bodies, value)
				}
			}

			scope = found.WithTargets(scope)
			for _, body := range bodies {
				if _, err := definition.Render(body, scope); err != nil {
					t.Errorf("unable to render %q: %s", body, err)
				}
			}
		})
	}
}

// A volume's key is its source under the service root, and a service moves a
// volume by naming it, so renaming a source strands every service that moved
// that volume. Pinned here so that doing it is a decision rather than a side
// effect.
func TestVolumeKeysArePinned(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	postgres := []string{"data", "certs"}
	expected := map[string][]string{
		"artemis":                   {"data", "config", "certs"},
		"cassandra":                 {"data", "config", "certs"},
		"clickhouse":                {"config", "data"},
		"couchdb":                   {"config", "data"},
		"documentdb-pg17":           {"data"},
		"documentdb-pg18":           {"data"},
		"elasticmq":                 {"config/elasticmq.conf", "data"},
		"elasticsearch-7":           {"config", "data"},
		"elasticsearch-8":           {"config", "data"},
		"elasticsearch-9":           {"config", "data"},
		"etcd":                      {"data"},
		"gel-7":                     {"data", "certs"},
		"graphite":                  {"data/grafana", "data/whisper", "data/graphite-web/graphite.db", "config"},
		"kafka":                     {"data", "config", "secrets", "tools"},
		"mariadb":                   {"config", "data"},
		"meilisearch":               {"data"},
		"memcached":                 {},
		"mongo":                     {"config", "data", "configdb", "initdb"},
		"mysql":                     {"config", "data"},
		"nats":                      {"config"},
		"neo4j":                     {"data", "logs", "config", "certs"},
		"omnisci":                   {"data"},
		"opensearch-2":              {"config", "data", "snapshots"},
		"opensearch-3":              {"config", "data", "snapshots"},
		"postgres-14":               postgres,
		"postgres-15":               postgres,
		"postgres-16":               postgres,
		"postgres-17":               postgres,
		"postgres-18":               postgres,
		"postgres-19":               postgres,
		"postgres-pgvector-pg17":    postgres,
		"postgres-pgvector-pg18":    postgres,
		"postgres-pgvector-pg19":    postgres,
		"postgres-postgis-pg17":     postgres,
		"postgres-postgis-pg18":     postgres,
		"postgres-timescaledb-pg17": postgres,
		"postgres-timescaledb-pg18": postgres,
		"pushpin":                   {"config"},
		"rabbitmq":                  {"config/rabbitmq.conf", "data", "certs", "config/tls.conf"},
		"redis":                     {"config", "data"},
		"qdrant":                    {"data", "snapshots"},
		"rethinkdb":                 {"data"},
		"seaweedfs":                 {"data", "config"},
		"solr-7":                    {"data"},
		"solr-8":                    {"data"},
		"typesense":                 {"config", "data"},
		"valkey":                    {"config", "data"},
		"vernemq":                   {"data", "config", "log", "certs"},
	}

	for _, name := range loaded.Names() {
		found, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected a %s definition", name)
		}

		keys, pinned := expected[name]
		if !pinned {
			t.Errorf("the %s definition's volume keys are not pinned here, got %v", name, found.VolumeKeys())
			continue
		}

		if strings.Join(found.VolumeKeys(), " ") != strings.Join(keys, " ") {
			t.Errorf("expected the %s definition's volumes to be %v, got %v", name, keys, found.VolumeKeys())
		}
	}
}

// A step migrating data in place is keyed by the definition a service is moved
// off, which has to be one of the same plugin at a lower major: pg_upgrade only
// goes forward, and a step keyed by a name the registry does not have would
// never run. The image it runs is the one published for that pair of majors.
func TestUpgradeStepsMoveForwardWithinAPlugin(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	steps := 0
	for _, name := range loaded.Names() {
		found, _ := loaded.Definition(name)
		for from, step := range found.Dokku.Upgrade.From {
			steps++
			t.Run(name+" from "+from, func(t *testing.T) {
				previous, ok := loaded.Definition(from)
				if !ok {
					t.Fatalf("expected %s to be a definition", from)
				}

				if previous.Dokku.Plugin != found.Dokku.Plugin {
					t.Errorf("expected %s to be a %s definition, got %s", from, found.Dokku.Plugin, previous.Dokku.Plugin)
				}

				before, after := parseVariant(from), parseVariant(name)
				if before.major == 0 || before.major >= after.major {
					t.Errorf("expected %s to be an older major than %s", from, name)
				}

				if expected := fmt.Sprintf(":%d-to-%d", before.major, after.major); !strings.HasSuffix(step.Image, expected) {
					t.Errorf("expected the step to run an image tagged %s, got %q", expected, step.Image)
				}
			})
		}
	}

	if steps == 0 {
		t.Error("expected at least one step migrating data in place")
	}
}

// Every postgres major on the official image is moved onto any newer one with
// pg_upgrade, where tianon publishes an image for that pair of majors, so each
// of them declares a step for every older one it has a pair from. The steps are
// one script, written once and copied: they differ only in the pair of majors
// the image is published for and in where the new major keeps its data, which
// moved up a directory in eighteen. A major whose pairs tianon no longer
// rebuilds keeps the steps it has, while their tags can still be pulled, but
// gains none onto a newer major.
func TestPostgresUpgradesInPlaceFromEveryOlderMajor(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	// the pairs tianon/postgres-upgrade publishes no image for, which a
	// service moved across is exported and imported for instead. Nothing onto
	// nineteen is published yet; once a pair is, its step is added and the pair
	// taken out of here
	unpublished := map[string]bool{
		"postgres-15 to postgres-19": true,
		"postgres-16 to postgres-19": true,
		"postgres-17 to postgres-19": true,
		"postgres-18 to postgres-19": true,
	}

	// the majors whose pairs tianon/postgres-upgrade no longer rebuilds, each
	// with the newest major it keeps a step onto. A service moved off one onto
	// anything newer is always exported and imported
	retired := map[int]int{
		14: 18,
	}

	plain := []string{}
	for _, name := range loaded.NamesFor("postgres") {
		if parseVariant(name).flavor == "" {
			plain = append(plain, name)
		}
	}

	if len(plain) < 2 {
		t.Fatalf("expected more than one plain postgres definition, got %v", plain)
	}

	// the step every other is held to: the newest major's from the one below
	// it, of the majors that declare one
	var expected definition.Command
	reference := ""
	for index := len(plain) - 1; index > 0 && reference == ""; index-- {
		found, _ := loaded.Definition(plain[index])
		if step, ok := found.Dokku.Upgrade.From[plain[index-1]]; ok {
			expected = step
			reference = plain[index] + " from " + plain[index-1]
		}
	}
	if reference == "" {
		t.Fatalf("expected a plain postgres definition to declare a step from the one below it, got none in %v", plain)
	}

	for index, name := range plain {
		found, _ := loaded.Definition(name)
		major := parseVariant(name).major

		dataNew := "/service/data"
		if major >= 18 {
			dataNew = fmt.Sprintf("/service/data/%d/docker", major)
		}

		for _, from := range plain[:index] {
			t.Run(name+" from "+from, func(t *testing.T) {
				step, ok := found.Dokku.Upgrade.From[from]
				if unpublished[from+" to "+name] {
					if ok {
						t.Errorf("expected %s to declare no step from %s, whose pair tianon does not publish", name, from)
					}
					return
				}

				if limit, isRetired := retired[parseVariant(from).major]; isRetired && major > limit {
					if ok {
						t.Errorf("expected %s to declare no step from %s, whose pairs tianon no longer rebuilds past %d", name, from, limit)
					}
					return
				}

				if !ok {
					t.Fatalf("expected %s to declare a step from %s", name, from)
				}

				if want := fmt.Sprintf("tianon/postgres-upgrade:%d-to-%d", parseVariant(from).major, major); step.Image != want {
					t.Errorf("expected the step to run %s, got %q", want, step.Image)
				}

				if step.Env["PGDATANEW"] != dataNew {
					t.Errorf("expected the new cluster at %s, got %q", dataNew, step.Env["PGDATANEW"])
				}

				if step.Env["PGDATAOLD"] != expected.Env["PGDATAOLD"] || len(step.Env) != len(expected.Env) {
					t.Errorf("expected the step to be given %v, got %v", expected.Env, step.Env)
				}

				if strings.Join(step.Exec, "\n") != strings.Join(expected.Exec, "\n") {
					t.Errorf("expected the step to run as %s does", reference)
				}

				if step.User != expected.User || fmt.Sprint(step.Volumes) != fmt.Sprint(expected.Volumes) {
					t.Errorf("expected the step to run as user %q with %v, got %q with %v", expected.User, expected.Volumes, step.User, step.Volumes)
				}
			})
		}

		for from := range found.Dokku.Upgrade.From {
			if parseVariant(from).flavor != "" {
				t.Errorf("expected %s to declare no step from the flavor %s, whose extensions the official image lacks", name, from)
			}
		}
	}
}

// Every postgres definition migrates the data of a service moved onto it, since
// none of them reads another's cluster, and every definition that migrates can
// remove the data a migration kept aside, the same way wherever it is declared.
func TestEveryMigratingDefinitionCleansUpTheSameWay(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for _, name := range loaded.NamesFor("postgres") {
		found, _ := loaded.Definition(name)
		if !found.Dokku.Upgrade.Migrate {
			t.Errorf("expected %s to migrate", name)
		}
	}

	var expected *definition.Command
	for _, name := range loaded.Names() {
		found, _ := loaded.Definition(name)
		if !found.Dokku.Upgrade.Migrate {
			continue
		}

		cleanup, ok := found.Dokku.CustomCommands["upgrade-cleanup"]
		if !ok {
			t.Errorf("expected %s to declare upgrade-cleanup", name)
			continue
		}

		if expected == nil {
			expected = &cleanup
			continue
		}

		if strings.Join(cleanup.Exec, "\n") != strings.Join(expected.Exec, "\n") || cleanup.User != expected.User || cleanup.Mode != expected.Mode {
			t.Errorf("expected %s to clean up as the others do", name)
		}
	}

	if expected == nil {
		t.Fatal("expected a definition that migrates")
	}

	// the data an upgrade kept aside is named data.<definition>.<timestamp>,
	// which is all the command may match: the data the service runs on is
	// beside it
	script := strings.Join(expected.Exec, " ")
	if !strings.Contains(script, "-name 'data.*'") || !strings.Contains(script, "-mindepth 1 -maxdepth 1") {
		t.Errorf("expected the cleanup to match only the directories an upgrade keeps, got %q", script)
	}
}

// A migration between postgres definitions carries every database and role, so
// every one of them dumps the whole cluster and replays it the same way: the
// export of one is the import of any other.
func TestPostgresMigratesTheWholeCluster(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	names := loaded.NamesFor("postgres")
	first, _ := loaded.Definition(names[0])
	for _, name := range names {
		found, _ := loaded.Definition(name)
		upgrade := found.Dokku.Upgrade
		if upgrade.Export == nil || upgrade.Import == nil {
			t.Fatalf("expected %s to declare an export and an import for a migration", name)
		}

		if upgrade.Export.Exec[0] != "pg_dumpall" {
			t.Errorf("expected %s to dump the whole cluster, got %q", name, upgrade.Export.Exec)
		}

		if strings.Join(upgrade.Export.Exec, " ") != strings.Join(first.Dokku.Upgrade.Export.Exec, " ") {
			t.Errorf("expected %s to export as %s does", name, names[0])
		}

		if strings.Join(upgrade.Import.Exec, "\n") != strings.Join(first.Dokku.Upgrade.Import.Exec, "\n") {
			t.Errorf("expected %s to import as %s does", name, names[0])
		}
	}
}

// A migration between postgres definitions is refused before anything is
// touched when the new image cannot restore the extensions the data runs, so
// every one of them reads and checks those the same way: what one requires is
// what any other checks.
func TestPostgresChecksAMigrationTheSameWay(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	names := loaded.NamesFor("postgres")
	first, _ := loaded.Definition(names[0])
	for _, name := range names {
		found, _ := loaded.Definition(name)
		upgrade := found.Dokku.Upgrade
		if upgrade.Requires == nil || upgrade.Check == nil {
			t.Fatalf("expected %s to declare a requires and a check for a migration", name)
		}

		if strings.Join(upgrade.Requires.Exec, "\n") != strings.Join(first.Dokku.Upgrade.Requires.Exec, "\n") {
			t.Errorf("expected %s to read what its data requires as %s does", name, names[0])
		}

		if strings.Join(upgrade.Check.Exec, "\n") != strings.Join(first.Dokku.Upgrade.Check.Exec, "\n") {
			t.Errorf("expected %s to check a migration as %s does", name, names[0])
		}
	}
}

// Every password a shipped datastore keeps can be changed once its service
// exists, since set refuses one that cannot and an operator would be left with
// a credential they can only replace by making the service again.
func TestEverySecretCanBeChanged(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for _, name := range loaded.Names() {
		found, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected a %s definition", name)
		}

		for secretName, secret := range found.Dokku.Secrets {
			if !secret.Changeable() {
				t.Errorf("expected the %s secret of %s to declare a change or a rebuild", secretName, name)
			}

			// the value it changes to is only of use to a change that is told it
			if secret.Change != nil {
				told := false
				for _, value := range secret.Change.Env {
					if strings.Contains(value, definition.NewSecretField) {
						told = true
					}
				}

				if !told {
					t.Errorf("expected the change of the %s secret of %s to be told the new value through its env", secretName, name)
				}
			}
		}
	}
}

// A password is changed the same way wherever a datastore is: postgres in every
// definition, mysql and mariadb as each other and for both their accounts, and
// omnisci for both of its accounts.
func TestSecretChangesAreTheSameWhereTheDatastoreIs(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	changeScript := func(name string, secret string) string {
		t.Helper()

		parsed, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected a %s definition", name)
		}

		change := parsed.Dokku.Secrets[secret].Change
		if change == nil {
			t.Fatalf("expected %s to change its %s with a command", name, secret)
		}

		// the script, without the label and the arguments after it
		if len(change.Exec) < 3 || change.Exec[0] != "sh" {
			t.Fatalf("expected %s to change its %s with an inline script, got %q", name, secret, change.Exec)
		}

		return change.Exec[2]
	}

	postgres := loaded.NamesFor("postgres")
	if expected := postgresDirectories(t); !slices.Equal(postgres, expected) {
		t.Errorf("expected the postgres definitions %v, got %v", expected, postgres)
	}
	for _, name := range postgres[1:] {
		if changeScript(name, "password") != changeScript(postgres[0], "password") {
			t.Errorf("expected %s to change its password as %s does", name, postgres[0])
		}
	}

	mysql := changeScript("mysql", "password")
	for _, pair := range [][2]string{{"mysql", "root_password"}, {"mariadb", "password"}, {"mariadb", "root_password"}} {
		if changeScript(pair[0], pair[1]) != mysql {
			t.Errorf("expected %s to change its %s as mysql changes its password", pair[0], pair[1])
		}
	}

	if changeScript("omnisci", "root_password") != changeScript("omnisci", "password") {
		t.Error("expected omnisci to change both of its passwords the same way")
	}
}

// A definition declares a service memory exactly when its templates read one,
// so a value that is recorded always reaches the datastore and one that would
// never reach it is refused. Every definition of a datastore declares it the
// same way, since an upgrade between them keeps the value a service has.
func TestServiceMemoryIsDeclaredWhereItIsRead(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	reads := regexp.MustCompile(`\{\{[^}]*\.ServiceMemory\b`)
	for _, name := range loaded.Names() {
		found, _ := loaded.Definition(name)
		declared := found.Dokku.ServiceMemory != nil
		if read := reads.Match(found.Compose); read != declared {
			t.Errorf("%s: expected reading .ServiceMemory (%t) to match declaring service_memory (%t)", name, read, declared)
		}
	}

	for _, plugin := range loaded.Plugins() {
		var first *definition.ServiceMemory
		names := loaded.NamesFor(plugin)
		for index, name := range names {
			found, _ := loaded.Definition(name)
			if index == 0 {
				first = found.Dokku.ServiceMemory
				continue
			}

			current := found.Dokku.ServiceMemory
			if (first == nil) != (current == nil) {
				t.Errorf("%s: expected service_memory to be declared the way %s declares it", name, names[0])
				continue
			}

			if first != nil && (first.Default != current.Default || (first.Change == nil) != (current.Change == nil)) {
				t.Errorf("%s: expected service_memory %+v to match %s's %+v", name, *current, names[0], *first)
			}
		}
	}
}

// Memcached's cache is held to the 64 megabytes the bash plugin gave it, now as
// a value a new service records rather than one its container limit stood in
// for. Redis, valkey, elasticsearch, opensearch, kafka, artemis and cassandra keep
// their own behaviour until they are given one, and only redis and valkey are told a
// new value while they run.
func TestServiceMemoryDefaults(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	tests := []struct {
		name       string
		defaultMB  int
		changeable bool
	}{
		{name: "memcached", defaultMB: 64, changeable: false},
		{name: "redis", defaultMB: 0, changeable: true},
		{name: "valkey", defaultMB: 0, changeable: true},
		{name: "elasticsearch-7", defaultMB: 0, changeable: false},
		{name: "elasticsearch-8", defaultMB: 0, changeable: false},
		{name: "elasticsearch-9", defaultMB: 0, changeable: false},
		{name: "opensearch-2", defaultMB: 0, changeable: false},
		{name: "opensearch-3", defaultMB: 0, changeable: false},
		{name: "kafka", defaultMB: 0, changeable: false},
		{name: "artemis", defaultMB: 0, changeable: false},
		{name: "cassandra", defaultMB: 0, changeable: false},
	}

	for _, test := range tests {
		found, ok := loaded.Definition(test.name)
		if !ok {
			t.Fatalf("expected a %s definition", test.name)
		}

		memory := found.Dokku.ServiceMemory
		if memory == nil {
			t.Errorf("%s: expected a service memory", test.name)
			continue
		}

		if memory.Default != test.defaultMB {
			t.Errorf("%s: expected a default of %d, got %d", test.name, test.defaultMB, memory.Default)
		}

		if (memory.Change != nil) != test.changeable {
			t.Errorf("%s: expected declaring a change to be %t", test.name, test.changeable)
		}
	}
}

// Which datastores a service can hold more than one database and user of is a
// decision, so it is pinned here rather than left to whichever definitions
// happen to declare it. Redis and valkey have a fixed set of databases rather
// than ones they make, solr and rethinkdb have databases but no users to give them
// to, and opensearch, kafka and artemis have users but no databases.
func TestDatabasesAndUsersAreDeclaredWhereTheDatastoreHasThem(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	tests := map[string]struct {
		makes bool
		fixed int
		users bool
	}{
		"artemis":    {users: true},
		"cassandra":  {makes: true, users: true},
		"clickhouse": {makes: true, users: true},
		"couchdb":    {makes: true, users: true},
		"documentdb": {makes: true, users: true},
		"gel":        {makes: true, users: true},
		"kafka":      {users: true},
		"mariadb":    {makes: true, users: true},
		"mongo":      {makes: true, users: true},
		"mysql":      {makes: true, users: true},
		"omnisci":    {makes: true, users: true},
		"opensearch": {users: true},
		"postgres":   {makes: true, users: true},
		"rabbitmq":   {makes: true, users: true},
		"redis":      {fixed: 16, users: true},
		"rethinkdb":  {makes: true},
		"seaweedfs":  {makes: true, users: true},
		"solr":       {makes: true},
		"valkey":     {fixed: 16, users: true},
		"vernemq":    {users: true},
	}

	for _, name := range loaded.Names() {
		t.Run(name, func(t *testing.T) {
			parsed, _ := loaded.Definition(name)
			expected := tests[parsed.Dokku.Plugin]

			if makes := parsed.Dokku.Databases.Makes(); makes != expected.makes {
				t.Errorf("expected databases to be made=%t, got %t", expected.makes, makes)
			}

			fixed := 0
			if parsed.Dokku.Databases != nil {
				fixed = parsed.Dokku.Databases.Fixed
			}
			if fixed != expected.fixed {
				t.Errorf("expected %d fixed databases, got %d", expected.fixed, fixed)
			}

			if users := parsed.Dokku.Users != nil; users != expected.users {
				t.Errorf("expected users to be declared=%t, got %t", expected.users, users)
			}
		})
	}
}

// A connect that runs as the same account whatever it is asked for would refuse
// --user, so every datastore that holds users connects as the one it is given
func TestConnectRunsAsTheAccountItIsGiven(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for _, name := range loaded.Names() {
		parsed, _ := loaded.Definition(name)
		connect, ok := parsed.Dokku.Commands["connect"]
		if parsed.Dokku.Users == nil || !ok {
			continue
		}

		t.Run(name, func(t *testing.T) {
			bodies := strings.Join(connect.Exec, " ")
			for _, value := range connect.Env {
				bodies += " " + value
			}

			for _, field := range []string{".Username", ".Password", ".Database"} {
				if !strings.Contains(bodies, field) {
					t.Errorf("expected connect to name %s, got %q", field, bodies)
				}
			}
		})
	}
}

// The scripts that make and remove databases and users are written once and
// copied to every postgres definition, as the reset is, and mysql's are
// mariadb's, given the client each ships, as their password changes are.
func TestDatabasesAndUsersAreTheSameWhereTheDatastoreIs(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	scripts := func(name string) map[string]string {
		t.Helper()

		parsed, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected a %s definition", name)
		}

		commands := map[string]*definition.Command{
			"databases.create":  parsed.Dokku.Databases.Create,
			"databases.destroy": parsed.Dokku.Databases.Destroy,
		}
		if users := parsed.Dokku.Users; users != nil {
			commands["users.create"] = users.Create
			commands["users.destroy"] = users.Destroy
			commands["users.change"] = users.Change
		}

		found := map[string]string{}
		for key, command := range commands {
			// the script, without the label and the arguments after it
			if command == nil || len(command.Exec) < 3 || command.Exec[0] != "sh" {
				t.Fatalf("expected %s's %s to be an inline script, got %+v", name, key, command)
			}
			found[key] = command.Exec[2]
		}

		return found
	}

	postgres := loaded.NamesFor("postgres")
	for _, name := range postgres[1:] {
		if !maps.Equal(scripts(name), scripts(postgres[0])) {
			t.Errorf("expected %s to make its databases and users as %s does", name, postgres[0])
		}
	}

	if !maps.Equal(scripts("mariadb"), scripts("mysql")) {
		t.Error("expected mariadb to make its databases and users as mysql does")
	}

	solr := loaded.NamesFor("solr")
	for _, name := range solr[1:] {
		if !maps.Equal(scripts(name), scripts(solr[0])) {
			t.Errorf("expected %s to make its cores as %s does", name, solr[0])
		}
	}

	// a user's password is changed the way the service's own is
	mysql, ok := loaded.Definition("mysql")
	if !ok {
		t.Fatal("expected a mysql definition")
	}
	if scripts("mysql")["users.change"] != mysql.Dokku.Secrets["password"].Change.Exec[2] {
		t.Error("expected mysql to change a user's password as it changes its own")
	}
}

// Elasticsearch 9 writes its deprecation warnings into an index of its own, and
// one stopped soon after it starts waits for that for longer than docker gives
// it, so every stop ended in a kill. It is turned off in the environment rather
// than in the config file, which only a new service is given.
func TestElasticsearch9DoesNotIndexItsDeprecationWarnings(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	elasticsearch, ok := loaded.Definition("elasticsearch-9")
	if !ok {
		t.Fatal("expected an elasticsearch-9 definition")
	}

	if actual := elasticsearch.Service.Environment["cluster.deprecation_indexing.enabled"]; actual != "false" {
		t.Errorf("expected deprecation indexing to be turned off, got %q", actual)
	}
}

// The omnisci image starts its server through a shell, which never passes a
// stop on, so every stop ended in a kill once docker stopped waiting. The
// definition runs the image's own script directly, which shuts the server down.
func TestOmnisciIsStartedWithoutAShell(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	omnisci, ok := loaded.Definition("omnisci")
	if !ok {
		t.Fatal("expected an omnisci definition")
	}

	command := omnisci.Service.Command
	if len(command) == 0 || command[0] != "/omnisci/startomnisci" {
		t.Errorf("expected the image's start script to be run directly, got %q", command)
	}
}

// OpenSearch loads every plugin its image ships as it starts, and a new service
// runs only the ones a server of one commonly needs. The start script removes
// every plugin the environment does not name, which is the service's
// enabled-plugins.
func TestOpensearchStartsWithOnlyThePluginsItRuns(t *testing.T) {
	loaded, err := Load(LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for _, name := range []string{"opensearch-2", "opensearch-3"} {
		opensearch, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected an %s definition", name)
		}

		command := opensearch.Service.Command
		if len(command) < 2 || command[0] != "dokku-opensearch-start" || command[1] != "opensearch" {
			t.Errorf("%s: expected opensearch to be started through dokku-opensearch-start, got %q", name, command)
		}

		if _, ok := opensearch.Rootfs["usr/local/bin/dokku-opensearch-start"]; !ok {
			t.Errorf("%s: expected the start script to ship with the definition", name)
		}

		if actual := opensearch.Service.Environment["DOKKU_OPENSEARCH_ENABLED_PLUGINS"]; actual != "{{ .EnabledPlugins }}" {
			t.Errorf("%s: expected the start script to be handed the plugins the service runs, got %q", name, actual)
		}

		if opensearch.Dokku.Plugins == nil {
			t.Fatalf("%s: expected the plugins a new service runs", name)
		}

		enabled := opensearch.Dokku.Plugins.Enabled
		for _, plugin := range []string{"opensearch-security", "opensearch-knn", "opensearch-index-management", "opensearch-job-scheduler", "opensearch-sql", "opensearch-alerting"} {
			if !slices.Contains(enabled, plugin) {
				t.Errorf("%s: expected a new service to run %s", name, plugin)
			}
		}

		for _, plugin := range []string{"opensearch-ml", "opensearch-security-analytics", "opensearch-cross-cluster-replication"} {
			if slices.Contains(enabled, plugin) {
				t.Errorf("%s: expected a new service to run without %s", name, plugin)
			}
		}
	}
}

// a service runs one master and one volume server, so neither waits on peers it
// does not have: the master as it starts, holding every write back, and the
// volume server as it stops, for longer than docker allows a stop. Nor does the
// master grow volumes for servers it does not have
func TestSeaweedFSRunsAsASingleServer(t *testing.T) {
	seaweedfs := seaweedfsDefinition(t)

	start := string(seaweedfs.Rootfs["usr/local/bin/dokku-seaweedfs-start"])
	for _, flag := range []string{"-master.peers=none", "-volume.preStopSeconds=0"} {
		if !strings.Contains(start, flag) {
			t.Errorf("expected the start script to run weed with %s", flag)
		}
	}

	// the volume server has few slots on a disk with little room left, which
	// seven volumes grown for each bucket would use up after a bucket or two
	if got := seaweedfs.Service.Environment["WEED_MASTER_VOLUME_GROWTH_COPY_1"]; got != "1" {
		t.Errorf("expected the master to grow one volume at a time, got %q", got)
	}
}
