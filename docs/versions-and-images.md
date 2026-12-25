# Versions and images

A service keeps running the image it was created with until you upgrade it. This page covers how that is recorded, how to run an image of your own, and which other images a datastore needs.

## The version a service runs

Each service records its image in the files `IMAGE` and `IMAGE_VERSION` beside its data, and every container made for it uses that record. Following the newest image instead would upgrade a datastore as a side effect of a restart, which some datastores cannot undo.

```shell
# comes back on the version it was created with, not on whatever is newest
dokku-datastore stop redis lollipop
dokku-datastore start redis lollipop
```

Only `upgrade` changes the version. The image is fetched if the host no longer has it.

`stop` removes the container, so the record is then the only thing that knows the version. A service with no record has it recovered from its container when a plugin is installed, before a container is removed and before one is started. With neither a record nor a container there is no version to go by, and `start` says so rather than choosing one. Name a version to recover:

```shell
dokku-datastore upgrade redis lollipop --image-version 8.9.0
```

## Running an image of your own

A service can run an image other than the one its definition ships, such as `redis/redis-stack-server`. Name the version as well as the image: a tag belongs to the repository that published it, so the definition's own tag would name an image that may not exist.

```shell
# refused, since no version is named for the image
dokku-datastore create redis lollipop --image redis/redis-stack-server

# accepted
dokku-datastore create redis lollipop --image redis/redis-stack-server --image-version 7.2.0-v10
```

The same applies to `upgrade`. There are two cases where the version can be left out or stands alone:

- An image a datastore ships as a [flavor](definitions-and-flavors.md#flavors), such as `postgis/postgis`, has a version to fall back on.
- A version named without an image uses the definition's image.

An image in a private registry keeps its port: `registry.example.com:5000/redis:8.10` is that repository at version `8.10`.

An image that keeps its data in another directory also needs its [volumes moved](volumes-and-mounts.md#moving-a-definitions-volumes).

## The images a datastore needs

A datastore runs more than its own image. `dokku-datastore` pins four others:

- the ambassador, which publishes a service's ports
- the probe, which waits until a service answers
- busybox, which removes a service's data
- the backup image, which ships a dump to s3

A definition can also use another image for a single command, as couchdb does to dump with a tool its own image does not have.

Installing a plugin fetches all of them, and each is checked again when it is about to be run. A host that was pruned gets it back rather than failing on a missing image:

```shell
docker system prune --all
dokku-datastore start redis lollipop
```

### Turning off image pulls

On a host that must not fetch images, turn pulling off for a datastore:

```shell
dokku-datastore set --global redis disable-pull true
```

This applies to every image, not the service's alone. A command that needs a missing image names the `docker image pull` that would provide it, and stops before changing anything. An `expose` that cannot get the ambassador leaves the service unexposed, and a `destroy` that cannot get busybox leaves the service whole.

## Image licenses

Some images will not start until their license is accepted, such as vernemq's. Creating a service accepts it on your behalf, so read the terms first. `create` names the license each time, as do `clone`, a restore from a backup, and an `upgrade` onto a definition with a different license. The message is shown even with `--quiet`.

```shell
dokku-datastore create vernemq lollipop
```

See the [vernemq](datastores/vernemq.md#license) page for its terms.

## See also

- [Definitions and flavors](definitions-and-flavors.md) - how an image and version pick the definition a service runs on
- [Upgrading services](upgrading-services.md) - moving a service to another version
- [Exposing services](exposing-services.md#choosing-the-ambassador-image) - running another ambassador image
