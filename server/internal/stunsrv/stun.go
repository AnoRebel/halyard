// Package stunsrv answers STUN binding requests (RFC 8489), so devices learn
// their public UDP address for hole punching.
package stunsrv

import (
	"context"
	"net"

	"github.com/pion/stun/v3"
)

// Serve answers binding requests on pc until ctx ends; it closes pc.
func Serve(ctx context.Context, pc net.PacketConn) error {
	go func() { <-ctx.Done(); pc.Close() }()
	buf := make([]byte, 1500)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		var req stun.Message
		if req.UnmarshalBinary(buf[:n]) != nil || req.Type != stun.BindingRequest {
			continue
		}
		ua, ok := from.(*net.UDPAddr)
		if !ok {
			continue
		}
		res, err := stun.Build(stun.NewTransactionIDSetter(req.TransactionID), stun.BindingSuccess,
			&stun.XORMappedAddress{IP: ua.IP, Port: ua.Port}, stun.Fingerprint)
		if err == nil {
			pc.WriteTo(res.Raw, from)
		}
	}
}
