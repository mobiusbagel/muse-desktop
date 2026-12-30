package bridge

import (
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"musebridge/internal/audit"
)

// IsTailscaleIPv4 reports whether address is in the Tailscale
// CGNAT range 100.64.0.0/10 (second octet 64–127) — the only
// non-loopback addresses the bridge ever binds.
func IsTailscaleIPv4(address string) bool {
	ip := net.ParseIP(address)
	if ip == nil {
		return false
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	return ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127
}

// FindTailscaleAddress returns the first usable Tailscale IPv4
// across all network interfaces, or "" — the port of 0.8.x's
// findTailscaleAddress over os.networkInterfaces().
func FindTailscaleAddress() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch a := addr.(type) {
			case *net.IPNet:
				ip = a.IP
			case *net.IPAddr:
				ip = a.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil && IsTailscaleIPv4(ip4.String()) {
				return ip4.String()
			}
		}
	}
	return ""
}

// Listeners manages the bridge's HTTP listeners: loopback always,
// plus the Tailscale address while remote access is on. A 15 s
// poll re-probes and rebinds (0.8.0's auto-rebind): if Tailscale
// comes up after the service, the tailnet listener binds itself;
// if the address changes or disappears, the listener follows.
// Tailnet bind/unbind events are written to the audit log as app
// events, as in 0.8.x.
type Listeners struct {
	handler http.Handler
	dataDir string

	mu      sync.Mutex
	servers map[string]*http.Server // by host
	boundTS string                  // currently bound Tailscale host, "" if none
	stop    chan struct{}
	stopped bool
}

// NewListeners builds the manager around the bridge handler.
func NewListeners(handler http.Handler, dataDir string) *Listeners {
	return &Listeners{
		handler: handler,
		dataDir: dataDir,
		servers: map[string]*http.Server{},
		stop:    make(chan struct{}),
	}
}

// Start binds loopback immediately, applies the remote-access
// setting, and begins the rebind poll.
func (l *Listeners) Start(remoteAccess bool) {
	l.reconcile(remoteAccess)
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-l.stop:
				return
			case <-ticker.C:
				l.reconcile(remoteAccess)
			}
		}
	}()
}

// reconcile makes the bound set match the desired set.
func (l *Listeners) reconcile(remoteAccess bool) {
	desired := map[string]bool{"127.0.0.1": true}
	var tsAddr string
	if remoteAccess {
		tsAddr = FindTailscaleAddress()
		if tsAddr != "" {
			desired[tsAddr] = true
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	for host, srv := range l.servers {
		if !desired[host] {
			_ = srv.Close()
			delete(l.servers, host)
			if host == l.boundTS {
				l.boundTS = ""
				l.auditEvent("tailnet_listener_unbound", host)
			}
		}
	}
	for host := range desired {
		if _, ok := l.servers[host]; ok {
			continue
		}
		srv := &http.Server{Addr: fmt.Sprintf("%s:%d", host, Port), Handler: l.handler}
		l.servers[host] = srv
		go func(host string, srv *http.Server) {
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				fmt.Printf("[bridge] error on %s:%d: %v\n", host, Port, err)
			}
		}(host, srv)
		if host == tsAddr {
			l.boundTS = host
			l.auditEvent("tailnet_listener_bound", host)
		}
	}
}

func (l *Listeners) auditEvent(event, address string) {
	audit.AppendAudit(l.dataDir, audit.Entry{
		Method:   nil,
		Params:   map[string]any{"event": event, "address": address},
		Decision: "event",
		Outcome:  "ok",
	})
}

// BoundTailscale returns the currently bound Tailscale address,
// or "" (used for the status line).
func (l *Listeners) BoundTailscale() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.boundTS
}

// CloseAll stops the poll and closes every listener.
func (l *Listeners) CloseAll() {
	l.mu.Lock()
	if !l.stopped {
		l.stopped = true
		close(l.stop)
	}
	servers := l.servers
	l.servers = map[string]*http.Server{}
	l.mu.Unlock()
	for _, srv := range servers {
		_ = srv.Close()
	}
}
