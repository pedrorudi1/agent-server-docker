// Command authproxy is a tiny HTTP reverse proxy that puts a single shared
// password in front of the locally running T3 Code server.
//
// It exists so the password gate does not depend on the Coolify proxy
// (Traefik/Caddy) or on Compose label interpolation: Coolify escapes "$" in
// labels, so a Traefik basicauth hash placed there via ${VAR} never gets
// substituted. Here the password is plain env ADMIN_PASSWORD, compared in
// constant time; the browser gets a standard Basic Auth prompt (HTTPS is
// terminated by the Coolify proxy).
package main

import (
	"crypto/subtle"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"time"
)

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

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The username is ignored (use "admin" or anything); only the
		// password has to match ADMIN_PASSWORD.
		if _, pass, ok := r.BasicAuth(); !ok ||
			subtle.ConstantTimeCompare([]byte(pass), []byte(password)) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="T3 Code", charset="UTF-8"`)
			http.Error(w, "Acesso restrito: informe a senha.", http.StatusUnauthorized)
			return
		}
		proxy.ServeHTTP(w, r)
	})

	srv := &http.Server{
		Addr:              ":" + publicPort,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("authproxy: listening on :%s -> 127.0.0.1:%s (password from ADMIN_PASSWORD)", publicPort, backendPort)
	log.Fatal(srv.ListenAndServe())
}
