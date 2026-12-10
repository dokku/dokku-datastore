package service

import (
	"context"
	"fmt"
)

const (
	// ServiceAmbassadorNetworkLabel marks a network as one a service's ambassador
	// reaches the service over
	ServiceAmbassadorNetworkLabel = "dokku=service-ambassador"
)

// AmbassadorNetworkName returns the network a service on the default bridge
// and its ambassador share. An app name cannot hold a dot, so it is never the
// name of one of the service's link networks.
//
// The default bridge has no embedded dns, so an ambassador on it dials the
// service by the address it had when the ambassador was made. Docker hands
// the service another one when it starts the container again after a reboot,
// or a restart of docker without live-restore, and the ambassador goes on
// dialing the old one. On a network of its own the ambassador dials the
// service by name, which docker resolves on every connection.
func AmbassadorNetworkName(s *Datastore, serviceName string) string {
	return fmt.Sprintf("%s.ambassador.network", ContainerName(s, serviceName))
}

// AmbassadorNetworkCreateArgs builds the argv that creates a service's
// ambassador network.
//
// Unlike a link network it is not internal, as docker publishes no ports from
// a container whose only network is internal. It only holds the service and
// its ambassador, so no other container can find the service through it.
func AmbassadorNetworkCreateArgs(s *Datastore, serviceName string) []string {
	return []string{
		"network",
		"create",
		"--label=" + ServiceAmbassadorNetworkLabel,
		"--label=" + LinkNetworkServiceTypeLabel + "=" + s.Properties().CommandPrefix,
		"--label=" + LinkNetworkServiceNameLabel + "=" + serviceName,
		AmbassadorNetworkName(s, serviceName),
	}
}

// CreateAmbassadorNetwork creates a service's ambassador network when it is
// missing.
func CreateAmbassadorNetwork(ctx context.Context, s *Datastore, serviceName string) error {
	network := AmbassadorNetworkName(s, serviceName)
	exists, err := networkExists(ctx, network)
	if err != nil {
		return err
	}

	if exists {
		return nil
	}

	return createNetwork(ctx, AmbassadorNetworkCreateArgs(s, serviceName), fmt.Sprintf("Unable to create network %s for the ambassador of service %s", network, serviceName))
}

// EnsureAmbassadorNetwork creates a service's ambassador network when it is
// missing, and attaches the service container to it under the same name its
// link networks know it by. It is safe to repeat.
func EnsureAmbassadorNetwork(ctx context.Context, s *Datastore, serviceName string, containerID string) error {
	if err := CreateAmbassadorNetwork(ctx, s, serviceName); err != nil {
		return err
	}

	return connectToNetwork(ctx, AmbassadorNetworkName(s, serviceName), containerID, DNSHostname(s, serviceName))
}

// RemoveAmbassadorNetwork disconnects the service container from its
// ambassador network and removes it. A network that is already gone is not an
// error.
func RemoveAmbassadorNetwork(ctx context.Context, s *Datastore, serviceName string) error {
	return removeNetwork(ctx, AmbassadorNetworkName(s, serviceName))
}
