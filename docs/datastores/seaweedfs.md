# SeaweedFS

SeaweedFS is an object store that speaks s3. Use it to give apps a bucket without an AWS account.

## Creating and linking a service

```shell
dokku-datastore create seaweedfs lollipop
dokku-datastore link seaweedfs lollipop playground
```

The app is given an `http://` url in `SEAWEEDFS_URL`. An s3 client does not read a url, so split it up:

| Part of the url | S3 client setting |
| --- | --- |
| scheme, host and port | endpoint |
| user | access key |
| password | secret key |
| path | bucket |

Set the client to path style addressing, since buckets are not addressed by hostname. The region is not checked, and the connection is not encrypted.

## Buckets and users

A bucket is a database. A service starts with one named after it, and an administrator account that can make more. Add others with the usual commands:

```shell
dokku-datastore create-database seaweedfs lollipop paintshop
dokku-datastore create-user seaweedfs lollipop painter
dokku-datastore link seaweedfs lollipop playground --database paintshop --user painter
```

- S3 limits bucket names to lowercase letters, digits and `-`, starting and ending with a letter or digit, and 3 to 63 characters long. The first bucket is the service name in lowercase with `_` and `.` replaced by `-`, and a service whose bucket name would still be refused cannot be created.
- A user's access key is its name. It can read, write, list and tag objects in every bucket the service holds and set their acls, but cannot make or remove a bucket.
- `anonymous` cannot be made as a user, since seaweedfs uses it for requests with no keys.

## Opening the admin ui

The admin ui is never handed to an app. Put it behind a vhost of the host's nginx, and log in as `admin` with the service's root password:

```shell
dokku-datastore invoke seaweedfs nginx-expose lollipop
```

It answers to `seaweedfs-<service>.<vhost>` for every global vhost, or to a domain you name after the service. `nginx-unexpose` takes it back out.

The admin ui only reads the root password as it starts, so changing that needs `--allow-restart`. The service's own password changes with no restart.

## Exporting and importing

```shell
dokku-datastore export seaweedfs lollipop > data.tar
dokku-datastore import seaweedfs lollipop < data.tar
```

An export is a tar of the objects in the bucket. It keeps their contents, but not their content type, tags or acls. The content type is guessed from the key on import. Users and their keys are left out.

An import uploads the archive into a separate bucket before replacing the one named, so an archive that cannot be read leaves the bucket as it was. With `--all-databases`, an import replaces each bucket the archive holds and leaves the rest alone.

## Configuring the server

Config options are flags of `weed server`:

```shell
dokku-datastore create seaweedfs lollipop --config-options "-volume.fileSizeLimitMB=512"
```

The master, volume server and filer take no credentials, so they only listen inside the container. The iceberg and lance catalogs and the usage report are turned off.

## See also

- [Databases and users](../databases-and-users.md) - linking an app to its own bucket
- [Passwords](../passwords.md) - changing either password
- [Exporting and importing](../exporting-and-importing.md) - exporting every bucket
