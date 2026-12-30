package companion

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// PipeName is the named pipe the session companion connects to.
// The service listens; the companion dials. Byte-mode, newline-
// delimited JSON (see companion.go for the wire shape).
const PipeName = `\\.\pipe\MuseBridgeCompanion`

// CallTimeout caps one delegated call. The companion's own command
// timeouts (30 s CDP, 20 s launch/navigation) sit well under this;
// the cap exists so a wedged companion cannot hang an RPC forever.
const CallTimeout = 180 * time.Second

// HandlerFunc serves one delegated request. It is the companion
// process's dispatcher; ServeConn adapts it to the wire.
type HandlerFunc func(req Request) Response

// ServeConn serves requests on conn until the peer goes away or a
// message fails to decode. Requests are handled one at a time, in
// arrival order — the service serializes its calls the same way.
func ServeConn(conn net.Conn, handler HandlerFunc) {
	defer conn.Close()
	dec := json.NewDecoder(conn)
	enc := json.NewEncoder(conn)
	for {
		var req Request
		if err := dec.Decode(&req); err != nil {
			return
		}
		resp := handler(req)
		if err := enc.Encode(resp); err != nil {
			return
		}
	}
}

// PipeClient is the service-side Client: it forwards delegated
// calls to whichever companion is currently connected to the pipe.
// With no companion connected it answers exactly like Null — the
// 0.8.x "not available in this run" behavior — so the service is
// fully functional (fs/shell) before the companion ever starts.
type PipeClient struct {
	mu     sync.Mutex // serializes calls: one request in flight
	connMu sync.Mutex
	conn   net.Conn
	enc    *json.Encoder
	dec    *json.Decoder
}

// NewPipeClient returns a PipeClient with no companion attached.
func NewPipeClient() *PipeClient { return &PipeClient{} }

// Attach registers a freshly accepted companion connection,
// replacing (and closing) any previous one — a companion restart
// must not leave the service talking to a corpse.
func (c *PipeClient) Attach(conn net.Conn) {
	c.connMu.Lock()
	old := c.conn
	c.conn = conn
	c.enc = json.NewEncoder(conn)
	c.dec = json.NewDecoder(conn)
	c.connMu.Unlock()
	if old != nil {
		old.Close()
	}
}

// Detach drops conn if it is the current connection (a read/write
// failure or a clean peer close).
func (c *PipeClient) Detach(conn net.Conn) {
	c.connMu.Lock()
	if c.conn == conn {
		c.conn = nil
		c.enc = nil
		c.dec = nil
	}
	c.connMu.Unlock()
}

// Connected reports whether a companion is currently attached.
// The service does not surface this in 1.0; it exists for tests
// and future diagnostics.
func (c *PipeClient) Connected() bool {
	c.connMu.Lock()
	defer c.connMu.Unlock()
	return c.conn != nil
}

func (c *PipeClient) current() (net.Conn, *json.Encoder, *json.Decoder) {
	c.connMu.Lock()
	defer c.connMu.Unlock()
	return c.conn, c.enc, c.dec
}

// Call forwards one delegated method to the companion and returns
// its result, translating the wire response back into the Client
// contract (ToolError on a tool-level failure).
func (c *PipeClient) Call(method string, params map[string]any) (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	conn, enc, dec := c.current()
	if conn == nil {
		return Null{}.Call(method, params)
	}
	if params == nil {
		params = map[string]any{}
	}
	_ = conn.SetReadDeadline(time.Now().Add(CallTimeout))
	defer conn.SetReadDeadline(time.Time{})

	if err := enc.Encode(Request{Method: method, Params: params}); err != nil {
		c.Detach(conn)
		return nil, &ToolError{Code: "tool_failed", Message: "The session companion disconnected."}
	}
	var resp Response
	if err := dec.Decode(&resp); err != nil {
		c.Detach(conn)
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) {
			return nil, &ToolError{Code: "tool_failed", Message: "The session companion disconnected."}
		}
		return nil, &ToolError{Code: "tool_failed", Message: "The session companion did not answer in time."}
	}
	if !resp.OK {
		if resp.Error != nil {
			return nil, &ToolError{Code: resp.Error.Code, Message: resp.Error.Message}
		}
		return nil, &ToolError{Code: "tool_failed", Message: "The session companion reported an unnamed error."}
	}
	return resp.Result, nil
}
