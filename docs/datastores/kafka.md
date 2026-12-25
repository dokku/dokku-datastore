# Kafka

Kafka is an event streaming platform. A service is a single server that is its own controller, so there is no ZooKeeper to run.

## Creating and linking a service

```shell
dokku-datastore create kafka lollipop
dokku-datastore link kafka lollipop playground
```

The app is given a `kafka://` url with its credentials in `KAFKA_URL`. It logs in with the `SCRAM-SHA-512` mechanism over `SASL_PLAINTEXT`, and makes its own topics. The connection is not encrypted.

## Exposing a service

Kafka tells each client which address to come back to, so an exposed service has to know the host its clients reach it on. Set it before exposing the service:

```shell
dokku-datastore set kafka lollipop expose-host kafka.example.com
dokku-datastore expose kafka lollipop
dokku-datastore info kafka lollipop --exposed-dsn
```

- Without `expose-host`, the first global domain is used. With neither, the service is exposed with a warning, and clients on other machines cannot connect.
- Kafka only reads the address as it starts, so exposing, unexposing or changing the address stops and starts the service. You are asked first, unless `--force` is given.

## Exporting and importing

```shell
dokku-datastore export kafka lollipop > data.dump
dokku-datastore import kafka lollipop < data.dump
```

An export holds every topic with its settings and messages, and how far each consumer group has read. Users are left out, though a clone is given its source's.

An import replaces every topic. It is refused while a consumer group is connected, so stop the apps using the service first. It keeps a copy of the data while it runs, and puts it back on failure, so the host needs room for both.

## Configuring the server

Config options are settings kafka is started with, named the way its image names them in the environment:

```shell
dokku-datastore create kafka lollipop --config-options "KAFKA_LOG_RETENTION_HOURS=24"
```

## See also

- [Connecting to services](../connecting-to-services.md#connecting-from-outside-the-host) - what `expose-host` does elsewhere
- [Databases and users](../databases-and-users.md) - adding users
- [Datastore memory](../container-settings.md#datastore-memory) - sizing the heap
