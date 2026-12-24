// Package apigw serves an ordinary http.Handler (Gin, net/http, ...) from API Gateway REST API
// proxy events.
package apigw

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/aws/aws-lambda-go/events"
)

// Func is the signature lambda.Start expects for an API Gateway proxy integration.
type Func func(context.Context, events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error)

// Handler adapts h to API Gateway proxy events.
func Handler(h http.Handler) Func {
	return func(ctx context.Context, event events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
		req, err := newRequest(ctx, event)
		if err != nil {
			// The client sent something unusable. Returning err here would report a Lambda failure.
			return events.APIGatewayProxyResponse{StatusCode: http.StatusBadRequest}, nil
		}
		rec := &recorder{header: http.Header{}}
		h.ServeHTTP(rec, req)
		return rec.response(), nil
	}
}

func newRequest(ctx context.Context, event events.APIGatewayProxyRequest) (*http.Request, error) {
	body := []byte(event.Body)
	if event.IsBase64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(event.Body)
		if err != nil {
			return nil, fmt.Errorf("decoding body: %w", err)
		}
		body = decoded
	}

	path := event.Path
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	target, err := url.ParseRequestURI(path)
	if err != nil {
		return nil, fmt.Errorf("parsing path: %w", err)
	}
	// API Gateway hands over decoded query values, so they are encoded again here.
	query := url.Values(event.MultiValueQueryStringParameters)
	if len(query) == 0 {
		query = url.Values{}
		for k, v := range event.QueryStringParameters {
			query.Set(k, v)
		}
	}
	target.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, event.HTTPMethod, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}
	for k, values := range event.MultiValueHeaders {
		for _, v := range values {
			req.Header.Add(k, v)
		}
	}
	if len(event.MultiValueHeaders) == 0 {
		for k, v := range event.Headers {
			req.Header.Set(k, v)
		}
	}
	req.Host = req.Header.Get("Host")
	req.RequestURI = target.RequestURI()
	// Port 0: API Gateway does not pass on the client's port, but RemoteAddr must be host:port.
	req.RemoteAddr = event.RequestContext.Identity.SourceIP + ":0"
	if strings.Contains(event.RequestContext.Identity.SourceIP, ":") {
		req.RemoteAddr = "[" + event.RequestContext.Identity.SourceIP + "]:0"
	}
	return req, nil
}

// recorder buffers the handler's response, because Lambda returns it in one piece.
type recorder struct {
	header http.Header
	sent   http.Header
	body   bytes.Buffer
	status int
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(status int) {
	// As in net/http: only the first final status counts, and later header changes are ignored.
	if r.status == 0 && status >= http.StatusOK {
		r.status = status
		r.sent = r.header.Clone()
	}
}

func (r *recorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		if r.header.Get("Content-Type") == "" {
			r.header.Set("Content-Type", http.DetectContentType(p))
		}
		r.WriteHeader(http.StatusOK)
	}
	return r.body.Write(p)
}

func (r *recorder) response() events.APIGatewayProxyResponse {
	r.WriteHeader(http.StatusOK)
	resp := events.APIGatewayProxyResponse{StatusCode: r.status, MultiValueHeaders: r.sent}
	if utf8.Valid(r.body.Bytes()) {
		resp.Body = r.body.String()
	} else {
		resp.Body = base64.StdEncoding.EncodeToString(r.body.Bytes())
		resp.IsBase64Encoded = true
	}
	return resp
}
