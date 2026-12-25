# Container settings

These settings control how Docker runs a service's container: how much it logs, when it is restarted, what labels it carries and how much memory it has.

Each can be given at `create`, `clone` and `upgrade` as well as changed later. A clone that is not passed one takes its source's. Unless a section says otherwise, a change reaches a running service after a `stop` and a `start`, as [when a change takes effect](service-settings.md#when-a-change-takes-effect) explains.

## Log retention

Set how large a container's log may grow, or where it is sent. Docker's default `json-file` driver has no limit, so an uncapped log grows until the host runs out of disk.

A service follows the limit Dokku applies to its own app containers, which is `10m` unless you change it:

```shell
dokku logs:set --global max-size 20m
```

A service can have settings of its own. `log-driver` is the Docker logging driver, and `log-opt` is a comma-separated list of the options that driver takes:

```shell
# a service that logs more than the rest
dokku-datastore set redis lollipop log-opt max-size=100m,max-file=3

# or one whose log belongs somewhere other than a file on this host
dokku-datastore set redis lollipop log-driver journald
```

- An option you name is passed to Docker as it stands. Only an option you did not name is inherited.
- The inherited limit is held back from a driver that has no `max-size` option, since Docker refuses to make a container with an option its driver does not understand.
- `log-opt max-size=unlimited` asks for no limit. It stops Dokku's limit being applied, but a Docker daemon configured with log options of its own still applies them.
- `info` reports what was set, not what was inherited.

## Restart policy

A service's container is made with the restart policy `always`, which suits a datastore an app depends on. Name another when you want a stopped container to stay down:

```shell
# docker leaves the container down once it is stopped on purpose
dokku-datastore set redis lollipop restart-policy unless-stopped

# and back to always
dokku-datastore set redis lollipop restart-policy
```

At `create`, `clone` and `upgrade` the flag is `--restart`:

```shell
dokku-datastore create redis lollipop --restart on-failure:5
```

- The values are Docker's own: `no`, `always`, `unless-stopped`, `on-failure` and `on-failure:<max-retries>`. Anything else is refused.
- The ambassador of an exposed service takes the same policy as the service.
- `info` reports an empty value when nothing was set, which means `always`.

## Labels

Add Docker labels so that a tool that discovers containers by label, such as Traefik or a Prometheus scrape config, can find a service. Docker cannot add a label to a container that already exists, so `dokku-datastore` records them and puts them on every container the service is given from then on.

```shell
# one or several at once, and a value may hold commas and spaces
dokku-datastore label redis lollipop traefik.enable=true "traefik.http.routers.lollipop.middlewares=auth,compress"

# a key the service already has is given the new value
dokku-datastore label redis lollipop traefik.enable=false

# taken away again by key, or all at once
dokku-datastore unlabel redis lollipop traefik.enable
dokku-datastore unlabel --all redis lollipop
```

At `create`, `clone` and `upgrade`, repeat `--label` for each one:

```shell
dokku-datastore create redis lollipop --label traefik.enable=true --label com.example.team=data
```

- Labels have commands of their own rather than a `set` key, since a label's value is often a comma-separated list itself.
- The key `dokku`, and keys starting with `dokku.` or `com.dokku.`, are refused. Dokku finds its containers by them.
- `clone --label ""` gives the clone no labels. A label given to `upgrade` replaces every label the service has.
- The ambassador of an exposed service is not given the labels, so that a tool finds the service once.
- `info --labels` reports them as a json object, sorted by key.

## Readiness wait timeout

After `create`, `clone`, `start`, `restart`, `upgrade` and `expose`, and before an app that uses it is deployed, a service is waited on until it answers on its port. Raise the timeout when a slow host, or an image that does a lot on its first boot, makes `create` fail with `ERROR: unable to connect`.

```shell
# wait up to two minutes for the service to answer
dokku-datastore set redis lollipop wait-timeout 120

# and back to the default
dokku-datastore set redis lollipop wait-timeout
```

The first of these that is set is used:

1. The service's `wait-timeout`, or `--wait-timeout` at `create`, `clone` and `upgrade`.
2. The global `wait-timeout` property, for a host that is slow for every service.
3. The timeout the datastore's definition declares.
4. The probe's own default of 30 seconds.

The value is a whole number of seconds greater than zero. A change applies the next time the service is waited on, with no stop and start.

## Container memory limit

Limit the memory a service's container may use, in megabytes. `0` means no limit, which is the default.

```shell
dokku-datastore upgrade redis lollipop --memory 512

# the same, without an upgrade, making the container again if the limit changed
dokku-datastore set --allow-restart redis lollipop memory 512
```

An `upgrade` that is not passed `--memory` keeps the limit the service has. `info --memory` reports it.

## Datastore memory

Tell the datastore itself how much memory to use, in megabytes. This is separate from the container limit: Docker kills the container of a datastore that grows past its limit, while a datastore told its own size stays within it.

```shell
dokku-datastore create memcached lollipop --service-memory 256

# redis and valkey take the new value while they run
dokku-datastore set redis lollipop service-memory 512

# the rest read it when they start, so the container is made again
dokku-datastore set --allow-restart memcached lollipop service-memory 512
```

| Datastore | What it sets | Without one |
| --- | --- | --- |
| memcached | the cache size | a new service is created with 64 |
| redis, valkey | `maxmemory` | whatever `redis.conf` or `valkey.conf` says |
| elasticsearch, opensearch | the heap | sized from the memory limit, or 512 megabytes without one |
| kafka, artemis | the heap | half the memory limit, or 512 megabytes without one |
| cassandra | the heap | half the memory limit, or 1024 megabytes without one |
| neo4j | the heap | neo4j sizes its heap and page cache itself |
| vernemq | leveldb's memory | leveldb's default share of the host's memory |

Any other datastore refuses the setting.

- When both limits are set, keep the service memory below the container's.
- A memcached container has no memory limit unless `--memory` is passed.
- On redis and valkey, the service memory wins over a `maxmemory` line in the config file. Clearing it on a running service goes back to that line. A `--maxmemory` in the config options wins over both whenever the container starts, so set one or the other.

## See also

- [Service settings](service-settings.md) - how `set` works and when a change reaches a service
- [Volumes and mounts](volumes-and-mounts.md) - what is mounted into the container
- [Writing definitions](writing-definitions.md) - how a datastore declares its timeout and memory setting
