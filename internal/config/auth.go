package config

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// Auth is deployment configuration, never supplied by a browser.
type Auth struct {
	Mode                string
	Issuer              string
	ClientID            string
	ClientSecretFile    string
	LegacyOwnerSubject  string
	MaxUsers            int
	ProviderParallelism int
}

func LoadAuth(lookup func(string) (string, bool)) (Auth, error) {
	get := func(name string) string { v, _ := lookup("KINDLESYNCER_" + name); return v }
	a := Auth{Mode: get("AUTH_MODE"), MaxUsers: 32, ProviderParallelism: 4}
	if a.Mode == "" {
		a.Mode = "legacy"
	}
	if a.Mode == "legacy" {
		return a, nil
	}
	if a.Mode != "oidc" {
		return Auth{}, errors.New("invalid authentication mode")
	}
	a.Issuer = get("OIDC_ISSUER")
	a.ClientID = get("OIDC_CLIENT_ID")
	a.ClientSecretFile = get("OIDC_CLIENT_SECRET_FILE")
	a.LegacyOwnerSubject = get("OIDC_LEGACY_OWNER_SUBJECT")
	u, e := url.Parse(a.Issuer)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(a.Issuer, "#") || a.ClientID == "" || len(a.ClientID) > 512 || a.ClientSecretFile == "" || len(a.LegacyOwnerSubject) > 4096 {
		return Auth{}, errors.New("invalid OIDC configuration")
	}
	for _, x := range []struct {
		name string
		dest *int
		max  int
	}{{"MAX_USERS", &a.MaxUsers, 128}, {"PROVIDER_PARALLELISM", &a.ProviderParallelism, 32}} {
		if raw := get(x.name); raw != "" {
			n, e := strconv.Atoi(raw)
			if e != nil || n < 1 || n > x.max {
				return Auth{}, errors.New("invalid resource limit")
			}
			*x.dest = n
		}
	}
	return a, nil
}

// ValidateMappings shares the static configuration's mapping constraints.
func ValidateMappings(books []BookMapping) error {
	if books == nil || len(books) > 100 {
		return invalid
	}
	seen := map[string]bool{}
	for _, b := range books {
		if !valid(b.ID) || !valid(b.ASIN) || !valid(b.KosyncDocument) || !asinRE.MatchString(b.ASIN) || !docRE.MatchString(b.KosyncDocument) || seen[b.ID] {
			return invalid
		}
		seen[b.ID] = true
	}
	return nil
}
