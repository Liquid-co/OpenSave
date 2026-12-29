package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// GitHub #39: signing in to a cloud provider, the browser came back to
// http://localhost/callback and found nothing listening.

// startSignIn returns the address the provider would send the browser to.
func startSignIn(t *testing.T, ts *testServer) string {
	t.Helper()
	resp, raw := ts.do(t, http.MethodPost, "/api/auth/start", map[string]string{"provider": "dropbox"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("auth/start: %d", resp.StatusCode)
	}
	var auto bool
	_ = json.Unmarshal(raw["autoCallback"], &auto)
	if !auto {
		t.Fatal("nothing is listening for the browser to come back")
	}
	return redirectOf(t, raw["authUrl"])
}

func redirectOf(t *testing.T, authURL json.RawMessage) string {
	t.Helper()
	var link string
	_ = json.Unmarshal(authURL, &link)
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("redirect_uri")
}

func getCallback(t *testing.T, address, query string) (int, string, error) {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	r, err := client.Get(address + query)
	if err != nil {
		return 0, "", err
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b), nil
}

// refusingTokenEndpoint stands in for Dropbox's token endpoint and refuses
// every code, as Dropbox does a made-up one. A callback with a code exchanges
// it there before answering the browser: against the real endpoint, a slow
// answer from Dropbox outlasted getCallback's 3 seconds and failed the test.
// It returns how many exchanges reached it.
func refusingTokenEndpoint(t *testing.T, ts *testServer) *atomic.Int32 {
	t.Helper()
	var hits atomic.Int32
	token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
	}))
	t.Cleanup(token.Close)
	ts.daemon.Cloud.Endpoints.DropboxToken = token.URL
	return &hits
}

func pending() string {
	pendingPKCE.Lock()
	defer pendingPKCE.Unlock()
	return pendingPKCE.provider
}

// An abandoned attempt's timer must not close a newer attempt's listener.
func TestSignIn_AnOldAttemptsTimerLeavesTheNewListener(t *testing.T) {
	saved := authCallbackTimeout
	authCallbackTimeout = 3 * time.Second // a busy machine is slow by tenths of one
	t.Cleanup(func() { authCallbackTimeout = saved; activeAuthListener.stop() })
	ts := startTestServer(t)

	startSignIn(t, ts)          // abandoned
	time.Sleep(2 * time.Second) // and tried again
	back := startSignIn(t, ts)
	time.Sleep(2 * time.Second) // the first attempt's timer has fired

	if _, _, err := getCallback(t, back, ""); err != nil {
		t.Fatalf("the new attempt's listener was closed by the old attempt's timer: %v", err)
	}
	time.Sleep(2 * time.Second) // and its own timer has fired
	if _, _, err := getCallback(t, back, ""); err == nil {
		t.Error("the listener was still up after its own timeout")
	}
}

// A request with no code in it — a reload, a second tab — neither closes the
// listener nor uses up the sign-in the real redirect needs.
func TestSignIn_AStrayRequestUsesNothingUp(t *testing.T) {
	t.Cleanup(func() { activeAuthListener.stop() })
	ts := startTestServer(t)
	exchanges := refusingTokenEndpoint(t, ts)
	back := startSignIn(t, ts)

	if _, _, err := getCallback(t, back, ""); err != nil {
		t.Fatal(err)
	}
	if pending() == "" {
		t.Error("a request with no code used up the pending sign-in")
	}
	if _, _, err := getCallback(t, back, "?code=not-a-real-code"); err != nil {
		t.Errorf("the listener closed after a stray request: %v", err)
	}
	// A failed exchange uses the flow up, but leaves the listener: it closes
	// on success or at its timeout.
	if _, _, err := getCallback(t, back, "?code=again"); err != nil {
		t.Errorf("the listener closed after a failed exchange: %v", err)
	}
	if n := exchanges.Load(); n != 1 {
		t.Errorf("%d exchanges reached the stand-in token endpoint, want 1: the first code is exchanged, the used-up flow sends nothing", n)
	}
}

// What the address says is shown as text on the page, never as markup.
func TestSignIn_ThePageEscapesWhatTheAddressSays(t *testing.T) {
	t.Cleanup(func() { activeAuthListener.stop() })
	ts := startTestServer(t)
	back := startSignIn(t, ts)

	_, body, err := getCallback(t, back, "?error=%3Cscript%3Ealert(1)%3C%2Fscript%3E")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "<script>") {
		t.Error("the provider's error text was written into the page as markup")
	}
}

// Port 80 is not needed with the built-in apps, so sign-in works where it
// can't be had: on Linux without root, or with another program on it. The
// provider is asked to come back to the port in use, and the token request
// names the same address, as providers check.
func TestSignIn_TheBuiltInAppsUseAnyFreePort(t *testing.T) {
	t.Cleanup(func() { activeAuthListener.stop() })
	ts := startTestServer(t)
	var sent atomic.Value
	token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Store(r.FormValue("redirect_uri"))
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(token.Close)
	ts.daemon.Cloud.Endpoints.DropboxToken = token.URL

	back := startSignIn(t, ts)
	u, err := url.Parse(back)
	if err != nil || u.Hostname() != "localhost" || u.Path != "/callback" || u.Port() == "" || u.Port() == "80" {
		t.Fatalf("the browser is sent back to %q, want http://localhost:<free port>/callback", back)
	}
	if _, _, err := getCallback(t, back, "?code=x"); err != nil {
		t.Fatal(err)
	}
	if got := sent.Load(); got != back {
		t.Errorf("the token request named %v, want %q", got, back)
	}
	// Pasted by hand, the same address goes with it.
	back = startSignIn(t, ts)
	ts.do(t, http.MethodPost, "/api/auth/callback", map[string]string{"code": back + "?code=y"})
	if got := sent.Load(); got != back {
		t.Errorf("with a pasted address the token request named %v, want %q", got, back)
	}
}

// Someone's own app is registered with http://localhost/callback, and its
// provider may accept no other address.
func TestSignIn_AnOwnAppKeepsItsRegisteredAddress(t *testing.T) {
	t.Cleanup(func() { activeAuthListener.stop() })
	ts := startTestServer(t)
	cfg, err := ts.daemon.Store.GetCloudConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.CustomClientIDs = map[string]string{"dropbox": "their-own-app"}
	if err := ts.daemon.Store.UpdateCloudConfig(cfg); err != nil {
		t.Fatal(err)
	}
	resp, raw := ts.do(t, http.MethodPost, "/api/auth/start", map[string]string{"provider": "dropbox"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("auth/start: %d", resp.StatusCode)
	}
	if got := redirectOf(t, raw["authUrl"]); got != "http://localhost/callback" {
		t.Errorf("the browser is sent back to %q, want http://localhost/callback", got)
	}
}

func TestPastedAuthCode(t *testing.T) {
	for pasted, want := range map[string]string{
		"4/0AXlqoi41_wLN4":    "4/0AXlqoi41_wLN4",
		"  4/0AXlqoi41_wLN4 ": "4/0AXlqoi41_wLN4",
		"http://localhost/callback?iss=https://accounts.google.com&code=4/0AXlqoi41_wLN4&scope=email%20openid&authuser=1": "4/0AXlqoi41_wLN4",
		"localhost/callback?code=abc123&state=x":      "abc123",
		"http://localhost:53211/callback?code=abc123": "abc123",
		"code=abc123": "abc123",
		"http://localhost/callback?code=a%2Fb#top": "a/b",
	} {
		got, err := pastedAuthCode(pasted)
		if err != nil || got != want {
			t.Errorf("pastedAuthCode(%q) = %q, %v; want %q", pasted, got, err, want)
		}
	}
	for _, pasted := range []string{
		"http://localhost/callback?error=access_denied",
		"http://localhost/callback?state=x&code=",
	} {
		if got, err := pastedAuthCode(pasted); err == nil {
			t.Errorf("pastedAuthCode(%q) = %q, want an error", pasted, got)
		}
	}
}
