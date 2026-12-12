package contracts

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func clientPair(t *testing.T, roots *x509.CertPool) mtlsConfig {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots.AddCert(cert)
	priv, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return mtlsConfig{
		Cert: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		Key:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: priv})),
	}
}

func TestTLSBindings(t *testing.T) {
	roots := x509.NewCertPool()
	pair := clientPair(t, roots)
	var resources atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cert" && len(r.TLS.PeerCertificates) != 0 {
			t.Error("unexpected client certificate")
		}
		if r.URL.Path == "/cert" && (len(r.TLS.VerifiedChains) == 0 || r.Header.Get("Authorization") != "") {
			t.Error("missing client identity or leaked header")
		}
		switch r.URL.Path {
		case "/token":
			u, v, ok := r.BasicAuth()
			if !ok || u != "test%3Aid" || v != "test+%26" || r.Method != "POST" || r.FormValue("grant_type") != "client_credentials" || r.FormValue("scope") != "read write" || len(r.PostForm) != 2 {
				t.Error("invalid exchange")
			}
			fmt.Fprint(w, `{"access_token":"fixture","token_type":"Bearer","expires_in":60}`)
			return
		case "/redirect":
			http.Redirect(w, r, "/unexpected", 307)
			return
		case "/invalid":
			fmt.Fprint(w, `{"access_token":"fixture","token_type":"Basic"}`)
			return
		case "/resource":
			if r.Header.Get("Authorization") != "Bearer fixture" {
				t.Error("missing bearer")
			}
		case "/cert":
		default:
			t.Error("unexpected request")
		}
		resources.Add(1)
		fmt.Fprint(w, `{"ok":true}`)
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.VerifyClientCertIfGiven, ClientCAs: roots}
	srv.StartTLS()
	defer srv.Close()
	original := gatewayClient
	defer func() { gatewayClient = original }()
	client := *original
	tr := original.Transport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{RootCAs: x509.NewCertPool()}
	client.Transport = tr
	gatewayClient = &client

	p := b01(t, srv.URL)
	p.Steps = nil
	var profiles []profile
	set := func(name string, v any) {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(name, string(raw))
	}
	for i, id := range []string{"cert", "resource"} {
		ref := "BOXER_TEST_" + id
		t.Setenv(ref, "")
		profiles = append(profiles, profile{ID: id, Name: id, Type: []string{"mtls", "oauth2"}[i], Root: srv.URL, SecretRef: ref})
		p.Steps = append(p.Steps, Step{ID: id, Method: "GET", URL: srv.URL + "/" + id, CredentialRef: id})
	}
	set("BOXER_CREDENTIAL_PROFILES", profiles)
	p.Response.Body = json.RawMessage(`"$resource.ok"`)
	h, err := NewHandler(p)
	if err != nil {
		t.Fatal(err)
	}
	run := func(status, count int) {
		t.Helper()
		resources.Store(0)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if w.Code != status || int(resources.Load()) != count || strings.Contains(w.Body.String(), "fixture") || status == 200 && w.Body.String() != "true" {
			t.Fatalf("status %d resources %d", w.Code, resources.Load())
		}
	}
	run(500, 0)
	set(profiles[0].SecretRef, pair)
	cfg := oauthConfig{TokenURL: "http://127.0.0.1/token", ClientID: "test:id", ClientSecret: "test &", Scope: "read write"}
	set(profiles[1].SecretRef, cfg)
	run(500, 0)
	cfg.TokenURL = srv.URL + "/token"
	set(profiles[1].SecretRef, cfg)
	run(502, 0)
	tr = tr.Clone()
	tr.TLSClientConfig.RootCAs = srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	client.Transport = tr
	run(200, 2)
	for _, path := range []string{"/redirect", "/invalid"} {
		cfg.TokenURL = srv.URL + path
		set(profiles[1].SecretRef, cfg)
		run(502, 1)
	}
	pair.Key = ""
	set(profiles[0].SecretRef, pair)
	run(500, 0)
	for _, pr := range profiles {
		if _, err := pr.bind("http://127.0.0.1", nil); err == nil {
			t.Error("accepted plaintext")
		}
	}
}
