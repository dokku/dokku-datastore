# Qdrant

Qdrant is a vector search engine. A service is a single server, whose collections an app makes for itself.

## Creating and linking a service

```shell
dokku-datastore create qdrant lollipop
dokku-datastore link qdrant lollipop playground
```

The app is given an `http://` url in `QDRANT_URL`, with the service's api key as its password. Take the key out of the url and pass it to the client as `api_key`.

- Http is on port 6333 and grpc on 6334. An exposed service has both published.
- The connection is not encrypted.
- There are no users or databases to make.

Qdrant only reads its api key as it starts, so changing it needs `--allow-restart`:

```shell
dokku-datastore set --allow-restart qdrant lollipop password <new-api-key>
```

## Exporting and importing

```shell
dokku-datastore export qdrant lollipop > data.tar
dokku-datastore import qdrant lollipop < data.tar
```

An export is a tar of a snapshot of every collection, with its vectors, payloads, indexes, settings and aliases. An import replaces every collection. It keeps a snapshot of the data while it runs, and puts it back on failure, so the host needs room for both.

## Configuring the server

Any qdrant setting can be given in the environment, named the way qdrant names it. Config options are arguments to qdrant itself. Telemetry is turned off.

```shell
dokku-datastore create qdrant lollipop --custom-env "QDRANT__LOG_LEVEL=DEBUG"
```

## See also

- [Passwords](../passwords.md) - what changing the api key does to linked apps
- [Exposing services](../exposing-services.md) - publishing both ports
- [Backups](../backups.md) - shipping an export to s3
