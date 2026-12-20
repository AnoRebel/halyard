package rvstub

import (
	"net"

	"github.com/pion/stun/v3"
)

// STUN answers STUN binding requests on a loopback UDP port until the
// returned stop is called; it reports each sender's address as seen here.
func STUN() (addr string, stop func(), err error) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			var req stun.Message
			if req.UnmarshalBinary(buf[:n]) != nil || req.Type != stun.BindingRequest {
				continue
			}
			ua := from.(*net.UDPAddr)
			res, err := stun.Build(stun.NewTransactionIDSetter(req.TransactionID), stun.BindingSuccess,
				&stun.XORMappedAddress{IP: ua.IP, Port: ua.Port}, stun.Fingerprint)
			if err == nil {
				pc.WriteTo(res.Raw, from)
			}
		}
	}()
	return pc.LocalAddr().String(), func() { pc.Close() }, nil
}
