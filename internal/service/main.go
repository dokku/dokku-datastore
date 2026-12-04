package service

import (
	"io"
	"sort"

	"github.com/dokku/dokku-datastore/internal/hostenv"
	"github.com/dokku/dokku-datastore/internal/registry"
)

// ServiceStruct is the structure for a service
type ServiceStruct struct {
	// AltAlias is the prefix used to generate an alternate config url alias when
	// the default alias is already in use
	AltAlias string

	// CommandPrefix is the command prefix for a service
	CommandPrefix string

	// DataDirectory is the directory under the services root a datastore's
	// services live in. It is the command prefix for all but graphite, and is
	// separate from it because the two are separate facts.
	DataDirectory string

	// DefaultAlias is the prefix of the config variable a linked app receives the
	// service url on
	DefaultAlias string

	// ConfigVariable is the configuration variable for a service
	ConfigVariable string

	// ConfigSuffix is the suffix for the configuration directory
	ConfigSuffix string

	// DefaultImage is the default image for a service
	DefaultImage string

	// DefaultImageVersion is the default image version for a service
	DefaultImageVersion string

	// EnvVariable is the environment variable for a service
	EnvVariable string

	// ImagePullVariable is the image pull variable for a service
	ImagePullVariable string

	// PluginVariable is the plugin variable for a service
	PluginVariable string

	// Ports is the ports for a service
	Ports []int

	// PublishedPorts are the container ports an exposed service is reached on,
	// in the same order. Each is the one in Ports unless the definition exposes
	// another
	PublishedPorts []int

	// Protocols are the protocol each of Ports speaks, tcp or udp, in the same
	// order
	Protocols []string

	// Scheme is the scheme for a service
	Scheme string

	// WaitPort is the port to wait for a service to be ready
	WaitPort int

	// WaitTimeoutVariable is the environment variable a host sets the readiness
	// wait timeout for every service of a datastore with
	WaitTimeoutVariable string
}

// CreateServiceContainerInput is the input for the CreateServiceContainer function
type CreateServiceContainerInput struct {
	// Datastore is the service to create the container for
	Datastore *Datastore

	// ServiceName is the name of the service to create the container for
	ServiceName string

	// TaggedImage is the tagged image to use for the container
	TaggedImage string
}

// ConnectToServiceInput is the input for the ConnectToService function
type ConnectToServiceInput struct {
	// Datastore is the service to connect to
	Datastore *Datastore

	// ServiceName is the name of the service to connect to
	ServiceName string

	// Account is the database and user to connect as, empty for the
	// service's own
	Account Account
}

// ExportServiceInput is the input for the ExportService function
type ExportServiceInput struct {
	// Datastore is the service to export
	Datastore *Datastore

	// ServiceName is the name of the service to export
	ServiceName string

	// Writer receives the exported data
	Writer io.Writer

	// ExtraArgs are passed to the export command for this export alone, in
	// place of the service's export-args. Empty uses the property.
	ExtraArgs []string

	// AllDatabases exports every database in the service rather than only the
	// one named for it, which only a datastore that declares it can do
	AllDatabases bool

	// Database is the database to export in place of the service's own
	Database string
}

// ImportServiceInput is the input for the ImportService function
type ImportServiceInput struct {
	// Datastore is the service to import into
	Datastore *Datastore

	// Reader supplies the data to import
	Reader io.Reader

	// ServiceName is the name of the service to import into
	ServiceName string

	// ExtraArgs are passed to the import command for this import alone, in
	// place of the service's import-args. Empty uses the property.
	ExtraArgs []string

	// AllDatabases loads a dump of every database in a service, the kind an
	// export with AllDatabases writes, rather than one of a single database
	AllDatabases bool

	// Database is the database to import into in place of the service's own
	Database string
}

// ResetServiceInput is the input for the ResetService function
type ResetServiceInput struct {
	// Datastore is the service to reset
	Datastore *Datastore

	// ServiceName is the name of the service to reset
	ServiceName string

	// Database is the database to reset in place of the service's own
	Database string
}

var (
	// PluginDataRoot is the root of the plugin data
	PluginDataRoot string

	// PluginPath is the path to the plugin
	PluginPath string

	// DokkuLibRoot is the root of the dokku library
	DokkuLibRoot string

	// DokkuLibHostRoot is the root of the dokku library host
	DokkuLibHostRoot string
)

// Datastores is the map of datastores
var Datastores = map[string]*Datastore{}

// LoadError is why the datastores could not be loaded, or nil when they were.
//
// A definition that does not parse is a datastore that cannot be operated, and
// carrying on would report it as an unsupported type rather than as the broken
// definition it is, so every command reports this before anything else. It is
// kept rather than panicked on because the first load happens before whatever
// embeds the binary has had the chance to say where definitions come from.
var LoadError error

// init initializes the services
func init() {
	DokkuLibRoot = hostenv.LibRoot()
	DokkuLibHostRoot = hostenv.LibHostRoot()
	PluginPath = hostenv.PluginPath()
	PluginDataRoot = hostenv.DataRoot()

	Load() //nolint:errcheck
}

// Load resolves every datastore again, from the embedded definitions and any
// the plugin checkout overrides them with. It is run once on start, and again
// by anything that changes where definitions come from, such as setting a
// command namespace, which ignores plugin checkouts.
func Load() error {
	LoadError = nil
	Datastores = map[string]*Datastore{}

	loaded, err := registry.Load(registry.LoadInput{PluginDir: hostenv.PluginCheckout()})
	if err != nil {
		LoadError = err
		return err
	}

	for _, name := range loaded.Plugins() {
		found, err := loaded.For(name, "")
		if err != nil {
			LoadError = err
			return err
		}

		// the registry is kept rather than discarded here: a datastore split by
		// major version resolves to its newest definition until a service says
		// otherwise, and the service is not known yet
		Datastores[name] = &Datastore{Definition: found, registry: loaded}
	}

	return nil
}

// Types returns every datastore type, sorted.
func Types() []string {
	types := make([]string, 0, len(Datastores))
	for name := range Datastores {
		types = append(types, name)
	}

	sort.Strings(types)
	return types
}
