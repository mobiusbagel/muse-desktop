// Package bridge is the HTTP transport: the same handler on every
// listener (loopback always; the machine's Tailscale IPv4 when
// remote access is on — never a wildcard, LAN, or public address).
//
// Wire behavior is 0.8.x's, unchanged:
//
//	GET  /health   open; {app, version, bridge, storage}
//	GET  /storage  token required; {folder, usedBytes}
//	POST /rpc      token required; {method, params} in,
//	               {ok:true,result} / {ok:false,error{code,message}} out
//
// HTTP status: 200 for tool-level outcomes, 400 for a malformed
// body, 401 for a missing/wrong token, 404 for unknown paths, 413
// for a body over 10 MB.
package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"musebridge/internal/audit"
	"musebridge/internal/auth"
	"musebridge/internal/rpc"
)

// Port is the bridge port (unchanged from 0.8.x).
const Port = 47631

// maxBodyBytes is the /rpc request body cap: 10 MB.
const maxBodyBytes = 10 * 1024 * 1024

// Version is the bridge version reported by /health.
const Version = "1.0.2"

// Deps wires the transport to the app.
type Deps struct {
	// Token returns the current bridge token.
	Token func() string
	// HandleRPC executes one RPC call (the rpc package's Handler).
	HandleRPC func(method string, params map[string]any) (any, error)
	// StorageInfo returns the /storage payload.
	StorageInfo func() (map[string]any, error)
	// OnAuthFailure is called when /rpc rejects a token (0.8.x
	// audited it with method null).
	OnAuthFailure func()
	// DataDir receives the connection log + status updates.
	DataDir string
	// Status tracks received requests (may be nil).
	Status *audit.Status
}

// Handler is the bridge HTTP handler.
type Handler struct {
	deps Deps
}

// New builds the handler.
func New(deps Deps) *Handler { return &Handler{deps: deps} }

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	OK     bool       `json:"ok"`
	Result any        `json:"result,omitempty"`
	Error  *errorBody `json:"error,omitempty"`
}

// marshalJSON encodes without HTML escaping, matching the byte
// shape of 0.8.x's JSON.stringify output.
func marshalJSON(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return []byte(`{"ok":false,"error":{"code":"internal","message":"encode failure"}}`)
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}

func sendJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(marshalJSON(v))
}

func (h *Handler) authorized(r *http.Request) bool {
	if h.deps.Token == nil {
		return false
	}
	return auth.Matches(r.Header.Get("X-Bridge-Token"), h.deps.Token())
}

func (h *Handler) recordConn(r *http.Request, rpcMethod, authState string, status int) {
	audit.AppendConn(h.deps.DataDir, audit.ConnEntry{
		Remote:    r.RemoteAddr,
		Method:    r.Method,
		Path:      r.URL.Path,
		RPCMethod: rpcMethod,
		Auth:      authState,
		Status:    status,
	})
	if h.deps.Status != nil {
		h.deps.Status.Record(h.deps.DataDir, rpcMethod)
	}
}

// statusWriter captures the response status for the connection log.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	return w.ResponseWriter.Write(p)
}

// ServeHTTP implements the whole route set.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sw := &statusWriter{ResponseWriter: w}
	rpcMethod := ""
	authState := "open"
	defer func() {
		status := sw.status
		if status == 0 {
			status = 200
		}
		h.recordConn(r, rpcMethod, authState, status)
	}()

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/health":
		sendJSON(sw, http.StatusOK, map[string]any{
			"app":     "Muse Bridge",
			"version": Version,
			"bridge":  "live",
			"storage": "ok",
		})
		return

	case r.Method == http.MethodGet && r.URL.Path == "/storage" && h.deps.StorageInfo != nil:
		authState = "rejected"
		if !h.authorized(r) {
			sendJSON(sw, http.StatusUnauthorized, rpcResponse{OK: false, Error: &errorBody{
				Code: "unauthorized", Message: "Missing or wrong X-Bridge-Token."}})
			return
		}
		authState = "ok"
		info, err := h.deps.StorageInfo()
		if err != nil {
			sendJSON(sw, http.StatusInternalServerError, rpcResponse{OK: false, Error: &errorBody{
				Code: "storage_unavailable", Message: err.Error()}})
			return
		}
		sendJSON(sw, http.StatusOK, info)
		return

	case r.Method == http.MethodPost && r.URL.Path == "/rpc" && h.deps.HandleRPC != nil:
		authState = "rejected"
		if !h.authorized(r) {
			if h.deps.OnAuthFailure != nil {
				h.deps.OnAuthFailure()
			}
			sendJSON(sw, http.StatusUnauthorized, rpcResponse{OK: false, Error: &errorBody{
				Code: "unauthorized", Message: "Missing or wrong X-Bridge-Token."}})
			return
		}
		authState = "ok"
		raw, err := readBody(r)
		if err != nil {
			if err == errTooLarge {
				sendJSON(sw, http.StatusRequestEntityTooLarge, rpcResponse{OK: false, Error: &errorBody{
					Code: "payload_too_large", Message: fmt.Sprintf("Request body exceeds %d bytes", maxBodyBytes)}})
			} else {
				sendJSON(sw, http.StatusInternalServerError, rpcResponse{OK: false, Error: &errorBody{
					Code: "internal", Message: err.Error()}})
			}
			return
		}
		var body struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			sendJSON(sw, http.StatusBadRequest, rpcResponse{OK: false, Error: &errorBody{
				Code: "bad_json", Message: "Request body is not valid JSON."}})
			return
		}
		if body.Method == "" {
			sendJSON(sw, http.StatusBadRequest, rpcResponse{OK: false, Error: &errorBody{
				Code: "bad_request", Message: "Body must be {method, params}."}})
			return
		}
		rpcMethod = body.Method
		params := map[string]any{}
		if len(body.Params) > 0 {
			_ = json.Unmarshal(body.Params, &params)
		}
		result, err := h.deps.HandleRPC(body.Method, params)
		if err != nil {
			code := "tool_failed"
			var rpcErr *rpc.Error
			if errors.As(err, &rpcErr) {
				code = rpcErr.Code
			}
			sendJSON(sw, http.StatusOK, rpcResponse{OK: false, Error: &errorBody{Code: code, Message: err.Error()}})
			return
		}
		sendJSON(sw, http.StatusOK, rpcResponse{OK: true, Result: result})
		return

	default:
		sendJSON(sw, http.StatusNotFound, rpcResponse{OK: false, Error: &errorBody{
			Code: "not_found", Message: fmt.Sprintf("No such route: %s %s", r.Method, r.URL.Path)}})
		return
	}
}

var errTooLarge = fmt.Errorf("request body too large")

func readBody(r *http.Request) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBodyBytes {
		return nil, errTooLarge
	}
	return data, nil
}
