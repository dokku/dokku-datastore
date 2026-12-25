package internal

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dokku/dokku-datastore/internal/definition"
	"github.com/dokku/dokku-datastore/internal/hostenv"
	"github.com/dokku/dokku-datastore/internal/service"

	"github.com/josegonzalez/cli-skeleton/command"
	flag "github.com/spf13/pflag"
)

// fakeCommand stands in for a real command in the documentation tests
type fakeCommand struct {
	name          string
	description   string
	usage         string
	documentation string
	group         string
	arguments     []command.Argument
	flags         func(*flag.FlagSet)
}

func (c *fakeCommand) Name() string          { return c.name }
func (c *fakeCommand) Description() string   { return c.description }
func (c *fakeCommand) Usage() string         { return c.usage }
func (c *fakeCommand) Documentation() string { return c.documentation }
func (c *fakeCommand) Group() string         { return c.group }

func (c *fakeCommand) Arguments() []command.Argument { return c.arguments }

func (c *fakeCommand) FlagSet() *flag.FlagSet {
	f := flag.NewFlagSet(c.name, flag.ContinueOnError)
	f.Bool("quiet", false, "suppress output")
	f.String("format", "text", "the format to output the data in")
	f.Bool("trace", false, "enable trace output")
	f.Bool("no-color", false, "disables colored command output")
	if c.flags != nil {
		c.flags(f)
	}

	return f
}

func redisDocumentationData(t *testing.T) DocumentationData {
	t.Helper()
	clearImageEnv(t)

	return NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores["redis"]})
}

func TestNewDocumentationData(t *testing.T) {
	data := redisDocumentationData(t)

	tests := []struct {
		name     string
		actual   string
		expected string
	}{
		{name: "alt alias", actual: data.AltAlias, expected: "DOKKU_REDIS"},
		{name: "command prefix", actual: data.CommandPrefix, expected: "redis"},
		{name: "default alias", actual: data.DefaultAlias, expected: "REDIS"},
		{name: "plugin variable", actual: data.PluginVariable, expected: "REDIS"},
		{name: "port", actual: data.Port, expected: "6379"},
		{name: "port list", actual: data.PortList, expected: "6379"},
		{name: "scheme", actual: data.Scheme, expected: "redis"},
		{name: "title", actual: data.Title, expected: "Redis"},
		{name: "image", actual: data.Image, expected: "redis"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.actual != test.expected {
				t.Errorf("expected %q, got %q", test.expected, test.actual)
			}
		})
	}
}

// The readme documents the image the definition pins whatever the environment
// it was generated in says, since an exported image does not reach the binary
// on a host whose sudo drops the caller's environment
func TestNewDocumentationDataIgnoresTheEnvironment(t *testing.T) {
	clearImageEnv(t)
	t.Setenv("REDIS_IMAGE", "valkey/valkey")
	t.Setenv("REDIS_IMAGE_VERSION", "9.9.9")

	redis := service.Datastores["redis"]
	data := NewDocumentationData(DocumentationDataInput{Datastore: redis})
	if expected := redis.Properties().DefaultImage; data.Image != expected {
		t.Errorf("expected the definition's image %q, got %q", expected, data.Image)
	}

	if expected := redis.Properties().DefaultImageVersion; data.ImageVersion != expected {
		t.Errorf("expected the definition's image version %q, got %q", expected, data.ImageVersion)
	}
}

// A plugin pins its image in the definition it ships rather than in a Dockerfile
// of its own, so the default the readme documents comes from there. A Dockerfile
// left at a plugin's root is no longer read, and must not be: it would be a
// second pin, free to disagree with the one the services actually run.
func TestNewDocumentationDataIgnoresAPluginDockerfile(t *testing.T) {
	clearImageEnv(t)

	pluginDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pluginDir, "Dockerfile"), []byte("FROM redis:1.2.3\n"), 0644); err != nil {
		t.Fatalf("unable to write the dockerfile: %s", err)
	}

	data := NewDocumentationData(DocumentationDataInput{
		Datastore: service.Datastores["redis"],
		PluginDir: pluginDir,
	})

	redis := service.Datastores["redis"].Definition
	if data.Image != redis.DefaultImage || data.ImageVersion != redis.DefaultImageVersion {
		t.Errorf("expected the definition's %s:%s, got %s:%s",
			redis.DefaultImage, redis.DefaultImageVersion, data.Image, data.ImageVersion)
	}
}

// A flavor is documented at the version a create naming only its image lands
// on, which is its newest definition's, and a datastore with none documents
// none.
func TestNewDocumentationDataFlavors(t *testing.T) {
	postgres := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores["postgres"]})

	// taken from the definitions rather than written out, because the version
	// each pins is changed by every image bump, and which definition is the
	// newest by every major added. Each line of majors is kept oldest first, so
	// the last definition shipping an image is its newest
	newest := map[string]string{}
	for _, found := range service.Datastores["postgres"].Definitions() {
		newest[found.DefaultImage] = found.DefaultImageVersion
	}

	expected := []string{"pgvector/pgvector", "postgis/postgis", "timescale/timescaledb"}
	if len(postgres.Flavors) != len(expected) {
		t.Fatalf("expected %d flavors, got %+v", len(expected), postgres.Flavors)
	}

	for index, image := range expected {
		flavor := postgres.Flavors[index]
		if flavor.Image != image {
			t.Errorf("expected flavor %d to be %s, got %s", index, image, flavor.Image)
		}

		if flavor.ImageVersion != newest[image] {
			t.Errorf("expected %s at %s, got %s", image, newest[image], flavor.ImageVersion)
		}
	}

	if redis := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores["redis"]}); len(redis.Flavors) != 0 {
		t.Errorf("expected redis to document no flavors, got %+v", redis.Flavors)
	}
}

// Every definition a service can be placed on by name is documented, oldest
// first, and a datastore with only the one documents none.
func TestNewDocumentationDataDefinitions(t *testing.T) {
	postgres := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores["postgres"]})
	expected := service.Datastores["postgres"].Definitions()
	if len(postgres.Definitions) != len(expected) {
		t.Fatalf("expected %d definitions, got %v", len(expected), postgres.Definitions)
	}

	for index, found := range expected {
		if postgres.Definitions[index] != found.Name {
			t.Errorf("expected definition %d to be %s, got %s", index, found.Name, postgres.Definitions[index])
		}
	}

	if postgres.Definitions[0] != "postgres-14" {
		t.Errorf("expected the oldest plain definition first, got %s", postgres.Definitions[0])
	}

	if redis := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores["redis"]}); len(redis.Definitions) != 0 {
		t.Errorf("expected redis to document no definitions, got %v", redis.Definitions)
	}
}

// Every move a step migrates the data for in place is documented, and nothing
// else: each pair is one the definition moved onto declares a step for, with
// the image that step runs, ordered by the definition moved onto and then the
// one moved off.
func TestNewDocumentationDataInPlace(t *testing.T) {
	datastore := service.Datastores["postgres"]
	postgres := NewDocumentationData(DocumentationDataInput{Datastore: datastore})

	order := map[string]int{}
	byName := map[string]definition.Definition{}
	expected := 0
	for index, found := range datastore.Definitions() {
		order[found.Name] = index
		byName[found.Name] = found
		if found.Dokku.Upgrade.Migrate {
			expected += len(found.Dokku.Upgrade.From)
		}
	}

	if len(postgres.InPlace) == 0 || len(postgres.InPlace) != expected {
		t.Fatalf("expected %d moves migrated in place, got %+v", expected, postgres.InPlace)
	}

	for index, migration := range postgres.InPlace {
		to, ok := byName[migration.To]
		if !ok {
			t.Errorf("expected %s to be a postgres definition", migration.To)
			continue
		}

		step, declared := to.Dokku.Upgrade.From[migration.From]
		if !declared {
			t.Errorf("expected %s to declare a step from %s", migration.To, migration.From)
			continue
		}

		if step.Image != migration.Image {
			t.Errorf("expected the move from %s to %s to run %s, got %s", migration.From, migration.To, step.Image, migration.Image)
		}

		if index == 0 {
			continue
		}

		previous := postgres.InPlace[index-1]
		if order[previous.To] > order[migration.To] || (previous.To == migration.To && order[previous.From] >= order[migration.From]) {
			t.Errorf("expected %s to %s to come after %s to %s", migration.From, migration.To, previous.From, previous.To)
		}
	}

	for _, migration := range postgres.InPlace {
		if migration.From == "postgres-14" && migration.To == "postgres-19" {
			t.Errorf("expected no move from postgres-14 onto postgres-19 to be migrated in place")
		}
	}

	if redis := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores["redis"]}); len(redis.InPlace) != 0 {
		t.Errorf("expected redis to document no moves migrated in place, got %+v", redis.InPlace)
	}
}

func TestClassifyDocLine(t *testing.T) {
	tests := []struct {
		name     string
		line     string
		expected DocLineKind
	}{
		{name: "prose", line: "you can tail logs for a service", expected: DocProse},
		{name: "a dokku command", line: "dokku redis:logs lollipop", expected: DocCommand},
		{name: "an export", line: `export REDIS_IMAGE="redis"`, expected: DocCommand},
		{name: "a note", line: "> NOTE: this will restart your app", expected: DocNote},
		{name: "a literal block", line: "    REDIS_URL=redis://host:6379", expected: DocCode},
		{name: "a blank line", line: "", expected: DocBlank},
		{name: "a line that only mentions dokku", line: "when calling dokku config", expected: DocProse},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if actual := classifyDocLine(test.line); actual != test.expected {
				t.Errorf("expected kind %d, got %d", test.expected, actual)
			}
		})
	}
}

func TestDocumentationBlocks(t *testing.T) {
	documentation := `you can tail logs for a particular service:
dokku redis:logs lollipop
the following will be set:

    REDIS_URL=redis://host:6379

> NOTE: this will restart your app`

	blocks := DocumentationBlocks(documentation)
	expected := []DocBlock{
		{Kind: DocProse, Lines: []string{"you can tail logs for a particular service:"}},
		{Kind: DocCommand, Lines: []string{"dokku redis:logs lollipop"}},
		{Kind: DocProse, Lines: []string{"the following will be set:"}},
		{Kind: DocCode, Lines: []string{"REDIS_URL=redis://host:6379"}},
		{Kind: DocNote, Lines: []string{"> NOTE: this will restart your app"}},
	}

	if len(blocks) != len(expected) {
		t.Fatalf("expected %d blocks, got %d: %v", len(expected), len(blocks), blocks)
	}

	for i, block := range blocks {
		if block.Kind != expected[i].Kind {
			t.Errorf("block %d: expected kind %d, got %d", i, expected[i].Kind, block.Kind)
		}

		if len(block.Lines) != len(expected[i].Lines) || block.Lines[0] != expected[i].Lines[0] {
			t.Errorf("block %d: expected %v, got %v", i, expected[i].Lines, block.Lines)
		}
	}
}

func TestRenderDocumentation(t *testing.T) {
	data := redisDocumentationData(t)

	rendered, err := RenderDocumentation("dokku {{.CommandPrefix}}:link lollipop playground sets {{.DefaultAlias}}_URL on port {{.Port}}", data)
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	expected := "dokku redis:link lollipop playground sets REDIS_URL on port 6379"
	if rendered != expected {
		t.Errorf("expected %q, got %q", expected, rendered)
	}
}

func TestRenderDocumentationRejectsUnknownFields(t *testing.T) {
	if _, err := RenderDocumentation("{{.NotAField}}", redisDocumentationData(t)); err == nil {
		t.Error("expected an error for a field the documentation data does not have")
	}
}

func TestDocumentedFlagsLeavesOutTheFlagsDokkuConsumes(t *testing.T) {
	c := &fakeCommand{
		name: "backup",
		flags: func(f *flag.FlagSet) {
			f.BoolP("use-iam", "u", false, "use the IAM profile associated with the current server")
			f.String("bucket", "", "the bucket to back up to for {{.CommandPrefix}}")
		},
	}

	flags, err := DocumentedFlags(c, redisDocumentationData(t))
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	expected := []DocumentedFlag{
		{Label: "--bucket <string>", Description: "the bucket to back up to for redis"},
		{Label: "-u|--use-iam", Description: "use the IAM profile associated with the current server"},
	}

	if len(flags) != len(expected) {
		t.Fatalf("expected %d flags, got %v", len(expected), flags)
	}

	for i, f := range flags {
		if f != expected[i] {
			t.Errorf("flag %d: expected %v, got %v", i, expected[i], f)
		}
	}
}

func TestDocumentedArgumentsLeavesOutTheDatastoreType(t *testing.T) {
	c := &fakeCommand{
		name: "backup",
		arguments: []command.Argument{
			{Name: "datastore-type", Description: "the type of datastore to back up"},
			{Name: "service-name", Description: "the name of the service to back up"},
			{Name: "bucket-name", Description: "the name of the s3 bucket to upload the backup to"},
		},
	}

	arguments := DocumentedArguments(c)
	if len(arguments) != 2 {
		t.Fatalf("expected 2 arguments, got %v", arguments)
	}

	if arguments[0].Label != "service-name" || arguments[1].Label != "bucket-name" {
		t.Errorf("unexpected arguments: %v", arguments)
	}
}

// Only a datastore whose tools read extra arguments is documented as taking
// them, so the redis readme never shows something redis would refuse.
func TestNewDocumentationDataExtraArgs(t *testing.T) {
	clearImageEnv(t)

	for name, expected := range map[string]bool{"mysql": true, "postgres": true, "redis": false, "couchdb": false} {
		data := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores[name]})
		if data.ExportArgs != expected || data.ImportArgs != expected {
			t.Errorf("expected %s to take extra arguments to be %t, got export %t and import %t", name, expected, data.ExportArgs, data.ImportArgs)
		}
	}
}

// Every volume of every definition is documented with where that definition
// mounts it, and the examples move the data volume where there is one
func TestNewDocumentationDataVolumes(t *testing.T) {
	postgres := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores["postgres"]})
	if postgres.VolumeKey != "data" {
		t.Errorf("expected the examples to move the data volume, got %q", postgres.VolumeKey)
	}

	found := map[string]string{}
	for _, volume := range postgres.Volumes {
		found[volume.Definition+" "+volume.Key] = volume.Target
	}

	for key, expected := range map[string]string{
		"postgres-14 data":  "/var/lib/postgresql/data",
		"postgres-17 data":  "/var/lib/postgresql/data",
		"postgres-18 data":  "/var/lib/postgresql",
		"postgres-18 certs": "/certs",
	} {
		if found[key] != expected {
			t.Errorf("expected %s to be mounted at %s, got %q", key, expected, found[key])
		}
	}

	// graphite has no plain data volume, so its first one is used
	if graphite := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores["graphite"]}); graphite.VolumeKey != "data/grafana" {
		t.Errorf("expected graphite's examples to move its first volume, got %q", graphite.VolumeKey)
	}

	memcached := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores["memcached"]})
	if memcached.VolumeKey != "" || len(memcached.Volumes) != 0 {
		t.Errorf("expected memcached to document no volumes, got %q and %v", memcached.VolumeKey, memcached.Volumes)
	}
}

// A template names a command with .Command, which reads as the command a user
// runs whichever way the datastore is installed
func TestDocumentationDataCommand(t *testing.T) {
	data := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores["redis"]})

	rendered, err := RenderDocumentation(`dokku {{.Command "create"}} lollipop`, data)
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	if rendered != "dokku redis:create lollipop" {
		t.Errorf("expected the per-datastore command, got %q", rendered)
	}

	hostenv.SetCommandNamespace("datastore")
	t.Cleanup(func() {
		hostenv.SetCommandNamespace("")
	})

	rendered, err = RenderDocumentation(`dokku {{.Command "create"}} lollipop`, data)
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	if rendered != "dokku datastore:create redis lollipop" {
		t.Errorf("expected the namespaced command, got %q", rendered)
	}
}

// A datastore's own plugin owns it whether it is installed under the
// datastore's name or another one, and a plugin serving no datastore owns none
func TestOwnedTypes(t *testing.T) {
	enabled := t.TempDir()
	t.Setenv("PLUGIN_ENABLED_PATH", enabled)

	plugins := map[string]string{
		"redis":    `export PLUGIN_COMMAND_PREFIX="redis"`,
		"my-mysql": `export PLUGIN_COMMAND_PREFIX="mysql"`,
		"apps":     "",
	}
	for name, config := range plugins {
		dir := filepath.Join(enabled, name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("unable to create %s: %s", dir, err)
		}

		if config == "" {
			continue
		}

		if err := os.WriteFile(filepath.Join(dir, "config"), []byte("#!/usr/bin/env bash\n"+config+"\n"), 0644); err != nil {
			t.Fatalf("unable to write the config: %s", err)
		}
	}

	owned := OwnedTypes()
	for _, expected := range []string{"redis", "mysql"} {
		if !owned[expected] {
			t.Errorf("expected %s to be owned, got %v", expected, owned)
		}
	}

	if len(owned) != 2 {
		t.Errorf("expected only redis and mysql to be owned, got %v", owned)
	}
}

// The jdbc example names the account the service is created with, as a link does
func TestNewDocumentationDataJDBC(t *testing.T) {
	clearImageEnv(t)

	tests := map[string]struct {
		url      string
		username string
	}{
		"postgres": {url: "jdbc:postgresql://dokku-postgres-lollipop:5432/lollipop?user=postgres&password=SOME_PASSWORD", username: "postgres"},
		"mysql":    {url: "jdbc:mysql://dokku-mysql-lollipop:3306/lollipop?user=mysql&password=SOME_PASSWORD", username: "mysql"},
		"mariadb":  {url: "jdbc:mariadb://dokku-mariadb-lollipop:3306/lollipop?user=mariadb&password=SOME_PASSWORD", username: "mariadb"},
		"redis":    {},
	}

	for name, expected := range tests {
		t.Run(name, func(t *testing.T) {
			data := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores[name]})
			if data.JDBCURL != expected.url {
				t.Errorf("expected the url %q, got %q", expected.url, data.JDBCURL)
			}

			if data.JDBCUsername != expected.username {
				t.Errorf("expected the username %q, got %q", expected.username, data.JDBCUsername)
			}
		})
	}
}

// The urls two apps sharing a service are documented with are the ones their
// links would set, and a datastore with nothing to tell them apart by has none
func TestNewDocumentationDataSharedLinks(t *testing.T) {
	clearImageEnv(t)

	tests := map[string][]DocumentedLink{
		"postgres": {
			{App: "playground", Database: "paintshop", User: "painter", URL: "postgres://painter:SOME_PASSWORD@dokku-postgres-lollipop:5432/paintshop"},
			{App: "workshop", Database: "gallery", User: "curator", URL: "postgres://curator:SOME_PASSWORD@dokku-postgres-lollipop:5432/gallery"},
		},
		// every account authenticates against the service's own database
		"mongo": {
			{App: "playground", Database: "paintshop", User: "painter", URL: "mongodb://painter:SOME_PASSWORD@dokku-mongo-lollipop:27017/paintshop?authSource=lollipop"},
			{App: "workshop", Database: "gallery", User: "curator", URL: "mongodb://curator:SOME_PASSWORD@dokku-mongo-lollipop:27017/gallery?authSource=lollipop"},
		},
		"clickhouse": {
			{App: "playground", Database: "paintshop", User: "painter", URL: "clickhouse://painter:SOME_PASSWORD@dokku-clickhouse-lollipop:9000/paintshop"},
			{App: "workshop", Database: "gallery", User: "curator", URL: "clickhouse://curator:SOME_PASSWORD@dokku-clickhouse-lollipop:9000/gallery"},
		},
		"redis": {
			{App: "playground", Database: "1", User: "painter", URL: "redis://painter:SOME_PASSWORD@dokku-redis-lollipop:6379/1"},
			{App: "workshop", Database: "2", User: "curator", URL: "redis://curator:SOME_PASSWORD@dokku-redis-lollipop:6379/2"},
		},
		"kafka": {
			{App: "playground", User: "painter", URL: "kafka://painter:SOME_PASSWORD@dokku-kafka-lollipop:9092"},
			{App: "workshop", User: "curator", URL: "kafka://curator:SOME_PASSWORD@dokku-kafka-lollipop:9092"},
		},
		"rethinkdb": {
			{App: "playground", Database: "paintshop", URL: "rethinkdb://dokku-rethinkdb-lollipop:28015/paintshop"},
			{App: "workshop", Database: "gallery", URL: "rethinkdb://dokku-rethinkdb-lollipop:28015/gallery"},
		},
		"memcached": nil,
	}

	for name, expected := range tests {
		t.Run(name, func(t *testing.T) {
			data := NewDocumentationData(DocumentationDataInput{Datastore: service.Datastores[name]})
			if !slices.Equal(data.SharedLinks, expected) {
				t.Errorf("expected %+v, got %+v", expected, data.SharedLinks)
			}
		})
	}
}
