# Cloning and resetting

`clone` makes a new service from an existing one, for trying something out on a copy. `reset` empties a service, for starting over without unlinking its apps.

## Cloning a service

A clone starts with its source's settings and data. Creating a service and importing a dump gets you the data alone, on default settings.

```shell
# the same settings as lollipop
dokku-datastore clone redis lollipop lollipop-2

# the same settings, except these two
dokku-datastore clone redis lollipop lollipop-3 --restart no --custom-env ""

# the same settings, on another image version
dokku-datastore clone redis lollipop lollipop-4 --image-version 8.8.0
```

A flag overrides that one setting, and an empty value clears it. The exceptions are `--image` and `--image-version`, where an empty value keeps the source's, since a service always runs an image.

### What is copied

| Copied | Not copied |
| --- | --- |
| The image, version, definition and backend | The password, which is generated unless `--password` or `--root-password` is given |
| The data, and every database and user made in the source, with the users' passwords | App links |
| Config options, custom env, memory, service memory, shm size and enabled plugins | Exposed ports, `port-bind-address`, `port-source-range` and `expose-host` |
| Networks, log settings, restart policy, labels, mounts and volume targets | Backup credentials, encryption, schedules and object name |
| Backup keyserver, mailto, storage class, timestamp and every-database settings, and export and import arguments | |

The settings that are not copied would clash with the source or act on its behalf. An exposed port is already taken on the host, and a copied schedule and object name would have the clone's backups replace the source's.

### Clones that are refused

- An image or version that would run on another definition than the source's, such as another major version. The data would be mounted where that definition does not look for it. [Upgrade](upgrading-services.md) the source first, then clone it.
- An `--image` of your own with no `--image-version`.
- A datastore with no export or import, such as artemis or vernemq.

## Resetting a service

`reset` deletes all of a service's data and leaves it as empty as a new one. Destroying and creating the service instead would mean unlinking every app first, and giving each new credentials afterwards.

```shell
# asks for the service name first
dokku-datastore reset postgres lollipop

# without asking
dokku-datastore reset postgres lollipop --force
```

The service, its credentials and its links are kept. Connections that apps hold open may be closed. Pass `--database` to reset one [database](databases-and-users.md) you made in the service.

### What each datastore deletes

| Datastore | What happens |
| --- | --- |
| artemis | Deletes every address an app made, with its queues and messages, and empties the ones its configuration declares. Users are kept. |
| cassandra | Drops everything in the keyspace, and the snapshots cassandra takes of what it drops. The keyspace and its grants are kept. |
| clickhouse | Drops the database and creates it again as it was declared. |
| couchdb | Deletes every database whose name does not start with `_`, and creates the service's again. |
| documentdb | Drops the database. Every account is kept. |
| elasticmq | Deletes every queue. The ones its configuration declares are made again, empty. |
| elasticsearch | Deletes every data stream and index whose name does not start with `.`. Templates, ingest pipelines and lifecycle policies are kept. |
| etcd | Deletes every key, revokes every lease and compacts the history. The root account is kept. |
| gel | Empties the branch of its schema and data. Every account is kept. |
| graphite | Deletes every metric. Grafana's dashboards and accounts are kept. |
| kafka | Deletes every topic except its own. Users are kept. |
| meilisearch, typesense | Deletes every index, or every collection and alias. Api keys are kept. |
| mongo | Drops the database. The service account is kept. |
| mysql, mariadb | Drops the database and creates it again with the same character set and collation. Grants are kept. |
| neo4j | Removes the database's store, including indexes and constraints. Every account is kept. |
| omnisci | Drops every view and table in the database. |
| opensearch | As elasticsearch, and also keeps the `top_queries-` and `security-auditlog-` indices the server writes. |
| postgres | Drops the database and creates it again with the same owner, encoding, locale and extensions. See [below](#postgres). |
| qdrant | Deletes every collection, alias and snapshot. The api key is kept. |
| rabbitmq | Deletes every vhost with its queues, and creates the service's again. Accounts are kept. |
| redis, valkey, memcached | Flushes every key. |
| rethinkdb | Drops every table in every database but its own. |
| seaweedfs | Deletes every object in the bucket. The bucket and users are kept. |
| solr | Deletes its core's index. The configuration a deploy copied into it is kept. |
| vernemq | Deletes every retained message, offline message, session and subscription. Accounts are kept. |

Elasticmq, graphite, neo4j, solr and vernemq are stopped while this happens. Nats and pushpin keep no data, so `reset` reports that it is not implemented for them.

### Postgres

Extensions are created again at the image's default version, in the `public` schema. Settings made with `ALTER DATABASE`, and grants on the database itself, are not kept.

## See also

- [Exporting and importing](exporting-and-importing.md) - copying data into a service that already exists
- [Backups](backups.md) - taking a copy before a reset
- [Databases and users](databases-and-users.md) - resetting one database of several
