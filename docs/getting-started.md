# Getting started

`dokku-datastore` runs datastores such as Postgres, Redis and Kafka as Docker containers for apps on a [Dokku](https://dokku.com) host. It creates the container, keeps its data on the host, and hands an app the url it connects with.

## Why dokku-datastore

You can run a datastore with `docker run`, but everything around the container is then yours to keep track of: the password, the data directory, the network the app reaches it on, the flags to pass when the container is made again, the dumps, and the backups. `dokku-datastore` records all of that for each service and exposes the same commands for every datastore, so `create`, `export` and `backup` work the same way on Postgres as they do on Redis.

## Terms used in these docs

If you know Docker but not Dokku, these are the words to learn first:

| Term | Meaning |
| --- | --- |
| Dokku | A tool that builds and runs apps as Docker containers on a single host. |
| App | Something you deploy to Dokku. Its settings, such as `DATABASE_URL`, are environment variables Dokku calls config. |
| Plugin | An extension to Dokku that adds commands. Each datastore has a plugin, such as dokku-postgres, that runs the `dokku-datastore` binary. |
| Trigger | A script in a plugin that Dokku runs at a fixed point, such as before an app starts. |
| Service | One running datastore, with its own container, data directory and password. These docs name theirs `lollipop`. |
| Link | The connection between a service and an app: a network they share, and a config variable holding the service's url. |
| Definition | The compose file and image version `dokku-datastore` runs a datastore from. Some datastores have one for each major version. |
| Ambassador | A second container that publishes a service's ports on the host. |

## Installation

Build the binary from source with Go. Substitute the version number as desired, since it is what `dokku-datastore version` reports:

```shell
git clone https://github.com/dokku/dokku-datastore.git
cd dokku-datastore
go build -ldflags "-X main.Version=v0.1.0" .
```

Then put the binary on your `PATH`:

```shell
sudo install -m 0755 dokku-datastore /usr/local/bin/dokku-datastore
dokku-datastore version
```

`dokku-datastore` drives Docker through the `docker` command, so the user running it needs access to Docker.

## Your first service

Create a Redis service named `lollipop`:

```shell
dokku-datastore create redis lollipop
```

This fetches the image, generates a password, starts the container and waits for it to answer. Print what was made:

```shell
dokku-datastore info redis lollipop
```

Open the datastore's own client against it:

```shell
dokku-datastore connect redis lollipop
```

If you have a Dokku app, link the service to it. The app is given the service's url in `REDIS_URL` and is restarted to pick it up:

```shell
dokku-datastore link redis lollipop playground
```

When you are done, unlink the app and remove the service along with its data. `destroy` refuses while an app is still linked, and asks you to confirm:

```shell
dokku-datastore unlink redis lollipop playground
dokku-datastore destroy redis lollipop
```

## The two ways to run a command

On a Dokku host you usually reach `dokku-datastore` through a datastore's plugin, which puts the datastore in the command name. Both forms run the same code:

| Through a plugin | With the binary |
| --- | --- |
| `dokku redis:create lollipop` | `dokku-datastore create redis lollipop` |
| `dokku redis:set lollipop memory 512` | `dokku-datastore set redis lollipop memory 512` |
| `dokku redis:set --global disable-pull true` | `dokku-datastore set --global redis disable-pull true` |
| `dokku postgres:certificate lollipop` | `dokku-datastore invoke postgres certificate lollipop` |

The last row is a command only some datastores have, which the binary runs through `invoke`.

These docs use the binary form. They use the `dokku` form for Dokku's own commands, such as `dokku config:set`, for commands run over ssh, and where they show what Dokku itself runs or prints.

> A plugin installs its own copy of the binary at `/var/lib/dokku/data/<datastore>/dokku-datastore`. Manage a host's services with a binary at least as new as that one, so that an older binary never reads what a newer one wrote.

## See also

- [Command reference](command-reference.md) - every command, argument and flag
- [Linking apps](linking-apps.md) - what a link sets on an app, and how to choose the variable
- [Service settings](service-settings.md) - changing a service after it is created
- [Datastores](datastores/README.md) - notes for each datastore
