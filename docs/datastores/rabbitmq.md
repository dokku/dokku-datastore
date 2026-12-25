# RabbitMQ

RabbitMQ is a message broker, whose vhosts are its databases. This page covers its TLS ports.

## Creating and linking a service

```shell
dokku-datastore create rabbitmq lollipop
dokku-datastore link rabbitmq lollipop playground
```

The app is given an `amqp://` url in `RABBITMQ_URL`.

There is no `export` or `import`, so a service cannot be cloned or backed up.

## Encrypting connections

RabbitMQ serves TLS on ports of its own rather than on the plain ones, so a client asks for encryption by connecting to a TLS port:

| Port | Serves |
| --- | --- |
| 5671 | amqp over TLS |
| 15671 | the management interface over https |

Save the service's [certificate](README.md#certificates) for the client to verify the server with:

```shell
dokku-datastore invoke rabbitmq certificate lollipop > server.crt
```

The certificate names no host, so have the client check the certificate and not the hostname.

The settings that turn TLS on are written once to `config/tls.conf` in the service's directory. RabbitMQ reads that beside your own `rabbitmq.conf`, so both are yours to edit.

## Exposing the TLS ports

`expose` with no ports publishes all of them, TLS ports included, on random host ports:

```shell
dokku-datastore expose rabbitmq lollipop
```

To choose the host ports and leave TLS out, give the plain ones only:

```shell
dokku-datastore expose rabbitmq lollipop 5672 4369 35197 15672
```

## See also

- [Databases and users](../databases-and-users.md) - adding vhosts and users
- [Exposing services](../exposing-services.md) - how ports are published
- [Upgrading from older releases](../upgrading-from-older-releases.md#datastores) - adding TLS to an older service
