package transport

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

// ALPN is the QUIC application protocol of Halyard sessions.
const ALPN = "halyard/1"

// Stream headers: the first byte the dialer writes on its stream. QUIC only
// tells the listener about a stream once data arrives; the byte also says
// what the stream is for and versions it.
const (
	streamHeader = 1 // a session
	probeHeader  = 2 // an identity probe (see IsProbe)
)

// closeGrace is how long a closed Conn keeps its QUIC connection, so data
// already written (and the FIN) is delivered and acknowledged. Closing a QUIC
// connection at once would drop it, unlike TCP.
const closeGrace = 3 * time.Second

// QUIC is a direct QUIC transport: one QUIC connection and one stream per
// Conn. TLS certificates are self-signed and not verified; devices are
// authenticated by the session handshake, which signs the TLS channel
// binding (see secure.ChannelBinder). Name labels the path ("lan", and
// overlay transports reuse it with their own name).
type QUIC struct {
	name string
	// ListenPacket opens the UDP socket for a dial or a migration; nil
	// means a fresh socket on all interfaces, any port. (Tests use it to
	// simulate a network change.)
	ListenPacket func() (net.PacketConn, error)
}

// migrateTimeout bounds probing a new path before Migrate gives up.
const migrateTimeout = 3 * time.Second

// ErrNoMigration is returned by Migrate on a Conn that cannot move: the
// listener's side (QUIC migration is started by the dialer) or a socket
// shared with other connections (hole punching).
var ErrNoMigration = errors.New("connection cannot migrate")

// Migrator is a Conn that can move to a new network path without
// interrupting its stream.
type Migrator interface {
	Migrate(ctx context.Context) error
}

// NewQUIC returns a QUIC transport named name.
func NewQUIC(name string) *QUIC { return &QUIC{name: name} }

func (q *QUIC) Name() string { return q.name }
func (q *QUIC) Relay() bool  { return false }

func quicConfig() *quic.Config {
	return &quic.Config{KeepAlivePeriod: 10 * time.Second, MaxIdleTimeout: 30 * time.Second}
}

func selfSigned() (tls.Certificate, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(365 * 24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}, nil
}

// Listen listens on the UDP address addr ("" means all interfaces, any port).
func (q *QUIC) Listen(ctx context.Context, addr string) (net.Listener, error) {
	if addr == "" {
		addr = ":0"
	}
	tlsConf, err := serverTLS()
	if err != nil {
		return nil, err
	}
	ln, err := quic.ListenAddr(addr, tlsConf, quicConfig())
	if err != nil {
		return nil, fmt.Errorf("%s transport: %w", q.name, err)
	}
	return newQUICListener(ln), nil
}

func serverTLS() (*tls.Config, error) {
	cert, err := selfSigned()
	if err != nil {
		return nil, err
	}
	return &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{ALPN}, MinVersion: tls.VersionTLS13}, nil
}

func clientTLS() *tls.Config {
	return &tls.Config{InsecureSkipVerify: true, NextProtos: []string{ALPN}, MinVersion: tls.VersionTLS13}
}

func newQUICListener(ln *quic.Listener) *quicListener {
	l := &quicListener{ln: ln, conns: make(chan net.Conn), done: make(chan struct{})}
	go l.run()
	return l
}

// openStream opens the Conn's stream on a dialed connection and writes its
// header; on failure it closes the connection.
func openStream(ctx context.Context, conn *quic.Conn, header byte) (net.Conn, error) {
	s, err := conn.OpenStreamSync(ctx)
	if err == nil {
		_, err = s.Write([]byte{header})
	}
	if err != nil {
		conn.CloseWithError(0, "")
		return nil, err
	}
	return newStreamConn(conn, s, false), nil
}

// Dial connects to the UDP address addr for a session.
func (q *QUIC) Dial(ctx context.Context, addr string) (net.Conn, error) {
	return q.dial(ctx, addr, streamHeader)
}

// DialProbe connects to addr for an identity probe: the listener's side of
// the Conn reports IsProbe.
func (q *QUIC) DialProbe(ctx context.Context, addr string) (net.Conn, error) {
	return q.dial(ctx, addr, probeHeader)
}

func (q *QUIC) dial(ctx context.Context, addr string, header byte) (net.Conn, error) {
	ua, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	s := &sockets{listen: q.ListenPacket}
	tr, err := s.add()
	if err != nil {
		return nil, err
	}
	conn, err := tr.Dial(ctx, ua, clientTLS(), quicConfig())
	if err != nil {
		s.close()
		return nil, err
	}
	c, err := openStream(ctx, conn, header)
	if err != nil {
		s.close()
		return nil, err
	}
	sc := c.(*streamConn)
	sc.socks = s
	return sc, nil
}

// sockets are the UDP sockets a dialed connection has used: the first, and
// one per migration. All stay open until the connection closes (closing a
// quic.Transport ends every connection that was registered on it).
type sockets struct {
	listen func() (net.PacketConn, error)
	mu     sync.Mutex
	trs    []*quic.Transport
}

func (s *sockets) add() (*quic.Transport, error) {
	listen := s.listen
	if listen == nil {
		listen = func() (net.PacketConn, error) { return net.ListenUDP("udp", nil) }
	}
	pc, err := listen()
	if err != nil {
		return nil, err
	}
	tr := &quic.Transport{Conn: pc}
	s.mu.Lock()
	s.trs = append(s.trs, tr)
	s.mu.Unlock()
	return tr, nil
}

func (s *sockets) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, tr := range s.trs {
		tr.Close()
		tr.Conn.Close() // quic-go leaves sockets it did not open
	}
	s.trs = nil
}

// IsProbe reports whether c was accepted for an identity probe rather than
// a session.
func IsProbe(c net.Conn) bool {
	s, ok := c.(*streamConn)
	return ok && s.probe
}

type quicListener struct {
	ln    *quic.Listener
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (l *quicListener) run() {
	for {
		c, err := l.ln.Accept(context.Background())
		if err != nil {
			l.Close()
			return
		}
		// A peer that never opens its stream must not hold up others.
		go func() {
			ctx, cancel := context.WithTimeout(c.Context(), 30*time.Second)
			defer cancel()
			s, err := c.AcceptStream(ctx)
			if err != nil {
				c.CloseWithError(1, "no stream")
				return
			}
			var h [1]byte
			if _, err := io.ReadFull(s, h[:]); err != nil || (h[0] != streamHeader && h[0] != probeHeader) {
				c.CloseWithError(1, "unsupported stream header")
				return
			}
			select {
			case l.conns <- newStreamConn(c, s, h[0] == probeHeader):
			case <-l.done:
				c.CloseWithError(0, "")
			}
		}()
	}
}

func (l *quicListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *quicListener) Close() error {
	l.once.Do(func() { close(l.done); l.ln.Close() })
	return nil
}

func (l *quicListener) Addr() net.Addr { return l.ln.Addr() }

type streamConn struct {
	*quic.Stream
	conn    *quic.Conn
	probe   bool
	socks   *sockets   // the dialer's own sockets; nil on the listener's side
	migrate sync.Mutex // one Migrate at a time
	writing sync.Mutex // held by Write; Close waits for it
	once    sync.Once  // Close; sync.Once makes concurrent callers wait
}

// Migrate moves the connection to a fresh UDP socket (a new local address
// and port, e.g. after the device changed networks): it probes the new path
// and switches to it, and the stream continues without a gap. On error the
// connection stays on its old path.
func (c *streamConn) Migrate(ctx context.Context) error {
	if c.socks == nil {
		return ErrNoMigration
	}
	c.migrate.Lock()
	defer c.migrate.Unlock()
	tr, err := c.socks.add()
	if err != nil {
		return err
	}
	p, err := c.conn.AddPath(tr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, migrateTimeout)
	defer cancel()
	if err := p.Probe(ctx); err != nil {
		p.Close()
		return fmt.Errorf("probing the new path: %w", err)
	}
	return p.Switch()
}

func newStreamConn(c *quic.Conn, s *quic.Stream, probe bool) *streamConn {
	return &streamConn{Stream: s, conn: c, probe: probe}
}

func (c *streamConn) LocalAddr() net.Addr  { return c.conn.LocalAddr() }
func (c *streamConn) RemoteAddr() net.Addr { return c.conn.RemoteAddr() }

// ChannelBinding implements secure.ChannelBinder with a TLS exporter value.
func (c *streamConn) ChannelBinding() ([]byte, error) {
	st := c.conn.ConnectionState().TLS
	return st.ExportKeyingMaterial("EXPORTER-halyard-channel-binding", nil, 32)
}

// Write writes to the stream. A Write that waits (the peer reads slowly)
// returns an error when Close is called.
func (c *streamConn) Write(b []byte) (int, error) {
	c.writing.Lock()
	defer c.writing.Unlock()
	return c.Stream.Write(b)
}

// Close finishes the write side (FIN after queued data), then waits up to
// closeGrace for the peer's FIN, which it sends only after reading what it
// needed, and only then closes the QUIC connection. So when Close returns,
// what was written has been delivered and the process may exit (closing a
// QUIC connection, or exiting, drops undelivered data, unlike TCP). A Read
// blocked in another goroutine returns by the same deadline. Every call
// waits for the first to finish.
func (c *streamConn) Close() error {
	c.once.Do(func() {
		// quic-go's Close must not run during a Write, which could then wait
		// forever: end that Write first.
		c.Stream.SetWriteDeadline(time.Now())
		c.writing.Lock()
		c.Stream.Close()
		c.writing.Unlock()
		c.Stream.SetReadDeadline(time.Now().Add(closeGrace))
		io.Copy(io.Discard, c.Stream) // until the peer's FIN, an error, or the grace
		c.conn.CloseWithError(0, "")
		if c.socks != nil {
			c.socks.close()
		}
	})
	return nil
}

var _ net.Conn = (*streamConn)(nil)
