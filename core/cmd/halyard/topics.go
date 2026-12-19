package main

import "github.com/spf13/cobra"

// Help topics: commands without Run, shown by "halyard help <topic>".
func helpTopics() []*cobra.Command {
	return []*cobra.Command{
		{
			Use:   "pairing",
			Short: "How devices pair and why codes work only once",
			Long: `Devices exchange data only with devices they have paired with.

  halyard pair --name laptop        # device 1: shows a code like 4821-0937
  halyard pair 4821-0937 --name pc  # device 2: enters it

The code is checked with SPAKE2: someone watching learns nothing about it,
and both devices sign the exchange with their identity keys. A code works
once (a wrong guess uses it up) and expires after --ttl (5 minutes).
--name is what THIS device calls the other one; use it with --peer.`,
		},
		{
			Use:   "encryption",
			Short: "The e2e, transport, and none encryption modes",
			Long: `Each session has one mode, set with --encrypt:

  e2e        (default) AES-256-GCM between the devices, forward-secret keys
  transport  only the connection's TLS/QUIC encryption
  none       no encryption; needs --yes-unencrypted or a prompt to send,
             and --allow-unencrypted to receive

Only e2e sessions may pass through a relay. Receivers reject a session whose
mode differs from the one agreed for the connection, before writing anything.`,
		},
		{
			Use:   "paths",
			Short: "Where Halyard keeps state and partial files",
			Long: `State directory (--state, HALYARD_STATE; default: <user config dir>/halyard):
  identity.backend, identity.key  device identity (key in the OS keychain when
                                  available, else this 0600 file)
  peers.json                      paired devices
  sessions/<id>/                  unfinished incoming sessions
  outbox/<id>/                    unfinished outgoing sessions (0600)
  daemon.sock, daemon.token       daemon API socket and token (while it runs)

Destination (recv --dest):
  .halyard-part/<id>/             data of an unfinished session; files move to
                                  the destination only after full verification`,
		},
	}
}
