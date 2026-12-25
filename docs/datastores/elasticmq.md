# ElasticMQ

ElasticMQ is a message queue that speaks the Amazon SQS api. Use it to run an app built for SQS without AWS.

## Creating and linking a service

```shell
dokku-datastore create elasticmq lollipop
dokku-datastore link elasticmq lollipop playground
```

The app is given an `http://` url in `ELASTICMQ_URL`, and hands it to its SQS client as the endpoint. It makes its own queues.

> ElasticMQ never checks credentials. A client can sign requests with any it likes, and anything that can reach the port can read and write every queue. Think before [exposing](../exposing-services.md) one.

There is no `connect`, since the image ships no SQS client.

## Configuring queues

The settings are in the service's `config/elasticmq.conf`, written once when the service is created and yours to edit from then on. As written:

- Queue urls are made from the host and port a request was sent to, so an app is handed urls it can reach.
- Queues and messages are kept in an h2 database in the `data` directory, so they outlive a restart.

Queues declared in the file, under `queues`, are made as the service starts.

The server answers a moment before it has restored its queues, so a client that starts alongside it may briefly find none.

## Exporting and importing

```shell
dokku-datastore export elasticmq lollipop > data.tar
dokku-datastore import elasticmq lollipop < data.tar
```

`export`, `import` and `reset` each stop the service while they run and start it again afterwards, and so do `backup` and `clone`. ElasticMQ has no dump of its own, and reading messages through the api would hide them from the app for a while.

An export is a tar of the data directory. An import replaces every queue. It first starts a server on the archive's data, and refuses an archive that cannot be read.

## See also

- [Volumes and mounts](../volumes-and-mounts.md) - moving the data volume
- [Exposing services](../exposing-services.md#limiting-where-and-to-whom-a-service-is-exposed) - limiting who can reach a service
- [Scheduled backups](../scheduled-backups.md) - choosing when the service is stopped
