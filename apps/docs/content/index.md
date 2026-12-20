---
title: Halyard
description: Encrypted, resumable file and text transfer between your devices.
navigation: false
---

# Halyard

Halyard sends files, folders, and text between your own devices. Transfers are
**end-to-end encrypted by default**, **resume** after interruptions and restarts,
and **verify every byte** before a file appears at its destination.

- [Install Halyard](/user-guide/install) and [pair two devices](/user-guide/pairing).
- [Send and receive](/user-guide/sending-and-receiving) files, folders, and text.
- Integrating Halyard into your own software? Start with the
  [developer guide](/developer-guide/embedding).

- Running your own server? See [self-hosting](/self-hosting/deploy).

::note
Devices find each other on the local network (mDNS) and on Tailscale and
NetBird, and connect directly over QUIC. Over the internet they connect
through a Halyard server: directly by hole punching when they can, through
its encrypted relay when they can't.
::
