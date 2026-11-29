# Daikin Broadcast Relay

This is a Go implementation of the UDP broadcast relay used to discover Daikin
devices across VLANs. It supports the upstream relay options for relay ID,
port, interfaces, multicast groups, source and target overrides, and debug
logging. It preserves sender addresses, uses TTL-based loop prevention, and
refreshes its network sockets when configured host interfaces change.

The relay handles UDP discovery only. It does not carry normal Daikin control
traffic.

Runtime logs are newline-delimited JSON written to stdout with Go's standard
`log/slog` package. Each record has `time`, `level`, and `msg` fields; additional
typed attributes describe the event, including interface state and packet
details. `DEBUG=true` enables debug-level packet events.

## How it recovers

The relay checks each configured interface once per second for its Linux
ifindex, administrative and operational state, IPv4 address, prefix, and
broadcast address. If any of those change, it recreates the receive socket,
multicast memberships, and per-interface raw send sockets. If an interface is
missing or not ready, it waits and resumes after the interface returns. A
packet arriving on an unfamiliar ifindex triggers an immediate refresh before
the packet is dropped.

The receiver uses an IPv4 UDP socket with `IP_PKTINFO` and `IP_RECVTTL`. The
relay preserves the original source IP and port by sending a forged IPv4/UDP
packet through a raw socket bound to each other configured interface. A relay
TTL of `RELAY_ID + 64` identifies echoes and prevents loops.

The binary reads Compose environment variables directly and stays in the
foreground for Docker signal handling. The runtime image is distroless and has
no shell. Check the container logs for `relay ready` and current interface
indexes and addresses.

## CI, releases, and GHCR

Pull requests run commit-message linting, Go formatting, `go vet`, tests,
`golangci-lint`, and an amd64/arm64 image build without publishing. Changes to
`main` publish development tags `main` and `sha-<commit>` to:

```text
ghcr.io/christophersjchow/daikin-broadcast-relay
```

The previous `daikin-broadcast-relay-go` image path remains for already
published releases. New releases use the canonical path above. Move existing
stack pins to the new release tag and digest after that image is published.

Every push to `main` automatically creates the next stable SemVer release.
The workflow reads all Conventional Commits since the previous release, creates
the version tag, then uses GoReleaser to publish a GitHub Release, Linux amd64
and arm64 binaries, SHA-256 checksums, and a multi-architecture container
image. No manual tag push is needed.

The highest applicable commit type determines the bump:

- A breaking change (a `!` in the header or a `BREAKING CHANGE:` footer) bumps
  the major version.
- `feat` bumps the minor version.
- `fix` and `perf` bump the patch version.
- Other commit types, including `docs`, `ci`, `test`, and `chore`, also
  bump the patch version so every push to `main` has a release.
- If a push contains several commits, the highest bump wins.

For example, `feat: support another multicast group` creates a minor release,
while `docs: clarify host VLAN setup` creates a patch release. Release tags
use the format `vMAJOR.MINOR.PATCH`. Image tags are
`MAJOR.MINOR.PATCH`, `MAJOR.MINOR`, `MAJOR`, and `latest`. Pin the digest
reported by the successful Actions run in production stacks.

The GoReleaser runtime images use Google Distroless Static Debian 13 for amd64
and arm64. Docker selects the matching image for the host architecture from
the multi-architecture manifest.

GitHub repository visibility and container package visibility are separate. Set
the GHCR package to public in its package settings for anonymous pulls. If you
keep the package private, authenticate to `ghcr.io` on the deployment host
with a GitHub token that has `read:packages` access. Run `docker login ghcr.io`
as the account Komodo uses to pull images; keep the token in the host's Docker
credential store and out of Compose and this repository.

Conventional commit messages are checked in CI. Examples:

```text
feat: support another multicast group
fix: refresh sockets after link changes
docs: clarify host VLAN setup
ci: lint Go and commit messages
```

## Compose example

Replace `1.2.3` with the version you are deploying and pin its digest in a
production stack.

```yaml
services:
  daikin-broadcast-relay:
    image: ghcr.io/christophersjchow/daikin-broadcast-relay:1.2.3
    container_name: daikin-broadcast-relay
    command: []
    restart: always
    network_mode: host
    cap_add:
      - NET_ADMIN
      - NET_RAW
    environment:
      RELAY_ID: "1"
      BROADCAST_PORT: "30050"
      INTERFACES: eth0,eth0.100
      DEBUG: "false"
```

`RELAY_ID` must be unique between `1` and `99` for relays that share a
network. `BROADCAST_PORT` is the discovery port to relay. `INTERFACES` lists
host interfaces separated by commas. The optional `MULTICAST_GROUP`,
`SPOOF_SOURCE`, and `TARGET_OVERRIDE` variables map to the upstream relay's
corresponding options.

The container needs `NET_RAW` and `NET_ADMIN`. `network_mode: host` is
required so it can see and bind to host VLAN interfaces. Do not add a bridge
network or publish the UDP port through Docker's NAT. The image has no shell;
use Docker or Komodo logs for runtime diagnostics.

## Host VLAN setup

Create and configure VLAN interfaces on the Linux host before starting the
container. Docker host networking does not create VLAN interfaces for you. The
switch port connected to the host must carry the corresponding tagged VLANs.

For a temporary VLAN 100 example (replace the parent interface and addresses
for your network):

```sh
sudo ip link add link eth0 name eth0.100 type vlan id 100
sudo ip address add 192.0.2.2/24 dev eth0.100
sudo ip link set dev eth0.100 up
ip -d link show dev eth0.100
ip -4 address show dev eth0.100
```

Use the host's persistent network manager (for example, systemd-networkd or
NetworkManager) to recreate the VLAN and its address at boot. Configure the
parent interface and VLAN trunk first, reserve the host's VLAN address, and
allow UDP discovery traffic on `BROADCAST_PORT` through any host firewall.

For a host managed by systemd-networkd, create
`/etc/systemd/network/20-eth0.100.netdev`:

```ini
[NetDev]
Name=eth0.100
Kind=vlan

[VLAN]
Id=100
```

Add the VLAN attachment to the existing `.network` file that manages `eth0`:

```ini
[Network]
VLAN=eth0.100
```

Then create `/etc/systemd/network/30-eth0.100.network`:

```ini
[Match]
Name=eth0.100

[Network]
Address=192.0.2.2/24
```

Use an address reserved for this host. Keep the physical parent and its VLAN
subinterface under the same network manager; systemd-networkd applies the first
matching `.network` file, so merge `VLAN=eth0.100` into the file already used
for `eth0`. See the [systemd.netdev VLAN options](https://freedesktop.org/software/systemd/man/latest/systemd.netdev.html)
and [systemd.network options](https://freedesktop.org/software/systemd/man/latest/systemd.network.html).

Set `INTERFACES` to the actual host interface names, such as
`eth0,eth0.100`. Both interfaces must be up and have IPv4 addresses. Check
them with `ip -d link show` and `ip -4 address show` on the host. The relay
logs interface index and address changes as it recovers.

## Source and license

This implementation follows the command-line and UDP packet behavior of the
original [udp-broadcast-relay-redux daemon](https://github.com/udp-redux/udp-broadcast-relay-redux)
and adds interface refresh after host network changes. The original daemon
snapshots interface indexes, addresses, and output sockets at process startup;
this implementation polls configured Linux interfaces and refreshes sockets
and multicast memberships when their state changes.

The Docker packaging was informed by
[AdminCraftsman/udp-broadcast-relay-docker](https://github.com/AdminCraftsman/udp-broadcast-relay-docker/tree/39b35143821b6bec2c40f121c8b9991c823ecca3).
This project builds its own Go binary and distroless runtime image; it does not
include the upstream C binary or Python entrypoint. The original relay is
GPL-2.0, and this implementation is also distributed under GPL-2.0. See
[LICENSE](LICENSE).

## Development

The project uses only the Go standard library. With Go 1.27 installed, run:

```sh
gofmt -w .
go vet ./...
go test ./...
golangci-lint run
```

Build a local multi-architecture image with Docker Buildx:

```sh
docker buildx build --platform linux/amd64,linux/arm64 -t daikin-broadcast-relay:dev .
```

GitHub Actions runs formatting, vet, tests, Go linting, and multi-architecture
image builds on changes. Every push to `main` triggers a GoReleaser release.
