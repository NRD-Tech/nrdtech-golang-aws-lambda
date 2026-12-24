package apigw

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func call(t *testing.T, h http.HandlerFunc, event events.APIGatewayProxyRequest) events.APIGatewayProxyResponse {
	t.Helper()
	resp, err := Handler(h)(context.Background(), event)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return resp
}

func TestRequestReachesHandlerIntact(t *testing.T) {
	event := events.APIGatewayProxyRequest{
		HTTPMethod: "POST",
		Path:       "/items/a%20b",
		MultiValueQueryStringParameters: map[string][]string{
			"q": {"x&y=z", "two"},
		},
		MultiValueHeaders: map[string][]string{"Host": {"api.example.com"}, "x-many": {"1", "2"}},
		Body:              base64.StdEncoding.EncodeToString([]byte{0xff, 0x00}),
		IsBase64Encoded:   true,
	}
	event.RequestContext.Identity.SourceIP = "2001:db8::1"

	resp := call(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.Path != "/items/a b" || r.Host != "api.example.com" {
			t.Errorf("got %s %q host %q", r.Method, r.URL.Path, r.Host)
		}
		if q := r.URL.Query()["q"]; len(q) != 2 || q[0] != "x&y=z" || q[1] != "two" {
			t.Errorf("query = %q", q)
		}
		if got := r.Header.Values("X-Many"); len(got) != 2 {
			t.Errorf("X-Many = %q", got)
		}
		if string(body) != "\xff\x00" {
			t.Errorf("body = %q", body)
		}
		if r.RemoteAddr != "[2001:db8::1]:0" {
			t.Errorf("RemoteAddr = %q", r.RemoteAddr)
		}
		w.WriteHeader(http.StatusCreated)
	}, event)

	if resp.StatusCode != http.StatusCreated {
		t.Errorf("status = %d", resp.StatusCode)
	}
}

func TestSingleValueFallback(t *testing.T) {
	call(t, func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("a") != "1" || r.Header.Get("X-One") != "yes" {
			t.Errorf("query %q header %q", r.URL.RawQuery, r.Header)
		}
	}, events.APIGatewayProxyRequest{
		HTTPMethod:            "GET",
		Path:                  "/",
		QueryStringParameters: map[string]string{"a": "1"},
		Headers:               map[string]string{"x-one": "yes"},
	})
}

func TestResponse(t *testing.T) {
	get := events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: "/"}

	resp := call(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "a=1")
		w.Header().Add("Set-Cookie", "b=2")
		_, _ = w.Write([]byte("hello"))
		w.WriteHeader(http.StatusTeapot)
		w.Header().Set("X-Late", "ignored")
	}, get)
	if resp.StatusCode != http.StatusOK || resp.Body != "hello" || resp.IsBase64Encoded {
		t.Errorf("unexpected response: %+v", resp)
	}
	if len(resp.MultiValueHeaders["Set-Cookie"]) != 2 || resp.MultiValueHeaders["X-Late"] != nil {
		t.Errorf("headers = %v", resp.MultiValueHeaders)
	}

	resp = call(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte{0xff, 0xfe}) }, get)
	if !resp.IsBase64Encoded || resp.Body != "//4=" {
		t.Errorf("binary body not encoded: %+v", resp)
	}
}

func TestUnusableRequestIsBadRequest(t *testing.T) {
	never := func(http.ResponseWriter, *http.Request) { t.Error("handler must not run") }
	for name, event := range map[string]events.APIGatewayProxyRequest{
		"body":   {HTTPMethod: "POST", Path: "/", Body: "%%%", IsBase64Encoded: true},
		"path":   {HTTPMethod: "GET", Path: "/%zz"},
		"method": {HTTPMethod: "BAD METHOD", Path: "/"},
	} {
		if resp := call(t, never, event); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status = %d", name, resp.StatusCode)
		}
	}
}
