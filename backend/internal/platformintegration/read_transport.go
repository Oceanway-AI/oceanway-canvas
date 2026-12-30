package platformintegration

import (
	"bufio"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// The pinned SDK passes io.NopCloser(bytes.NewReader(nil)) even on GET.
// Go cannot resume such a stream when an HTTP/2 GOAWAY says the server did
// not accept it. Remove this adapter once all hosts pin the SDK fix.
type sdkReadTransport struct {
	base            http.RoundTripper
	origin, product string
}

var sdkWorkspaceID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func (t sdkReadTransport) readPath(path string) bool {
	const root = "/api/platform/v1/"
	p, ok := strings.CutPrefix(path, root)
	if !ok {
		return false
	}
	switch p {
	case "identity", "me/workspace-selection", "me/workspaces", "account/summary", "account/model-preferences", "account/console-navigation":
		return true
	}
	if resource, ok := strings.CutPrefix(p, "products/"+t.product+"/"); ok {
		switch resource {
		case "models", "model-catalog/summaries", "model-catalog/detail", "model-catalog/media-snapshot":
			return true
		}
	}
	if scoped, ok := strings.CutPrefix(p, "workspaces/"); ok {
		id, rest, ok := strings.Cut(scoped, "/")
		if !ok || !sdkWorkspaceID.MatchString(id) {
			return false
		}
		if rest == "context" {
			return true
		}
		p = rest
	}
	switch p {
	case "materials/storage", "materials/projects", "materials/assets", "materials/bindings":
		return true
	}
	// In particular a GET for an SSO callback consumes one-time authority.
	return false
}

func (t sdkReadTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.Body == nil || req.Body == http.NoBody || req.GetBody != nil ||
		req.ContentLength != 0 || len(req.TransferEncoding) != 0 || len(req.Trailer) != 0 ||
		req.URL.Scheme+"://"+req.URL.Host != t.origin || !t.readPath(req.URL.EscapedPath()) {
		return t.base.RoundTrip(req)
	}
	// Limit probing to the SDK's in-memory reader shape. Unknown streaming
	// bodies, writes and future native NoBody requests keep their own semantics.
	if _, ok := req.Body.(io.WriterTo); !ok {
		return t.base.RoundTrip(req)
	}
	if err := req.Context().Err(); err != nil {
		req.Body.Close()
		return nil, err
	}
	next := req.Clone(req.Context())
	reader := bufio.NewReaderSize(req.Body, 16)
	switch _, err := reader.Peek(1); err {
	case io.EOF:
		if err := req.Body.Close(); err != nil {
			return nil, err
		}
		next.Body = http.NoBody
	case nil:
		// ContentLength == 0 also means unknown length. Keep the entire prefix,
		// close behavior and absence of a replay hook for nonempty data.
		next.Body = struct {
			io.Reader
			io.Closer
		}{reader, req.Body}
	default:
		req.Body.Close()
		return nil, err
	}
	// One handoff, no status or transport retry loop. Redirect policy, context
	// deadlines and the native HTTP/2 retry budget remain the SDK's and Go's.
	return t.base.RoundTrip(next)
}
