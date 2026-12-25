# Cassandra

Cassandra is a wide-column database. A service is a single server, whose keyspaces are its databases and whose roles are its users.

## Creating and linking a service

```shell
dokku-datastore create cassandra lollipop
dokku-datastore link cassandra lollipop playground
```

The app is given a `cassandra://` url with its credentials and keyspace in `CASSANDRA_URL`.

TLS is served on the same port as plain connections, for a client that turns ssl on in its driver. See [certificates](README.md#certificates).

## Accounts

The service's own account can create, use and drop every keyspace. It is not a superuser, so an app cannot read the server's accounts or manage roles.

The `cassandra` superuser is kept as the service's root account, with the root password. Change it with:

```shell
dokku-datastore set cassandra lollipop root-password <new-root-password>
```

## Connecting from another machine

Cassandra tells a driver the address of the container it runs in, which a client on another machine cannot reach. Have the driver stay on the address it connected to. Some only do that with their discovery of other hosts turned off, such as `DisableInitialHostLookup` in gocql.

## Exporting and importing

```shell
dokku-datastore export cassandra lollipop > data.dump
dokku-datastore import cassandra lollipop < data.dump
```

An export is a tar of a snapshot of every table in the keyspace, along with its schema, so each row keeps its write time and ttl. An import replaces everything in the keyspace, and builds indexes and materialized views again.

- A dump can be imported into the same release of cassandra or a newer one, not an older one.
- An import keeps a copy of the data while it runs, and puts it back on failure, so the host needs room for both.

## Configuring the server

The configuration is in the service's `config` directory. It is copied from the image without overwriting files already there, so your edits to `cassandra.yaml` are kept. Config options go to the jvm:

```shell
dokku-datastore create cassandra lollipop --config-options "-XX:+UseZGC"
```

The heap is the service memory, or half the memory limit, or 1024 megabytes with neither. Cassandra would otherwise take half of the host's memory.

## See also

- [Databases and users](../databases-and-users.md) - more keyspaces and roles
- [Datastore memory](../container-settings.md#datastore-memory) - sizing the heap
- [Exposing services](../exposing-services.md) - publishing the port
