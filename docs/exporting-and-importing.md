# Exporting and importing

`export` writes a dump of a service's data and `import` loads one back. Use them to move data between services or hosts, or to take a copy by hand. For copies on a schedule, use [backups](backups.md).

## Exporting and importing data

`export` writes to stdout and `import` reads stdin:

```shell
dokku-datastore export postgres lollipop > data.dump
dokku-datastore import postgres lollipop < data.dump
```

> An import replaces the data in the service. Take an export first if you may want it back.

The dump is in the datastore's own format, so it can only be imported into the same kind of datastore. The page for each [datastore](datastores/README.md) says what its dump holds. Artemis and vernemq, among others, have no export or import.

## Using a file on the Dokku host

Over ssh, a redirection inside the quoted command does not work. Dokku splits the command into words without a shell, so the `<` and the path arrive as arguments. Redirect on your own machine, or use `--file` for a file on the Dokku host:

```shell
# a dump on this machine
ssh dokku@dokku.me postgres:import lollipop < data.dump
ssh dokku@dokku.me postgres:export lollipop > data.dump

# a dump on the dokku host
dokku-datastore import postgres lollipop --file /var/lib/dokku/data/storage/data.dump
dokku-datastore export postgres lollipop --file /var/lib/dokku/data/storage/data.dump

# replacing a dump already at that path
dokku-datastore export postgres lollipop --file /var/lib/dokku/data/storage/data.dump --force
```

- `import --file` needs a regular file.
- `export --file` needs a directory the dokku user can write to, which is checked before the export starts.
- An existing file is only replaced once the export succeeds, so a failed one leaves the previous dump in place.
- The file is readable by the dokku user and group only.

An export through a terminal, as with `ssh -t`, comes back unchanged. `export` turns off the terminal's output processing, which would otherwise add a carriage return before every newline.

## Exporting every database

`export` dumps the database named after the service. An app can make others on the same server, as Prisma does, and they are left out. Use `--all-databases` to include them:

```shell
dokku-datastore export postgres lollipop --all-databases > all.dump
dokku-datastore import postgres lollipop --all-databases < all.dump
```

Import such a dump with `--all-databases` too, since `import` does not tell the two kinds apart. Each database in the dump is replaced under the name it was exported from, and a database the dump does not hold is left alone.

| Datastore | What the dump holds |
| --- | --- |
| cassandra | Every keyspace. |
| clickhouse | Every database but its own, leaving out `default` when it holds no tables. |
| couchdb | Every database whose name does not start with `_`. |
| documentdb | Every database but `admin`, `config` and `local`. Accounts are left out. |
| gel | Every branch. Roles are left out. |
| mongo | Every database. `admin`, `config` and `local` are left out when it is loaded. |
| mysql, mariadb | Every database but `mysql`, `sys`, `information_schema` and `performance_schema`. |
| postgres | Every database but the templates, and `postgres` unless it is the service's own. It is plain sql, and [holds the roles as well](datastores/postgres.md#owners-and-grants). |
| seaweedfs | Every bucket, including ones an app made. Users are left out. |

- Clickhouse and gel restore every database beside the live ones before swapping any in, so an archive that fails to restore changes nothing.
- Redis and valkey always dump every database, neo4j holds a single one, and opensearch, kafka, qdrant, elasticmq and etcd have none, so they refuse the flag.
- A `clone` made on its own copies the service's database and the ones made with `create-database`, not ones an app made.

To move one database out of several, use [`--database`](databases-and-users.md#using-a-database-with-other-commands), which cannot be combined with `--all-databases`.

## Passing extra arguments

Whatever follows `--` is passed to the datastore's own dump or load tool, after its usual arguments. Reach for it when the defaults do not suit your data, such as a MySQL table with binary columns:

```shell
# a dump with binary columns written as hex
dokku-datastore export mysql lollipop -- --hex-blob > data.dump

# a dump with rows larger than the client allows by default
dokku-datastore import mysql lollipop --file /var/lib/dokku/data/storage/data.dump -- --max-allowed-packet=1G
```

Backups and clones run without you there to type them, so a service can keep arguments of its own:

```shell
dokku-datastore set mysql lollipop export-args -- "--hex-blob --routines"
dokku-datastore set mysql lollipop import-args -- "--max-allowed-packet=1G"

# back to the datastore's own arguments
dokku-datastore set mysql lollipop export-args
```

- Every export uses `export-args`, including the ones `backup` and `clone` make, and every import uses `import-args`.
- Arguments after `--` replace the property for that run rather than adding to it.
- The value is split the way a shell would, so quote an argument with a space in it. A variable or command substitution is refused rather than expanded.
- MySQL, MariaDB, Postgres, mongo and documentdb take extra arguments. The rest use scripts that would ignore them, so they refuse.
- With `--all-databases`, Postgres loads with `psql` rather than `pg_restore`, so `import-args` go to `psql`. An `export-args` that sets a format, such as `-Fc`, leaves a dump of every database that cannot be loaded.

## See also

- [Backups](backups.md) - shipping an export to s3
- [Dokku backups](dokku-backups.md) - backing up a service with its settings and links
- [Cloning and resetting](cloning-and-resetting.md) - copying a service on the same host
- [Datastores](datastores/README.md) - what each datastore's dump holds
