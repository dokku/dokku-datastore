# Link networks

Every link between a service and an app has a Docker network of its own. This page explains how it works and what to do when Docker cannot make one.

## How a link reaches the service

A link's network is named for the service and the app, such as `dokku.postgres.lollipop.playground`. The service joins it as `dokku-postgres-lollipop`, which is the host in the url the app is given.

One network per link keeps apps apart: two apps linked to the same service cannot reach each other through it. The network is internal, so joining it changes neither container's route to anything else. Docker's older `--link` option did a similar job, but it is deprecated and Docker 30.0 removes it.

```shell
dokku-datastore link postgres lollipop playground

# the service and the app's containers are on the network
docker network inspect dokku.postgres.lollipop.playground

# removes the network, and the app's running containers lose the service
dokku-datastore unlink postgres lollipop playground --no-restart
```

- The app's running containers join when it is linked, and every container Dokku makes for the app afterwards joins as it is made.
- The network is made before anything is recorded, so a `link` that cannot get one fails and changes nothing.
- `unlink` takes the service away from running containers straight away, even with `--no-restart`.
- A network that goes missing is made again before the app is built, released or started, and whenever one of its containers is made.
- A container on the host network cannot join. It is warned about and left as it is.

Each container that joins says so in the deploy output, since nothing in the app's Docker options shows the link:

```text
       Attaching container 0123abcd4567 to network dokku.postgres.lollipop.playground for the link to postgres service lollipop
```

## Moving a docker link onto a network

An app linked by an old release still uses a docker link, and keeps working until Docker 30.0. Updating the plugin does not move it, but does name the apps to move:

```text
 !     Service lollipop is linked to apps playground and metabase over deprecated docker links, which Docker 30.0 removes
 !     Move them onto networks with: dokku postgres:link-migrate lollipop
```

`link-migrate` moves every app linked to a service, or the one you name:

```shell
# every app linked to the service
dokku-datastore link-migrate postgres lollipop

# only playground
dokku-datastore link-migrate postgres lollipop playground
```

- Nothing is restarted and the app's config does not change, since the service answers to the same host on the network.
- The app's running containers keep the docker link they started with until they are next restarted.
- An app that cannot be moved keeps its docker link and is reported along with why. The others are still moved.
- Running it for an app that was already moved puts it back on its network, which repairs one that went missing.

An app that reads the `DOKKU_POSTGRES_LOLLIPOP_*` variables a docker link provides should read `DATABASE_URL` instead. Docker 29.0 stopped setting them by default.

## Running out of address pools

Every link uses a network, as does every [exposed service](exposing-services.md) on Docker's default bridge. Docker's default address pools hold about 31, so a host with many of them runs out:

```text
 !     Unable to create network dokku.postgres.lollipop.playground for the link to app playground: docker has no address pool left to create it from
 !     Give docker smaller pools by adding this to /etc/docker/daemon.json:
 !       "default-address-pools": [{"base": "172.16.0.0/12", "size": 24}]
 !     then restart docker with: sudo systemctl restart docker (a reload does not apply it)
 !     Set "live-restore": true and run sudo systemctl reload docker first to keep containers running across the restart
 !     See https://github.com/dokku/dokku-datastore/blob/main/docs/link-networks.md#running-out-of-address-pools
```

The message says `Unable to recreate network` for one that went missing, and names the ambassador for an exposed service.

Give Docker smaller pools, so that it can make more of them. The setting needs Docker restarted, which stops every container unless `live-restore` is on. `live-restore` only needs a reload, so turn it on first.

1. Add `"live-restore": true` to `/etc/docker/daemon.json`, then reload Docker:

   ```shell
   sudo systemctl reload docker
   ```

2. Add the address pools, so that the file holds both settings:

   ```json
   {
     "live-restore": true,
     "default-address-pools": [
       {"base": "172.16.0.0/12", "size": 24}
     ]
   }
   ```

3. Restart Docker:

   ```shell
   sudo systemctl restart docker
   ```

4. Run the command that failed again.

The new pools only apply to networks made after the restart. Existing networks keep their subnets.

## See also

- [Linking apps](linking-apps.md) - what a link sets on the app
- [Exposing services](exposing-services.md) - reaching a service from outside Docker
- [Command reference](command-reference.md#link-migrate) - the arguments `link-migrate` takes
