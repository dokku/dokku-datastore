# Upgrading services

`upgrade` moves a service to another version, image or definition. Upgrades within a major version replace the container and leave the data alone. Upgrades across one may have to rewrite the data, so take a [backup](backups.md) first.

## Upgrading within a major version

With no version named, `upgrade` moves a service to the newest version its own major ships, and never crosses into another major:

```shell
dokku-datastore upgrade postgres lollipop
```

Name a version to choose it yourself:

```shell
dokku-datastore upgrade redis lollipop --image-version 8.9.0
```

`upgrade` also takes the container settings `create` does, such as `--memory`. One that is not passed is kept.

## Upgrading across a major version

Crossing a major moves the service onto another [definition](definitions-and-flavors.md), which moves where its data is mounted along with it. Pointing the version back afterwards does not reverse that.

```shell
# the linked apps are stopped while the data is copied, so nothing they write is lost
dokku-datastore upgrade postgres lollipop --definition postgres-18 --restart-apps
```

The service gets the image and version the definition ships unless `--image` and `--image-version` say otherwise. An upgrade between two images that resolve to the same definition leaves a service on the definition it has.

Some datastores, such as elasticsearch and opensearch, read the previous major's data in place, so nothing is migrated. Others, such as Postgres, cannot, and their data is carried across.

## How data is migrated

A migration never touches your only copy of the data:

1. The upgrade is refused without `--restart-apps`, before anything is changed.
2. The service's data directory is moved aside to `data.<definition>.<timestamp>` in the service's directory.
3. The new definition starts from an empty data directory.
4. The data is carried across, by an in-place tool where there is one, and otherwise by an export and an import.

If the migration fails, the service is put back on the definition, image and data it had. If it succeeds, the old data stays where it was moved to until you remove it:

```shell
dokku-datastore invoke postgres upgrade-cleanup lollipop
```

`destroy` removes it along with the rest of the service.

### When the data is exported and imported

An export and import takes longer than an in-place migration, so `upgrade` asks before doing one. It changes nothing if the answer is no or there is nobody to answer. `--force` goes ahead without asking, and also lets a failed in-place migration fall back to an export and import:

```shell
dokku-datastore upgrade postgres lollipop --definition postgres-19 --restart-apps --force
```

For Postgres, which path is taken depends on the versions:

| Upgrade | How the data moves |
| --- | --- |
| onto `postgres-15` to `postgres-18`, from an older plain Postgres | `pg_upgrade`, in place |
| onto `postgres-19` | export and import |
| onto or off a flavor | export and import |

- `pg_upgrade` runs in the `tianon/postgres-upgrade` images. The ones for `postgres-14` are no longer rebuilt, so those steps last only as long as the tags can be pulled.
- On an arm64 host only the images onto 18 are published. A move onto an older major fails its in-place step there and needs `--force`.
- An export and import of Postgres uses `pg_dumpall`, so it carries every database and role. The service's `export-args` and `import-args` are not used, since they shape a dump you asked for rather than one that has to carry everything.

### When the new image cannot hold the data

Some upgrades are refused before anything is changed, because the new image could not restore the data. TimescaleDB only restores a dump into the version of the extension that made it, so an upgrade onto an image with another version of the extension is refused until the two match.

## Moving a service without migrating it

`--no-migrate` makes the container again on the named definition and leaves the data where it is. Use it for a service that is on the wrong definition for the data it holds:

```shell
# put a postgres 15 service that is on the postgres-18 definition back on postgres-15
dokku-datastore upgrade postgres lollipop --definition postgres-15 --no-migrate
```

> Nothing checks that the data is where the named definition looks for it. Naming the wrong one starts the service on an empty directory, with its data still beside it.

[Upgrading from older releases](upgrading-from-older-releases.md#postgres-services-on-the-wrong-definition) covers how a service ends up in this state.

## Moved volumes

A volume moved with `volume-targets` stays where it was moved to on the new definition. An upgrade onto a definition that does not have that volume is refused before the old container is removed. See [moving a definition's volumes](volumes-and-mounts.md#moving-a-definitions-volumes).

## See also

- [Definitions and flavors](definitions-and-flavors.md) - why majors have separate definitions
- [Backups](backups.md) - taking a copy before an upgrade
- [Writing definitions](writing-definitions.md#migrating-data) - how a definition declares a migration
- [Upgrading from older releases](upgrading-from-older-releases.md) - changes in `dokku-datastore` itself
