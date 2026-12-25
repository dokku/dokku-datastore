# Passwords

A service's passwords are generated when it is created and handed to linked apps in their url. This page covers choosing your own, changing one, and checking one without printing it.

## Choosing a password

Pass `--password`, or `--root-password` for a datastore whose administrator has a password of its own:

```shell
dokku-datastore create mysql lollipop --password <password> --root-password <root-password>
```

A datastore with no use for a flag refuses it before anything is created, rather than starting on a password nobody was told about. Postgres and redis have no root password, for instance, and memcached and elasticmq have no password at all.

## Changing a password

The datastore keeps its password as well as `dokku-datastore`, so editing the service's `PASSWORD` file alone changes nothing the datastore checks. `set` changes it in the datastore, then on disk, then in every linked app:

```shell
dokku-datastore set postgres lollipop password <new-password>
dokku-datastore set mysql lollipop root-password <new-root-password>

# the linked apps are given the new url without being restarted
dokku-datastore set --no-restart postgres lollipop password <new-password>
```

Whether the service restarts depends on the datastore:

| Datastore | How the password changes |
| --- | --- |
| postgres, mysql, mariadb, mongo, rabbitmq, couchdb, omnisci, opensearch, kafka, artemis, cassandra, etcd, documentdb, gel, neo4j, redis, valkey, seaweedfs, vernemq | While the service runs. The service has to be running. |
| nats, meilisearch, qdrant, clickhouse, graphite, typesense, and seaweedfs's root password | The service is stopped and started, so `--allow-restart` is needed. |

- `--allow-restart` is about the service, and `--no-restart` about its apps.
- Linked apps have the password replaced in the url they hold, keeping the scheme and anything after the url.
- Where a config file holds the password, such as the `requirepass` line of `redis.conf`, that is updated too.
- Setting the password a service already has does nothing.
- A password cannot be cleared, and may only hold letters, digits, `.`, `_`, `~` and `-`, since it is written into urls, config files and statements as it is.

A user made with `create-user` has its password [changed with `set-user-password`](databases-and-users.md#changing-a-users-password).

## Checking a password without printing it

`info` never prints a password on its own. It reports a sha256 fingerprint, so a script can tell whether the password it would set is already in place:

```shell
dokku-datastore info mysql lollipop --password-fingerprint
dokku-datastore info mysql lollipop --root-password-fingerprint
```

Compare it with one computed from your own copy:

```shell
printf '%s' "$PASSWORD" | sha256sum
```

A fingerprint is empty for a password the datastore does not have. The url in `info --dsn` does hold the password.

## How passwords are kept out of the process list

Every user on a host can read the arguments of every process through `ps`. A process's environment is readable only by the user it runs as. `dokku-datastore` therefore never passes a password as an argument, either to Docker or to a datastore's own tools. Each tool is given it another way it can read, such as its environment, a config file on a descriptor, or its stdin.

This does not cover the commands you type. A password passed to `create --password` or `set` is an argument of that command, and may be kept in your shell's history.

## See also

- [Linking apps](linking-apps.md) - how apps are given the url
- [Databases and users](databases-and-users.md) - users beside the service's own
- [Writing definitions](writing-definitions.md#secrets) - how a datastore declares its passwords
