# Gel

Gel, formerly EdgeDB, is a graph-relational database built on Postgres. It is run from `geldata/gel`.

## Creating and linking a service

Gel's clients look for their url in `GEL_DSN`, while a link sets `GEL_URL` by default, so name the variable:

```shell
dokku-datastore create gel lollipop
dokku-datastore link gel lollipop playground --env-var GEL_DSN
```

The binary protocol and the http api are both served on port 5656. No major reads another's data directory, so definitions are split by major. `gel-7` is the only one so far.

## Encrypted connections

Gel only accepts encrypted connections. Its clients check the hostname by default, and the service's self-signed [certificate](README.md#certificates) names none, so the url carries `tls_security=insecure`. That encrypts the connection without checking who is on the other end.

To verify the server, give the client the certificate, and set `tls_security=no_host_verification` and `tls_ca_file` in place of that:

```shell
dokku-datastore invoke gel certificate lollipop > server.crt
```

## Branches and users

A database is a gel branch. A service starts with one named after it, which is where a client that names none lands, and `create-database` makes an empty one.

The service's own account is `admin`, a superuser. A user made with `create-user` has every other permission on every branch, so it can change schema and data but not manage roles or the server.

## Exporting and importing

```shell
dokku-datastore export gel lollipop > data.dump
dokku-datastore import gel lollipop < data.dump
```

An export is what `gel dump` makes of the branch, its schema and its data. An import restores it into a separate branch and swaps that in once it is whole, so a dump that cannot be restored changes nothing. Apps connected to the branch are disconnected at the swap.

With `--all-databases`, an export is a tar with a dump of each branch, and no roles, since those carry password hashes. An import restores every branch before replacing any, and leaves branches the archive does not hold alone.

## See also

- [Databases and users](../databases-and-users.md) - adding branches and users
- [Linking apps](../linking-apps.md#choosing-the-variable) - what `--env-var` does
- [Cloning and resetting](../cloning-and-resetting.md) - emptying a branch
