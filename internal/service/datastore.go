package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/dokku/dokku-datastore/internal/execx"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/dokku/dokku-datastore/internal/backend"
	"github.com/dokku/dokku-datastore/internal/definition"
	"github.com/dokku/dokku-datastore/internal/hostenv"
	"github.com/dokku/dokku-datastore/internal/image"
	"github.com/dokku/dokku-datastore/internal/registry"
	"github.com/dokku/dokku-datastore/internal/render"
	"github.com/dokku/dokku-datastore/internal/seed"
	"github.com/dokku/dokku-datastore/internal/verb"

	"github.com/dokku/dokku/plugins/common"
	"gopkg.in/yaml.v3"
	"mvdan.cc/sh/v3/shell"
)

// Datastore is a datastore described by a docker-compose.yml rather than
// by Go code. It satisfies the same interface the hand written services did, so
// the forty command files that look a datastore up in the map need no change: a
// datastore becomes data, and this is the only thing that has to know that.
type Datastore struct {
	// Definition is the parsed definition backing this datastore. Where a
	// datastore is split by major version this is the newest of them, and a
	// service that runs an older one is addressed through ForService.
	Definition definition.Definition

	// registry is every definition the binary loaded, kept so that a datastore
	// split by major version can still reach the one a given service runs. A
	// datastore assembled without one resolves to its Definition and nothing
	// else, which is what a single definition datastore does anyway.
	registry *registry.Registry
}

// PasswordEnv and RootPasswordEnv are the environment variables a definition's
// secrets name to be overridden by --password and --root-password. The flags
// are handed down under these names rather than set in the environment, so a
// value given to one create never leaks into anything else the process runs.
const (
	PasswordEnv     = "SERVICE_PASSWORD"
	RootPasswordEnv = "SERVICE_ROOT_PASSWORD"
)

// secretFlags are the flags that set each overridable secret, for the message
// that refuses one a definition has no secret for.
var secretFlags = map[string]string{
	PasswordEnv:     "--password",
	RootPasswordEnv: "--root-password",
}

// CheckSecretOverrides reports whether every override names a secret the
// definition declares. A value with nowhere to go would otherwise be dropped,
// and the service would start on a generated password its operator never saw.
func CheckSecretOverrides(d definition.Definition, overrides map[string]string) error {
	declared := map[string]bool{}
	for _, secret := range d.Dokku.Secrets {
		if secret.Env != "" {
			declared[secret.Env] = true
		}
	}

	envs := make([]string, 0, len(overrides))
	for env := range overrides {
		envs = append(envs, env)
	}
	sort.Strings(envs)

	for _, env := range envs {
		if overrides[env] == "" || declared[env] {
			continue
		}

		flag, ok := secretFlags[env]
		if !ok {
			flag = env
		}

		return fmt.Errorf("the %s datastore has no secret for %s to set", d.Dokku.Plugin, flag)
	}

	return nil
}

// CreateService writes the credentials and config files a service needs before
// its container exists. Overrides are secret values keyed by the environment
// variable a definition's secret names, and are used in place of generating one.
func (s *Datastore) CreateService(ctx context.Context, serviceName string, overrides map[string]string) error {
	if err := s.writeSecrets(serviceName, overrides); err != nil {
		return err
	}

	return s.seedConfigs(serviceName)
}

// seedConfigs writes the config files the definition seeds that are not there
// yet, leaving any that are alone, so it can be run again without undoing an
// operator's edits.
func (s *Datastore) seedConfigs(serviceName string) error {
	configs, err := render.Configs(render.Input{
		Definition: s.Definition,
		Scope:      s.scope(serviceName),
	})
	if err != nil {
		return fmt.Errorf("unable to resolve the config files: %w", err)
	}

	return seed.Configs(seed.Input{
		Configs:   configs,
		Username:  hostenv.SystemUser(),
		GroupName: hostenv.SystemGroup(),
	})
}

// rewriteConfigs writes the config files the definition has written each time
// the container is made, and only those: every other config is seeded once,
// when the service is created, so that an operator's edits survive.
func (s *Datastore) rewriteConfigs(serviceName string) error {
	configs, err := render.Configs(render.Input{
		Definition: s.Definition,
		Scope:      s.scope(serviceName),
	})
	if err != nil {
		return fmt.Errorf("unable to resolve the config files: %w", err)
	}

	rewritten := []render.Config{}
	for _, config := range configs {
		if config.Rewrite {
			rewritten = append(rewritten, config)
		}
	}

	return seed.Configs(seed.Input{
		Configs:   rewritten,
		Username:  hostenv.SystemUser(),
		GroupName: hostenv.SystemGroup(),
	})
}

// ChangeSecret has the datastore take a new value for one of its secrets and
// then writes it to the secret's file, so that nothing reading the file is
// handed a value the datastore does not yet accept. A secret the datastore
// reads when its container is made has nothing to tell, and only its file is
// written: making the container again is left to the caller, which knows
// whether it was allowed to.
func (s *Datastore) ChangeSecret(ctx context.Context, serviceName string, name string, value string) error {
	secret, ok := s.Definition.Dokku.Secrets[name]
	if !ok {
		return fmt.Errorf("the %s datastore has no %s secret", s.Definition.Dokku.Plugin, name)
	}

	if !secret.Changeable() {
		return fmt.Errorf("the %s datastore cannot change the %s secret of a service that exists", s.Definition.Dokku.Plugin, name)
	}

	if secret.Change != nil {
		if err := s.run(ctx, serviceName, definition.SecretChangeName(name), runOptions{
			Command:   secret.Change,
			NewSecret: value,
			Stdout:    os.Stderr,
			Stderr:    os.Stderr,
		}); err != nil {
			return fmt.Errorf("unable to change the %s secret: %w", name, err)
		}
	}

	// renamed over the old file rather than written into it, so that nothing
	// reading the secret is ever handed half of one
	filename := s.SecretFile(serviceName, secret)
	if err := ReplaceFileAtomically(filename, value, PrivateFileMode); err != nil {
		if secret.Change != nil {
			return fmt.Errorf("the datastore now takes the new %s, but it could not be written to %s: %w", name, filename, err)
		}

		return fmt.Errorf("unable to write the %s secret to %s: %w", name, filename, err)
	}

	return nil
}

// ApplyServiceMemory has a running service take the service memory its file now
// holds, for a datastore that can be told it while it runs. One that cannot, or
// a service that is not running, reads the file when its container is next made
// or started, so there is nothing to tell.
func (s *Datastore) ApplyServiceMemory(ctx context.Context, serviceName string) error {
	memory := s.Definition.Dokku.ServiceMemory
	if memory == nil || memory.Change == nil {
		return nil
	}

	if Status(ctx, StatusInput{Datastore: s, ServiceName: serviceName}) != "running" {
		return nil
	}

	if err := s.run(ctx, serviceName, definition.ServiceMemoryChangeName, runOptions{
		Command: memory.Change,
		Stdout:  os.Stderr,
		Stderr:  os.Stderr,
	}); err != nil {
		return fmt.Errorf("%s was set, but the running service could not take it: %w; it takes effect the next time the container is built", ServiceMemoryProperty, err)
	}

	return nil
}

// SecretValue is the value a service's secret holds, as the templates read it,
// and empty for a secret the definition does not declare.
func (s *Datastore) SecretValue(serviceName string, name string) string {
	secret, ok := s.Definition.Dokku.Secrets[name]
	if !ok {
		return ""
	}

	return common.ReadFirstLine(s.SecretFile(serviceName, secret))
}

// SecretFile is the file a service keeps a secret in.
func (s *Datastore) SecretFile(serviceName string, secret definition.Secret) string {
	return fmt.Sprintf("%s/%s", Folders(s, serviceName).Root, secret.File)
}

// writeSecrets generates and persists the credentials the definition declares.
// They are generated once, in Go, and read off disk everywhere else: a value
// four things read must not be produced by a template that runs again each time.
// A value is taken from the overrides first, then from the environment, and is
// only generated when neither has one.
func (s *Datastore) writeSecrets(serviceName string, overrides map[string]string) error {
	for name, secret := range s.Definition.Dokku.Secrets {
		filename := s.SecretFile(serviceName, secret)
		if common.FileExists(filename) {
			continue
		}

		value := ""
		if secret.Env != "" {
			value = overrides[secret.Env]
			if value == "" {
				value = os.Getenv(secret.Env)
			}
		}

		if value == "" {
			generated, err := GenerateRandomHexString(secret.Length)
			if err != nil {
				return fmt.Errorf("unable to generate the %s secret: %w", name, err)
			}

			value = generated
		}

		err := common.WriteStringToFile(common.WriteStringToFileInput{
			Content:   value,
			Filename:  filename,
			GroupName: hostenv.SystemGroup(),
			Mode:      PrivateFileMode,
			Username:  hostenv.SystemUser(),
		})
		if err != nil {
			return fmt.Errorf("unable to write the %s secret to %s: %w", name, filename, err)
		}
	}

	return nil
}

// CreateServiceContainer creates and starts the service container.
func (s *Datastore) CreateServiceContainer(ctx context.Context, input CreateServiceContainerInput) error {
	serviceFiles := Files(input.Datastore, input.ServiceName)
	cidFilename := serviceFiles.ID

	lines, err := common.FileToSlice(serviceFiles.ConfigOptions)
	if err != nil {
		return fmt.Errorf("unable to read config options from %s: %w", serviceFiles.ConfigOptions, err)
	}

	configOptions, err := shell.Fields(strings.Join(lines, "\n"), func(name string) string {
		return ""
	})
	if err != nil {
		return fmt.Errorf("unable to parse config options: %w", err)
	}

	// remove the ID file if it exists
	if err := os.RemoveAll(cidFilename); err != nil {
		return fmt.Errorf("unable to remove ID file from %s: %w", cidFilename, err)
	}

	if err := s.writePayload(input.ServiceName); err != nil {
		return err
	}

	if err := s.writeScripts(input.ServiceName); err != nil {
		return err
	}

	if err := s.ensureBindSources(ctx, input.ServiceName); err != nil {
		return err
	}

	if err := s.rewriteConfigs(input.ServiceName); err != nil {
		return err
	}

	scope := s.scope(input.ServiceName)
	scope.InitialNetwork = InitialNetwork(input.Datastore, input.ServiceName)

	// read here rather than in scope() for the same reason the initial network
	// is: settling it needs a configured dokku and a daemon to ask, and
	// rendering a connection string must need neither
	logConfig, err := ServiceLogConfig(ctx, input.Datastore, input.ServiceName)
	if err != nil {
		return err
	}
	scope.LogDriver = logConfig.Driver
	scope.LogOptions = logConfig.Options
	scope.RestartPolicy = ServiceRestartPolicy(input.Datastore, input.ServiceName)
	hostPorts := ExposedHostPorts(input.Datastore, input.ServiceName)
	scope.Publish = DirectPublishSpecs(input.Datastore, input.ServiceName, hostPorts)
	scope.ExposedAddress = ExposedAddress(input.Datastore, input.ServiceName, hostPorts)

	// read strictly, like the mounts, and checked again rather than trusted
	// from when they were given: a property edited by hand into one naming a
	// key the plugin keeps would otherwise reach the container
	labels, err := ServiceLabels(input.Datastore, input.ServiceName)
	if err != nil {
		return err
	}
	if err := ValidateLabels(labels); err != nil {
		return fmt.Errorf("unable to label %s: %w", input.ServiceName, err)
	}
	scope.Labels = labels

	// checked again rather than trusted from when it was given: a host path
	// removed since would otherwise be recreated by docker, empty and owned by
	// root, and the service would start on that
	//
	// the volume targets too, and strictly, since the scope falls back to the
	// definition's own when the property cannot be read: a container made on
	// that fallback would put the data somewhere the operator did not ask for
	volumeTargets, err := ServiceVolumeTargets(input.Datastore, input.ServiceName)
	if err != nil {
		return err
	}
	if err := CheckVolumeTargets(s.Definition, volumeTargets); err != nil {
		return fmt.Errorf("unable to mount into %s: %w", input.ServiceName, err)
	}
	scope.Target = s.Definition.VolumeTargets(volumeTargets)

	mounts, err := ServiceMounts(input.Datastore, input.ServiceName)
	if err != nil {
		return err
	}
	if err := CheckMounts(s.Definition, volumeTargets, mounts); err != nil {
		return fmt.Errorf("unable to mount into %s: %w", input.ServiceName, err)
	}
	if err := CheckMountsOnHost(ctx, Folders(s, input.ServiceName).HostRoot, mounts); err != nil {
		return fmt.Errorf("unable to mount into %s: %w", input.ServiceName, err)
	}
	scope.Mounts = MountVolumes(mounts)
	scope.VolumeMounts = VolumeMounts(mounts)

	if input.TaggedImage != "" {
		scope.TaggedImage = input.TaggedImage
		scope.Image, scope.ImageVersion = cutTaggedImage(input.TaggedImage)
	}

	// a definition that bakes tooling into the image runs the built one, since
	// that is where its verbs live. The base is still what the service pinned
	// and what its IMAGE and IMAGE_VERSION files record.
	runImage, err := s.buildImage(ctx, scope.TaggedImage)
	if err != nil {
		return err
	}

	scope.TaggedImage = runImage
	scope.Image, scope.ImageVersion = cutTaggedImage(runImage)

	arguments, err := render.ContainerArgs(render.Input{
		Definition:    s.Definition,
		Scope:         scope,
		ConfigOptions: configOptions,
		EnvFile:       serviceFiles.Env,
		IDFile:        cidFilename,
	})
	if err != nil {
		return err
	}

	if err := s.writeCompose(input.ServiceName, scope, configOptions, serviceFiles.Env, cidFilename); err != nil {
		return err
	}

	// the mounted directories are handed over before the container that uses
	// them exists, so the datastore never starts on one it cannot write
	if err := ChownMounts(ctx, s, input.ServiceName, mounts); err != nil {
		return err
	}

	if err := s.createContainer(ctx, input.ServiceName, arguments, cidFilename); err != nil {
		return err
	}

	networkAlias := DNSHostname(input.Datastore, input.ServiceName)
	postCreateNetworks := common.PropertyGet(s.Definition.Dokku.Plugin, input.ServiceName, "post-create-network")
	if postCreateNetworks != "" {
		err := AttachNetworksToContainer(ctx, AttachNetworksToContainerInput{
			ContainerID:  common.ReadFirstLine(cidFilename),
			Networks:     strings.Split(postCreateNetworks, ","),
			NetworkAlias: networkAlias,
		})
		if err != nil {
			return err
		}
	}

	containerID := common.ReadFirstLine(cidFilename)
	if containerID == "" {
		return fmt.Errorf("failed to read container ID from %s", cidFilename)
	}

	// a new container is on none of the networks its links run over, so every
	// app linked to the service would lose it. A network that went missing is
	// made again here too. An app still on the container link an earlier
	// version gave it has no network to join.
	for _, appName := range LinkedApps(ctx, LinkedAppsInput{Datastore: input.Datastore, ServiceName: input.ServiceName}) {
		if HasLegacyLink(input.Datastore, input.ServiceName, appName) {
			continue
		}

		if _, err := EnsureLinkNetwork(ctx, EnsureLinkNetworkInput{
			AppName:     appName,
			ContainerID: containerID,
			Datastore:   input.Datastore,
			Recreate:    true,
			ServiceName: input.ServiceName,
		}); err != nil {
			return err
		}
	}

	if err := s.startContainer(ctx, input.ServiceName, containerID); err != nil {
		return err
	}

	err = ServicePortReconcileStatus(ctx, ServicePortReconcileStatusInput{
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
	})
	if err != nil {
		return fmt.Errorf("failed to reconcile port status: %w", err)
	}

	postStartNetworks := common.PropertyGet(s.Definition.Dokku.Plugin, input.ServiceName, "post-start-network")
	if postStartNetworks != "" {
		err := AttachNetworksToContainer(ctx, AttachNetworksToContainerInput{
			ContainerID:  common.ReadFirstLine(cidFilename),
			Networks:     strings.Split(postStartNetworks, ","),
			NetworkAlias: networkAlias,
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// writePayload writes the scripts the definition mounts into the container.
//
// Unlike a config, these are always overwritten: a config is the operator's file
// and seeding it twice would discard their edits, while a script ships with the
// binary and a stale one left after an upgrade would be a verb running last
// release's code.
func (s *Datastore) writePayload(serviceName string) error {
	files := render.RootfsFiles(render.Input{
		Definition: s.Definition,
		Scope:      s.scope(serviceName),
	})

	for _, file := range files {
		if err := os.MkdirAll(filepath.Dir(file.Path), 0755); err != nil {
			return fmt.Errorf("unable to create %s: %w", filepath.Dir(file.Path), err)
		}

		if err := os.WriteFile(file.Path, file.Contents, file.Mode); err != nil {
			return fmt.Errorf("unable to write %s: %w", file.Path, err)
		}

		// applied explicitly because WriteFile does not change the mode of a
		// file that already exists, and the mount carries it into the container
		if err := os.Chmod(file.Path, file.Mode); err != nil {
			return fmt.Errorf("unable to set the mode on %s: %w", file.Path, err)
		}
	}

	return nil
}

// backend reports which execution backend a service is driven with.
func (s *Datastore) backend(serviceName string) string {
	return backend.Select(backend.SelectInput{
		Recorded: common.ReadFirstLine(Files(s, serviceName).Backend),
	})
}

// RecordedBackend is the backend a service was made with, empty for one made
// before the backend was recorded
func (s *Datastore) RecordedBackend(serviceName string) string {
	return common.ReadFirstLine(Files(s, serviceName).Backend)
}

// RecordBackend has a service that is about to be made use a backend, which
// createContainer then reads back rather than choosing one itself. Empty leaves
// the choice to it.
func (s *Datastore) RecordBackend(serviceName string, selected string) error {
	if selected == "" {
		return nil
	}

	if err := backend.Validate(selected); err != nil {
		return err
	}

	return s.recordBackend(serviceName, selected)
}

// composeInput addresses a service's rendered compose file.
func (s *Datastore) composeInput(serviceName string) backend.ComposeInput {
	return backend.ComposeInput{
		File:    Files(s, serviceName).Compose,
		Project: fmt.Sprintf("dokku-%s-%s", s.Definition.Dokku.Plugin, serviceName),
	}
}

// createContainer makes the service container with whichever backend the
// service is driven by, and records which one that was.
//
// The two backends are handed the same resolved values: the argv and the
// compose file are rendered together, so what they produce is the same
// container addressed by the same name.
func (s *Datastore) createContainer(ctx context.Context, serviceName string, arguments render.ContainerArgsInput, idFile string) error {
	selected := s.backend(serviceName)

	if err := s.recordBackend(serviceName, selected); err != nil {
		return err
	}

	if selected != backend.Compose {
		_, err := execx.Run(ctx, common.ExecCommandInput{
			Command: common.DockerBin(),
			Args:    render.DockerCreateArgs(arguments),
			Env:     arguments.Env,
		})

		return err
	}

	if err := backend.EnsureVolumes(ctx, render.NamedVolumes(arguments)); err != nil {
		return err
	}

	if err := backend.ComposeCreate(ctx, s.composeInput(serviceName)); err != nil {
		return err
	}

	// compose writes no cidfile, so the id every read path reads is taken from
	// the container it just made
	containerID := backend.LiveContainerID(ctx, backend.LiveContainerIDInput{
		ContainerName: arguments.ContainerName,
	})
	if containerID == "" {
		return fmt.Errorf("failed to find the container compose created for %s", serviceName)
	}

	return common.WriteStringToFile(common.WriteStringToFileInput{
		Content:   containerID,
		Filename:  idFile,
		GroupName: hostenv.SystemGroup(),
		Mode:      0644,
		Username:  hostenv.SystemUser(),
	})
}

// startContainer starts the service container with the service's backend.
func (s *Datastore) startContainer(ctx context.Context, serviceName string, containerID string) error {
	if s.backend(serviceName) != backend.Compose {
		return backend.Start(ctx, containerID)
	}

	return backend.ComposeStart(ctx, s.composeInput(serviceName))
}

// recordBackend writes which backend made a service, so that it is addressed
// the same way for as long as it exists.
func (s *Datastore) recordBackend(serviceName string, selected string) error {
	filename := Files(s, serviceName).Backend
	err := common.WriteStringToFile(common.WriteStringToFileInput{
		Content:   selected,
		Filename:  filename,
		GroupName: hostenv.SystemGroup(),
		Mode:      0644,
		Username:  hostenv.SystemUser(),
	})
	if err != nil {
		return fmt.Errorf("unable to write %s: %w", filename, err)
	}

	return nil
}

// writeScripts writes the definition's hook scripts into the service directory.
// They run on the host rather than in the container, which is why they are kept
// apart from the payload and are not mounted anywhere.
func (s *Datastore) writeScripts(serviceName string) error {
	if len(s.Definition.Scripts) == 0 {
		return nil
	}

	root := filepath.Join(Folders(s, serviceName).Root, "bin")
	if err := os.MkdirAll(root, 0755); err != nil {
		return fmt.Errorf("unable to create %s: %w", root, err)
	}

	for name, contents := range s.Definition.Scripts {
		target := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return fmt.Errorf("unable to create %s: %w", filepath.Dir(target), err)
		}

		if err := os.WriteFile(target, contents, 0755); err != nil {
			return fmt.Errorf("unable to write %s: %w", target, err)
		}

		// applied explicitly, because WriteFile leaves the mode of a file that
		// already exists alone and a hook that cannot run is a create that fails
		if err := os.Chmod(target, 0755); err != nil {
			return fmt.Errorf("unable to set the mode on %s: %w", target, err)
		}
	}

	return nil
}

// writeCompose writes the compose file describing the container about to be
// created.
//
// Nothing reads it yet. It is written here rather than whenever a property
// changes so that it describes the container that exists rather than the one a
// later create would make, and it is rendered from the same resolved values as
// the argv beside it, which is what keeps the two from drifting.
func (s *Datastore) writeCompose(serviceName string, scope definition.Scope, configOptions []string, envFile string, idFile string) error {
	environment, err := common.FileToSlice(envFile)
	if err != nil {
		return fmt.Errorf("unable to read the custom environment from %s: %w", envFile, err)
	}

	rendered, err := render.Compose(render.Input{
		Definition:    s.Definition,
		Scope:         scope,
		ConfigOptions: configOptions,
		EnvFile:       envFile,
		IDFile:        idFile,
		Environment:   environment,
	})
	if err != nil {
		return err
	}

	// private, because it carries the service's secrets and its custom
	// environment in the clear
	filename := Files(s, serviceName).Compose
	if err := ReplaceFileAtomically(filename, string(rendered), PrivateFileMode); err != nil {
		return fmt.Errorf("unable to write %s: %w", filename, err)
	}

	return nil
}

// buildImage builds the definition's image when it has one to build, and reports
// the tag the container should run. A definition that only declares its base is
// left on the pulled image, exactly as every datastore is today.
func (s *Datastore) buildImage(ctx context.Context, taggedImage string) (string, error) {
	if !s.Definition.Builds {
		return taggedImage, nil
	}

	base, version := cutTaggedImage(taggedImage)
	input := image.BuildInput{
		Definition:   s.Definition,
		Image:        base,
		ImageVersion: version,
	}

	// rebuilding an image that is already there would put a build in the way of
	// every create, which is the cost the trivial Dockerfile fast path exists
	// to avoid
	if image.Exists(ctx, input.Tag()) {
		return input.Tag(), nil
	}

	return image.Build(ctx, input)
}

// runTaggedImage is the image a service's container runs, which is the built one
// for a definition that builds. It does not build: the create path does that,
// and a verb running against a service that exists has one already.
func (s *Datastore) runTaggedImage(serviceName string) string {
	taggedImage := s.taggedImage(serviceName)
	if !s.Definition.Builds {
		return taggedImage
	}

	_, version := cutTaggedImage(taggedImage)
	return image.Tag(s.Definition.Name, version)
}

// PinnedImage reports the image a service pinned rather than the one its
// container runs. The two differ only for a definition that builds, and only
// the exact built tag is unmapped: a container running anything else is
// reported verbatim, so this never hides what is actually there.
func (s *Datastore) PinnedImage(serviceName string, running string) string {
	// reporting the image unmapped is a worse answer than the right one, but it
	// is a far better outcome than a read path that cannot answer at all
	if s == nil {
		return running
	}

	if !s.Definition.Builds || running != s.runTaggedImage(serviceName) {
		return running
	}

	return s.taggedImage(serviceName)
}

// ConnectToService opens an interactive session against a service.
func (s *Datastore) ConnectToService(ctx context.Context, input ConnectToServiceInput) error {
	if err := s.checkAccount(input.ServiceName, "connect", nil, input.Account); err != nil {
		return err
	}

	return s.run(ctx, input.ServiceName, "connect", runOptions{
		Account: input.Account,
		TTY:     backend.HasTerminal(os.Stdin),
		Stdin:   os.Stdin,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
	})
}

// checkAccount refuses a database or user a command cannot address: one the
// service does not hold, or one the command would never be told about because
// none of its templates names it. Redis dumps every database it holds at once,
// so an export of one of them would hand back all of them without a word.
func (s *Datastore) checkAccount(serviceName string, name string, command *definition.Command, account Account) error {
	if account.IsDefault() {
		return nil
	}

	if err := ValidateAccount(s, serviceName, account); err != nil {
		return err
	}

	if command == nil {
		declared, ok := s.Definition.CommandFor(name)
		if !ok {
			return verb.ErrNotImplemented{Plugin: s.Definition.Dokku.Plugin, Name: name}
		}
		command = &declared
	}

	if account.Database != "" && !CommandNames(*command, ".Database") {
		return fmt.Errorf("%s %s acts on the whole service rather than one database, so it cannot be given --database", s.Definition.Dokku.Plugin, name)
	}

	if account.User != "" && !CommandNames(*command, ".Username") {
		return fmt.Errorf("%s %s always runs as the same account, so it cannot be given --user", s.Definition.Dokku.Plugin, name)
	}

	return nil
}

// CommandNames reports whether any of a command's templates names a scope
// field, such as .Database, as a field of its own rather than the tail of a
// longer one such as .DefaultDatabase
func CommandNames(command definition.Command, field string) bool {
	bodies := append([]string{command.Image}, command.Exec...)
	for _, value := range command.Env {
		bodies = append(bodies, value)
	}

	for _, body := range bodies {
		for rest := body; ; {
			index := strings.Index(rest, field)
			if index < 0 {
				break
			}

			end := index + len(field)
			if end == len(rest) || !isFieldCharacter(rest[end]) {
				return true
			}
			rest = rest[end:]
		}
	}

	return false
}

// isFieldCharacter reports whether a byte continues a template field name
func isFieldCharacter(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// ExportService writes a dump of the service's data to a writer.
func (s *Datastore) ExportService(ctx context.Context, input ExportServiceInput) error {
	command, err := s.dumpCommand("export", input.AllDatabases)
	if err != nil {
		return err
	}

	account, err := s.dumpAccount(input.ServiceName, "export", command, input.AllDatabases, input.Database)
	if err != nil {
		return err
	}

	// the dump is streamed to the writer rather than buffered into a string,
	// which is what makes it safe for binary data of any size. Nothing keeps a
	// copy of it on the way, or a dump would be held in memory in full
	return s.run(ctx, input.ServiceName, "export", runOptions{
		Account:            account,
		Command:            command,
		ExtraArgs:          input.ExtraArgs,
		Stdout:             input.Writer,
		Stderr:             os.Stderr,
		DisableStdioBuffer: true,
	})
}

// ImportService replaces the service's data with what is read from a reader.
func (s *Datastore) ImportService(ctx context.Context, input ImportServiceInput) error {
	command, err := s.dumpCommand("import", input.AllDatabases)
	if err != nil {
		return err
	}

	account, err := s.dumpAccount(input.ServiceName, "import", command, input.AllDatabases, input.Database)
	if err != nil {
		return err
	}

	return s.run(ctx, input.ServiceName, "import", runOptions{
		Account:   account,
		Command:   command,
		ExtraArgs: input.ExtraArgs,
		Stdin:     input.Reader,
		Stderr:    os.Stderr,
	})
}

// dumpAccount is the account an export or import of one database addresses,
// which a dump of every database has no use for
func (s *Datastore) dumpAccount(serviceName string, name string, command *definition.Command, allDatabases bool, database string) (Account, error) {
	if database == "" {
		return Account{}, nil
	}

	if allDatabases {
		return Account{}, fmt.Errorf("%s --database names one database, so it cannot be used with --all-databases", name)
	}

	account := Account{Database: database}
	return account, s.checkAccount(serviceName, name, command, account)
}

// CarriesDataTo reports whether a migration from this definition onto another
// uses the export and import the two declare for a migration, rather than the
// export and import subcommands. Both have to: what one writes is only known to
// be what the other reads when both are declared for the purpose.
func (s *Datastore) CarriesDataTo(target *Datastore) bool {
	return s.Definition.Dokku.Upgrade.Export != nil && target.Definition.Dokku.Upgrade.Import != nil
}

// ExportForUpgrade writes everything a service holds to a writer, the way the
// definition declares for carrying it onto another, falling back to the export
// subcommand when the definition the service is moved onto declares no import
// of its own.
//
// The service's export-args are not applied in either case: they shape a dump
// an operator asked for, and a migration that carried only part of the data
// would lose the rest when the old data is removed.
func (s *Datastore) ExportForUpgrade(ctx context.Context, target *Datastore, serviceName string, writer io.Writer) error {
	command, ok := s.Definition.CommandFor("export")
	if s.CarriesDataTo(target) {
		command, ok = *s.Definition.Dokku.Upgrade.Export, true
	}
	if !ok {
		return verb.ErrNotImplemented{Plugin: s.Definition.Dokku.Plugin, Name: "export"}
	}

	// run under a name of its own, which no export-args are kept for
	return s.run(ctx, serviceName, "upgrade.export", runOptions{
		Command:            &command,
		Stdout:             writer,
		Stderr:             os.Stderr,
		DisableStdioBuffer: true,
	})
}

// ImportForUpgrade reads what ExportForUpgrade wrote into a service moved onto
// this definition from another, without the service's import-args for the same
// reason the export goes without its export-args.
func (s *Datastore) ImportForUpgrade(ctx context.Context, previous *Datastore, serviceName string, reader io.Reader) error {
	command, ok := s.Definition.CommandFor("import")
	if previous.CarriesDataTo(s) {
		command, ok = *s.Definition.Dokku.Upgrade.Import, true
	}
	if !ok {
		return verb.ErrNotImplemented{Plugin: s.Definition.Dokku.Plugin, Name: "import"}
	}

	// run under a name of its own, which no import-args are kept for
	return s.run(ctx, serviceName, "upgrade.import", runOptions{
		Command: &command,
		Stdin:   reader,
		Stderr:  os.Stderr,
	})
}

// ChecksUpgradeTo reports whether a migration from this definition onto
// another is checked before anything of the service is touched. Both have to
// declare their half: what one prints is only known to be what the other reads
// when both are declared for the purpose.
func (s *Datastore) ChecksUpgradeTo(target *Datastore) bool {
	return s.Definition.Dokku.Upgrade.Requires != nil && target.Definition.Dokku.Upgrade.Check != nil
}

// RequiresForUpgrade writes what the data of a service needs from the
// definition it is moved onto, read from the running service.
func (s *Datastore) RequiresForUpgrade(ctx context.Context, serviceName string, writer io.Writer) error {
	command := s.Definition.Dokku.Upgrade.Requires
	if command == nil {
		return fmt.Errorf("%s declares nothing a migration requires", s.DefinitionName())
	}

	return s.run(ctx, serviceName, "upgrade.requires", runOptions{
		Command: command,
		Stdout:  writer,
		Stderr:  os.Stderr,
	})
}

// CheckForUpgrade reads what RequiresForUpgrade wrote and fails when the image
// a service is moved onto cannot hold the data.
//
// It is a container of its own, from the image the service is moved onto, for
// the reason a step is: nothing of the service runs that image yet, and the
// service's record still names the image it is moved off.
func (s *Datastore) CheckForUpgrade(ctx context.Context, serviceName string, image string, reader io.Reader) error {
	command := s.Definition.Dokku.Upgrade.Check
	if command == nil {
		return fmt.Errorf("%s declares no check for a migration", s.DefinitionName())
	}

	return s.runOneOff(ctx, serviceName, "upgrade.check", "upgrade", command, s.scope(serviceName), oneOffOptions{
		Image: image,
		Stdin: reader,
	})
}

// ExportsAllDatabases reports whether the definition a service runs can export
// and import every database in it rather than only the one named for it.
func (s *Datastore) ExportsAllDatabases() bool {
	return s.Definition.ExportsAllDatabases()
}

// dumpCommand is the command export or import runs in place of the one its name
// resolves to. A dump of the service's own database leaves it to the name; one
// of every database is a command of its own, which a definition that declares
// none cannot run.
func (s *Datastore) dumpCommand(name string, allDatabases bool) (*definition.Command, error) {
	if !allDatabases {
		return nil, nil
	}

	command, ok := s.Definition.CommandFor(name)
	if !ok || command.AllDatabases == nil {
		return nil, ErrAllDatabasesUnsupported{
			Plugin: s.Definition.Dokku.Plugin,
			Name:   name,
		}
	}

	return command.AllDatabases, nil
}

// ErrAllDatabasesUnsupported is returned for an export or import of every
// database in a service whose datastore declares no way to make one.
type ErrAllDatabasesUnsupported struct {
	// Plugin is the datastore type
	Plugin string

	// Name is the verb that was asked for every database
	Name string
}

func (e ErrAllDatabasesUnsupported) Error() string {
	return fmt.Sprintf("%s %s does not support --all-databases", e.Plugin, e.Name)
}

// ResetService deletes all of the service's data, leaving the service, its
// credentials and its links as they were.
func (s *Datastore) ResetService(ctx context.Context, input ResetServiceInput) error {
	account := Account{Database: input.Database}
	if err := s.checkAccount(input.ServiceName, "reset", nil, account); err != nil {
		return err
	}

	return s.run(ctx, input.ServiceName, "reset", runOptions{
		Account: account,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
	})
}

// RunPreCreate runs the step a datastore needs before its container exists.
//
// Nothing of the service is running yet, so this is a container of its own
// rather than anything beside or inside the service: there is nothing to be
// beside. It gets the mounts the command declares rather than the service's,
// since what it is usually doing is filling a directory the service will mount
// over.
//
// What ran is recorded once it succeeds, so that a service whose hook has
// changed since, or which was made before it ran at all, has it run again the
// next time its container is made.
func (s *Datastore) RunPreCreate(ctx context.Context, serviceName string) error {
	hook := s.Definition.Dokku.Hooks.PreCreate
	if hook == nil {
		return nil
	}

	if err := s.runOneOff(ctx, serviceName, "hooks.pre_create", "creation", hook, s.scope(serviceName), oneOffOptions{}); err != nil {
		return err
	}

	return s.recordPreCreate(serviceName)
}

// preCreateFingerprint identifies the pre_create hook a service would run: the
// hook as declared and the image it runs in. A new image can ship files the
// hook copies out, so it counts as a change as much as the hook's own does.
// It is empty for a definition with no hook.
func (s *Datastore) preCreateFingerprint(serviceName string) (string, error) {
	hook := s.Definition.Dokku.Hooks.PreCreate
	if hook == nil {
		return "", nil
	}

	// the image a hook takes from another definition is already in Image, which
	// is what it runs in. Where it was taken from is left out, so that naming a
	// definition in place of the tag it pins is not a change to the hook
	declaredHook := *hook
	declaredHook.ImageFrom = ""

	declared, err := yaml.Marshal(declaredHook)
	if err != nil {
		return "", fmt.Errorf("unable to read the pre_create hook: %w", err)
	}

	sum := sha256.New()
	sum.Write(declared)
	sum.Write([]byte(s.taggedImage(serviceName)))
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// preCreateCurrent reports whether the pre_create hook last run for a service
// is the one its definition declares now. A definition with no hook is always
// current, and a service with nothing recorded never is.
func (s *Datastore) preCreateCurrent(serviceName string) (bool, error) {
	fingerprint, err := s.preCreateFingerprint(serviceName)
	if err != nil || fingerprint == "" {
		return true, err
	}

	recorded, err := os.ReadFile(Files(s, serviceName).PreCreate)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("unable to read the pre_create hook last run: %w", err)
	}

	return strings.TrimSpace(string(recorded)) == fingerprint, nil
}

// recordPreCreate writes the fingerprint of the pre_create hook that just ran.
func (s *Datastore) recordPreCreate(serviceName string) error {
	fingerprint, err := s.preCreateFingerprint(serviceName)
	if err != nil || fingerprint == "" {
		return err
	}

	filename := Files(s, serviceName).PreCreate
	err = common.WriteStringToFile(common.WriteStringToFileInput{
		Content:   fingerprint,
		Filename:  filename,
		GroupName: hostenv.SystemGroup(),
		Mode:      0644,
		Username:  hostenv.SystemUser(),
	})
	if err != nil {
		return fmt.Errorf("unable to write %s: %w", filename, err)
	}

	return nil
}

// HasUpgradeStep reports whether this definition migrates the data of a
// service moved onto it from the named definition in place, rather than by
// exporting and importing it.
func (s *Datastore) HasUpgradeStep(from string) bool {
	_, ok := s.Definition.Dokku.Upgrade.From[from]
	return ok
}

// RunUpgradeStep migrates the data of a service moved onto this definition from
// another, in place, with the service down.
//
// It is a container of its own for the reason the pre_create hook is: nothing
// of the service is running. It is told where the old data was moved to, which
// is the one thing an upgrade knows that a service's own scope does not.
func (s *Datastore) RunUpgradeStep(ctx context.Context, serviceName string, from string, previousData string) error {
	step, ok := s.Definition.Dokku.Upgrade.From[from]
	if !ok {
		return fmt.Errorf("%s has no step migrating data from %s", s.DefinitionName(), from)
	}

	scope := s.scope(serviceName)
	scope.PreviousData = previousData
	return s.runOneOff(ctx, serviceName, "upgrade.from."+from, "upgrade", &step, scope, oneOffOptions{})
}

// oneOffOptions are what a container of its own is given beyond the command.
type oneOffOptions struct {
	// Image runs the command in an image other than the service's, when the
	// command names none of its own
	Image string

	// Stdin is wired to the command when set
	Stdin io.Reader
}

// runOneOff runs a hook or an upgrade step in a container of its own, with the
// mounts it declares rather than the service's.
func (s *Datastore) runOneOff(ctx context.Context, serviceName string, name string, action string, hook *definition.Command, scope definition.Scope, options oneOffOptions) error {
	resolved, err := verb.Resolve(verb.RunInput{
		Definition: s.Definition,
		Scope:      scope,
		Name:       name,
		Command:    hook,
	})
	if err != nil {
		return err
	}

	reference := hook.Image
	if reference == "" {
		reference = options.Image
	}
	if reference == "" {
		reference = s.taggedImage(serviceName)
	}

	// the same reason the verbs do it: a hook naming an image of its own has it
	// pinned and fetched at install, and nothing since then has checked the host
	// still holds it
	if hook.Image != "" {
		if err := EnsureTaggedImage(ctx, EnsureTaggedImageInput{
			Action:      action,
			Datastore:   s,
			ServiceName: serviceName,
			TaggedImage: hook.Image,
		}); err != nil {
			return err
		}
	}

	return backend.Run(ctx, backend.RunInput{
		Image:      reference,
		Argv:       resolved.Argv,
		Env:        resolved.Env,
		Volumes:    verb.Volumes(nil, *hook, scope),
		User:       hook.User,
		Entrypoint: hook.Entrypoint,
		Stdin:      options.Stdin,
		Stdout:     os.Stderr,
		Stderr:     os.Stderr,
	})
}

// RunPostCreate runs the step a datastore needs once a newly created service is
// answering.
//
// A datastore whose image sets itself up entirely has none. Couchdb does: its
// image creates an admin account and no database, so the database is made here,
// after the service is ready and before anything is told it exists.
func (s *Datastore) RunPostCreate(ctx context.Context, serviceName string) error {
	hook := s.Definition.Dokku.Hooks.PostCreate
	if hook == nil {
		return nil
	}

	return s.run(ctx, serviceName, "hooks.post_create", runOptions{
		Command: hook,
		Stdout:  os.Stderr,
		Stderr:  os.Stderr,
	})
}

// HasReadyCheck reports whether the datastore declares a check that a service
// whose port answers can serve its clients as well.
func (s *Datastore) HasReadyCheck() bool {
	return s.Definition.Dokku.Hooks.Ready != nil
}

// RunReady runs the datastore's readiness check against a service whose port
// already answers. What it says is dropped: it is asked again until it passes,
// and a check that has yet to pass is not something to show anyone. A datastore
// with no check is ready once its port answers.
func (s *Datastore) RunReady(ctx context.Context, serviceName string) error {
	hook := s.Definition.Dokku.Hooks.Ready
	if hook == nil {
		return nil
	}

	return s.run(ctx, serviceName, "hooks.ready", runOptions{
		Command: hook,
		Stdout:  io.Discard,
		Stderr:  io.Discard,
	})
}

// arguments pairs what the caller passed with the names the command declares
// them under, so a template can read one by name rather than by position.
func (s *Datastore) arguments(name string, values []string) map[string]string {
	command, ok := s.Definition.CommandFor(name)
	if !ok {
		return nil
	}

	return bindArguments(command, values)
}

// bindArguments pairs the values a command was given with the names it declared
// them under, in order.
func bindArguments(command definition.Command, values []string) map[string]string {
	arguments := map[string]string{}
	for index, declared := range command.Arguments {
		if index < len(values) {
			arguments[declared.Name] = values[index]
		} else {
			// an argument the caller left off renders empty, which the drop
			// empty rule then removes from the command
			arguments[declared.Name] = ""
		}
	}

	return arguments
}

// runOptions are the streams and terminal a verb runs with.
type runOptions struct {
	// Arguments are the declared arguments a custom command was given
	Arguments map[string]string

	// Command runs this rather than the one the name resolves to, which is how
	// a hook runs
	Command *definition.Command

	// ExtraArgs are appended to the command's argv, which only export and
	// import take
	ExtraArgs []string

	TTY    bool
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer

	// DisableStdioBuffer keeps no copy of what the command writes, for a dump
	// streamed to Stdout
	DisableStdioBuffer bool

	// NewSecret is the value a secret is being changed to, which only a
	// secret's change command is given
	NewSecret string

	// Account is the database and user the command addresses in place of the
	// service's own, empty for those
	Account Account
}

// verbAction is what an operator is told could not be done when the image a
// verb runs in cannot be fetched. The verb's own name says it for a subcommand,
// but a hook and a trigger are named for where they sit in the plugin rather
// than for anything anybody typed: a post-create hook that cannot run is a
// create that failed.
func verbAction(name string) string {
	if strings.HasPrefix(name, "hooks.") {
		return "creation"
	}

	if strings.HasPrefix(name, "upgrade.") {
		return "upgrade"
	}

	if strings.HasPrefix(name, "secrets.") {
		return "secret change"
	}

	if name == definition.ServiceMemoryChangeName {
		return "service memory change"
	}

	switch name {
	case definition.DatabasesCreateName:
		return "database creation"
	case definition.DatabasesDestroyName:
		return "database removal"
	case definition.UsersCreateName:
		return "user creation"
	case definition.UsersDestroyName:
		return "user removal"
	case definition.UsersChangeName:
		return "user password change"
	}

	return strings.TrimPrefix(name, "triggers.")
}

// run executes one of the definition's declared commands.
func (s *Datastore) run(ctx context.Context, serviceName string, name string, options runOptions) error {
	// before anything is rendered, because a verb that runs offline stops the
	// service and runs a throwaway container against its data. Which version
	// does that is the whole question, so a service whose record cannot say is
	// told rather than run at whatever the definition ships now
	if _, err := resolveImage(s, serviceName, "", ""); err != nil {
		return fmt.Errorf("unable to run %s against %s: %w", verbAction(name), serviceName, err)
	}

	// after the record is settled, so that a service that cannot say what it
	// runs is told that first, and before anything is pulled, so that
	// arguments the command would ignore are refused before any work is done
	extraArgs, err := s.extraArgs(serviceName, name, options.ExtraArgs)
	if err != nil {
		return err
	}

	// every command is handed the databases and users the service holds, as
	// the databases and users commands are, so that one acting on the whole
	// service, such as a reset, can leave the ones made in it alone
	scope := s.scopeFor(serviceName, options.Account)
	scope.Args = s.accountArguments(serviceName, options.Arguments)
	scope.NewSecret = options.NewSecret

	// a command that names an image of its own runs beside the service in it -
	// couchdb dumps with the tool dokku ships because its own image has no json
	// reader - and that image is pinned and fetched at install, which is no help
	// on a host that has been pruned since. A command that names none runs the
	// service's, which whatever started the service has already fetched.
	command := options.Command
	if command == nil {
		if declared, ok := s.Definition.CommandFor(name); ok {
			command = &declared
		}
	}

	volumes, err := s.volumes(serviceName)
	if err != nil {
		return err
	}

	// the payload is mounted into a container run beside the service or in its
	// place, and was otherwise only written when the service container was made.
	// A script added since then would be missing on the host, and docker would
	// make its mount source a directory owned by root, which fails the verb and
	// every later write of the script.
	if err := s.writePayload(serviceName); err != nil {
		return err
	}

	if command != nil && command.Image != "" {
		if err := EnsureTaggedImage(ctx, EnsureTaggedImageInput{
			Action:      verbAction(name),
			Datastore:   s,
			ServiceName: serviceName,
			TaggedImage: command.Image,
		}); err != nil {
			return err
		}
	}

	return verb.Run(ctx, verb.RunInput{
		Definition: s.Definition,
		Scope:      scope,
		Name:       name,
		Command:    options.Command,
		Names: backend.Names{
			Container:  ContainerName(s, serviceName),
			Ambassador: AmbassadorContainerName(s, serviceName),
		},
		Image:      s.runTaggedImage(serviceName),
		Volumes:    volumes,
		ScriptRoot: filepath.Join(Folders(s, serviceName).Root, "bin"),
		TTY:        options.TTY,
		Stdin:      options.Stdin,
		Stdout:     options.Stdout,
		Stderr:     options.Stderr,
		ExtraArgs:  extraArgs,

		DisableStdioBuffer: options.DisableStdioBuffer,
	})
}

// ensureBindSources makes whatever the service's binds mount from that is not
// there, before a container is made on them.
//
// Create makes all of them, so this is a service whose definition has bound
// something new since it was created. Left alone, docker would make a missing
// source a directory owned by root, and a directory cannot be mounted over a
// file at all, so the container would not start. Directories are made the way
// create makes them, and files by what makes them at create - the configs and
// the pre_create hook, both of which leave anything already there alone.
//
// An earlier release made every source a directory, a file's included, so an
// empty directory where a file belongs is taken away for the file to be made.
//
// A pre_create hook that has changed since it last ran for the service is run
// again too, even with every source there: a definition that starts mounting a
// directory the service already has, such as graphite's config, needs what the
// hook copies into it, and a directory an operator already put files in is not
// missing. Every hook leaves what is already there alone, so running one again
// only fills in what is absent.
func (s *Datastore) ensureBindSources(ctx context.Context, serviceName string) error {
	root := Folders(s, serviceName).Root
	resolve := func(volume definition.Volume) string {
		return strings.Replace(volume.Source, definition.HostRootTemplate, root, 1)
	}

	missing := false
	for _, volume := range s.Definition.Service.Volumes {
		source := resolve(volume)
		info, err := os.Stat(source)
		switch {
		case errors.Is(err, os.ErrNotExist):
			missing = true
		case err != nil:
			return fmt.Errorf("unable to check %s: %w", source, err)
		case volume.File && info.IsDir():
			if err := os.Remove(source); err != nil {
				return fmt.Errorf("%s is mounted as a file and is a directory that could not be removed: %w", source, err)
			}
			missing = true
		}
	}

	// a config the definition seeds into a directory the service already has
	// is missing as well, since nothing else would ever make it: redis is told
	// to read its users from a file that a service made before it was seeded
	// does not have, and would not start without
	for _, config := range s.Definition.Service.Configs {
		relative, ok := s.Definition.ServicePath(config.Target)
		if !ok {
			continue
		}

		if _, err := os.Stat(filepath.Join(root, relative)); errors.Is(err, os.ErrNotExist) {
			missing = true
		}
	}

	current, err := s.preCreateCurrent(serviceName)
	if err != nil {
		return err
	}

	if !missing && current {
		return nil
	}

	for _, directory := range s.BindDirectories(serviceName) {
		if _, err := os.Stat(directory); err == nil {
			continue
		}

		if err := os.MkdirAll(directory, BindDirectoryMode); err != nil {
			return fmt.Errorf("unable to create %s: %w", directory, err)
		}

		if err := common.SetPermissions(common.SetPermissionInput{
			Filename:  directory,
			GroupName: hostenv.SystemGroup(),
			Mode:      BindDirectoryMode,
			Username:  hostenv.SystemUser(),
		}); err != nil {
			return fmt.Errorf("unable to set permissions on %s: %w", directory, err)
		}
	}

	if err := s.seedConfigs(serviceName); err != nil {
		return err
	}

	if err := s.RunPreCreate(ctx, serviceName); err != nil {
		return fmt.Errorf("unable to make what %s mounts: %w", serviceName, err)
	}

	for _, volume := range s.Definition.Service.Volumes {
		if !volume.File {
			continue
		}

		if info, err := os.Stat(resolve(volume)); err != nil || info.IsDir() {
			return fmt.Errorf("%s mounts %s as a file, which nothing made", serviceName, resolve(volume))
		}
	}

	return nil
}

// BindDirectoryMode is the mode a bind directory is made with, the same as
// every other service folder: the group keeps write access, since the datastore
// container takes ownership of what it writes to and later commands still need
// to reach it.
const BindDirectoryMode = 0775

// BindDirectories returns the host directories a definition binds into its
// containers, beyond the folders every service already has.
//
// Docker creates a missing bind source itself, and creates it owned by root.
// That leaves a directory under the service root that the dokku user can
// neither write into nor remove, so a later destroy cannot take the service
// root away again. Creating them here first means every path under the service
// root is owned the same way, whoever mounts it.
//
// The hooks are included because a hook runs before the service container
// exists, so a directory only a hook mounts would otherwise be created by the
// hook's own container.
func (s *Datastore) BindDirectories(serviceName string) []string {
	return s.bindSources(Folders(s, serviceName).Root)
}

// BindHostDirectories is the same set as dockerd sees it, which is what a bind
// mount has to be given. The two differ on a docker-in-docker install.
func (s *Datastore) BindHostDirectories(serviceName string) []string {
	return s.bindSources(Folders(s, serviceName).HostRoot)
}

// bindSources resolves every declared bind source against a root, in the order
// they are declared and without repeats: postgres mounts its certificates both
// in the service and in the hook that makes them.
func (s *Datastore) bindSources(root string) []string {
	seen := map[string]bool{}
	directories := []string{}

	collect := func(volumes []definition.Volume) {
		for _, volume := range volumes {
			if !strings.HasPrefix(volume.Source, definition.HostRootTemplate) {
				continue
			}

			// a file is made by the config or the hook that writes it, and
			// making it a directory first is what would stop either one. The
			// directory it is written into is made instead
			resolved := strings.Replace(volume.Source, definition.HostRootTemplate, root, 1)
			if volume.File {
				resolved = filepath.Dir(resolved)
			}

			if seen[resolved] {
				continue
			}

			seen[resolved] = true
			directories = append(directories, resolved)
		}
	}

	collect(s.Definition.Service.Volumes)
	for _, hook := range []*definition.Command{s.Definition.Dokku.Hooks.PreCreate, s.Definition.Dokku.Hooks.PostCreate} {
		if hook != nil {
			collect(hook.Volumes)
		}
	}

	return directories
}

// volumes are the mounts a throwaway container needs to stand in for the
// service container: the service's own data, at the paths the service has it
// at, and the payload. They are rendered the way the service container's are,
// so the two cannot disagree on where the data is.
//
// The payload is easy to forget here and impossible to miss at runtime: an
// offline verb is one of the mounted scripts, so without it there is nothing to
// exec and import fails with "not found".
func (s *Datastore) volumes(serviceName string) ([]string, error) {
	return render.ServiceVolumes(render.Input{Definition: s.Definition, Scope: s.scope(serviceName)})
}

// Properties projects the definition into the shape the rest of the binary
// reads a datastore's metadata from.
func (s *Datastore) Properties() ServiceStruct {
	dokku := s.Definition.Dokku

	ports := make([]int, 0, len(s.Definition.Service.Ports))
	publishedPorts := make([]int, 0, len(s.Definition.Service.Ports))
	protocols := make([]string, 0, len(s.Definition.Service.Ports))
	for _, port := range s.Definition.Service.Ports {
		ports = append(ports, port.Target)
		publishedPorts = append(publishedPorts, port.PublishedTarget())
		protocols = append(protocols, portProtocol(port))
	}

	// parsing refuses a definition whose readiness would land on a udp port, so
	// what comes back here can always be probed with a tcp connect
	waitPort := 0
	if port, ok := s.Definition.WaitPort(); ok {
		waitPort = port.Target
	}

	return ServiceStruct{
		AltAlias:            dokku.AltAlias,
		CommandPrefix:       dokku.Plugin,
		DataDirectory:       s.Definition.ServicesDirectory(),
		ConfigSuffix:        "config",
		ConfigVariable:      dokku.Variable + "_CONFIG_OPTIONS",
		DefaultAlias:        dokku.Alias,
		DefaultImage:        s.Definition.DefaultImage,
		DefaultImageVersion: s.Definition.DefaultImageVersion,
		EnvVariable:         dokku.Variable + "_CUSTOM_ENV",
		// derived from the plugin name rather than the variable: graphite's is
		// GRAPHITE_DISABLE_PULL while its variable is STATSD, and the two
		// derivation rules look identical without being it
		ImagePullVariable: strings.ToUpper(dokku.Plugin) + "_DISABLE_PULL",
		PluginVariable:    dokku.Variable,
		Ports:             ports,
		PublishedPorts:    publishedPorts,
		Protocols:         protocols,
		Scheme:            dokku.Scheme,
		WaitPort:          waitPort,
		// derived from the variable, like the image and env variables beside it
		WaitTimeoutVariable: dokku.Variable + "_WAIT_TIMEOUT",
	}
}

// portProtocol is the protocol a port speaks, tcp when the definition names
// none
func portProtocol(port definition.Port) string {
	if port.Protocol == "" {
		return definition.ProtocolTCP
	}

	return port.Protocol
}

// ServiceType returns the type of service.
func (s *Datastore) ServiceType() string {
	return s.Definition.Dokku.Plugin
}

// Title returns the service name in title case.
func (s *Datastore) Title() string {
	return s.Definition.Dokku.Title
}

// URL returns the url a linked app receives.
func (s *Datastore) URL(serviceName string, schemeOverride string) string {
	scope := s.scope(serviceName)
	if schemeOverride != "" {
		scope.Scheme = schemeOverride
	}

	url, err := definition.Render(s.Definition.Dokku.DSN, scope)
	if err != nil {
		return ""
	}

	return url
}

// JDBCValues are what an app linked with --jdbc receives alongside the url
type JDBCValues struct {
	// URL is the jdbc url
	URL string

	// Username is the account the url names
	Username string

	// Password is the account's password
	Password string
}

// SupportsJDBC is whether an app can be linked to the datastore with --jdbc
func (s *Datastore) SupportsJDBC() bool {
	return s.Definition.Dokku.JDBC != nil
}

// JDBC returns what an app linked with --jdbc receives, and false when the
// datastore has no jdbc driver or any of it fails to render. An empty value is
// never returned, since every value contains the empty string and a key
// matched by one would claim whatever the app holds.
func (s *Datastore) JDBC(serviceName string) (JDBCValues, bool) {
	jdbc := s.Definition.Dokku.JDBC
	if jdbc == nil {
		return JDBCValues{}, false
	}

	scope := s.scope(serviceName)
	rendered := make([]string, 0, 3)
	for _, body := range []string{jdbc.URL, jdbc.Username, jdbc.Password} {
		value, err := definition.Render(body, scope)
		if err != nil || value == "" {
			return JDBCValues{}, false
		}
		rendered = append(rendered, value)
	}

	return JDBCValues{
		URL:      rendered[0],
		Username: rendered[1],
		Password: rendered[2],
	}, true
}

// ExposedURL returns the url a client off the host reaches the service at
// through its exposed ports, empty when it is not exposed or there is no host
// to name.
//
// It is the same dsn a linked app receives, rendered with the exposed host
// ports in place of the container's and a public host in place of the service
// container's name, so every definition gets one without saying anything more.
// The host is the expose-host, or the first global domain. The address the
// ports are bound on is never used, since a port bound on every interface has
// none to name and one bound on a private or loopback address is not where a
// client elsewhere connects.
func (s *Datastore) ExposedURL(serviceName string) string {
	hostPorts := ExposedHostPorts(s, serviceName)
	if len(hostPorts) == 0 {
		return ""
	}

	host := exposedHost(s, serviceName)
	if host == "" {
		return ""
	}

	// a port file written before the definition gained a port is shorter than
	// the definition, and the ports it is missing are not exposed. Only the
	// ports it holds are named, so a dsn naming one of the others fails to
	// render rather than pointing at the container's own port
	ports := map[string]int{}
	for i, port := range s.Definition.Service.Ports {
		if i >= len(hostPorts) {
			break
		}

		number, err := bareHostPort(hostPorts[i])
		if err != nil {
			return ""
		}
		ports[port.Name] = number
	}

	scope := s.scope(serviceName)
	scope.Host = host
	scope.Port = ports

	url, err := definition.Render(s.Definition.Dokku.DSN, scope)
	if err != nil {
		return ""
	}

	return url
}

// bareHostPort is the port of a port file's entry, which may carry the address
// the port is bound on. That is dropped along with everything else about where
// it is bound.
func bareHostPort(hostPort string) (int, error) {
	if strings.Contains(hostPort, ":") {
		_, bare, err := net.SplitHostPort(hostPort)
		if err != nil {
			return 0, err
		}
		hostPort = bare
	}

	return strconv.Atoi(hostPort)
}

// exposedHost is the host an exposed dsn names, bracketed when it is an IPv6
// address because every dsn follows its host with a port
func exposedHost(s *Datastore, serviceName string) string {
	host := ServiceExposeHost(s, serviceName)
	if host == "" {
		host = globalVhost()
	}

	if address, err := netip.ParseAddr(host); err == nil && address.Is6() {
		return "[" + host + "]"
	}

	return host
}

// globalVhost is the first global domain dokku was given, empty when it has
// none. It is read from the file dokku keeps them in, as the graphite
// nginx-expose script does, since reading it through dokku needs a configured
// dokku that rendering a connection string must not. For the same reason an
// unset DOKKU_ROOT falls back to dokku's default rather than stopping info.
func globalVhost() string {
	lines, err := common.FileToSlice(filepath.Join(hostenv.Root(), "VHOST"))
	if err != nil {
		return ""
	}

	for _, line := range lines {
		if fields := strings.Fields(line); len(fields) > 0 {
			return fields[0]
		}
	}

	return ""
}

// taggedImage is the image a service runs, which is what it recorded at create
// time and the definition's default otherwise.
//
// The decision itself lives in resolveImage, because this used to be a second
// copy of it that read the files differently and so could answer something else
// for the same service.
//
// A string rather than an error, because scope, volumes and URL are read paths
// with nowhere to return one. What comes back where nothing could be settled is
// the recorded repository with an empty tag, which docker refuses outright -
// deliberately, over filling the tag in: the callers that would run it are the
// verbs, an offline one of which stops the service and runs a throwaway
// container against its data, and there is no version to do that at. They are
// guarded in run, and this is what is left if a caller is ever added beside them.
func (s *Datastore) taggedImage(serviceName string) string {
	settled, _ := resolveImage(s, serviceName, "", "")
	return settled.Tagged()
}

// scope assembles what the definition's templates are rendered against. Nothing
// in it is computed by a template: it is read from the service's files on disk
// and the datastore's own metadata.
//
// The initial network is deliberately not read here. It is a plugin property
// rather than a file, and looking one up needs a configured dokku, which
// rendering a connection string must not: only the create path sets it.
func (s *Datastore) scope(serviceName string) definition.Scope {
	serviceFolders := Folders(s, serviceName)
	serviceFiles := Files(s, serviceName)
	dokku := s.Definition.Dokku

	taggedImage := s.taggedImage(serviceName)
	image, imageVersion := cutTaggedImage(taggedImage)

	secrets := map[string]string{}
	for name, secret := range dokku.Secrets {
		secrets[name] = common.ReadFirstLine(fmt.Sprintf("%s/%s", serviceFolders.Root, secret.File))
	}

	ports := map[string]int{}
	for _, port := range s.Definition.Service.Ports {
		ports[port.Name] = port.Target
	}

	database := s.DefaultDatabase(serviceName)
	scope := definition.Scope{
		ServiceName:     serviceName,
		ContainerName:   ContainerName(s, serviceName),
		Host:            DNSHostname(s, serviceName),
		Database:        database,
		DefaultDatabase: database,
		Plugin:          dokku.Plugin,
		Title:           dokku.Title,
		Variable:        dokku.Variable,
		Image:           image,
		ImageVersion:    imageVersion,
		TaggedImage:     taggedImage,
		ServiceRoot:     serviceFolders.Root,
		HostRoot:        serviceFolders.HostRoot,
		Target:          s.Definition.VolumeTargets(scopeVolumeTargets(s, serviceName)),
		Scheme:          dokku.Scheme,
		Secret:          secrets,
		Port:            ports,
		Memory:          render.MemoryLimit(common.ReadFirstLine(serviceFiles.Memory)),
		ServiceMemory:   common.ReadFirstLine(serviceFiles.ServiceMemory),
		ShmSize:         common.ReadFirstLine(serviceFiles.ShmSize),
		EnabledPlugins:  TemplateEnabledPlugins(s.Definition, EnabledPlugins(s, serviceName)),
	}

	// the account the service was created with, which every template is
	// rendered as unless a link or a command names another
	return s.Definition.WithDefaultAccount(scope)
}

// cutTaggedImage splits an image reference into its name and tag, reading an
// untagged reference the way docker does.
//
// The split itself is definition.CutImage, which is the one place that knows a
// private registry's port is not a tag. The latest here is docker's own reading
// of a reference with no tag, and belongs to the callers that have to render
// one rather than to the split.
func cutTaggedImage(reference string) (string, string) {
	image, version, found := definition.CutImage(reference)
	if !found {
		return image, "latest"
	}

	return image, version
}

// Implements reports whether a datastore implements a subcommand.
//
// A datastore says what it can do by declaring the commands it has, and this is
// the only statement of it: there is no list of what a datastore cannot do to
// fall out of step with what it actually declares.
//
// Asked of the datastore rather than of one of its services, because dokku asks
// it before a service is named: a command no definition declares has to exit
// not-implemented, and exiting anything else there stops dokku's dispatch loop
// rather than passing the command to the plugin that does implement it.
func Implements(s *Datastore, subcommand string) bool {
	for _, found := range s.Definitions() {
		if found.Implements(subcommand) {
			return true
		}
	}

	return false
}

// RunCommandInput is the input for RunCommand.
type RunCommandInput struct {
	// ServiceName is the service to run against
	ServiceName string

	// Name is the command the definition declares
	Name string

	// Arguments are the positional arguments after the service name, in the
	// order the command declares them
	Arguments []string
}

// RunTriggerInput is the input for RunTrigger.
type RunTriggerInput struct {
	// ServiceName is the linked service to run against
	ServiceName string

	// Name is the dokku trigger being handled
	Name string

	// Arguments are what dokku passed the trigger, in the order the definition
	// declares them
	Arguments []string
}

// RunTrigger runs what a definition declares for a dokku trigger, against one
// of the services the app is linked to.
//
// A datastore that declares nothing for the trigger does nothing, which is what
// a trigger is supposed to do when it does not apply: dokku runs every plugin's
// trigger for every event.
func (s *Datastore) RunTrigger(ctx context.Context, input RunTriggerInput) error {
	declared, ok := s.Definition.TriggerFor(input.Name)
	if !ok {
		return nil
	}

	return s.run(ctx, input.ServiceName, "triggers."+input.Name, runOptions{
		Command:   &declared,
		Arguments: bindArguments(declared, input.Arguments),
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
	})
}

// RunCommand runs one of the definition's declared commands interactively.
//
// This is what an extra subcommand resolves to: a datastore may declare a
// command the tool has never heard of, and running it needs nothing but the
// name it was declared under.
func (s *Datastore) RunCommand(ctx context.Context, input RunCommandInput) error {
	return s.run(ctx, input.ServiceName, input.Name, runOptions{
		Arguments: s.arguments(input.Name, input.Arguments),
		TTY:       backend.HasTerminal(os.Stdin),
		Stdin:     os.Stdin,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
	})
}
