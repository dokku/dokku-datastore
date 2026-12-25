package internal

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"github.com/dokku/dokku-datastore/internal/definition"
	"github.com/dokku/dokku-datastore/internal/hostenv"
	"github.com/dokku/dokku-datastore/internal/service"

	"github.com/josegonzalez/cli-skeleton/command"
	flag "github.com/spf13/pflag"
)

// PluginCommand is implemented by the commands a dokku datastore plugin exposes
// as subcommands. Both the plugin help and the generated plugin readme render
// from it, which is what keeps the two in agreement.
type PluginCommand interface {
	// Name is the subcommand name, without the plugin's command prefix
	Name() string

	// Description is a template for the one line description of the command
	Description() string

	// Usage is a template for the argument sketch rendered after the command name
	Usage() string

	// Documentation is a template for the long form documentation of the command
	Documentation() string

	// Group is the readme usage section the command is documented under
	Group() string

	// Arguments are the positional arguments the command accepts
	Arguments() []command.Argument

	// FlagSet are the flags the command accepts
	FlagSet() *flag.FlagSet
}

// globalFlags are added to every command's flag set, by the cli framework or
// for dokku's own global flags, which dokku consumes before a plugin ever sees
// them. They are not the command's own, so they are left out of the
// documentation
var globalFlags = map[string]bool{
	"debug":    true,
	"format":   true,
	"no-color": true,
	"no-input": true,
	"no-pager": true,
	"quiet":    true,
	"trace":    true,
}

// DocumentationData is what a command's templates are rendered against. It
// flattens the datastore's properties into the names the bash annotations used,
// so the migrated prose reads the same way.
type DocumentationData struct {
	AltAlias       string
	CommandPrefix  string
	DefaultAlias   string
	Image          string
	ImageVersion   string
	PluginVariable string
	Port           string
	PortList       string
	Scheme         string
	Title          string

	// ExportArgs and ImportArgs are whether the datastore passes extra
	// arguments on to its export and import tools, so that a datastore that
	// refuses them is never documented as taking them
	ExportArgs bool
	ImportArgs bool

	// AllDatabases is whether the datastore can export and import every
	// database in a service, which is also what its backups then hold
	AllDatabases bool

	// Backups is whether the datastore can be backed up, so that one that
	// cannot is never documented as having backup settings
	Backups bool

	// JDBC is whether an app can be linked to the datastore with --jdbc, so
	// that one with no jdbc driver is never documented as taking the flag.
	// JDBCURL and JDBCUsername are what such a link sets, for the lollipop
	// service the examples use.
	JDBC         bool
	JDBCURL      string
	JDBCUsername string

	// ReservedNames are the service names create and clone refuse, because the
	// database a service is named after would be one the datastore keeps
	ReservedNames []string

	// ReservedPrefixes are the starts of names an account cannot be given,
	// which a service named after its account is refused as well
	ReservedPrefixes []string

	// Sections are the readme sections the datastore's definitions add, which
	// belong to no command
	Sections []definition.DocumentationSection

	// Flavors are the images other than the datastore's own that it ships
	// definitions for, such as pgvector/pgvector for postgres, each at the
	// version its newest definition pins
	Flavors []DocumentedImage

	// Definitions are the names of the datastore's definitions, oldest first,
	// and empty for a datastore with only the one, where there is nothing to
	// choose between
	Definitions []string

	// Volumes are the volumes a service can move, one entry for each volume of
	// each of the datastore's definitions, since a datastore split by major
	// version mounts its data somewhere different in each. Empty for a
	// datastore that mounts nothing.
	Volumes []DocumentedVolume

	// VolumeKey is the volume the examples move: the data volume where there
	// is one, and otherwise the first the datastore mounts
	VolumeKey string

	// VolumeKeys are the volumes a service of the datastore can move, each
	// once, whichever of its definitions mounts it
	VolumeKeys []string

	// Migrates is whether an upgrade onto one of the datastore's definitions
	// from another carries the data across, which is what the upgrade has to
	// be told to stop the linked apps for
	Migrates bool

	// InPlace are the moves between two of the datastore's definitions that a
	// step migrates the data for in place, ordered by the definition moved onto
	// and then the one moved off, oldest first. Any other move onto a
	// definition that migrates exports and imports the data.
	InPlace []DocumentedMigration

	// Password and RootPassword are whether a service of the datastore has a
	// password and a root password set can change, so that one without is
	// never documented as having one
	Password     bool
	RootPassword bool

	// PasswordRestarts is whether changing the password stops and starts the
	// service, which set is only allowed to do with --allow-restart
	PasswordRestarts bool

	// ServiceMemory is whether the datastore can be told the memory it uses
	// for itself, ServiceMemoryDefault what a new service is given, zero for
	// none, and ServiceMemoryLive whether a running service takes a change
	// without its container being made again
	ServiceMemory        bool
	ServiceMemoryDefault int
	ServiceMemoryLive    bool

	// EnabledPlugins are the plugins a new service runs, which the
	// enabled-plugins setting changes. Empty for a datastore that does not
	// choose its plugins.
	EnabledPlugins []string

	// Databases is whether an app can be linked to, and a command can address,
	// a database other than the one named for the service. MakesDatabases is
	// whether those are made with create-database, and FixedDatabases the
	// number of them a datastore that does not make them always has.
	Databases      bool
	MakesDatabases bool
	FixedDatabases int

	// DatabaseNameRule completes "a database name may only ..." for the names
	// create-database takes, which is s3's rule for bucket names on a
	// datastore whose databases are buckets
	DatabaseNameRule string

	// Users is whether a service can be given users beside its own, which an
	// app can be linked as
	Users bool

	// SharedLinks are two apps linked to one service, each on a database, as a
	// user, or both, of its own. Empty for a datastore that has neither to give.
	SharedLinks []DocumentedLink

	// License is the terms the datastore's image runs under, which creating a
	// service accepts, as its newest definition declares them. Nil for a
	// datastore whose image asks for nothing.
	License *definition.License
}

// Command is one of the datastore's commands as dokku is asked for it, which
// templates write as {{.Command "create"}}: postgres:create for a plugin of its
// own, and datastore:create postgres under a command namespace. Writing the
// prefix and the name out by hand instead would document a command that does
// not exist under a namespace.
func (d DocumentationData) Command(name string) string {
	return hostenv.Invocation(d.CommandPrefix, name)
}

// DocumentedImage is an image and the version a definition pins for it.
type DocumentedImage struct {
	Image        string
	ImageVersion string
}

// DocumentedVolume is a volume a definition mounts and where it mounts it.
type DocumentedVolume struct {
	Definition string
	Key        string
	Target     string
}

// DocumentedMigration is a move between two definitions that migrates the data
// in place, and the image the step doing it runs.
type DocumentedMigration struct {
	From  string
	To    string
	Image string
}

// DocumentedLink is an app linked to the lollipop service the examples use, on
// a database and as a user made for it, and the url the link sets. Database and
// User are each empty for a datastore that has none.
type DocumentedLink struct {
	App      string
	Database string
	User     string
	URL      string
}

// DocumentationDataInput is the input for the NewDocumentationData function
type DocumentationDataInput struct {
	// Datastore is the datastore the documentation is rendered for
	Datastore *service.Datastore

	// PluginDir is the plugin checkout to read the pinned image out of. When it
	// is empty, only the environment and the datastore's defaults are consulted.
	PluginDir string
}

// NewDocumentationData builds the template data for a datastore
func NewDocumentationData(input DocumentationDataInput) DocumentationData {
	properties := input.Datastore.Properties()

	ports := make([]string, 0, len(properties.Ports))
	for _, port := range properties.Ports {
		ports = append(ports, strconv.Itoa(port))
	}

	port := ""
	if len(ports) > 0 {
		port = ports[0]
	}

	image, imageVersion := documentedImage(properties)
	volumes := documentedVolumes(input.Datastore)

	serviceMemory := input.Datastore.Definition.Dokku.ServiceMemory
	serviceMemoryDefault := 0
	if serviceMemory != nil {
		serviceMemoryDefault = serviceMemory.Default
	}

	jdbcURL, jdbcUsername := documentedJDBC(input.Datastore)

	databases := input.Datastore.Definition.Dokku.Databases
	fixedDatabases := 0
	if databases != nil {
		fixedDatabases = databases.Fixed
	}

	return DocumentationData{
		AltAlias:         properties.AltAlias,
		CommandPrefix:    properties.CommandPrefix,
		DefaultAlias:     properties.DefaultAlias,
		Image:            image,
		ImageVersion:     imageVersion,
		PluginVariable:   properties.PluginVariable,
		Port:             port,
		PortList:         strings.Join(ports, " "),
		Scheme:           properties.Scheme,
		Title:            input.Datastore.Title(),
		ExportArgs:       input.Datastore.AcceptsExtraArgs("export"),
		ImportArgs:       input.Datastore.AcceptsExtraArgs("import"),
		AllDatabases:     input.Datastore.ExportsAllDatabases(),
		Backups:          service.Implements(input.Datastore, "backup"),
		JDBC:             input.Datastore.SupportsJDBC(),
		JDBCURL:          jdbcURL,
		JDBCUsername:     jdbcUsername,
		ReservedNames:    input.Datastore.Definition.Dokku.ReservedNames,
		ReservedPrefixes: reservedPrefixes(input.Datastore),
		Sections:         input.Datastore.Documentation(),
		Flavors:          documentedFlavors(input.Datastore),
		Definitions:      documentedDefinitions(input.Datastore),
		Volumes:          volumes,
		VolumeKey:        documentedVolumeKey(input.Datastore),
		VolumeKeys:       documentedVolumeKeys(volumes),
		Migrates:         documentedMigrates(input.Datastore),
		InPlace:          documentedInPlace(input.Datastore),

		Password:         documentedSecret(input.Datastore, "password").Changeable(),
		RootPassword:     documentedSecret(input.Datastore, "root_password").Changeable(),
		PasswordRestarts: documentedSecret(input.Datastore, "password").RestartsService(),

		ServiceMemory:        serviceMemory != nil,
		ServiceMemoryDefault: serviceMemoryDefault,
		ServiceMemoryLive:    serviceMemory != nil && serviceMemory.Change != nil,

		EnabledPlugins: documentedEnabledPlugins(input.Datastore),

		Databases:      databases != nil,
		MakesDatabases: databases.Makes(),
		FixedDatabases: fixedDatabases,

		DatabaseNameRule: databases.NamingRule().Rule(),
		Users:            input.Datastore.SupportsUsers(),
		SharedLinks:      documentedSharedLinks(input.Datastore),

		License: documentedLicense(input.Datastore),
	}
}

// documentedLicense is the license the newest of a datastore's definitions to
// declare one runs under, which is the one a new service accepts
func documentedLicense(datastore *service.Datastore) *definition.License {
	var license *definition.License
	for _, found := range datastore.Definitions() {
		if found.Dokku.License != nil {
			license = found.Dokku.License
		}
	}

	return license
}

// documentedSecret is one of the secrets a datastore's services keep, as its
// newest definition declares it, and empty for one it does not have
func documentedSecret(datastore *service.Datastore, name string) definition.Secret {
	return datastore.Definition.Dokku.Secrets[name]
}

// documentedJDBC is the jdbc url and username a link made with --jdbc sets for
// the lollipop service the examples use, rendered from the definition so that
// the documentation names the driver and account the link really does. Both
// are empty for a datastore with no jdbc driver.
func documentedJDBC(datastore *service.Datastore) (string, string) {
	jdbc := datastore.Definition.Dokku.JDBC
	if jdbc == nil {
		return "", ""
	}

	scope := documentedScope(datastore)
	url, err := definition.Render(jdbc.URL, scope)
	if err != nil {
		return "", ""
	}

	username, err := definition.Render(jdbc.Username, scope)
	if err != nil {
		return "", ""
	}

	return url, username
}

// documentedScope is what the lollipop service the examples use renders its
// templates against, as the account it was created with. No such service has to
// exist, so nothing is read off disk and every secret is a placeholder.
func documentedScope(datastore *service.Datastore) definition.Scope {
	dokku := datastore.Definition.Dokku

	database := dokku.Databases.NamingRule().Sanitize("lollipop")
	if dokku.Databases != nil && !dokku.Databases.Makes() {
		database = dokku.Databases.Default
	}

	scope := definition.Scope{
		ServiceName:     "lollipop",
		Host:            fmt.Sprintf("dokku-%s-lollipop", datastore.Properties().CommandPrefix),
		Database:        database,
		DefaultDatabase: database,
		Scheme:          dokku.Scheme,
		Secret:          map[string]string{},
		Port:            map[string]int{},
	}
	for name := range dokku.Secrets {
		scope.Secret[name] = "SOME_PASSWORD"
	}
	for _, port := range datastore.Definition.Service.Ports {
		scope.Port[port.Name] = port.Target
	}

	return datastore.Definition.WithDefaultAccount(scope)
}

// documentedSharedLinks are two apps sharing the lollipop service, with the url
// each is given rendered from the definition, so that the documentation shows
// what the links really set. Nil for a datastore with neither databases nor
// users to tell the apps apart by.
func documentedSharedLinks(datastore *service.Datastore) []DocumentedLink {
	databases := datastore.Definition.Dokku.Databases
	if databases == nil && !datastore.SupportsUsers() {
		return nil
	}

	links := []DocumentedLink{
		{App: "playground", Database: "paintshop", User: "painter"},
		{App: "workshop", Database: "gallery", User: "curator"},
	}
	for i := range links {
		link := &links[i]
		scope := documentedScope(datastore)

		switch {
		case databases == nil:
			link.Database = ""
		case !databases.Makes():
			link.Database = strconv.Itoa(i + 1)
		}
		if link.Database != "" {
			scope.Database = link.Database
		}

		if datastore.SupportsUsers() {
			scope.Username = link.User
			scope.Password = "SOME_PASSWORD"
		} else {
			link.User = ""
		}

		url, err := definition.Render(datastore.Definition.Dokku.DSN, scope)
		if err != nil {
			return nil
		}
		link.URL = url
	}

	return links
}

// documentedMigrates is whether any of a datastore's definitions migrates the
// data of a service moved onto it.
func documentedMigrates(datastore *service.Datastore) bool {
	for _, found := range datastore.Definitions() {
		if found.Dokku.Upgrade.Migrate {
			return true
		}
	}

	return false
}

// documentedInPlace is every move between two of a datastore's definitions
// that a step migrates the data for in place. A step is only run for a
// definition that migrates, and only from a definition the datastore has, so
// nothing else is documented.
func documentedInPlace(datastore *service.Datastore) []DocumentedMigration {
	definitions := datastore.Definitions()
	migrations := []DocumentedMigration{}
	for _, to := range definitions {
		if !to.Dokku.Upgrade.Migrate {
			continue
		}

		for _, from := range definitions {
			step, ok := to.Dokku.Upgrade.From[from.Name]
			if !ok {
				continue
			}

			migrations = append(migrations, DocumentedMigration{
				From:  from.Name,
				To:    to.Name,
				Image: step.Image,
			})
		}
	}

	return migrations
}

// documentedVolumeKeys is each volume named once, in the order they are first
// seen
func documentedVolumeKeys(volumes []DocumentedVolume) []string {
	keys := []string{}
	for _, volume := range volumes {
		if !slices.Contains(keys, volume.Key) {
			keys = append(keys, volume.Key)
		}
	}

	return keys
}

// documentedVolumes is every volume of every definition of a datastore, in the
// order its definitions are kept and each declares its volumes.
func documentedVolumes(datastore *service.Datastore) []DocumentedVolume {
	volumes := []DocumentedVolume{}
	for _, found := range datastore.Definitions() {
		for _, volume := range found.Service.Volumes {
			volumes = append(volumes, DocumentedVolume{
				Definition: found.Name,
				Key:        definition.VolumeKey(volume),
				Target:     volume.Target,
			})
		}
	}

	return volumes
}

// documentedVolumeKey is the volume the examples move, which is the data one
// wherever a datastore has one since that is what moving is usually for.
func documentedVolumeKey(datastore *service.Datastore) string {
	keys := datastore.Definition.VolumeKeys()
	if slices.Contains(keys, "data") {
		return "data"
	}

	if len(keys) > 0 {
		return keys[0]
	}

	return ""
}

// documentedFlavors is every image a datastore ships definitions for besides
// its own, in the order its definitions are kept, at the version the newest of
// each pins. Definitions come oldest first, so the last one seen for an image
// is the one a create naming only that image lands on.
func documentedFlavors(datastore *service.Datastore) []DocumentedImage {
	own := datastore.Definition.DefaultImage
	flavors := []DocumentedImage{}
	seen := map[string]int{}
	for _, found := range datastore.Definitions() {
		if found.DefaultImage == own {
			continue
		}

		documented := DocumentedImage{Image: found.DefaultImage, ImageVersion: found.DefaultImageVersion}
		if index, ok := seen[found.DefaultImage]; ok {
			flavors[index] = documented
			continue
		}

		seen[found.DefaultImage] = len(flavors)
		flavors = append(flavors, documented)
	}

	return flavors
}

// documentedDefinitions is every definition a service of the datastore can be
// placed on by name, or nothing when there is only the one.
func documentedDefinitions(datastore *service.Datastore) []string {
	found := datastore.Definitions()
	if len(found) < 2 {
		return nil
	}

	names := make([]string, 0, len(found))
	for _, one := range found {
		names = append(names, one.Name)
	}

	return names
}

// documentedImage works out which image the readme and the help are written
// about, which is the image the definition pins.
//
// The environment of whoever generated the docs is not consulted. An operator
// picks another image with --image and --image-version, since an exported
// variable does not reach the binary on a host whose sudo drops the caller's
// environment, so a readme written from one would describe a default no command
// runs with.
//
// A plugin no longer pins the image in a Dockerfile of its own. It pins it in the
// definition, which is where this comes from, so the two cannot say different
// things.
func documentedImage(properties service.ServiceStruct) (string, string) {
	return properties.DefaultImage, properties.DefaultImageVersion
}

// RenderDocumentation fills a template from a command in for a datastore
func RenderDocumentation(body string, data DocumentationData) (string, error) {
	parsed, err := template.New("documentation").Option("missingkey=error").Parse(body)
	if err != nil {
		return "", fmt.Errorf("unable to parse the documentation template: %w", err)
	}

	var rendered bytes.Buffer
	if err := parsed.Execute(&rendered, data); err != nil {
		return "", fmt.Errorf("unable to render the documentation template: %w", err)
	}

	return rendered.String(), nil
}

// DocLineKind is the sort of content a line of documentation holds
type DocLineKind int

const (
	// DocProse is a line of plain text
	DocProse DocLineKind = iota

	// DocCommand is a shell command the reader can paste
	DocCommand

	// DocCode is a literal line, indented by four spaces in the source
	DocCode

	// DocNote is a blockquote, introduced by a leading >
	DocNote

	// DocBlank is an empty line, used to separate paragraphs
	DocBlank
)

// DocLine is one line of rendered documentation, with the sort of content it holds
type DocLine struct {
	Kind DocLineKind
	Text string
}

// DocBlock is a run of consecutive documentation lines of a single kind
type DocBlock struct {
	Kind  DocLineKind
	Lines []string
}

// classifyDocLine reports what sort of content a documentation line holds. The
// rules are the ones the bash annotations were written against: a line is a
// command when it invokes dokku or exports a variable, a literal when it is
// indented further, and a note when it opens with a blockquote marker.
func classifyDocLine(line string) DocLineKind {
	switch {
	case strings.TrimSpace(line) == "":
		return DocBlank
	case strings.HasPrefix(line, "export ") || strings.HasPrefix(line, "dokku "):
		return DocCommand
	case strings.HasPrefix(line, ">"):
		return DocNote
	case strings.HasPrefix(line, "    "):
		return DocCode
	default:
		return DocProse
	}
}

// ParseDocumentation classifies each line of rendered documentation
func ParseDocumentation(body string) []DocLine {
	if body == "" {
		return nil
	}

	lines := []DocLine{}
	for _, line := range strings.Split(body, "\n") {
		lines = append(lines, DocLine{Kind: classifyDocLine(line), Text: line})
	}

	return lines
}

// DocumentationBlocks groups rendered documentation into runs of a single kind.
// Blank lines are dropped, since a change of kind is what separates one block
// from the next.
func DocumentationBlocks(body string) []DocBlock {
	blocks := []DocBlock{}
	for _, line := range ParseDocumentation(body) {
		if line.Kind == DocBlank {
			continue
		}

		if len(blocks) == 0 || blocks[len(blocks)-1].Kind != line.Kind {
			blocks = append(blocks, DocBlock{Kind: line.Kind})
		}

		last := &blocks[len(blocks)-1]
		last.Lines = append(last.Lines, strings.TrimSpace(line.Text))
	}

	return blocks
}

// DocumentedFlag is a flag as the plugin documentation presents it
type DocumentedFlag struct {
	// Label is the flag as it is written on the command line
	Label string

	// Description is what the flag does
	Description string
}

// DocumentedFlags returns the flags a command accepts, leaving out the ones
// dokku consumes on the plugin's behalf. The flag set sorts by name, so the
// order is stable across runs.
func DocumentedFlags(c PluginCommand, data DocumentationData) ([]DocumentedFlag, error) {
	flags := []DocumentedFlag{}
	var err error
	documenter, filters := c.(FlagDocumenter)
	c.FlagSet().VisitAll(func(f *flag.Flag) {
		if err != nil || globalFlags[f.Name] {
			return
		}

		if filters && !documenter.DocumentsFlag(f.Name, data) {
			return
		}

		label := "--" + f.Name
		if f.Shorthand != "" {
			label = "-" + f.Shorthand + "|" + label
		}

		valueType, usage := flag.UnquoteUsage(f)
		if valueType != "" {
			label = label + " <" + valueType + ">"
		}

		description, renderErr := RenderDocumentation(usage, data)
		if renderErr != nil {
			err = renderErr
			return
		}

		flags = append(flags, DocumentedFlag{Label: label, Description: description})
	})

	return flags, err
}

// FlagDocumenter is a command with flags only some datastores accept. A flag it
// does not document for a datastore is still parsed, and refused when given, but
// is left out of that datastore's help and readme rather than described as
// something it can do.
type FlagDocumenter interface {
	DocumentsFlag(name string, data DocumentationData) bool
}

// DocumentedArguments returns the positional arguments a command accepts. The
// datastore type is left out, since the plugin supplies it rather than the user.
func DocumentedArguments(c PluginCommand) []DocumentedFlag {
	arguments := []DocumentedFlag{}
	for _, argument := range c.Arguments() {
		if argument.Name == "datastore-type" {
			continue
		}

		arguments = append(arguments, DocumentedFlag{
			Label:       argument.Name,
			Description: argument.Description,
		})
	}

	return arguments
}

// documentedEnabledPlugins are the plugins a new service of the datastore runs,
// empty for one that does not choose its plugins
func documentedEnabledPlugins(datastore *service.Datastore) []string {
	if datastore.Definition.Dokku.Plugins == nil {
		return nil
	}

	return datastore.Definition.Dokku.Plugins.Enabled
}

// reservedPrefixes are the starts of names a datastore keeps for accounts of
// its own, for one that makes accounts
func reservedPrefixes(s *service.Datastore) []string {
	if s.Definition.Dokku.Users == nil {
		return nil
	}

	return s.Definition.Dokku.Users.ReservedPrefixes
}
