# DocumentDB

DocumentDB is an open source document database, built on Postgres, that speaks the MongoDB protocol. It is run from `ghcr.io/documentdb/documentdb/documentdb-local`.

## Creating and linking a service

```shell
dokku-datastore create documentdb lollipop
dokku-datastore link documentdb lollipop playground
```

The app is given a `mongodb://` url in `DOCUMENTDB_URL`, which any MongoDB driver reads. The service listens on port 10260, and its Postgres is only reachable inside the container.

The image is built on one Postgres major, so there is a [definition](../definitions-and-flavors.md) for each. A new service uses `documentdb-pg18` unless you name another:

```shell
# on the postgres 17 image, whose tags are written pg17-<version>
dokku-datastore create documentdb lollipop --image-version pg17-1.2.0
```

`DOCUMENTDB_USAGE_TELEMETRY=false` is set on every service, since the image otherwise reports its use.

## Encrypting connections

Plain and TLS connections are accepted on the same port, and the url does not ask for TLS. An app that wants it adds `tls=true` and `tlsAllowInvalidCertificates=true` to the url. The second is needed because the server presents a self-signed certificate it makes itself:

```shell
dokku-datastore link documentdb lollipop playground --querystring "tls=true&tlsAllowInvalidCertificates=true"
```

## Accounts and databases

DocumentDB has no role that reaches only some databases. A service has an `admin` account and one named after the service, and every user you add can read and write every database and manage the server, the same as `admin`.

- A database is made the first time it is written to, so `create-database` only records its name.
- An account name cannot start with `citus`, `documentdb`, `internal_role` or `pg`. See [reserved names](../databases-and-users.md#reserved-names).

## Exporting and importing

```shell
dokku-datastore export documentdb lollipop > data.dump
dokku-datastore import documentdb lollipop < data.dump
```

The dump is made with `mongodump` and loaded with `mongorestore`. The DocumentDB image has neither, so they run in the image the mongo definition ships. Both take `--all-databases` and extra arguments. A dump holds no accounts.

## Upgrading to Postgres 18

```shell
dokku-datastore upgrade documentdb lollipop --definition documentdb-pg18 --restart-apps
```

Every database is exported and imported into an empty cluster. The service's accounts, users and databases are made again first, with the passwords they had. See [how data is migrated](../upgrading-services.md#how-data-is-migrated).

## See also

- [Databases and users](../databases-and-users.md) - adding databases and users
- [Upgrading services](../upgrading-services.md) - what an upgrade across a major does
- [Exporting and importing](../exporting-and-importing.md) - passing arguments to `mongodump`
