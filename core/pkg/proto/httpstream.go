package proto

import (
	"encoding/binary"
	"errors"
	"io"
)

// HTTP-only mode carries the same frames as the WebSocket connections over
// plain HTTPS, for networks that block WebSockets:
//
//	POST /v1/http/ws                open a control stream (as GET /v1/ws)
//	POST /v1/http/relay             join a relay (Authorization: Bearer TOKEN, as GET /v1/relay)
//	POST /v1/http/s/{id}            send frames; header Halyard-Seq numbers the request
//	GET  /v1/http/s/{id}?after=N    receive the frames after N (long poll)
//	DELETE /v1/http/s/{id}          end the sending direction
//
// Opening answers 201 with the stream ID in Halyard-Stream. Bodies are frames,
// each a 4-byte big-endian length then the bytes. A POST whose Halyard-Seq the
// server already applied is acknowledged again (204) and ignored; a gap is
// 409 with the last applied Halyard-Seq. GET answers 200 with frames and the
// sequence number of the last one in Halyard-Seq, 204 when nothing arrived in
// time, and 410 when the server has closed the stream and every frame was
// received. Frames up to N are acknowledged by asking for after=N, so a lost
// response is simply asked for again.
const (
	HTTPStreamHeader = "Halyard-Stream"
	HTTPSeqHeader    = "Halyard-Seq"
)

// AppendFrame appends one length-prefixed frame to b.
func AppendFrame(b, frame []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, uint32(len(frame)))
	return append(b, frame...)
}

// ReadFrames reads length-prefixed frames until EOF; frames over max are
// refused.
func ReadFrames(r io.Reader, max int) ([][]byte, error) {
	var out [][]byte
	var n [4]byte
	for {
		if _, err := io.ReadFull(r, n[:]); err == io.EOF {
			return out, nil
		} else if err != nil {
			return nil, err
		}
		size := binary.BigEndian.Uint32(n[:])
		if int64(size) > int64(max) {
			return nil, errors.New("proto: frame too large")
		}
		f := make([]byte, size)
		if _, err := io.ReadFull(r, f); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
}
