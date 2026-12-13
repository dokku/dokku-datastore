package internal

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/dokku/dokku-datastore/internal/definition"
	"github.com/dokku/dokku-datastore/internal/execx"
	"github.com/dokku/dokku-datastore/internal/hostenv"
	"github.com/dokku/dokku-datastore/internal/service"
	"github.com/dokku/dokku/plugins/common"
)

// WaitArgsInput is the input for WaitArgs.
type WaitArgsInput struct {
	// ContainerName is the service container to probe
	ContainerName string

	// Host is the address the probe reaches the service on, which is the
	// container's own, or the loopback interface when it has none
	Host string

	// Port is the port the service answers on
	Port int

	// Timeout bounds the wait in seconds, zero leaving the probe's own default
	Timeout int
}

// WaitArgs builds the argv for the readiness probe. It is pure, so what a
// service is waited on with can be pinned by a test without a docker daemon.
//
// The probe shares the service container's network namespace, as the sidecar
// verbs do, rather than reaching it over a network. A container link is
// deprecated, and over the bridge by address a host that sets icc=false would
// refuse it. It probes the container's own address rather than the loopback
// interface, so a server bound to the loopback interface alone is not reported
// as ready to apps it cannot answer.
func WaitArgs(input WaitArgsInput) []string {
	host := input.Host
	if host == "" {
		host = "127.0.0.1"
	}

	args := []string{
		"container",
		"run",
		"--rm",
		"--network=container:" + input.ContainerName,
	}

	args = append(args, hostenv.WaitImage)
	args = append(args, "-c", net.JoinHostPort(host, strconv.Itoa(input.Port)))

	if input.Timeout > 0 {
		args = append(args, "-t", strconv.Itoa(input.Timeout))
	}

	return args
}

// WaitHeader is what is said while a service is waited on. The timeout is named
// when one was resolved, so an operator who raised it can see that it took.
func WaitHeader(serviceName string, timeout int) string {
	if timeout > 0 {
		return fmt.Sprintf("Waiting for %s container to be ready (timeout: %ds)", serviceName, timeout)
	}

	return fmt.Sprintf("Waiting for %s container to be ready", serviceName)
}

// RunningContainerTimeout bounds the wait for a container to report running.
// It covers the gap between starting one and docker agreeing that it is up,
// which is a question about docker rather than about the datastore inside, so
// it is far shorter than the readiness probe's own timeout.
const RunningContainerTimeout = 30 * time.Second

// RunningContainerInterval is how often the container's state is asked for
// while waiting for it to come up.
const RunningContainerInterval = 250 * time.Millisecond

// waitForRunningContainer blocks until the service's container reports running.
//
// A container that never gets there is not reported here. The probe that
// follows says what an operator needs to know - that nothing answered, and what
// the datastore itself said on the way down - and it says it the same way
// whether the container is missing, stopped or merely deaf.
func waitForRunningContainer(ctx context.Context, input WaitForServiceInput) error {
	deadline := time.Now().Add(RunningContainerTimeout)
	for {
		status := service.Status(ctx, service.StatusInput{
			Datastore:   input.Datastore,
			ServiceName: input.ServiceName,
		})
		if status == "running" {
			return nil
		}

		if time.Now().After(deadline) {
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(RunningContainerInterval):
		}
	}
}

// WaitForServiceInput is the input for WaitForService.
type WaitForServiceInput struct {
	// Datastore is the service's datastore
	Datastore *service.Datastore

	// ServiceName is the service to wait on
	ServiceName string

	// Logger reports what is being waited on, and what the container said when
	// the wait did not succeed
	Logger Ui
}

// WaitForService blocks until a service answers on its port.
//
// A datastore is not usable the moment its container is running: the server
// inside still has to finish starting, and a link made before then hands an app
// a connection string that refuses connections. The probe is a sidecar rather
// than a healthcheck because not every stock image ships a tool whose exit
// status can be trusted.
func WaitForService(ctx context.Context, input WaitForServiceInput) error {
	properties := input.Datastore.Properties()

	// a definition that declares no ports at all has nothing to connect to, and
	// probing port zero would only ever time out. No definition shipped today is
	// one, so this is here to keep a future one from waiting for nothing.
	if properties.WaitPort == 0 {
		return nil
	}

	// before the wait rather than after it, so a host that cannot get the probe
	// says so at once instead of a whole timeout later
	if err := service.EnsureTaggedImage(ctx, service.EnsureTaggedImageInput{
		Action:      "readiness check",
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
		TaggedImage: hostenv.WaitImage,
	}); err != nil {
		return err
	}

	// the probe joins the service container's network namespace, and docker
	// refuses to join one that is not up yet. Starting a container that already
	// exists returns before it has necessarily got there, so a service that is
	// on its way up would otherwise be reported as one that never answered
	if err := waitForRunningContainer(ctx, input); err != nil {
		return err
	}

	timeout, err := service.WaitTimeout(input.Datastore, input.ServiceName)
	if err != nil {
		return err
	}

	// the port and the datastore's own check share one timeout, since an
	// operator who set one asked for the whole wait to be bounded by it
	readyTimeout := DefaultReadyTimeout
	if timeout > 0 {
		readyTimeout = time.Duration(timeout) * time.Second
	}
	deadline := time.Now().Add(readyTimeout)

	arguments := WaitArgs(WaitArgsInput{
		ContainerName: service.ContainerName(input.Datastore, input.ServiceName),
		Host: service.ContainerIP(ctx, service.ContainerIPInput{
			Datastore:   input.Datastore,
			ServiceName: input.ServiceName,
		}),
		Port:    properties.WaitPort,
		Timeout: timeout,
	})

	input.Logger.Header1(WaitHeader(input.ServiceName, timeout)) //nolint:errcheck

	_, err = execx.Run(ctx, common.ExecCommandInput{
		Command: common.DockerBin(),
		Args:    arguments,
	})
	if err == nil && input.Datastore.HasReadyCheck() {
		err = waitUntilReady(ctx, deadline, ReadyInterval, func() error {
			return input.Datastore.RunReady(ctx, input.ServiceName)
		})
	}
	if err == nil {
		return nil
	}

	// the probe only reports that nothing answered, and what went wrong is in
	// the datastore's own output, so it is shown rather than left to be asked for
	containerID := service.LiveContainerID(ctx, service.LiveContainerIDInput{
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
	})

	input.Logger.Header1(fmt.Sprintf("Start of %s container output", input.ServiceName)) //nolint:errcheck
	common.LogVerboseQuietContainerLogs(containerID)
	input.Logger.Header1(fmt.Sprintf("End of %s container output", input.ServiceName)) //nolint:errcheck

	return fmt.Errorf("service %s did not become ready: %w", input.ServiceName, err)
}

// DefaultReadyTimeout bounds the datastore's own readiness check when no wait
// timeout was resolved, which leaves the port's probe to its own default.
const DefaultReadyTimeout = 60 * time.Second

// ReadyInterval is how long a readiness check that did not pass is left before
// it is asked again.
const ReadyInterval = 500 * time.Millisecond

// waitUntilReady asks check until it passes, or until asking again would go
// past the deadline, when what it last said is returned. It is asked at least
// once, however late, since a port that took the whole timeout to answer may
// still belong to a datastore that is ready.
func waitUntilReady(ctx context.Context, deadline time.Time, interval time.Duration, check func() error) error {
	for {
		err := check()
		if err == nil {
			return nil
		}

		if time.Now().Add(interval).After(deadline) {
			return fmt.Errorf("its readiness check did not pass: %w", err)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

// WaitAfterImport blocks until a service answers again after an import that
// stopped it.
//
// An offline import starts the service again and returns before the server
// inside is listening. Any other import runs against a service that never went
// away, so there is nothing to wait for.
func WaitAfterImport(ctx context.Context, input WaitForServiceInput) error {
	command, ok := input.Datastore.Definition.CommandFor("import")
	if !ok || command.Mode != definition.ModeOffline {
		return nil
	}

	return WaitForService(ctx, input)
}
