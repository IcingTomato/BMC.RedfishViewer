package redfish

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/config"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/hostparse"
)

// HostSession represents one configured BMC connection target.
type HostSession struct {
	Host     string
	UserName string
	IsOnline bool
	Error    string
	Client   *Client
	Service  *Service
}

// StatusText returns a concise connection state string.
func (h *HostSession) StatusText() string {
	if h.IsOnline {
		return "Connected"
	}
	if h.Error == "" {
		return "Offline"
	}
	return h.Error
}

// AppSession manages multiple concurrent BMC connections safely.
type AppSession struct {
	mu          sync.RWMutex
	hosts       []*HostSession
	selectedIdx int
}

// NewAppSession creates an empty session store.
func NewAppSession() *AppSession {
	return &AppSession{selectedIdx: -1}
}

// Hosts returns a snapshot slice of configured hosts.
func (a *AppSession) Hosts() []*HostSession {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]*HostSession, len(a.hosts))
	copy(out, a.hosts)
	return out
}

// SelectedIndex returns the currently active host index (-1 if none).
func (a *AppSession) SelectedIndex() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.selectedIdx
}

// SelectedHost returns the active host session or nil.
func (a *AppSession) SelectedHost() *HostSession {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.selectedIdx < 0 || a.selectedIdx >= len(a.hosts) {
		return nil
	}
	return a.hosts[a.selectedIdx]
}

// CurrentService returns the active host's Redfish Service or nil.
func (a *AppSession) CurrentService() *Service {
	h := a.SelectedHost()
	if h == nil || !h.IsOnline {
		return nil
	}
	return h.Service
}

// SelectHost sets the active host by index and returns it.
func (a *AppSession) SelectHost(idx int) *HostSession {
	a.mu.Lock()
	defer a.mu.Unlock()
	if idx < 0 || idx >= len(a.hosts) {
		return nil
	}
	a.selectedIdx = idx
	return a.hosts[idx]
}

// IsConnected reports whether the selected host is online.
func (a *AppSession) IsConnected() bool {
	h := a.SelectedHost()
	return h != nil && h.IsOnline
}

// ConnectAll parses hosts/credentials and connects concurrently using bounded workers.
func (a *AppSession) ConnectAll(
	ctx context.Context,
	settings config.ConnectionSettings,
	hostInput string,
	credFilePath string,
	onProgress func(ConnectionProgress),
) ([]*HostSession, error) {
	s := settings.Normalize()
	var creds map[string]hostparse.CredentialRecord
	var credOrder []string
	var err error
	if credFilePath != "" {
		creds, credOrder, err = hostparse.ReadCredentials(credFilePath)
		if err != nil {
			return nil, err
		}
	}
	var hosts []string
	if strings.TrimSpace(hostInput) == "" && creds != nil {
		hosts = credOrder
	} else {
		hosts, err = hostparse.Parse(hostInput)
		if err != nil {
			return nil, err
		}
	}
	if creds == nil && s.Password == "" {
		return nil, fmt.Errorf("enter the BMC password or choose a credential file")
	}

	a.DisconnectAll()

	results := make([]*HostSession, len(hosts))
	sem := make(chan struct{}, max(1, s.Workers))
	var completed int64
	var wg sync.WaitGroup

	for i, host := range hosts {
		wg.Add(1)
		go func(idx int, h string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = &HostSession{Host: h, UserName: s.UserName, Error: "Canceled"}
				return
			}

			defer func() {
				cnt := int(atomic.AddInt64(&completed, 1))
				if onProgress != nil {
					onProgress(ConnectionProgress{Completed: cnt, Total: len(hosts), Host: h})
				}
			}()

			hs := s
			canon := hostparse.CanonicalHost(h)
			if creds != nil {
				rec, ok := creds[canon]
				switch {
				case ok && rec.UserName != "" && rec.Password != "":
					hs.UserName = rec.UserName
					hs.Password = rec.Password
				case ok && rec.UserName != "" && s.Password != "":
					hs.UserName = rec.UserName
				case s.Password == "":
					msg := "Host not found in credential file, and no global password was provided"
					if ok {
						msg = fmt.Sprintf("Username or password is empty on line %d of the credential file", rec.LineNumber)
					}
					results[idx] = &HostSession{Host: h, UserName: s.UserName, Error: msg}
					return
				}
			}

			sess := &HostSession{Host: h, UserName: hs.UserName}
			client, cerr := NewClient(h, hs)
			if cerr != nil {
				sess.Error = cerr.Error()
				results[idx] = sess
				return
			}
			svc := NewService(client)
			if _, rerr := svc.Root(ctx, true); rerr != nil {
				sess.Error = rerr.Error()
				client.Close()
				results[idx] = sess
				return
			}
			sess.Client = client
			sess.Service = svc
			sess.IsOnline = true
			results[idx] = sess
		}(i, host)
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		for _, h := range results {
			if h != nil && h.Client != nil {
				h.Client.Close()
			}
		}
		return nil, err
	}

	sel := -1
	for i, h := range results {
		if h != nil && h.IsOnline {
			sel = i
			break
		}
	}
	if sel < 0 && len(results) > 0 {
		sel = 0
	}

	a.mu.Lock()
	a.hosts = results
	a.selectedIdx = sel
	a.mu.Unlock()
	return results, nil
}

// DisconnectAll gracefully closes every Redfish client session.
func (a *AppSession) DisconnectAll() {
	a.mu.Lock()
	old := a.hosts
	a.hosts = nil
	a.selectedIdx = -1
	a.mu.Unlock()

	var wg sync.WaitGroup
	for _, h := range old {
		if h != nil && h.Client != nil {
			wg.Add(1)
			go func(c *Client) {
				defer wg.Done()
				c.Close()
			}(h.Client)
		}
	}
	wg.Wait()
}
