# Backups

`backup` exports a service and uploads the dump to an s3 bucket. Use it to keep copies somewhere other than the host the service runs on.

## Backing up a service

Store the credentials, then back the service up to a bucket that already exists:

```shell
dokku-datastore backup-auth redis lollipop AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY us-east-1
dokku-datastore backup redis lollipop my-bucket
```

On an AWS server with an instance role, pass `--use-iam` instead of storing credentials:

```shell
dokku-datastore backup redis lollipop my-bucket --use-iam
```

- The bucket may end in a path, such as `my-bucket/redis-backups`, which the backup is placed under.
- Each `backup-auth` call replaces every stored value, so a region, signature version or endpoint you leave out is removed. To change one value, use [`set`](service-settings.md#changing-backup-settings).
- A datastore that cannot export, such as memcached, artemis or vernemq, cannot be backed up.

To run backups on a schedule, see [scheduled backups](scheduled-backups.md).

## Restoring a backup

A backup is an archive with the dump at `backup/export`. Download it, extract it and import the dump:

```shell
tar -xf backup.tgz
dokku-datastore import postgres lollipop < backup/export
```

A backup of [every database](#backing-up-every-database) is restored with `--all-databases`. A backup stored as `GLACIER` or `DEEP_ARCHIVE` has to be restored in s3 before it can be downloaded.

## Backing up to an s3 compatible service

Give `backup-auth` an endpoint url to send backups to a service other than AWS, such as [minio](https://github.com/minio/minio) or [DigitalOcean Spaces](https://docs.digitalocean.com/products/spaces/):

```shell
# a space in the nyc3 region, whose endpoint does not include the space name
dokku-datastore backup-auth redis lollipop SPACES_ACCESS_KEY SPACES_SECRET_KEY nyc3 s3v4 https://nyc3.digitaloceanspaces.com

# backed up to the my-space space
dokku-datastore backup redis lollipop my-space
```

Bad values are refused before the service is exported, rather than after:

- The endpoint has to be an `http` or `https` url with a host.
- The bucket has to follow the [s3 bucket naming rules](https://docs.aws.amazon.com/AmazonS3/latest/userguide/bucketnamingrules.html), and has no scheme, so `s3://my-space` is refused. Buckets made in `us-east-1` before March 2018 may have uppercase letters or underscores, and are refused as well.
- A path after the bucket may not end in a slash or hold an empty, `.` or `..` segment.

## Encrypting backups

Encrypt backups before they leave the host, either with a passphrase or with a gpg public key:

```shell
dokku-datastore backup-set-encryption redis lollipop "<passphrase>"
dokku-datastore backup-set-public-key-encryption redis lollipop KEYID
```

The public key is used when both are set. An encrypted backup ends in `.tgz.gpg`. A passphrase is stored on the host, so keep a copy elsewhere: a backup cannot be restored without it.

## Naming backups

Backups are named `<datastore>-<service>-<timestamp>.tgz`, so each lands on a new key. To have bucket versioning or lifecycle rules rotate them instead, choose the name and drop the timestamp:

```shell
# upload every backup to db/latest.tgz
dokku-datastore set redis lollipop backup-object-name db/latest
dokku-datastore set redis lollipop backup-timestamp false

# and back to the default name and a timestamp
dokku-datastore set redis lollipop backup-object-name
dokku-datastore set redis lollipop backup-timestamp
```

| `backup-object-name` | `backup-timestamp` | Key |
| --- | --- | --- |
| unset | unset or `true` | `redis-lollipop-<timestamp>.tgz` |
| `db/latest` | unset or `true` | `db/latest-<timestamp>.tgz` |
| unset | `false` | `redis-lollipop.tgz` |
| `db/latest` | `false` | `db/latest.tgz` |

> Without a timestamp each backup replaces the last, unless the bucket has [versioning](https://docs.aws.amazon.com/AmazonS3/latest/userguide/Versioning.html) turned on.

On a versioned bucket, a backup that fails part way removes only what it uploaded, so the previous one stays current. Restore an older one by downloading that version, such as with `aws s3api get-object --version-id`.

The name may hold letters, numbers, dots, dashes, underscores and slashes. It may not start or end with a slash, or hold an empty, `.` or `..` segment.

## Choosing a storage class

Backups that are rarely read can go to a cheaper storage class than the bucket's default:

```shell
# upload backups to infrequent access storage
dokku-datastore set redis lollipop backup-storage-class STANDARD_IA

# and back to the bucket's default
dokku-datastore set redis lollipop backup-storage-class
```

The values are `STANDARD`, `REDUCED_REDUNDANCY`, `STANDARD_IA`, `ONEZONE_IA`, `INTELLIGENT_TIERING`, `GLACIER`, `DEEP_ARCHIVE` and `GLACIER_IR`. An s3 compatible service that does not support one may reject the upload.

These settings are read when a backup runs, so a change applies to the next one, scheduled ones included.

## Backing up every database

A backup holds the database named after the service, the same as `export`. Include the others for one backup, or for every backup:

```shell
# every database in this backup
dokku-datastore backup postgres lollipop my-bucket --all-databases

# every database in every backup, scheduled ones included
dokku-datastore set postgres lollipop backup-all-databases true

# and back to the service's own database
dokku-datastore set postgres lollipop backup-all-databases
```

Restore such a backup with `--all-databases`, since `import` does not tell the two kinds apart:

```shell
dokku-datastore import postgres lollipop --all-databases < backup/export
```

- `--all-databases=false` backs up only the service's own database on a service set to back up every one.
- A datastore that [cannot export every database](exporting-and-importing.md#exporting-every-database) refuses both.
- A Postgres backup of every database holds password hashes, so keep it as safe as the service.

## Checking what is stored

`info` reports the backup settings, so a script can tell whether what it would apply is already in place. Secrets are never printed. Each is reported as a sha256 fingerprint of its value:

| Flag | What it reports |
| --- | --- |
| `--backup-authenticated` | `true` when both the access key id and secret are stored |
| `--backup-access-key-id-fingerprint` | the access key id |
| `--backup-secret-access-key-fingerprint` | the secret access key |
| `--backup-auth-fingerprint` | the two together, empty until both are stored |
| `--backup-encryption-fingerprint` | the passphrase |

Compute the same fingerprint from your own copy to compare:

```shell
# one credential
printf '%s' "$AWS_ACCESS_KEY_ID" | sha256sum

# the pair, which is what --backup-auth-fingerprint reports
printf '%s\n%s' "$AWS_ACCESS_KEY_ID" "$AWS_SECRET_ACCESS_KEY" | sha256sum

# the passphrase
printf '%s' "$PASSPHRASE" | sha256sum
```

A fingerprint is computed with surrounding whitespace trimmed, and is empty when the value is not stored. The region, signature version and endpoint are printed as they are, under `--backup-default-region`, `--backup-signature-version` and `--backup-endpoint-url`.

## See also

- [Scheduled backups](scheduled-backups.md) - running backups from cron, with logs and email
- [Triggers](triggers.md#backup-notifications) - being told when a backup fails
- [Dokku backups](dokku-backups.md) - backing up a service with its settings and links
- [Exporting and importing](exporting-and-importing.md) - what a dump holds
