# OpenSearch

OpenSearch is the AWS fork of elasticsearch. An opensearch service has a password and can hold more users, and can be exported, cloned and backed up, none of which an elasticsearch service can.

## Creating and linking a service

```shell
dokku-datastore create opensearch lollipop
dokku-datastore link opensearch lollipop playground
```

The app is given an `http://` url with its credentials in `OPENSEARCH_URL`. The connection is not encrypted. A new service runs opensearch 3. Create one on 2 with `--image-version`, and a later upgrade to 3 reads its data in place.

## Choosing plugins

The image ships many plugins that start slowly and that a single server rarely needs, such as machine learning, anomaly detection and cross-cluster replication. A new service leaves them out, which starts it about a fifth sooner.

It runs alerting, custom codecs, geospatial, index management, the job scheduler, knn, notifications, observability, the reports scheduler, security, sql and the system templates. Choose another list when you create a service, or later:

```shell
dokku-datastore create opensearch lollipop --enabled-plugins opensearch-index-management,opensearch-knn,opensearch-security
dokku-datastore info opensearch lollipop --enabled-plugins

# every plugin the image ships
dokku-datastore set --allow-restart opensearch lollipop enabled-plugins all

# and back to the plugins a new service runs
dokku-datastore set --allow-restart opensearch lollipop enabled-plugins
```

- A plugin is run along with the ones it extends, such as `opensearch-ml` with `opensearch-skills`.
- The security plugin always runs, since the service's accounts depend on it.
- A change needs the container made again, which `--allow-restart` does.

## Configuring the server

The configuration is in the service's `config` directory, copied from the image without overwriting files already there. The exception is `jvm.options`, which is replaced with the image's own when the container is made after an upgrade, so do not keep edits in it. Put java options of your own in a file ending in `.options` in `config/jvm.options.d`, which is read when the service is restarted. Set the heap with the [service memory](../container-settings.md#datastore-memory) instead:

```shell
dokku-datastore set --allow-restart opensearch lollipop service-memory 1024
```

## Exporting and importing

```shell
dokku-datastore export opensearch lollipop > data.tar
dokku-datastore import opensearch lollipop < data.tar
```

An export is a tar of a snapshot of every index and data stream an app made, along with index templates, component templates and ingest pipelines. Users are left out, though a clone is given its source's.

An import replaces every index and data stream. It keeps a copy of the data while it runs, and puts it back on failure, so the host needs room for both.

## See also

- [Datastore memory](../container-settings.md#datastore-memory) - sizing the heap
- [Databases and users](../databases-and-users.md) - what an added user can do
- [Cloning and resetting](../cloning-and-resetting.md) - which indices a reset keeps
