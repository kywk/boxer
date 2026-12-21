package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/boxer/contracts"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	authPath    = "/api/v1/auth"
	sessionName = "__Host-boxer-session"
	loginName   = "__Host-boxer-login"
)

type groupRole struct {
	Group       string
	WorkspaceID string
	Role        string
}

type identity struct {
	db       *sql.DB
	client   *http.Client
	origin   string
	mappings []groupRole
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func secureURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.Contains(raw, "#")
}

func (s *server) management(client *http.Client) (http.Handler, error) {
	issuer := os.Getenv("BOXER_OIDC_ISSUER")
	a := &identity{db: s.db, client: client, origin: os.Getenv("BOXER_OIDC_ORIGIN")}
	a.oauth.ClientID = os.Getenv("BOXER_OIDC_CLIENT_ID")
	a.oauth.ClientSecret = os.Getenv("BOXER_OIDC_CLIENT_SECRET")
	mappings := os.Getenv("BOXER_OIDC_MAPPINGS")
	if issuer == "" && a.origin == "" && a.oauth.ClientID == "" && a.oauth.ClientSecret == "" && mappings == "" {
		return s.routes(), nil
	}
	invalid := errors.New("invalid OIDC configuration")
	if s.dev || !secureURL(issuer) || strings.Contains(issuer, "?") || !secureURL(a.origin) || strings.ContainsAny(strings.TrimPrefix(a.origin, "https://"), "/?") ||
		a.oauth.ClientID == "" || a.oauth.ClientSecret == "" || json.Unmarshal([]byte(mappings), &a.mappings) != nil || len(a.mappings) == 0 {
		return nil, invalid
	}
	for _, m := range a.mappings {
		if strings.TrimSpace(m.Group) == "" || strings.TrimSpace(m.WorkspaceID) == "" || rank[m.Role] == 0 {
			return nil, invalid
		}
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(context.Background(), client), issuer)
	if err != nil {
		return nil, errors.New("OIDC discovery failed")
	}
	var metadata struct {
		Keys string `json:"jwks_uri"`
	}
	a.oauth.Endpoint = provider.Endpoint()
	if provider.Claims(&metadata) != nil || !secureURL(metadata.Keys) || !secureURL(a.oauth.Endpoint.AuthURL) || !secureURL(a.oauth.Endpoint.TokenURL) {
		return nil, invalid
	}
	a.oauth.RedirectURL = a.origin + authPath + "/callback"
	a.oauth.Scopes = []string{oidc.ScopeOpenID, "groups"}
	a.verifier = provider.Verifier(&oidc.Config{ClientID: a.oauth.ClientID})
	return a.middleware(s.routes()), nil
}

func authCookie(w http.ResponseWriter, name, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: seconds})
}

func (a *identity) middleware(next http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+authPath+"/login", func(w http.ResponseWriter, r *http.Request) {
		verifier := oauth2.GenerateVerifier()
		authCookie(w, loginName, verifier, 300)
		target := a.oauth.AuthCodeURL(contracts.PlanHash("state:"+verifier), oidc.Nonce(contracts.PlanHash("nonce:"+verifier)), oauth2.S256ChallengeOption(verifier))
		http.Redirect(w, r, target, http.StatusFound)
	})
	mux.HandleFunc("GET "+authPath+"/callback", a.callback)
	mux.HandleFunc("POST "+authPath+"/logout", func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(sessionName); err == nil {
			if _, err := a.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE digest=$1", contracts.PlanHash(cookie.Value)); err != nil {
				report(w, err)
				return
			}
		}
		authCookie(w, sessionName, "", -1)
		authCookie(w, loginName, "", -1)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(sessionName); err == nil && cookie.Value != "" {
			if strings.HasPrefix(r.URL.Path, compositionRoot) {
				token := contracts.PlanHash("csrf:" + cookie.Value)
				if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("X-CSRF-Token") != token {
					report(w, fail(403))
					return
				}
				w.Header().Set("X-CSRF-Token", token)
			}
			// D2 authorize validates this opaque handle and resolves current membership.
			r = r.Clone(r.Context())
			r.Header.Set("Authorization", "Bearer "+cookie.Value)
			r.Header.Del("Cookie")
		}
		next.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Type", "application/json")
		_, cookieErr := r.Cookie(sessionName)
		if r.Method != "GET" && r.Method != "HEAD" && (r.URL.Path == authPath+"/logout" || cookieErr == nil) {
			if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != a.origin {
				report(w, fail(403))
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (a *identity) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cookie, err := r.Cookie(loginName)
	if err != nil || len(cookie.Value) != 43 || q.Has("error") || q.Get("code") == "" || q.Get("state") != contracts.PlanHash("state:"+cookie.Value) {
		report(w, fail(400))
		return
	}
	authCookie(w, loginName, "", -1)
	ctx := oidc.ClientContext(r.Context(), a.client)
	token, err := a.oauth.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(cookie.Value))
	if err != nil {
		report(w, fail(401))
		return
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := a.verifier.Verify(ctx, raw)
	if err != nil || id.Subject == "" || id.Nonce != contracts.PlanHash("nonce:"+cookie.Value) {
		report(w, fail(401))
		return
	}
	var claims struct {
		Groups          []string `json:"groups"`
		AuthorizedParty string   `json:"azp"`
	}
	if id.Claims(&claims) != nil || (claims.AuthorizedParty != "" || len(id.Audience) > 1) && claims.AuthorizedParty != a.oauth.ClientID {
		report(w, fail(401))
		return
	}
	actor := "oidc:" + contracts.PlanHash(id.Issuer+"\x00"+id.Subject)
	expiry := id.Expiry
	if limit := time.Now().Add(time.Hour); expiry.After(limit) {
		expiry = limit
	}
	session, err := a.issue(ctx, actor, claims.Groups, expiry)
	if err != nil {
		report(w, err)
		return
	}
	authCookie(w, sessionName, session, max(1, int(time.Until(expiry).Seconds())))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *identity) issue(ctx context.Context, actor string, groups []string, expiry time.Time) (string, error) {
	roles := map[string]string{}
	for _, group := range groups {
		for _, m := range a.mappings {
			if group == m.Group && rank[m.Role] > rank[roles[m.WorkspaceID]] {
				roles[m.WorkspaceID] = m.Role
			}
		}
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	// Serialize first login and replacement even when no membership exists yet.
	for _, query := range []string{
		"SELECT pg_advisory_xact_lock(hashtextextended($1,0))",
		"DELETE FROM sessions WHERE actor=$1",
		"DELETE FROM memberships WHERE actor=$1",
	} {
		if _, err = tx.ExecContext(ctx, query, actor); err != nil {
			return "", err
		}
	}
	for workspace, role := range roles {
		if _, err = tx.ExecContext(ctx, "INSERT INTO memberships(workspace,actor,role) VALUES ($1,$2,$3)", workspace, actor, role); err != nil {
			return "", err
		}
	}
	if len(roles) == 0 {
		if err = tx.Commit(); err != nil {
			return "", err
		}
		return "", fail(403)
	}
	session := rand.Text()
	if _, err = tx.ExecContext(ctx, "INSERT INTO sessions(digest,actor,expires_at) VALUES ($1,$2,$3)", contracts.PlanHash(session), actor, expiry); err != nil {
		return "", err
	}
	return session, tx.Commit()
}
