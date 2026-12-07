// Package render turns a definition and a service's state into something
// runnable. It is pure: it reads nothing and writes nothing. Both the docker argv
// and the compose file come from one set of resolved values, which is what stops
// the two execution backends drifting — a difference between them is a bug here,
// not in a backend.
package render

import (
	"fmt"

	"github.com/dokku/dokku-datastore/internal/definition"
)

// Input is the input for ContainerArgs.
type Input struct {
	// Definition is the datastore definition being rendered.
	Definition definition.Definition

	// Scope is the service's resolved state.
	Scope definition.Scope

	// ConfigOptions are the user's --config-options, already split the way a
	// shell would split them. They are appended after the definition's command,
	// which is what lets a definition supply a fixed prefix such as mongod or
	// solr-precreate and the user's free text follow it.
	ConfigOptions []string

	// IDFile and EnvFile are the service root paths docker writes the container
	// id to and reads the custom environment from.
	IDFile  string
	EnvFile string

	// Environment are the service's custom environment lines, as KEY=value.
	// The docker path passes the file itself; the rendered compose file cannot,
	// so it carries the values.
	Environment []string
}

// ContainerArgs resolves a definition into the input for the container argv
// builder. The memory limit, shared memory size and initial network are applied
// here rather than declared by a definition, because they are dokku-level knobs
// that every datastore takes identically.
func ContainerArgs(input Input) (ContainerArgsInput, error) {
	service := input.Definition.Service

	// every template sees a target for every volume, including a scope put
	// together without any, so a definition naming one renders the same either
	// way
	input.Scope = input.Definition.WithTargets(input.Scope)

	image, err := definition.Render(service.Image, input.Scope)
	if err != nil {
		return ContainerArgsInput{}, err
	}

	command, err := definition.RenderAll(service.Command, input.Scope)
	if err != nil {
		return ContainerArgsInput{}, err
	}

	workingDir, err := definition.Render(service.WorkingDir, input.Scope)
	if err != nil {
		return ContainerArgsInput{}, err
	}

	// nil keeps the image's own, which a rendered value cannot say, so the
	// pointer is carried through rather than an empty string
	var entrypoint *string
	if service.Entrypoint != nil {
		rendered, err := definition.Render(*service.Entrypoint, input.Scope)
		if err != nil {
			return ContainerArgsInput{}, err
		}

		entrypoint = &rendered
	}

	// a variable that renders to nothing is left out, the way RenderAll drops
	// an empty element. The declared environment is applied after the custom
	// one, so passing it empty would clear a value the operator set.
	environment := map[string]string{}
	for name, value := range service.Environment {
		rendered, err := definition.Render(value, input.Scope)
		if err != nil {
			return ContainerArgsInput{}, err
		}

		if rendered == "" {
			continue
		}

		environment[name] = rendered
	}

	volumes, err := ServiceVolumes(input)
	if err != nil {
		return ContainerArgsInput{}, err
	}

	// what the operator mounted comes last, and was checked against the two
	// above when it was given, so it never lands on a path either one holds
	volumes = append(volumes, input.Scope.Mounts...)

	return ContainerArgsInput{
		CommandPrefix:  input.Definition.Dokku.Plugin,
		Command:        command,
		ConfigOptions:  input.ConfigOptions,
		ContainerName:  input.Scope.ContainerName,
		Entrypoint:     entrypoint,
		Env:            environment,
		EnvFile:        input.EnvFile,
		IDFile:         input.IDFile,
		InitialNetwork: input.Scope.InitialNetwork,
		Labels:         input.Scope.Labels,
		LogDriver:      input.Scope.LogDriver,
		LogOptions:     input.Scope.LogOptions,
		Memory:         MemoryLimit(input.Scope.Memory),
		NetworkAlias:   input.Scope.Host,
		ExposedAddress: input.Scope.ExposedAddress,
		Publish:        input.Scope.Publish,
		RestartPolicy:  input.Scope.RestartPolicy,
		ShmSize:        input.Scope.ShmSize,
		TaggedImage:    image,
		Volumes:        volumes,
		VolumeMounts:   input.Scope.VolumeMounts,
		WorkingDir:     workingDir,
	}, nil
}

// ServiceVolumes are the docker -v arguments for what every container run for a
// service mounts: the definition's volumes, each at the target the service has
// it at, and the payload. It is what the service container and a container run
// beside it or in its place share, so the two cannot disagree on where the data
// is. What the operator mounted is left out, since only the service gets it.
func ServiceVolumes(input Input) ([]string, error) {
	scope := input.Definition.WithTargets(input.Scope)

	volumes := make([]string, 0, len(input.Definition.Service.Volumes)+len(input.Definition.Rootfs))
	for _, volume := range input.Definition.Service.Volumes {
		source, err := definition.Render(volume.Source, scope)
		if err != nil {
			return nil, err
		}

		target := scope.TargetOf(volume)
		if source == "" {
			return nil, fmt.Errorf("volume for %s rendered an empty source", target)
		}

		volumes = append(volumes, source+":"+target)
	}

	// the payload is mounted rather than baked into an image, which is what
	// keeps a definition that vendors a script on the pull path
	for _, file := range RootfsFiles(input) {
		volumes = append(volumes, file.Mount)
	}

	return volumes, nil
}

// MemoryLimit drops a limit of zero.
//
// The memory file holds "0" for a service that was never given a limit, which
// docker reads as unlimited and so does compose. Emitting it says nothing, and
// saying nothing is what a service without a limit should emit.
//
// It matters to a definition too: a template asking whether there is a limit
// sees "0" as a value, so a datastore that takes its own size from the limit
// would be told to use none rather than its default.
func MemoryLimit(memory string) string {
	if memory == "0" {
		return ""
	}

	return memory
}
