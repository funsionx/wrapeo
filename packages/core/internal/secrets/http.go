package secrets

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"wrapeo/internal/procedure"
)

const maxResponse = 1 << 20

var errProvider = errors.New("the provider request failed or returned an unusable response")

type Response struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

var forbiddenNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}
var globalV6 = netip.MustParsePrefix("2000::/3")

func PermittedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !globalV6.Contains(ip)) {
		return false
	}
	return !slices.ContainsFunc(forbiddenNetworks, func(prefix netip.Prefix) bool { return prefix.Contains(ip) })
}

type HTTP struct {
	client *http.Client
	deny   []string
}

func NewHTTP(deniedHosts []string) *HTTP {
	b := &HTTP{deny: deniedHosts}
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, errProvider
			}
			if !b.permittedHost(host) {
				return nil, errProvider
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil || len(ips) == 0 {
				return nil, errProvider
			}
			for _, ip := range ips {
				if !PermittedIP(ip) {
					return nil, errProvider
				}
			}
			for _, ip := range ips {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
			}
			return nil, errProvider
		},
		TLSHandshakeTimeout:    4 * time.Second,
		ResponseHeaderTimeout:  6 * time.Second,
		MaxResponseHeaderBytes: 32768,
		MaxIdleConns:           16,
		IdleConnTimeout:        30 * time.Second,
	}
	b.client = &http.Client{Transport: transport, Timeout: 10 * time.Second}
	return b
}

func (b *HTTP) permittedHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	for _, raw := range b.deny {
		denied := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
		if denied != "" && (host == denied || strings.HasSuffix(host, "."+denied)) {
			return false
		}
	}
	return true
}

func (b *HTTP) permittedURL(target *url.URL) bool {
	return target.Scheme == "https" && target.User == nil && target.Opaque == "" && target.Fragment == "" &&
		(target.Port() == "" || target.Port() == "443") && b.permittedHost(target.Hostname())
}

func (b *HTTP) Fetch(ctx context.Context, raw string, follow bool) (Response, error) {
	target, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || !b.permittedURL(target) {
		return Response{}, errProvider
	}
	return b.get(ctx, target, nil, follow)
}

func (b *HTTP) Perform(ctx context.Context, operation procedure.Operation, parameters map[string]any, token []byte) (Response, error) {
	target, err := url.Parse(operation.URL)
	if err != nil || !b.permittedURL(target) {
		return Response{}, errProvider
	}
	params := url.Values{}
	for name, value := range parameters {
		if !slices.Contains(operation.Query, name) {
			return Response{}, errProvider
		}
		switch scalar := value.(type) {
		case string:
			if len(scalar) > 256 {
				return Response{}, errProvider
			}
			params.Set(name, scalar)
		case bool:
			params.Set(name, strconv.FormatBool(scalar))
		case json.Number:
			if len(scalar) > 64 {
				return Response{}, errProvider
			}
			params.Set(name, scalar.String())
		default:
			return Response{}, errProvider
		}
	}
	target.RawQuery = params.Encode()
	if len(target.String()) > 4096 {
		return Response{}, errProvider
	}
	response, err := b.get(ctx, target, token, false)
	if err != nil || response.Status < 200 || response.Status >= 300 {
		return Response{}, errProvider
	}
	response.Body, err = project(response.Body, operation.Fields, token)
	return response, err
}

func (b *HTTP) get(ctx context.Context, target *url.URL, token []byte, follow bool) (Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return Response{}, errProvider
	}
	request.Header.Set("Accept", "application/json, application/geo+json")
	request.Header.Set("User-Agent", "Wrapeo/1.0 (https://github.com/funsionx/wrapeo)")
	if len(token) > 0 {
		request.Header.Set("Authorization", "Bearer "+string(token))
	}
	client := *b.client
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !follow || len(token) > 0 || len(via) > 3 || !b.permittedURL(req.URL) {
			return errProvider
		}
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		return Response{}, errProvider
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Response{Status: response.StatusCode, Body: json.RawMessage("null")}, nil
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil || len(body) > maxResponse || !json.Valid(body) {
		return Response{}, errProvider
	}
	return Response{Status: response.StatusCode, Body: body}, nil
}

func project(body json.RawMessage, fields []string, token []byte) (json.RawMessage, error) {
	var envelope map[string]json.RawMessage
	if len(token) == 0 || json.Unmarshal(body, &envelope) != nil || envelope == nil {
		return nil, errProvider
	}
	values := make(map[string]json.RawMessage, len(fields))
	for _, name := range fields {
		value, ok := envelope[name]
		if !ok {
			return nil, errProvider
		}
		var decoded any
		if json.Unmarshal(value, &decoded) != nil || reflectsCredential(decoded, token) ||
			reflectsCredential(name, token) || bytes.Contains(value, token) {
			return nil, errProvider
		}
		values[name] = value
	}
	return json.Marshal(values)
}

func reflectsCredential(value any, token []byte) bool {
	switch v := value.(type) {
	case string:
		return strings.Contains(v, string(token)) || strings.Contains(v, base64.RawStdEncoding.EncodeToString(token)) ||
			strings.Contains(v, base64.RawURLEncoding.EncodeToString(token)) || strings.Contains(v, hex.EncodeToString(token))
	case []any:
		return slices.ContainsFunc(v, func(item any) bool { return reflectsCredential(item, token) })
	case map[string]any:
		for key, item := range v {
			if reflectsCredential(key, token) || reflectsCredential(item, token) {
				return true
			}
		}
	}
	return false
}
