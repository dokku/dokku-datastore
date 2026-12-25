# dokku-datastore

Runs datastores such as Postgres, Redis and Kafka as services for apps on a [Dokku](https://dokku.com) host. It creates, links, upgrades, exposes and backs up every datastore through the same commands, and is the binary behind Dokku's datastore plugins.

## Installation

Build from source with Go, substituting the version number as desired:

```shell
git clone https://github.com/dokku/dokku-datastore.git
cd dokku-datastore
go build -ldflags "-X main.Version=v0.1.0" .
```

See the [Getting started](docs/getting-started.md#installation) guide for putting the binary on your `PATH`.

Once built, run it as `./dokku-datastore`, or through a Dokku datastore plugin, where `dokku redis:create lollipop` is the same as `dokku-datastore create redis lollipop`.

## Usage

Create a service:

```shell
dokku-datastore create postgres lollipop
```

Link it to an app, which is given the service's url in `DATABASE_URL`:

```shell
dokku-datastore link postgres lollipop playground
```

Open the datastore's own client against it:

```shell
dokku-datastore connect postgres lollipop
```

Export its data, and import it again:

```shell
dokku-datastore export postgres lollipop > data.dump
dokku-datastore import postgres lollipop < data.dump
```

Back it up to an s3 bucket every night:

```shell
dokku-datastore backup-auth postgres lollipop AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY
dokku-datastore backup-schedule postgres lollipop "0 3 * * *" my-bucket
```

Upgrade it to the newest release of its major version:

```shell
dokku-datastore upgrade postgres lollipop
```

See the [command reference](docs/command-reference.md) for all flags and options.

## Documentation

- [Getting started](docs/getting-started.md) - why `dokku-datastore`, installation, and your first service
- [Command reference](docs/command-reference.md) - every command, argument and flag
- [Datastores](docs/datastores/README.md) - what each datastore supports, with a page for each that needs one
- [Service settings](docs/service-settings.md) - changing a setting, and when the change takes effect
- [Container settings](docs/container-settings.md) - logs, restart policy, labels, timeouts and memory
- [Volumes and mounts](docs/volumes-and-mounts.md) - mounting host paths, and moving a definition's volumes
- [Versions and images](docs/versions-and-images.md) - how a service keeps its version, and running an image of your own
- [Definitions and flavors](docs/definitions-and-flavors.md) - datastores split by major version, and images such as pgvector
- [Upgrading services](docs/upgrading-services.md) - moving to a new version, and how data is migrated
- [Linking apps](docs/linking-apps.md) - giving an app the url of a service, and choosing the variable
- [Link networks](docs/link-networks.md) - how an app reaches a service, and running out of address pools
- [Exposing services](docs/exposing-services.md) - publishing a service on the host, and limiting who can reach it
- [Connecting to services](docs/connecting-to-services.md) - clients on the host, over ssh and from other machines
- [Single container usage](docs/single-container-usage.md) - sharing one service between several apps
- [Databases and users](docs/databases-and-users.md) - adding databases and users to a service, and what each datastore supports
- [Passwords](docs/passwords.md) - choosing, changing and checking passwords
- [Cloning and resetting](docs/cloning-and-resetting.md) - copying a service, and emptying one
- [Exporting and importing](docs/exporting-and-importing.md) - moving data in and out of a service
- [Backups](docs/backups.md) - shipping dumps to s3, with encryption and naming
- [Scheduled backups](docs/scheduled-backups.md) - running backups from cron, with logs and email
- [Dokku backups](docs/dokku-backups.md) - services in `dokku backup:export` and `dokku backup:import`
- [Triggers](docs/triggers.md) - backup notifications, and hiding services from users
- [Output formats](docs/output-formats.md) - quiet, json and trace output
- [Writing definitions](docs/writing-definitions.md) - describing a datastore to `dokku-datastore`
- [Shipping plugins](docs/shipping-plugins.md) - generating the files of a datastore plugin
- [Datastore plugin](docs/datastore-plugin.md) - the plugin that serves every datastore, and moving to it
- [Upgrading from older releases](docs/upgrading-from-older-releases.md) - what an existing service needs after an upgrade
- [Development](docs/development.md) - building, testing and releasing

## License

[MIT](LICENSE)
