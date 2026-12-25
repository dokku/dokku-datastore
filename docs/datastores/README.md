# Datastores

What each datastore supports, and a page for those that behave differently enough to need one. The [guides](../README.md#guides) apply to all of them.

| Datastore | Type | `connect` | `export` and `import` | `certificate` |
| --- | --- | --- | --- | --- |
| [Artemis](artemis.md) | `artemis` | no | no | yes |
| [Cassandra](cassandra.md) | `cassandra` | yes | yes | yes |
| [Clickhouse](clickhouse.md) | `clickhouse` | yes | yes | no |
| CouchDB | `couchdb` | no | yes | no |
| [DocumentDB](documentdb.md) | `documentdb` | yes | yes | no |
| [ElasticMQ](elasticmq.md) | `elasticmq` | no | yes | no |
| Elasticsearch | `elasticsearch` | no | no | no |
| [Etcd](etcd.md) | `etcd` | no | yes | no |
| [Gel](gel.md) | `gel` | yes | yes | yes |
| [Graphite](graphite.md) | `graphite` | no | no | no |
| [Kafka](kafka.md) | `kafka` | no | yes | no |
| MariaDB | `mariadb` | yes | yes | no |
| Meilisearch | `meilisearch` | no | no | no |
| Memcached | `memcached` | yes | no | no |
| MongoDB | `mongo` | yes | yes | no |
| MySQL | `mysql` | yes | yes | no |
| NATS | `nats` | no | no | no |
| [Neo4j](neo4j.md) | `neo4j` | yes | yes | yes |
| OmniSci | `omnisci` | yes | no | no |
| [OpenSearch](opensearch.md) | `opensearch` | no | yes | no |
| [Postgres](postgres.md) | `postgres` | yes | yes | yes |
| Pushpin | `pushpin` | no | no | no |
| [Qdrant](qdrant.md) | `qdrant` | no | yes | no |
| [RabbitMQ](rabbitmq.md) | `rabbitmq` | no | no | yes |
| Redis | `redis` | yes | yes | no |
| RethinkDB | `rethinkdb` | no | no | no |
| [SeaweedFS](seaweedfs.md) | `seaweedfs` | no | yes | no |
| Solr | `solr` | no | no | no |
| Typesense | `typesense` | no | no | no |
| [Valkey](valkey.md) | `valkey` | yes | yes | no |
| [VerneMQ](vernemq.md) | `vernemq` | no | no | yes |

A datastore with no `export` cannot be cloned or backed up either. The [databases and users](../databases-and-users.md#what-each-datastore-supports) guide lists which hold more than one database or user, and [single container usage](../single-container-usage.md) shows how to share one service between apps.

## Certificates

A datastore with a `certificate` command creates each service with a self-signed certificate, and serves TLS with it. The certificate proves you are talking to your service, but no authority vouches for it, so a client needs a copy to verify the server with:

```shell
dokku-datastore invoke postgres certificate lollipop > server.crt
```

It names no host, so a client has to be told to check the certificate and not the hostname. It is made once and kept when the service is rebuilt or upgraded.

To use a certificate of your own, write it over `certs/server.crt` and `certs/server.key` in the service's directory as root, which keeps the owner and mode the server needs, then restart the service:

```shell
sudo tee /var/lib/dokku/services/postgres/lollipop/certs/server.crt < my.crt > /dev/null
sudo tee /var/lib/dokku/services/postgres/lollipop/certs/server.key < my.key > /dev/null
dokku-datastore restart postgres lollipop
```

## See also

- [Getting started](../getting-started.md) - creating a first service
- [Command reference](../command-reference.md) - the commands every datastore shares
- [Writing definitions](../writing-definitions.md) - adding a datastore
