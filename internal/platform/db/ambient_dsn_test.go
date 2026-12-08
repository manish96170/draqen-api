package db

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

var runtimeRoles = []Role{RoleApp, RoleSystem, RoleAuth}

const goodDSN = "postgres://app:dsn-pw@127.0.0.1:5432/draqen?sslmode=require"

func TestRuntimeDSNsThatLeaveAnythingAmbientAreRefused(t *testing.T) {
	ambientHome(t, "5432")
	bad := map[string]string{
		"empty password url":       "postgres://app:@127.0.0.1:5432/draqen?sslmode=require",
		"empty password keyword":   "host=127.0.0.1 port=5432 dbname=draqen user=app password='' sslmode=require",
		"no password":              "postgres://app@127.0.0.1:5432/draqen?sslmode=require",
		"no user":                  "postgres://:pw@127.0.0.1:5432/draqen?sslmode=require",
		"no host":                  "postgres://app:pw@/draqen?sslmode=require",
		"no host keyword":          "dbname=draqen user=app password=pw",
		"no database":              "postgres://app:pw@127.0.0.1:5432?sslmode=require",
		"service":                  goodDSN + "&service=owner",
		"encoded service":          goodDSN + "&%73ervice=owner",
		"upper case service":       goodDSN + "&SERVICE=owner",
		"servicefile":              goodDSN + "&servicefile=/x",
		"passfile":                 goodDSN + "&passfile=/x",
		"sslcert":                  goodDSN + "&sslcert=/x&sslkey=/y",
		"sslkey":                   goodDSN + "&sslkey=/y",
		"sslpassword":              goodDSN + "&sslpassword=x",
		"sslcertmode":              goodDSN + "&sslcertmode=allow",
		"channel binding":          goodDSN + "&channel_binding=disable",
		"hostaddr":                 goodDSN + "&hostaddr=10.0.0.1",
		"keyword service":          "host=127.0.0.1 dbname=d user=app password=pw service=owner",
		"keyword encoded passfile": "host=127.0.0.1 dbname=d user=app password=pw Passfile=/x",
		"two sslmodes":             goodDSN + "&sslmode=disable",
		"user twice":               goodDSN + "&user=owner",
		"host list":                "postgres://app:pw@a:1,b:2/draqen?sslmode=require",
		"keyword host list":        "host=a,b dbname=d user=app password=pw",
	}
	for name, dsn := range bad {
		for _, r := range runtimeRoles {
			pc, err := buildPoolConfig(testCfg(ModePG), dsn, r)
			if err == nil || pc != nil || strings.Contains(err.Error(), ambientPW) {
				t.Errorf("%s (%s): err=%v", name, r, err)
			}
		}
	}
}

func TestRuntimeDSNsAreAcceptedWhenSelfContained(t *testing.T) {
	ambientHome(t, "5432")
	for _, dsn := range []string{goodDSN, "host=127.0.0.1 dbname=draqen user=app password='dsn pw' sslmode=require application_name=x",
		"postgres://app:dsn-pw@/draqen?host=/tmp&sslmode=disable", "postgres://ap%70:dsn%2Dpw@127.0.0.1/dr%61qen?sslmode=require&%68ost=127.0.0.1"} {
		for _, r := range runtimeRoles {
			pc, err := buildPoolConfig(testCfg(ModePG), dsn, r)
			if strings.Contains(dsn, "%68ost") {
				if err == nil {
					t.Errorf("%q: host given twice must be refused", dsn)
				}
				continue
			}
			if err != nil || pc.ConnConfig.Password == ambientPW || pc.ConnConfig.SSLCertMode != "disable" {
				t.Errorf("%q (%s): %v", dsn, r, err)
			}
		}
	}
	pc, err := buildPoolConfig(testCfg(ModePG), "postgres://ap%70:dsn%2Dpw@127.0.0.1/dr%61qen?sslmode=require", RoleApp)
	if err != nil || pc.ConnConfig.User != "app" || pc.ConnConfig.Password != "dsn-pw" || pc.ConnConfig.Database != "draqen" || pc.ConnConfig.Port != 5432 {
		t.Fatalf("percent-decoded values must be used: %v", err)
	}
}

func TestAnAuthPoolOpenedDirectlyCannotTakeAmbientValues(t *testing.T) {
	ambientHome(t, "5432")
	for _, role := range runtimeRoles {
		c := Config{Mode: ModePG, Profile: ProfileTest, AppDSN: goodDSN}
		empty := "postgres://app:@127.0.0.1:5432/draqen?sslmode=require"
		switch role {
		case RoleApp:
			c.AppDSN = empty
		case RoleSystem:
			c.SystemDSN = empty
		case RoleAuth:
			c.AuthDSN = empty
		}
		if h, err := Open(context.Background(), c, nil); err == nil {
			h.Close()
			t.Errorf("%s: Open must refuse an empty password", role)
		}
	}
}

func TestParsedConfigNeverCarriesThePgpassPassword(t *testing.T) {
	ambientHome(t, "5432")
	ambient, err := pgxpool.ParseConfig("postgres://app:@127.0.0.1:5432/draqen?sslmode=require")
	if err != nil || ambient.ConnConfig.Password != ambientPW {
		t.Fatalf("fixture check: pgx must read the .pgpass for an empty password: %v", err)
	}
	pc, err := buildPoolConfig(testCfg(ModePG), goodDSN, RoleApp)
	if err != nil || pc.ConnConfig.Password != "dsn-pw" {
		t.Fatalf("%v", err)
	}
}
