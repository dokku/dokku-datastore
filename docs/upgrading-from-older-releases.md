# Upgrading from older releases

A new release of `dokku-datastore`, or of a plugin that runs it, leaves existing services running as they were. Some changes only reach a service once you act. This page lists those, by topic, along with what may look different on a service made by an older release or by the bash plugins that came before.

Most changes to a container need it made again, which `restart` does not do:

```shell
dokku-datastore stop redis lollipop
dokku-datastore start redis lollipop
```

## Settings

**Environment variables:** variables exported before a `dokku` command may no longer reach the plugin, since the sudo-rs that Ubuntu 25.10 ships does not pass them through. Use the flags of `create` instead, such as `--image` and `--custom-env`. `DOKKU_DATASTORE_BACKEND` is `--backend`, and the settings that apply to every service are [global properties](service-settings.md#settings-for-every-service-of-a-datastore).

**Renamed properties:** `expose-address` is now `port-bind-address`, and `expose-source-range` is now `port-source-range`. A value under an old name is not read, so set it again under the new one.

**Memcached memory:** a memcached service made before `service-memory` existed sizes its cache by its memory limit, or at 64 megabytes without one, until you set one.

**Opensearch plugins:** a service made before `enabled-plugins` existed reports `all`, and keeps every plugin its image ships. Clear the value to run the shorter list a new service has, which starts sooner.

## Links

**Docker links:** an app linked by an older release uses a docker link, which Docker 30.0 removes. [Move it onto a network](link-networks.md#moving-a-docker-link-onto-a-network) with `link-migrate`. Nothing is restarted.

**Changed variables:** a link made by an older release has no record of the variables it set. `unlink` finds them by the service's exact url, so one whose scheme you changed is left in place until `promote` next runs for that link.

**JDBC variables:** unlink and link an app again with `--jdbc` to add them.

## Exposed services

An ambassador made by an older release is replaced the next time its service is started, restarted, exposed or reexposed, or when the host boots. Connections through the exposed ports drop when that happens. Do it at a time of your choosing with `reexpose`:

```shell
dokku-datastore reexpose redis lollipop
```

This is what fixes an exposed service in these cases:

- Its port stops answering after a reboot.
- It is linked to an app and nothing listens on its port.
- Its ambassador restarts over and over on Docker 29.
- It is a graphite service whose statsd port only answers over tcp.

**Added ports:** a service keeps the ports it was exposed on when a release adds more. Expose it again to publish the new ones, such as rabbitmq's TLS ports:

```shell
dokku-datastore unexpose rabbitmq lollipop
dokku-datastore expose rabbitmq lollipop
```

## Datastores

**Rabbitmq TLS:** a service made before rabbitmq had a certificate serves no TLS until its container is made again. Stop and start it, and its data is left as it was.

**Clickhouse and redis users:** a service made before `create-user` existed only takes users once its container is made again. `create-user` says so.

**Nats credentials:** nats reads its account from a config file rather than from its command line, where other users on the host could read it. A service made before that picks it up when its container is made again.

**Graphite on grafana 13:** a service keeps running grafana 6 until it is upgraded. The upgrade keeps metrics, dashboards, accounts and datasources:

```shell
dokku-datastore upgrade graphite lollipop
```

**Graphite dashboards and configuration:** the built-in dashboards, and the carbon configuration in the service's config directory, are there once the container is made again. Files already in that directory are kept.

**First start after an upgrade:** clickhouse, elasticsearch, graphite and other services whose definition prepares its volumes do so once more the next time their container is made. For elasticsearch that changes the owner of everything in the data directory, which takes longer on a large one.

### Postgres services on the wrong definition

Releases before `postgres-14`, `postgres-15` and `postgres-16` had definitions placed services on those majors on the newest definition. Installing the plugin moves such a service to the right one, with a warning naming both, when it can tell where the data is. It leaves alone a service with no container, one running an image of your own, and one whose container already mounts its data where its current definition does.

Move one it left alone yourself, without migrating the data:

```shell
dokku-datastore upgrade postgres lollipop --definition postgres-15 --no-migrate
```

> Check where the data is first. Nothing does that for you, and naming the wrong definition starts the service on an empty directory with its data still beside it.

A Postgres server started on the wrong directory makes a new cluster there. A service that ran that way can hold a second cluster in a `data` directory inside its own. Remove it once you are satisfied nothing in it is needed.

The same applies to a service created on an image such as `pgvector/pgvector:pg17` before it had definitions of its own. It keeps the definition it was placed on, where its data is, until an upgrade crosses a major or changes the image.

## Backups

**Every database by default:** one release backed up every database unless told otherwise. Restore its backups with `import --all-databases`. To keep that behavior, set [`backup-all-databases`](backups.md#backing-up-every-database) to `true`.

**Empty backups from Dokku in Docker:** when Dokku itself ran in a container, older releases uploaded an archive holding an empty `backup` directory and reported success. Check those archives, and take a new backup.

**The shared log:** scheduled backups now log to a [file for each service](scheduled-backups.md#reading-the-backup-log). The old `/var/log/dokku/<datastore>.log` is left in place as the only record of earlier runs. Remove it when you no longer need it.

**Cron files in /etc/cron.d:** the bash plugins wrote one for each scheduled backup. Installing the plugin moves them into Dokku's crontab, and keeps a `MAILTO` line you added as the service's `backup-mailto`.

**Buckets with old names:** a backup already scheduled to a bucket with uppercase letters or underscores keeps its crontab entry, but is refused when it runs. The reason is in the service's backup log.

## Dumps

**Postgres dumps without grants:** a dump made by an older release holds owners but no grants. If one role's views or foreign keys rely on being granted another's tables, import it with everything owned by `postgres`:

```shell
dokku-datastore import postgres lollipop -- -O -x < lollipop.dump
```

**Dumps exported through a terminal:** an export made through `dokku_client.sh` or `ssh -t` with an older release has a carriage return before every newline. A binary dump made that way, such as a Postgres, mongo, redis or clickhouse one, cannot be read back. Export it again.

## See also

- [Service settings](service-settings.md#when-a-change-takes-effect) - what makes a container again
- [Upgrading services](upgrading-services.md) - moving a service to a new version of its datastore
- [Datastore plugin](datastore-plugin.md#migrating-from-a-per-datastore-plugin) - moving to the plugin Dokku ships
