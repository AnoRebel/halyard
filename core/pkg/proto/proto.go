// Package proto defines the rendezvous, signaling, and relay protocol spoken
// between Halyard devices and halyard-server. It is the one definition that
// the server, the browser app, and mobile apps implement; the developer
// guide describes it language-neutrally.
//
// Control messages are JSON objects sent as WebSocket text frames, with a
// flat envelope: {"v": 1, "type": "...", "id": "..."} plus the message's own
// fields. Byte values ([]byte) are standard base64. A message with another
// "v" is rejected.
package proto

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Version is the protocol version this package speaks.
const Version = 1

// AuthLabel prefixes what a device signs to answer a Challenge.
const AuthLabel = "halyard/rendezvous/v1"

// MaxRelayFrame is the largest binary frame a relay forwards.
const MaxRelayFrame = 1 << 20

// MaxMessage is the largest control message accepted.
const MaxMessage = 64 << 10

var (
	// ErrVersion is returned for a message of another protocol version.
	ErrVersion = errors.New("proto: unsupported protocol version")
	// ErrUnknownType is returned for a message type this version does not
	// define.
	ErrUnknownType = errors.New("proto: unknown message type")
)

// Message is any protocol message.
type Message interface{ msgType() string }

// Envelope is the part every message carries.
type Envelope struct {
	V    int    `json:"v"`
	Type string `json:"type"`
	// ID matches a reply to its request (set by the requester, echoed by the
	// server). Optional.
	ID string `json:"id,omitempty"`
}

// Server → device, first message on a connection.
type Challenge struct {
	Nonce []byte `json:"nonce"`
	// TokenRequired is set when the instance admin requires an instance
	// token in Auth.
	TokenRequired bool `json:"token_required,omitempty"`
}

// Device → server: proves the device key. Sig is Ed25519 over AuthLabel ‖
// Challenge.Nonce. Anonymous devices use a throwaway key.
type Auth struct {
	Key   []byte `json:"key"`
	Sig   []byte `json:"sig"`
	Token string `json:"token,omitempty"` // instance token, if required
	// Anonymous says the key is throwaway: the server then keeps nothing
	// that names it once it disconnects (no logs, usage or drop sender).
	Anonymous bool `json:"anonymous,omitempty"`
}

// Server → device: authenticated.
type Welcome struct {
	DeviceID string `json:"device_id"`
	// STUN is the server's STUN address (host:port), for learning this
	// device's public UDP address. Empty when the server runs none.
	STUN string `json:"stun,omitempty"`
}

// Device → server: where this device can be reached, replacing earlier
// registrations. Endpoints are "transport:host:port" (e.g. "quic:203.0.113.5:47474").
type Register struct {
	Endpoints []string `json:"endpoints"`
	// Transports lists the device-addressed transports this device accepts
	// ("webrtc" for a browser); empty means the core's (punch, relay, webrtc).
	Transports []string `json:"transports,omitempty"`
}

// Device → server: find a device by ID.
type Lookup struct {
	DeviceID string `json:"device_id"`
}

// Server → device: a device's registration (reply to Lookup or TicketRedeem).
type Peer struct {
	DeviceID   string   `json:"device_id"`
	Key        []byte   `json:"key"`
	Online     bool     `json:"online"`
	Endpoints  []string `json:"endpoints,omitempty"`
	Transports []string `json:"transports,omitempty"`
}

// Device → server: issue a short-lived ticket others can redeem for this
// device's registration.
type TicketIssue struct {
	TTLSeconds int `json:"ttl_seconds,omitempty"` // server applies its own bounds
	// Code asks for a one-shot code slot: a short decimal number (1-4
	// digits) instead of a random token, removed when this device
	// disconnects. It locates the device; the code's secret part never
	// reaches the server.
	Code bool `json:"code,omitempty"`
}

// Server → device: the issued ticket.
type Ticket struct {
	Ticket  string    `json:"ticket"`
	Expires time.Time `json:"expires"`
}

// Device → server: redeem a ticket; answered with Peer.
type TicketRedeem struct {
	Ticket string `json:"ticket"`
}

// Signal kinds.
const (
	SignalOffer     = "offer"     // WebRTC SDP offer
	SignalAnswer    = "answer"    // WebRTC SDP answer
	SignalCandidate = "candidate" // WebRTC ICE candidate
	SignalPunch     = "punch"     // hole-punch coordination (PunchData)
)

// Device ↔ device through the server. The sender sets To; the server sets
// From to the authenticated sender before forwarding.
type Signal struct {
	To   string          `json:"to,omitempty"`
	From string          `json:"from,omitempty"`
	Kind string          `json:"kind"`
	Data json.RawMessage `json:"data"`
}

// PunchData is a Signal of kind "punch": the sender's candidate public
// addresses and when it starts sending probes.
type PunchData struct {
	Session string    `json:"session"`
	Addrs   []string  `json:"addrs"`
	At      time.Time `json:"at"`
}

// Device → server: allocate a relay for a session with peer. Mode is the
// session's encryption mode as the client declares it; the server refuses
// anything but "e2e".
type RelayOpen struct {
	Session string `json:"session"`
	Peer    string `json:"peer"`
	Mode    string `json:"mode"`
}

// Server → both devices: connect to URL with Token (Authorization: Bearer)
// to join the relay; binary frames are then forwarded unchanged.
type RelayReady struct {
	Session string `json:"session"`
	URL     string `json:"url"`
	Token   string `json:"token"`
}

// Error codes.
const (
	CodeBadRequest   = "bad_request"
	CodeUnauthorized = "unauthorized"
	CodeForbidden    = "forbidden" // e.g. relay for a non-e2e session
	CodeNotFound     = "not_found"
	CodeRateLimited  = "rate_limited"
	CodeQuota        = "quota_exceeded" // a byte, time, or concurrency limit of the server
	CodeVersion      = "version"
	CodeInternal     = "internal" // the server failed; try again later
)

// Server → device: a request failed (ID names it) or the connection is
// being closed.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// Device → server: reserve a store-and-forward drop of Size bytes (the
// encrypted drop as produced by the core). Recipient, a device ID, makes it
// a sealed drop that DropList shows to that device; "" makes a link drop,
// reachable by anyone who has its ID. The server clamps TTLSeconds.
type DropCreate struct {
	Size       int64  `json:"size"`
	Recipient  string `json:"recipient,omitempty"`
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
}

// Server → device: the reserved drop. Upload with tus-style requests to URL
// (HEAD for the offset, PATCH with Upload-Offset to append) carrying
// Authorization: Bearer Token; download with GET URL once complete.
type DropCreated struct {
	ID      string    `json:"drop"`
	URL     string    `json:"url"`
	Token   string    `json:"token"`
	Expires time.Time `json:"expires"`
}

// Device → server: list complete drops sealed to this device.
type DropList struct{}

// DropInfo describes one drop in Drops.
type DropInfo struct {
	ID      string    `json:"drop"`
	URL     string    `json:"url"`
	From    string    `json:"from"` // uploading device ID
	Size    int64     `json:"size"`
	Expires time.Time `json:"expires"`
}

// Server → device: reply to DropList.
type Drops struct {
	Drops []DropInfo `json:"drops"`
}

// Device → server: delete a drop this device uploaded or that is sealed to
// it; answered with DropDeleted.
type DropDelete struct {
	ID string `json:"drop"`
}

// Server → device: the drop is gone.
type DropDeleted struct {
	ID string `json:"drop"`
}

func (Challenge) msgType() string    { return "challenge" }
func (Auth) msgType() string         { return "auth" }
func (Welcome) msgType() string      { return "welcome" }
func (Register) msgType() string     { return "register" }
func (Lookup) msgType() string       { return "lookup" }
func (Peer) msgType() string         { return "peer" }
func (TicketIssue) msgType() string  { return "ticket_issue" }
func (Ticket) msgType() string       { return "ticket" }
func (TicketRedeem) msgType() string { return "ticket_redeem" }
func (Signal) msgType() string       { return "signal" }
func (RelayOpen) msgType() string    { return "relay_open" }
func (RelayReady) msgType() string   { return "relay_ready" }
func (Error) msgType() string        { return "error" }
func (DropCreate) msgType() string   { return "drop_create" }
func (DropCreated) msgType() string  { return "drop_created" }
func (DropList) msgType() string     { return "drop_list" }
func (Drops) msgType() string        { return "drops" }
func (DropDelete) msgType() string   { return "drop_delete" }
func (DropDeleted) msgType() string  { return "drop_deleted" }

// Type returns the wire type name of m.
func Type(m Message) string { return m.msgType() }

var types = map[string]func() Message{
	"challenge":     func() Message { return &Challenge{} },
	"auth":          func() Message { return &Auth{} },
	"welcome":       func() Message { return &Welcome{} },
	"register":      func() Message { return &Register{} },
	"lookup":        func() Message { return &Lookup{} },
	"peer":          func() Message { return &Peer{} },
	"ticket_issue":  func() Message { return &TicketIssue{} },
	"ticket":        func() Message { return &Ticket{} },
	"ticket_redeem": func() Message { return &TicketRedeem{} },
	"signal":        func() Message { return &Signal{} },
	"relay_open":    func() Message { return &RelayOpen{} },
	"relay_ready":   func() Message { return &RelayReady{} },
	"error":         func() Message { return &Error{} },
	"drop_create":   func() Message { return &DropCreate{} },
	"drop_created":  func() Message { return &DropCreated{} },
	"drop_list":     func() Message { return &DropList{} },
	"drops":         func() Message { return &Drops{} },
	"drop_delete":   func() Message { return &DropDelete{} },
	"drop_deleted":  func() Message { return &DropDeleted{} },
}

// Encode returns m as one JSON message with the envelope (id may be empty).
func Encode(m Message, id string) ([]byte, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	env, _ := json.Marshal(Envelope{V: Version, Type: m.msgType(), ID: id})
	if string(body) == "{}" {
		return env, nil
	}
	// Splice: {"v":1,"type":"x","id":"y"} + {"field":...} → one flat object.
	return append(append(env[:len(env)-1], ','), body[1:]...), nil
}

// Decode parses one message. It returns ErrVersion for another protocol
// version and ErrUnknownType (with the envelope) for a type it does not
// know, which a receiver may ignore.
func Decode(b []byte) (Envelope, Message, error) {
	if len(b) > MaxMessage {
		return Envelope{}, nil, fmt.Errorf("proto: message of %d bytes exceeds %d", len(b), MaxMessage)
	}
	var env Envelope
	if err := json.Unmarshal(b, &env); err != nil {
		return Envelope{}, nil, fmt.Errorf("proto: %w", err)
	}
	if env.V != Version {
		return env, nil, fmt.Errorf("%w: %d (this side speaks %d)", ErrVersion, env.V, Version)
	}
	mk, ok := types[env.Type]
	if !ok {
		return env, nil, fmt.Errorf("%w %q", ErrUnknownType, env.Type)
	}
	m := mk()
	if err := json.Unmarshal(b, m); err != nil {
		return env, nil, fmt.Errorf("proto: %s: %w", env.Type, err)
	}
	return env, m, nil
}

// SDPData is a Signal of kind "offer" or "answer": a complete WebRTC session
// description (non-trickle: every ICE candidate is in the SDP), for the
// signaling session Session.
type SDPData struct {
	Session string `json:"session"`
	SDP     string `json:"sdp"`
}
