# Daikin Broadcast Relay

This is Chowie's Go implementation of the UDP broadcast relay used to discover
Daikin devices across VLANs. It supports the upstream container's options for
relay ID, port, interfaces, multicast groups, source and target overrides, and
debug logging. It preserves sender addresses and uses TTL-based loop
prevention, while refreshing its network sockets when configured host
interfaces change.

The relay is for UDP discovery. It does not carry normal Daikin control traffic;
Home Assistant reaches discovered devices over the routed network.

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

The Go binary reads the Compose environment directly, so the image does not
depend on the upstream Python entrypoint or C-relay image. Command-line flags
remain available for local runs and diagnostics; the process stays in the
foreground for Docker signal handling.

Docker's health check confirms the process is alive; it does not confirm that
discovery packets are reaching or leaving the configured interfaces. Check the
container logs for `relay ready` and the current interface indexes and
addresses.

## GitHub Actions and GHCR

Pull requests run formatting, vet, tests, and an ARM64 image build without
publishing it. Changes on `main` publish `main` and `sha-<commit>` tags to:

```text
ghcr.io/christophersjchow/daikin-broadcast-relay-go
```

Create a stable release by pushing an annotated SemVer tag of the form
`vMAJOR.MINOR.PATCH` from the reviewed `main` commit:

```sh
git checkout main
git pull --ff-only
git tag -a v0.1.0 -m "v0.1.0"
git push origin v0.1.0
```

The release workflow validates the tag, runs the full checks, publishes image
tags `MAJOR.MINOR.PATCH`, `MAJOR.MINOR`, `MAJOR`, and `latest`, then creates a
GitHub Release with generated notes. For example, `v0.1.0` publishes `0.1.0`,
`0.1`, `0`, and `latest`. Development builds from `main` publish `main` and
`sha-<commit>` only. Use `PATCH` for compatible fixes, `MINOR` for compatible
features, and `MAJOR` for incompatible changes. The `0.x` series remains
pre-stable. This workflow accepts stable SemVer tags without a leading zero in
numeric components; prereleases and build metadata are not enabled yet. For
reproducible stack deployments, pin the digest shown in the successful Actions
run alongside the SemVer image tag.

The package inherits this repository's private visibility. Authenticate to
`ghcr.io` on the deployment host with a GitHub token that has `read:packages`
access. Run `docker login ghcr.io` as the account Komodo uses to pull images;
keep the token in the host's Docker credential store and out of Compose and
this repository.

CI runs `gofmt`, `go vet`, and the Go test suite before building an image.
The tests cover command-line configuration, IPv4/UDP packet encoding, and
relay decisions. The raw-socket and VLAN integration path still needs a Linux
host with `NET_RAW`, `NET_ADMIN`, and real VLAN interfaces.

## Compose example

```yaml
services:
  daikin-broadcast-relay:
    image: ghcr.io/christophersjchow/daikin-broadcast-relay-go:0.1.0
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
      INTERFACES: eth0,eth0.30
      DEBUG: "false"
```

`RELAY_ID` must be unique between `1` and `99` for relays that share a network.
`BROADCAST_PORT` is the discovery port to relay. `INTERFACES` lists host
interfaces separated by commas. The optional `MULTICAST_GROUP`, `SPOOF_SOURCE`,
and `TARGET_OVERRIDE` environment variables map to the upstream relay's
corresponding options.

The container needs `NET_RAW` and `NET_ADMIN`. `network_mode: host` is required
so it can see and bind to host VLAN interfaces. Do not add a bridge network or
publish the UDP port through Docker's NAT.

## Host VLAN setup

Create and configure VLAN interfaces on the Linux host before starting the
container. Docker host networking does not create VLAN interfaces for you. The
switch port connected to the host must carry the corresponding tagged VLANs.

For a temporary VLAN 30 example (replace the parent interface and addresses for
your network):

```sh
sudo ip link add link eth0 name eth0.30 type vlan id 30
sudo ip address add 192.168.30.2/24 dev eth0.30
sudo ip link set dev eth0.30 up
ip -d link show dev eth0.30
ip -4 address show dev eth0.30
```

Use the host's persistent network manager (for example, systemd-networkd or
NetworkManager) to recreate the VLAN and its address at boot. Configure the
parent interface and VLAN trunk first, reserve the host's VLAN address, and
allow UDP discovery traffic on `BROADCAST_PORT` through any host firewall.

For a host managed by systemd-networkd, create
`/etc/systemd/network/20-eth0.30.netdev`:

```ini
[NetDev]
Name=eth0.30
Kind=vlan

[VLAN]
Id=30
```

Add the VLAN attachment to the existing `.network` file that manages `eth0`:

```ini
[Network]
VLAN=eth0.30
```

Then create `/etc/systemd/network/30-eth0.30.network`:

```ini
[Match]
Name=eth0.30

[Network]
Address=192.168.30.2/24
```

Use an address reserved for this host. Keep the physical parent and its VLAN
subinterface under the same network manager; systemd-networkd applies the first
matching `.network` file, so merge `VLAN=eth0.30` into the file already used
for `eth0`. See the [systemd.netdev VLAN options](https://freedesktop.org/software/systemd/man/latest/systemd.netdev.html)
and [systemd.network options](https://freedesktop.org/software/systemd/man/latest/systemd.network.html).

Set `INTERFACES` to the actual host interface names, such as `eth0,eth0.30`.
Both interfaces must be up and have IPv4 addresses. Check them with
`ip -d link show` and `ip -4 address show` on the host. The relay logs interface
index and address changes as it recovers.

## Source and license

This implementation follows the behavior and command-line options of
[udp-broadcast-relay-redux](https://github.com/udp-redux/udp-broadcast-relay-redux),
packaged by [AdminCraftsman](https://github.com/AdminCraftsman/udp-broadcast-relay-docker).
The original relay is GPL-2.0; this implementation is also distributed under
GPL-2.0. See [UPSTREAM.md](UPSTREAM.md) and [LICENSE](LICENSE).

## Development

The project uses only the Go standard library. With Go 1.27 installed, run
these checks from this directory:

```sh
gofmt -w .
go vet ./...
go test ./...
```

GitHub Actions runs the formatting check, vet, and tests before it builds or
publishes the ARM64 image.
