# Databases and users

A service is created with one database and one user. You can add more, so that several apps share one container instead of each needing a service, and the memory, of its own. See [single container usage](single-container-usage.md) for when to share a service, and an example with two apps.

## Giving an app its own database

Create a database and a user in a service, then link an app to them:

```shell
dokku-datastore create-database postgres lollipop paintshop
dokku-datastore create-user postgres lollipop painter
dokku-datastore link postgres lollipop playground --database paintshop --user painter
```

The app's `DATABASE_URL` names both. List what a service holds, without the passwords, with `info`:

```shell
dokku-datastore info postgres lollipop --databases
dokku-datastore info postgres lollipop --users
```

> This separates apps for convenience, not security. Every user made in a service can use every database it holds, including ones made after it.

- An app that is already linked has to be unlinked and linked again to move to another database or user.
- `create-user` generates a password, or takes one after the user name.
- A name holds lowercase letters, digits and `_`, starts with a letter or `_`, and is at most 32 characters long. Seaweedfs databases are s3 buckets and follow [other rules](datastores/seaweedfs.md#buckets-and-users).

## Changing a user's password

`set-user-password` generates a new password, or takes one, and updates the url of every app linked as that user. Those apps are restarted unless `--no-restart` is given:

```shell
dokku-datastore set-user-password postgres lollipop painter
```

The password of the user the service was created with is [changed with `set`](passwords.md#changing-a-password).

## Removing a database or user

Both commands ask first unless `--force` is given, and refuse while an app is linked to what they remove:

```shell
dokku-datastore destroy-database postgres lollipop paintshop
dokku-datastore destroy-user postgres lollipop painter
```

The database and user a service was created with are only removed with the service.

## Using a database with other commands

`connect` takes `--database` and `--user`. `export`, `import` and `reset` take `--database`:

```shell
dokku-datastore connect postgres lollipop --database paintshop --user painter
dokku-datastore export postgres lollipop --database paintshop > paintshop.dump
dokku-datastore import postgres lollipop --database paintshop < paintshop.dump
dokku-datastore reset postgres lollipop --database paintshop
```

- A command that can only act on the whole service refuses the flag, as redis's `export` does.
- A backup holds only the service's own database unless you [ask for every one](backups.md#backing-up-every-database).
- A `clone` copies every database and user, and each user keeps its password.
- On couchdb, rabbitmq and rethinkdb, a `reset` of the service's own database empties every database an app could have made, but leaves the ones made with `create-database`.

## What each datastore supports

| Datastore | Databases | Users |
| --- | --- | --- |
| artemis, kafka, opensearch, vernemq | none | yes |
| cassandra | keyspaces, made with `create-database` | yes |
| clickhouse, couchdb, documentdb, mariadb, mongo, mysql, omnisci | made with `create-database` | yes |
| gel | branches, made with `create-database` | yes |
| postgres and every postgres flavor | made with `create-database` | yes |
| rabbitmq | vhosts, made with `create-database` | yes |
| redis, valkey | sixteen, numbered from 0 | yes |
| rethinkdb | made with `create-database` | no |
| seaweedfs | buckets, made with `create-database` | yes |
| solr | cores, made with `create-database` | no |

Datastores that are not listed have neither.

On redis and valkey there are no databases to make, so link by index with `--database 3`. The limit of sixteen is the server's default, and is used whatever the `databases` line of the service's own config says. A clickhouse url with the `http` scheme names no database, so `--database` changes the native url alone.

## What a user can do

No user made with `create-user` is a superuser, other than on documentdb:

| Datastore | Permissions |
| --- | --- |
| postgres | A member of the role `dokku_users`, which is granted what is in the `public` schema of every database. |
| mysql, mariadb | Every privilege on every database the service holds, but none on the server's own and no grant option. |
| mongo, couchdb, clickhouse, rabbitmq, omnisci | Every database the service holds. |
| redis, valkey | An acl user with the default user's permissions, kept in `users.acl` in the data volume. |
| opensearch | Read and write every index, but not manage templates, pipelines or snapshots. |
| kafka | Every topic and consumer group, but not the server or its accounts. |
| artemis | The `dokku_users` role, which can use every address and queue, but not manage the server or its accounts. |
| cassandra | Every permission on every keyspace the service holds, but not manage roles. |
| gel | Every permission but superuser, on every branch. |
| vernemq | Publish and subscribe to every topic. |
| seaweedfs | Read, write, list and tag objects in every bucket the service holds and set their acls, but not make or remove a bucket. |
| documentdb | Every database, and managing the server, the same as its `admin` account. It has no narrower role. |

## Reserved names

A service's database is named after the service, with hyphens replaced by underscores. Naming a service after a database the server keeps for itself would hand that database to your app, so `create` and `clone` refuse those names, in any case:

```shell
# refused, and lists every name mysql reserves
dokku-datastore create mysql mysql

# refused too, since its database would be information_schema
dokku-datastore create mysql information-schema
```

Some servers keep the starts of names for themselves too. DocumentDB cannot log in an account whose name starts with `citus`, `documentdb`, `internal_role` or `pg`, so both a user and a service with such a name are refused:

```shell
dokku-datastore create documentdb pgcache
```

Only databases a server uses for itself are reserved. A default database that works as a service's own, such as Postgres's `postgres` or clickhouse's `default`, is not. Every command but `create` and `clone` still works on a service that already has a reserved name.

## See also

- [Single container usage](single-container-usage.md) - running several apps on one service
- [Linking apps](linking-apps.md) - the variables a link sets
- [Exporting and importing](exporting-and-importing.md) - moving one database, or all of them
- [Cloning and resetting](cloning-and-resetting.md) - copying a service with its databases and users
