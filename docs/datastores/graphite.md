# Graphite

A graphite service collects and graphs metrics. Its image, `dokku/docker-grafana-graphite`, runs statsd, carbon, graphite-web and grafana together.

## Creating and linking a service

```shell
dokku-datastore create graphite lollipop
dokku-datastore link graphite lollipop playground
```

The app is given a `statsd://` url in `STATSD_URL`, and sends its metrics there.

## Opening grafana

Put grafana behind a vhost of the host's nginx to reach it in a browser:

```shell
dokku-datastore invoke graphite nginx-expose lollipop
```

`nginx-unexpose` takes it back out.

## Dashboards

Grafana starts with two dashboards, in its `Dokku` folder:

- `Graphite` shows carbon and statsd themselves, and has data as soon as the service is up.
- `StatsD` shows the counters, timers and gauges linked apps send, picked out by the first part of each metric's name.

They are written again each time the container is made, so grafana refuses to save a change to one. Save a copy under another name instead. Host metrics need a collector of their own sending to carbon, which the service does not include.

## Exposing the ports

Statsd clients send udp, so the statsd port is published over udp and the rest over tcp:

```shell
dokku-datastore expose graphite lollipop 8125 8126 8080 8081 2003
```

## Configuring carbon

The service's config directory is mounted at `/opt/graphite/conf`, where carbon reads its configuration, and is filled with the files the image ships. A `storage-schemas.conf` you write there takes effect once the container is made again:

```shell
dokku-datastore stop graphite lollipop
dokku-datastore start graphite lollipop
```

## See also

- [Exposing services](../exposing-services.md) - reaching statsd from another host
- [Cloning and resetting](../cloning-and-resetting.md#resetting-a-service) - deleting metrics and keeping dashboards
- [Upgrading from older releases](../upgrading-from-older-releases.md#datastores) - moving a service off grafana 6
