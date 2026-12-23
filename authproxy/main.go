// Command authproxy is a tiny front door for the locally running T3 Code
// server: a single shared password (env ADMIN_PASSWORD) protects the site.
//
// The password is asked once on a small login form (/_gate/login) and kept in
// an HttpOnly cookie signed with an HMAC derived from ADMIN_PASSWORD, because
// browsers do not resend HTTP Basic Auth credentials on WebSocket handshakes
// (which caused the auth prompt to reappear every few seconds). Basic Auth is
// still accepted for scripts/curl, but 401 responses do NOT carry a
// WWW-Authenticate header, so browsers never show a Basic prompt loop.
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"html/template"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	cookieName = "t3_gate"
	loginPath  = "/_gate/login"
	logoutPath = "/_gate/logout"
	sessionTTL = 30 * 24 * time.Hour
)

var loginTmpl = template.Must(template.New("login").Parse(`<!doctype html>
<html lang="pt-BR">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>T3 Code - Acesso</title>
<style>
:root { color-scheme: dark light; }
body { margin:0; min-height:100vh; display:flex; align-items:center; justify-content:center; font-family:system-ui,-apple-system,"Segoe UI",sans-serif; background:#0f1115; color:#e7e9ee; }
main { width:min(92vw,360px); padding:28px; border-radius:14px; background:#171a21; box-shadow:0 10px 40px rgba(0,0,0,.45); }
h1 { margin:0 0 6px; font-size:20px; }
p { margin:0 0 18px; font-size:13px; color:#9aa3b2; }
input[type=password] { width:100%; box-sizing:border-box; padding:11px 12px; font-size:15px; border-radius:9px; border:1px solid #2c323d; background:#0f1218; color:inherit; margin-bottom:12px; }
button { width:100%; padding:11px; font-size:15px; font-weight:600; border:0; border-radius:9px; background:#4b7bec; color:#fff; cursor:pointer; }
button:hover { background:#3f6fd8; }
.err { margin:0 0 14px; padding:9px 11px; border-radius:8px; background:#3a1d1d; color:#ffb3b3; font-size:13px; }
</style>
</head>
<body>
<main>
<h1>T3 Code</h1>
<p>Digite a senha de acesso.</p>
{{if .Error}}<div class="err">{{.Error}}</div>{{end}}
<form method="post" action="/_gate/login">
<input type="password" name="password" placeholder="Senha" autocomplete="current-password" autofocus required>
<input type="hidden" name="next" value="{{.Next}}">
<button type="submit">Entrar</button>
</form>
</main>
</body>
</html>
`))

type gate struct {
	password string
	token    string
}

func newGate(password string) *gate {
	key := sha256.Sum256([]byte("t3code-gate-key:" + password))
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte("t3code-gate-session-v1"))
	return &gate{password: password, token: hex.EncodeToString(mac.Sum(nil))}
}

func (g *gate) authorized(r *http.Request) bool {
	if c, err := r.Cookie(cookieName); err == nil &&
		subtle.ConstantTimeCompare([]byte(c.Value), []byte(g.token)) == 1 {
		return true
	}
	if _, pass, ok := r.BasicAuth(); ok &&
		subtle.ConstantTimeCompare([]byte(pass), []byte(g.password)) == 1 {
		return true
	}
	return false
}

func (g *gate) deny(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// Browser navigation: send the user to the login form (one prompt, cookie
	// afterwards). Assets, API calls and WebSocket upgrades get a plain 401
	// without WWW-Authenticate so the browser does not pop up a Basic prompt.
	if r.Method == http.MethodGet && !isUpgrade(r) &&
		strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Redirect(w, r, loginPath+"?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte("{\"error\":\"unauthorized\"}\n"))
}

func (g *gate) handleLogin(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		g.renderLogin(w, http.StatusOK, safeNext(r.URL.Query().Get("next")), "")
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		next := safeNext(r.PostFormValue("next"))
		pass := r.PostFormValue("password")
		if subtle.ConstantTimeCompare([]byte(pass), []byte(g.password)) != 1 {
			time.Sleep(300 * time.Millisecond)
			g.renderLogin(w, http.StatusUnauthorized, next, "Senha incorreta. Tente novamente.")
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     cookieName,
			Value:    g.token,
			Path:     "/",
			MaxAge:   int(sessionTTL.Seconds()),
			HttpOnly: true,
			Secure:   isHTTPS(r),
			SameSite: http.SameSiteLaxMode,
		})
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, next, http.StatusSeeOther)
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (g *gate) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, loginPath, http.StatusSeeOther)
}

func (g *gate) renderLogin(w http.ResponseWriter, status int, next, errMsg string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = loginTmpl.Execute(w, map[string]string{"Next": next, "Error": errMsg})
}

func safeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") ||
		strings.HasPrefix(next, "//") || strings.Contains(next, "\\") ||
		strings.HasPrefix(next, loginPath) || strings.HasPrefix(next, logoutPath) {
		return "/"
	}
	return next
}

func isUpgrade(r *http.Request) bool {
	return r.Header.Get("Upgrade") != "" ||
		strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade")
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	password := os.Getenv("ADMIN_PASSWORD")
	if password == "" {
		log.Fatal("ADMIN_PASSWORD is not set: refusing to start without a password")
	}
	publicPort := envOr("PUBLIC_PORT", "3773")
	backendPort := envOr("T3CODE_PORT", "3774")

	backend, err := url.Parse("http://127.0.0.1:" + backendPort)
	if err != nil {
		log.Fatalf("invalid backend URL: %v", err)
	}

	proxy := httputil.NewSingleHostReverseProxy(backend)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("authproxy: upstream error for %s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, "T3 Code indisponivel", http.StatusBadGateway)
	}

	g := newGate(password)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			g.handleLogin(w, r)
			return
		case logoutPath:
			g.handleLogout(w, r)
			return
		}
		if !g.authorized(r) {
			g.deny(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	})

	srv := &http.Server{
		Addr:              ":" + publicPort,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("authproxy: listening on :%s -> 127.0.0.1:%s (login form at %s, 30-day cookie; password from ADMIN_PASSWORD)", publicPort, backendPort, loginPath)
	log.Fatal(srv.ListenAndServe())
}
