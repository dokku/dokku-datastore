# VerneMQ

VerneMQ is an mqtt broker. Read its license before you create a service, since it does not allow production use for free.

## License

The `vernemq/vernemq` image runs under the VerneMQ EULA, and creating a service accepts it on your behalf.

> The EULA allows personal, non-commercial and experimental use only, which does not include production or pre-production. Any commercial use needs a paid subscription from Octavo Labs AG. Read it in full at <https://vernemq.com/end-user-license-agreement>, and do not create a service unless its terms allow your use.

`create` says so each time, as do `clone` and a restore from a backup.

## Creating and linking a service

```shell
dokku-datastore create vernemq lollipop
dokku-datastore link vernemq lollipop playground
```

The app is given an `mqtt://` url with its credentials in `VERNEMQ_URL`. Every account may publish and subscribe to every topic.

| Port | Serves |
| --- | --- |
| 1883 | mqtt |
| 8883 | mqtt over TLS. See [certificates](README.md#certificates). |
| 8080 | mqtt over websockets |
| 8888 | `/health`, `/status.json` and `/metrics`, with no login |

A new user or password is let in within a second, without a restart.

## Moving and deleting data

VerneMQ has no tool to dump what it holds, so there is no `export` or `import`, and a service cannot be cloned or backed up. `reset` stops the service, deletes every retained message, offline message, session and subscription, and keeps the accounts.

Retained messages are written to disk once a second, so one published in the second before the service stops is lost.

## Configuring the broker

Put your settings in `config/conf.d/local.conf` in the service's directory. `config/vernemq.conf` and `config/vm.args` are written again each time the container is made, so edits there are lost.

Config options are flags of the erlang vm. The service memory limits leveldb, which otherwise takes its default share of the host's memory:

```shell
dokku-datastore create vernemq lollipop --service-memory 512 --config-options "+S 2:2"
```

## See also

- [Databases and users](../databases-and-users.md) - adding accounts
- [Versions and images](../versions-and-images.md#image-licenses) - how licenses are accepted
- [Artemis](artemis.md) and [RabbitMQ](rabbitmq.md) - other message brokers
