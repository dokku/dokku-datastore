# Single container usage

A service is a single container. You can run one for each app, or link several apps to the same service, either all on its own database or each with a database and a user of its own. This page covers when to share a service and how to set it up. [Databases and users](databases-and-users.md) covers the commands in full.

## When to share a container

Every service has a container, and the memory that takes, of its own. Sharing one suits small apps on a small host. Use a service for each app when:

- One app must not be able to read another's data.
- The apps need different versions or settings.
- An upgrade or a restart for one app should not interrupt the others.
- One app is busy enough to slow the others down.

## Linking every app to the service's own database

Separate databases and users are optional. A service is created with a database and a user of its own, and an app linked without `--database` or `--user` is given those:

```shell
dokku-datastore create postgres lollipop
dokku-datastore link postgres lollipop playground
dokku-datastore link postgres lollipop workshop
```

Both apps are given the same url, with the same credentials, and work on the same data. This suits apps that are meant to share data, such as a site and its worker. Apps that are not can overwrite each other's data when they use the same names, such as two apps that each have a `users` table, so give those a database each.

## Giving each app its own database and user

Create one service, then a database and a user for each app, and link each app to its own:

```shell
dokku-datastore create postgres lollipop

# playground
dokku-datastore create-database postgres lollipop paintshop
dokku-datastore create-user postgres lollipop painter
dokku-datastore link postgres lollipop playground --database paintshop --user painter

# workshop
dokku-datastore create-database postgres lollipop gallery
dokku-datastore create-user postgres lollipop curator
dokku-datastore link postgres lollipop workshop --database gallery --user curator
```

Both apps connect to the same container, each with a url of its own in `DATABASE_URL`:

```text
# playground
postgres://painter:SOME_PASSWORD@dokku-postgres-lollipop:5432/paintshop

# workshop
postgres://curator:SOME_PASSWORD@dokku-postgres-lollipop:5432/gallery
```

Check what the service holds, and which apps are linked to it:

```shell
dokku-datastore info postgres lollipop --databases
dokku-datastore info postgres lollipop --users
dokku-datastore links postgres lollipop
```

## Datastores that work differently

The steps above work the same way on cassandra, clickhouse, couchdb, documentdb, gel, mariadb, mongo, mysql, omnisci, rabbitmq and seaweedfs as they do on Postgres. The datastores below support only part of them, or none. The [support table](databases-and-users.md#what-each-datastore-supports) lists each one.

### Numbered databases

Redis and valkey have sixteen databases, numbered from 0, so there are none to create. Link each app to a number of its own. An app linked without `--database` uses database 0:

```shell
dokku-datastore create-user redis lollipop painter
dokku-datastore link redis lollipop playground --database 1 --user painter

dokku-datastore create-user redis lollipop curator
dokku-datastore link redis lollipop workshop --database 2 --user curator
```

### Databases only

Rethinkdb and solr have no users to create. Leave out `--user`:

```shell
dokku-datastore create-database rethinkdb lollipop paintshop
dokku-datastore link rethinkdb lollipop playground --database paintshop
```

### Users only

Artemis, kafka, opensearch and vernemq have no databases. Each app can have a login of its own, but they all work on the same data, so have each app use different names for its topics, queues or indexes:

```shell
dokku-datastore create-user kafka lollipop painter
dokku-datastore link kafka lollipop playground --user painter
```

### Neither databases nor users

Elasticmq, elasticsearch, etcd, graphite, meilisearch, memcached, nats, neo4j, pushpin, qdrant and typesense have neither databases nor users to give an app. Every app linked to one service is given the same url and shares everything in it, so create a service for each app that needs to be kept apart.

## What the apps share

> Separate databases and users keep apps out of each other's way, not secure from each other. Every user made in a service can use every database it holds.

| Shared | What it means |
| --- | --- |
| Version | An [upgrade](upgrading-services.md) moves every app at once. |
| Memory | The [memory limit](container-settings.md) is for the whole container, so one app can use up what the others need. |
| Restarts | A `stop`, a `restart` or a setting that needs one interrupts every app. |
| Resets | `reset` empties the service's own database, or the one `--database` names. On redis, valkey and the datastores with only users, it deletes every app's data. |
| Backups | A backup holds only the service's own database unless you [ask for every one](backups.md#backing-up-every-database). On redis, valkey, kafka and opensearch, it holds every app's data. Artemis, omnisci, rabbitmq, rethinkdb, solr and vernemq cannot be backed up. |
| Clones | A [clone](cloning-and-resetting.md#cloning-a-service) copies every app's database and user. |

## See also

- [Databases and users](databases-and-users.md) - every command, what each datastore supports, and what a user can do
- [Linking apps](linking-apps.md) - the variables a link sets
- [Datastores](datastores/README.md) - notes for each datastore
