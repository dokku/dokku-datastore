# Exposing services

A service can only be reached from the Dokku host's Docker networks until you expose it. Expose one when a client that is not a linked app needs it, such as a database tool on your laptop.

## Exposing a service

`expose` publishes a service's ports on the host, on the ports you give or on random ones:

```shell
dokku-datastore expose redis lollipop 6380
dokku-datastore info redis lollipop --exposed-ports
```

Without an address a port is published on every interface, so anything that can reach the host can reach the service. Give an address to publish it on one interface alone:

```shell
dokku-datastore unexpose redis lollipop
dokku-datastore expose redis lollipop 127.0.0.1:6380
```

- A service stays exposed on the same ports when it is stopped and started.
- You can give fewer ports than the datastore has, in the order its definition lists them, and the rest are left unexposed. More than it has is refused.
- A port Docker could not publish, such as one out of range or on a hostname, is refused before anything changes.
- A port the definition declares as udp, such as graphite's statsd port, is published over udp. `info --exposed-ports` reports each port as `container->host`, without the protocol.

## How the ambassador works

An exposed service's ports are published by a second container, the ambassador, which forwards every connection to the service. Docker cannot change the ports of a container that already exists, so publishing them on the service itself would mean making its container again.

The ambassador holds nothing of its own. It is replaced whenever it is not running, fronts an old container or cannot reach the service, which drops connections through the exposed ports but leaves the service running. If an exposed port stops answering, `start` or `reexpose` puts it right:

```shell
dokku-datastore reexpose redis lollipop
```

The ambassador reaches the service by container name, over the service's `initial-network`. A service on Docker's default bridge, which has no names to look up, shares a network with its ambassador alone, such as `dokku.redis.lollipop.ambassador.network`. That way the port keeps working after a reboot, when Docker may give the service another address.

`unexpose` and `destroy` remove that network. It takes a subnet from Docker's address pools, so a host with many exposed services can [run out](link-networks.md#running-out-of-address-pools).

## Exposing a service without an ambassador

The ambassador adds latency to every request. Set `expose-mode` to `direct` to publish the ports on the service's own container instead:

```shell
dokku-datastore set redis lollipop expose-mode direct
dokku-datastore reexpose redis lollipop
```

The tradeoff is that the container is made again whenever what it publishes changes. For a running service, `expose`, `unexpose` and `reexpose` ask before stopping and starting it, unless `--force` is given. A `port-source-range` cannot be combined with this mode.

## Limiting where and to whom a service is exposed

Two properties limit an exposed service without naming an address in every port:

| Property | What it limits |
| --- | --- |
| `port-bind-address` | The address that ports without one of their own are published on, as an IPv4 or IPv6 address without brackets. |
| `port-source-range` | The only client addresses the ports accept, as one IP address or CIDR. |

```shell
# only clients on the private network, on the private interface
dokku-datastore set redis lollipop port-bind-address 10.0.0.5
dokku-datastore set redis lollipop port-source-range 10.0.0.0/8
dokku-datastore reexpose redis lollipop

# every client again, reexposing in the same step
dokku-datastore set --allow-restart redis lollipop port-source-range
```

`reexpose` applies a change without restarting the service. A `start`, `restart` or `upgrade` does too. `unexpose` leaves both set.

The ambassador enforces the range with socat, which has limits:

- Only one range can be given. Networks that do not share a prefix need a host firewall, such as rules in Docker's `DOCKER-USER` chain.
- The address checked is the one the connection reaches the ambassador from. A connection to `127.0.0.1` on the Dokku host arrives from the Docker network's gateway, such as `172.17.0.1`, and is refused by a range that leaves the gateway out. So is an IPv6 connection to an ambassador without IPv6.
- An IPv6 range makes the ambassador listen on IPv6 alone, so on a network without IPv6 it refuses every connection.

## Choosing the ambassador image

The ambassador is made from `dokku/ambassador:0.8.4`. Name another image if yours has to come from a private registry:

```shell
# every ambassador from now on
dokku-datastore set --global redis ambassador-image dokku/ambassador:0.8.4
dokku-datastore reexpose redis lollipop

# one service, this once
dokku-datastore reexpose redis lollipop --ambassador-image dokku/ambassador:0.8.4
```

- `--ambassador-image` is taken by `expose`, `reexpose`, `start`, `restart`, `upgrade` and `set`, and wins over the global property.
- The image has to name a tag or digest.
- Another image reaches an exposed service on its next `start`, `restart`, `upgrade` or `reexpose`. Setting the global property does not reexpose every service on its own.
- `0.8.4` or newer is needed for a udp port.

## See also

- [Connecting to services](connecting-to-services.md) - the url a client outside the host connects with
- [Link networks](link-networks.md) - how apps reach a service without exposing it
- [Service settings](service-settings.md) - what `--allow-restart` does
