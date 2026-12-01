# `panascais/nats`

[![GitHub Workflow Status](https://img.shields.io/github/actions/workflow/status/panascais-docker/nats/main.yml?branch=master&style=flat-square)](https://github.com/panascais-docker/nats/actions?query=workflow%3Amain)
[![Docker Pulls](https://img.shields.io/docker/pulls/panascais/nats.svg?style=flat-square)](https://hub.docker.com/r/panascais/nats)
[![Docker Stars](https://img.shields.io/docker/stars/panascais/nats.svg?style=flat-square)](https://hub.docker.com/r/panascais/nats)
[![Docker Image Size](https://img.shields.io/docker/image-size/panascais/nats.svg?style=flat-square)](https://hub.docker.com/r/panascais/nats)
[![License](https://img.shields.io/github/license/panascais-docker/nats.svg?style=flat-square)](https://hub.docker.com/r/panascais/nats)

NATS images built from the official [`nats`](https://hub.docker.com/_/nats) scratch and alpine images. They keep upstream's filesystem and `nats-server`, replace the entrypoint with a single Go binary and add a cluster and a supercluster flavor for tests.

| **Tag:**      | **Command:**                      | **NATS Version:** | **Variants:**       | **Flavors:**                       |
| ------------- | --------------------------------- | ----------------- | ------------------- | ---------------------------------- |
| `latest`, `2` | `docker pull panascais/nats`      | `2.15.x`          | **scratch**, alpine | standalone, `-cluster`, `-gateway` |
| `2.15`        | `docker pull panascais/nats:2.15` | `2.15.x`          | **scratch**, alpine | standalone, `-cluster`, `-gateway` |
| `2.14`        | `docker pull panascais/nats:2.14` | `2.14.x`          | **scratch**, alpine | standalone, `-cluster`, `-gateway` |

Every tag is published as `panascais/nats`, `quay.io/panascais/nats` and `ghcr.io/panascais-docker/nats/nats`, built as `<version>[-<variant>][-<flavor>]`, and every combination exists:

| **Part:** | **Values:**                                            | **When left out:**     |
| --------- | ------------------------------------------------------ | ---------------------- |
| version   | `latest`, a major `2`, a line `2.15`, a patch `2.15.3` | always required        |
| variant   | `-scratch`, `-linux`, `-alpine`                        | scratch                |
| flavor    | `-standalone`, `-cluster`, `-gateway`                  | a single `nats-server` |

`-linux` is the same image as `-scratch`, like upstream's `linux` tags. For example `2.15` and `2.15-linux-standalone` are a single server on scratch, `2.15-cluster` a three node cluster on scratch and `2.14.10-alpine-gateway` a supercluster on alpine.

## Usage

```sh
docker run -d -p 4222:4222 -p 8222:8222 panascais/nats -js
```

The standalone flavor behaves like the official image. Without arguments `nats-server` starts with upstream's `nats-server.conf`, arguments starting with `-` go to `nats-server`, so `-js` enables JetStream, and other commands run as given, for example `sh` on alpine. `nats-server` runs as PID 1, so it is fit for production use.

The image adds a `HEALTHCHECK` that sends `PING` to the client port, 4222 unless you pass `-p` or `--port`. It works without the monitoring port, so it also holds when `-js` or other arguments replace the default configuration.

## Cluster and supercluster for tests

The `-cluster` and `-gateway` flavors run several `nats-server` processes inside the one container, connected over the loopback interface. They are ephemeral and meant for tests, not production. Both only turn healthy once every route and gateway is connected and, with `-js`, JetStream has elected a meta leader.

- `-cluster` runs one cluster named `nats` with the servers `n1`, `n2` and `n3`. Each serves clients on its own published port, so tests can target any node.
- `-gateway` runs three clusters `c1`, `c2` and `c3` with three servers each, connected by gateways. The first server of each cluster serves clients on a published port. `-js` enables JetStream in `c3` only, so clients on `c1` and `c2` reach JetStream across the gateways. Only `c1` and `c2` configure gateways, to the clusters after them, and `c3` connects back to both on its own. A fresh JetStream meta group counts every configured route and gateway URL as a peer, so with gateways listed in `c3` its first election would wait for servers that never run JetStream. Every server keeps one outbound gateway connection to each other cluster, to a server it picks at random, so freezing that server cuts its cluster off from the remote one until the connection is declared stale. Gateways ping every 2 seconds and give up after 3 missed pings, so that takes about 8 seconds instead of the 45 seconds of nats-server's defaults. This compresses the failure for tests, while clients and routes keep nats-server's defaults.

| **Port:** | **`-cluster`:** | **`-gateway`:**   |
| --------- | --------------- | ----------------- |
| 4222      | `n1`            | `c1n1`            |
| 4223      | `n2`            | `c2n1`            |
| 4224      | `n3`            | `c3n1`, JetStream |
| 8222      | `n1` monitoring | `c1n1` monitoring |

Every cluster sets `no_advertise`, so clients only use the URL they were given and never the container's internal addresses. That keeps random host port mappings working:

```sh
docker run -d -P panascais/nats:2.15-cluster -js
docker run -d -p 4222-4224:4222-4224 panascais/nats:2.15-gateway -js
```

Arguments go to every server. `-js` and `--jetstream` are handled by the entrypoint instead, so leave ports, `--config` and cluster flags to it. JetStream data lives in `/tmp/nats` and is gone with the container.

With testcontainers, pull the same tag from whichever registry is reachable, for example `ghcr.io/panascais-docker/nats/nats:2.15-gateway`, start it with the command `-js` and expose 4222, 4223 and 4224.

### Node control

Single servers can be frozen, stopped and started again to reproduce failures such as a lost stream leader or quorum. `docker exec` runs the entrypoint, which asks the supervisor in PID 1 over the unix socket `/tmp/nats-control`:

```sh
docker exec <container> nats-entrypoint node pause|resume|stop|start <name>
```

Names are `n1` to `n3` in `-cluster` and `c1n1` to `c3n3` in `-gateway`, unpublished servers included.

| **Command:** | **Allowed from:** | **Does:**                                                              | **Returns once:**               |
| ------------ | ----------------- | ---------------------------------------------------------------------- | ------------------------------- |
| `pause`      | running           | `SIGSTOP`, like a stalled host                                         | the signal is sent              |
| `resume`     | paused            | `SIGCONT`                                                              | the server greets clients again |
| `stop`       | running, paused   | `SIGTERM`, then `SIGCONT` so a paused server can exit                  | the process has exited          |
| `start`      | stopped           | runs the server with the same configuration, ports and JetStream store | the server greets clients again |

| **Exit code:** | **Meaning:**                                                                                     |
| -------------- | ------------------------------------------------------------------------------------------------ |
| 0              | done                                                                                             |
| 1              | no supervisor, as in the standalone flavor, or the server failed to signal or start              |
| 2              | unknown name, the message lists the valid ones                                                   |
| 3              | the command is not allowed in the server's current state, for example `pause` on a paused server |

`docker exec <container> nats-entrypoint node gateways` prints a single JSON line that maps every running server to the server each of its outbound gateways connects to, keyed by the remote cluster, so tests can freeze a server's gateway target on purpose:

```json
{"c1n1":{"c2":"c2n2","c3":"c3n1"},"c1n2":{"c2":"c2n1","c3":"c3n3"},…,"c3n3":{"c1":"c1n2","c2":"c2n1"}}
```

Paused and stopped servers are left out, a cluster is missing while its gateway reconnects, and `-cluster` maps every server to `{}`. It reads `/gatewayz` of every server inside the container, so it also works for the unpublished ones.

Errors are a single line on stderr. A deliberately stopped server keeps the container and the other servers running, while a server that exits on its own still stops the container. The healthcheck asks the supervisor for every server's state, `GET /nodes` on the socket, and only checks the running ones, so the container stays healthy while servers are paused or stopped.

## Build

The repository holds two Go programs in one module:

- `entrypoint/` is the image entrypoint, built into `/usr/local/bin/nats-entrypoint` by the `Dockerfile`.
- `scripts/` builds the images and keeps the upstream pins in `configuration/` current.

```sh
go run ./scripts build 2.15
```

This builds every variant and flavor of a line for the local architecture, pass `--platform linux/amd64` or `--platform linux/arm64` for the other one through emulation. Each image then has to turn healthy and pass smoke tests with and without `-js`: a publish and subscribe across servers, a key value bucket on the standalone server and a replicated stream on the cluster and in `c3` of the supercluster, created through 4222, published to through 4223 and read through 4224. The cluster and the supercluster also pause, stop and start their servers: a paused server stops answering until it is resumed, and stopping the leader of a replicated stream elects a new one and keeps the container running and healthy, while the started server catches up. The supercluster reports the gateway target of `c1n1` as `/gatewayz` does, keeps `c1` connected to `c3` while another `c3` server is paused, and replaces the gateway to a paused target within 15 seconds. `configuration/tags.json` and `configuration/digests.json` pin the upstream images by digest, `configuration/builders.json` pins the `golang` image the `Dockerfile` builds with, and `go run ./scripts update` refreshes them. A new builder digest rebuilds every line.

## Publish

Pushed images carry an `net.panascais.docker.nats.fingerprint` annotation over everything that goes into them: the pins, the `Dockerfile`, `go.mod`, `go.sum`, the entrypoint sources and the tags. GitHub Actions builds and publishes with the shared [toolkit](https://github.com/panascais-docker/toolkit), GHCR first:

1. `plan` compares each line's fingerprints with the annotations on the images published to GHCR and lists the stale lines. A manual or weekly scheduled run of `main` forces every line. The images install no packages of their own and pin the upstream and builder images by digest, so a forced run rebuilds from the same pins and republishes every tag.
2. `build` runs the whole matrix at once and builds every variant and flavor of each stale line natively on an amd64 and an arm64 runner, which push their images by digest to GHCR only. It still signs in to every registry, so base image pulls are authenticated.
3. `publish` merges both digests into the tagged multi-platform images on GHCR.
4. `mirror` copies every tag from GHCR to Docker Hub and Quay by digest, so the images are identical on all three registries. It only reads from GHCR and skips a tag whose digest already matches, which keeps it clear of the Docker Hub pull quota and repairs a previous mirror on the next run.

`main` runs on a push to `master`, every Sunday and on demand. Every 6 hours the `update` workflow refreshes the pins, commits them and runs the same plan, build, publish and mirror, so a new upstream patch is published without a push.

Registry requests that fail with a transient error, such as a 429 burst, a 5xx response or a timeout, are retried inside the job. Every build pulls Docker Hub images, BuildKit included, through `mirror.gcr.io` with the toolkit's `setup-builder` action, and falls back to Docker Hub only when the mirror has not cached an image yet.

## Contributors

- Silas Rech [(silas@panascais.net)](mailto:silas@panascais.net)
- Maximilian Schagginger [(max@panascais.net)](mailto:max@panascais.net)

## Contributing

Interested in contributing to **NATS**? Contributions are welcome, and are accepted via pull requests. Please [review these guidelines](contributing.md) before submitting any pull requests.

## License

Code licensed under [MIT](license), documentation under [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/). NATS itself is licensed under the [Apache License 2.0](https://github.com/nats-io/nats-server/blob/main/LICENSE).
