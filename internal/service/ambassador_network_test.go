package service

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// A service's ambassador network is named for the service alone, with a part
// no app name can have, so it is never the network of one of its links.
func TestAmbassadorNetworkName(t *testing.T) {
	redis := redisDatastore(t)

	if actual := AmbassadorNetworkName(redis, "lollipop"); actual != "dokku.redis.lollipop.ambassador.network" {
		t.Errorf("unexpected network name %q", actual)
	}

	if AmbassadorNetworkName(redis, "lollipop") == LinkNetworkName(redis, "lollipop", "ambassador") {
		t.Error("expected the ambassador network not to be the network of a link to an app named ambassador")
	}
}

// The network is not internal, as docker publishes no ports from a container
// whose only network is, and labeled apart from the service's link networks.
func TestAmbassadorNetworkCreateArgs(t *testing.T) {
	expected := "network create --label=dokku=service-ambassador --label=dokku.service=redis --label=dokku.service.name=lollipop dokku.redis.lollipop.ambassador.network"
	if actual := strings.Join(AmbassadorNetworkCreateArgs(redisDatastore(t), "lollipop"), " "); actual != expected {
		t.Errorf("expected:\n%s\ngot:\n%s", expected, actual)
	}
}

// A missing network is made, and one that is there is left as it is.
func TestCreateAmbassadorNetwork(t *testing.T) {
	for _, test := range []struct {
		name     string
		networks string
		expected []string
	}{
		{
			name: "missing",
			expected: []string{
				`network ls --quiet --filter name=^dokku\.redis\.lollipop\.ambassador\.network$`,
				strings.Join(AmbassadorNetworkCreateArgs(redisDatastore(t), "lollipop"), " "),
			},
		},
		{
			name:     "present",
			networks: "0123abcd",
			expected: []string{
				`network ls --quiet --filter name=^dokku\.redis\.lollipop\.ambassador\.network$`,
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := linkNetworkDocker(t, test.networks, "", "", "")

			if err := CreateAmbassadorNetwork(t.Context(), redisDatastore(t), "lollipop"); err != nil {
				t.Fatalf("expected no error, got %s", err)
			}

			if actual := linkNetworkCalls(t, calls); !slices.Equal(actual, test.expected) {
				t.Errorf("expected the calls %q, got %q", test.expected, actual)
			}
		})
	}
}

// The service joins its ambassador network under the name its link networks
// know it by, and the ambassador reaches it by its container name.
func TestEnsureAmbassadorNetworkCreatesAndAttaches(t *testing.T) {
	calls := linkNetworkDocker(t, "", "bridge", `{"bridge":{}}`, "")

	if err := EnsureAmbassadorNetwork(t.Context(), redisDatastore(t), "lollipop", "abc123"); err != nil {
		t.Fatalf("expected no error, got %s", err)
	}

	expected := []string{
		`network ls --quiet --filter name=^dokku\.redis\.lollipop\.ambassador\.network$`,
		strings.Join(AmbassadorNetworkCreateArgs(redisDatastore(t), "lollipop"), " "),
		"container inspect --format {{ .HostConfig.NetworkMode }} {{ json .NetworkSettings.Networks }} abc123",
		"network connect --alias dokku-redis-lollipop dokku.redis.lollipop.ambassador.network abc123",
	}
	if actual := linkNetworkCalls(t, calls); !slices.Equal(actual, expected) {
		t.Errorf("expected the calls %q, got %q", expected, actual)
	}
}

// Ensuring the network is repeated every time an ambassador is made, so one
// the service is already on is left as it is.
func TestEnsureAmbassadorNetworkIsSafeToRepeat(t *testing.T) {
	calls := linkNetworkDocker(t, "0123abcd", "bridge", `{"bridge":{},"dokku.redis.lollipop.ambassador.network":{}}`, "")

	if err := EnsureAmbassadorNetwork(t.Context(), redisDatastore(t), "lollipop", "abc123"); err != nil {
		t.Fatalf("expected no error, got %s", err)
	}

	for _, call := range linkNetworkCalls(t, calls) {
		if strings.HasPrefix(call, "network create") || strings.HasPrefix(call, "network connect") {
			t.Errorf("expected nothing to change, got %q", call)
		}
	}
}

// Removing the network takes the service off it first.
func TestRemoveAmbassadorNetwork(t *testing.T) {
	calls := linkNetworkDocker(t, "0123abcd", "", "", `{"abc123":{}}`)

	if err := RemoveAmbassadorNetwork(t.Context(), redisDatastore(t), "lollipop"); err != nil {
		t.Fatalf("expected no error, got %s", err)
	}

	expected := []string{
		`network ls --quiet --filter name=^dokku\.redis\.lollipop\.ambassador\.network$`,
		"network inspect --format {{ json .Containers }} dokku.redis.lollipop.ambassador.network",
		"network disconnect --force dokku.redis.lollipop.ambassador.network abc123",
		"network rm dokku.redis.lollipop.ambassador.network",
	}
	if actual := linkNetworkCalls(t, calls); !slices.Equal(actual, expected) {
		t.Errorf("expected the calls %q, got %q", expected, actual)
	}
}

// A network that is already gone is what removing it was for.
func TestRemoveAmbassadorNetworkThatIsGone(t *testing.T) {
	calls := linkNetworkDocker(t, "", "", "", "")

	if err := RemoveAmbassadorNetwork(t.Context(), redisDatastore(t), "lollipop"); err != nil {
		t.Fatalf("expected no error, got %s", err)
	}

	if actual := linkNetworkCalls(t, calls); len(actual) != 1 {
		t.Errorf("expected only the lookup, got %q", actual)
	}
}

// A host out of address pools is told how to give docker more, under a
// message that names the service the network is for.
func TestCreateAmbassadorNetworkExplainsExhaustedAddressPools(t *testing.T) {
	poolDocker(t, true, "true")

	err := CreateAmbassadorNetwork(t.Context(), redisDatastore(t), "lollipop")
	if !errors.Is(err, ErrAddressPoolsExhausted) {
		t.Fatalf("expected the address pools to be reported as exhausted, got %v", err)
	}

	for _, expected := range []string{
		"Unable to create network dokku.redis.lollipop.ambassador.network for the ambassador of service lollipop: docker has no address pool left to create it from",
		`"default-address-pools"`,
		LinkNetworksReadme,
	} {
		if !strings.Contains(err.Error(), expected) {
			t.Errorf("expected %q in:\n%s", expected, err)
		}
	}
}
