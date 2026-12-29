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

// startSignIn starts a Dropbox sign-in. back is the address the provider would
// send the browser to, and state what it would send back with the code.
func startSignIn(t *testing.T, ts *testServer) (back, state string) {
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
	back, state = paramOf(t, raw["authUrl"], "redirect_uri"), paramOf(t, raw["authUrl"], "state")
	if state == "" {
		t.Fatal("the authorization request carries no state")
	}
	return back, state
}

// paramOf is a parameter of the link the browser is sent to the provider with.
func paramOf(t *testing.T, authURL json.RawMessage, name string) string {
	t.Helper()
	var link string
	_ = json.Unmarshal(authURL, &link)
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get(name)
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
	back, _ := startSignIn(t, ts)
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
	back, state := startSignIn(t, ts)

	if _, _, err := getCallback(t, back, ""); err != nil {
		t.Fatal(err)
	}
	if pending() == "" {
		t.Error("a request with no code used up the pending sign-in")
	}
	if _, _, err := getCallback(t, back, "?code=not-a-real-code&state="+url.QueryEscape(state)); err != nil {
		t.Errorf("the listener closed after a stray request: %v", err)
	}
	// A failed exchange uses the flow up, but leaves the listener: it closes
	// on success or at its timeout.
	if _, _, err := getCallback(t, back, "?code=again&state="+url.QueryEscape(state)); err != nil {
		t.Errorf("the listener closed after a failed exchange: %v", err)
	}
	if n := exchanges.Load(); n != 1 {
		t.Errorf("%d exchanges reached the stand-in token endpoint, want 1: the first code is exchanged, the used-up flow sends nothing", n)
	}
}

// A code that does not come back with this sign-in's state is not the
// provider's answer to it. Any web page can send a browser to
// http://localhost/callback with a code for an account of its own: used, it
// signed this device in to that account, and its saves went up to it. It is
// neither exchanged nor allowed to use up the real sign-in.
func TestSignIn_ACodeWithoutThisSignInsStateIsIgnored(t *testing.T) {
	t.Cleanup(func() { activeAuthListener.stop() })
	ts := startTestServer(t)
	exchanges := refusingTokenEndpoint(t, ts)
	back, state := startSignIn(t, ts)

	for _, query := range []string{"?code=theirs", "?code=theirs&state=guessed", "?error=access_denied&state=guessed"} {
		_, body, err := getCallback(t, back, query)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(body, "ignored") {
			t.Errorf("%s: the page does not say it was ignored: %s", query, body)
		}
	}
	if n := exchanges.Load(); n != 0 {
		t.Errorf("%d exchanges of a code from another sign-in", n)
	}
	if pending() == "" {
		t.Fatal("a code from another sign-in used up the real one")
	}
	if _, _, err := getCallback(t, back, "?code=real&state="+url.QueryEscape(state)); err != nil {
		t.Fatal(err)
	}
	if n := exchanges.Load(); n != 1 {
		t.Errorf("the real answer was not exchanged (%d exchanges)", n)
	}
}

// A pasted address from another sign-in is refused the same way; a bare code
// typed by hand carries no state and is taken.
func TestSignIn_APastedAddressFromAnotherSignInIsRefused(t *testing.T) {
	t.Cleanup(func() { activeAuthListener.stop() })
	ts := startTestServer(t)
	exchanges := refusingTokenEndpoint(t, ts)
	back, state := startSignIn(t, ts)

	resp, _ := ts.do(t, http.MethodPost, "/api/auth/callback",
		map[string]string{"code": back + "?code=theirs&state=guessed"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a pasted address with another state: %d, want 400", resp.StatusCode)
	}
	if n := exchanges.Load(); n != 0 || pending() == "" {
		t.Fatalf("it was exchanged (%d) or used up the sign-in", n)
	}
	ts.do(t, http.MethodPost, "/api/auth/callback",
		map[string]string{"code": back + "?code=real&state=" + url.QueryEscape(state)})
	if n := exchanges.Load(); n != 1 {
		t.Errorf("the address with this sign-in's state was not exchanged (%d)", n)
	}

	startSignIn(t, ts)
	ts.do(t, http.MethodPost, "/api/auth/callback", map[string]string{"code": "typed-by-hand"})
	if n := exchanges.Load(); n != 2 {
		t.Errorf("a bare code typed by hand was not exchanged (%d)", n)
	}
}

// An address without any state is not a bare code typed by hand: a web page
// can send the browser to one with a code of its own, and with OpenSave not
// listening on this machine, that address is what someone is told to paste.
func TestSignIn_APastedAddressWithoutStateIsRefused(t *testing.T) {
	t.Cleanup(func() { activeAuthListener.stop() })
	ts := startTestServer(t)
	exchanges := refusingTokenEndpoint(t, ts)
	startSignIn(t, ts)

	for _, pasted := range []string{"http://localhost/callback?code=theirs", "code=theirs&scope=email"} {
		resp, body := ts.do(t, http.MethodPost, "/api/auth/callback", map[string]string{"code": pasted})
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body["error"]), "state=") {
			t.Errorf("%q: %d %s, want 400 asking for the whole address", pasted, resp.StatusCode, body)
		}
	}
	if n := exchanges.Load(); n != 0 || pending() == "" {
		t.Fatalf("it was exchanged (%d) or used up the sign-in", n)
	}
}

// What the address says is shown as text on the page, never as markup.
func TestSignIn_ThePageEscapesWhatTheAddressSays(t *testing.T) {
	t.Cleanup(func() { activeAuthListener.stop() })
	ts := startTestServer(t)
	back, state := startSignIn(t, ts)

	_, body, err := getCallback(t, back, "?error=%3Cscript%3Ealert(1)%3C%2Fscript%3E&state="+url.QueryEscape(state))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "&lt;script&gt;") {
		t.Errorf("the page does not show the error it was given: %s", body)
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

	back, state := startSignIn(t, ts)
	u, err := url.Parse(back)
	if err != nil || u.Hostname() != "localhost" || u.Path != "/callback" || u.Port() == "" || u.Port() == "80" {
		t.Fatalf("the browser is sent back to %q, want http://localhost:<free port>/callback", back)
	}
	if _, _, err := getCallback(t, back, "?code=x&state="+url.QueryEscape(state)); err != nil {
		t.Fatal(err)
	}
	if got := sent.Load(); got != back {
		t.Errorf("the token request named %v, want %q", got, back)
	}
	// Pasted by hand, the same address goes with it.
	back, state = startSignIn(t, ts)
	ts.do(t, http.MethodPost, "/api/auth/callback", map[string]string{"code": back + "?code=y&state=" + url.QueryEscape(state)})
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
	if got := paramOf(t, raw["authUrl"], "redirect_uri"); got != "http://localhost/callback" {
		t.Errorf("the browser is sent back to %q, want http://localhost/callback", got)
	}
}

func TestPastedAuthCode(t *testing.T) {
	if _, state, fromAddress, _ := pastedAuthCode("localhost/callback?code=abc123&state=x"); state != "x" || !fromAddress {
		t.Errorf("the pasted address's state = %q (from an address: %v), want x", state, fromAddress)
	}
	if _, _, fromAddress, _ := pastedAuthCode("4/0AXlqoi41_wLN4"); fromAddress {
		t.Error("a bare code was taken for an address")
	}
	for pasted, want := range map[string]string{
		"4/0AXlqoi41_wLN4":    "4/0AXlqoi41_wLN4",
		"  4/0AXlqoi41_wLN4 ": "4/0AXlqoi41_wLN4",
		"http://localhost/callback?iss=https://accounts.google.com&code=4/0AXlqoi41_wLN4&scope=email%20openid&authuser=1": "4/0AXlqoi41_wLN4",
		"localhost/callback?code=abc123&state=x":      "abc123",
		"http://localhost:53211/callback?code=abc123": "abc123",
		"code=abc123": "abc123",
		"http://localhost/callback?code=a%2Fb#top": "a/b",
	} {
		got, _, _, err := pastedAuthCode(pasted)
		if err != nil || got != want {
			t.Errorf("pastedAuthCode(%q) = %q, %v; want %q", pasted, got, err, want)
		}
	}
	for _, pasted := range []string{
		"http://localhost/callback?error=access_denied",
		"http://localhost/callback?state=x&code=",
	} {
		if got, _, _, err := pastedAuthCode(pasted); err == nil {
			t.Errorf("pastedAuthCode(%q) = %q, want an error", pasted, got)
		}
	}
}
