package handler

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"
)

// httpTransport is a shared, keep-alive transport used by all proxy calls.
var httpTransport = &http.Transport{
	MaxIdleConns:        100,
	MaxIdleConnsPerHost: 20,
	IdleConnTimeout:     90 * time.Second,
	DialContext: (&net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext,
}

var httpClient = &http.Client{
	Transport: httpTransport,
	Timeout:   30 * time.Second,
}

type ProxyHandler struct {
	authServiceURL         string
	userServiceURL         string
	chatServiceURL         string
	notificationServiceURL string
	presenceServiceURL     string
}

type ServiceURLs struct {
	AuthService         string
	UserService         string
	ChatService         string
	NotificationService string
	PresenceService     string
}

func NewProxyHandler(urls ServiceURLs) *ProxyHandler {
	return &ProxyHandler{
		authServiceURL:         urls.AuthService,
		userServiceURL:         urls.UserService,
		chatServiceURL:         urls.ChatService,
		notificationServiceURL: urls.NotificationService,
		presenceServiceURL:     urls.PresenceService,
	}
}

func (p *ProxyHandler) ProxyToAuth(c *gin.Context) { p.proxyHTTP(c, p.authServiceURL) }
func (p *ProxyHandler) ProxyToUser(c *gin.Context)         { p.proxyHTTP(c, p.userServiceURL) }
func (p *ProxyHandler) ProxyToChat(c *gin.Context)         { p.proxyHTTP(c, p.chatServiceURL) }
func (p *ProxyHandler) ProxyToNotification(c *gin.Context) { p.proxyHTTP(c, p.notificationServiceURL) }
func (p *ProxyHandler) ProxyToPresence(c *gin.Context)     { p.proxyHTTP(c, p.presenceServiceURL) }

func (p *ProxyHandler) ProxyToChatWS(c *gin.Context) {
	p.proxyWebSocket(c, p.chatServiceURL)
}

func (p *ProxyHandler) ProxyToPresenceWS(c *gin.Context) {
	p.proxyWebSocket(c, p.presenceServiceURL)
}

func (p *ProxyHandler) proxyHTTP(c *gin.Context, targetBase string) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusInternalServerError, errorResponse("INTERNAL_SERVER_ERROR", "Failed to read request body"))
		return
	}

	fullURL := targetBase + c.Request.URL.RequestURI()

	req, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, fullURL, bytes.NewReader(body))
	if err != nil {
		c.JSON(http.StatusInternalServerError, errorResponse("INTERNAL_SERVER_ERROR", "Failed to build proxy request"))
		return
	}

	sensitiveHeaders := []string{
		"X-User-ID", "X-User-Email", "X-Internal-Secret",
		"X-Forwarded-For", "X-Real-IP",
	}
	for _, h := range sensitiveHeaders {
		c.Request.Header.Del(h)
	}

	for key, vals := range c.Request.Header {
		for _, v := range vals {
			req.Header.Add(key, v)
		}
	}

	// Strip hop-by-hop headers (RFC 7230 §6.1)
	hopByHopHeaders := []string{
		"Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization",
		"TE", "Trailers", "Transfer-Encoding", "Upgrade",
	}
	for _, h := range hopByHopHeaders {
		req.Header.Del(h)
	}

	// Set identity headers from JWT-validated context (empty string = unauthenticated)
	if id := c.GetString("user_id"); id != "" {
		req.Header.Set("X-User-ID", id)
	}
	if email := c.GetString("email"); email != "" {
		req.Header.Set("X-User-Email", email)
	}
	if rid := c.GetString("request_id"); rid != "" {
		req.Header.Set("X-Request-ID", rid)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		c.JSON(http.StatusBadGateway, errorResponse("BAD_GATEWAY", "Upstream service unavailable"))
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		c.JSON(http.StatusInternalServerError, errorResponse("INTERNAL_SERVER_ERROR", "Failed to read upstream response"))
		return
	}

	for key, vals := range resp.Header {
		for _, v := range vals {
			c.Header(key, v)
		}
	}

	c.Data(resp.StatusCode, resp.Header.Get("Content-Type"), respBody)
}

// proxyWebSocket tunnels a WebSocket upgrade through to targetBase using raw TCP,
// requiring no additional dependencies beyond the standard library.
func (p *ProxyHandler) proxyWebSocket(c *gin.Context, targetBase string) {
	target, err := url.Parse(targetBase)
	if err != nil {
		c.JSON(http.StatusInternalServerError, errorResponse("INTERNAL_SERVER_ERROR", "Invalid target URL"))
		return
	}

	backendHost := target.Host
	if backendHost == "" {
		c.JSON(http.StatusInternalServerError, errorResponse("INTERNAL_SERVER_ERROR", "Missing backend host"))
		return
	}

	// Dial the backend over TCP
	backendConn, err := net.DialTimeout("tcp", backendHost, 5*time.Second)
	if err != nil {
		c.JSON(http.StatusBadGateway, errorResponse("BAD_GATEWAY", "Cannot reach upstream service"))
		return
	}
	defer backendConn.Close()

	// Hijack the client connection to get the raw TCP stream
	hijacker, ok := c.Writer.(http.Hijacker)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse("INTERNAL_SERVER_ERROR", "WebSocket not supported"))
		return
	}

	clientConn, clientBuf, err := hijacker.Hijack()
	if err != nil {
		return
	}
	defer clientConn.Close()

	// Rebuild the upstream HTTP/WebSocket upgrade request
	upstreamReq := c.Request.Clone(c.Request.Context())
	upstreamReq.URL.Host = backendHost
	upstreamReq.URL.Scheme = "http"
	upstreamReq.Header.Set("X-User-ID", c.GetString("user_id"))
	upstreamReq.Header.Set("X-User-Email", c.GetString("email"))
	if rid := c.GetString("request_id"); rid != "" {
		upstreamReq.Header.Set("X-Request-ID", rid)
	}

	// Send the upgrade request to the backend
	if err := upstreamReq.Write(backendConn); err != nil {
		return
	}

	// Read the backend's HTTP 101 upgrade response and forward it to the client
	backendReader := bufio.NewReader(backendConn)
	upgradeResp, err := http.ReadResponse(backendReader, upstreamReq)
	if err != nil {
		return
	}
	if err := upgradeResp.Write(clientConn); err != nil {
		return
	}

	// Drain any bytes buffered in backendReader (unlikely but safe)
	if backendReader.Buffered() > 0 {
		buf := make([]byte, backendReader.Buffered())
		backendReader.Read(buf)
		clientConn.Write(buf)
	}

	// Flush any bytes buffered in clientBuf
	if clientBuf.Reader.Buffered() > 0 {
		buf := make([]byte, clientBuf.Reader.Buffered())
		clientBuf.Read(buf)
		backendConn.Write(buf)
	}

	// Bidirectional tunnel
	done := make(chan struct{}, 2)
	go func() { io.Copy(backendConn, clientConn); done <- struct{}{} }()
	go func() { io.Copy(clientConn, backendConn); done <- struct{}{} }()
	<-done
}

func errorResponse(code, message string) gin.H {
	return gin.H{"error": gin.H{"code": code, "message": message}}
}
