# Artemis

Artemis is a message broker, formerly named ActiveMQ Artemis. Use it when apps need queues over a standard protocol, since it speaks core, amqp 1.0, openwire, stomp and mqtt.

## Creating and linking a service

```shell
dokku-datastore create artemis lollipop
dokku-datastore link artemis lollipop playground
```

The app is given an `artemis://` url with its credentials in `ARTEMIS_URL`, on the port that speaks every protocol. Apps make their own addresses and queues.

- Amqp, stomp and mqtt are also served on ports of their own, and the web console on port 8161.
- Every protocol is served over TLS on port 61617, and the web console over https on port 8443. See [certificates](README.md#certificates).

## Moving and deleting data

There is no `export` or `import`, since the only tool artemis ships for it needs a stopped broker. A service therefore cannot be cloned or backed up. `reset` deletes every address an app made, and empties the ones the broker's configuration declares, such as `DLQ` and `ExpiryQueue`.

## Configuring the broker

The broker's settings are in its data directory, in `etc/broker.xml` and `etc/broker.properties`. Config options go to its jvm, after the ones the service is started with:

```shell
dokku-datastore create artemis lollipop --config-options "-XX:+UseZGC"
```

Moving to a new release of artemis writes over `bin/artemis`, `etc/artemis.profile`, `etc/artemis-utility.profile` and `etc/bootstrap.xml`. From 2.58.0 it also edits `etc/management.xml` and `etc/jolokia-access.xml`. The replaced files are kept beside them in `old-config-bkp`, so copy any changes of yours back from there.

## See also

- [Databases and users](../databases-and-users.md) - users beside the service's own
- [Datastore memory](../container-settings.md#datastore-memory) - sizing the heap
- [VerneMQ](vernemq.md) and [RabbitMQ](rabbitmq.md) - other message brokers
