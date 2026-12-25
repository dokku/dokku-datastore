# Connecting to services

This page covers reaching a service yourself, rather than from a linked app: with the datastore's own client on the host, over ssh, or from another machine.

## Connecting with the datastore's client

`connect` runs the datastore's client in a container, already logged in, so you do not need one installed or the password at hand:

```shell
dokku-datastore connect postgres lollipop
```

Pass `--database` and `--user` for a [database or user](databases-and-users.md) you made in the service:

```shell
dokku-datastore connect postgres lollipop --database paintshop --user painter
```

Some datastores have no `connect`, such as elasticmq and etcd, because their images ship no interactive client.

## Connecting over ssh

Dokku accepts commands over ssh. ssh only allocates a terminal when asked with `-t`, and without one the client shows no prompt, which can look like a session that has hung.

```shell
# an interactive session, with a prompt
ssh -t dokku@dokku.me mysql:connect lollipop

# statements piped in, each result printed as it runs
echo 'SHOW TABLES;' | ssh dokku@dokku.me mysql:connect lollipop
```

Without a terminal, most clients answer each statement as it is sent. `clickhouse client` and neo4j's `cypher-shell` read all of their input before running anything.

## Connecting from outside the host

`info --dsn` reports the url a linked app is given. It names the service's container, which nothing outside the host's Docker networks can reach. For a client elsewhere, [expose the service](exposing-services.md) and use `--exposed-dsn`, which holds a public host and the exposed port instead:

```shell
dokku-datastore expose postgres lollipop
pgcli "$(ssh dokku@dokku.me postgres:info lollipop --exposed-dsn)"
```

The host is the first of these that is set:

1. The service's `expose-host` property, a hostname or an IP address without brackets.
2. The first global domain, as set with `dokku domains:set-global`.

```shell
# clients reach the server by a name other than its global domain
dokku-datastore set postgres lollipop expose-host db.example.com
dokku-datastore info postgres lollipop --exposed-dsn

# back to the global domain
dokku-datastore set postgres lollipop expose-host
```

- The dsn carries the service's credentials, so treat it as a secret.
- It is empty when neither gives a host, or the service is not exposed.
- The address a port is published on is never used, since it is not necessarily where a client connects.
- `expose-host` changes what is reported, not where ports are published. Kafka also hands the host to its clients, so an exposed [kafka](datastores/kafka.md) service has to be reexposed after it changes.

Check whether the connection is encrypted before you send credentials over a network you do not control. The [datastores](datastores/README.md#certificates) that serve TLS with a certificate of their own are listed there.

## See also

- [Exposing services](exposing-services.md) - publishing ports, and limiting who can reach them
- [Linking apps](linking-apps.md) - connecting a Dokku app
- [Passwords](passwords.md) - changing the credentials in the url
