package service

import (
	"context"
	"fmt"
	"github.com/dokku/dokku-datastore/internal/hostenv"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dokku/dokku-datastore/internal/backend"

	"github.com/dokku/dokku/plugins/common"
)

// AmbassadorContainerName gets the name of the ambassador container for a service
func AmbassadorContainerName(s *Datastore, serviceName string) string {
	commandPrefix := s.Properties().CommandPrefix
	return fmt.Sprintf("dokku.%s.%s.ambassador", commandPrefix, serviceName)
}

// RemoveAmbassadorContainer removes the ambassador container for a service,
// running or not
func RemoveAmbassadorContainer(ctx context.Context, s *Datastore, serviceName string) error {
	ambassadorName := AmbassadorContainerName(s, serviceName)
	if err := backend.Remove(ctx, ambassadorName); err != nil {
		return fmt.Errorf("failed to remove container %s: %w", ambassadorName, err)
	}

	return nil
}

// containerNames are the containers that make up a service, which is all the
// backend needs to know about it.
func containerNames(s *Datastore, serviceName string) backend.Names {
	return backend.Names{
		Container:  ContainerName(s, serviceName),
		Ambassador: AmbassadorContainerName(s, serviceName),
	}
}

// ConfigOptions gets the config options for a service
func ConfigOptions(s *Datastore, serviceName string) string {
	serviceRoot := Folders(s, serviceName).Root
	return common.ReadFirstLine(filepath.Join(serviceRoot, "CONFIG_OPTIONS"))
}

// ContainerExists checks to see if a container exists
func ContainerExists(ctx context.Context, containerID string) bool {
	return backend.Exists(ctx, containerID)
}

// ContainerID gets the container ID for a service
func ContainerID(s *Datastore, serviceName string) string {
	serviceFiles := Files(s, serviceName)
	return common.ReadFirstLine(serviceFiles.ID)
}

// ContainerIPInput is the input for the ContainerIP function
type ContainerIPInput struct {
	// ContainerID is the ID of the container to get the IP for
	ContainerID string

	// Datastore is the service to get the IP for
	Datastore *Datastore

	// ServiceName is the name of the service to get the IP for
	ServiceName string
}

// ContainerIP gets the container IP for a service
func ContainerIP(ctx context.Context, input ContainerIPInput) string {
	if input.ContainerID == "" {
		input.ContainerID = LiveContainerID(ctx, LiveContainerIDInput{
			Datastore:   input.Datastore,
			ServiceName: input.ServiceName,
		})
	}

	return backend.IP(ctx, input.ContainerID, InitialNetwork(input.Datastore, input.ServiceName))
}

// ContainerName gets the name of a service
func ContainerName(s *Datastore, serviceName string) string {
	commandPrefix := s.Properties().CommandPrefix
	return fmt.Sprintf("dokku.%s.%s", commandPrefix, serviceName)
}

// DNSHostname gets the DNS hostname for a service
func DNSHostname(s *Datastore, serviceName string) string {
	serviceName = ContainerName(s, serviceName)
	return strings.NewReplacer(".", "-", "_", "-").Replace(serviceName)
}

// EnterServiceContainerInput is the input for the EnterServiceContainer function
type EnterServiceContainerInput struct {
	// Datastore is the service to enter
	Datastore *Datastore

	// ServiceName is the name of the service to enter
	ServiceName string

	// Command is what to run in the container, a shell when empty
	Command []string
}

// enterShells are the shells enter opens when given no command, in order of
// preference. bash comes first because it is what the bash plugins opened.
var enterShells = []string{"/bin/bash", "/bin/sh"}

// findShell returns the first of enterShells a container has. Each is asked to
// run nothing before one is opened, rather than falling back once opening one
// fails: an interactive shell exits with the status of the last command run in
// it, so a missing bash cannot be told apart from a session whose last command
// was not found.
func findShell(ctx context.Context, containerID string) (string, bool) {
	for _, shell := range enterShells {
		err := backend.Exec(ctx, backend.ExecInput{
			Container: containerID,
			Argv:      []string{shell, "-c", "true"},
			Stdout:    io.Discard,
			Stderr:    io.Discard,
		})
		if err == nil {
			return shell, true
		}
	}

	return "", false
}

// EnterServiceContainer enters a service container
func EnterServiceContainer(ctx context.Context, input EnterServiceContainerInput) error {
	containerID := LiveContainerID(ctx, LiveContainerIDInput{
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
	})
	if containerID == "" {
		return fmt.Errorf("%s container %s does not exist", input.Datastore.Properties().CommandPrefix, input.ServiceName)
	}

	if !ContainerExists(ctx, containerID) {
		return fmt.Errorf("%s container %s does not exist", input.Datastore.Properties().CommandPrefix, input.ServiceName)
	}

	status := Status(ctx, StatusInput{ContainerID: containerID})
	if strings.ToLower(status) != "running" {
		return fmt.Errorf("%s container %s is not running", input.Datastore.Properties().CommandPrefix, input.ServiceName)
	}

	argv := input.Command
	if len(argv) == 0 {
		shell, ok := findShell(ctx, containerID)
		if !ok {
			return fmt.Errorf("the %s image has no shell, so enter needs a command to run", input.Datastore.Title())
		}

		argv = []string{shell}
	}

	// a terminal is only asked for when there is one, as a command run from
	// cron has none and docker refuses to allocate one for it
	err := backend.Exec(ctx, backend.ExecInput{
		Container: containerID,
		Argv:      argv,
		TTY:       backend.HasTerminal(os.Stdin),
		Stdin:     os.Stdin,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
	})
	if err != nil {
		return fmt.Errorf("failed to exec container: %w", err)
	}

	return nil
}

// Exists checks if a service exists
func Exists(ctx context.Context, s *Datastore, serviceName string) bool {
	serviceFolders := Folders(s, serviceName)
	return common.DirectoryExists(serviceFolders.Root)
}

// Password gets the password for a service, or an empty string when it has none
func Password(s *Datastore, serviceName string) string {
	return common.ReadFirstLine(Files(s, serviceName).Password)
}

// ExposedHostPorts gets the host ports a service is exposed on. The port file
// holds them whitespace delimited, in the same order as the datastore's own
// ports, which is the format the bash datastore plugins write.
func ExposedHostPorts(s *Datastore, serviceName string) []string {
	serviceFiles := Files(s, serviceName)
	portFile := serviceFiles.Port

	if !common.FileExists(portFile) {
		return []string{}
	}

	lines, err := common.FileToSlice(portFile)
	if err != nil {
		return []string{}
	}

	ports := []string{}
	for _, line := range lines {
		ports = append(ports, strings.Fields(line)...)
	}

	return ports
}

// ValidateHostPort reports whether a value is a host port a service can be
// exposed on: a port, an ip:port that publishes it on an IPv4 address alone, or
// an [ip]:port for an IPv6 address.
func ValidateHostPort(value string) error {
	address, port := "", value
	if strings.HasPrefix(value, "[") {
		end := strings.Index(value, "]")
		rest, found := "", false
		if end >= 0 {
			rest, found = strings.CutPrefix(value[end+1:], ":")
		}
		if !found {
			return fmt.Errorf("invalid port %q, an IPv6 address must be written as [address]:port", value)
		}

		address, port = value[1:end], rest
		if ip, err := netip.ParseAddr(address); err != nil || !ip.Is6() {
			return fmt.Errorf("invalid port %q, %q is not an IPv6 address", value, address)
		}
	} else if strings.Contains(value, ":") {
		parts := strings.Split(value, ":")
		if len(parts) != 2 {
			return fmt.Errorf("invalid port %q, an IPv6 address must be written as [address]:port", value)
		}

		address, port = parts[0], parts[1]
		if ip, err := netip.ParseAddr(address); err != nil || !ip.Is4() {
			return fmt.Errorf("invalid port %q, %q is not an IPv4 address", value, address)
		}
	}

	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return fmt.Errorf("invalid port %q, a port must be a number between 1 and 65535", value)
	}

	return nil
}

// ExposedPorts gets the exposed ports for a service. A port with no address of
// its own is shown on the service's port-bind-address when it has one, since that
// is where it is published.
func ExposedPorts(s *Datastore, serviceName string) string {
	hostPorts := ExposedHostPorts(s, serviceName)
	if len(hostPorts) == 0 {
		return "-"
	}

	address := ServicePortBindAddress(s, serviceName)
	datastorePorts := s.Properties().Ports
	output := []string{}
	for i, hostPort := range hostPorts {
		if i >= len(datastorePorts) {
			break
		}

		if address != "" && !strings.Contains(hostPort, ":") {
			hostPort = net.JoinHostPort(address, hostPort)
		}

		output = append(output, fmt.Sprintf("%d->%s", datastorePorts[i], hostPort))
	}

	return strings.Join(output, " ")
}

// ServiceFiles is the files for a service
type ServiceFiles struct {
	// ConfigOptions is the config options file for the service
	ConfigOptions string

	// DatabaseName is the database name file for the service
	DatabaseName string

	// Env is the environment file for the service
	Env string

	// ID is the ID file for the service
	ID string

	// Links is the links file for the service
	Links string

	// Image is the image file for the service
	Image string

	// Definition is the file naming the definition a service runs. A datastore
	// split by major version has several, and which one a service was created
	// with decides where its data is mounted, so it is recorded rather than
	// worked out again each time from the image tag.
	Definition string

	// ImageVersion is the image version file for the service
	ImageVersion string

	// Memory is the memory file for the service
	Memory string

	// Password is the password file for the service
	Password string

	// Port is the port file for the service
	Port string

	// ServiceMemory is the file holding the memory the datastore is told to
	// use for itself, empty when it is left to the datastore
	ServiceMemory string

	// ShmSize is the shared memory size file for the service
	ShmSize string

	// EnabledPlugins is the file holding the plugins the service runs. A
	// service made before its definition chose plugins has none, and runs
	// every plugin.
	EnabledPlugins string

	// Backend records which execution backend the service was created with, so
	// that changing the host default does not move a service that already exists
	Backend string

	// Compose is the rendered compose file describing the service
	Compose string

	// PreCreate records the pre_create hook that last ran for the service, so
	// a hook that has changed since is run again before the next container is
	// made on what it fills
	PreCreate string
}

// LegacyCronDir is where earlier versions of the plugin wrote the cron file a
// scheduled backup ran from. A variable so that tests can point it elsewhere.
var LegacyCronDir = "/etc/cron.d"

// LegacyCronFile is the cron file an earlier version of the plugin wrote for a
// scheduled backup. Scheduled backups are now handed to dokku through the
// cron-entries trigger, so this is only read to migrate a service off it.
func LegacyCronFile(s *Datastore, serviceName string) string {
	return filepath.Join(LegacyCronDir, fmt.Sprintf("dokku-%s-%s", s.Properties().CommandPrefix, serviceName))
}

// Files returns the files for a service
func Files(s *Datastore, serviceName string) ServiceFiles {
	folders := Folders(s, serviceName)
	return ServiceFiles{
		ConfigOptions:  filepath.Join(folders.Root, "CONFIG_OPTIONS"),
		DatabaseName:   filepath.Join(folders.Root, "DATABASE_NAME"),
		Env:            filepath.Join(folders.Root, "ENV"),
		ID:             filepath.Join(folders.Root, "ID"),
		Links:          filepath.Join(folders.Root, "LINKS"),
		Image:          filepath.Join(folders.Root, "IMAGE"),
		Definition:     filepath.Join(folders.Root, "DEFINITION"),
		ImageVersion:   filepath.Join(folders.Root, "IMAGE_VERSION"),
		Memory:         filepath.Join(folders.Root, "MEMORY"),
		Password:       filepath.Join(folders.Root, "PASSWORD"),
		Port:           filepath.Join(folders.Root, "PORT"),
		ServiceMemory:  filepath.Join(folders.Root, "SERVICE_MEMORY"),
		ShmSize:        filepath.Join(folders.Root, "SHM_SIZE"),
		EnabledPlugins: filepath.Join(folders.Root, "ENABLED_PLUGINS"),
		Backend:        filepath.Join(folders.Root, "BACKEND"),
		Compose:        filepath.Join(folders.Root, "docker-compose.yml"),
		PreCreate:      filepath.Join(folders.Root, "PRE_CREATE"),
	}
}

// ServiceFolders is the folders for a service
type ServiceFolders struct {
	// Root is the root folder for the service
	Root string

	// Config is the config folder for the service
	Config string

	// Backup is the folder holding the service's backup credentials
	Backup string

	// BackupEncryption is the folder holding the service's backup encryption settings
	BackupEncryption string

	// Data is the data folder for the service
	Data string

	// Databases holds a file for each database made in the service beside the
	// one named for it, named after the database
	Databases string

	// Auth holds a file for each account made in the service beside its own,
	// named after the account and holding its password
	Auth string

	// HostRoot is the host root folder for the service
	HostRoot string

	// HostConfig is the host config folder for the service
	HostConfig string

	// HostData is the host data folder for the service
	HostData string
}

// Folders returns the folders for a service
func Folders(s *Datastore, serviceName string) ServiceFolders {
	directory := s.Properties().DataDirectory
	serviceRoot := filepath.Join(DokkuLibRoot, "services", directory, serviceName)
	return ServiceFolders{
		Root:             serviceRoot,
		Backup:           filepath.Join(serviceRoot, "backup"),
		BackupEncryption: filepath.Join(serviceRoot, "backup-encryption"),
		Config:           filepath.Join(serviceRoot, "config"),
		Data:             filepath.Join(serviceRoot, "data"),
		Databases:        filepath.Join(serviceRoot, "databases"),
		Auth:             filepath.Join(serviceRoot, "auth"),
		HostRoot:         filepath.Join(DokkuLibHostRoot, "services", directory, serviceName),
		HostConfig:       filepath.Join(DokkuLibHostRoot, "services", directory, serviceName, "config"),
		HostData:         filepath.Join(DokkuLibHostRoot, "services", directory, serviceName, "data"),
	}
}

// InfoInput is the input for the Info function
type InfoInput struct {
	// Datastore is the service to get the information for
	Datastore *Datastore

	// ServiceName is the name of the service to get the information for
	ServiceName string
}

// Info returns the information about a service
func Info(ctx context.Context, input InfoInput) map[string]string {
	serviceFolders := Folders(input.Datastore, input.ServiceName)

	containerID := LiveContainerID(ctx, LiveContainerIDInput{
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
	})
	return map[string]string{
		"config-dir":          serviceFolders.Config,
		"config-options":      ConfigOptions(input.Datastore, input.ServiceName),
		"data-dir":            serviceFolders.Data,
		"dsn":                 input.Datastore.URL(input.ServiceName, ""),
		"exposed-dsn":         input.Datastore.ExposedURL(input.ServiceName),
		"exposed-ports":       ExposedPorts(input.Datastore, input.ServiceName),
		"id":                  containerID,
		"internal-ip":         ContainerIP(ctx, ContainerIPInput{ContainerID: containerID, Datastore: input.Datastore, ServiceName: input.ServiceName}),
		"initial-network":     InitialNetwork(input.Datastore, input.ServiceName),
		"links":               strings.Join(LinkedApps(ctx, LinkedAppsInput{Datastore: input.Datastore, ServiceName: input.ServiceName}), ","),
		"post-create-network": PostCreateNetwork(input.Datastore, input.ServiceName),
		"post-start-network":  PostStartNetwork(input.Datastore, input.ServiceName),
		"service-root":        serviceFolders.Root,
		"status":              Status(ctx, StatusInput{ContainerID: containerID, Datastore: input.Datastore, ServiceName: input.ServiceName}),
		"version":             Version(ctx, VersionInput{ContainerID: containerID, Datastore: input.Datastore, ServiceName: input.ServiceName}),
	}
}

// InitialNetwork gets the initial network for a service
func InitialNetwork(s *Datastore, serviceName string) string {
	return common.PropertyGet(s.Properties().CommandPrefix, serviceName, "initial-network")
}

// LinkedAppsInput is the input for the LinkedApps function
type LinkedAppsInput struct {
	// Datastore is the service to get the linked apps for
	Datastore *Datastore

	// ServiceName is the name of the service to get the linked apps for
	ServiceName string
}

// LinkedApps returns the linked apps for a service
func LinkedApps(ctx context.Context, input LinkedAppsInput) []string {
	linksFile := Files(input.Datastore, input.ServiceName).Links
	if !common.FileExists(linksFile) {
		return []string{}
	}

	lines, err := common.FileToSlice(linksFile)
	if err != nil {
		return []string{}
	}
	if len(lines) == 0 {
		return []string{}
	}
	return lines
}

// AppExists reports whether an app is still on disk.
//
// Deliberately a directory check rather than common.VerifyAppName, which also
// applies the user-auth filtering: an app the current user cannot see is still
// an app, and treating it as gone would let one user destroy a datastore that
// another user's app is using.
func AppExists(appName string) bool {
	return common.DirectoryExists(common.AppRoot(appName))
}

// LiveLinkedApps returns the linked apps that still exist.
//
// An app deleted while this plugin could not see it - because the plugin was
// disabled, or because the app was removed outside dokku - leaves its name in
// the links file. Counting that as a live link makes the service impossible to
// destroy, since unlink refuses to act on an app that is not there and destroy
// refuses while the file names one.
func LiveLinkedApps(ctx context.Context, input LinkedAppsInput) []string {
	linkedApps := LinkedApps(ctx, input)
	live := make([]string, 0, len(linkedApps))
	for _, appName := range linkedApps {
		if AppExists(appName) {
			live = append(live, appName)
		}
	}

	return live
}

// writeLinkedApps writes the links file for a service, deduplicated and sorted,
// matching what the bash datastore plugins produce
func writeLinkedApps(s *Datastore, serviceName string, apps []string) error {
	slices.Sort(apps)
	apps = slices.Compact(apps)

	return common.WriteSliceToFile(common.WriteSliceToFileInput{
		Filename:  Files(s, serviceName).Links,
		GroupName: hostenv.SystemGroup(),
		Lines:     apps,
		Mode:      0644,
		Username:  hostenv.SystemUser(),
	})
}

// AddLinkedApp records an app as linked to a service
func AddLinkedApp(ctx context.Context, input LinkedAppsInput, appName string) error {
	apps := LinkedApps(ctx, input)
	if slices.Contains(apps, appName) {
		return nil
	}

	return writeLinkedApps(input.Datastore, input.ServiceName, append(apps, appName))
}

// RemoveLinkedApp drops an app from the set of apps linked to a service
func RemoveLinkedApp(ctx context.Context, input LinkedAppsInput, appName string) error {
	linksFile := Files(input.Datastore, input.ServiceName).Links
	if !common.FileExists(linksFile) {
		return nil
	}

	apps := LinkedApps(ctx, input)
	remaining := []string{}
	for _, app := range apps {
		if app != appName {
			remaining = append(remaining, app)
		}
	}

	return writeLinkedApps(input.Datastore, input.ServiceName, remaining)
}

// LiveContainerIDInput is the input for the LiveContainerID function
type LiveContainerIDInput struct {
	// Datastore is the service to get the live container ID for
	Datastore *Datastore

	// ServiceName is the name of the service to get the live container ID for
	ServiceName string

	Filter string
}

// LiveContainerID gets the live container ID for a service, regardless of what is set in the ID file
//
// A lookup with no datastore to name a container with finds nothing, which is
// the same answer a stopped service gives. It is reported that way rather than
// crashing, because the callers that reach here without one are asking about a
// service whose container is already gone.
func LiveContainerID(ctx context.Context, input LiveContainerIDInput) string {
	if input.Datastore == nil || input.ServiceName == "" {
		return ""
	}

	return backend.LiveContainerID(ctx, backend.LiveContainerIDInput{
		ContainerName: ContainerName(input.Datastore, input.ServiceName),
		Filter:        input.Filter,
	})
}

// PauseServiceContainerInput is the input for the PauseServiceContainer function
type PauseServiceContainerInput struct {
	// Datastore is the service to pause
	Datastore *Datastore

	// ServiceName is the name of the service to pause
	ServiceName string

	// ContainerID is the ID of the container to pause
	ContainerID string
}

// PauseServiceContainer pauses a service container
func PauseServiceContainer(ctx context.Context, input PauseServiceContainerInput) error {
	return backend.Pause(ctx, backend.PauseInput{
		Names:       containerNames(input.Datastore, input.ServiceName),
		ContainerID: input.ContainerID,
	})
}

// PostCreateNetwork gets the post create network for a service
func PostCreateNetwork(s *Datastore, serviceName string) string {
	return common.PropertyGet(s.Properties().CommandPrefix, serviceName, "post-create-network")
}

// PostStartNetwork gets the post start network for a service
func PostStartNetwork(s *Datastore, serviceName string) string {
	return common.PropertyGet(s.Properties().CommandPrefix, serviceName, "post-start-network")
}

// RemoveContainer removes a container
func RemoveContainer(ctx context.Context, containerID string) error {
	return backend.Remove(ctx, containerID)
}

// RemoveServiceContainerInput is the input for the RemoveServiceContainer function
type RemoveServiceContainerInput struct {
	// Datastore is the service to remove the container for
	Datastore *Datastore

	// ServiceName is the name of the service to remove the container for
	ServiceName string

	// Warnings is where a record that could not be written is reported. Nil
	// means stderr.
	Warnings io.Writer
}

// RemoveServiceContainer removes the service container for a service.
//
// The image the container runs is written down first, if the service had not
// recorded one. This is the last moment it is knowable: once the container is
// gone, the files in the service root are the only record of the version
// anywhere on the host, and a service that reaches a later start without one
// has nothing to be placed by.
//
// A repair that fails is not fatal. Stopping a service has to keep working on a
// host where these files cannot be written, and the caller asked for the
// container to be removed rather than for the record to be fixed.
func RemoveServiceContainer(ctx context.Context, input RemoveServiceContainerInput) error {
	if _, err := RecoverRecordedImage(ctx, RecoverRecordedImageInput{
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
	}); err != nil {
		warn(input.Warnings, fmt.Sprintf("unable to record the image %s runs: %s", input.ServiceName, err))
	}

	return backend.Down(ctx, containerNames(input.Datastore, input.ServiceName))
}

// StatusInput is the input for the Status function
type StatusInput struct {
	// ContainerID is the ID of the container to get the status for
	ContainerID string

	// Datastore is the service to get the status for
	Datastore *Datastore

	// ServiceName is the name of the service to get the status for
	ServiceName string
}

// Status gets the status of a service
func Status(ctx context.Context, input StatusInput) string {
	if input.ContainerID == "" {
		input.ContainerID = LiveContainerID(ctx, LiveContainerIDInput{
			Datastore:   input.Datastore,
			ServiceName: input.ServiceName,
		})
	}

	return backend.Status(ctx, input.ContainerID)
}

// warn reports something a command carried on past. Nil means stderr, which is
// where a command's own logger would have put it: this package cannot reach the
// Ui type, because the package that holds it imports this one.
func warn(to io.Writer, message string) {
	if to == nil {
		to = os.Stderr
	}

	fmt.Fprintf(to, " !     %s\n", message)
}

// StartInput is the input for the Start function
type StartInput struct {
	// Datastore is the service to start
	Datastore *Datastore

	// ServiceName is the name of the service to start
	ServiceName string

	// Warnings is where a record that could not be written is reported. Nil
	// means stderr.
	Warnings io.Writer
}

// containerAction is what Start does with the container a service already has.
type containerAction int

const (
	// buildContainer makes one, because the service has none
	buildContainer containerAction = iota

	// keepContainer leaves a container that is up or on its way up alone
	keepContainer

	// unpauseContainer thaws one that was frozen
	unpauseContainer

	// resumeContainer starts one that is down, or replaces it where the record
	// and the container disagree about the version
	resumeContainer

	// replaceContainer takes away one nothing can be done with, and builds
	// another in its place
	replaceContainer
)

// actionForStatus maps what docker says about a service's container onto what
// Start does with it.
//
// Every state docker has, rather than the two Start used to ask for. A container
// in created, paused, restarting, removing or dead matched neither the running
// filter nor the exited one, so Start went on to build a container while one of
// that name was still there and died on the name conflict - which is how an
// interrupted create left a service that could not be started again. A state
// this does not know is taken away rather than built beside, for the same
// reason: one docker adds in a later release must not reopen that.
func actionForStatus(status string) containerAction {
	switch status {
	case "missing":
		return buildContainer
	case "running", "restarting":
		return keepContainer
	case "paused":
		return unpauseContainer
	case "created", "exited":
		return resumeContainer
	default:
		return replaceContainer
	}
}

// Start starts a service.
//
// A service runs the version it recorded, and only an upgrade changes that. So
// every branch below settles the record first, from the service's own container
// where there is one, and the record is then what the service is placed by -
// never the definition's current default, which a release bumps under services
// that never asked to move.
func Start(ctx context.Context, input StartInput) error {
	containerID := LiveContainerID(ctx, LiveContainerIDInput{
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
	})

	status := "missing"
	if containerID != "" {
		status = backend.Status(ctx, containerID)
	}

	switch actionForStatus(status) {
	case keepContainer:
		// a service that is already up is left alone: rebuilding it onto its
		// record would be a restart nobody asked for
		input.recoverRecord(ctx, containerID)

		if err := input.writeContainerID(containerID); err != nil {
			return err
		}

		// its ambassador is not, since that is not the service: one that went
		// down on its own, or never came back after the daemon restarted, is
		// put back by a start rather than by an unexpose and an expose
		return input.reconcilePorts(ctx)

	case unpauseContainer:
		// docker refuses to start a container it froze, so it is thawed rather
		// than started. Nothing here ever freezes one - this plugin's own pause
		// is a stop - so a container in this state was paused by hand, and
		// thawing it is the only reading of start that does not throw away the
		// container the service already has
		input.recoverRecord(ctx, containerID)

		if err := backend.Unpause(ctx, containerID); err != nil {
			return err
		}

		if err := input.writeContainerID(containerID); err != nil {
			return err
		}

		return input.reconcilePorts(ctx)

	case resumeContainer:
		recorded := input.recoverRecord(ctx, containerID)

		// Version rather than backend.Image: a definition that builds runs a tag
		// dokku made, while the record holds the base it was built from, and
		// only this maps the one back to the other. Comparing the raw container
		// image would call every such service a mismatch.
		running := Version(ctx, VersionInput{
			ContainerID: containerID,
			Datastore:   input.Datastore,
			ServiceName: input.ServiceName,
		})

		// a container publishes what it was made with, so one made before the
		// service was exposed, unexposed or moved between expose modes is only
		// brought in line by making it again. It is down already, so that costs
		// the service nothing a start was not going to
		differs, _ := ExposureDiffers(input.Datastore, input.ServiceName, containerID, ExposedHostPorts(input.Datastore, input.ServiceName))

		if !differs && (!recorded.Complete() || recorded.Tagged() == running) {
			if err := backend.Start(ctx, containerID); err != nil {
				return fmt.Errorf("failed to start container: %w", err)
			}

			return input.reconcilePorts(ctx)
		}

		// the container disagrees with the record, so it is the container that
		// is wrong. The image is fetched before it is taken away, so that a pull
		// which fails leaves the service with the container it already had
		// rather than with none. A record with a half missing is left to be
		// settled below, from what removing the container records.
		if recorded.Complete() {
			if err := EnsureTaggedImage(ctx, EnsureTaggedImageInput{
				Action:      "start",
				Datastore:   input.Datastore,
				ServiceName: input.ServiceName,
				TaggedImage: recorded.Tagged(),
			}); err != nil {
				return err
			}
		}

		if err := RemoveServiceContainer(ctx, RemoveServiceContainerInput{
			Datastore:   input.Datastore,
			ServiceName: input.ServiceName,
			Warnings:    input.Warnings,
		}); err != nil {
			return err
		}

	case replaceContainer:
		// dead, removing, or something docker has not shipped yet. There is
		// nothing to start and nothing worth learning from it beyond the version
		// it ran, which removing it records on the way past
		if err := RemoveServiceContainer(ctx, RemoveServiceContainerInput{
			Datastore:   input.Datastore,
			ServiceName: input.ServiceName,
			Warnings:    input.Warnings,
		}); err != nil {
			return err
		}
	}

	recorded, err := RecoverRecordedImage(ctx, RecoverRecordedImageInput{
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
	})
	if err != nil {
		return err
	}

	// both halves, because half a record places a container as surely as none of
	// it does: the missing half would come from the definition, which is the
	// drift this is here to stop
	if !recorded.Complete() {
		return fmt.Errorf("service %s has no recorded image version and no container to recover one from; run `%s` to choose the version it runs",
			input.ServiceName, hostenv.DokkuCommand(input.Datastore.Properties().CommandPrefix, "upgrade", input.ServiceName, "--image-version", "<version>"))
	}

	taggedImage := recorded.Tagged()
	if err := EnsureTaggedImage(ctx, EnsureTaggedImageInput{
		Action:      "start",
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
		TaggedImage: taggedImage,
	}); err != nil {
		return err
	}

	return input.Datastore.CreateServiceContainer(ctx, CreateServiceContainerInput{
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
		TaggedImage: taggedImage,
	})
}

// writeContainerID notes which container the service is answering on, which is
// what everything that addresses it by id reads. The file is replaced, not
// rewritten, because a docker run under sudo leaves its cidfile owned by root.
func (input StartInput) writeContainerID(containerID string) error {
	return ReplaceFileAtomically(Files(input.Datastore, input.ServiceName).ID, containerID, 0644)
}

// reconcilePorts brings the service's ambassador in line with the container
// the service is now running on.
func (input StartInput) reconcilePorts(ctx context.Context) error {
	if err := ServicePortReconcileStatus(ctx, ServicePortReconcileStatusInput{
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
	}); err != nil {
		return fmt.Errorf("failed to reconcile port status: %w", err)
	}

	return nil
}

// recoverRecord settles the service's record from a container it already has.
//
// Best effort on purpose. Every branch that calls it goes on to start a container
// that exists, which they could do before this file was ever written, and a host
// where the service root cannot be written is not a reason to refuse.
func (input StartInput) recoverRecord(ctx context.Context, containerID string) RecordedImage {
	recorded, err := RecoverRecordedImage(ctx, RecoverRecordedImageInput{
		ContainerID: containerID,
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
	})
	if err != nil {
		warn(input.Warnings, fmt.Sprintf("unable to record the image %s runs: %s", input.ServiceName, err))
	}

	return recorded
}

// VersionInput is the input for the Version function
type VersionInput struct {
	// ContainerID is the ID of the container to get the version for
	ContainerID string

	// Datastore is the service to get the version for
	Datastore *Datastore

	// ServiceName is the name of the service to get the version for
	ServiceName string
}

// Version gets the version of a service
func Version(ctx context.Context, input VersionInput) string {
	if input.ContainerID == "" {
		input.ContainerID = LiveContainerID(ctx, LiveContainerIDInput{
			Datastore:   input.Datastore,
			ServiceName: input.ServiceName,
		})
	}

	running := backend.Image(ctx, input.ContainerID)

	// a definition that bakes tooling into the image runs a tag dokku built,
	// which is an implementation detail: asked for a version, an operator wants
	// to know which redis is running, not which wrapper was built around it
	return input.Datastore.PinnedImage(input.ServiceName, running)
}
