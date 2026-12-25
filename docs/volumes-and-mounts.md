# Volumes and mounts

A service's container always has the volumes its definition declares, such as its data directory. This page covers adding mounts of your own, and moving the definition's volumes for an image that keeps its data somewhere else.

## Mounting a host path or volume

Use `mount` to put a file, directory or Docker volume into a service's container, such as a dictionary for a search engine. A `--volume` in `--config-options` does not work: config options go to the process inside the container, not to Docker, so the datastore receives a flag it does not know and fails to start.

```shell
# a host directory, read only, inside a directory the definition already mounts
dokku-datastore mount elasticsearch lollipop /srv/hunspell:/usr/share/elasticsearch/config/hunspell:ro

# the same, with flags rather than options
dokku-datastore mount elasticsearch lollipop /srv/hunspell:/usr/share/elasticsearch/config/hunspell --volume-readonly

# every mount the service has, replaced in one go
dokku-datastore mount --replace elasticsearch lollipop /srv/hunspell:/opt/hunspell:ro my-volume:/opt/extra

# one mount removed, or all of them
dokku-datastore unmount elasticsearch lollipop /srv/hunspell:/opt/hunspell
dokku-datastore unmount --all elasticsearch lollipop
```

A mount is written `<source>:<container-dir>[:<options>]`:

- The source is an absolute host path or the name of a Docker volume.
- The container directory is an absolute path.
- The options are `ro` or `rw`, Docker's own mount options, `volume-subpath=<path>` and `volume-chown=<option>`.

Without `--replace` you give one mount, and `--volume-readonly`, `--volume-options`, `--volume-subpath` and `--volume-chown` can say the same things as flags, though not both ways at once. Mounting the same source at the same directory again rewrites its options.

At `create`, `clone` and `upgrade`, repeat `--volume` for each mount. A clone that is not passed it takes its source's, and `--volume ""` gives it none:

```shell
dokku-datastore create elasticsearch lollipop --volume /srv/hunspell:/usr/share/elasticsearch/config/hunspell:ro
```

A change reaches a running service after a `stop` and a `start`. `info --mounts` reports every mount. The mounts go into the service's container only, not into the ambassador or the containers `connect`, `enter`, `export`, `import` and the hooks run in.

### Mounts that are refused

Docker would only report these when the container is made, which leaves the service unable to start, so they are refused up front:

- A host path that does not exist. Docker would create it empty and owned by root. When Dokku itself runs in a container this is not checked, since the path is one the Docker daemon resolves.
- A directory the definition already mounts something at. A directory inside one of those is fine.
- A mount option Docker's `-v` does not take, such as `noexec`.

### Mounting a subpath

A subpath mounts a directory within the source rather than the source itself:

```shell
dokku-datastore mount elasticsearch lollipop my-volume:/opt/extra:volume-subpath=uploads
```

- For a host path, the subpath is joined onto the source, and the result has to exist.
- For a Docker volume, the subpath has to exist inside the volume already, and Docker Engine 26.0 (api 1.45) or newer is needed. No mount option but `nocopy` can be combined with it.

### Changing who owns a mount

A chown hands the mounted directory, and everything in it, to a user each time the container is made. Use it when the datastore runs as a user that cannot read the files otherwise.

```shell
mkdir /var/lib/dokku/services/elasticsearch/lollipop/extra
dokku-datastore mount elasticsearch lollipop /var/lib/dokku/services/elasticsearch/lollipop/extra:/opt/extra:volume-chown=1000
```

The values are `herokuish` (32767), `heroku` (1000), `paketo` (2000), `root` (0), a uid, or `false` for none. A chown is only accepted for a host path inside the service's own directory, since anything else belongs to somebody other than the service. It runs as root in a throwaway busybox container.

### Differences from dokku storage:mount

`mount` and `unmount` take what `dokku storage:mount` and `dokku storage:unmount` take for a host path or volume, with two differences:

- A service applies the subpath and chown options, which Dokku's docker-local scheduler records but does not apply to apps.
- `--phase`, `--process-type` and entries made with `dokku storage:create` are not taken, since a service is one process in one container.

## Moving a definition's volumes

A definition mounts its volumes where its own image expects them. An image that keeps its data somewhere else, such as `bitnami/postgresql` at `/bitnami/postgresql`, writes into the container instead of the volume, and that data is lost when the container is made again. `volume-targets` moves a volume to where the image looks:

```shell
# the data volume mounted where the image keeps its data
dokku-datastore set postgres lollipop volume-targets data=/bitnami/postgresql

# several at once, separated by spaces
dokku-datastore set redis lollipop volume-targets "data=/srv/redis config=/etc/redis"

# every volume back where the definition mounts it
dokku-datastore set postgres lollipop volume-targets
```

A volume is named by where it lives under the service's directory on the host, such as `data`, `config`, `certs`, `initdb` or `data/grafana`.

At `create`, `clone` and `upgrade`, repeat `--volume-target` for each one. A clone that is not passed it takes its source's, and `--volume-target ""` puts every volume back:

```shell
dokku-datastore create redis lollipop --volume-target data=/srv/redis
```

A change reaches a running service after a `stop` and a `start`. `info --volume-targets` reports only the volumes a service moved.

### What moving a volume does not do

- It does not move the data on the host, or change where the image reads and writes. Only move a volume to where the image expects its data.
- It may not be all an image needs. Bitnami's Postgres, for one, also takes its settings from environment variables of its own.
- Paths the definition itself names, such as the config file redis is started with, follow the volume. So do the containers `export` and `import` run in. The hooks that copy an image's own configuration out keep the mounts they declare.

### Targets that are refused

- A volume the service's definition does not mount. The error names the ones it does.
- A path that is not absolute, is `/`, or has a colon or comma in it.
- Two volumes at one path, or a volume at the path of a mount.
- The path a script `dokku-datastore` supplies is mounted at, or a directory above one.

`upgrade` checks the targets against the definition it lands on, and refuses before the old container is removed when that definition does not mount a moved volume. Clear the target or replace it with `--volume-target`.

## See also

- [Service settings](service-settings.md#when-a-change-takes-effect) - when a change reaches a running service
- [Versions and images](versions-and-images.md) - running an image the datastore does not ship
- [Upgrading services](upgrading-services.md) - moving a service onto another definition
