# Clickhouse

Clickhouse is a column database for analytics. This page covers what its dumps hold and how they are restored.

## Creating and linking a service

```shell
dokku-datastore create clickhouse lollipop
dokku-datastore link clickhouse lollipop playground
```

The app is given its url in `CLICKHOUSE_URL`.

## Exporting and importing

```shell
dokku-datastore export clickhouse lollipop > lollipop.zip
dokku-datastore import clickhouse lollipop-2 < lollipop.zip
```

An export is a zip archive made with clickhouse's own `BACKUP`, holding the service's database with its tables, views and dictionaries. The database is stored under a fixed name, so it can be imported into any other service. Only archives written by `export` can be imported.

An import restores the archive beside the live database and swaps it in once that succeeds, so an archive that fails to restore leaves the data as it was.

The server only writes backups where its config allows. A config that allows nowhere is given a directory through `config.d/dokku-backups.xml` on the first export or import.

## Connecting without a terminal

`clickhouse client` reads all of its input before running anything when it has no terminal. Ask ssh for one with `-t` to get a prompt:

```shell
ssh -t dokku@dokku.me clickhouse:connect lollipop
```

## See also

- [Exporting and importing](../exporting-and-importing.md) - exporting every database
- [Databases and users](../databases-and-users.md) - more databases and users in one service
- [Connecting to services](../connecting-to-services.md) - clients on the host and elsewhere
