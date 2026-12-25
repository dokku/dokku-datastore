# Etcd

Etcd is a key-value store often used for configuration and coordination. A service is a single member, run from `gcr.io/etcd-development/etcd`.

## Creating and linking a service

```shell
dokku-datastore create etcd lollipop
dokku-datastore link etcd lollipop playground
```

The app is given an `http://` url with the root account's credentials in `ETCD_URL`. Most etcd clients do not read their settings from a url, so take the user and password out of it and pass the rest as the endpoint.

- The client port is 2379. The peer port stays inside the container.
- The connection is not encrypted.
- The root account is the only one, and there are no databases to make.
- There is no `connect`, since `etcdctl` runs one command at a time.

Changing the password with `set` takes effect while etcd runs.

## Exporting and importing

```shell
dokku-datastore export etcd lollipop > data.jsonl
dokku-datastore import etcd lollipop < data.jsonl
```

An export holds every key and value at one revision, as json lines in base64. An etcd snapshot would also carry the root password into the service it is loaded into. Left out are:

- keys attached to a lease, such as locks and elections, which belong to the client holding the lease
- the revision history
- accounts

An import replaces every key. It refuses an incomplete archive before replacing anything, and puts the old keys back if it fails part way. Keys are written in batches, so an app reading the service meanwhile sees some of each.

## Configuring the server

Etcd keeps every revision of every key until its history is compacted, and refuses writes once it fills its quota. A service compacts all but the last hour. Config options are etcd flags, and one that names a setting the service already has takes its place:

```shell
dokku-datastore create etcd lollipop --config-options "--auto-compaction-retention=24h"
```

Etcd refuses to start when a setting is given both as a flag and as an `ETCD_` variable, so do not use `--custom-env` for the settings a service is started with.

## See also

- [Service settings](../service-settings.md) - changing config options later
- [Passwords](../passwords.md) - changing the root password
- [Backups](../backups.md) - shipping an export to s3
