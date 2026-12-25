# Dokku backups

`dokku backup:export` and `dokku backup:import` back up a whole Dokku host, and datastore services are part of that. Use them to rebuild a host or move to another one. A [backup](backups.md) made by `dokku-datastore` holds only a service's data, while this also keeps its settings, passwords and links, so that linked apps keep the urls they were given.

## What an export holds

Dokku runs the `backup-service-export` trigger for each service, which writes:

| Path | Contents |
| --- | --- |
| `config/<type>.yml` | A recipe that creates the service and links its apps. It is for you to read, and is not used by an import. |
| `data/service.json` | The definition, image, version, backend, settings, properties, exposed ports, and the databases and users made in the service, with their passwords. |
| `data/root/` | The service's secrets, links, database name, and its `config`, `backup` and `backup-encryption` folders. |
| `data/dumps/` | An `export` of the service's own database, and of each database made in it. |

> The export holds passwords and backup credentials. Store it accordingly.

- The data directory itself is never copied.
- A datastore that cannot export, such as memcached, is backed up with its settings and no data.
- A service that is not running is backed up without its data, with a warning, so that it does not stop the rest of the backup.

## What an import does

The import creates each service on the same definition, image and settings, with the same secrets, links and config files. It then writes its properties back, makes its users and databases, imports each dump, and exposes it on the same ports. The running containers of its linked apps are attached to their link networks again.

- Ports or networks that cannot be restored are warned about, and the rest of the import continues.
- A backup without a dump restores the service with no data.

A service that already exists is refused. `backup:import --force` destroys it first, with its container, data, settings and properties, without unlinking its apps or changing their config.

## See also

- [Backups](backups.md) - shipping one service's data to s3
- [Linking apps](linking-apps.md#starting-linked-services-before-an-app) - bringing services back on a restored host
- [Command reference](command-reference.md#trigger-backup-service-export) - the triggers Dokku runs
