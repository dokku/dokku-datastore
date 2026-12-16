// Package definition parses and validates a datastore definition: a
// docker-compose.yml carrying an x-dokku extension block, alongside a Dockerfile
// that pins the image. A definition is inert. It says what a service of this type
// looks like, never what any particular service looks like; rendering it against a
// service's state is what produces something runnable.
package definition

import (
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Definition is one datastore definition directory.
type Definition struct {
	// Name is the directory the definition was loaded from, e.g. "postgres-18".
	// It is not the command prefix: postgres-17 and postgres-18 share the prefix
	// "postgres".
	Name string

	// Service is the compose service describing the datastore container. Exactly
	// one service is allowed, so there is no ambiguity about which container the
	// verbs, logs and enter address.
	Service Service

	// Dokku is the x-dokku block: everything compose has no vocabulary for.
	Dokku Dokku

	// Configs are the top level configs, keyed by the name a service config
	// entry names in its source.
	Configs map[string]Config

	// Compose is the docker-compose.yml exactly as it was read. A definition may
	// use compose keys this binary does not model, and the comments in one are
	// where a definition explains itself, so a plugin shipping its own copy is
	// handed these bytes rather than a re-serialised parse of them.
	Compose []byte

	// Dockerfile is the definition's Dockerfile. Its FROM line is the default
	// image, the way the bash plugins' config derives the image with awk.
	Dockerfile []byte

	// DefaultImage and DefaultImageVersion are what the Dockerfile pins, which
	// is what a service gets when it names no image of its own. They are not
	// Service.Image, which is a template a service's own pin renders into.
	DefaultImage        string
	DefaultImageVersion string

	// Builds reports whether the Dockerfile does anything beyond declaring its
	// base. No definition shipped today does: a vendored script is mounted from
	// Rootfs rather than baked in, which keeps every datastore on the pull path.
	// It stays for the payload a mount cannot deliver, such as a compiled tool
	// or a package the base image lacks.
	Builds bool

	// Scripts are the bin/ hook scripts, keyed by path relative to bin/.
	Scripts map[string][]byte

	// Rootfs is the payload that appears inside the container, keyed by path
	// relative to rootfs/. Each file is written into the service directory and
	// mounted at its own path, read only. It is kept apart from Scripts because
	// the two are read by different things: bin/ runs on the host, rootfs/ runs
	// inside the container.
	Rootfs map[string][]byte

	// Privileged are the scripts installed root owned outside the service root
	// and granted in sudoers, keyed by path relative to privileged/. They are
	// how a definition does the one part of an operation that needs root.
	//
	// A plugin may ship one. Installing a plugin is a root action, and after it
	// the whole plugin tree - its scripts and its definitions alike - is owned by
	// the dokku user and its install script is run by root, so a definition is
	// trusted exactly as far as the plugin carrying it already was.
	Privileged map[string][]byte
}

// Service is the compose service. Only the keys the renderer has an opinion about
// are named; a definition may use compose features this binary does not yet
// understand without the binary having to be taught about them.
type Service struct {
	// Image is the image reference, templated so a definition can defer to the
	// version a service pinned: "{{ .Image }}:{{ .ImageVersion }}".
	Image string `yaml:"image"`

	// Command is the argv after the image. The user's config options are appended
	// after it, split the way a shell would split them.
	Command []string `yaml:"command"`

	// Environment are environment variables, values templated.
	Environment map[string]string `yaml:"environment"`

	// WorkingDir is the directory the container starts in, templated, and the
	// image's own when empty. An image whose entrypoint takes ownership of its
	// working directory for the user it runs as, as redis's does, is pointed at
	// its data volume here so that it can write to it wherever it is mounted.
	WorkingDir string `yaml:"working_dir"`

	// Entrypoint replaces the image's own, templated, and the image's own is kept
	// when it is not given. An image whose entrypoint runs its own program with
	// whatever command it is handed, as artemis's does, has it cleared with an
	// empty one, so that the command is what the container starts.
	Entrypoint *string `yaml:"entrypoint"`

	// Volumes are bind mounts. Every source must be rooted at {{ .HostRoot }},
	// which is validated, so a mount is always absolute and always inside the
	// service's own directory.
	Volumes []Volume `yaml:"volumes"`

	// Ports are the container ports, each named so that the dsn, the readiness
	// probe and the info report address a port by meaning rather than by
	// position. This is what replaces the positional PLUGIN_DATASTORE_PORTS
	// tuple, where graphite waits on the third entry.
	Ports []Port `yaml:"ports"`

	// Healthcheck decides readiness for images shipping a usable probe tool.
	// A definition without one falls back to the dokku/wait sidecar against the
	// port named by Dokku.Wait.
	Healthcheck *Healthcheck `yaml:"healthcheck"`

	// Configs are the files seeded into the service's config directory before
	// the container starts. They replace the hand written config seeding every
	// plugin does in bash.
	Configs []ServiceConfig `yaml:"configs"`
}

// Config is a top level config: a file this definition supplies the content of.
//
// This deliberately means something other than what compose means. A docker
// config is immutable and re-projected on every start, but an operator edits a
// datastore's config file and expects the edit to survive a restart, so dokku
// seeds the content once into the bind mounted config directory and never
// clobbers it afterwards. A secret held in a seeded file is written into it by
// the secret's change command, which leaves the rest of the file alone.
type Config struct {
	// Content is the file's body, templated against the service's state.
	Content string `yaml:"content"`
}

// ServiceConfig mounts a top level config into the service.
type ServiceConfig struct {
	// Source is the key in the top level configs.
	Source string `yaml:"source"`

	// Target is the path inside the container, which must fall inside one of the
	// service's bind mounts or nothing would ever put the file there.
	Target string `yaml:"target"`

	// UID and GID own the seeded file, for images running as a user that has to
	// read it. Empty means the dokku user, as every datastore uses today.
	UID string `yaml:"uid"`
	GID string `yaml:"gid"`

	// Mode is the octal file mode, defaulting to 0644.
	Mode string `yaml:"mode"`

	// Rewrite has the file written again each time the service's container is
	// made, rather than seeded once and left to the operator. A config that
	// holds a secret declares it, so that a changed secret reaches the file
	// when the container is made again for it, and a service made before the
	// config existed is given it.
	Rewrite bool `yaml:"rewrite"`
}

// Volume is a compose long-syntax bind mount.
type Volume struct {
	// Type is always "bind". Named volumes are rejected: dokku owns the service
	// root and every read path assumes the data is there on the host.
	Type string `yaml:"type"`

	// Source is the host path, which must be rooted at {{ .HostRoot }}.
	Source string `yaml:"source"`

	// Target is the path inside the container.
	Target string `yaml:"target"`

	// File marks a source that is a file rather than a directory: a config the
	// definition seeds, or a file a hook copies out of the image. Docker makes
	// a missing source into a directory, which cannot be mounted over a file,
	// so a file source is never made as a directory, and a service missing one
	// has its hook run again to make it before its container is.
	File bool `yaml:"x-file"`
}

// Port is a compose long-syntax port entry with a mandatory name.
type Port struct {
	// Name is what everything else addresses the port by: "native", "http",
	// "management". It replaces indexing into a slice.
	Name string `yaml:"name"`

	// Target is the port inside the container.
	Target int `yaml:"target"`

	// Protocol is tcp or udp, defaulting to tcp. It is what an exposed service
	// publishes the port over, so graphite's statsd port, which is udp, is
	// reachable from off the host rather than published as tcp.
	Protocol string `yaml:"protocol"`

	// Primary marks the port the dsn and the readiness probe use when neither
	// names one. It replaces ServiceStruct.WaitPort and Ports[0].
	Primary bool `yaml:"primary"`

	// ExposedTarget is the port inside the container an exposed service is
	// reached on instead of the target, for a datastore that tells its clients
	// which address to come back to, and so has to tell a linked app and a
	// client off the host apart by the port each connected to. Zero for every
	// other port. The service's container is made again whenever the address it
	// is exposed on changes, since that is read when it starts.
	ExposedTarget int `yaml:"x-exposed-target"`
}

// PublishedTarget is the port inside the container an exposed service forwards
// the port's host port to.
func (p Port) PublishedTarget() int {
	if p.ExposedTarget != 0 {
		return p.ExposedTarget
	}

	return p.Target
}

// Healthcheck is the compose healthcheck.
type Healthcheck struct {
	Test        []string `yaml:"test"`
	Interval    string   `yaml:"interval"`
	Timeout     string   `yaml:"timeout"`
	Retries     int      `yaml:"retries"`
	StartPeriod string   `yaml:"start_period"`
}

// Dokku is the x-dokku block: the parts of a datastore definition the compose
// specification has no vocabulary for.
type Dokku struct {
	// Plugin is the command prefix and the label on every container. Definitions
	// differing only by major version share it.
	Plugin string `yaml:"plugin"`

	// DataDirectory is the directory under the services root that this
	// datastore's services live in. It is the plugin name for every datastore
	// but graphite, whose services have always been stored under the name of the
	// image it runs rather than the name it is called by.
	//
	// Declared rather than assumed so that a datastore whose directory is not its
	// command name can say so, instead of the services an operator already has
	// becoming invisible the moment the binary looks somewhere else for them.
	DataDirectory string `yaml:"data_directory"`

	// Title is the datastore's name in prose. It is declared rather than derived
	// because it is irregular: MariaDB, CouchDB, MongoDB, RabbitMQ.
	Title string `yaml:"title"`

	// Variable is the environment variable prefix. It defaults to the uppercased
	// plugin name and is declared only by graphite, whose variable is STATSD.
	Variable string `yaml:"variable"`

	// Scheme is the default url scheme. It is neither the plugin name nor
	// derivable from it: graphite is statsd, mariadb is mysql, couchdb is http.
	// An app may override it per link with <Variable>_DATABASE_SCHEME.
	Scheme string `yaml:"scheme"`

	// Alias is the prefix of the config variable a linked app receives the url
	// on. Not derivable either: postgres, mysql and mariadb all use DATABASE.
	Alias string `yaml:"alias"`

	// AltAlias prefixes the generated alternate alias when Alias is taken.
	AltAlias string `yaml:"alt_alias"`

	// DSN is the url template a linked app receives. It is a template rather
	// than a set of flags because the plugins use seven different url shapes.
	DSN string `yaml:"dsn"`

	// JDBC is what an app linked with --jdbc receives alongside the dsn, for a
	// java driver that cannot read it. Nil for a datastore with no jdbc driver,
	// which has the flag refused.
	JDBC *JDBC `yaml:"jdbc"`

	// WaitTimeout bounds the readiness probe, in seconds. A datastore that takes
	// longer than the probe's own default to answer says so, rather than being
	// reported as never having started. It is the datastore's default: a
	// service's wait-timeout property, or the global wait-timeout property,
	// overrides it.
	WaitTimeout int `yaml:"wait_timeout"`

	// ServiceMemory declares that the datastore can be told how much memory to
	// use for itself, such as a cache size or a heap, apart from the limit the
	// container is held to. Nil for a datastore that cannot, which has the
	// service-memory setting refused.
	ServiceMemory *ServiceMemory `yaml:"service_memory"`

	// Plugins declares that a service runs only the plugins of the datastore's
	// own its enabled-plugins setting names, and which a new service runs.
	// Nil for a datastore with no plugins to choose, which has enabled-plugins
	// refused.
	Plugins *Plugins `yaml:"plugins"`

	// Databases declares that a service can hold databases beside the one named
	// for it, which an app can be linked to and a command can address. Nil for
	// a datastore with nothing to address, which has --database refused.
	Databases *Databases `yaml:"databases"`

	// Users declares that a service can hold accounts beside its own, which an
	// app can be linked as. Nil for a datastore with no accounts to make, which
	// has --user refused.
	Users *Users `yaml:"users"`

	// Wait names the port to probe with the dokku/wait sidecar, for images with
	// no tool a compose healthcheck could use. Ignored when Healthcheck is set.
	Wait string `yaml:"wait"`

	// Secrets are the credentials generated once at create time and persisted
	// under the service root, keyed by the name templates refer to them by.
	Secrets map[string]Secret `yaml:"secrets"`

	// Requirements are what a datastore needs from the machine rather than from
	// docker, checked before a service is created so that a host which cannot
	// run it says so rather than leaving a container to fail obscurely.
	Requirements []Requirement `yaml:"requirements"`

	// ReservedNames are the databases the datastore keeps for itself. A service's
	// database is named after the service, so a service named after one of these
	// would hand the app the datastore's own database rather than one of its own.
	// Only a new service is refused one: a service that already has such a name
	// keeps working as it always has.
	ReservedNames []string `yaml:"reserved_names"`

	// License names the terms the datastore's image runs under, for an image
	// that will not start until they are accepted. Creating a service accepts
	// them, so the user is told of them each time one is made, and the plugin
	// readme says so, rather than the acceptance being buried in the
	// definition. Nil for an image that asks for nothing.
	License *License `yaml:"license"`

	// Documentation are sections of the plugin readme that belong to no command,
	// for what a datastore does that none of its commands explain. Each body is
	// written the way a command's documentation is: a line starting with dokku
	// becomes a shell block, a line indented by four spaces a literal, a line
	// opening with > a note, and the rest prose. Prose lines run together into
	// one paragraph up to the next block, so each sentence ends in a period, and
	// a quote in prose is rendered as a backtick, which is how inline code is
	// written.
	Documentation []DocumentationSection `yaml:"documentation"`

	// Hooks are the steps a datastore needs run around a service's lifecycle,
	// which are commands in every respect except that they are not subcommands:
	// a user does not invoke them, the tool does.
	Hooks Hooks `yaml:"hooks"`

	// Upgrade says what happens to a service's data when an upgrade moves it
	// onto this definition from another of the same plugin.
	Upgrade Upgrade `yaml:"upgrade"`

	// CustomCommands are the operations this datastore adds, which the tool
	// knows nothing about beyond how to run them. They are declared apart from
	// Commands so that being custom is a fact about the definition rather than
	// about what other datastores happen to declare.
	CustomCommands map[string]Command `yaml:"custom_commands"`

	// Triggers are the dokku plugin triggers this datastore implements, keyed
	// by trigger name. dokku finds a trigger by looking for a file named after
	// it in the plugin directory, so a plugin still ships one; declaring the
	// work here is what lets that file be generated rather than written, and
	// keeps the datastore specific half in the definition.
	//
	// A trigger runs once for each service the app is linked to, which is the
	// shape every one of them has: the tool finds the services and the
	// definition says what to do with each.
	Triggers map[string]Command `yaml:"triggers"`

	// Commands are the operations run against a service. The well-known keys
	// connect, export and import drive the built-in subcommands, and a key's
	// absence is what makes that subcommand unimplemented. Any other key becomes
	// an extra subcommand.
	Commands map[string]Command `yaml:"commands"`
}

// License is the terms a datastore's image asks to have accepted before it runs.
type License struct {
	// Name is what the terms are called, such as VerneMQ EULA
	Name string `yaml:"name"`

	// URL is where the terms can be read in full
	URL string `yaml:"url"`

	// Notice says in a sentence or two what the terms allow, which is what a
	// user needs to know before deciding whether the service is one they may run
	Notice string `yaml:"notice"`
}

// DocumentationSection is one section of the plugin readme a definition adds.
type DocumentationSection struct {
	// Title is the section's heading, a template like the body
	Title string `yaml:"title"`

	// Body is the section itself, a template rendered against the same data a
	// command's documentation is
	Body string `yaml:"body"`
}

// Secret is a credential generated at create time and written to the service root.
type Secret struct {
	// File is the service-root filename, PASSWORD or ROOTPASSWORD. These names
	// are part of the on-disk contract the bash plugins established.
	File string `yaml:"file"`

	// Length is the generated length in hex characters. The plugins use 16, 32
	// and 64; a definition records what its datastore actually uses.
	Length int `yaml:"length"`

	// Env is an environment variable that overrides generation. --password and
	// --root-password are handed down under SERVICE_PASSWORD and
	// SERVICE_ROOT_PASSWORD, and are refused for a definition with no secret
	// naming them.
	Env string `yaml:"env"`

	// Change has the datastore take a new value for the secret, which is how a
	// datastore that keeps its own copy of a password is told it changed. It
	// is rendered with the value in use as {{ .Secret.<name> }} and the one
	// replacing it as {{ .NewSecret }}, which is best passed through env so it
	// stays out of the container's process table. The secret's file is only
	// written once it succeeds.
	Change *Command `yaml:"change"`

	// Rebuild marks a secret the datastore reads each time its container is
	// made, so that writing the file and making the container again is the
	// whole change. A secret declares this or Change, and one declaring
	// neither cannot be changed once the service exists.
	Rebuild bool `yaml:"rebuild"`
}

// Changeable reports whether a secret can be changed on a service that already
// has one.
func (s Secret) Changeable() bool {
	return s.Change != nil || s.Rebuild
}

// RestartsService reports whether changing the secret stops the service, as
// making its container again or running an offline command does.
func (s Secret) RestartsService() bool {
	return s.Rebuild || (s.Change != nil && s.Change.Mode == ModeOffline)
}

// NewSecretField is the scope field naming the value a secret is being changed
// to, which only a secret's change command is given.
const NewSecretField = ".NewSecret"

// SecretChangeName is how a secret's change command is addressed where
// commands are named, as in the checks a definition is parsed with.
func SecretChangeName(secret string) string {
	return "secrets." + secret + ".change"
}

// ServiceMemory is how a datastore is told the memory it uses for itself. The
// value reaches templates as {{ .ServiceMemory }}, in megabytes, and empty when
// the service has none.
type ServiceMemory struct {
	// Default is what a service is created with when it is not given one, in
	// megabytes. Zero leaves a new service without one, so the datastore keeps
	// its own behaviour.
	Default int `yaml:"default"`

	// Change has the running datastore take a new value, rendered with it as
	// {{ .ServiceMemory }}, so that a change takes effect without the container
	// being made again. Without one a change waits for the next rebuild.
	Change *Command `yaml:"change"`
}

// Plugins are how a datastore is told which of its plugins to run. The ones a
// service runs reach templates as {{ .EnabledPlugins }}, space separated, and
// empty when it runs every plugin its image ships.
type Plugins struct {
	// Enabled are the plugins a new service runs, which is its enabled-plugins
	// setting unless it was created with another
	Enabled []string `yaml:"enabled"`
}

// pluginName is what a plugin may be called: a directory of its own, with
// nothing a path or a list would read
var pluginName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// IsPluginName reports whether a name is one a plugin may have. All is not,
// since it stands for every plugin.
func IsPluginName(name string) bool {
	return pluginName.MatchString(name) && name != "all"
}

// JDBC are the templates an app linked with --jdbc receives. Each is a
// template, like the dsn, rendered against the service's scope.
type JDBC struct {
	// URL is the jdbc url. The drivers take no credentials in the userinfo, so
	// they go in its querystring.
	URL string `yaml:"url"`

	// Username is the account the url names, for a framework that reads it
	// apart from the url.
	Username string `yaml:"username"`

	// Password is the account's password, for the same reason.
	Password string `yaml:"password"`
}

// Databases is how a service is given databases beside the one named for it.
//
// A datastore either makes them, which Create and Destroy do, or has a fixed
// number it always holds and addresses by index, which Fixed declares. Redis is
// the second: its sixteen databases exist from the moment it starts, so there is
// nothing to create and a link only says which one it wants.
type Databases struct {
	// Create makes a database, named as {{ .Args.database }}. Every account
	// the service holds is given access to it, named as {{ .Args.users }},
	// space separated, and empty for a datastore with no accounts to make.
	Create *Command `yaml:"create"`

	// Destroy removes a database, named as Create names it, and takes away
	// the access every account was given to it.
	Destroy *Command `yaml:"destroy"`

	// Fixed is the number of databases a datastore always holds, addressed
	// by index from zero. A datastore declaring it declares neither Create nor
	// Destroy.
	Fixed int `yaml:"fixed"`

	// Default is the index a link is on when it names none, for a datastore
	// with Fixed. One that makes its databases uses the one named for the
	// service.
	Default string `yaml:"default"`

	// Naming is the rule a database the datastore makes is named by, for a
	// datastore whose databases cannot take the identifiers every other one
	// does. Empty is that identifier, and DatabaseNamingS3Bucket an s3 bucket
	// name. A named rule rather than a pattern, since a definition is a file a
	// plugin checkout may override, and a pattern it chose would be written
	// into statements and urls unescaped.
	Naming string `yaml:"naming"`
}

// DatabaseNamingS3Bucket names databases the way s3 names buckets: lowercase
// letters, digits and hyphens, and three to sixty three characters long.
const DatabaseNamingS3Bucket = "s3-bucket"

// identifierPattern is what a database or account made in a service may be
// called unless its datastore names databases another way. It is written into
// statements and urls without being escaped, so it is held to what every
// datastore takes as an identifier as it is, and to the shortest limit among
// them, which is mysql's thirty two characters for an account.
var identifierPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,31}$`)

// s3BucketPattern is an s3 bucket name: lowercase letters, digits and hyphens,
// starting and ending with a letter or digit. Dots are left out: s3 takes them,
// but a bucket with one in its name cannot be reached over tls at a virtual
// hosted address.
var s3BucketPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)

// IsIdentifier reports whether a name is one a database or account made in a
// service may have under the default naming.
func IsIdentifier(name string) bool {
	return identifierPattern.MatchString(name)
}

// DatabaseNaming is the rule a datastore's databases are named by.
type DatabaseNaming string

// NamingRule is the rule the databases a datastore makes are named by, which is
// the default one for a datastore with no databases block.
func (d *Databases) NamingRule() DatabaseNaming {
	if d == nil {
		return ""
	}

	return DatabaseNaming(d.Naming)
}

// Known reports whether the rule is one the tool implements.
func (n DatabaseNaming) Known() bool {
	return n == "" || n == DatabaseNamingS3Bucket
}

// Sanitize is the database name a new service is given, which is its own name
// with the characters the datastore refuses replaced.
func (n DatabaseNaming) Sanitize(serviceName string) string {
	if n == DatabaseNamingS3Bucket {
		// s3 refuses uppercase and underscores, which a service name may have
		name := strings.ToLower(serviceName)
		name = strings.ReplaceAll(name, "_", "-")
		return strings.ReplaceAll(name, ".", "-")
	}

	name := strings.ReplaceAll(serviceName, ".", "_")
	return strings.ReplaceAll(name, "-", "_")
}

// Valid reports whether a database may be called a name.
func (n DatabaseNaming) Valid(name string) bool {
	if n == DatabaseNamingS3Bucket {
		// the prefix and suffix s3 keeps for names of its own
		return s3BucketPattern.MatchString(name) && !strings.HasPrefix(name, "xn--") && !strings.HasSuffix(name, "-s3alias")
	}

	return identifierPattern.MatchString(name)
}

// Rule describes the names Valid takes, to complete "it may only ..." in a
// message refusing one.
func (n DatabaseNaming) Rule() string {
	if n == DatabaseNamingS3Bucket {
		return "contain lowercase letters, digits and '-', start and end with a letter or digit, and be 3 to 63 characters long"
	}

	return "contain lowercase letters, digits and '_', start with a letter or '_', and be at most 32 characters long"
}

// Makes reports whether a datastore makes the databases a service holds, rather
// than having a fixed number of them.
func (d *Databases) Makes() bool {
	return d != nil && d.Fixed == 0
}

// ReservedPrefix returns the reserved prefix an account name starts with, in
// any case, and whether it starts with one at all.
func (u *Users) ReservedPrefix(name string) (string, bool) {
	if u == nil {
		return "", false
	}

	for _, prefix := range u.ReservedPrefixes {
		if len(name) >= len(prefix) && strings.EqualFold(name[:len(prefix)], prefix) {
			return prefix, true
		}
	}

	return "", false
}

// Users is how a service is given accounts beside its own.
type Users struct {
	// Default is the account the service was created with, which a link is
	// made as when it names none, as a template such as "{{ .ServiceName }}".
	Default string `yaml:"default"`

	// Secret names the secret holding the default account's password.
	Secret string `yaml:"secret"`

	// Reserved are the accounts the datastore keeps for itself, which an
	// account cannot be made as.
	Reserved []string `yaml:"reserved"`

	// ReservedPrefixes are the starts of names the datastore keeps for
	// accounts of its own, which no account can be made with, in any case.
	// Documentdb's gateway refuses to log in a role whose name starts with pg,
	// so an account named pgcache would be made and could never be used.
	ReservedPrefixes []string `yaml:"reserved_prefixes"`

	// Create makes an account, named as {{ .Args.user }} with the password as
	// {{ .NewSecret }}, and gives it access to every database the service
	// holds, named as {{ .Args.databases }}, space separated.
	Create *Command `yaml:"create"`

	// Destroy removes an account, named and handed the databases as Create
	// is.
	Destroy *Command `yaml:"destroy"`

	// Change gives an account a new password, named as Create names it with
	// the new password as {{ .NewSecret }}.
	Change *Command `yaml:"change"`
}

// The names the databases and users commands are addressed by where commands
// are named, as in the checks a definition is parsed with.
const (
	DatabasesCreateName  = "databases.create"
	DatabasesDestroyName = "databases.destroy"
	UsersCreateName      = "users.create"
	UsersDestroyName     = "users.destroy"
	UsersChangeName      = "users.change"
)

// ServiceMemoryChangeName is how the service memory's change command is
// addressed where commands are named, as in the checks a definition is parsed
// with.
const ServiceMemoryChangeName = "service_memory.change"

// Command is one operation against a service.
type Command struct {
	// Exec is the argv, each element a template. Argv rather than a shell string,
	// so a password containing a quote cannot break the command.
	Exec []string `yaml:"exec"`

	// Env is passed with docker exec --env rather than through argv, so secrets
	// stay out of the container's process table.
	Env map[string]string `yaml:"env"`

	// Mode is where Exec runs: service, offline, sidecar or host.
	Mode string `yaml:"mode"`

	// Image is the sidecar image, for Mode sidecar.
	Image string `yaml:"image"`

	// ImageFrom names another definition whose pinned image the command runs
	// in, in place of an Image of its own. Documentdb dumps in the mongo image
	// because its own ships no mongodump, and naming the definition rather than
	// a tag keeps the two on one image as dependabot moves mongo's pin. The
	// registry resolves it into Image once every definition is loaded, so it is
	// refused alongside an Image and anywhere an Image would not be used.
	ImageFrom string `yaml:"image_from,omitempty"`

	// Volumes are mounts this command needs that the service's own do not
	// provide. A step that seeds a directory the service then mounts over has
	// to reach that directory by another path, or it would be looking at what
	// it is trying to fill.
	Volumes []Volume `yaml:"volumes"`

	// User is the in-container user to run as.
	User string `yaml:"user"`

	// Entrypoint replaces the image's own. A step that runs a plain command in
	// an image whose entrypoint starts the datastore has to clear it, or the
	// datastore starts instead of the command. It applies to hooks and to
	// sidecar and offline commands, the ones started in a container of their
	// own, and is refused anywhere else.
	Entrypoint *string `yaml:"entrypoint"`

	// Stdin is true when the command consumes standard input, as import does.
	Stdin bool `yaml:"stdin"`

	// ExtraArgs is true when the arguments an operator passes are appended to
	// the rendered argv. Only export and import take them, and only where the
	// tool reads its argv: a wrapper script that ignores it would drop them
	// without a word, so a command that does not declare this refuses them.
	ExtraArgs bool `yaml:"extra_args"`

	// AllDatabases is the command export and import run in place of their own
	// when asked for every database in the service rather than the one named for
	// it. A server can hold databases an app made for itself, and a dump of the
	// service's own alone leaves them out. Backups run it wherever it is
	// declared, which is why export and import declare it together or not at
	// all: a backup nothing can restore is no backup.
	AllDatabases *Command `yaml:"all_databases"`

	// Description and Arguments document a custom command. The base verbs take
	// theirs from the tool.
	Description string     `yaml:"description"`
	Arguments   []Argument `yaml:"arguments"`

	// Documentation is the long form prose the readme renders for a custom
	// command, and Group is the section it appears under.
	Documentation string `yaml:"documentation"`
	Group         string `yaml:"group"`
}

// Requirement is a precondition on the host.
type Requirement struct {
	// Sysctl is the kernel parameter to read, such as vm.max_map_count.
	Sysctl string `yaml:"sysctl"`

	// Minimum is the lowest acceptable value.
	Minimum int `yaml:"minimum"`

	// Message is what the operator is told when it is not met, which has to
	// say how to fix it: knowing a number is too low is not knowing what to do.
	Message string `yaml:"message"`
}

// Hooks are the steps run around a service's lifecycle.
type Hooks struct {
	// PreCreate runs before a service's container is created, when nothing of
	// the service exists but its directories. Clickhouse needs it: it mounts a
	// directory over the one its own configuration lives in, so the image's
	// configuration has to be copied out before the mount hides it.
	PreCreate *Command `yaml:"pre_create"`

	// PostCreate runs once a newly created service is answering, which is when
	// a datastore that cannot be set up by its image's own initialisation has
	// to be set up by hand. Couchdb's database is made this way, because the
	// image creates an admin account and nothing else.
	PostCreate *Command `yaml:"post_create"`

	// Ready runs each time the service is waited on, once its port answers,
	// and is run again until it succeeds or the wait times out. It is for a
	// datastore that takes connections before it can serve them: vernemq
	// listens before it has loaded the accounts it logs clients in with, and
	// refuses every login until it has. It runs in the service's container, or
	// beside it, and never stops it.
	Ready *Command `yaml:"ready"`
}

// Upgrade is how a service's data moves onto this definition from another of
// the same plugin.
//
// A datastore split by major version is split because its data does not carry
// over by mounting it somewhere new: postgres eighteen finds no cluster where
// seventeen left one, and would not read it if it did. A definition that says
// nothing here has its data left where it was, which is right for one whose
// next major reads the last one's data in place.
type Upgrade struct {
	// Migrate is true when a service moved onto this definition has its data
	// carried across rather than left where it was. The old data directory is
	// kept aside under the service root, and the data is exported from the old
	// definition and imported into this one, unless a From step does it first.
	Migrate bool `yaml:"migrate"`

	// Export and Import carry a service's data between two definitions in
	// place of the export and import subcommands, which dump what an operator
	// asks for rather than everything the service holds: postgres's dump one
	// database, and a migration has to carry every database and role. They are
	// declared together, and used when the definition a service is moved off
	// declares Export and the one it is moved onto declares Import, so that
	// what one writes is what the other reads.
	Export *Command `yaml:"export"`
	Import *Command `yaml:"import"`

	// RemakeAccounts is true when the export a service is migrated with
	// carries none of its accounts, so that the definition it is moved onto
	// has to make them again before the data is imported: the service's own,
	// by running the post_create hook, and every user and database made in
	// it, from the passwords recorded for them. Documentdb's accounts are
	// postgres roles, which a dump made through its gateway never holds.
	RemakeAccounts bool `yaml:"remake_accounts"`

	// Requires and Check refuse a migration the definition a service is moved
	// onto cannot hold, before anything of the service is touched. Requires
	// runs against the running service on the definition it is moved off and
	// prints what its data needs, and Check runs in a container of its own from
	// the image the service is moved onto, reads that on stdin, and fails when
	// the image cannot restore it: timescaledb only restores a dump into the
	// version of the extension that made it. They are declared together, and
	// used when the definition a service is moved off declares Requires and
	// the one it is moved onto declares Check.
	Requires *Command `yaml:"requires"`
	Check    *Command `yaml:"check"`

	// From are the steps that migrate the data in place, keyed by the exact
	// definition the service is moved off. Each runs in a container of its own
	// with the service down, and can name the directory the old data was moved
	// to as {{ .PreviousData }}, relative to the service root. A step that
	// fails is undone and the data is exported and imported instead, so a step
	// only has to be faster than that, not more capable.
	From map[string]Command `yaml:"from"`
}

// PreviousDataField is the scope field naming where an upgrade put the data a
// service had before it, which only an upgrade's own steps are given.
const PreviousDataField = ".PreviousData"

// Argument is a positional argument of an extra subcommand.
type Argument struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Optional    bool   `yaml:"optional"`
}

// Modes a Command may run in.
const (
	// ModeService execs into the running datastore container. The default.
	ModeService = "service"

	// ModeOffline stops the service, runs a fresh container on the same image
	// and volumes, then starts it again. Redis's import needs it, because redis
	// reads its dump at boot and so the file cannot be swapped underneath a
	// running server.
	ModeOffline = "offline"

	// ModeSidecar runs in the command's own image, joined to the service network.
	// Memcached's connect needs it, since its image ships no client.
	ModeSidecar = "sidecar"

	// ModeHost runs on the host, with argv[0] resolved against the definition's
	// bin/ directory. Only graphite's nginx subcommands need it, and it is
	// accepted only from the embedded layer.
	ModeHost = "host"
)

// The readme usage sections a command can be documented under.
//
// Identifiers rather than the headings they render as, so that retitling a
// section does not rebucket every command in it and a definition declaring one
// is held to a value rather than to prose. The heading itself lives with the
// readme, which is the only thing that needs it.
const (
	// GroupNone is listed in the readme command list with no usage section of
	// its own. It is the zero value, so a command that declares nothing lands
	// here rather than in a section by accident.
	GroupNone = ""

	GroupBasicUsage        = "basic-usage"
	GroupServiceLifecycle  = "service-lifecycle"
	GroupServiceAutomation = "service-automation"
	GroupDataManagement    = "data-management"
	GroupDatabasesAndUsers = "databases-and-users"
	GroupBackups           = "backups"

	// GroupCustomCommands collects the commands a datastore adds for itself that
	// name no section of their own. It is last in the readme, and nothing but a
	// custom command is ever in it.
	GroupCustomCommands = "custom-commands"
)

// Groups are the sections a custom command may declare, which is every section
// but GroupNone and GroupCustomCommands: one means undocumented and the other is
// where a command goes when it names nothing.
var Groups = map[string]bool{
	GroupBasicUsage:        true,
	GroupServiceLifecycle:  true,
	GroupServiceAutomation: true,
	GroupDataManagement:    true,
	GroupDatabasesAndUsers: true,
	GroupBackups:           true,
}

// The protocols a port may declare. A port that names none is tcp, which is
// what docker assumes too.
const (
	ProtocolTCP = "tcp"
	ProtocolUDP = "udp"
)

// ServicesDirectory is the directory under the services root this datastore's
// services live in: what it declares, or its plugin name.
func (d Definition) ServicesDirectory() string {
	if d.Dokku.DataDirectory != "" {
		return d.Dokku.DataDirectory
	}

	return d.Dokku.Plugin
}

// PortFor returns a port by name.
func (d Definition) PortFor(name string) (Port, bool) {
	for _, port := range d.Service.Ports {
		if port.Name == name {
			return port, true
		}
	}

	return Port{}, false
}

// AdvertisedPort is the port whose clients are told which address to come back
// to, and whether the definition has one.
func (d Definition) AdvertisedPort() (Port, bool) {
	for _, port := range d.Service.Ports {
		if port.ExposedTarget != 0 {
			return port, true
		}
	}

	return Port{}, false
}

// PrimaryPort returns the port the dsn and the readiness probe use when neither
// names one, which is the port marked primary or, failing that, the first.
func (d Definition) PrimaryPort() (Port, bool) {
	for _, port := range d.Service.Ports {
		if port.Primary {
			return port, true
		}
	}

	if len(d.Service.Ports) > 0 {
		return d.Service.Ports[0], true
	}

	return Port{}, false
}

// Implements reports whether the definition supplies what a subcommand needs.
// This is the only statement of which subcommands a datastore has; the bash
// plugins restated it in PLUGIN_UNIMPLEMENTED_SUBCOMMANDS, where it had drifted.
func (d Definition) Implements(subcommand string) bool {
	_, hasExport := d.Dokku.Commands["export"]
	_, hasImport := d.Dokku.Commands["import"]

	switch subcommand {
	case "connect", "export", "import", "reset":
		_, ok := d.Dokku.Commands[subcommand]
		return ok
	case "clone":
		return hasExport && hasImport
	case "create-database", "destroy-database":
		// a datastore with a fixed number of databases has none to make
		return d.Dokku.Databases.Makes()
	case "create-user", "destroy-user", "set-user-password":
		return d.Dokku.Users != nil
	case "backup", "backup-auth", "backup-deauth", "backup-logs", "backup-schedule",
		"backup-schedule-cat", "backup-set-encryption",
		"backup-set-public-key-encryption", "backup-unschedule",
		"backup-unset-encryption", "backup-unset-public-key-encryption":
		// the backup family is built on export, which is what internal/backup.go
		// actually calls
		return hasExport
	default:
		return true
	}
}

// ExportsAllDatabases reports whether the definition can export, and so import,
// every database in a service rather than only the one named for it.
func (d Definition) ExportsAllDatabases() bool {
	command, ok := d.Dokku.Commands["export"]
	return ok && command.AllDatabases != nil
}

// HostRootTemplate is the prefix every bind mount source starts with. It is
// matched literally rather than rendered, because the path the tool writes to is
// ServiceRoot while the path in the source is HostRoot, and the two differ on a
// docker in docker install.
const HostRootTemplate = "{{ .HostRoot }}"

// VolumeKey is the name a service volume is addressed by: its source relative to
// the service root, such as "data", "config" or "data/grafana". The source rather
// than the target, because the target is what a service may move and the source
// is what stays put on the host.
func VolumeKey(volume Volume) string {
	return strings.TrimPrefix(strings.TrimPrefix(volume.Source, HostRootTemplate), "/")
}

// VolumeKeys are the keys of the service's volumes, in the order the definition
// declares them.
func (d Definition) VolumeKeys() []string {
	keys := make([]string, 0, len(d.Service.Volumes))
	for _, volume := range d.Service.Volumes {
		keys = append(keys, VolumeKey(volume))
	}

	return keys
}

// VolumeTargets are the container paths the service's volumes are mounted at:
// the definition's own, with a service's overrides laid over them. An override
// for a key the definition does not have is left out rather than refused, which
// is the job of whatever accepted the override.
func (d Definition) VolumeTargets(overrides map[string]string) map[string]string {
	targets := make(map[string]string, len(d.Service.Volumes))
	for _, volume := range d.Service.Volumes {
		key := VolumeKey(volume)
		targets[key] = volume.Target
		if override, ok := overrides[key]; ok && override != "" {
			targets[key] = override
		}
	}

	return targets
}

// WithTargets returns the scope with a target for every one of the service's
// volumes, taking the definition's own for any the scope does not carry. A
// template naming a volume's target then renders against a scope assembled
// before targets existed as it always did.
func (d Definition) WithTargets(scope Scope) Scope {
	targets := d.VolumeTargets(scope.Target)
	for key, target := range scope.Target {
		if _, ok := targets[key]; !ok {
			targets[key] = target
		}
	}

	scope.Target = targets
	return scope
}

// TargetOf is the container path a volume is mounted at under this scope: the
// one the scope carries for it, or the definition's own.
func (s Scope) TargetOf(volume Volume) string {
	if target, ok := s.Target[VolumeKey(volume)]; ok && target != "" {
		return target
	}

	return volume.Target
}

// ServicePath maps a path inside the container back to a path relative to the
// service root, by walking the bind mounts. It is what lets a config declare
// where the file goes in the container and the tool work out where to write it.
//
// It walks the definition's own targets even for a service that moved one. A
// config is placed by where its volume lives on the host, which moving the
// volume inside the container does not change, so the file lands in the same
// place and the container sees it wherever the volume now is.
func (d Definition) ServicePath(target string) (string, bool) {
	mount := ""
	resolved := ""
	found := false

	for _, volume := range d.Service.Volumes {
		relative, ok := under(volume.Target, target)
		if !ok {
			continue
		}

		// the longest matching mount wins, so a config under a nested mount is
		// written through that mount rather than through its parent
		if found && len(path.Clean(volume.Target)) <= len(mount) {
			continue
		}

		mount = path.Clean(volume.Target)
		resolved = path.Join(strings.TrimPrefix(volume.Source, HostRootTemplate), relative)
		found = true
	}

	if !found {
		return "", false
	}

	return strings.TrimPrefix(resolved, "/"), true
}

// under reports whether target sits at or below root, and where.
func under(root string, target string) (string, bool) {
	root = path.Clean(root)
	target = path.Clean(target)

	if root == target {
		return "", true
	}

	if !strings.HasPrefix(target, root+"/") {
		return "", false
	}

	return strings.TrimPrefix(target, root+"/"), true
}

// RootfsMode is the mode a payload file is written with. A file below a bin
// directory is executable, because that is what a bin directory means and
// because an embedded file has no mode of its own to carry: it would otherwise
// arrive unable to run, which fails when the verb is used rather than when the
// definition is loaded.
func RootfsMode(name string) fs.FileMode {
	for _, segment := range strings.Split(path.Dir(path.Clean(name)), "/") {
		if segment == "bin" || segment == "sbin" {
			return 0755
		}
	}

	return 0644
}

// BaseCommands are the command names the tool implements itself. A definition
// declares what it can do by supplying these; anything else it wants belongs in
// CustomCommands.
var BaseCommands = map[string]bool{
	"connect": true,
	"export":  true,
	"import":  true,
	"reset":   true,
}

// CommandFor returns a command by name, base or custom.
func (d Definition) CommandFor(name string) (Command, bool) {
	if command, ok := d.Dokku.Commands[name]; ok {
		return command, true
	}

	command, ok := d.Dokku.CustomCommands[name]
	return command, ok
}

// AllDatabasesSuffix names the every-database form of export and import where
// commands are addressed by name, as in the checks a definition is parsed with.
const AllDatabasesSuffix = ".all_databases"

// TriggerFor returns the command a definition declares for a dokku trigger.
func (d Definition) TriggerFor(name string) (Command, bool) {
	command, ok := d.Dokku.Triggers[name]
	return command, ok
}

// TriggerNames returns the triggers a definition implements, sorted so that
// what a plugin ships is the same on every generation.
func (d Definition) TriggerNames() []string {
	names := make([]string, 0, len(d.Dokku.Triggers))
	for name := range d.Dokku.Triggers {
		names = append(names, name)
	}

	sort.Strings(names)

	return names
}

// ImplementsCustom reports whether a datastore adds a command by this name.
func (d Definition) ImplementsCustom(name string) bool {
	_, ok := d.Dokku.CustomCommands[name]
	return ok
}

// WaitPort is the port readiness probes: the one the definition names, or the
// primary when it names none. It is the pair of PortFor and PrimaryPort that
// every caller was writing out by hand.
func (d Definition) WaitPort() (Port, bool) {
	if port, ok := d.PortFor(d.Dokku.Wait); ok {
		return port, true
	}

	return d.PrimaryPort()
}

// WithDefaultAccount returns the scope rendered as the service's own database
// and the account it was created with, which is what every template addresses
// unless a link or a command names another. The account's name is a template
// of its own, such as the service name, rendered against the rest of the
// scope; one that cannot be rendered is left empty, so that a dsn naming it
// names no one rather than the wrong account. A scope that already names a
// database keeps it as the default.
func (d Definition) WithDefaultAccount(scope Scope) Scope {
	if scope.DefaultDatabase == "" {
		scope.DefaultDatabase = scope.Database
	}

	users := d.Dokku.Users
	if users == nil {
		return scope
	}

	if username, err := Render(users.Default, scope); err == nil {
		scope.Username = username
		scope.DefaultUsername = username
	}
	scope.Password = scope.Secret[users.Secret]

	return scope
}
