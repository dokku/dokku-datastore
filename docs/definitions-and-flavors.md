# Definitions and flavors

A definition is the compose file and image version a service runs from. Most datastores have one. This page matters when a datastore has several, because the definition decides where a service's data is mounted.

## Datastores split by major version

A datastore whose data format changes between major versions has a definition for each, such as `postgres-14` through `postgres-19`, `solr-7` and `solr-8`, and `documentdb-pg17` and `documentdb-pg18`.

They are not interchangeable. No Postgres major reads another's data, and Postgres 18 moved its data directory up one level, so a data directory mounted for one version looks empty to the other.

The version you name picks the definition:

```shell
# creates a service on the postgres-17 definition
dokku-datastore create postgres lollipop --image-version 17.8

# and on postgres-19, which is the newest
dokku-datastore create postgres lollipop --image-version 19.0
```

A service records its definition in a `DEFINITION` file beside its `IMAGE` and `IMAGE_VERSION`, and keeps it. A release that adds a newer definition does not move existing services onto it.

If a service names a definition the plugin no longer ships, commands that would run it refuse rather than placing it on another one. You can still inspect and destroy the service, and reinstalling a plugin that carries the definition makes it runnable again.

## Naming a definition

Pass `--definition` when an image's tags do not say which major version it is. `--image myorg/postgres --image-version custom-3` matches nothing in particular and so lands on the newest definition, which for a build of Postgres 17 is the wrong data directory.

```shell
# the postgres-17 definition, at the image and version it ships
dokku-datastore create postgres lollipop --definition postgres-17

# and postgres-17 with an image of your own, whatever its tags say
dokku-datastore create postgres lollipop --definition postgres-17 --image myorg/postgres --image-version custom-3
```

The definition supplies the image and version, and `--image` and `--image-version` are laid over them. A definition that belongs to another datastore is refused.

`info --definition` reports the one a service runs on:

```shell
dokku-datastore info postgres lollipop --definition
```

## Flavors

A flavor is a datastore on an image other than its own, with definitions of its own. That way it gets the right data directory and a version to fall back on, which an image `dokku-datastore` does not know cannot have. Postgres has three flavors:

| Definition | Image | Tags |
| --- | --- | --- |
| `postgres-pgvector-pg17` | `pgvector/pgvector` | `*-pg17` |
| `postgres-pgvector-pg18` | `pgvector/pgvector` | `*-pg18` |
| `postgres-pgvector-pg19` | `pgvector/pgvector` | `*-pg19` |
| `postgres-postgis-pg17` | `postgis/postgis` | `17-*` |
| `postgres-postgis-pg18` | `postgis/postgis` | `18-*` |
| `postgres-timescaledb-pg17` | `timescale/timescaledb` | `*-pg17` |
| `postgres-timescaledb-pg18` | `timescale/timescaledb` | `*-pg18` |

The image picks the flavor and the version picks the major within it:

```shell
# creates a service on the postgres-pgvector-pg17 definition
dokku-datastore create postgres lollipop --image pgvector/pgvector --image-version pg17

# and on postgres-pgvector-pg19, the newest pgvector, at the version it ships
dokku-datastore create postgres lollipop --image pgvector/pgvector
```

- A flavor is only used when its image or definition is named. `dokku-datastore create postgres lollipop` always runs the plain Postgres image.
- An image no definition ships runs on the datastore's own definitions. An image of your own built on a flavor can use that flavor's definition, with `--definition postgres-pgvector-pg17`.
- PostGIS publishes images for amd64 only, so its definitions do not run on an arm64 host.
- The TimescaleDB image is built on Alpine rather than Debian, so its postgres user is `70` rather than `999`.

## See also

- [Upgrading services](upgrading-services.md) - moving a service onto another definition
- [Versions and images](versions-and-images.md) - running an image no definition ships
- [Postgres](datastores/postgres.md) - TLS, encoding and grants
- [Writing definitions](writing-definitions.md) - what a definition contains
