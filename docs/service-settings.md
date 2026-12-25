# Service settings

Every service keeps its settings on the host, so they survive the container being made again. This page covers changing them after a service is created.

## Changing a service's settings

`set` changes any setting a service was created with, and clears it when you give no value. Changing the container by hand instead, such as with `docker container update`, lasts only until the container is next made.

```shell
dokku-datastore set redis lollipop config-options -- "--maxmemory-policy allkeys-lru"
dokku-datastore set redis lollipop custom-env "TZ=UTC;LANG=C.UTF-8"
dokku-datastore set redis lollipop shm-size 256m
```

- A value that starts with a dash, as config options usually do, follows `--`, so that `set` does not read it as a flag of its own.
- `custom-env` is delimited by semicolons, the way `--custom-env` takes it.
- `shm-size` is checked with the parser Docker reads `--shm-size` with.

Some settings belong to another command, and `set` refuses them and names it: the image, version and definition belong to `upgrade`, mounts to `mount` and `unmount`, and labels to `label` and `unlabel`. Passwords are set here, but are changed in the datastore as well as on disk, as [changing a password](passwords.md#changing-a-password) describes.

The [command reference](command-reference.md#set) lists every key, with when a change to it takes effect.

## When a change takes effect

Docker fixes most of a container's settings when it is made, so changing one means making the container again. `restart` is not enough, because it keeps the container the service has. `set` warns when that is the case. Stop and start the service instead:

```shell
dokku-datastore stop redis lollipop
dokku-datastore start redis lollipop
```

Or pass `--allow-restart` to have `set` do it:

```shell
dokku-datastore set --allow-restart redis lollipop shm-size 256m
```

What `--allow-restart` does depends on the setting, and it only acts when the value changed:

- A setting read when the container is made has the service stopped and started, whether or not it was running.
- An expose setting has an exposed service reexposed, or started if it is stopped.
- A setting read each time it is used, such as a backup setting, needs no restart, so the flag changes nothing.

Setting a value again to what it already was restarts nothing. The warning is still printed, since a value set earlier without the flag may not have reached the container yet.

## Changing backup settings

The backup settings can be changed one at a time, without passing everything `backup-auth` takes again. A credential is never printed back: `set` names the key it wrote, and `info` reports a fingerprint.

```shell
dokku-datastore set redis lollipop backup-endpoint-url https://nyc3.digitaloceanspaces.com
dokku-datastore set redis lollipop backup-secret-access-key "<secret-access-key>"
dokku-datastore set redis lollipop backup-encryption-passphrase "<passphrase>"
```

A scheduled backup's bucket and credentials can be changed too, which rewrites its crontab entry:

```shell
dokku-datastore set redis lollipop backup-bucket other-bucket
dokku-datastore set redis lollipop backup-use-iam true
```

## Settings for every service of a datastore

Three settings can apply to every service of a datastore at once. They are global properties, kept on disk rather than read from the environment, because `sudo` on some hosts does not pass environment variables through. With `--global`, `set` takes no service name.

```shell
# never pull an image, for every redis service
dokku-datastore set --global redis disable-pull true

# wait up to two minutes for every redis service that does not set its own wait-timeout
dokku-datastore set --global redis wait-timeout 120

# and back to the default
dokku-datastore set --global redis wait-timeout
```

- `disable-pull` is described in [the images a datastore needs](versions-and-images.md#the-images-a-datastore-needs).
- `wait-timeout` is described in [readiness wait timeout](container-settings.md#readiness-wait-timeout).
- `ambassador-image` is described in [choosing the ambassador image](exposing-services.md#choosing-the-ambassador-image).

## Choosing the backend

A service runs through one of two backends: `docker`, the default, or `compose`. The backend is chosen when a service is created and cannot be changed afterwards. A clone is made with the backend of its source.

```shell
dokku-datastore create redis lollipop --backend compose
```

## See also

- [Command reference](command-reference.md#set) - every key `set` takes
- [Container settings](container-settings.md) - logs, restart policy, labels and memory
- [Volumes and mounts](volumes-and-mounts.md) - mounting host paths and moving volumes
- [Passwords](passwords.md) - changing a password in the datastore and its linked apps
