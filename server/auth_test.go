package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/boxer/contracts"
	"github.com/go-jose/go-jose/v4"
	"golang.org/x/oauth2"
)

func TestOIDCConfig(t *testing.T) {
	t.Setenv("BOXER_OIDC_ISSUER", "http://issuer.example")
	if _, err := (&server{}).management(nil); err == nil {
		t.Fatal("accepted insecure issuer")
	}
}

func TestOIDC(t *testing.T) {
	dsn := os.Getenv("BOXER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BOXER_TEST_DATABASE_URL for isolated PostgreSQL test")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	schema := "auth_" + strings.ToLower(rand.Text())
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	exec("SET search_path TO " + schema)
	s := &server{db: db}
	if err := s.migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO workspaces VALUES ('a','A'),('b','B'),('c','C')")

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	issuer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "https://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			reply(w, 200, object{"issuer": base, "authorization_endpoint": base + "/login", "token_endpoint": base + "/token", "jwks_uri": base + "/keys"})
		case "/keys":
			reply(w, 200, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, Use: "sig"}}})
		case "/token":
			verifier := r.FormValue("code_verifier")
			code, _, _ := strings.Cut(r.FormValue("code"), ".")
			if verifier == "" || r.FormValue("code") != code+"."+oauth2.S256ChallengeFromVerifier(verifier) {
				w.WriteHeader(400)
				return
			}
			nonce := contracts.PlanHash("nonce:" + verifier)
			groups := []string{"read", "edit"}
			if code == "bad" {
				nonce = "wrong"
			}
			if code == "removed" {
				groups = nil
			}
			data, _ := json.Marshal(object{"iss": base, "sub": "person", "aud": "boxer", "nonce": nonce, "groups": groups, "exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix()})
			signed, err := signer.Sign(data)
			if err != nil {
				t.Error(err)
				return
			}
			raw, err := signed.CompactSerialize()
			if err != nil {
				t.Error(err)
				return
			}
			reply(w, 200, object{"access_token": rand.Text(), "token_type": "Bearer", "id_token": raw})
		default:
			w.WriteHeader(404)
		}
	}))
	defer issuer.Close()
	const origin = "https://boxer.example"
	t.Setenv("BOXER_OIDC_ISSUER", issuer.URL)
	t.Setenv("BOXER_OIDC_ORIGIN", origin)
	t.Setenv("BOXER_OIDC_CLIENT_ID", "boxer")
	t.Setenv("BOXER_OIDC_CLIENT_SECRET", rand.Text())
	t.Setenv("BOXER_OIDC_MAPPINGS", `[{"group":"read","workspaceId":"a","role":"Viewer"},{"group":"edit","workspaceId":"a","role":"Developer"},{"group":"read","workspaceId":"b","role":"Viewer"}]`)
	h, err := s.management(issuer.Client())
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, source string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if source != "" {
			r.Header.Set("Origin", source)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d want %d", strings.Split(path, "?")[0], w.Code, status)
		}
		return w
	}
	login := func(code string, status int) *http.Cookie {
		t.Helper()
		w := call("GET", authPath+"/login", "", nil, 302)
		c := w.Result().Cookies()[0]
		location, err := url.Parse(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		q := location.Query()
		if q.Get("nonce") != contracts.PlanHash("nonce:"+c.Value) || q.Get("code_challenge_method") != "S256" {
			t.Fatal("login parameters")
		}
		path := authPath + "/callback?code=" + code + "." + q.Get("code_challenge") + "&state="
		call("GET", path+"wrong", "", c, 400)
		w = call("GET", path+q.Get("state"), "", c, status)
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == sessionName {
				if status != 303 || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge > 60 || cookie.MaxAge <= 0 {
					t.Fatal("session cookie")
				}
				return cookie
			}
		}
		if status == 303 {
			t.Fatal("missing session")
		}
		return nil
	}
	login("bad", 401)
	c := login("ok", 303)
	if body := call("GET", root, "", c, 200).Body.String(); !strings.Contains(body, "Developer") || !strings.Contains(body, "Viewer") || strings.Contains(body, `"C"`) {
		t.Fatal(body)
	}
	call("GET", root+"/c/flows", "", c, 404)
	call("POST", root+"/b/flows", origin, c, 403)
	call("POST", root+"/a/flows", "", c, 403)
	call("POST", root+"/a/flows", origin, c, 400) // Authorized, but the request body is empty.
	call("POST", authPath+"/logout", "https://other.example", c, 403)
	call("POST", authPath+"/logout", origin, c, 204)
	call("GET", root, "", c, 401)
	c = login("ok", 303)
	login("removed", 403)
	call("GET", root, "", c, 401)
}
