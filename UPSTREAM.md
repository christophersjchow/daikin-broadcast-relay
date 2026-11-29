# Upstream notes

This Go implementation follows the CLI and UDP packet behavior used by the
upstream Docker wrapper and adds interface refresh after host network changes.
The published image is built from this source with a standalone Alpine runtime;
it does not include the upstream C binary or Python entrypoint.

- Original daemon: [`udp-redux/udp-broadcast-relay-redux`](https://github.com/udp-redux/udp-broadcast-relay-redux)
- Docker packaging source used as a reference: [`AdminCraftsman/udp-broadcast-relay-docker`](https://github.com/AdminCraftsman/udp-broadcast-relay-docker/tree/39b35143821b6bec2c40f121c8b9991c823ecca3)
- Packaging source commit: `39b35143821b6bec2c40f121c8b9991c823ecca3`
- License: GPL-2.0; see `LICENSE`.

The original daemon snapshots interface indexes, addresses, and output sockets
at process startup. This implementation polls the configured Linux interfaces
and refreshes those sockets and multicast memberships when that state changes.
