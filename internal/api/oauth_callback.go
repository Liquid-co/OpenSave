package api

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/opensave/opensave/internal/cloud"
)

// Signing in happens in the user's browser, and the provider sends it back to
// http://localhost/callback. We listen there for a few minutes and catch it,
// completing sign-in with zero copy/paste.
//
// With the built-in OAuth apps that is on any free port. It used to be port 80
// always, which on Linux only root may listen on, so there nobody's browser
// ever got back to OpenSave (GitHub #39). Someone's own OAuth app is registered
// with http://localhost/callback, and may accept nothing else, so it still
// uses port 80. If that can't be bound the UI asks for the code, or the whole
// address the browser landed on, to be pasted.

// authCallbackTimeout is how long the listener waits for the redirect. A
// variable so a test can shorten it.
var authCallbackTimeout = 5 * time.Minute

// authListener manages the temporary loopback servers for one sign-in flow.
type authListener struct {
	sync.Mutex
	servers []*http.Server
	// gen counts sign-ins started. A listener's timeout stops it only if no
	// newer sign-in has started since: each attempt used to start a timer that
	// stopped whatever listener was running when it fired, so trying again
	// within five minutes of an abandoned attempt had the old timer close the
	// new listener part-way through, and the browser came back to "unable to
	// connect" (GitHub #39).
	gen uint64
}

var activeAuthListener = &authListener{}

// listenLoopback listens on localhost, v4 and v6, on one port. Port "0" means
// any port free on both. No v6 is fine: a browser then tries v4.
func listenLoopback(port string) ([]net.Listener, error) {
	if port != "0" {
		var lns []net.Listener
		var errs []error
		for _, host := range []string{"127.0.0.1", "::1"} {
			ln, err := net.Listen("tcp", net.JoinHostPort(host, port))
			if err != nil {
				errs = append(errs, err)
				continue
			}
			lns = append(lns, ln)
		}
		if len(lns) == 0 {
			return nil, errors.Join(errs...)
		}
		return lns, nil
	}
	for try := 0; ; try++ {
		v4, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		_, free, _ := net.SplitHostPort(v4.Addr().String())
		v6, err := net.Listen("tcp", net.JoinHostPort("::1", free))
		if err == nil {
			return []net.Listener{v4, v6}, nil
		}
		// Another program may have this port on v6, and a browser that tries
		// v6 first would reach that instead: look for another port. Where v6
		// is off altogether, every port fails, and v4 is enough.
		if try == 4 {
			return []net.Listener{v4}, nil
		}
		v4.Close()
	}
}

// startAuthCallback listens on localhost and completes the pending PKCE flow
// when the provider redirects back: on any free port if anyPort, else on port
// 80. It returns the address for the provider to send the browser to, and
// whether anything is listening there.
func (s *Server) startAuthCallback(anyPort bool) (redirectURI string, listening bool) {
	// A fresh sign-in supersedes any listener from a previous attempt.
	activeAuthListener.stop()

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", s.handleBrowserCallback)

	port := "80"
	if anyPort {
		port = "0"
	}
	lns, err := listenLoopback(port)
	if err != nil {
		s.Daemon.Log.Log("info", fmt.Sprintf("cloud sign-in: could not listen for the browser's return (%v) — "+
			"paste the code, or the whole address the browser lands on, into OpenSave instead", err))
		return cloud.DefaultRedirectURI, false
	}
	redirectURI = cloud.DefaultRedirectURI
	if anyPort {
		_, free, _ := net.SplitHostPort(lns[0].Addr().String())
		redirectURI = "http://localhost:" + free + "/callback"
	}
	var servers []*http.Server
	for _, ln := range lns {
		srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		go srv.Serve(ln)
		servers = append(servers, srv)
	}

	activeAuthListener.Lock()
	activeAuthListener.gen++
	gen := activeAuthListener.gen
	activeAuthListener.servers = servers
	activeAuthListener.Unlock()
	s.Daemon.Log.Log("info", fmt.Sprintf("cloud sign-in: waiting on %s for %s", redirectURI, authCallbackTimeout))

	// Don't hold the port forever if the user abandons the sign-in — but only
	// this attempt's listener: a newer sign-in has its own timer.
	go func() {
		time.Sleep(authCallbackTimeout)
		activeAuthListener.stopIf(gen)
	}()
	return redirectURI, true
}

func (l *authListener) stop() {
	l.Lock()
	servers := l.servers
	l.servers = nil
	l.Unlock()
	for _, srv := range servers {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}
}

// stopIf stops the listener only while it is still the one sign-in gen
// started.
func (l *authListener) stopIf(gen uint64) {
	l.Lock()
	current := l.gen == gen
	l.Unlock()
	if current {
		l.stop()
	}
}

// handleBrowserCallback receives the provider redirect in the user's
// browser, finishes the token exchange, and tells the app UI over WS.
//
// The listener stays up until a sign-in succeeds or the timeout passes. It
// used to close after the first request of any kind, and a request with no
// code in it also used up the pending sign-in: a reload, a second tab, or a
// stray request, and the real redirect found nothing listening, or an
// expired flow (GitHub #39).
func (s *Server) handleBrowserCallback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	oauthErr := r.URL.Query().Get("error")

	fail := func(msg string) {
		s.Hub.Broadcast("cloud-auth", map[string]any{"success": false, "error": msg})
		writeCallbackPage(w, false, msg)
	}
	if code == "" && oauthErr == "" {
		// Not the provider's answer: says nothing, and uses nothing up.
		writeCallbackPage(w, false, "This page is where your browser comes back after signing in; there is nothing in this address to finish with.")
		return
	}

	// Only the answer to the sign-in this device started: it comes back with
	// that sign-in's state. Anything else on this machine can send a browser
	// here — a web page, with a code for an account of its own — and is
	// neither used nor allowed to use up the real sign-in.
	provider, verifier, redirectURI, ok := takePendingSignIn(r.URL.Query().Get("state"), false)
	if !ok {
		if !signInPending() {
			writeCallbackPage(w, false, "This sign-in link has already been used or expired — start again from OpenSave.")
			return
		}
		writeIgnoredCallbackPage(w)
		return
	}
	if oauthErr != "" {
		fail("Sign-in was cancelled or denied (" + oauthErr + ").")
		return
	}
	s.Daemon.Log.Log("info", "cloud sign-in: the browser came back with a code; finishing sign-in")

	if err := s.Daemon.Cloud.ExchangeAuthCode(provider, code, verifier, redirectURI); err != nil {
		fail(err.Error())
		return
	}

	cfg, _ := s.Daemon.Store.GetCloudConfig()
	s.Hub.Broadcast("cloud-auth", map[string]any{"success": true, "userEmail": cfg.UserEmail})
	s.Daemon.Log.Log("success", "cloud: connected as "+cfg.UserEmail)
	writeCallbackPage(w, true, cfg.UserEmail)
	go activeAuthListener.stop()
}

// writeCallbackPage renders the little page the user's browser lands on.
func writeCallbackPage(w http.ResponseWriter, ok bool, detail string) {
	// The detail can come from the address itself (a provider's error), so it
	// is text, never markup.
	detail = html.EscapeString(detail)
	icon, title, sub := "✅", "Connected to OpenSave", "Signed in as <strong>"+detail+"</strong>. You can close this tab and return to the app."
	if !ok {
		icon, title, sub = "⚠️", "Sign-in didn't complete", detail+" You can close this tab and try again from OpenSave."
	}
	renderCallbackPage(w, icon, title, sub)
}

// writeIgnoredCallbackPage is the page for an address that is not the answer
// to the sign-in OpenSave is waiting for. That sign-in is untouched and still
// open, so this one says so instead of "try again".
func writeIgnoredCallbackPage(w http.ResponseWriter) {
	renderCallbackPage(w, "⚠️", "Not the sign-in OpenSave started",
		"This address is not the answer to the sign-in OpenSave is waiting for, so it was ignored and nothing was signed in. "+
			"That sign-in is still open: finish it in the browser tab OpenSave opened. You can close this one.")
}

// renderCallbackPage writes the page; sub is markup.
func renderCallbackPage(w http.ResponseWriter, icon, title, sub string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><title>%s</title></head>
<body style="margin:0;display:flex;align-items:center;justify-content:center;height:100vh;background:#0c0c0d;color:#e8e8ea;font-family:'Segoe UI',system-ui,sans-serif;">
<div style="text-align:center;max-width:420px;padding:40px;background:#17171a;border:1px solid #303038;border-radius:16px;">
<div style="font-size:3rem;margin-bottom:12px;">%s</div>
<h2 style="margin:0 0 10px;">%s</h2>
<p style="color:#9a9aa3;font-size:0.95rem;line-height:1.5;">%s</p>
</div></body></html>`, title, icon, title, sub)
}
