# Postgres

Postgres has a definition for each major version, and [flavors](../definitions-and-flavors.md#flavors) for pgvector, PostGIS and TimescaleDB. This page covers encryption, database encoding, and what a dump keeps.

## Creating and linking a service

```shell
dokku-datastore create postgres lollipop
dokku-datastore link postgres lollipop playground
```

The app is given its url in `DATABASE_URL`.

## Encrypting connections

Every service encrypts a connection whose client asks for it. Nothing requires it, so a client that matters should refuse an unencrypted one and check who it is talking to. Save the service's [certificate](README.md#certificates) and verify against it:

```shell
dokku-datastore invoke postgres certificate lollipop > server.crt
psql "postgres://postgres:<password>@db.example.com:5432/lollipop?sslmode=verify-ca&sslrootcert=server.crt"
```

Use `verify-ca` rather than `verify-full`, which also checks the hostname and so fails, since the certificate names none.

## Choosing the encoding and locale

A database's encoding and locale are fixed when the service first starts. Choose them through `POSTGRES_INITDB_ARGS`, such as for an application that requires the `C` collation:

```shell
dokku-datastore create postgres lollipop --custom-env "POSTGRES_INITDB_ARGS=--encoding=UTF8 --locale=C"
```

Name the encoding along with the locale. `LC_ALL=C` alone gives a database in `SQL_ASCII`.

Changing the custom env of an existing service leaves its database as it was. To move one to another encoding or locale, create a service with the new ones and import an export into it.

## Owners and grants

A dump names the role that owns each object and the roles granted it, and an import restores both when the service has every role the dump names.

When it lacks any, as for a dump from another server, the import names the missing roles, gives everything to `postgres` and leaves the grants out. `clone` and `dokku backup:import` make users made with `create-user` again first, but not a role you made by hand.

To carry the roles across as well, export every database:

```shell
# the roles, and what they own, carried to another service
dokku-datastore export postgres lollipop --all-databases > all.dump
dokku-datastore import postgres popsicle --all-databases < all.dump
```

- Roles the service lacks are made with the passwords they had. One it already has is left alone, and `postgres` is never in the dump.
- `dokku-datastore` does not record a role made this way, so `link --user` does not find it and `create-user` refuses its name.

> A dump of every database holds password hashes. Keep it as safe as the service itself.

To leave owners and grants out on purpose:

```shell
dokku-datastore import postgres lollipop -- -O -x < lollipop.dump
```

An import of a single database keeps the dump in a temporary file in the service's container, which takes as much free disk as the dump does. When you load a dump by hand on a server without its roles, use `pg_restore -O -x`.

## TimescaleDB

An import into a TimescaleDB service stops the extension's background workers with `timescaledb_pre_restore()`, and starts them again with `timescaledb_post_restore()`, even when the restore fails. Left running, they can write to the extension's catalog while it is being replaced, which makes the restore fail now and then.

TimescaleDB only restores a dump into the version of the extension that made it, which can [block an upgrade](../upgrading-services.md#when-the-new-image-cannot-hold-the-data).

## See also

- [Definitions and flavors](../definitions-and-flavors.md) - choosing a major version or flavor
- [Upgrading services](../upgrading-services.md) - moving to a new major
- [Exporting and importing](../exporting-and-importing.md) - passing arguments to `pg_dump` and `pg_restore`
- [Linking apps](../linking-apps.md#jdbc-urls) - JDBC urls for Java apps
