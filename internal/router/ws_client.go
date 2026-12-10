package router

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"
)

const (
	wsOpContinuation byte = 0x0
	wsOpText         byte = 0x1
	wsOpBinary       byte = 0x2
	wsOpClose        byte = 0x8
	wsOpPing         byte = 0x9
	wsOpPong         byte = 0xA
)

// wsConn is a lightweight RFC 6455 WebSocket client with proxy/SOCKS5/TLS support.
type wsConn struct {
	conn   net.Conn
	br     *bufio.Reader
	wmu    sync.Mutex
	closed bool
}

func dialWebSocket(ctx context.Context, rawURL string, headers http.Header, proxyRaw, noProxy string) (*wsConn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid websocket url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "ws" && scheme != "wss" {
		return nil, fmt.Errorf("unsupported websocket scheme %q", u.Scheme)
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if scheme == "wss" {
			port = "443"
		} else {
			port = "80"
		}
	}
	targetAddr := net.JoinHostPort(host, port)

	rawConn, err := dialProxyAwareConn(ctx, targetAddr, proxyRaw, noProxy)
	if err != nil {
		return nil, err
	}

	if scheme == "wss" {
		tlsConn := tls.Client(rawConn, &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return nil, fmt.Errorf("websocket tls handshake: %w", err)
		}
		rawConn = tlsConn
	}

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		_ = rawConn.Close()
		return nil, err
	}
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)

	reqPath := u.EscapedPath()
	if reqPath == "" {
		reqPath = "/"
	}
	if u.RawQuery != "" {
		reqPath += "?" + u.RawQuery
	}

	var sb strings.Builder
	sb.WriteString("GET ")
	sb.WriteString(reqPath)
	sb.WriteString(" HTTP/1.1\r\n")
	sb.WriteString("Host: ")
	sb.WriteString(u.Host)
	sb.WriteString("\r\n")
	sb.WriteString("Upgrade: websocket\r\n")
	sb.WriteString("Connection: Upgrade\r\n")
	sb.WriteString("Sec-WebSocket-Key: ")
	sb.WriteString(wsKey)
	sb.WriteString("\r\n")
	sb.WriteString("Sec-WebSocket-Version: 13\r\n")
	for k, vals := range headers {
		lk := strings.ToLower(k)
		if lk == "host" || lk == "upgrade" || lk == "connection" || lk == "sec-websocket-key" || lk == "sec-websocket-version" {
			continue
		}
		for _, v := range vals {
			sb.WriteString(k)
			sb.WriteString(": ")
			sb.WriteString(v)
			sb.WriteString("\r\n")
		}
	}
	sb.WriteString("\r\n")

	if deadline, ok := ctx.Deadline(); ok {
		_ = rawConn.SetDeadline(deadline)
	} else {
		_ = rawConn.SetDeadline(time.Now().Add(30 * time.Second))
	}
	if _, err := io.WriteString(rawConn, sb.String()); err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("websocket upgrade write: %w", err)
	}

	br := bufio.NewReaderSize(rawConn, 64*1024)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("websocket upgrade read: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		_ = rawConn.Close()
		return nil, fmt.Errorf("websocket upgrade failed with HTTP %d", resp.StatusCode)
	}
	expectedAccept := computeWSAccept(wsKey)
	if got := strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Accept")); got != expectedAccept {
		_ = rawConn.Close()
		return nil, fmt.Errorf("invalid Sec-WebSocket-Accept")
	}
	_ = rawConn.SetDeadline(time.Time{})

	return &wsConn{conn: rawConn, br: br}, nil
}

func computeWSAccept(key string) string {
	h := sha1.New()
	_, _ = io.WriteString(h, key+"258EAFA5-E914-47DA-95CA-C5AB0DC85B11")
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func dialProxyAwareConn(ctx context.Context, targetAddr, proxyRaw, noProxy string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 20 * time.Second}
	trimmed := strings.TrimSpace(proxyRaw)
	trimmed = strings.TrimPrefix(trimmed, "relay+")
	if trimmed == "" || matchesNoProxy(targetAddr, noProxy) || strings.HasPrefix(strings.ToLower(proxyRaw), "relay+") {
		return dialer.DialContext(ctx, "tcp", targetAddr)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy url: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "socks5", "socks5h":
		var auth *proxy.Auth
		if u.User != nil {
			pw, _ := u.User.Password()
			auth = &proxy.Auth{User: u.User.Username(), Password: pw}
		}
		sd, err := proxy.SOCKS5("tcp", u.Host, auth, proxy.Direct)
		if err != nil {
			return nil, fmt.Errorf("socks5 dialer: %w", err)
		}
		return sd.Dial("tcp", targetAddr)
	case "http", "https":
		pHost := u.Hostname()
		pPort := u.Port()
		if pPort == "" {
			if strings.EqualFold(u.Scheme, "https") {
				pPort = "443"
			} else {
				pPort = "8080"
			}
		}
		pConn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(pHost, pPort))
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(u.Scheme, "https") {
			tc := tls.Client(pConn, &tls.Config{ServerName: pHost, MinVersion: tls.VersionTLS12})
			if err := tc.HandshakeContext(ctx); err != nil {
				_ = pConn.Close()
				return nil, err
			}
			pConn = tc
		}
		var req strings.Builder
		req.WriteString("CONNECT ")
		req.WriteString(targetAddr)
		req.WriteString(" HTTP/1.1\r\nHost: ")
		req.WriteString(targetAddr)
		req.WriteString("\r\n")
		if u.User != nil {
			pw, _ := u.User.Password()
			cred := base64.StdEncoding.EncodeToString([]byte(u.User.Username() + ":" + pw))
			req.WriteString("Proxy-Authorization: Basic ")
			req.WriteString(cred)
			req.WriteString("\r\n")
		}
		req.WriteString("\r\n")
		if _, err := io.WriteString(pConn, req.String()); err != nil {
			_ = pConn.Close()
			return nil, err
		}
		pbr := bufio.NewReader(pConn)
		presp, err := http.ReadResponse(pbr, &http.Request{Method: http.MethodConnect})
		if err != nil {
			_ = pConn.Close()
			return nil, err
		}
		_ = presp.Body.Close()
		if presp.StatusCode != http.StatusOK {
			_ = pConn.Close()
			return nil, fmt.Errorf("proxy CONNECT failed: HTTP %d", presp.StatusCode)
		}
		return pConn, nil
	default:
		return dialer.DialContext(ctx, "tcp", targetAddr)
	}
}

func (c *wsConn) WriteFrame(opcode byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.closed {
		return errors.New("websocket closed")
	}
	var hdr [14]byte
	hdr[0] = 0x80 | (opcode & 0x0F)
	n := len(payload)
	hLen := 2
	switch {
	case n < 126:
		hdr[1] = 0x80 | byte(n)
	case n <= 0xFFFF:
		hdr[1] = 0x80 | 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hLen = 4
	default:
		hdr[1] = 0x80 | 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hLen = 10
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	copy(hdr[hLen:hLen+4], mask[:])
	hLen += 4

	frame := make([]byte, hLen+n)
	copy(frame[:hLen], hdr[:hLen])
	for i := 0; i < n; i++ {
		frame[hLen+i] = payload[i] ^ mask[i%4]
	}
	_, err := c.conn.Write(frame)
	return err
}

func (c *wsConn) ReadMessage(timeout time.Duration) (byte, []byte, error) {
	var msgOp byte
	var acc []byte
	for {
		if timeout > 0 {
			_ = c.conn.SetReadDeadline(time.Now().Add(timeout))
		} else {
			_ = c.conn.SetReadDeadline(time.Time{})
		}
		var h2 [2]byte
		if _, err := io.ReadFull(c.br, h2[:]); err != nil {
			return 0, nil, err
		}
		fin := (h2[0] & 0x80) != 0
		op := h2[0] & 0x0F
		masked := (h2[1] & 0x80) != 0
		plen := uint64(h2[1] & 0x7F)
		switch plen {
		case 126:
			var b2 [2]byte
			if _, err := io.ReadFull(c.br, b2[:]); err != nil {
				return 0, nil, err
			}
			plen = uint64(binary.BigEndian.Uint16(b2[:]))
		case 127:
			var b8 [8]byte
			if _, err := io.ReadFull(c.br, b8[:]); err != nil {
				return 0, nil, err
			}
			plen = binary.BigEndian.Uint64(b8[:])
		}
		if plen > 24*1024*1024 {
			return 0, nil, fmt.Errorf("websocket frame too large: %d", plen)
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(c.br, mask[:]); err != nil {
				return 0, nil, err
			}
		}
		payload := make([]byte, int(plen))
		if plen > 0 {
			if _, err := io.ReadFull(c.br, payload); err != nil {
				return 0, nil, err
			}
		}
		if masked {
			for i := range payload {
				payload[i] ^= mask[i%4]
			}
		}

		switch op {
		case wsOpPing:
			_ = c.WriteFrame(wsOpPong, payload)
			continue
		case wsOpPong:
			continue
		case wsOpClose:
			code := 1000
			reason := ""
			if len(payload) >= 2 {
				code = int(binary.BigEndian.Uint16(payload[:2]))
				reason = string(payload[2:])
			}
			return wsOpClose, payload, fmt.Errorf("websocket closed (%d): %s", code, reason)
		}

		if op != wsOpContinuation {
			msgOp = op
		}
		acc = append(acc, payload...)
		if fin {
			return msgOp, acc, nil
		}
	}
}

func (c *wsConn) Close() error {
	c.wmu.Lock()
	if c.closed {
		c.wmu.Unlock()
		return nil
	}
	c.closed = true
	c.wmu.Unlock()
	_ = c.conn.Close()
	return nil
}

// awsEventStreamMsg holds one decoded AWS EventStream binary frame.
type awsEventStreamMsg struct {
	Headers map[string]any
	Payload []byte
}

func (m awsEventStreamMsg) HeaderString(name string) string {
	if v, ok := m.Headers[name].(string); ok {
		return v
	}
	return ""
}

const (
	esMaxMessageBytes = 24 * 1024 * 1024
	esMaxHeadersBytes = 128 * 1024
)

// drainAWSEventStream parses complete AWS EventStream frames from buf.
func drainAWSEventStream(buf []byte) (msgs []awsEventStreamMsg, consumed int, desync bool) {
	pos := 0
	n := len(buf)
	for pos+16 <= n {
		totalLen := int(binary.BigEndian.Uint32(buf[pos : pos+4]))
		headersLen := int(binary.BigEndian.Uint32(buf[pos+4 : pos+8]))
		preludeCRC := binary.BigEndian.Uint32(buf[pos+8 : pos+12])
		if totalLen < 16 || totalLen > esMaxMessageBytes || headersLen < 0 || headersLen > esMaxHeadersBytes {
			return msgs, pos, true
		}
		if crc32.ChecksumIEEE(buf[pos:pos+8]) != preludeCRC {
			return msgs, pos, true
		}
		if pos+totalLen > n {
			break
		}
		msgCRC := binary.BigEndian.Uint32(buf[pos+totalLen-4 : pos+totalLen])
		if crc32.ChecksumIEEE(buf[pos:pos+totalLen-4]) != msgCRC {
			return msgs, pos, true
		}
		hStart := pos + 12
		hEnd := hStart + headersLen
		if hEnd > pos+totalLen-4 {
			return msgs, pos, true
		}
		headers := make(map[string]any)
		j := hStart
		for j < hEnd {
			nl := int(buf[j])
			j++
			if j+nl > hEnd {
				break
			}
			name := string(buf[j : j+nl])
			j += nl
			if j >= hEnd {
				break
			}
			vt := buf[j]
			j++
			switch vt {
			case 0: // BOOL_TRUE
				headers[name] = true
			case 1: // BOOL_FALSE
				headers[name] = false
			case 2: // BYTE
				if j+1 > hEnd {
					j = hEnd
					break
				}
				headers[name] = buf[j]
				j++
			case 3: // SHORT
				if j+2 > hEnd {
					j = hEnd
					break
				}
				headers[name] = int(binary.BigEndian.Uint16(buf[j : j+2]))
				j += 2
			case 4: // INT
				if j+4 > hEnd {
					j = hEnd
					break
				}
				headers[name] = int(binary.BigEndian.Uint32(buf[j : j+4]))
				j += 4
			case 5, 8: // LONG / TIMESTAMP
				if j+8 > hEnd {
					j = hEnd
					break
				}
				headers[name] = int64(binary.BigEndian.Uint64(buf[j : j+8]))
				j += 8
			case 6, 7: // BYTES / STRING
				if j+2 > hEnd {
					j = hEnd
					break
				}
				l := int(binary.BigEndian.Uint16(buf[j : j+2]))
				j += 2
				if j+l > hEnd {
					j = hEnd
					break
				}
				raw := append([]byte(nil), buf[j:j+l]...)
				j += l
				if vt == 7 {
					headers[name] = string(raw)
				} else {
					headers[name] = raw
				}
			case 9: // UUID
				if j+16 > hEnd {
					j = hEnd
					break
				}
				headers[name] = append([]byte(nil), buf[j:j+16]...)
				j += 16
			default:
				j = hEnd
			}
		}
		payload := append([]byte(nil), buf[hEnd:pos+totalLen-4]...)
		msgs = append(msgs, awsEventStreamMsg{Headers: headers, Payload: payload})
		pos += totalLen
	}
	return msgs, pos, false
}

// newJSONErrorResponse builds a synthetic *http.Response with an OpenAI-shaped JSON error.
func newJSONErrorResponse(status int, message, errType string) *http.Response {
	if errType == "" {
		errType = "api_error"
	}
	bodyBytes, _ := json.Marshal(map[string]any{
		"error": map[string]any{
			"message": message,
			"type":    errType,
			"code":    status,
		},
	})
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(string(bodyBytes))),
	}
}

// newSSEPipeResponse streams SSE frames generated by producer into an *http.Response.
func newSSEPipeResponse(producer func(emit func(line string) error)) *http.Response {
	pr, pw := io.Pipe()
	go func() {
		defer pw.Close()
		emit := func(line string) error {
			_, err := io.WriteString(pw, line)
			return err
		}
		producer(emit)
	}()
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Header: http.Header{
			"Content-Type":  []string{"text/event-stream"},
			"Cache-Control": []string{"no-cache"},
		},
		Body: pr,
	}
}

func formatOpenAISSEChunk(id string, created int64, model string, delta map[string]any, finishReason any, usage map[string]any) string {
	obj := map[string]any{
		"id":      id,
		"object":  "chat.completion.chunk",
		"created": created,
		"model":   model,
		"choices": []any{
			map[string]any{
				"index":         0,
				"delta":         delta,
				"finish_reason": finishReason,
			},
		},
	}
	if usage != nil {
		obj["usage"] = usage
	}
	b, _ := json.Marshal(obj)
	return "data: " + string(b) + "\n\n"
}
