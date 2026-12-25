# Valkey

Valkey is the Linux Foundation fork of redis, and has every command a redis service has. This page covers what differs: the url's scheme, and moving data over from redis.

## Creating and linking a service

```shell
dokku-datastore create valkey lollipop
dokku-datastore link valkey lollipop playground
```

The app is given a `valkey://` url in `VALKEY_URL`. Many redis clients do not accept that scheme, so set it to `redis` on the app before linking:

```shell
# a redis:// url in VALKEY_URL rather than a valkey:// one
dokku config:set playground VALKEY_DATABASE_SCHEME=redis
dokku-datastore link valkey lollipop playground
```

## Moving data from redis

The dump of a redis service can be imported into a valkey one:

```shell
dokku-datastore export redis lollipop > data.dump
dokku-datastore import valkey lollipop < data.dump
```

An import first loads the dump in a throwaway server, so one valkey cannot load is refused and the service keeps its data. Loading it twice keeps the service down for longer than a redis import does.

Valkey refuses some redis dumps:

- **From redis 7.4 or newer:** add the line `rdb-version-check relaxed` to the service's `config/valkey.conf`. It is not read from the config options.
- **Holding data valkey has no type for**, such as json documents: these are always refused.

## See also

- [Exporting and importing](../exporting-and-importing.md) - other ways to move a dump
- [Databases and users](../databases-and-users.md) - linking to a numbered database
- [Datastore memory](../container-settings.md#datastore-memory) - setting `maxmemory`
