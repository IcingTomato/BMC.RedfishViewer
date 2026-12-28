package kvm

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/io/key"
	"github.com/gorilla/websocket"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/kvm/codec"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
)

const (
	maxMessageBytes = 64 * 1024 * 1024
	maxFrameBytes   = 32 * 1024 * 1024
	ivtpHdrSize     = 8
)

// Packet represents a decoded IVTP control or data packet.
type Packet struct {
	Type    uint16
	Status  uint16
	Payload []byte
}

// FrameBufferReassembler accumulates incoming IVTP packets into full packets.
type PacketReader struct {
	buf []byte
	off int
}

// Append adds raw WebSocket payload bytes.
func (r *PacketReader) Append(chunk []byte) {
	r.buf = append(r.buf, chunk...)
}

// Next extracts the next complete IVTP packet, if available.
func (r *PacketReader) Next() (Packet, bool, error) {
	if len(r.buf)-r.off < ivtpHdrSize {
		return Packet{}, false, nil
	}
	size := binary.LittleEndian.Uint32(r.buf[r.off+2 : r.off+6])
	if size > maxMessageBytes {
		return Packet{}, false, fmt.Errorf("IVTP packet exceeds allowed size: %d", size)
	}
	total := int(size) + ivtpHdrSize
	if len(r.buf)-r.off < total {
		return Packet{}, false, nil
	}
	pktType := binary.LittleEndian.Uint16(r.buf[r.off : r.off+2])
	status := binary.LittleEndian.Uint16(r.buf[r.off+6 : r.off+8])
	var payload []byte
	if size > 0 {
		payload = make([]byte, size)
		copy(payload, r.buf[r.off+8:r.off+total])
	}
	r.off += total
	if r.off == len(r.buf) {
		r.buf = r.buf[:0]
		r.off = 0
	} else if r.off >= 81920 {
		n := copy(r.buf, r.buf[r.off:])
		r.buf = r.buf[:n]
		r.off = 0
	}
	return Packet{Type: pktType, Status: status, Payload: payload}, true, nil
}

// EncodePacket serializes an IVTP header + payload.
func EncodePacket(pktType uint16, payload []byte, status uint16) []byte {
	out := make([]byte, ivtpHdrSize+len(payload))
	binary.LittleEndian.PutUint16(out[0:2], pktType)
	binary.LittleEndian.PutUint32(out[2:6], uint32(len(payload)))
	binary.LittleEndian.PutUint16(out[6:8], status)
	copy(out[ivtpHdrSize:], payload)
	return out
}

// Client is a pure-Go MegaRAC SP-X IVTP native KVM client using the in-process ASPEED codec.
// It runs cleanly on Linux, Windows, and macOS without external decoder binaries.
type Client struct {
	rf      *redfish.Client
	input   *InputState
	onFrame func()
	onState func(string)

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	writeMu sync.Mutex
	conn    *websocket.Conn
	isText  bool

	httpMu     sync.Mutex
	httpClient *http.Client
	csrf       string

	validated    atomic.Bool
	inputAllowed atomic.Bool
	videoStarted atomic.Bool
	failed       atomic.Bool

	// Triple-buffered RGBA ring so the frame currently being uploaded to GPU
	// is never overwritten by the next decoded frame.
	frameMu   sync.RWMutex
	frameRing [3]*image.RGBA
	frameSlot int
	frameSeq  uint64
	width     int
	height    int
	closeOnce sync.Once
}

// NewClient constructs a native KVM client bound to an existing Redfish client's host & TLS settings.
func NewClient(rf *redfish.Client, onFrame func(), onState func(string)) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{
		rf:      rf,
		input:   NewInputState(),
		onFrame: onFrame,
		onState: onState,
		ctx:     ctx,
		cancel:  cancel,
		done:    make(chan struct{}),
	}
	c.inputAllowed.Store(true)
	return c
}

// Start launches the connection/reconnect/decode loop in a background goroutine.
func (c *Client) Start() {
	go c.run()
}

// Close cancels the lifetime context FIRST, cleanly tears down WebSocket & HTTP session,
// and waits briefly for the background goroutine to finish.
func (c *Client) Close() {
	c.closeOnce.Do(func() {
		c.cancel()
		c.disconnectActive()
		select {
		case <-c.done:
		case <-time.After(3 * time.Second):
		}
	})
}

// LatestFrame returns the current front RGBA frame, dimensions, and monotonic sequence number.
func (c *Client) LatestFrame() (*image.RGBA, int, int, uint64) {
	c.frameMu.RLock()
	defer c.frameMu.RUnlock()
	return c.frameRing[c.frameSlot], c.width, c.height, c.frameSeq
}

// SendKey sends a USB HID key transition if validated and input is allowed.
func (c *Client) SendKey(name key.Name, down bool) {
	if !c.validated.Load() || !c.inputAllowed.Load() {
		return
	}
	pkt := c.input.SetKey(name, down)
	if pkt == nil {
		return
	}
	_ = c.sendRaw(pkt)
}

// ReleaseAllKeys releases any stuck modifiers or keys (e.g. on focus loss).
func (c *Client) ReleaseAllKeys() {
	pkts := c.input.ReleaseAllPackets()
	if !c.validated.Load() || !c.inputAllowed.Load() {
		return
	}
	for _, p := range pkts {
		_ = c.sendRaw(p)
	}
}

// SendCtrlAltDel injects Ctrl+Alt+Delete into the remote host.
func (c *Client) SendCtrlAltDel() {
	if !c.validated.Load() || !c.inputAllowed.Load() {
		return
	}
	down, up := c.input.BuildCtrlAltDel()
	_ = c.sendRaw(down)
	go func() {
		timer := time.NewTimer(80 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
			_ = c.sendRaw(up)
		case <-c.ctx.Done():
		}
	}()
}

// SendMouse sends an absolute USB HID mouse report.
func (c *Client) SendMouse(buttons byte, x, y uint16, wheel int8) {
	if !c.validated.Load() || !c.inputAllowed.Load() {
		return
	}
	pkt := c.input.MousePacket(buttons, x, y, wheel)
	_ = c.sendRaw(pkt)
}

func (c *Client) setState(msg string) {
	if c.onState != nil {
		c.onState(msg)
	}
}

func (c *Client) run() {
	defer close(c.done)
	defer c.disconnectActive()
	defer func() {
		if r := recover(); r != nil {
			c.failed.Store(true)
			c.setState(fmt.Sprintf("Native KVM stopped unexpectedly: %v", r))
		}
	}()

	const maxAttempts = 3
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if c.ctx.Err() != nil {
			return
		}
		if attempt > 1 {
			c.setState(fmt.Sprintf("Reconnecting (%d/%d)…", attempt, maxAttempts))
		}
		connCtx, cancelConn := context.WithCancel(c.ctx)
		err := c.runOnce(connCtx, cancelConn)
		cancelConn()
		c.disconnectActive()
		if err == nil || c.ctx.Err() != nil {
			return
		}
		if !isTransient(err) || attempt >= maxAttempts {
			c.failed.Store(true)
			c.setState("Native KVM connection failed: " + err.Error())
			return
		}
		delay := 3 * time.Second
		if attempt == 2 {
			delay = 8 * time.Second
		}
		c.setState(fmt.Sprintf("Connection incomplete. Retrying in %d seconds (%d/%d)…", int(delay.Seconds()), attempt+1, maxAttempts))
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-c.ctx.Done():
			timer.Stop()
			return
		}
	}
}

func (c *Client) runOnce(connCtx context.Context, cancelConn context.CancelFunc) error {
	hsTimeout := max(45*time.Second, time.Duration(c.rf.Settings.TimeoutSeconds*float64(time.Second)))
	hsCtx, hsCancel := context.WithTimeout(connCtx, hsTimeout)
	defer hsCancel()

	reader := &PacketReader{}
	if err := c.connect(hsCtx, reader); err != nil {
		return err
	}

	// Ensure keepAlive stops immediately whenever readFrames exits.
	var kaWG sync.WaitGroup
	kaCtx, kaCancel := context.WithCancel(connCtx)
	kaWG.Add(1)
	go func() {
		defer kaWG.Done()
		c.keepAlive(kaCtx)
	}()

	readErr := c.readFrames(connCtx, reader)
	kaCancel()
	cancelConn()
	kaWG.Wait()
	return readErr
}

func (c *Client) connect(ctx context.Context, reader *PacketReader) error {
	c.setState("Creating BMC session…")
	jar, _ := cookiejar.New(nil)
	transport := &http.Transport{
		TLSClientConfig:     c.rf.TLSConfig(),
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   false,
		TLSNextProto:        make(map[string]func(string, *tls.Conn) http.RoundTripper),
		IdleConnTimeout:     30 * time.Second,
	}
	httpClient := &http.Client{
		Jar:       jar,
		Transport: transport,
		Timeout:   time.Duration(c.rf.Settings.TimeoutSeconds * float64(time.Second)),
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	form := url.Values{
		"username": {c.rf.Settings.UserName},
		"password": {c.rf.Settings.Password},
	}
	loginURL := c.rf.BaseURL.String() + "/api/session"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, loginURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "BMC-RedfishViewer-NativeKvm/2.0.0")

	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	var loginMap map[string]any
	_ = json.Unmarshal(body, &loginMap)
	csrf, _ := loginMap["CSRFToken"].(string)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || strings.TrimSpace(csrf) == "" {
		return &permanentError{msg: fmt.Sprintf("Web login failed (HTTP %d)", resp.StatusCode)}
	}

	c.httpMu.Lock()
	c.httpClient = httpClient
	c.csrf = csrf
	c.httpMu.Unlock()

	c.setState("Requesting KVM video session token…")
	tokReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.rf.BaseURL.String()+"/api/kvm/token", nil)
	if err != nil {
		return err
	}
	tokReq.Header.Set("Accept", "application/json")
	tokReq.Header.Set("X-CSRFTOKEN", csrf)
	tokReq.Header.Set("User-Agent", "BMC-RedfishViewer-NativeKvm/2.0.0")
	tokResp, err := httpClient.Do(tokReq)
	if err != nil {
		return err
	}
	tokBody, _ := io.ReadAll(io.LimitReader(tokResp.Body, 1<<20))
	tokResp.Body.Close()
	var tokMap map[string]any
	_ = json.Unmarshal(tokBody, &tokMap)
	token, _ := tokMap["token"].(string)
	if tokResp.StatusCode < 200 || tokResp.StatusCode >= 300 || strings.TrimSpace(token) == "" {
		return &permanentError{msg: fmt.Sprintf("Failed to get KVM token (HTTP %d)", tokResp.StatusCode)}
	}
	clientIP, _ := tokMap["client_ip"].(string)
	serverIP, _ := tokMap["server_ip"].(string)
	if serverIP == "" {
		serverIP = c.rf.BaseURL.Hostname()
	}

	wsScheme := "ws"
	if strings.EqualFold(c.rf.BaseURL.Scheme, "https") {
		wsScheme = "wss"
	}
	wsURL := &url.URL{
		Scheme: wsScheme,
		Host:   c.rf.BaseURL.Host,
		Path:   "/kvm",
	}
	headers := http.Header{}
	headers.Set("Origin", c.rf.BaseURL.Scheme+"://"+c.rf.BaseURL.Host)
	basic := base64.StdEncoding.EncodeToString([]byte(c.rf.Settings.UserName + ":" + c.rf.Settings.Password))
	headers.Set("Authorization", "Basic "+basic)

	dialer := websocket.Dialer{
		TLSClientConfig:  c.rf.TLSConfig(),
		Jar:              jar,
		Subprotocols:     []string{"binary", "base64"},
		HandshakeTimeout: 20 * time.Second,
	}
	c.setState("Connecting to native IVTP WebSocket…")
	wsConn, _, err := dialer.DialContext(ctx, wsURL.String(), headers)
	if err != nil {
		return err
	}
	wsConn.SetReadLimit(maxMessageBytes)

	c.writeMu.Lock()
	c.conn = wsConn
	c.isText = !strings.EqualFold(wsConn.Subprotocol(), "binary")
	c.writeMu.Unlock()

	c.setState("WebSocket connected. Waiting for the BMC to accept the session…")
	accepted, err := c.receivePacket(ctx, wsConn, reader)
	if err != nil {
		return err
	}
	if accepted.Type != 23 {
		return &permanentError{msg: fmt.Sprintf("Expected CONNECTION_ALLOWED (23), received %d", accepted.Type)}
	}

	c.setState("Validating native KVM session…")
	validation, err := buildValidation(token, clientIP, serverIP)
	if err != nil {
		return &permanentError{msg: err.Error()}
	}
	var handshake bytes.Buffer
	handshake.Write(EncodePacket(58, nil, 1))
	handshake.Write(EncodePacket(18, validation, 1))
	handshake.Write(EncodePacket(6, nil, 0))
	if err := c.sendRaw(handshake.Bytes()); err != nil {
		return err
	}

	for {
		pkt, err := c.receivePacket(ctx, wsConn, reader)
		if err != nil {
			return err
		}
		switch pkt.Type {
		case 32:
			if err := c.handleSharingPacket(pkt); err != nil {
				return err
			}
		case 19:
			if len(pkt.Payload) == 0 || pkt.Payload[0] != 1 {
				return &permanentError{msg: fmt.Sprintf("BMC rejected the video session (%X)", pkt.Payload)}
			}
			c.validated.Store(true)
			c.setState("Native KVM connected. Receiving video…")
			return nil
		case 8:
			return &permanentError{msg: fmt.Sprintf("BMC closed the KVM session with status %d", pkt.Status)}
		}
	}
}

func (c *Client) readFrames(ctx context.Context, reader *PacketReader) error {
	c.writeMu.Lock()
	wsConn := c.conn
	c.writeMu.Unlock()
	if wsConn == nil {
		return errors.New("WebSocket not connected")
	}

	decoder := codec.New()
	var frameBuf []byte
	var lastDecodeWarn time.Time

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		pkt, err := c.receivePacket(ctx, wsConn, reader)
		if err != nil {
			return err
		}
		switch pkt.Type {
		case 25:
			if len(pkt.Payload) < 2 {
				continue
			}
			fragment := binary.LittleEndian.Uint16(pkt.Payload[0:2])
			if (fragment & 0x7FFF) == 0 {
				frameBuf = frameBuf[:0]
			}
			chunk := pkt.Payload[2:]
			if len(frameBuf)+len(chunk) > maxFrameBytes {
				frameBuf = frameBuf[:0]
				c.setState("Dropped oversized video frame; resyncing…")
				continue
			}
			if len(frameBuf) == 0 && !c.videoStarted.Swap(true) {
				c.setState("Receiving native video fragments. Decoding…")
			}
			frameBuf = append(frameBuf, chunk...)
			complete := (fragment & 0x8000) != 0
			if len(frameBuf) >= 86 {
				compSize := int(int32(binary.LittleEndian.Uint32(frameBuf[69:73])))
				if compSize < 0 || compSize > maxFrameBytes {
					frameBuf = frameBuf[:0]
					continue
				}
				if len(frameBuf) == compSize+86 {
					complete = true
				} else if len(frameBuf) > compSize+86 {
					frameBuf = frameBuf[:0]
					continue
				}
			}
			if complete {
				c.frameMu.RLock()
				nextSlot := (c.frameSlot + 1) % len(c.frameRing)
				dst := c.frameRing[nextSlot]
				c.frameMu.RUnlock()

				decoded, derr := decoder.DecodeIntoRGBA(frameBuf, dst)
				frameBuf = frameBuf[:0]
				if derr != nil {
					if time.Since(lastDecodeWarn) > 2*time.Second {
						lastDecodeWarn = time.Now()
						c.setState("Skipped corrupted video frame: " + derr.Error())
					}
					continue
				}
				c.frameMu.Lock()
				c.frameRing[nextSlot] = decoded
				c.frameSlot = nextSlot
				c.width = decoded.Bounds().Dx()
				c.height = decoded.Bounds().Dy()
				c.frameSeq++
				c.frameMu.Unlock()
				if c.onFrame != nil {
					c.onFrame()
				}
			}
		case 9:
			c.setState("BMC reports no video signal")
		case 12, 13, 14, 15:
			// Explicitly disable input when BMC requires unimplemented HID encryption.
			c.inputAllowed.Store(false)
			c.setState(fmt.Sprintf("Keyboard/mouse encryption required (packet %d, status %d). Input disabled.", pkt.Type, pkt.Status))
		case 32, 50:
			if err := c.handleSharingPacket(pkt); err != nil {
				return err
			}
		case 57:
			_ = c.sendPacket(57, nil, 0)
		case 39:
			_ = c.sendPacket(11, nil, 1)
		case 8:
			return &permanentError{msg: fmt.Sprintf("BMC closed the KVM session with status %d", pkt.Status)}
		}
	}
}

func (c *Client) handleSharingPacket(pkt Packet) error {
	step := pkt.Status & 0xFF
	answer := (pkt.Status >> 8) & 0xFF
	switch step {
	case 1:
		c.setState("Another client is requesting KVM control")
	case 2:
		c.setState("Another KVM session holds control. Waiting for permission…")
	case 4:
		switch answer {
		case 1, 8:
			return &permanentError{msg: "KVM access was denied by the current session. Close the other viewer and try again."}
		case 2, 6:
			c.inputAllowed.Store(false)
			c.setState("KVM view-only access granted. Keyboard and mouse are disabled.")
		case 0, 3:
			c.inputAllowed.Store(true)
			c.setState("KVM control granted")
		}
	case 6:
		if answer == 0 {
			c.inputAllowed.Store(true)
			c.setState("KVM control granted")
		}
	}
	return nil
}

func (c *Client) receivePacket(ctx context.Context, conn *websocket.Conn, reader *PacketReader) (Packet, error) {
	for {
		pkt, ok, err := reader.Next()
		if err != nil {
			return Packet{}, err
		}
		if ok {
			return pkt, nil
		}
		if dl, has := ctx.Deadline(); has {
			_ = conn.SetReadDeadline(dl)
		} else {
			_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		}
		msgType, data, err := conn.ReadMessage()
		if err != nil {
			return Packet{}, err
		}
		if msgType == websocket.TextMessage {
			decoded, derr := base64.StdEncoding.DecodeString(string(data))
			if derr != nil {
				return Packet{}, derr
			}
			data = decoded
		}
		reader.Append(data)
	}
}

func (c *Client) keepAlive(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := c.sendPacket(57, nil, 0); err != nil {
				return
			}
		}
	}
}

func (c *Client) sendPacket(pktType uint16, payload []byte, status uint16) error {
	return c.sendRaw(EncodePacket(pktType, payload, status))
}

func (c *Client) sendRaw(payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.conn == nil {
		return errors.New("not connected")
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if c.isText {
		enc := base64.StdEncoding.EncodeToString(payload)
		return c.conn.WriteMessage(websocket.TextMessage, []byte(enc))
	}
	return c.conn.WriteMessage(websocket.BinaryMessage, payload)
}

func (c *Client) disconnectActive() {
	c.validated.Store(false)
	c.videoStarted.Store(false)
	c.inputAllowed.Store(true)
	c.input.Reset()

	c.writeMu.Lock()
	conn := c.conn
	c.conn = nil
	c.writeMu.Unlock()
	if conn != nil {
		_ = conn.SetWriteDeadline(time.Now().Add(1 * time.Second))
		_ = conn.WriteMessage(websocket.BinaryMessage, EncodePacket(8, nil, 0))
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "Close KVM"), time.Now().Add(1*time.Second))
		_ = conn.Close()
	}

	c.httpMu.Lock()
	hc := c.httpClient
	csrf := c.csrf
	c.httpClient = nil
	c.csrf = ""
	c.httpMu.Unlock()
	if hc != nil && csrf != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.rf.BaseURL.String()+"/api/session", nil)
		if err == nil {
			req.Header.Set("X-CSRFTOKEN", csrf)
			if resp, err := hc.Do(req); err == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
			}
		}
		cancel()
		hc.CloseIdleConnections()
	}
	if !c.failed.Load() && c.ctx.Err() != nil {
		c.setState("Native KVM disconnected")
	}
}

func buildValidation(token, clientIP, serverIP string) ([]byte, error) {
	body := make([]byte, 438)
	if err := putFixed(body, 1, 129, token); err != nil {
		return nil, err
	}
	if err := putFixed(body, 130, 65, clientIP); err != nil {
		return nil, err
	}
	if err := putFixed(body, 195, 129, "domain/username"); err != nil {
		return nil, err
	}
	if err := putFixed(body, 324, 49, "00-00-00-00-00-00"); err != nil {
		return nil, err
	}
	if err := putFixed(body, 373, 65, serverIP); err != nil {
		return nil, err
	}
	return body, nil
}

func putFixed(target []byte, offset, size int, value string) error {
	b := []byte(value)
	if len(b) > size {
		return fmt.Errorf("KVM session field exceeds protocol length limit")
	}
	copy(target[offset:], b)
	return nil
}

type permanentError struct {
	msg string
}

func (e *permanentError) Error() string { return e.msg }

func isTransient(err error) bool {
	var pe *permanentError
	return !errors.As(err, &pe)
}
